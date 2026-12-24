import Foundation

/// A tool server as a run has it.
public struct RunToolServer: Decodable, Equatable, Sendable {
    public var name: String
    public var transport: String
    public var status: String
    public var reason: String?

    public var isActive: Bool { status == "active" }
    public var state: String {
        isActive ? "Active" : "Not active: " + (["transport_unsupported": "the agent cannot use its kind of connection", "command_not_found": "its program was not found",
                                                 "provider_unsupported": "the agent has no support for it yet", "failed_to_start": "it did not start"][reason ?? ""] ?? "no reason given")
    }
}

/// Something that an agent lets the user change while it runs, such as how long it thinks.
public struct RunOption: Decodable, Identifiable, Equatable, Sendable {
    public struct Choice: Decodable, Identifiable, Equatable, Sendable {
        public var value: String
        public var name: String
        public var description: String?
        public var id: String { value }
    }
    public var configId: String
    public var name: String
    public var description: String?
    public var category: String?
    public var type: String
    var currentValue: JSONValue?
    public var options: [Choice]?
    public var id: String { configId }

    public var value: String {
        // Some agents answer a change in the shape that they got it: a kind with its value.
        switch currentValue?["value"] ?? currentValue {
        case .string(let text): text
        case .bool(let isOn): isOn ? "true" : "false"
        default: ""
        }
    }
    public var isSwitch: Bool { type == "boolean" }
    /// Its permission mode.
    public var isMode: Bool { category == "mode" }
}

@MainActor
public struct RunControls {
    let client: RPCClient
    public init(_ client: RPCClient) { self.client = client }
    private struct Answer: Decodable, Sendable { var options: [RunOption]? }

    public func options(of run: String) async throws -> [RunOption] {
        struct Of: Encodable, Sendable { var runId: String }
        return try await client.call("run.listConfigOptions", Of(runId: run), as: Answer.self).options ?? []
    }

    public func set(_ option: String, to value: String, in run: String) async throws -> [RunOption] {
        struct Change: Encodable, Sendable { var runId, configId, value: String }
        return try await client.call("run.setConfigOption", Change(runId: run, configId: option, value: value), as: Answer.self).options ?? []
    }
}

/// Whether the daemon reaches the computers of an agent's maker.
public struct ProviderHost: Decodable, Identifiable, Equatable, Sendable {
    public var host: String
    public var provider: String?
    public var state: String
    public var since: Date?
    public var lastErr: String?
    public var id: String { host }
    public var isFine: Bool { state == "ok" }
    public var name: String { provider.flatMap { $0.isEmpty || $0 == host ? nil : "\($0) (\(host))" } ?? host }

    /// Empty while nothing has ever failed, and from an older daemon.
    @MainActor
    public static func all(_ client: RPCClient) async -> [ProviderHost] {
        struct Health: Decodable, Sendable { var connectivity: Lossy<[ProviderHost]>? }
        return (try? await client.call("run.health", NoParams(), as: Health.self))?.connectivity?.value ?? []
    }
}
