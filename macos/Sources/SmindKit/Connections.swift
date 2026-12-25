import Foundation
import Observation
#if canImport(FoundationNetworking)
import FoundationNetworking
import Glibc
#endif

/// A machine that the system's `ssh` reaches, and the daemon's port there.
public struct SSHTarget: Codable, Equatable, Hashable, Sendable {
    public var host: String
    public var port: Int?
    public var daemonPort: Int

    /// Throws what is wrong, in words for the person who typed it.
    public init(host: String, port: String = "", daemonPort: String = "") throws {
        let host = host.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !host.isEmpty else { throw ConnectError.unexpected("Enter the host, such as homelab or user@10.0.0.5.") }
        // A host with a dash in front would be an option to ssh.
        guard !host.contains(where: \.isWhitespace), !host.hasPrefix("-"), !host.contains(where: { $0.unicodeScalars.contains { $0.value < 32 } }) else {
            throw ConnectError.unexpected("This is not a host name.")
        }
        func number(_ text: String, _ name: String) throws -> Int? {
            let text = text.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !text.isEmpty else { return nil }
            guard let number = Int(text), (1...65535).contains(number) else { throw ConnectError.unexpected("The \(name) must be a number from 1 to 65535.") }
            return number
        }
        self.host = host
        self.port = try number(port, "SSH port")
        self.daemonPort = try number(daemonPort, "daemon's port") ?? Endpoint.default.port
    }

    var arguments: (Int) -> [String] {
        { local in
            // No multiplexing: the listener must belong to the process this app started, and end with it.
            let options = [
                "BatchMode=yes", "ConnectTimeout=10", "ExitOnForwardFailure=yes", "ServerAliveInterval=15", "ServerAliveCountMax=3",
                "ControlMaster=no", "ControlPath=none", "ControlPersist=no",
            ]
            return ["-N", "-T"] + options.flatMap { ["-o", $0] } + (port.map { ["-p", String($0)] } ?? [])
                + ["-L", "127.0.0.1:\(local):127.0.0.1:\(daemonPort)", "--", host]
        }
    }
}

/// A daemon this app knows how to reach.
public struct SavedConnection: Codable, Equatable, Identifiable, Sendable {
    public enum Kind: Codable, Equatable, Sendable {
        case local(port: Int)
        case url(String)
        case ssh(SSHTarget)
        /// The pairing itself is a file that only the helper reads.
        case relay(host: String)

        /// For the log, which names no address.
        public var word: String {
            switch self {
            case .local: "local"
            case .url: "url"
            case .ssh: "ssh"
            case .relay: "relay"
            }
        }
    }

    public var id: String
    public var name: String
    public var kind: Kind

    public init(id: String, name: String, kind: Kind) { (self.id, self.name, self.kind) = (id, name, kind) }

    public static let local = SavedConnection(local: Endpoint.default.port)

    /// Its id is the address, which is what this app remembered its choices under before it knew other connections.
    public init(local port: Int) { self.init(id: "127.0.0.1:\(port)", name: "This Mac", kind: .local(port: port)) }

    public init(name: String, endpoint: Endpoint) {
        self.init(id: "url:\(endpoint.address)", name: name.isEmpty ? endpoint.label : name, kind: .url(endpoint.address))
    }

    public init(name: String, ssh: SSHTarget) {
        self.init(id: "ssh:\(ssh.host):\(ssh.port ?? 22):\(ssh.daemonPort)", name: name.isEmpty ? ssh.host : name, kind: .ssh(ssh))
    }

    public var isLocal: Bool { if case .local = kind { true } else { false } }

    public var detail: String {
        switch kind {
        case .local(let port): "127.0.0.1:\(port)"
        case .url(let address): address
        case .ssh(let target): "SSH to \(target.host)" + (target.port.map { " (port \($0))" } ?? "")
        case .relay(let host): "Relay to \(host)"
        }
    }
}

extension ConnectError {
    /// Short reason for the log: names no address, host, device or ssh output.
    public var logWord: String {
        switch self {
        case .notRunning: "not running"
        case .notReachable: "not reachable"
        case .tokenRefused: "token refused"
        case .passwordNeeded: "password needed"
        case .daemonTooOld: "daemon too old"
        case .approvalNeeded: "approval needed"
        case .unexpected: "failed"
        }
    }
}

/// The saved connections, and the one in use.
@MainActor
@Observable
public final class ConnectionList {
    public private(set) var all: [SavedConnection]
    public private(set) var selectedID: String
    @ObservationIgnored private let read: () -> Data?
    @ObservationIgnored private let write: (Data) -> Void

