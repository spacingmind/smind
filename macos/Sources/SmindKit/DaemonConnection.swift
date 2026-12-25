import Foundation
import Observation

/// Reconnect delays: quick at first, at most 15 s apart.
struct Backoff {
    static let steps: [Duration] = [.milliseconds(500), .seconds(1), .seconds(2), .seconds(4), .seconds(8), .seconds(15)]
    private(set) var attempt = 0

    mutating func next() -> Duration {
        defer { attempt += 1 }
        return Self.steps[min(attempt, Self.steps.count - 1)]
    }

    mutating func reset() { attempt = 0 }
}

/// State read from the daemon: again after each (re)connect, and by its events in between.
@MainActor
public protocol DaemonModel: AnyObject {
    func connected(_ client: RPCClient)
    func disconnected()
    func handle(_ n: DaemonNotification)
    /// Drops what is tied to ids of the daemon this app leaves for another one.
    func forgetDaemon()
}

extension DaemonModel {
    public func handle(_ n: DaemonNotification) {}
}

extension SidebarModel: DaemonModel {}
extension ChatModel: DaemonModel {}
extension GitModel: DaemonModel {}
extension UsageModel: DaemonModel {}

/// Keeps one connection to the daemon alive and tells the models when to read their state again.
@MainActor
@Observable
public final class DaemonConnection {
    public enum Phase: Equatable, Sendable {
        case connecting
        case connected
        /// Not connected; a new try follows by itself.
        case waiting(reason: String)
    }

    public private(set) var phase: Phase = .connecting {
        didSet { if phase != oldValue { onPhase(phase) } }
    }
    /// The live client, nil while not connected. A reconnect replaces it.
    public private(set) var client: RPCClient?

    /// Runs after each (re)connect, once events are subscribed. The daemon does not replay missed events by default,
    /// so every model reads its state again here.
    @ObservationIgnored public var onConnect: (RPCClient) -> Void = { _ in }
    @ObservationIgnored public var onDisconnect: () -> Void = {}
    @ObservationIgnored public var onPhase: (Phase) -> Void = { _ in }
    @ObservationIgnored public var onNotification: (DaemonNotification) -> Void = { _ in }

    static let topics = [
        "task.status", "task.created", "task.updated", "task.archived", "task.deleted",
        "space.created", "space.deleted", "workspace.created", "workspace.deleted",
        "chat.created", "chat.updated", "chat.archived", "chat.queueUpdated",
        "run.status", "permission.pending", "permission.resolved", "question.pending", "question.resolved",
        "provider.updated", "profile.created", "profile.updated", "profile.deleted", "config.updated", "plugin.updated",
        // Asking for this one also makes the daemon look at git from time to time.
        "task.git", "watch.pr", "account.usage", "workspace.clone.progress", "workspace.clone.done", "workspace.clone.failed",
        "inbox.changed", "steward.updated", "validation.updated",
        "account.updated", "account.removed", "mcpServer.created", "mcpServer.updated", "mcpServer.deleted", "automation.updated", "automation.fired",
        "automation.paused", "learnedSkill.changed", "learnedSkill.proposed", "learnedSkill.probe.started", "learnedSkill.probe.finished",
        "learnedSkill.probe.failed", "learning.job", "fleet.hosts.changed", "forge.status", "plugin.event",
    ]
    /// The oldest daemon this app works with does not have these yet.
    static let newTopics = ["memory.changed", "goal.alert"]

    /// A connection that stayed up this long starts the delays over when it drops.
    static let stableAfter: Duration = .seconds(30)

    /// Why the last try failed, when the user can do something about it.
    public private(set) var problem: ConnectError?

    /// The daemon did not take the password or session it was given.
    @ObservationIgnored private let refused: @Sendable () async -> Void
    @ObservationIgnored private let connect: @Sendable () async throws -> RPCClient
    @ObservationIgnored private let sleep: @Sendable (Duration) async throws -> Void
    /// How often a silent daemon is asked, and how long it may take. A big answer on a slow line is silence too.
    @ObservationIgnored private let heartbeat: (pause: Duration, patience: Duration)
    @ObservationIgnored private let handshakeTimeout: Duration
    @ObservationIgnored private var loop: Task<Void, Never>?
    @ObservationIgnored private var pause: Task<Void, Never>?

    public init(
        connect: @escaping @Sendable () async throws -> RPCClient,
        refused: @escaping @Sendable () async -> Void = {},
        heartbeat: (pause: Duration, patience: Duration) = (.seconds(20), .seconds(30)),
        handshakeTimeout: Duration = .seconds(30),
        sleep: @escaping @Sendable (Duration) async throws -> Void = { try await Task.sleep(for: $0) }
    ) {
        self.handshakeTimeout = handshakeTimeout
        self.connect = connect
        self.refused = refused
        self.heartbeat = heartbeat
        self.sleep = sleep
    }

    public convenience init(_ link: DaemonLink) {
        self.init(connect: { try await link.connect() }, refused: { await link.forgetLogin() })
    }

