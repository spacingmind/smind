import Foundation

/// One of the switches in the daemon's config.yaml that a client may turn.
public struct ConfigSwitch: Decodable, Equatable, Sendable {
    public enum Key: String, Sendable {
        case automations = "automations.enabled", automationsPaused = "automations.paused", plugins = "plugins.enabled"
        case fleet = "fleet.enabled"

        /// What turning it asks first, or nil. The careful way goes at once.
        public func warning(on: Bool) -> String? {
            switch (self, on) {
            case (.automations, true): "Automations then start runs on their schedules without asking you."
            case (.automationsPaused, false): "Automations then start runs again without asking you."
            case (.plugins, true): "The code of installed plugins then runs inside the daemon. Each plugin still needs its own consent."
            case (.fleet, true): "The daemon then opens links to the computers that you paired."
            default: nil
            }
        }
    }

    public var key, value: String
    public var source: String?
    /// It counts only after the daemon was started again.
    public var restart, writable: Bool?
    public var env: String?

    public var isOn: Bool { value == "true" }
    /// An environment variable decides, and the file does nothing.
    public var override: String? { source == "env" ? env : nil }

    public static func read(_ client: RPCClient, _ key: Key) async throws -> ConfigSwitch {
        try await read(client, key.rawValue)
    }

    public static func read(_ client: RPCClient, _ key: String) async throws -> ConfigSwitch {
        struct Params: Encodable, Sendable { var keys: [String] }
        struct Reply: Decodable, Sendable { var keys: [ConfigSwitch] }
        let reply: Reply = try await client.call("config.get", Params(keys: [key]))
        guard let one = reply.keys.first else { throw RPCError(message: "The daemon did not say how it is set.") }
        return one
    }

    public static func set(_ client: RPCClient, _ key: Key, _ isOn: Bool) async throws {
        try await set(client, key.rawValue, isOn)
    }

    public static func set(_ client: RPCClient, _ key: String, _ isOn: Bool) async throws {
        struct Params: Encodable, Sendable { var key: String; var value: Bool }
        try await client.send("config.set", Params(key: key, value: isOn))
    }
}

/// The daemon's own address in the user's Tailscale network.
public struct Tailscale: Decodable, Equatable, Sendable {
    public var enabled: Bool
    public var state: String
    public var address: String?
    public var installed, hasPassword: Bool
    public var connections: Int
    public var locked: String?
    public var canSet: Bool
    public var confirmationRequired: Bool?

    /// The daemon listens on every address already.
    public var isOpenAnyway: Bool { locked == "main" }
    public var url: String? { state == "on" ? address.map { "http://\($0)" } : nil }
    /// Anyone in the network can use the daemon.
    public var isUnguarded: Bool { (state == "on" || isOpenAnyway) && !hasPassword }

    public var text: String {
        if isOpenAnyway { return "The daemon listens on every address already, so devices in your network reach it." }
        return switch state {
        case "unavailable": installed ? "Tailscale does not run on the daemon's computer." : "Tailscale is not installed on the daemon's computer."
        case "waiting": "Waiting for the address…"
        case "on": "Devices in your network reach this daemon without a relay."
        default: "Lets devices in your network reach this daemon without a relay."
        }
    }
}

/// A link that lets another device or browser in.
public struct PairingOffer: Decodable, Equatable, Sendable {
    public var url: String
    public var expiresAt: Date
    public var remaining: Int
    public var warning: String?

    enum CodingKeys: String, CodingKey { case url, expiresAt = "expires_at", remaining, warning }
}

/// For a while the daemon takes new devices without asking.
public struct PairingWindow: Decodable, Equatable, Sendable {
    public var expiresAt: Date
    public var remaining: Int
    enum CodingKeys: String, CodingKey { case expiresAt = "expires_at", remaining }
}

/// A link to a relay that a daemon can wait at. It carries a secret, which is never shown.
public struct RelayLink: Equatable, Sendable {
    public var address, host: String
    public var isSocket = false
    /// Empty when the relay's public certificate is what counts.
    public var fingerprint = ""

    public struct Unreadable: LocalizedError, Equatable { public var errorDescription: String? }

