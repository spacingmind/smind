import Foundation
@testable import SmindKit
#if canImport(FoundationNetworking)
import FoundationNetworking
import Glibc
#endif

/// A real daemon with its own home, and the repository's scripted ACP agent. Both are Go programs built beforehand:
///
///     go build -o /tmp/smind ./cmd/smind
///     go build -o /tmp/fakeagent ./internal/taskrunner/fakeagent
///     SMIND_TEST_DAEMON=/tmp/smind SMIND_TEST_AGENT=/tmp/fakeagent swift test
final class LiveDaemon: @unchecked Sendable {
    static let daemonPath = ProcessInfo.processInfo.environment["SMIND_TEST_DAEMON"]
    /// Fills a home with learned skills.
    static let seedPath = ProcessInfo.processInfo.environment["SMIND_TEST_SEED"]
    static let agentPath = ProcessInfo.processInfo.environment["SMIND_TEST_AGENT"]
    static var isAvailable: Bool { daemonPath != nil && agentPath != nil }

    let endpoint: Endpoint
    let root: URL
    private var process: Process?
    private var beside: [Process] = []
    private var exited = DispatchSemaphore(value: 0)

    init(isSeeded: Bool = false, hasFleet: Bool = false) throws {
        root = FileManager.default.temporaryDirectory.appendingPathComponent("smindkit-\(UUID().uuidString)")
        endpoint = Endpoint(host: "127.0.0.1", port: Int.random(in: 20000...60000))
        try FileManager.default.createDirectory(at: home, withIntermediateDirectories: true)
        try FileManager.default.createDirectory(at: repo, withIntermediateDirectories: true)
        if isSeeded {
            let seed = Process()
            (seed.executableURL, seed.arguments, seed.standardOutput) = (URL(fileURLWithPath: Self.seedPath!), ["-home", home.path], FileHandle.nullDevice)
            let ended = try Self.run(seed)
            ended.wait()
        }
        try """
        server:
          listen: \(endpoint.label)
        providers:
          custom:
            - id: fake
              label: Fake agent
              command: \(Self.agentPath!)
            - id: asker
              label: Asking agent
              command: \(Self.agentPath!)
              args: [elicit=form]
        \(hasFleet ? "fleet:\n  enabled: true" : "")
        \(isSeeded ? "learning:\n  enabled: true" : "")
        """.write(to: home.appendingPathComponent("config.yaml"), atomically: true, encoding: .utf8)
        try git("init", "-q", "-b", "main")
        try git("config", "user.name", "t")
        try git("config", "user.email", "t@example.com")
        try git("-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "init")
    }

    var home: URL { root.appendingPathComponent("home") }
    var repo: URL { root.appendingPathComponent("repo") }

    func start() async throws {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: Self.daemonPath!)
        p.arguments = ["serve"]
        var environment = ProcessInfo.processInfo.environment
        environment["SMIND_HOME"] = home.path
        environment["SHELL"] = "/bin/sh"
        p.environment = environment
        p.standardOutput = FileHandle.nullDevice
        p.standardError = FileHandle.nullDevice
        exited = try Self.run(p)
        process = p
        for _ in 0..<200 {
            if (try? await TokenSource(home: home).token(for: endpoint)) != nil { return }
            try await Task.sleep(for: .milliseconds(100))
        }
        throw ConnectError.notRunning(endpoint.label)
    }

    /// Stops it hard, as a crash would.
    func kill() {
        guard let process else { return }
        self.process = nil
        guard process.isRunning else { return }
        Foundation.kill(process.processIdentifier, SIGKILL)
        exited.wait()
    }

    func cleanUp() {
        kill()
        for p in beside where p.isRunning { Foundation.kill(p.processIdentifier, SIGKILL) }
        try? FileManager.default.removeItem(at: root)
    }

    /// A way to this daemon as the app would have it.
    func link(_ connection: SavedConnection, helper: RelayHelper? = nil, ssh: String = "/usr/bin/ssh") -> DaemonLink {
        DaemonLink(connection, helper: helper, tokens: TokenSource(home: home), sshProgram: ssh) { endpoint, token, needsPassword in
            #if os(Linux)
            try SocketTransport(endpoint: endpoint, token: token)
            #else
            WebSocketTransport(url: endpoint.socketURL, token: token, needsPassword: needsPassword)
            #endif
        }
    }

    /// Runs the daemon's program with its home and returns what it prints.
    func command(_ arguments: String..., input: String = "", home: URL? = nil) async throws -> String {
        var environment = ProcessInfo.processInfo.environment
        environment["SMIND_HOME"] = (home ?? self.home).path
        environment["SMIND_TEST_INPUT"] = input
        let line = "printf %s \"$SMIND_TEST_INPUT\" | \"$0\" \"$@\" 2>&1"
        return try await Command.run("/bin/sh", ["-c", line, Self.daemonPath!] + arguments, environment: environment, limit: .seconds(60)).output
    }

    func connect() async throws -> RPCClient {
        let token = try await TokenSource(home: home).token(for: endpoint)
        return RPCClient(transport: try transport(token))
    }

    /// Starts the daemon's program once more, until this daemon ends. What it prints goes to a file.
    func startBeside(_ arguments: [String], home: URL, log: URL) throws {
        try Data().write(to: log)
        let p = Process()
        p.executableURL = URL(fileURLWithPath: Self.daemonPath!)
        p.arguments = arguments
        var environment = ProcessInfo.processInfo.environment
        environment["SMIND_HOME"] = home.path
        p.environment = environment
        let output = try FileHandle(forWritingTo: log)
        (p.standardOutput, p.standardError) = (output, output)
        _ = try Self.run(p)
        beside.append(p)
    }

