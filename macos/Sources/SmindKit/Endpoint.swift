import Foundation
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

/// Where the daemon listens. The trial only talks to a daemon on this Mac.
public struct Endpoint: Equatable, Sendable {
    public static let `default` = Endpoint(host: "127.0.0.1", port: 4648)

    public var host: String
    public var port: Int

    public init(host: String, port: Int) {
        self.host = host
        self.port = port
    }

    /// Reads what a person types: "4648", "127.0.0.1:4650", "localhost" or "http://127.0.0.1:4648/". Nil for anything
    /// that is not this machine, because the daemon token must never be sent elsewhere.
    public init?(text: String) {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        if let port = Int(trimmed) {
            guard (1...65535).contains(port) else { return nil }
            self.init(host: Self.default.host, port: port)
            return
        }
        guard let parts = URLComponents(string: trimmed.contains("://") ? trimmed : "http://\(trimmed)"),
              parts.scheme == "http", parts.user == nil, parts.password == nil,
              let host = parts.host, ["127.0.0.1", "localhost", "::1", "[::1]"].contains(host)
        else { return nil }
        let port = parts.port ?? Self.default.port
        guard (1...65535).contains(port) else { return nil }
        self.init(host: host.contains("::1") ? "::1" : host, port: port)
    }

    public var label: String { host == "::1" ? "[::1]:\(port)" : "\(host):\(port)" }

    var socketURL: URL { url(scheme: "ws", path: "/ws") }
    var tokenURL: URL { url(scheme: "http", path: "/api/token") }

    private func url(scheme: String, path: String) -> URL {
        // The initializers only accept a loopback host and a valid port, so this always parses.
        URL(string: "\(scheme)://\(label)\(path)")!
    }
}

public enum ConnectError: Error, Equatable, Sendable, LocalizedError {
    case notRunning(String)
    case tokenRefused
    case unexpected(String)

    public var errorDescription: String? {
        switch self {
        case .notRunning(let address):
            "No smind daemon answers at \(address). Start it with `smind serve`, or open the sMind app."
        case .tokenRefused:
            "The daemon did not give this app its access token, and the token file could not be read."
        case .unexpected(let detail): detail
        }
    }
}

/// Finds the daemon token the way the CLI does: ask the daemon, and when it has a password set (it then serves the
/// token to nobody) read the file it wrote for this user.
public struct TokenSource: Sendable {
    public var home: URL

    public init(home: URL = TokenSource.defaultHome()) { self.home = home }

    public static func defaultHome(environment: [String: String] = ProcessInfo.processInfo.environment) -> URL {
        if let home = environment["SMIND_HOME"], !home.isEmpty { return URL(fileURLWithPath: home) }
        return FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent(".smind")
    }

    public func token(for endpoint: Endpoint, session: URLSession = .shared) async throws -> String {
        struct Reply: Decodable { var token: String }
        var request = URLRequest(url: endpoint.tokenURL)
        request.timeoutInterval = 5
        let data: Data
        let response: URLResponse
        do {
            (data, response) = try await session.data(for: request)
        } catch {
            throw ConnectError.notRunning(endpoint.label)
        }
        switch (response as? HTTPURLResponse)?.statusCode {
        case 200:
            guard let reply = try? JSONDecoder().decode(Reply.self, from: data), !reply.token.isEmpty else {
                throw ConnectError.unexpected("The program at \(endpoint.label) is not a smind daemon.")
            }
            return reply.token
        case 403:
            guard let token = fileToken() else { throw ConnectError.tokenRefused }
            return token
        case let status:
            throw ConnectError.unexpected("The daemon at \(endpoint.label) answered with status \(status ?? 0).")
        }
    }

    func fileToken() -> String? {
        guard let text = try? String(contentsOf: home.appendingPathComponent("token"), encoding: .utf8) else { return nil }
        let token = text.trimmingCharacters(in: .whitespacesAndNewlines)
        return token.isEmpty ? nil : token
    }
}
