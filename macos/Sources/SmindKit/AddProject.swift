import Foundation
import Observation

/// A folder where agents worked before, found in the histories of the installed CLIs.
public struct PastProject: Decodable, Identifiable, Equatable, Sendable {
    public var path: String
    public var lastUsedAt: Date?
    public var sessions: Int
    public var providers: [String]?
    public var exists: Bool
    public var alreadyWorkspace: Bool
    public var id: String { path }
}

public struct ForgeRepo: Decodable, Identifiable, Equatable, Sendable {
    public var fullName: String
    public var description: String?
    public var `private`: Bool?
    public var cloneUrl: String
    public var sshUrl: String?
    public var id: String { fullName }
}

/// A repository to clone, as the user names it.
public enum CloneSource {
    /// The full address behind "owner/repo", or nil when the text is not of that kind.
    public static func expanded(_ text: String) -> String? {
        let parts = text.trimmingCharacters(in: .whitespaces).split(separator: "/", omittingEmptySubsequences: false)
        let isName: (Substring) -> Bool = { part in
            guard let first = part.first, first.isASCII, first.isLetter || first.isNumber || first == "_" else { return false }
            return part.allSatisfy { $0.isASCII && ($0.isLetter || $0.isNumber || "_.-".contains($0)) }
        }
        guard parts.count == 2, parts.allSatisfy(isName) else { return nil }
        let name = parts.joined(separator: "/")
        return "https://github.com/\(name.hasSuffix(".git") ? String(name.dropLast(4)) : name).git"
    }

    /// The folder name git would choose.
    public static func folderName(_ text: String) -> String {
        var rest = Substring(text.trimmingCharacters(in: .whitespaces))
        if let scheme = rest.range(of: "://") {
            guard let slash = rest[scheme.upperBound...].firstIndex(of: "/") else { return "" }
            rest = rest[slash...]
        } else if let colon = rest.firstIndex(of: ":"), !rest[..<colon].contains("/") {
            rest = rest[rest.index(after: colon)...]
        }
        guard let last = rest.split(separator: "/").last, last != "..", last != "." else { return "" }
        return last.hasSuffix(".git") ? String(last.dropLast(4)) : String(last)
    }
}

/// Brings folders and repositories into the daemon as workspaces.
@MainActor @Observable
public final class ProjectAdder: DaemonModel {
    public enum Clone: Equatable, Sendable {
        case running(output: String)
        case failed(String)
        case done(Workspace)
    }

    /// The clone the user started last.
    public private(set) var clone: Clone?
    @ObservationIgnored private var cloneID: String?
    @ObservationIgnored private var client: RPCClient?

    public init() {}

    public func connected(_ client: RPCClient) { self.client = client }

    public func disconnected() {
        client = nil
        // The daemon stops a clone together with the connection that asked for it.
        if case .running = clone { clone = .failed("The connection was lost, so the clone stopped.") }
    }

    public func forgetDaemon() { clone = nil }

    public func handle(_ n: DaemonNotification) {
        struct Payload: Decodable { var id: String; var output: String?; var workspace: Workspace?; var error: String?; var cancelled: Bool? }
        guard n.topic.hasPrefix("workspace.clone."), let p = try? n.decode(Payload.self), p.id == cloneID else { return }
        switch n.topic {
        case "workspace.clone.progress":
            guard case .running(let output) = clone else { return }
            clone = .running(output: String((output + (p.output ?? "")).suffix(8000)))
        case "workspace.clone.done": clone = p.workspace.map(Clone.done)
        default: clone = p.cancelled == true ? nil : .failed(p.error ?? "Clone failed.")
        }
    }

    /// Marks new projects as this app's.
    @ObservationIgnored public var clientID: () -> String? = { nil }

    private func daemon() throws -> RPCClient {
        guard let client else { throw ConnectionClosedError(reason: "Not connected to the daemon.") }
        return client
    }

    public struct FolderError: Error, Equatable, Sendable, LocalizedError {
        public var errorDescription: String?
        public init(_ message: String) { self.errorDescription = message }
    }

