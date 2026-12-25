import Foundation
#if canImport(FoundationNetworking)
import FoundationNetworking
import Glibc
#endif

/// Where the daemon that the sMind apps look after lives. The Tauri app and this one share it, so that both know the
/// same daemon as theirs and never start a second one.
public struct DaemonLayout: Equatable, Sendable {
    public var folder: URL

    public init(folder: URL) { self.folder = folder }

    public static var shared: DaemonLayout {
        let base = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first ?? FileManager.default.homeDirectoryForCurrentUser
        return DaemonLayout(folder: base.appendingPathComponent("dev.spacingmind.desktop/managed-daemon"))
    }

    public var binary: URL { folder.appendingPathComponent("bin/smind") }
    public var log: URL { folder.appendingPathComponent("smind.log") }
    var record: URL { folder.appendingPathComponent("managed.json") }
}

/// The process the apps started last, as the Tauri app writes it.
struct DaemonRecord: Codable, Equatable, Sendable {
    var pid: Int32
    var version: String
    var installedAt: String
    var exePath: String
}

/// "1.2.3", or a development build, which no other version is compared with.
public struct DaemonVersion: Equatable, Sendable {
    public var text: String
    private var numbers: [Int]?
    /// The release that a build from a branch came after: "0.29.5-dev+abc" is newer than 0.29.5.
    private var base: [Int]?

    /// The first release that sends every event this app follows, and that refuses a database of a newer sMind. An older
    /// one would open it and could damage it.
    public static let oldest = DaemonVersion("0.25.0")

    public init(_ text: String) {
        let plain = text.trimmingCharacters(in: .whitespacesAndNewlines)
        self.text = plain.hasPrefix("v") ? String(plain.dropFirst()) : plain
        let parts = self.text.split(separator: ".", omittingEmptySubsequences: false).map { Int($0) }
        numbers = parts.count == 3 && parts.allSatisfy { $0 != nil } ? parts.compactMap { $0 } : nil
        let first = self.text.prefix { $0 != "-" && $0 != "+" }.split(separator: ".").map { Int($0) }
        base = first.count == 3 && first.allSatisfy { $0 != nil } ? first.compactMap { $0 } : nil
    }

    public var isRelease: Bool { numbers != nil }

    /// A build without a number is someone's own and counts as new.
    public var isTooOld: Bool { base.map { $0.lexicographicallyPrecedes(Self.oldest.base ?? []) } ?? false }

    /// False unless both are releases.
    public func isOlder(than other: DaemonVersion) -> Bool {
        guard let numbers, let theirs = other.numbers else { return false }
        return numbers.lexicographicallyPrecedes(theirs)
    }
}

public struct DaemonStatus: Equatable, Sendable {
    public enum Owner: Equatable, Sendable {
        /// Nothing listens on the port.
        case none
        /// The daemon the apps started.
        case ours
        /// A daemon someone started another way. Never touched without a clear yes.
        case someoneElses
        /// Not a daemon that could be taken over: another program, a tunnel, or one that a system service looks after.
        case untouchable(String)
    }

    public var owner = Owner.none
    /// It answers.
    public var isReachable = false
    public var version: DaemonVersion?
    /// The apps' own copy is on disk.
    public var isInstalled = false
    /// The last start failed because a newer sMind has already changed the database.
    public var isTooOldForDatabase = false
    /// What the apps' own copy calls itself.
    public var installed: DaemonVersion?
    /// It must not be started: this app cannot use it, and it might damage the database.
    public var isInstalledTooOld: Bool { installed?.isTooOld == true }
    public var canStart: Bool { isInstalled && !isTooOldForDatabase && !isInstalledTooOld }
    /// The running one cannot serve this app.
    public var isRunningTooOld: Bool { isReachable && version?.isTooOld == true }
    /// Why this app cannot use the daemon that is here, in words.
    public var obstacle: String? {
        if isRunningTooOld, let version {
            return "The daemon that runs here (\(version.text)) is too old for this app, which needs \(DaemonVersion.oldest.text) or newer."
        }
        guard case .none = owner, isInstalled, !isReachable else { return nil }
        if isTooOldForDatabase { return DaemonError.tooOldForDatabase.localizedDescription }
        return installed.flatMap { $0.isTooOld ? DaemonError.tooOldForApp($0).localizedDescription : nil }
    }
    var pid: Int32?
    var path: String?
}

