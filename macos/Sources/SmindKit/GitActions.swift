import Foundation

/// Something the user can do with the task's branch now.
public struct GitChoice: Identifiable, Equatable, Sendable {
    public enum Kind: String, Sendable { case push, update, createPR, updatePR, viewPR, archive }
    public var kind: Kind
    public var name: String
    public var isEnabled = true
    /// Why not now.
    public var reason: String?
    public var id: Kind { kind }
}

extension TaskGit {
    public var isMerged: Bool { pr?.state == "merged" || merged?.state == "merged" }
    public var isPublished: Bool { origin?.published == true }
    public var pushName: String { isPublished ? "Push" : "Publish Branch" }
    public var updateName: String { "Update from \(base?.ref.nonEmpty ?? "Base")" }

    /// The most useful one that is possible comes first in `main`.
    public var choices: [GitChoice] {
        let view = pr?.webURL.map { _ in GitChoice(kind: .viewPR, name: "View Pull Request") }
        if isMerged { return [GitChoice(kind: .archive, name: "Archive Task…")] + (view.map { [$0] } ?? []) }
        let isOpen = pr?.state == "open"
        func choice(_ kind: GitChoice.Kind, _ action: String, _ name: String) -> GitChoice? {
            actions?[action].map { GitChoice(kind: kind, name: name, isEnabled: $0.enabled, reason: $0.enabled ? nil : $0.reason.nonEmpty) }
        }
        return [
            choice(.push, "push", pushName), choice(.update, "updateFromBase", updateName),
            isOpen ? choice(.updatePR, "updatePr", "Update Pull Request") : choice(.createPR, "createPr", "Create Pull Request…"),
            isOpen ? view : nil,
        ].compactMap { $0 }
    }

    public var mainChoice: GitChoice? {
        let order: [GitChoice.Kind] = [.archive, .updatePR, .createPR, .push, .update]
        return order.lazy.compactMap { kind in choices.first { $0.kind == kind && $0.isEnabled } }.first
    }

    /// What pushing does, in one sentence.
    public var pushPlan: String {
        let name = branch?.name ?? "this branch"
        let target = origin?.pushTarget
        let place = target.map { "\($0.remote)/\($0.branch)" } ?? "origin/\(name)"
        guard isPublished else { return "Publishes \(name) to \(target == nil ? "origin" : place) and follows it there." }
        let ahead = origin?.ahead ?? 0
        return ahead > 0 ? "Pushes \(Self.count(ahead, "commit")) to \(place)." : "Pushes \(name) to \(place)."
    }

    public func updatePlan(rebasing: Bool) -> String {
        let base = base?.ref.nonEmpty.map { "origin/\($0)" } ?? "the base"
        let behind = commits?.behindBase
        if behind == 0 { return "Already up to date with \(base)." }
        let commits = behind.map { Self.count($0, "new commit") }
        return rebasing
            ? "Rebases this branch onto \(base)\(commits.map { " (\($0))" } ?? "")."
            : "Merges \(commits.map { "\($0) from " } ?? "")\(base) into this branch."
    }

    static func count(_ n: Int, _ one: String) -> String { "\(n) \(one)\(n == 1 ? "" : "s")" }
}

public struct PushResult: Decodable, Equatable, Sendable {
    public var branch, remote: String
    public var upstreamCreated: Bool
    public var pushed: Int

    public var summary: String {
        let commits = TaskGit.count(pushed, "commit")
        return upstreamCreated ? "Published \(branch) to \(remote)." : "Pushed \(commits) to \(remote)/\(branch)."
    }
}

public struct UpdateResult: Decodable, Equatable, Sendable {
    /// "up_to_date", "merged" or "rebased".
    public var result: String
    public var commits: Int

    public var summary: String {
        switch result {
        case "merged": "Merged \(TaskGit.count(commits, "commit"))."
        case "rebased": "Rebased onto \(TaskGit.count(commits, "new commit"))."
        default: "Already up to date."
        }
    }
}

/// An update from the base that stopped halfway. The worktree is in the middle of it.
public struct UpdateConflict: Error, Equatable, Sendable {
    public var files: [String]
    /// "merge" or "rebase".
    public var operation: String
    public var base: String
    public var isCut: Bool

    init?(_ error: any Error) {
        guard let error = error as? RPCError, error.code == "conflict", let files = error.data?["files"]?.arrayValue else { return nil }
        self.files = files.compactMap(\.stringValue)
        operation = error.data?["operation"]?.stringValue == "rebase" ? "rebase" : "merge"
        base = error.data?["base"]?.stringValue ?? ""
        isCut = error.data?["filesTruncated"] == .bool(true)
    }

