import Foundation
import Observation

public struct FileEntry: Decodable, Equatable, Sendable {
    public var name: String
    public var isDir: Bool
    public var size: Int64
}

/// A file that differs from the task's base.
public struct ChangedFile: Decodable, Equatable, Identifiable, Sendable {
    public var path: String
    /// "added", "modified", "deleted", or git's letter for something rarer.
    public var status: String
    public var staged: Bool
    public var id: String { path }

    public init(path: String, status: String, staged: Bool = false) {
        self.path = path
        self.status = status
        self.staged = staged
    }
}

public struct CommitResult: Decodable, Equatable, Sendable {
    public var commit: String
    public var subject: String
    public var files: Int
}

/// One visible line of the file tree.
public struct FileRow: Identifiable, Equatable, Sendable {
    public enum Kind: Equatable, Sendable { case file, folder(isOpen: Bool), loading, failed(String), empty }
    public var path: String
    public var name: String
    public var depth: Int
    public var kind: Kind
    /// For a folder: what happened below it, "modified" when it is a mix.
    public var status: String?

    public var id: String {
        switch kind {
        case .file, .folder: path
        case .loading, .failed, .empty: path + "/…"
        }
    }
    public var isFolder: Bool { if case .folder = kind { true } else { false } }
}

/// The open task's files, and how they differ from its base.
@MainActor
@Observable
public final class Worktree: DaemonModel {
    enum Folder: Equatable { case loading, entries([FileEntry]), failed(String) }
    public enum Changes: Equatable, Sendable {
        case loading
        case loaded
        /// A task without git, or git's own error.
        case failed(String)
    }

    public private(set) var taskID: Int64?
    private var folders: [String: Folder] = [:]
    /// Open folders, by task.
    private var open: [Int64: Set<String>] = [:]
    /// The row the user picked, or was taken to.
    public var selected: String?

    public private(set) var changes = Changes.loading
    public private(set) var changed: [ChangedFile] = []
    public private(set) var diffs: [String: FileDiff] = [:]
    /// The daemon left some of the diff out for its size. Those files are read one by one when they are looked at.
    public private(set) var isCut = false
    /// Counts what was read, so that open files know when to look again.
    public private(set) var version = 0

    /// The commit message being written, for each task, and how its last commit went.
    private var messages: [Int64: String] = [:]
    private var commits: [Int64: CommitResult] = [:]
    /// Tasks whose index is being changed.
    private var busy: [Int64: Int] = [:]

    public var message: String {
        get { taskID.flatMap { messages[$0] } ?? "" }
        set { if let taskID { messages[taskID] = newValue.isEmpty ? nil : newValue } }
    }
    public var lastCommit: CommitResult? { taskID.flatMap { commits[$0] } }
    public var isBusy: Bool { taskID.map { busy[$0, default: 0] > 0 } ?? false }

    @ObservationIgnored private var client: RPCClient?
    @ObservationIgnored private var reading: Task<Void, Never>?
    @ObservationIgnored private var delay: Task<Void, Never>?
    @ObservationIgnored private var lastDiff: (text: String, cut: Bool)?
    @ObservationIgnored var parseDiff: @Sendable (String) -> [FileDiff] = FileDiff.parse

    private struct OfPath: Encodable, Sendable { var taskId: Int64; var path: String }
    private struct DiffResult: Decodable, Sendable { var diff: String; var truncated: Bool? }

    public init() {}

    public func connected(_ client: RPCClient) {
        self.client = client
        refresh()
    }

    public func disconnected() {
        client = nil
        reading?.cancel()
        delay?.cancel()
    }

    /// The task moves to another window, with what was typed and opened for it.
    public func adopt(_ task: Int64, from other: Worktree) {
        (messages[task], commits[task], open[task]) = (other.messages[task], other.commits[task], other.open[task])
    }

    public func forgetDaemon() {
        (open, messages, commits) = ([:], [:], [:])
        clear()
    }

    private func clear() {
        reading?.cancel()
        delay?.cancel()
        lastDiff = nil
        (folders, changed, diffs, changes, isCut, selected) = ([:], [], [:], .loading, false, nil)
    }

