import Foundation

/// Whether agents of a project may use a browser on the daemon's computer, and what one is doing there.
public struct AgentBrowser: Decodable, Equatable, Sendable {
    public struct Reach: Decodable, Identifiable, Equatable, Sendable {
        public var id, label: String
        /// yes, conditional or no.
        public var reach: String
        public var why: String?
        public var images: String?
    }

    public static let mostHosts = 50

    public var enabled: Bool
    public var allowHosts: [String]?
    public var profileMode: String
    /// The daemon's configuration turns it off everywhere.
    public var killSwitch, available, chromeInstalled: Bool
    public var installStep, note: String?
    public var providers: [Reach]?
    public var sessionLive: Bool
    public var taskId: Int64?
    public var currentURL: String?

    public var hosts: [String] { allowHosts ?? [] }
    public var keepsLogins: Bool { profileMode == "persistent" }
    /// The switch does something.
    public var isInEffect: Bool { !killSwitch && available && chromeInstalled }

    private struct Params: Encodable, Sendable {
        var workspaceId: Int64
        var enabled: Bool?
        var allowAdd, allowRemove: [String]?
        var profileMode: String?
    }

    public enum Change: Sendable { case enabled(Bool), allow(String), remove(String), keepsLogins(Bool) }

    public static func read(_ client: RPCClient, project: Int64) async throws -> AgentBrowser {
        try await client.call("browser.settings.get", Params(workspaceId: project))
    }

    /// Ends the session that runs, if there is one: no browser keeps an older setting.
    public static func change(_ client: RPCClient, project: Int64, _ change: Change) async throws {
        var params = Params(workspaceId: project)
        switch change {
        case .enabled(let isOn): params.enabled = isOn
        case .allow(let host): params.allowAdd = [host]
        case .remove(let host): params.allowRemove = [host]
        case .keepsLogins(let isOn): params.profileMode = isOn ? "persistent" : "ephemeral"
        }
        try await client.send("browser.settings.set", params)
    }

    public static func stop(_ client: RPCClient, project: Int64) async throws { try await client.send("browser.session.stop", Params(workspaceId: project)) }
    public static func clear(_ client: RPCClient, project: Int64) async throws { try await client.send("browser.data.clear", Params(workspaceId: project)) }
}
