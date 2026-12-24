import Foundation
#if !canImport(Darwin)
import Glibc
#endif

/// What a pairing link leads to. Shown before it is saved.
public struct RelayOffer: Decodable, Equatable, Sendable {
    public var id: String
    public var host: String
    public var relay: String
    /// Both ends of the daemon's key, to compare with what the daemon shows.
    public var fingerprint: String
    /// The link names the relay's own certificate.
    public var pinned: Bool
    /// "new", "same" as a saved one, or "changed": another key or certificate than the saved one has.
    public var known: String
}

/// The small Rust program inside of the app that speaks the relay's encrypted protocol. See macos/link.
public struct RelayHelper: Sendable {
    public var program: URL
    /// Pairings and device keys, readable by this user only.
    public var folder: URL

    public init(program: URL, folder: URL) { (self.program, self.folder) = (program, folder) }

    /// A pairing link, by what only such a link has. It holds a secret.
    public static func isPairingLink(_ text: String) -> Bool {
        guard let hash = text.firstIndex(of: "#") else { return false }
        return text[hash...].dropFirst().split(separator: "&").contains { $0.hasPrefix("offer=") }
    }

    /// Reads the link, and saves the pairing when asked to.
    public func read(_ link: String, saving: Bool) async throws -> RelayOffer {
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        let output = try await run([saving ? "add" : "preview", folder.path], input: Data(link.utf8))
        return try JSONDecoder().decode(RelayOffer.self, from: output)
    }

    public func forget(_ id: String) async throws { _ = try await run(["forget", folder.path, id], input: Data()) }

    private func run(_ arguments: [String], input: Data) async throws -> Data {
        let process = Process(), into = Pipe().ignoresLostReader(), out = Pipe(), errors = Pipe()
        process.executableURL = program
        process.arguments = arguments
        (process.standardInput, process.standardOutput, process.standardError) = (into, out, errors)
        do { try process.run() } catch { throw ConnectError.unexpected("The relay helper could not start.") }
        let box = Unchecked(value: (process, into, out, errors))
        return try await withCheckedThrowingContinuation { done in
            Thread.detachNewThread {
                let (process, into, out, errors) = box.value
                // Through standard input: an argument would show in the list of processes.
                try? into.fileHandleForWriting.write(contentsOf: input)
                try? into.fileHandleForWriting.close()
                let output = (try? out.fileHandleForReading.readToEnd()) ?? Data()
                let words = String(decoding: (try? errors.fileHandleForReading.readToEnd()) ?? Data(), as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines)
                process.waitUntilExit()
                if process.terminationStatus == 0 { done.resume(returning: output) } else {
                    done.resume(throwing: ConnectError.unexpected(words.isEmpty ? "The relay helper failed." : words))
                }
            }
        }
    }

    func connect(_ id: String, password: String?) async throws -> RelayTransport {
        let transport = try RelayTransport(program: program, arguments: ["run", folder.path, id])
        do {
            try await transport.open(password: password)
            return transport
        } catch {
            transport.close()
            throw error
        }
    }
}

extension Pipe {
    /// Writing after the reader has gone is an error to handle, and not a signal that ends this app.
    func ignoresLostReader() -> Pipe {
        #if canImport(Darwin)
        _ = fcntl(fileHandleForWriting.fileDescriptor, F_SETNOSIGPIPE, 1)
        #else
        signal(SIGPIPE, SIG_IGN)
        #endif
        return self
    }
}

struct Unchecked<Value>: @unchecked Sendable { var value: Value }

/// Messages through the helper's standard input and output, in the frames that macos/link describes.
final class RelayTransport: WireTransport, @unchecked Sendable {
    struct State: Decodable, Equatable { var state: String; var session: UInt64; var device: String?; var message: String?; var wait: Int? }

    private let process = Process()
    private let input = Pipe().ignoresLostReader()
    private let messages: AsyncThrowingStream<Data, Error>
    private let states: AsyncStream<State>
    // Writing can wait for the helper, so it has a queue of its own.
    private let writing = DispatchQueue(label: "smind.relay.write")