    /// The web app's words.
    public var prompt: String {
        let onto = base.isEmpty ? "" : " \(operation == "rebase" ? "onto" : "of") \(base)"
        return """
        The \(operation)\(onto) stopped with conflicts, and the worktree is in the middle of it. Conflicting files:
        \(files.map { "- \($0)" }.joined(separator: "\n"))\(isCut ? "\n(The list is truncated; run `git status` for the rest.)" : "")

        Finish the \(operation) in the worktree: resolve every conflict keeping the intent of both sides, stage the resolved files and run `git \(operation) --continue` (do not abort it). Then run the project's tests and tell me the result.
        """
    }
}

/// What a new pull request would hold.
public struct PRPreview: Decodable, Equatable, Sendable {
    public struct Base: Decodable, Equatable, Sendable { public var ref: String }
    public struct Head: Decodable, Equatable, Sendable { public var branch: String; public var strategy: String }
    public struct Commit: Decodable, Equatable, Sendable { public var sha, subject: String }
    public struct Uncommitted: Decodable, Equatable, Sendable {
        public var staged, unstaged, untracked: Int
        public var count: Int { staged + unstaged + untracked }
    }
    public struct Defaults: Decodable, Equatable, Sendable { public var title, body: String; public var draft: Bool? }
    public struct Blocker: Decodable, Equatable, Sendable { public var code, reason: String }

    public var base: Base
    public var head: Head
    public var commits: [Commit]?
    public var commitCount: Int
    public var diff: TaskGit.Diff?
    public var uncommitted: Uncommitted
    public var defaults: Defaults
    public var blockers: [Blocker]?

    /// The daemon could not take the branch as it is, and made a rebased copy of it.
    public var isCopy: Bool { head.strategy == "cherry-pick" }
}

public struct NewPR: Encodable, Sendable {
    public var taskId: Int64
    public var baseBranch: String?
    public var title: String
    public var body: String
    public var draft: Bool

    public init(taskID: Int64, base: String?, title: String, body: String, isDraft: Bool) {
        (taskId, baseBranch, self.title, self.body, draft) = (taskID, base, title, body, isDraft)
    }

    /// Why GitHub would refuse it.
    public var problem: String? {
        if title.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { return "Give it a title." }
        if title.count > 256 || title.contains(where: \.isNewline) { return "The title must be one line of at most 256 characters." }
        return body.utf8.count > 64 << 10 ? "The description is too long." : nil
    }
}

extension GitModel {
    private struct WithPR: Decodable, Sendable { var pr: PullRequest }

    private func daemon() throws -> RPCClient {
        guard let client else { throw ConnectionClosedError(reason: "Not connected to the daemon.") }
        return client
    }

    public func push(_ task: Int64) async throws -> PushResult {
        try await daemon().call("task.push", OfTask(taskId: task))
    }

    /// Throws an `UpdateConflict` when it stops halfway.
    public func update(_ task: Int64, rebasing: Bool = false) async throws -> UpdateResult {
        struct Params: Encodable, Sendable { var taskId: Int64; var strategy: String? }
        do {
            return try await daemon().call("task.updateFromBase", Params(taskId: task, strategy: rebasing ? "rebase" : nil))
        } catch {
            throw UpdateConflict(error) ?? error
        }
    }

    public func preview(_ task: Int64, base: String?) async throws -> PRPreview {
        struct Params: Encodable, Sendable { var taskId: Int64; var baseBranch: String? }
        return try await daemon().call("task.prPreview", Params(taskId: task, baseBranch: base))
    }

    public func create(_ pr: NewPR) async throws -> PullRequest {
        let made: WithPR = try await daemon().call("task.createPr", pr)
        return made.pr
    }

    public func updatePR(_ task: Int64) async throws {
        updatingPR.insert(task)
        defer { updatingPR.remove(task) }
        let _: WithPR = try await daemon().call("task.updatePr", OfTask(taskId: task))
    }

    /// Measures the task against another branch from now on.
    public func setBase(_ ref: String, of task: Int64) async throws {
        struct Params: Encodable, Sendable { var taskId: Int64; var baseRef: String }
        try await daemon().send("task.setBase", Params(taskId: task, baseRef: ref))
    }

    /// Asks the remote now, rather than when the daemon would.
    public func refresh(_ task: Int64) async throws { note(try await daemon().call("task.gitRefresh", OfTask(taskId: task))) }
}