public enum DaemonError: Error, Equatable, Sendable, LocalizedError {
    case failed(String)
    case tooOldForDatabase
    case tooOldForApp(DaemonVersion)

    public var errorDescription: String? {
        switch self {
        case .failed(let text): text
        case .tooOldForDatabase: "This database was already changed by a newer sMind, so this daemon cannot open it. Install the newer version."
        case .tooOldForApp(let version): "The installed daemon (\(version.text)) is too old for this app, which needs \(DaemonVersion.oldest.text) or newer. It was not started, because it could damage a newer database. Update it first."
        }
    }
}

/// Installs, starts and replaces the daemon on this computer. The daemon outlives the app.
public actor ManagedDaemon {
    public nonisolated let layout: DaemonLayout
    /// The copy inside of this app. Nil for a build without one.
    public nonisolated let bundled: URL?
    private let port: Int
    private let environment: [String: String]
    private var loginPath: LoginPath?
    /// How a daemon that this app started ended, by process.
    private var ended: [Int32: Int32] = [:]
    /// The installed program's version, and which file it was asked of.
    private var installed: (file: [String], version: DaemonVersion?)?
    /// Opens a connection to the running daemon.
    private let connect: @Sendable () async throws -> RPCClient

    static let startMark = "smind: managed daemon starting"
    static let tooNewMark = "smind: schema too new:"
    static let tooNewCode: Int32 = 78
    /// Its own shutdown drains connections and ends its turns first.
    static let stopGrace: Duration = .seconds(20)

    public init(layout: DaemonLayout = .shared, bundled: URL?, port: Int = Endpoint.default.port, environment: [String: String] = ProcessInfo.processInfo.environment, connect: (@Sendable () async throws -> RPCClient)? = nil) {
        self.layout = layout
        self.connect = connect ?? { try await DaemonLink(SavedConnection(local: port)).connect() }
        self.bundled = bundled.flatMap { url in
            let size = (try? FileManager.default.attributesOfItem(atPath: url.path))?[.size] as? Int
            return (size ?? 0) > 0 ? url : nil
        }
        self.port = port
        self.environment = environment
    }

    // MARK: - State

    private struct Health: Decodable, Sendable { var service: String?; var version: String?; var managedBy: String? }

    private func health(on targetPort: Int? = nil) async -> Health? {
        guard let url = URL(string: "http://127.0.0.1:\(targetPort ?? port)/healthz") else { return nil }
        var request = URLRequest(url: url, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: 2)
        request.httpShouldHandleCookies = false
        guard let (data, response) = try? await URLSession.shared.data(for: request), (response as? HTTPURLResponse)?.statusCode == 200 else { return nil }
        return (try? JSONDecoder().decode(Health.self, from: data)) ?? Health()
    }

    private func portOwner(on targetPort: Int? = nil) async -> Int32? {
        let tool = ["/usr/sbin/lsof", "/usr/bin/lsof"].first { FileManager.default.isExecutableFile(atPath: $0) } ?? "/usr/sbin/lsof"
        let found = try? await Command.run(tool, ["-nP", "-tiTCP:\(targetPort ?? port)", "-sTCP:LISTEN"])
        return found?.output.split(separator: "\n").first.flatMap { Int32($0.trimmingCharacters(in: .whitespaces)) }
    }

    private func path(of pid: Int32) async -> String? {
        #if canImport(Darwin)
        let found = try? await Command.run("/bin/ps", ["-p", String(pid), "-o", "comm="])
        return found?.output.split(separator: "\n").first.map { $0.trimmingCharacters(in: .whitespaces) }
        #else
        return try? FileManager.default.destinationOfSymbolicLink(atPath: "/proc/\(pid)/exe")
        #endif
    }

    private func record() -> DaemonRecord? {
        (try? Data(contentsOf: layout.record)).flatMap { try? JSONDecoder().decode(DaemonRecord.self, from: $0) }
    }

    private func keep(_ pid: Int32, _ version: String, _ path: String) throws {
        let record = DaemonRecord(pid: pid, version: version, installedAt: String(Int(Date().timeIntervalSince1970)), exePath: path)
        try FileManager.default.createDirectory(at: layout.folder, withIntermediateDirectories: true)
        try JSONEncoder().encode(record).write(to: layout.record, options: .atomic)
    }

    public func status() async -> DaemonStatus {
        async let health = health()
        async let pid = portOwner()
        var status = DaemonStatus()
        status.isInstalled = FileManager.default.isExecutableFile(atPath: layout.binary.path)
        if status.isInstalled { status.installed = await installedVersion() }
        status.isTooOldForDatabase = Self.saysTooNew(logTail())
        status.pid = await pid
        let answer = await health
        status.isReachable = answer != nil
        status.version = answer?.version.nonEmpty.map(DaemonVersion.init)
        if let pid = status.pid {
            status.path = await path(of: pid)
            if let by = answer?.managedBy.nonEmpty {
                status.owner = .untouchable("\(["launchd": "launchd", "systemd": "systemd", "docker": "Docker"][by] ?? by) looks after this daemon and would start it again. Use `smind service` to manage it.")
            } else if let record = record(), record.pid == pid, status.path == nil || status.path == record.exePath {
                status.owner = .ours
            } else if (status.path as NSString?)?.lastPathComponent == "smind" {
                status.owner = .someoneElses
            } else {
                status.owner = .untouchable("\((status.path as NSString?)?.lastPathComponent ?? "Another program") uses port \(port).")
            }
        } else if status.isReachable {
            status.owner = .untouchable("Something answers on port \(port), but it does not run as this user.")
        }
        return status
    }

    private func installedVersion() async -> DaemonVersion? {
        let facts = try? FileManager.default.attributesOfItem(atPath: layout.binary.path)
        let file = [facts?[.modificationDate], facts?[.size], facts?[.systemFileNumber]].map { "\($0 ?? "")" }
        if let installed, installed.file == file { return installed.version }
        let version = await version(of: layout.binary)
        installed = (file, version)
        return version
    }

    /// The turns that end when the running daemon does. Nil when it does not say.
    public func runningTurns() async -> Int? {
        struct ByStatus: Encodable, Sendable { var status: String }
        guard let client = try? await connect() else { return nil }
        await client.start()
        let limit = Task {
            try await Task.sleep(for: .seconds(5))
            await client.close()
        }
        defer { limit.cancel() }
        let running = try? await client.list("run.list", ByStatus(status: "running"), of: RunSummary.self)
        await client.close()
        return running?.count
    }

    /// Never starts a program that this app could not use. It would also open the database.
    private func refuseOld(_ status: DaemonStatus) throws {
        if let version = status.installed, version.isTooOld { throw DaemonError.tooOldForApp(version) }
    }

    private func logTail() -> String {
        guard let file = try? FileHandle(forReadingFrom: layout.log) else { return "" }
        defer { try? file.close() }
        let size = (try? file.seekToEnd()) ?? 0
        try? file.seek(toOffset: size > 65_536 ? size - 65_536 : 0)
        return String(decoding: (try? file.readToEnd()) ?? Data(), as: UTF8.self)
    }

    /// Only the last run counts: an older one may have failed before an update.
    static func saysTooNew(_ log: String) -> Bool {
        let last = log.range(of: startMark, options: .backwards).map { log[$0.upperBound...] } ?? log[...]
        return last.contains(tooNewMark)
    }

    /// What a daemon program calls itself. Nil when it does not run.
    public nonisolated func version(of binary: URL) async -> DaemonVersion? {
        guard let found = try? await Command.run(binary.path, ["version"]), found.status == 0 else { return nil }
        return found.output.split(whereSeparator: \.isWhitespace).lazy.map { DaemonVersion(String($0)) }.first { $0.isRelease || $0.text.hasPrefix("dev") || $0.text.contains("-dev") }
    }

    // MARK: - Actions

    /// Starts the installed daemon, when nothing uses the port.
    public func start() async throws {
        let status = await status()
        guard case .none = status.owner else { throw refusal(status) }
        guard status.isInstalled else { throw DaemonError.failed("No daemon is installed yet.") }
        try refuseOld(status)
        try await launch()
    }

    /// Puts this app's daemon in place of the installed one and starts it. What runs in the old one ends.
    public func install() async throws {
        guard let bundled else { throw DaemonError.failed("This build of the app has no daemon inside.") }
        let status = await status()
        switch status.owner {
        case .none, .ours: break
        default: throw refusal(status)
        }
        // First the copy, so that a full disk leaves the old one running.
        let new = layout.binary.appendingPathExtension("new")
        let files = FileManager.default
        try files.createDirectory(at: layout.binary.deletingLastPathComponent(), withIntermediateDirectories: true)
        try? files.removeItem(at: new)
        try files.copyItem(at: bundled, to: new)
        try files.setAttributes([.posixPermissions: 0o755], ofItemAtPath: new.path)
        #if canImport(Darwin)
        // A downloaded app hands its quarantine mark to the copy.
        _ = try? await Command.run("/usr/bin/xattr", ["-d", "com.apple.quarantine", new.path])
        #endif
        if status.owner == .ours { try await stop(status) }
        guard rename(new.path, layout.binary.path) == 0 else { throw DaemonError.failed("The daemon could not be written to \(layout.binary.path).") }
        try await launch()
    }

    public func restart() async throws {
        let status = await status()
        guard status.isInstalled else { throw DaemonError.failed("No daemon is installed yet.") }
        try refuseOld(status)
        switch status.owner {
        case .none: break
        case .ours: try await stop(status)
        default: throw refusal(status)
        }
        try await launch()
    }

    /// From now on the running daemon counts as the apps' own. It keeps running.
    public func takeOver() async throws {
        let status = await status()
        guard status.owner == .someoneElses, let pid = status.pid, let path = status.path else { throw refusal(status) }
        try keep(pid, status.version?.text ?? "unknown", path)
    }

    private func refusal(_ status: DaemonStatus) -> DaemonError {
        switch status.owner {
        case .untouchable(let why): .failed(why)
        case .someoneElses: .failed("A daemon that this app did not start already runs on port \(port). Stop it, or take it over first.")
        case .ours: .failed("The daemon already runs.")
        case .none: .failed("No daemon runs on port \(port).")
        }
    }

    /// Asks it to end and waits. Kills it only when that takes too long.
    private func stop(_ status: DaemonStatus) async throws {
        // Asked again right before: a process id can pass to another program.
        guard let pid = status.pid, await portOwner() == pid, await path(of: pid) == status.path else {
            throw DaemonError.failed("The daemon changed meanwhile. Try again.")
        }
        for (signal, limit) in [(SIGTERM, Self.stopGrace), (SIGKILL, .seconds(3))] {
            kill(pid, signal)
            let end = ContinuousClock.now + limit
            while ContinuousClock.now < end {
                if ended[pid] != nil || kill(pid, 0) != 0 { return }
                try await Task.sleep(for: .milliseconds(50))
            }
        }
        throw DaemonError.failed("The old daemon does not end (process \(pid)).")
    }

    private func launch() async throws {
        let login: LoginPath
        if let loginPath { login = loginPath } else { login = await LoginPath.resolve(environment) }
        loginPath = login
        var environment = environment
        environment["PATH"] = login.path
        environment["SMIND_PATH_SOURCE"] = "native app, \(login.source)"
        try FileManager.default.createDirectory(at: layout.folder, withIntermediateDirectories: true)
        if !FileManager.default.fileExists(atPath: layout.log.path) {
            _ = FileManager.default.createFile(atPath: layout.log.path, contents: nil, attributes: [.posixPermissions: 0o600])
        }
        if let file = try? FileHandle(forWritingTo: layout.log) {
            _ = try? file.seekToEnd()
            try? file.write(contentsOf: Data("\(Self.startMark)\n".utf8))
            try? file.close()
        }
        let listenPort = Self.configuredPort(environment: environment)
        let pid = try Command.detach(layout.binary.path, ["serve"], environment: environment, log: layout.log.path)
        ended[pid] = nil
        Thread.detachNewThread { [weak self] in
            var state: Int32 = 0
            while waitpid(pid, &state, 0) == -1, errno == EINTR {}
            let code = state & 0x7F == 0 ? state >> 8 & 0xFF : -1
            Task { [weak self] in await self?.noted(pid, code) }
        }
        // A first start creates the database, and an update may change it.
        let end = ContinuousClock.now + .seconds(20)
        while ContinuousClock.now < end {
            if let code = ended[pid] {
                if code == Self.tooNewCode || Self.saysTooNew(logTail()) { throw DaemonError.tooOldForDatabase }
                let last = logTail().split(separator: "\n").suffix(3).filter { !$0.contains(Self.startMark) }.joined(separator: "\n")
                throw DaemonError.failed("The daemon ended right away.\(last.isEmpty ? "" : "\n\(last)")")
            }
            if let answer = await health(on: listenPort), await portOwner(on: listenPort) == pid {
                try keep(pid, answer.version ?? "unknown", layout.binary.path)
                guard listenPort == port else {
                    throw DaemonError.failed("The daemon runs on port \(listenPort), as its settings say, but this app looks for it on port \(port). Change one of the two.")
                }
                return
            }
            try await Task.sleep(for: .milliseconds(150))
        }
        throw DaemonError.failed("The daemon started but does not answer. Its log: \(layout.log.path)")
    }

    /// The port `smind serve` actually binds on loopback: `SMIND_LISTEN` if set, else `server.listen` or `server.port`
    /// from `<SMIND_HOME>/config.yaml`, else the default port.
    static func configuredPort(environment: [String: String]) -> Int {
        let config = TokenSource.defaultHome(environment: environment).appendingPathComponent("config.yaml")
        let yaml = (try? String(contentsOf: config, encoding: .utf8)) ?? ""
        return configuredPort(yaml: yaml, environment: environment)
    }

    static func configuredPort(yaml: String, environment: [String: String] = [:]) -> Int {
        if let listen = environment["SMIND_LISTEN"]?.trimmingCharacters(in: .whitespacesAndNewlines), !listen.isEmpty {
            return port(fromListen: listen) ?? Endpoint.default.port
        }
        var inServer = false
        var serverIndent: Int?
        var listenPort: Int?
        var explicitPort: Int?
        for raw in yaml.split(omittingEmptySubsequences: false, whereSeparator: \.isNewline) {
            let line = String(raw)
            let trimmed = line.trimmingCharacters(in: .whitespaces)
            if trimmed.isEmpty || trimmed.hasPrefix("#") { continue }
            let indent = line.prefix(while: { $0 == " " || $0 == "\t" }).count
            if indent == 0 {
                let head = stripComment(trimmed).trimmingCharacters(in: .whitespaces)
                inServer = head == "server:"
                serverIndent = nil
                continue
            }
            guard inServer else { continue }
            if serverIndent == nil { serverIndent = indent }
            guard indent == serverIndent, let colon = trimmed.firstIndex(of: ":") else { continue }
            let key = trimmed[..<colon].trimmingCharacters(in: .whitespaces)
            let value = unquote(stripComment(String(trimmed[trimmed.index(after: colon)...])).trimmingCharacters(in: .whitespaces))
            if key == "listen", !value.isEmpty {
                listenPort = port(fromListen: value)
            } else if key == "port", let n = Int(value), (1...65535).contains(n) {
                explicitPort = n
            }
        }
        return listenPort ?? explicitPort ?? Endpoint.default.port
    }

    private static func stripComment(_ text: String) -> String {
        var quote: Character?
        for (index, ch) in zip(text.indices, text) {
            if let q = quote {
                if ch == q { quote = nil }
            } else if ch == "\"" || ch == "'" {
                quote = ch
            } else if ch == "#" {
                return String(text[..<index])
            }
        }
        return text
    }

    private static func unquote(_ text: String) -> String {
        guard text.count >= 2, let first = text.first, first == text.last, first == "\"" || first == "'" else { return text }
        return String(text.dropFirst().dropLast())
    }

    private static func port(fromListen value: String) -> Int? {
        guard let colon = value.lastIndex(of: ":") else { return nil }
        guard let n = Int(value[value.index(after: colon)...]), (1...65535).contains(n) else { return nil }
        return n
    }

    private func noted(_ pid: Int32, _ code: Int32) { ended[pid] = code }
}

