import Foundation
@testable import SmindKit

/// An in-memory socket. Tests read what the client sent and answer by hand.
final class FakeTransport: WireTransport, @unchecked Sendable {
    struct Sent: Decodable {
        var id: String?
        var method: String
        var params: JSONValue?
    }

    private let incoming: AsyncStream<Data>.Continuation
    private let incomingStream: Box
    private let sentOut: AsyncStream<Sent>.Continuation
    private let sentStream: AsyncStream<Sent>

    /// AsyncStream iterators are single-owner; the client is the only reader.
    private final class Box: @unchecked Sendable {
        var iterator: AsyncStream<Data>.Iterator
        init(_ s: AsyncStream<Data>) { iterator = s.makeAsyncIterator() }
        func next() async -> Data? {
            var it = iterator
            let value = await it.next()
            iterator = it
            return value
        }
    }

    init() {
        let (stream, c) = AsyncStream<Data>.makeStream()
        incomingStream = Box(stream)
        incoming = c
        (sentStream, sentOut) = AsyncStream.makeStream()
    }

    func send(_ text: String) async throws {
        sentOut.yield(try JSONDecoder().decode(Sent.self, from: Data(text.utf8)))
    }

    func receive() async throws -> Data {
        guard let data = await incomingStream.next() else { throw URLError(.networkConnectionLost) }
        return data
    }

    private let stateLock = NSLock()
    private var _isClosed = false
    var isClosed: Bool { stateLock.withLock { _isClosed } }

    func close() {
        stateLock.withLock { _isClosed = true }
        incoming.finish()
    }

    // MARK: - Test side

    func push(_ json: String) { incoming.yield(Data(json.utf8)) }
    func drop() { incoming.finish() }

    /// The next message the client sent.
    func next() async -> Sent {
        for await message in sentStream { return message }
        fatalError("the transport closed before the client sent a message")
    }

    static let later = "later"

    /// Answers every request until its task is cancelled: with the raw result given for it, or with an error.
    /// One that gets `later` waits for the test to answer it.
    func serve(_ result: @Sendable (Sent) -> String?) async {
        for await sent in sentStream {
            guard let id = sent.id else { continue }
            let result = result(sent)
            if result == Self.later { continue }
            let reply = result.map { "\"result\":\($0)" } ?? #""error":{"message":"no"}"#
            push("{\"id\":\"\(id)\",\(reply)}")
        }
    }
}