    public func start() {
        guard loop == nil else { return }
        loop = Task { [weak self] in
            var backoff = Backoff()
            while !Task.isCancelled {
                guard let self else { return }
                let started = ContinuousClock.now
                let reason = await self.runOnce()
                if Task.isCancelled { return }
                if ContinuousClock.now - started >= Self.stableAfter { backoff.reset() }
                self.phase = .waiting(reason: reason)
                // A password is only sent once. Until there is another one, a try could only fail again.
                if case .passwordNeeded = self.problem { await self.wait(.seconds(3600)) } else { await self.wait(backoff.next()) }
            }
        }
    }

    /// Ends for good. The handlers go first, so a late callback cannot reach a model that moved on to a new connection.
    public func stop() {
        onConnect = { _ in }
        onDisconnect = {}
        onPhase = { _ in }
        onNotification = { _ in }
        loop?.cancel()
        loop = nil
        pause?.cancel()
        pause = nil
        let old = client
        client = nil
        Task { await old?.close() }
    }

    /// Skips the current delay.
    public func retryNow() { pause?.cancel() }

    /// Drops any live or connecting socket and dials again immediately, keeping the link's login.
    public func reconnect() {
        let wasRunning = loop != nil
        loop?.cancel()
        loop = nil
        pause?.cancel()
        pause = nil
        let active = client
        client = nil
        if let active {
            onDisconnect()
            Task { await active.close() }
        }
        if wasRunning { start() }
    }

    private func wait(_ delay: Duration) async {
        let sleep = sleep
        let task = Task { _ = try? await sleep(delay) }
        pause = task
        await task.value
        pause = nil
    }

    /// Connects and subscribes within `handshakeTimeout`. Does not wait on a hung `connect` that ignores cancellation;
    /// if it returns later, that client is closed.
    private func handshake() async throws -> RPCClient {
        let (connect, topics, newTopics, limit) = (connect, Self.topics, Self.newTopics, handshakeTimeout)
        final class Gate: @unchecked Sendable {
            private let lock = NSLock()
            private var continuation: CheckedContinuation<RPCClient, any Error>?
            private var settled = false
            private var pending: Result<RPCClient, any Error>?

            func attach(_ c: CheckedContinuation<RPCClient, any Error>) {
                let ready: Result<RPCClient, any Error>?
                lock.lock()
                if settled, let pending {
                    ready = pending
                    self.pending = nil
                } else {
                    continuation = c
                    ready = nil
                }
                lock.unlock()
                if let ready { c.resume(with: ready) }
            }

            func finish(_ result: Result<RPCClient, any Error>) -> Bool {
                let c: CheckedContinuation<RPCClient, any Error>?
                lock.lock()
                if settled {
                    lock.unlock()
                    return false
                }
                settled = true
                c = continuation
                continuation = nil
                if c == nil { pending = result }
                lock.unlock()
                c?.resume(with: result)
                return true
            }
        }
        let gate = Gate()
        let attempt = Task.detached {
            let rpc: RPCClient
            do {
                rpc = try await connect()
            } catch {
                _ = gate.finish(.failure(error))
                return
            }
            do {
                try Task.checkCancellation()
                await rpc.start()
                struct Topics: Encodable, Sendable { var topics: [String] }
                try await rpc.send("events.subscribe", Topics(topics: topics))
                for topic in newTopics {
                    try Task.checkCancellation()
                    try? await rpc.send("events.subscribe", Topics(topics: [topic]))
                }
                try Task.checkCancellation()
            } catch {
                await rpc.close()
                if let error = error as? RPCError, error.message.contains("unknown topic") {
                    _ = gate.finish(.failure(ConnectError.daemonTooOld))
                } else {
                    _ = gate.finish(.failure(error))
                }
                return
            }
            if !gate.finish(.success(rpc)) { await rpc.close() }
        }
        let timer = Task.detached {
            try? await Task.sleep(for: limit)
            guard !Task.isCancelled else { return }
            if gate.finish(.failure(ConnectionClosedError(reason: "The daemon did not finish connecting in time."))) {
                attempt.cancel()
            }
        }
        defer { timer.cancel() }
        return try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { continuation in
                gate.attach(continuation)
            }
        } onCancel: {
            attempt.cancel()
            timer.cancel()
            _ = gate.finish(.failure(CancellationError()))
        }
    }

    /// Connects and serves one connection until it ends. Returns why it ended.
    private func runOnce() async -> String {
        phase = .connecting
        let rpc: RPCClient
        do {
            rpc = try await handshake()
        } catch {
            guard !Task.isCancelled else { return "" }
            problem = error as? ConnectError
            if case .passwordNeeded = problem { await refused() }
            return error.localizedDescription
        }
        if Task.isCancelled {
            await rpc.close()
            return ""
        }
        client = rpc
        phase = .connected
        problem = nil
        onConnect(rpc)
        let watch = Task { [heartbeat] in await rpc.watch(every: heartbeat.pause, patience: heartbeat.patience) }
        for await notification in rpc.notifications { onNotification(notification) }
        watch.cancel()
        if client === rpc {
            client = nil
            onDisconnect()
        }
        return "The connection to the daemon was lost."
    }
}