/// The PATH of the user's login shell. An app opened from the Finder has almost none, and the daemon could not find the
/// agents' programs with it.
struct LoginPath: Equatable, Sendable {
    var path: String
    var source: String

    static func resolve(_ environment: [String: String], limit: Duration = .seconds(4)) async -> LoginPath {
        let inherited = environment["PATH"] ?? ""
        if let shell = environment["SHELL"], FileManager.default.isExecutableFile(atPath: shell) {
            let mark = "__SMIND_PATH_\(UUID().uuidString.replacingOccurrences(of: "-", with: ""))__"
            let script = "echo \(mark); /usr/bin/printenv PATH || printenv PATH; echo \(mark)"
            // The shell may fail at the end of a profile and still have told the path.
            let told = try? await Command.run(shell, ["-ilc", script], environment: environment, limit: limit)
            let parts = told?.output.components(separatedBy: mark) ?? []
            if parts.count >= 3, let path = parts[1].split(separator: "\n").last(where: { $0.contains("/") }) {
                return LoginPath(path: merged(String(path), inherited), source: "PATH from login shell")
            }
        }
        let home = environment["HOME"] ?? NSHomeDirectory()
        let node = home + "/.nvm/versions/node"
        let newest = (try? FileManager.default.contentsOfDirectory(atPath: node))?.max { $0.compare($1, options: .numeric) == .orderedAscending }
        let usual = ["\(home)/.local/bin", "/opt/homebrew/bin", "/usr/local/bin"] + (newest.map { ["\(node)/\($0)/bin"] } ?? [])
        return LoginPath(path: merged(inherited, usual.filter { FileManager.default.fileExists(atPath: $0) }.joined(separator: ":")), source: "PATH from the usual folders")
    }