    private func transport(_ token: String) throws -> any WireTransport {
        #if os(Linux)
        try SocketTransport(endpoint: endpoint, token: token)
        #else
        WebSocketTransport(url: endpoint.socketURL, token: token)
        #endif
    }

    /// Starts a program and returns what is signalled when it ends. Not `waitUntilExit`: that runs the current run loop,
    /// and on the main thread, inside an async test, it can wait forever for an exit that already happened.
    private static func run(_ p: Process) throws -> DispatchSemaphore {
        let ended = DispatchSemaphore(value: 0)
        p.terminationHandler = { _ in ended.signal() }
        try p.run()
        return ended
    }

    func git(_ arguments: String..., in folder: URL? = nil) throws {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/usr/bin/env")
        p.arguments = ["git", "-C", (folder ?? repo).path] + arguments
        try Self.run(p).wait()
        guard p.terminationStatus == 0 else { throw ConnectError.unexpected("git \(arguments) failed") }
    }
}

#if os(Linux)
/// A bare WebSocket client for a daemon on this machine. The libcurl most Linux distributions ship has no WebSocket
/// support, so URLSessionWebSocketTask cannot connect there. macOS tests use the app's own transport.
final class SocketTransport: WireTransport, @unchecked Sendable {
    private let fd: Int32
    private let queue = DispatchQueue(label: "socket.read")
    private let lock = NSLock()
    private var isClosed = false

    init(endpoint: Endpoint, token: String) throws {
        fd = socket(AF_INET, Int32(SOCK_STREAM.rawValue), 0)
        var address = sockaddr_in()
        address.sin_family = sa_family_t(AF_INET)
        address.sin_port = in_port_t(endpoint.port).bigEndian
        address.sin_addr.s_addr = inet_addr(endpoint.host)
        let status = withUnsafePointer(to: &address) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                Glibc.connect(fd, $0, socklen_t(MemoryLayout<sockaddr_in>.size))
            }
        }
        guard status == 0 else { throw URLError(.cannotConnectToHost) }
        try write(Data("""
        GET /ws HTTP/1.1\r
        Host: \(endpoint.label)\r
        Upgrade: websocket\r
        Connection: Upgrade\r
        Sec-WebSocket-Version: 13\r
        Sec-WebSocket-Key: AAAAAAAAAAAAAAAAAAAAAA==\r
        Authorization: Bearer \(token)\r
        \r

        """.utf8))
        var head = Data()
        while head.suffix(4) != Data("\r\n\r\n".utf8) { head += try read(1) }
        guard head.starts(with: Data("HTTP/1.1 101".utf8)) else { throw URLError(.badServerResponse) }
    }

    deinit { Glibc.close(fd) }

    func send(_ text: String) async throws { try frame(0x81, Data(text.utf8)) }

    func receive() async throws -> Data {
        try await withCheckedThrowingContinuation { c in
            queue.async { c.resume(with: Result { try self.message() }) }
        }
    }

    func close() {
        lock.withLock { isClosed = true }
        shutdown(fd, Int32(SHUT_RDWR))
    }

    private func message() throws -> Data {
        var whole = Data()
        while true {
            let head = try [UInt8](read(2))
            var length = Int(head[1] & 0x7f)
            if length >= 126 { length = try read(length == 126 ? 2 : 8).reduce(0) { $0 << 8 | Int($1) } }
            let body = try read(length)
            switch head[0] & 0x0f {
            case 8: throw URLError(.networkConnectionLost)
            case 9: try frame(0x8a, body)
            case 10: continue
            default:
                whole += body
                if head[0] & 0x80 != 0 { return whole }
            }
        }
    }

    /// A client must mask its frames; a zero mask leaves the bytes as they are.
    private func frame(_ opcode: UInt8, _ body: Data) throws {
        var out = Data([opcode])
        if body.count < 126 {
            out.append(0x80 | UInt8(body.count))
        } else {
            out.append(0x80 | 127)
            out.append(contentsOf: (0..<8).reversed().map { UInt8(truncatingIfNeeded: body.count >> ($0 * 8)) })
        }
        out.append(contentsOf: [0, 0, 0, 0])
        try write(out + body)
    }

    private func read(_ count: Int) throws -> Data {
        var data = Data(count: count)
        var done = 0
        while done < count {
            let n = data.withUnsafeMutableBytes { recv(fd, $0.baseAddress! + done, count - done, 0) }
            guard n > 0 else { throw URLError(.networkConnectionLost) }
            done += n
        }
        return data
    }

    private func write(_ data: Data) throws {
        try lock.withLock {
            guard !isClosed else { throw URLError(.networkConnectionLost) }
            var done = 0
            while done < data.count {
                let n = data.withUnsafeBytes { Glibc.send(fd, $0.baseAddress! + done, data.count - done, Int32(MSG_NOSIGNAL)) }
                guard n > 0 else { throw URLError(.networkConnectionLost) }
                done += n
            }
        }
    }
}
#endif

/// Writes a script. A child does the writing: a file that this process has open could pass to a program that another
/// test starts at that moment, and then nothing may run it.
func makeProgram(_ url: URL, _ text: String) throws {
    let process = Process(), pipe = Pipe()
    process.executableURL = URL(fileURLWithPath: "/bin/sh")
    process.arguments = ["-c", #"cat > "$0.new" && chmod 755 "$0.new" && mv "$0.new" "$0""#, url.path]
    process.standardInput = pipe
    // Not `waitUntilExit`, for the reason that `LiveDaemon.run` gives.
    let ended = DispatchSemaphore(value: 0)
    process.terminationHandler = { _ in ended.signal() }
    try process.run()
    try pipe.fileHandleForWriting.write(contentsOf: Data(text.utf8))
    try pipe.fileHandleForWriting.close()
    ended.wait()
}
