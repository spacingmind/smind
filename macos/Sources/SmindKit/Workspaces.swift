import Foundation

/// The scripts and git defaults of a workspace.
public struct WorkspaceSettings: Equatable, Sendable {
    public var setupScript = ""
    public var teardownScript = ""
    /// The branch new tasks start from. Empty lets the daemon find it.
    public var defaultBase = ""
    /// What the daemon finds on its own. Unknown while a branch is set.
    public var detectedBase = ""
    /// Whether a pull request joins the merge queue by itself. Nil where that cannot be set.
    public var enqueues: Bool?

    public init() {}
}

/// What makes a repository harder for agents to work in, or helps them.
public struct ReadinessFinding: Decodable, Identifiable, Equatable, Sendable {
    public var id: String
    /// "pass", "warn" or "info".
    public var status: String
    public var title: String
    public var evidence: String?
    public var fix: String?
}

extension SidebarModel {
    private struct ByWorkspace: Encodable, Sendable { var workspaceId: Int64 }
    private struct ByID: Encodable, Sendable { var id: Int64 }

    public func createSpace(_ title: String, in workspaceID: Int64) async throws {
        struct Params: Encodable, Sendable { var workspaceId: Int64; var title: String }
        try await daemon().send("space.create", Params(workspaceId: workspaceID, title: title))
        reload()
    }

    /// Its tasks go with it, archived ones too: their chats and history, and their worktrees once uncommitted work is on
    /// their branches.
    public func delete(_ space: Space) async throws {
        try await daemon().send("space.delete", ByID(id: space.id))
        reload()
    }

    /// Takes the workspace and its tasks off this daemon. The folder stays.
    public func delete(_ workspace: Workspace) async throws {
        try await daemon().send("workspace.delete", ByID(id: workspace.id))
        reload()
    }

    public func settings(of workspace: Workspace) async throws -> WorkspaceSettings {
        struct Scripts: Decodable, Sendable { var SetupScript: String?; var TeardownScript: String? }
        let client = try daemon()
        let here = ByWorkspace(workspaceId: workspace.id)
        var settings = WorkspaceSettings()
        async let scripts: Scripts = client.call("workspace.get", ByID(id: workspace.id))
        if workspace.hasGit {
            async let base: DefaultBase? = client.call("workspace.defaultBase", here)
            async let queue: AutoEnqueue? = client.call("workspace.autoEnqueue.get", here)
            // A repository without a remote has no default, and that must not hide the scripts.
            if let base = try? await base {
                settings.defaultBase = base.override ?? ""
                settings.detectedBase = base.detected == true ? base.ref ?? "" : ""
            }
            settings.enqueues = (try? await queue)?.setting?.enabled
        }
        let found = try await scripts
        settings.setupScript = found.SetupScript ?? ""
        settings.teardownScript = found.TeardownScript ?? ""
        return settings
    }

    /// Sends only what changed.
    public func save(_ new: WorkspaceSettings, over old: WorkspaceSettings, of workspace: Workspace) async throws {
        struct Scripts: Encodable, Sendable { var workspaceId: Int64; var setupScript, teardownScript: String? }
        struct Base: Encodable, Sendable { var workspaceId: Int64; var branch: String }
        struct Queue: Encodable, Sendable { var workspaceId: Int64; var enabled: Bool }
        let client = try daemon()
        if new.defaultBase != old.defaultBase {
            try await client.send("workspace.setDefaultBase", Base(workspaceId: workspace.id, branch: new.defaultBase))
        }
        if new.setupScript != old.setupScript || new.teardownScript != old.teardownScript {
            try await client.send("workspace.setScripts", Scripts(
                workspaceId: workspace.id,
                setupScript: new.setupScript == old.setupScript ? nil : new.setupScript,
                teardownScript: new.teardownScript == old.teardownScript ? nil : new.teardownScript
            ))
        }
        if let enqueues = new.enqueues, enqueues != old.enqueues {
            try await client.send("workspace.autoEnqueue.set", Queue(workspaceId: workspace.id, enabled: enqueues))
        }
    }

    public func readiness(of workspace: Workspace) async throws -> [ReadinessFinding] {
        struct Reply: Decodable, Sendable { var findings: [ReadinessFinding]? }
        let reply: Reply = try await daemon().call("workspace.readiness", ByWorkspace(workspaceId: workspace.id))
        let order = ["warn": 0, "info": 1]
        return (reply.findings ?? []).enumerated().sorted {
            (order[$0.element.status] ?? 2, $0.offset) < (order[$1.element.status] ?? 2, $1.offset)
        }.map(\.element)
    }
}

private struct DefaultBase: Decodable, Sendable { var ref: String?; var detected: Bool?; var override: String? }
private struct AutoEnqueue: Decodable, Sendable {
    struct Setting: Decodable, Sendable { var enabled: Bool }
    var setting: Setting?
}