    static func merged(_ first: String, _ second: String) -> String {
        var seen: [Substring] = []
        for part in first.split(separator: ":") + second.split(separator: ":") where !seen.contains(part) { seen.append(part) }
        return seen.joined(separator: ":")
    }
}

/// Runs other programs.
enum Command {
    struct Result: Sendable { var status: Int32; var output: String }

    /// Runs to the end, or is killed when that takes too long.
    static func run(_ path: String, _ arguments: [String], environment: [String: String]? = nil, limit: Duration = .seconds(5)) async throws -> Result {
        let process = Process()
        process.executableURL = URL(fileURLWithPath: path)
        process.arguments = arguments
        if let environment { process.environment = environment }
        let pipe = Pipe()
        process.standardInput = FileHandle.nullDevice
        process.standardOutput = pipe
        process.standardError = FileHandle.nullDevice
        let box = Running(process)
        try process.run()
        let deadline = ContinuousClock.now + limit
        return await withCheckedContinuation { done in
            Thread.detachNewThread {
                let reader = pipe.fileHandleForReading
                let fd = reader.fileDescriptor
                var data = Data()
                var buffer = [UInt8](repeating: 0, count: 4096)
                while true {
                    let remaining = deadline - ContinuousClock.now
                    guard remaining > .zero else { break }
                    let ms = max(1, min(50, Int32(remaining.components.seconds * 1000 + remaining.components.attoseconds / 1_000_000_000_000_000)))
                    var pfd = pollfd(fd: fd, events: Int16(POLLIN), revents: 0)
                    let ready = poll(&pfd, 1, ms)
                    if ready > 0 {
                        if (pfd.revents & Int16(POLLIN | POLLHUP)) != 0 {
                            let count = read(fd, &buffer, buffer.count)
                            if count > 0 {
                                data.append(contentsOf: buffer[..<count])
                            } else if count == 0 || errno != EINTR {
                                break
                            }
                        } else if (pfd.revents & Int16(POLLERR | POLLNVAL)) != 0 {
                            break
                        }
                    } else if ready == 0 {
                        if !box.process.isRunning { break }
                    } else if errno != EINTR {
                        break
                    }
                }
                try? reader.close()
                if box.process.isRunning { box.kill() }
                box.process.waitUntilExit()
                done.resume(returning: Result(status: box.process.terminationStatus, output: String(decoding: data, as: UTF8.self)))
            }
        }
    }