    private struct Saved: Codable { var all: [SavedConnection]; var selected: String }

    /// `local` is where the daemon on this Mac was set to listen before there was a list.
    public init(local: Int = Endpoint.default.port, read: @escaping () -> Data? = { nil }, write: @escaping (Data) -> Void = { _ in }) {
        (self.read, self.write) = (read, write)
        let saved = read().flatMap { try? JSONDecoder().decode(Saved.self, from: $0) }
        var list = saved?.all ?? []
        if !list.contains(where: \.isLocal) { list.insert(SavedConnection(local: local), at: 0) }
        all = list
        selectedID = saved.flatMap { saved in list.contains { $0.id == saved.selected } ? saved.selected : nil } ?? list.first { $0.isLocal }?.id ?? list[0].id
    }

    public var selected: SavedConnection { all.first { $0.id == selectedID } ?? .local }
    public var local: SavedConnection { all.first(where: \.isLocal) ?? .local }

    private func keep() { if let data = try? JSONEncoder().encode(Saved(all: all, selected: selectedID)) { write(data) } }

    /// Adds it, or puts it in the place of the same one.
    public func add(_ connection: SavedConnection) {
        if let index = all.firstIndex(where: { $0.id == connection.id }) { all[index] = connection } else { all.append(connection) }
        keep()
    }

    public func rename(_ id: String, to name: String) {
        let name = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !name.isEmpty, let index = all.firstIndex(where: { $0.id == id }) else { return }
        all[index].name = name
        keep()
    }

    /// The daemon on this Mac moved to another port.
    public func setLocal(port: Int) {
        let new = SavedConnection(local: port)
        if let index = all.firstIndex(where: \.isLocal) {
            if selectedID == all[index].id { selectedID = new.id }
            all[index] = new
        }
        keep()
    }

    /// The one on this Mac always stays, and so does the one in use.
    public func remove(_ id: String) {
        guard id != selectedID else { return }
        all.removeAll { $0.id == id && !$0.isLocal }
        keep()
    }

    public func select(_ id: String) {
        guard all.contains(where: { $0.id == id }) else { return }
        selectedID = id
        keep()
    }
}

/// An address being typed. What was found there and the password belong to that address and to no other.
public struct AddressEntry: Equatable, Sendable {
    public var address = "" {
        didSet { if address != oldValue { (password, probe) = ("", nil) } }
    }
    public var password = ""
    public var probe: DaemonProbe?

    public init() {}
}

/// What answers at an address, asked before it is saved.
public struct DaemonProbe: Equatable, Sendable {
    public static let noPasswordMessage = "This daemon has no password. It only answers programs on its own machine: set a password there, or connect over SSH."

    public var isDaemon: Bool
    public var version: String?
    public var needsPassword: Bool

    public static func ask(_ endpoint: Endpoint, session: URLSession = .shared) async throws -> DaemonProbe {
        struct Health: Decodable { var service: String?; var version: String?; var authRequired: Bool? }
        var request = URLRequest(url: endpoint.url(path: "/healthz"), cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: 6)
        request.httpShouldHandleCookies = false
        guard let (data, _) = try? await session.data(for: request) else {
            throw ConnectError.unexpected("Nothing answers at \(endpoint.label). Check the address, and that the daemon runs and listens there.")
        }
        let health = try? JSONDecoder().decode(Health.self, from: data)
        return DaemonProbe(isDaemon: health?.service == "smind", version: health?.version, needsPassword: health?.authRequired == true)
    }

    /// Gives a password for a session token.
    public static func logIn(_ endpoint: Endpoint, password: String, session: URLSession = .shared) async throws -> String {
        struct Body: Encodable { var password: String }
        struct Reply: Decodable { var token: String?; var retryAfterSeconds: Int? }
        var request = URLRequest(url: endpoint.url(path: "/api/login"), timeoutInterval: 20)
        request.httpMethod = "POST"
        request.httpShouldHandleCookies = false
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        request.httpBody = try JSONEncoder().encode(Body(password: password))
        guard let (data, response) = try? await session.data(for: request) else { throw ConnectError.notReachable(endpoint.label) }
        let reply = try? JSONDecoder().decode(Reply.self, from: data)
        switch (response as? HTTPURLResponse)?.statusCode {
        case 200:
            guard let token = reply?.token.nonEmpty else { throw ConnectError.unexpected("The daemon did not give a session.") }
            return token
        case 401: throw ConnectError.passwordNeeded("Wrong password.")
        case 429: throw ConnectError.passwordNeeded("Too many tries. Wait \(reply?.retryAfterSeconds.map { "\($0) seconds" } ?? "a moment").")
        case 403: throw ConnectError.unexpected(Self.noPasswordMessage)
        case let status: throw ConnectError.unexpected("The daemon answered with status \(status ?? 0).")
        }
    }
}

