import Foundation
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

/// Where a daemon listens.
public struct Endpoint: Equatable, Sendable {
    public static let `default` = Endpoint(host: "127.0.0.1", port: 4648)

    public var host: String
    public var port: Int
    /// "http" or "https".
    public var scheme = "http"

    public init(host: String, port: Int) {
        self.host = host
        self.port = port
    }

    /// Reads the address of a daemon anywhere, such as "https://box.example.com". Throws what is wrong with it, without
    /// repeating it: it may hold a password.
    public init(address: String) throws {
        let text = address.trimmingCharacters(in: .whitespacesAndNewlines)
        if RelayHelper.isPairingLink(text) { throw ConnectError.unexpected("This is a pairing link and not an address.") }
        guard let parts = URLComponents(string: text), let scheme = parts.scheme?.lowercased(), ["http", "https"].contains(scheme), let host = parts.host, !host.isEmpty else {
            throw ConnectError.unexpected("Enter an address that starts with http:// or https://, such as http://host:4648.")
        }
        guard parts.user == nil, parts.password == nil else { throw ConnectError.unexpected("Leave the user name and password out of the address.") }
        let port = parts.port ?? (scheme == "https" ? 443 : 80)
        guard (1...65535).contains(port) else { throw ConnectError.unexpected("This port does not exist.") }
        self.init(host: host.trimmingCharacters(in: CharacterSet(charactersIn: "[]")).lowercased(), port: port)
        self.scheme = scheme
        // "%20" in a host is read as a space, and no address can be written with one.
        guard URL(string: "\(self.address)/")?.host != nil, !host.unicodeScalars.contains(where: { CharacterSet.whitespacesAndNewlines.contains($0) || CharacterSet.controlCharacters.contains($0) || "/?#@%\\".unicodeScalars.contains($0) }) else {
            throw ConnectError.unexpected("This is not a host name.")
        }
    }

    public var isLoopback: Bool { host == "localhost" || host.hasSuffix(".localhost") || host == "::1" || host.hasPrefix("127.") && host.split(separator: ".").count == 4 && host.allSatisfy { $0.isNumber || $0 == "." } }
    public var isEncrypted: Bool { scheme == "https" }
    public var address: String { "\(scheme)://\(label)" }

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

    public var label: String { host.contains(":") ? "[\(host)]:\(port)" : "\(host):\(port)" }

    var socketURL: URL { url(path: "/ws", scheme: isEncrypted ? "wss" : "ws") }
    var tokenURL: URL { url(path: "/api/token") }

    func url(path: String, scheme: String? = nil) -> URL {
        // The initializers only accept a host that was read from an address, and a valid port, so this always parses.
        URL(string: "\(scheme ?? self.scheme)://\(label)\(path)")!
    }
}

public enum ConnectError: Error, Equatable, Sendable, LocalizedError {
    case notRunning(String)
    /// The same for a daemon elsewhere.
    case notReachable(String)
    case tokenRefused
    /// Asks the user for the daemon's password, with what was wrong with the last one.
    case passwordNeeded(String?)
    /// It does not know what this app asks for.
    case daemonTooOld
    /// Someone has to let this device in, at the daemon.
    case approvalNeeded(String)
    case unexpected(String)

    public var errorDescription: String? {
        switch self {
        case .notRunning(let address):
            "No smind daemon answers at \(address). Start it with `smind serve`, or open the sMind app."
        case .notReachable(let address): "The daemon at \(address) does not answer."
        case .passwordNeeded(let wrong): wrong ?? "This daemon wants its password."
        case .daemonTooOld: "This daemon is too old for this app, which needs version \(DaemonVersion.oldest.text) or newer."
        case .approvalNeeded(let device): "This Mac waits to be let in. On the daemon's machine, run: smind relay devices approve \(device)"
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

    public func token(for endpoint: Endpoint, readsFile: Bool = true, session: URLSession = .shared) async throws -> String {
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
            // The file on this Mac is no key to another machine's daemon.
            guard readsFile else { throw ConnectError.passwordNeeded(nil) }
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
