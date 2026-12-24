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
    /// The token came from a password, so a refusal means that it is asked for again.
    private let needsPassword: Bool

    /// The token goes in the Authorization header, never in the URL, so no log or error text can carry it.
    public init(url: URL, token: String, needsPassword: Bool = false, session: URLSession = .shared) {
        self.needsPassword = needsPassword
        var request = URLRequest(url: url)
        request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        task = session.webSocketTask(with: request)
        task.maximumMessageSize = Self.maximumMessageSize
        task.resume()
    }

    public func send(_ text: String) async throws {
        do { try await task.send(.string(text)) } catch { throw reason(error) }
    }

    private func reason(_ error: Error) -> Error {
        guard needsPassword, (task.response as? HTTPURLResponse)?.statusCode == 401 else { return error }
        return ConnectError.passwordNeeded("The session has ended. Enter the password again.")
    }

    public func receive() async throws -> Data {
        do {
            switch try await task.receive() {
            case .data(let data): return data
            case .string(let text): return Data(text.utf8)
            @unknown default: return Data()
            }
        } catch { throw reason(error) }
    }

    public func close() {
        task.cancel(with: .normalClosure, reason: nil)
    }
}