    public func open(taskID: Int64?) {
        guard taskID != self.taskID else { return }
        self.taskID = taskID
        clear()
        refresh()
    }

    /// A finished turn and git's own news both mean that files may have changed. A burst of them is one reading.
    public func handle(_ n: DaemonNotification) {
        struct Payload: Decodable { var taskId: Int64? }
        guard n.meansRefetch || ["run.status", "task.git"].contains(n.topic) else { return }
        if !n.meansRefetch, let id = try? n.decode(Payload.self).taskId, id != taskID { return }
        delay?.cancel()
        delay = Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(300))
            if !Task.isCancelled { self?.refresh() }
        }
    }

    /// Reads the folders on screen and the changes again. What is shown stays until then.
    public func refresh() {
        guard let client, let taskID else { return }
        reading?.cancel()
        reading = Task { [self] in
            async let changes: Void = readChanges(client, taskID)
            for path in [""] + (open[taskID] ?? []).sorted() where !Task.isCancelled { await read(path, client, taskID) }
            await changes
            if !Task.isCancelled { version += 1 }
        }
    }

    private func read(_ path: String, _ client: RPCClient, _ task: Int64) async {
        let folder: Folder
        do {
            let all = try await client.list("file.list", OfPath(taskId: task, path: path), of: FileEntry.self)
            folder = .entries(all.filter { $0.name != ".git" }.sorted {
                $0.isDir != $1.isDir ? $0.isDir : $0.name.localizedStandardCompare($1.name) == .orderedAscending
            })
        } catch {
            // Gone since it was opened.
            if !path.isEmpty, (error as? RPCError)?.message.contains("no such file") == true { return fold(path, task) }
            folder = .failed(error.localizedDescription)
        }
        if task == taskID, !Task.isCancelled { folders[path] = folder }
    }

    /// Counts the reads of the changes, so that one that was overtaken by a newer one does not set what it read.
    @ObservationIgnored private var changesReads = 0

    private func readChanges(_ client: RPCClient, _ task: Int64) async {
        struct Files: Decodable, Sendable { var files: [ChangedFile]? }
        changesReads += 1
        let mine = changesReads
        do {
            async let diff: DiffResult = client.call("task.diff", GitModel.OfTask(taskId: task))
            let files: Files = try await client.call("task.files", GitModel.OfTask(taskId: task))
            let whole = try await diff
            guard task == taskID, mine == changesReads, !Task.isCancelled else { return }
            let now = files.files ?? []
            let cut = whole.truncated == true
            var diffsNow = diffs
            var parsedText = lastDiff
            if lastDiff?.text != whole.diff || lastDiff?.cut != cut {
                let raw = whole.diff
                let parse = parseDiff
                diffsNow = await Task.detached(priority: .userInitiated) {
                    var list = parse(raw)
                    // The last file may have been cut in its middle.
                    if cut { list = list.dropLast() }
                    return Dictionary(list.map { ($0.path, $0) }) { $1 }
                }.value
                guard task == taskID, mine == changesReads, !Task.isCancelled else { return }
                parsedText = (raw, cut)
            }
            // Only what is new is set, so that a panel that looks again and again is not drawn again for nothing.
            if changed != now { changed = now }
            if isCut != cut { isCut = cut }
            if diffs != diffsNow { diffs = diffsNow }
            lastDiff = parsedText
            if changes != .loaded { changes = .loaded }
        } catch {
            guard task == taskID, mine == changesReads, !Task.isCancelled else { return }
            lastDiff = nil
            (changed, diffs, changes) = ([], [:], .failed(error.localizedDescription))
        }
    }

    /// How often a panel on screen looks at the changes again.
    public static let followEvery: Duration = .seconds(3)

    /// Keeps the changes up to date until the task that runs it is cancelled, for a panel that shows them. Edits made
    /// in a terminal or an editor outside of the agent come with no news of their own, and the daemon spaces out what
    /// it tells of git.
    public func follow(every interval: Duration = Worktree.followEvery) async {
        while !Task.isCancelled {
            if let client, let taskID {
                let before = (changed, diffs)
                await readChanges(client, taskID)
                if (changed, diffs) != before { version += 1 }
            }
            try? await Task.sleep(for: interval)
        }
    }

    /// One file's diff, read on its own when it was left out of the whole.
    public func diff(of path: String) async throws -> FileDiff? {
        if let diff = diffs[path] { return diff }
        guard isCut || changes == .loading, let client, let taskID else { return nil }
        let found: DiffResult = try await client.call("task.fileDiff", OfPath(taskId: taskID, path: path))
        let raw = found.diff
        let parse = parseDiff
        let diff = await Task.detached(priority: .userInitiated) { parse(raw).first }.value
        if taskID == self.taskID, let diff { diffs[path] = diff }
        return diff
    }

    // MARK: - Tree

    public func isOpen(_ path: String) -> Bool { taskID.map { open[$0]?.contains(path) == true } ?? false }

    private func fold(_ path: String, _ task: Int64) {
        open[task]?.remove(path)
        if task == taskID { folders[path] = nil }
    }

    public func toggle(_ path: String) {
        guard let taskID else { return }
        if isOpen(path) { return fold(path, taskID) }
        unfold(path)
    }

    private func unfold(_ path: String) {
        guard let taskID, !isOpen(path) else { return }
        open[taskID, default: []].insert(path)
        guard let client else { return }
        folders[path] = .loading
        Task { await read(path, client, taskID) }
    }

    /// Opens every folder above a file and picks it.
    public func reveal(_ path: String) {
        var above = ""
        for part in path.split(separator: "/").dropLast() {
            above += (above.isEmpty ? "" : "/") + part
            unfold(above)
        }
        selected = path
    }

    public var rows: [FileRow] {
        var status = Dictionary(changed.map { ($0.path, $0.status) }) { $1 }
        for file in changed {
            var path = file.path
            while let slash = path.lastIndex(of: "/") {
                path = String(path[..<slash])
                status[path] = status[path].map { $0 == file.status ? $0 : "modified" } ?? file.status
            }
        }
        var rows: [FileRow] = []
        func add(_ folder: String, _ depth: Int) {
            func note(_ kind: FileRow.Kind) { rows.append(FileRow(path: folder, name: "", depth: depth, kind: kind)) }
            switch folders[folder] {
            case .loading, nil: note(.loading)
            case .failed(let reason): note(.failed(reason))
            case .entries(let entries) where entries.isEmpty: note(.empty)
            case .entries(let entries):
                for entry in entries {
                    let path = folder.isEmpty ? entry.name : "\(folder)/\(entry.name)"
                    let isOpen = entry.isDir && isOpen(path)
                    rows.append(FileRow(
                        path: path, name: entry.name, depth: depth, kind: entry.isDir ? .folder(isOpen: isOpen) : .file, status: status[path]
                    ))
                    if isOpen { add(path, depth + 1) }
                }
            }
        }
        add("", 0)
        return rows
    }

    // MARK: - Index

    private func daemon() throws -> (RPCClient, Int64) {
        guard let client, let taskID else { throw ConnectionClosedError(reason: "Not connected to the daemon.") }
        return (client, taskID)
    }

    public func stage(_ paths: [String], _ staged: Bool) async throws {
        struct Params: Encodable, Sendable { var taskId: Int64; var path: String; var staged: Bool }
        let (client, task) = try daemon()
        busy[task, default: 0] += 1
        defer {
            busy[task, default: 1] -= 1
            refresh()
        }
        for path in paths { try await client.send("task.stage", Params(taskId: task, path: path, staged: staged)) }
    }

    /// Commits what is staged, in the user's name.
    @discardableResult
    public func commit(_ message: String) async throws -> CommitResult {
        struct Params: Encodable, Sendable { var taskId: Int64; var message: String; var author = "human" }
        let (client, task) = try daemon()
        busy[task, default: 0] += 1
        defer {
            busy[task, default: 1] -= 1
            refresh()
        }
        let commit: CommitResult = try await client.call("task.commit", Params(taskId: task, message: message))
        // The user may be at another task by now.
        commits[task] = commit
        if messages[task] == message { messages[task] = nil }
        return commit
    }
}