    public init(_ text: String) throws {
        let refusal = Unreadable(errorDescription: "That is not a relay link.")
        let text = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty, text.utf8.count <= 4096, !text.contains("#"), let parts = URLComponents(string: text),
              parts.scheme?.lowercased() == "relay", let name = parts.host, !name.isEmpty, parts.user == nil, parts.password == nil else { throw refusal }
        let port = parts.port ?? 443, id = String(parts.path.drop { $0 == "/" })
        guard (1...65535).contains(port), !id.isEmpty, id.count <= 128, !id.contains("/"), id != ".", id != "..", !id.contains(where: \.isWhitespace) else { throw refusal }
        let items = parts.queryItems ?? []
        guard items.allSatisfy({ ["secret", "fingerprint", "method"].contains($0.name) }) else { throw refusal }
        func values(_ name: String) -> [String] { items.filter { $0.name == name }.map { $0.value ?? "" } }
        func isHex(_ text: String) -> Bool { !text.isEmpty && text.allSatisfy { $0.isASCII && $0.isHexDigit } }
        guard values("secret").count == 1, isHex(values("secret")[0]), values("secret")[0].count % 2 == 0 else { throw Unreadable(errorDescription: "The link has no secret.") }
        let (prints, methods) = (values("fingerprint"), values("method"))
        guard prints.count <= 1, prints.allSatisfy({ isHex($0) && $0.count == 64 }), methods.count <= 1, methods.allSatisfy({ ["grpc", "socket"].contains($0) }) else { throw refusal }
        address = "\(name.contains(":") && !name.hasPrefix("[") ? "[\(name)]" : name):\(port)"
        host = id
        isSocket = methods.first == "socket"
        fingerprint = prints.first?.lowercased() ?? ""
    }
}

/// The ways to the daemon from somewhere else. All of them are only for one who sits at its computer.
public struct RemoteAccess: Sendable {
    /// What the relay knows. None on a daemon that waits at no relay.
    public struct Devices: Equatable, Sendable {
        public var all: [PairedDevice]
        public var window: PairingWindow?
    }

    private struct None: Encodable, Sendable {}
    private struct ID: Encodable, Sendable { var id: String; var label: String? }
    let client: RPCClient

    public init(_ client: RPCClient) { self.client = client }

    public func tailscale() async throws -> Tailscale { try await client.call("daemon.tailscale.get", None()) }

    /// Asks back, by `confirmationRequired`, when that would cut somebody off.
    public func setTailscale(_ isOn: Bool, confirmed: Bool = false) async throws -> Tailscale {
        struct Params: Encodable, Sendable { var enabled, confirmed: Bool }
        return try await client.call("daemon.tailscale.set", Params(enabled: isOn, confirmed: confirmed))
    }

    public func setPassword(_ password: String) async throws {
        struct Params: Encodable, Sendable { var password: String }
        try await client.send("daemon.setPassword", Params(password: password))
    }

    public func devices() async throws -> Devices? {
        struct Reply: Decodable, Sendable { var devices: [PairedDevice]?; var window: PairingWindow? }
        do {
            let reply: Reply = try await client.call("relay.device.list", None())
            return Devices(all: reply.devices ?? [], window: reply.window)
        } catch let error as RPCError where error.isUnknownMethod { return nil }
    }

    public func openWindow() async throws { try await client.send("relay.device.window", None()) }
    public func approve(_ id: String) async throws { try await client.send("relay.device.approve", ID(id: id)) }
    public func revoke(_ id: String) async throws { try await client.send("relay.device.revoke", ID(id: id)) }
    public func rename(_ id: String, to label: String) async throws { try await client.send("relay.device.rename", ID(id: id, label: label)) }

    /// A link for a browser, at the usual address of the web app or at one that the user hosts, or for another Mac.
    public func offer(forBrowser: Bool, at address: String) async throws -> PairingOffer {
        struct Params: Encodable, Sendable { var desktop, web: Bool?; var webUrl: String? }
        return try await client.call("relay.offer.create", forBrowser ? Params(web: true, webUrl: address.isEmpty ? nil : address) : Params(desktop: true))
    }

    /// Links by which another daemon waits at this daemon's relay, over gRPC and over a web socket.
    public func relayLinks(host: String) async throws -> (grpc: String, socket: String) {
        struct Params: Encodable, Sendable { var id: String; var method = "grpc" }
        struct Reply: Decodable, Sendable { var grpcUrl, socketUrl: String }
        let reply: Reply = try await client.call("relay.host.url", Params(id: host))
        return (reply.grpcUrl, reply.socketUrl)
    }

    /// The daemon goes there after its next start.
    public func connect(to link: String) async throws {
        struct Params: Encodable, Sendable { var url: String }
        try await client.send("relay.client.connect", Params(url: link))
    }
}