    /// Turns the daemon's raw `stat` / path refusal on `workspace.create` into a plain sentence.
    public nonisolated static func openFolderError(_ message: String, host: String? = nil) -> String? {
        let lower = message.lowercased()
        if lower.contains("no such file or directory") || lower.contains("does not exist") || lower.contains("cannot find the file") || lower.contains("cannot find the path") {
            let place = host.map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }.flatMap { $0.isEmpty ? nil : $0 } ?? "this Mac"
            return "This folder does not exist on \(place)."
        }
        if lower.contains("is not a directory") {
            return "This path is a file, not a folder."
        }
        return nil
    }

    public func open(_ path: String, title: String = "", host: String? = nil) async throws -> Workspace {
        struct Params: Encodable, Sendable { var path: String; var title: String?; var clientId: String? }
        do {
            return try await daemon().call("workspace.create", Params(path: path, title: title.isEmpty ? nil : title, clientId: clientID()))
        } catch let error as RPCError {
            if let friendly = Self.openFolderError(error.message, host: host) { throw FolderError(friendly) }
            throw error
        }
    }

    public func createFolder(_ name: String, in parent: String, git: Bool) async throws -> Workspace {
        struct Folder: Encodable, Sendable { var parent, name: String; var git: Bool }
        struct Params: Encodable, Sendable { var newFolder: Folder; var clientId: String? }
        return try await daemon().call("workspace.create", Params(newFolder: Folder(parent: parent, name: name, git: git), clientId: clientID()))
    }

    /// Makes a folder in one of those that another computer lets this one use, and a project of it there. The path it got.
    public func createFolder(_ name: String, in root: String, git: Bool, on host: HostTarget) async throws -> String {
        struct Params: Encodable, Sendable { var host: String; var op = "project"; var root, name: String; var git: Bool }
        struct Reply: Decodable, Sendable { var path: String? }
        let reply: Reply = try await daemon().call("remote.write", Params(host: host.hostId, root: root, name: name, git: git))
        return reply.path.nonEmpty ?? name
    }

    /// Starts a clone. How it goes shows in `clone`.
    public func startClone(_ url: String, into parent: String, as name: String) async throws {
        struct Params: Encodable, Sendable { var url, parent, name: String; var clientId: String? }
        struct Reply: Decodable, Sendable { var id: String }
        clone = nil
        let reply: Reply = try await daemon().call(
            "workspace.clone", Params(url: CloneSource.expanded(url) ?? url.trimmingCharacters(in: .whitespaces), parent: parent, name: name, clientId: clientID())
        )
        cloneID = reply.id
        clone = .running(output: "")
    }

    public func cancelClone() async {
        struct Params: Encodable, Sendable { var id: String }
        guard case .running = clone, let cloneID else { return }
        try? await client?.send("workspace.clone.cancel", Params(id: cloneID))
    }

    /// The sheet that showed it is gone.
    public func forgetClone() {
        if case .running = clone { return }
        clone = nil
    }

    public func pastProjects() async throws -> [PastProject] {
        try await daemon().list("session.projects", NoParams(), of: PastProject.self)
    }

    public func repos(matching query: String) async throws -> [ForgeRepo] {
        struct Params: Encodable, Sendable { var query: String; var limit = 50 }
        struct Reply: Decodable, Sendable { var items: [ForgeRepo]? }
        let reply: Reply = try await daemon().call("forge.repos", Params(query: query))
        return reply.items ?? []
    }

    /// The folder where the user keeps projects: beside the newest one, else the home folder.
    public func usualParent(_ workspaces: [Workspace]) async -> String {
        if let newest = workspaces.max(by: { $0.id < $1.id }) { return (newest.path as NSString).deletingLastPathComponent }
        struct Reply: Decodable, Sendable { var path: String }
        let reply: Reply? = try? await client?.call("fs.listDir", NoParams())
        return reply?.path ?? ""
    }
}
