import Foundation
import Observation

/// The daemon on this Mac as the app shows it, and what the user can do with it.
@MainActor
@Observable
public final class LocalDaemon {
    public enum Action: Equatable, Sendable { case start, install, restart, takeOver }

    public private(set) var status: DaemonStatus?
    /// The version inside of this app. Nil when there is none.
    public private(set) var bundled: DaemonVersion?
    public private(set) var running: Action?
    public private(set) var error: String?

    @ObservationIgnored public private(set) var daemon: ManagedDaemon
    @ObservationIgnored private var hasLookedInside = false
    @ObservationIgnored private var hasTriedToStart = false

    public init(_ daemon: ManagedDaemon) { self.daemon = daemon }

    /// Looks after another port from now on.
    public func use(_ daemon: ManagedDaemon) {
        self.daemon = daemon
        (status, error) = (nil, nil)
    }

    public func refresh() async {
        if !hasLookedInside, let program = daemon.bundled {
            hasLookedInside = true
            bundled = await daemon.version(of: program)
        }
        let daemon = daemon
        let new = await daemon.status()
        if daemon === self.daemon { status = new }
    }

    /// Returns true when it went well.
    @discardableResult
    public func run(_ action: Action) async -> Bool {
        guard running == nil else { return false }
        (running, error) = (action, nil)
        defer { running = nil }
        do {
            switch action {
            case .start: try await daemon.start()
            case .install: try await daemon.install()
            case .restart: try await daemon.restart()
            case .takeOver: try await daemon.takeOver()
            }
        } catch { self.error = error.localizedDescription }
        await refresh()
        return error == nil
    }

    public func dismissError() { error = nil }

    /// Starts the installed daemon when nothing runs, once for each time the app opens. It never installs or replaces one.
    /// Returns true when it did.
    public func startIfNeeded() async -> Bool {
        await refresh()
        guard !hasTriedToStart else { return false }
        hasTriedToStart = true
        guard let status, status.owner == .none, status.canStart else { return false }
        return await run(.start)
    }

    /// The turns that end when the running daemon does. Nil when it does not say.
    public func runningTurns() async -> Int? { await daemon.runningTurns() }

    /// The daemon that the apps look after is older than the one inside of this app.
    public var isUpdateOffered: Bool {
        guard let status, status.owner == .ours, let bundled, let version = status.version else { return false }
        return version.isOlder(than: bundled)
    }

    /// A build from a branch may change the database in a way that a released sMind does not know yet.
    public var isBundledUnreleased: Bool { bundled.map { !$0.isRelease } ?? false }
}

/// Whether an agent's program is there and signed in, as the daemon finds when it asks.
public struct ProviderCheck: Equatable, Sendable {
    public enum State: Equatable, Sendable { case ready, notInstalled, signedOut, failed(String) }
    public var state: State

    init(ok: Bool, detail: String) {
        func says(_ words: String...) -> Bool { words.contains { detail.contains($0) } }
        state = ok ? .ready
            : says("executable file not found", "not found on PATH", "binary not found") ? .notInstalled
            : says("not signed in", "no account configured") ? .signedOut : .failed(detail)
    }

    public static let guide = URL(string: "https://www.spacingmind.com/docs/providers")!
}

/// Which agents can start a run. Asked once per connection, since each answer takes the daemon a moment.
@MainActor
@Observable
public final class AgentHealth {
    public private(set) var checks: [String: ProviderCheck] = [:]
    @ObservationIgnored private var asked: Set<String> = []
    @ObservationIgnored private var round = 0

    public init() {}

    public enum Readiness { case ready, none, unknown }

    /// `none` only once all were asked, and none that merely failed to answer is among them.
    public func readiness(of providers: [Provider]) -> Readiness {
        let states = providers.map { checks[$0.id]?.state }
        if states.contains(.ready) { return .ready }
        return states.isEmpty || states.contains { if case .failed = $0 { true } else { $0 == nil } } ? .unknown : .none
    }

    public func ready(of providers: [Provider]) -> [Provider] { providers.filter { checks[$0.id]?.state == .ready } }

    /// One line about agents of which none is ready.
    public func summary(of providers: [Provider]) -> String {
        let states = providers.map { checks[$0.id]?.state }
        let waiting = states.count { $0 == nil }, missing = states.count { $0 == .notInstalled }
        if waiting == states.count { return "Checking your agents…" }
        let signedOut = states.count - waiting - missing
        var parts = ["No agent is signed in"]
        if signedOut > 0 { parts.append(signedOut == 1 ? "1 needs a sign-in" : "\(signedOut) need a sign-in") }
        if missing > 0 { parts.append("\(missing) not installed") }
        if waiting > 0 { parts.append("\(waiting) still checking") }
        return parts.joined(separator: " · ")
    }

    /// Asks about the ones that were not asked yet.
    public func ensure(_ options: RunOptions) {
        let round = round
        for provider in options.providers where asked.insert(provider.id).inserted {
            Task {
                let check = await options.check(provider)
                if round == self.round { checks[provider.id] = check }
            }
        }
    }

    public func reset() {
        round += 1
        (checks, asked) = ([:], [])
    }
}

extension RunOptions {
    /// Asks the daemon about one provider. This can take some seconds.
    public func check(_ provider: Provider) async -> ProviderCheck {
        struct Params: Encodable, Sendable { var provider: String }
        struct Reply: Decodable, Sendable { var ok: Bool; var detail: String? }
        do {
            guard let client else { throw ConnectionClosedError(reason: "Not connected to the daemon.") }
            let reply: Reply = try await client.call("provider.test", Params(provider: provider.id))
            return ProviderCheck(ok: reply.ok, detail: reply.detail ?? "")
        } catch { return ProviderCheck(ok: false, detail: error.localizedDescription) }
    }
}