/// The way to one daemon: it opens tunnels and holds the session, and gives a fresh client for each try.
/// A session or a password lives only as long as the app.
public actor DaemonLink {
    public nonisolated let connection: SavedConnection
    private let helper: RelayHelper?
    private let tokens: TokenSource
    private var session: String?
    private var password: String?
    private var tunnel: SSHTunnel?
    private let sshProgram: String
    private let probe: Probe
    private let socket: Socket

    typealias Probe = @Sendable (Endpoint) async throws -> DaemonProbe
    /// Opens a socket with a token. The flag says that the token came from a password.
    typealias Socket = @Sendable (Endpoint, String, Bool) async throws -> any WireTransport

    public init(_ connection: SavedConnection, helper: RelayHelper? = nil, session: String? = nil) {
        self.init(connection, helper: helper, session: session, tokens: TokenSource(), sshProgram: "/usr/bin/ssh") {
            WebSocketTransport(url: $0.socketURL, token: $1, needsPassword: $2)
        }
    }

    init(
        _ connection: SavedConnection,
        helper: RelayHelper?,
        session: String? = nil,
        tokens: TokenSource,
        sshProgram: String,
        probe: @escaping Probe = { try await DaemonProbe.ask($0) },
        socket: @escaping Socket
    ) {
        self.socket = socket
        self.probe = probe
        self.connection = connection
        self.helper = helper
        self.tokens = tokens
        self.session = session
        self.sshProgram = sshProgram
    }

    private func endpoint() async throws -> Endpoint {
        switch connection.kind {
        case .local(let port): return Endpoint(host: Endpoint.default.host, port: port)
        case .url(let address): return try Endpoint(address: address)
        case .ssh(let target):
            if let tunnel, tunnel.isOpen { return tunnel.endpoint }
            tunnel?.close()
            let new = try await SSHTunnel.open(target, program: sshProgram)
            tunnel = new
            return new.endpoint
        case .relay: throw ConnectError.unexpected("A relay connection has no address.")
        }
    }

    public func connect() async throws -> RPCClient {
        if case .relay = connection.kind {
            guard let helper else { throw ConnectError.unexpected("This build of the app cannot use a relay.") }
            return RPCClient(transport: try await helper.connect(connection.id, password: password))
        }
        let endpoint = try await endpoint()
        let token: String
        if let session { token = session } else if case .url = connection.kind, !endpoint.isLoopback {
            let found = try await probe(endpoint)
            guard found.isDaemon else { throw ConnectError.unexpected("Something answers at \(endpoint.label), but it is not sMind.") }
            guard found.needsPassword else { throw ConnectError.unexpected(DaemonProbe.noPasswordMessage) }
            throw ConnectError.passwordNeeded(nil)
        } else {
            token = try await tokens.token(for: endpoint, readsFile: connection.isLocal)
        }
        return RPCClient(transport: try await socket(endpoint, token, session != nil))
    }

    /// Keeps what the password opens. The next try uses it.
    public func logIn(_ password: String) async throws {
        if case .relay = connection.kind { return self.password = password }
        session = try await DaemonProbe.logIn(endpoint(), password: password)
    }

    /// The daemon no longer takes the session or password it was given.
    public func forgetLogin() { (session, password) = (nil, nil) }

    public func close() {
        tunnel?.close()
        tunnel = nil
    }
}

/// `ssh -N -L` as a child of this app.
public final class SSHTunnel: @unchecked Sendable {
    let endpoint: Endpoint
    private let process: Process

    private static let open = OpenTunnels()

    /// For when the app quits: a child would live on without it.
    public static func closeAll() { open.all.forEach { $0.terminate() } }

    private final class OpenTunnels: @unchecked Sendable {
        private let lock = NSLock()
        private var processes: [Process] = []
        var all: [Process] { lock.withLock { processes.filter(\.isRunning) } }
        func add(_ process: Process) { lock.withLock { processes = processes.filter(\.isRunning) + [process] } }
    }

    var isOpen: Bool { process.isRunning }

    private init(_ process: Process, _ port: Int) {
        self.process = process
        endpoint = Endpoint(host: "127.0.0.1", port: port)
    }

