import Foundation
import Observation

public struct ToolSet: Decodable, Identifiable, Sendable {
    public let id, title, summary, key: String
    public let enabled, restart: Bool
    public let tools: [String]
    public let loosens: Bool
    public let confirm: String

    public var fallback: ConfigSwitch {
        ConfigSwitch(key: key, value: String(enabled), restart: restart)
    }

    public func warning(on: Bool) -> String? { on && loosens ? confirm : nil }
}

@MainActor @Observable
public final class ToolSets: DaemonModel {
    public private(set) var sets: [ToolSet]?
    public private(set) var unavailable = false
    private var client: RPCClient?
    private var read: Task<Void, Never>?

    public var onChange: (() -> Void)?

    public init() {}

    public func isOn(_ id: String) -> Bool {
        unavailable || sets?.first(where: { $0.id == id })?.enabled == true
    }

    public func connected(_ client: RPCClient) {
        self.client = client
        refresh()
    }

    public func disconnected() {
        read?.cancel()
        client = nil
    }

    public func forgetDaemon() {
        disconnected()
        sets = nil
        unavailable = false
    }

    public func handle(_ n: DaemonNotification) {
        if n.meansRefetch || n.topic.hasPrefix("config.") { refresh() }
    }

    public func refresh() {
        struct Reply: Decodable, Sendable { let sets: [ToolSet] }
        guard let client else { return }
        read?.cancel()
        read = Task {
            let reply: Reply? = try? await client.call("tools.list", NoParams())
            guard !Task.isCancelled else { return }
            // A read that failed keeps what is known; only a daemon that never answered has no sets.
            if let reply { sets = reply.sets }
            unavailable = sets == nil
            onChange?()
        }
    }
}