    private final class Running: @unchecked Sendable {
        let process: Process
        init(_ process: Process) { self.process = process }
        func kill() { if process.isRunning { _ = killProcess(process.processIdentifier, SIGKILL) } }
    }

    private static func killProcess(_ pid: Int32, _ signal: Int32) -> Int32 { kill(pid, signal) }

    /// Starts a program that lives on by itself, in a process group of its own so that no signal to this app reaches it.
    static func detach(_ path: String, _ arguments: [String], environment: [String: String], log: String) throws -> Int32 {
        #if canImport(Darwin)
        var files: posix_spawn_file_actions_t?
        var attributes: posix_spawnattr_t?
        // Nothing this app has open goes along.
        let flags = POSIX_SPAWN_SETPGROUP | POSIX_SPAWN_CLOEXEC_DEFAULT
        #else
        var files = posix_spawn_file_actions_t()
        var attributes = posix_spawnattr_t()
        let flags = Int32(POSIX_SPAWN_SETPGROUP)
        #endif
        posix_spawn_file_actions_init(&files)
        posix_spawnattr_init(&attributes)
        defer {
            posix_spawn_file_actions_destroy(&files)
            posix_spawnattr_destroy(&attributes)
        }
        posix_spawn_file_actions_addopen(&files, 0, "/dev/null", O_RDONLY, 0)
        posix_spawn_file_actions_addopen(&files, 1, log, O_WRONLY | O_CREAT | O_APPEND, 0o600)
        posix_spawn_file_actions_adddup2(&files, 1, 2)
        posix_spawnattr_setflags(&attributes, Int16(flags))
        posix_spawnattr_setpgroup(&attributes, 0)
        var words = ([path] + arguments).map { strdup($0) } + [nil]
        var settings = environment.map { strdup("\($0.key)=\($0.value)") } + [nil]
        defer { for word in words + settings { free(word) } }
        var pid: pid_t = 0
        var failure = posix_spawn(&pid, path, &files, &attributes, &words, &settings)
        // A program that another thread starts right now can hold a file open that was only just written.
        for _ in 0..<40 where failure == ETXTBSY {
            usleep(25_000)
            failure = posix_spawn(&pid, path, &files, &attributes, &words, &settings)
        }
        guard failure == 0 else { throw DaemonError.failed("The daemon could not start: \(String(cString: strerror(failure)))") }
        return pid
    }
}