    init(program: URL, arguments: [String]) throws {
        let output = Pipe(), errors = Pipe(), said = SpokenText()
        let (messages, message) = AsyncThrowingStream<Data, Error>.makeStream()
        let (states, state) = AsyncStream<State>.makeStream()
        (self.messages, self.states) = (messages, states)
        process.executableURL = program
        process.arguments = arguments
        (process.standardInput, process.standardOutput, process.standardError) = (input, output, errors)
        said.follow(errors)
        do { try process.run() } catch { throw ConnectError.unexpected("The relay helper could not start.") }
        let box = Unchecked(value: output.fileHandleForReading)
        Thread.detachNewThread {
            let file = box.value
            func read(_ count: Int) -> Data? {
                var all = Data()
                while all.count < count {
                    guard let more = try? file.read(upToCount: count - all.count), !more.isEmpty else { return nil }
                    all += more
                }
                return all
            }
            var session: UInt64?
            while let head = read(4) {
                let length = head.reduce(0) { $0 << 8 | Int($1) }
                guard length > 0, let body = read(length) else { break }
                if body.first == UInt8(ascii: "m") { message.yield(Data(body.dropFirst())) }
                if body.first == UInt8(ascii: "s"), let new = try? JSONDecoder().decode(State.self, from: Data(body.dropFirst())) {
                    state.yield(new)
                    guard new.state == "connected" else {
                        // A short loss is carried over by the helper. Anything else needs the user.
                        if session != nil, !["connecting", "reconnecting"].contains(new.state) { break }
                        continue
                    }
                    // The daemon started over and knows nothing of what this app asked it to send.
                    if let session, session != new.session { break }
                    session = new.session
                }
            }
            for _ in 0..<50 where !said.hasEnded { Thread.sleep(forTimeInterval: 0.01) }
            state.finish()
            message.finish(throwing: ConnectionClosedError(reason: said.text.isEmpty ? "The relay connection ended." : said.text))
        }
    }

    /// Waits until the daemon has let this device in.
    func open(password: String?) async throws {
        // A helper that is gone already has said why, and that is read below.
        if let password { try? await write("p", Data(password.utf8)) }
        let limit = Task { [weak self] in
            try await Task.sleep(for: .seconds(45))
            self?.close()
        }
        defer { limit.cancel() }
        var gave = password != nil
        for await state in states {
            switch state.state {
            case "connected": return
            case "awaitingApproval": throw ConnectError.approvalNeeded(state.device ?? "")
            case "revoked": throw ConnectError.unexpected("This device's access was taken back. Pair it again with a new link.")
            case "passwordRequired":
                // The first ask can come before the password that was given has arrived.
                if gave { gave = false } else { throw ConnectError.passwordNeeded(nil) }
            case "incorrectPassword": throw ConnectError.passwordNeeded("Wrong password.")
            case "passwordLocked": throw ConnectError.passwordNeeded("Too many tries. Wait \(state.wait.map { "\($0) seconds" } ?? "a moment").")
            case "refused": throw ConnectError.unexpected(state.message ?? "The daemon refused this device.")
            default: continue
            }
        }
        do { for try await _ in messages {} } catch { throw ConnectError.unexpected(error.localizedDescription) }
        throw ConnectError.unexpected("The relay does not answer.")
    }

    private func write(_ kind: Character, _ body: Data) async throws {
        let head = withUnsafeBytes(of: UInt32(body.count + 1).bigEndian) { Data($0) }
        let frame = head + Data(String(kind).utf8) + body
        let file = Unchecked(value: input.fileHandleForWriting)
        try await withCheckedThrowingContinuation { (done: CheckedContinuation<Void, Error>) in
            writing.async {
                do { done.resume(returning: try file.value.write(contentsOf: frame)) } catch {
                    done.resume(throwing: ConnectionClosedError(reason: "The relay connection ended."))
                }
            }
        }
    }

    func send(_ text: String) async throws { try await write("m", Data(text.utf8)) }

    func receive() async throws -> Data {
        for try await message in messages { return message }
        throw ConnectionClosedError(reason: "The relay connection ended.")
    }

    func close() { if process.isRunning { process.terminate() } }
    deinit { close() }
}
