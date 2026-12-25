import Foundation

/// One connection to the daemon, shared by any number of calls at the same time. Responses may arrive in any order;
/// each is matched by request id. When the connection ends, every waiting call fails with ConnectionClosedError and
/// `notifications` finishes: a client is never reused, a reconnect makes a new one.
public actor RPCClient {
    private enum Pending {
        case call(CheckedContinuation<Data, Error>)
        case stream(AsyncThrowingStream<StreamEvent, Error>.Continuation)
    }

    private let transport: any WireTransport
    private var pending: [String: Pending] = [:]
    private var nextID = 0
    private var closed: (any Error)?
    private let outbox: AsyncStream<String>.Continuation
    private let outgoing: AsyncStream<String>
    private var tasks: [Task<Void, Never>] = []
    /// When the daemon last said anything.
    private var lastHeard = ContinuousClock.now

    /// Every notification of this connection, in order. For one consumer.
    public nonisolated let notifications: AsyncStream<DaemonNotification>
    private let notify: AsyncStream<DaemonNotification>.Continuation

    public init(transport: any WireTransport) {
        self.transport = transport
        (outgoing, outbox) = AsyncStream.makeStream()
        (notifications, notify) = AsyncStream.makeStream()
    }

    deinit { transport.close() }

    /// Starts reading and writing. Call once.
    public func start() {
        guard tasks.isEmpty, closed == nil else { return }
        let transport = transport
        let outgoing = outgoing
        // One writer, so messages leave in the order the actor queued them: keystrokes must not overtake each other.
        tasks.append(Task { [weak self] in
            for await text in outgoing {
                do { try await transport.send(text) } catch {
                    await self?.fail(error)
                    return
                }
            }
        })
        tasks.append(Task { [weak self] in
            while !Task.isCancelled {
                do {
                    let data = try await transport.receive()
                    guard let self else { return }
                    await self.handle(data)
                } catch {
                    await self?.fail(error)
                    return
                }
            }
        })
    }

    public func close() {
        shutDown(ConnectionClosedError(reason: "The connection was closed."))
    }

    /// Calls a method that answers once.
    public func call<P: Encodable & Sendable, R: Decodable & Sendable>(
        _ method: String, _ params: P, as type: R.Type = R.self
    ) async throws -> R {
        let id = makeID()
        let raw = try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { (c: CheckedContinuation<Data, Error>) in
                begin(id, .call(c), method, params)
            }
        } onCancel: {
            Task { await self.cancel(id) }
        }
        return try Wire.decoder().decode(ResultBox<R>.self, from: raw).result
    }

    /// Calls a method whose result does not matter, only that it succeeded.
    public func send<P: Encodable & Sendable>(_ method: String, _ params: P) async throws {
        let _: Ignored = try await call(method, params)
    }

    /// Calls a list method. Go encodes an empty list as `null`.
    public func list<P: Encodable & Sendable, R: Decodable & Sendable>(
        _ method: String, _ params: P, of type: R.Type = R.self
    ) async throws -> [R] {
        let rows: [R]? = try await call(method, params)
        return rows ?? []
    }

    /// Calls a method that emits events before its answer. The sequence ends when the daemon answers, and throws when
    /// the answer is an error. Dropping it detaches: the daemon is told to cancel this request, nothing else.
    public func stream<P: Encodable & Sendable>(_ method: String, _ params: P) -> AsyncThrowingStream<StreamEvent, Error> {
        let id = makeID()
        let (events, c) = AsyncThrowingStream<StreamEvent, Error>.makeStream()
        c.onTermination = { [weak self] reason in
            guard case .cancelled = reason else { return }
            Task { await self?.cancel(id) }
        }
        begin(id, .stream(c), method, params)
        return events
    }

    /// Ends the connection when the daemon says nothing for too long. A network that is gone, or a Mac that slept, says
    /// so by silence only. Any answer counts, an error too.
    func watch(every pause: Duration, patience: Duration) async {
        while closed == nil, !Task.isCancelled {
            guard (try? await Task.sleep(for: pause)) != nil else { return }
            let asked = ContinuousClock.now
            if lastHeard.advanced(by: pause) > asked { continue }
            let question = Task { try? await self.send("workspace.list", NoParams()) }
            while closed == nil, lastHeard < asked, ContinuousClock.now < asked + patience {
                guard (try? await Task.sleep(for: min(pause, .milliseconds(250)))) != nil else { break }
            }
            question.cancel()
            if closed == nil, !Task.isCancelled, lastHeard < asked { shutDown(ConnectionClosedError(reason: "The daemon does not answer any more.")) }
        }
    }

    // MARK: - Internals

    private func makeID() -> String {
        nextID += 1
        return String(nextID)
    }

    private func begin<P: Encodable>(_ id: String, _ entry: Pending, _ method: String, _ params: P) {
        if let closed {
            finish(entry, throwing: closed)
            return
        }
        do {
            let text = try encode(RequestEnvelope(id: id, method: method, params: params))
            pending[id] = entry
            outbox.yield(text)
        } catch {
            finish(entry, throwing: error)
        }
    }

    private func encode<P: Encodable>(_ envelope: RequestEnvelope<P>) throws -> String {
        String(decoding: try JSONEncoder().encode(envelope), as: UTF8.self)
    }

    private func cancel(_ id: String) {
        guard let entry = pending.removeValue(forKey: id) else { return }
        if let text = try? encode(RequestEnvelope(id: nil, method: "task.cancel", params: CancelParams(id: id))) {
            outbox.yield(text)
        }
        finish(entry, throwing: CancellationError())
    }

    private func handle(_ data: Data) {
        lastHeard = .now
        // A message that cannot be read must not take the connection down.
        guard let head = try? JSONDecoder().decode(EnvelopeHead.self, from: data) else { return }
        switch (head.id, head.event) {
        case (nil, .notification(let topic, let seq)):
            notify.yield(DaemonNotification(topic: topic, seq: seq, raw: data))
        case (let id?, .stream(let name)):
            if case .stream(let c) = pending[id] { c.yield(StreamEvent(name: name, raw: data)) }
        case (let id?, _):
            guard let entry = pending.removeValue(forKey: id) else { return }
            if let error = head.error {
                finish(entry, throwing: error)
                return
            }
            switch entry {
            case .call(let c): c.resume(returning: data)
            case .stream(let c): c.finish()
            }
        default:
            return
        }
    }

    private func finish(_ entry: Pending, throwing error: Error) {
        switch entry {
        case .call(let c): c.resume(throwing: error)
        case .stream(let c): c.finish(throwing: error)
        }
    }

    private func fail(_ error: Error) {
        // What the user can do something about keeps its kind.
        // A request may have reached the daemon, and only its answer got lost.
        shutDown(error as? ConnectError ?? ConnectionClosedError(reason: "The connection to the daemon was lost, so its answer is not known. Check whether it was done before you try again. (\(error.localizedDescription))"))
    }

    private func shutDown(_ reason: any Error) {
        guard closed == nil else { return }
        closed = reason
        let waiting = pending
        pending = [:]
        for entry in waiting.values { finish(entry, throwing: reason) }
        outbox.finish()
        notify.finish()
        transport.close()
        for task in tasks { task.cancel() }
    }
}