    func close() { if process.isRunning { process.terminate() } }
    deinit { close() }

    static func open(_ target: SSHTarget, program: String, limit: Duration = .seconds(12)) async throws -> SSHTunnel {
        let port = try freePort()
        let process = Process()
        process.executableURL = URL(fileURLWithPath: program)
        process.arguments = target.arguments(port)
        let said = SpokenText()
        let pipe = Pipe()
        process.standardInput = FileHandle.nullDevice
        process.standardOutput = FileHandle.nullDevice
        process.standardError = pipe
        said.follow(pipe)
        do { try process.run() } catch { throw ConnectError.unexpected("The ssh program could not start.") }
        open.add(process)
        let tunnel = SSHTunnel(process, port)
        let end = ContinuousClock.now + limit
        while ContinuousClock.now < end {
            guard process.isRunning else {
                for _ in 0..<50 where !said.hasEnded { try? await Task.sleep(for: .milliseconds(10)) }
                let words = said.text
                throw ConnectError.unexpected(words.isEmpty ? "ssh ended with status \(process.terminationStatus)." : "ssh: \(words)")
            }
            if await listens(port) {
                // Another program could have taken the port in between. It must never get a token.
                guard try await owner(of: port) == process.processIdentifier else { throw ConnectError.unexpected("Another program took the tunnel's port. Try again.") }
                return tunnel
            }
            try await Task.sleep(for: .milliseconds(50))
        }
        tunnel.close()
        throw ConnectError.unexpected("ssh to \(target.host) took too long.")
    }

    private static func owner(of port: Int) async throws -> Int32? {
        let tool = ["/usr/sbin/lsof", "/usr/bin/lsof"].first { FileManager.default.isExecutableFile(atPath: $0) } ?? "/usr/sbin/lsof"
        let owners = Set(try await Command.run(tool, ["-nP", "-tiTCP:\(port)", "-sTCP:LISTEN"]).output.split(separator: "\n").compactMap { Int32($0) })
        return owners.count == 1 ? owners.first : nil
    }

    private static func address(_ port: Int) -> sockaddr_in {
        var address = sockaddr_in()
        address.sin_family = sa_family_t(AF_INET)
        address.sin_port = in_port_t(port).bigEndian
        address.sin_addr.s_addr = inet_addr("127.0.0.1")
        return address
    }

    private static func withSocket<T>(_ port: Int, _ body: (Int32, UnsafePointer<sockaddr>, socklen_t) throws -> T) rethrows -> T {
        #if canImport(Darwin)
        let handle = socket(AF_INET, SOCK_STREAM, 0)
        #else
        let handle = socket(AF_INET, Int32(SOCK_STREAM.rawValue), 0)
        #endif
        defer { _ = Self.closeSocket(handle) }
        var address = address(port)
        return try withUnsafePointer(to: &address) {
            try $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { try body(handle, $0, socklen_t(MemoryLayout<sockaddr_in>.size)) }
        }
    }

    #if canImport(Darwin)
    private static func closeSocket(_ handle: Int32) -> Int32 { Darwin.close(handle) }
    #else
    private static func closeSocket(_ handle: Int32) -> Int32 { Glibc.close(handle) }
    #endif

    private static func listens(_ port: Int) async -> Bool { withSocket(port) { connect($0, $1, $2) == 0 } }

    private static func freePort() throws -> Int {
        try withSocket(0) { handle, address, size in
            guard bind(handle, address, size) == 0 else { throw ConnectError.unexpected("No free port for the tunnel.") }
            var bound = sockaddr_in(), length = size
            _ = withUnsafeMutablePointer(to: &bound) { $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { getsockname(handle, $0, &length) } }
            return Int(UInt16(bigEndian: bound.sin_port))
        }
    }
}

/// The end of what a program said.
final class SpokenText: @unchecked Sendable {
    private let lock = NSLock()
    private var data = Data()
    private var isOver = false

    func follow(_ pipe: Pipe) {
        pipe.fileHandleForReading.readabilityHandler = { [self] file in
            let more = file.availableData
            // At the end the handler would be called again and again.
            if more.isEmpty { file.readabilityHandler = nil }
            lock.withLock {
                data = (data + more).suffix(8192)
                isOver = more.isEmpty
            }
        }
    }

    /// Nothing more comes. The last words can arrive after the program itself is gone.
    var hasEnded: Bool { lock.withLock { isOver } }
    var text: String { String(decoding: lock.withLock { data }, as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines) }
}
