import Foundation
import Observation

/// Counts what the daemon says has changed, by topic, for pages that read again when it does.
@MainActor
@Observable
public final class Changes: DaemonModel {
    private var counts: [String: Int] = [:]
    /// Another one for every connection.
    public private(set) var connection = 0
    public private(set) var client: RPCClient?

    public init() {}

    /// Changes with every event whose topic starts with one of these, and with every new connection.
    public func count(_ prefixes: [String]) -> Int {
        counts.reduce(connection) { sum, entry in prefixes.contains { entry.key.hasPrefix($0) } ? sum + entry.value : sum }
    }

    /// As if the daemon had said that something changed. For what it does not announce.
    public func poke(_ topic: String) { counts[topic, default: 0] += 1 }

    public func connected(_ client: RPCClient) {
        self.client = client
        connection += 1
    }
    public func disconnected() { client = nil }
    public func forgetDaemon() {}

    public func handle(_ n: DaemonNotification) {
        if n.meansRefetch { connection += 1 } else { counts[n.topic, default: 0] += 1 }
    }
}

/// What a page is doing, by a name for each thing, with what went wrong. The same thing never runs twice at once.
@MainActor
@Observable
public final class Doing {
    public private(set) var busy: Set<String> = []
    public private(set) var errors: [String: String] = [:]
    public var isBusy: Bool { !busy.isEmpty }

    public init() {}

    public func forget(_ name: String) { errors[name] = nil }

    @ObservationIgnored private var reads: [String: Int] = [:]

    /// For what is only read: the newest wins. One that was overtaken or given up says nothing, and holds up nobody.
    public func read<T: Sendable>(_ name: String, _ work: @MainActor () async throws -> T) async -> T? {
        let mine = (reads[name] ?? 0) + 1
        reads[name] = mine
        busy.insert(name)
        defer { if reads[name] == mine { busy.remove(name) } }
        do {
            let value = try await work()
            guard reads[name] == mine, !Task.isCancelled else { return nil }
            errors[name] = nil
            return value
        } catch {
            if reads[name] == mine, !Task.isCancelled, !(error is CancellationError) { errors[name] = error.localizedDescription }
            return nil
        }
    }

    /// True when it went well.
    @discardableResult
    public func run(_ name: String, _ work: @MainActor () async throws -> Void) async -> Bool {
        guard busy.insert(name).inserted else { return false }
        defer { busy.remove(name) }
        errors[name] = nil
        do {
            try await work()
            return true
        } catch is CancellationError {
            return false
        } catch {
            errors[name] = error.localizedDescription
            return false
        }
    }
}

/// What was typed on a page and not saved yet, by daemon and page. It outlives the page: a look at another one, or news
/// from the daemon, takes nothing away.
@MainActor
@Observable
public final class Unsaved {
    private var values: [String: any Sendable] = [:]

    public init() {}

    public func value<T: Sendable>(_ key: String, as type: T.Type = T.self) -> T? { values[key] as? T }

    /// Nil lets go of it.
    public func set<T: Sendable>(_ value: T?, for key: String) { values[key] = value }
}
