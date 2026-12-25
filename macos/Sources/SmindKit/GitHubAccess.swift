import Foundation

/// How the daemon's computer is signed in to GitHub, which it uses through the `gh` program.
public struct GitHubAccess: Decodable, Equatable, Sendable {
    public struct CLI: Decodable, Equatable, Sendable { public var installed: Bool; public var version: String? }

    public struct Host: Decodable, Identifiable, Equatable, Sendable {
        public var host: String
        public var authenticated: Bool
        public var login: String?
        public var scopes: [String]?
        public var `protocol`: String?
        public var source: String?
        public var id: String { host }
        /// A token of the environment is not the daemon's to forget.
        public var canSignOut: Bool { source != "env" }

        public var summary: String {
            let place = switch source {
            case "keyring": "in the system's keychain"
            case "file": "in a file of gh"
            case "env": "from the environment"
            default: "not stored"
            }
            return "\(scopes?.isEmpty == false ? "Scopes: " + (scopes ?? []).joined(separator: ", ") : "Scopes not reported") · \(self.protocol ?? "https") · \(place)"
        }
    }

    public var cli: CLI
    public var hosts: [Host]?
    /// False on a connection that anyone on the way could read.
    public var canSetToken: Bool?
    public var signedIn: [Host] { (hosts ?? []).filter(\.authenticated) }

    public static func isHost(_ name: String) -> Bool {
        name.range(of: #"^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?(:[0-9]{1,5})?$"#, options: .regularExpression) != nil
    }

    public static func read(_ client: RPCClient) async throws -> GitHubAccess {
        struct Params: Encodable, Sendable { var refresh = true }
        return try await client.call("forge.status", Params())
    }

    /// The daemon hands the token to `gh`. Nothing of it stays in this app.
    public static func signIn(_ client: RPCClient, token: String, host: String) async throws {
        struct Params: Encodable, Sendable { var token: String; var host: String? }
        try await client.send("forge.setToken", Params(token: token, host: host.isEmpty ? nil : host))
    }

    public static func signOut(_ client: RPCClient, host: String) async throws {
        struct Params: Encodable, Sendable { var host: String }
        try await client.send("forge.logout", Params(host: host))
    }
}
