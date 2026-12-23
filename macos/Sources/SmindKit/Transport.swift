import Foundation
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

/// One open socket carrying text messages. `receive` throws once the socket is closed.
public protocol WireTransport: Sendable {
    func send(_ text: String) async throws
    func receive() async throws -> Data
    func close()
}

/// The production transport.
public final class WebSocketTransport: WireTransport {
    /// The daemon caps `run.logs` and `task.diff` at 8 MB before JSON escaping; URLSession's own default is 1 MB and
    /// would drop the connection on a long run.
    static let maximumMessageSize = 64 << 20

    private let task: URLSessionWebSocketTask

    /// The token goes in the Authorization header, never in the URL, so no log or error text can carry it.
    public init(url: URL, token: String, session: URLSession = .shared) {
        var request = URLRequest(url: url)
        request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        task = session.webSocketTask(with: request)
        task.maximumMessageSize = Self.maximumMessageSize
        task.resume()
    }

    public func send(_ text: String) async throws {
        try await task.send(.string(text))
    }

    public func receive() async throws -> Data {
        switch try await task.receive() {
        case .data(let data): return data
        case .string(let text): return Data(text.utf8)
        @unknown default: return Data()
        }
    }

    public func close() {
        task.cancel(with: .normalClosure, reason: nil)
    }
}
