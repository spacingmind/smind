import Foundation
import Observation

/// What the model needs from a terminal emulator. SwiftTerm is behind this, so another engine replaces one file.
@MainActor
public protocol TerminalScreen: AnyObject {
    /// Raw PTY output. A character may be split across two calls.
    func feed(_ bytes: Data)
    /// Clears the screen and the scrollback.
    func reset()
    /// Typing goes here from now on.
    func takeKeys()
}

/// One shell. The daemon owns it and this app only attaches: when its tab is hidden or the connection is lost, the shell
/// keeps running.
@MainActor
@Observable
public final class TerminalModel {
    public enum Phase: Equatable, Sendable {
        case idle
        case opening
        case live
        case ended
        case failed(String)
    }

    static let resizeDelay: Duration = .milliseconds(80)

    public let id: String
    public let taskID: Int64
    public private(set) var phase: Phase = .idle

    /// Nil while its tab is hidden: the model then stays detached.
    @ObservationIgnored public weak var screen: (any TerminalScreen)? {
        didSet { if screen !== oldValue { reattach() } }
    }

    @ObservationIgnored private var client: RPCClient?
    @ObservationIgnored private var session: Task<Void, Never>?
    @ObservationIgnored private var input: AsyncStream<String>.Continuation?
    @ObservationIgnored private var resizing: Task<Void, Never>?
    @ObservationIgnored private var size: (cols: Int, rows: Int)?
    /// Typed while the shell is being opened: it goes in once the shell is there.
    @ObservationIgnored private var held = ""
    static let mostHeld = 64 << 10

    private struct ByTask: Encodable, Sendable { var taskId: Int64 }
    private struct ByTerminal: Encodable, Sendable { var terminalId: String }
    private struct Write: Encodable, Sendable { var terminalId: String; var data: String }
    private struct Resize: Encodable, Sendable { var terminalId: String; var cols: Int; var rows: Int }
    private struct Output: Decodable { var data: Data }

    init(id: String, taskID: Int64, client: RPCClient?) {
        self.id = id
        self.taskID = taskID
        self.client = client
    }

    func connected(_ client: RPCClient) {
        self.client = client
        reattach()
    }

    func disconnected() {
        client = nil
        detach()
    }

    public func retry() { reattach() }

    /// Keyboard and paste input, in order. While the shell opens, it waits for it; in any other state there is nowhere to
    /// send it, and the pane says why.
    public func type(_ text: String) {
        if let input {
            input.yield(text)
        } else if phase == .opening, held.utf8.count + text.utf8.count <= Self.mostHeld {
            held += text
        }
    }

    /// The emulator's size changed. Only the size a drag ends on is sent, since each one makes the shell redraw.
    public func resize(cols: Int, rows: Int) {
        guard cols > 0, rows > 0, size?.cols != cols || size?.rows != rows else { return }
        size = (cols, rows)
        resizing?.cancel()
        resizing = Task { [weak self] in
            try? await Task.sleep(for: Self.resizeDelay)
            guard !Task.isCancelled, let self, self.phase == .live, let client = self.client else { return }
            try? await client.send("terminal.resize", Resize(terminalId: self.id, cols: cols, rows: rows))
        }
    }

    // MARK: - Session

    private func detach() {
        session?.cancel()
        session = nil
        input?.finish()
        input = nil
        held = ""
        phase = .idle
    }

    private func reattach() {
        detach()
        guard let client, screen != nil else { return }
        phase = .opening
        session = Task { [weak self] in
            do {
                try await self?.run(client)
            } catch {
                guard let self, !Task.isCancelled, !(error is ConnectionClosedError) else { return }
                self.phase = .failed(error.localizedDescription)
            }
        }
    }

    private func run(_ client: RPCClient) async throws {
        // Silently showing another shell, or starting a new one, would hide that this one ended.
        let all = try await client.list("terminal.list", ByTask(taskId: taskID), of: TerminalSession.self)
        try Task.checkCancellation()
        guard all.contains(where: { $0.id == id && $0.status == "running" }) else {
            phase = .ended
            held = ""
            return
        }
        if let size {
            try? await client.send("terminal.resize", Resize(terminalId: id, cols: size.cols, rows: size.rows))
            try Task.checkCancellation()
        }
        let (keys, keyboard) = AsyncStream<String>.makeStream()
        input = keyboard
        if !held.isEmpty {
            keyboard.yield(held)
            held = ""
        }
        let shell = id
        let writer = Task {
            for await text in keys { try? await client.send("terminal.write", Write(terminalId: shell, data: text)) }
        }
        defer { writer.cancel() }
        phase = .live
        attach: while true {
            // Attaching replays the retained output first, so it always starts from an empty screen.
            screen?.reset()
            for try await event in await client.stream("terminal.attach", ByTerminal(terminalId: id)) {
                // Output that was already on its way when the tab was hidden.
                try Task.checkCancellation()
                switch event.name {
                case "data": screen?.feed(try event.decode(Output.self).data)
                case "resync": continue attach
                default: continue
                }
            }
            break
        }
        try Task.checkCancellation()
        input = nil
        phase = .ended
    }
}

/// The user's own names for shells, for all windows.
@MainActor
@Observable
public final class ShellNames {
    /// Oldest first.
    private var names: [Name]
    private struct Name: Codable { var id, name: String }
    @ObservationIgnored private let memory: Memory
    private static let key = "terminalNames"
    static let most = 100

    public init(memory: Memory = Memory()) {
        self.memory = memory
        names = memory.value(Self.key) ?? []
    }

    public subscript(_ id: String) -> String? { names.first { $0.id == id }?.name }

    public func set(_ name: String, for id: String) {
        let name = name.trimmingCharacters(in: .whitespacesAndNewlines)
        names.removeAll { $0.id == id }
        if !name.isEmpty { names.append(Name(id: id, name: name)) }
        names.removeFirst(max(0, names.count - Self.most))
        memory.set(names, for: Self.key)
    }

    /// Shells belong to one daemon.
    public func forgetDaemon() { names = memory.value(Self.key) ?? [] }
}

/// The shells that have a tab in a window.
@MainActor
@Observable
public final class Shells: DaemonModel {
    @ObservationIgnored private var shells: [String: TerminalModel] = [:]
    @ObservationIgnored private var client: RPCClient?

    private struct ByTask: Encodable, Sendable { var taskId: Int64 }
    private struct ByTerminal: Encodable, Sendable { var terminalId: String }

    public let names: ShellNames

    public init(names: ShellNames = ShellNames()) { self.names = names }

    /// Every running shell of the task.
    public func running(in taskID: Int64) async throws -> [String] {
        guard let client else { throw ConnectionClosedError(reason: "Not connected to the daemon.") }
        return try await client.list("terminal.list", ByTask(taskId: taskID), of: TerminalSession.self).filter { $0.status == "running" }.map(\.id)
    }

    public func shell(_ id: String, in taskID: Int64) -> TerminalModel {
        if let shell = shells[id] { return shell }
        let shell = TerminalModel(id: id, taskID: taskID, client: client)
        shells[id] = shell
        return shell
    }

    /// A running shell of the task that no tab shows, so that none is forgotten. Else a new one.
    public func open(in taskID: Int64, besides shown: Set<String> = [], new: Bool = false) async throws -> String {
        struct Created: Decodable, Sendable { var terminalId: String }
        guard let client else { throw ConnectionClosedError(reason: "Not connected to the daemon.") }
        if !new, let found = try await running(in: taskID).first(where: { !shown.contains($0) }) { return found }
        let created: Created = try await client.call("terminal.create", ByTask(taskId: taskID))
        return created.terminalId
    }

    /// Ends the shell itself, not only this app's view of it.
    public func close(_ id: String) async {
        shells[id]?.disconnected()
        shells[id] = nil
        try? await client?.send("terminal.close", ByTerminal(terminalId: id))
    }

    public func connected(_ client: RPCClient) {
        self.client = client
        for shell in shells.values { shell.connected(client) }
    }

    public func disconnected() {
        client = nil
        for shell in shells.values { shell.disconnected() }
    }

    public func forgetDaemon() {
        for shell in shells.values { shell.disconnected() }
        shells = [:]
    }
}

/// A place in a file, as compilers and test runners print it: "src/a.go:12:3".
public struct FilePlace: Equatable, Sendable {
    /// Relative to the worktree.
    public var path: String
    public var line: Int?
    /// No file this app opens is longer, and a program can print any number.
    static let lastLine = 100_000_000

    /// Nil for a path outside of the worktree, which this app never opens on a program's word.
    public init?(_ text: String, in worktree: String?) {
        let wrapping = " \t\"'`()[]{}<>,;"
        var path = text.trimmingCharacters(in: CharacterSet(charactersIn: wrapping))
        while let last = path.last, (wrapping + ":.").contains(last) { path.removeLast() }
        if path.hasPrefix("file://"), let url = URL(string: path) { path = url.path }
        var numbers: [Int] = []
        while numbers.count < 2, let colon = path.lastIndex(of: ":"), let number = Int(path[path.index(after: colon)...]), (1...Self.lastLine).contains(number) {
            numbers.insert(number, at: 0)
            path = String(path[..<colon])
        }
        if path.hasPrefix("/") {
            guard let root = worktree.map({ $0.hasSuffix("/") ? $0 : $0 + "/" }), path.hasPrefix(root) else { return nil }
            path = String(path.dropFirst(root.count))
        }
        let parts = path.split(separator: "/").filter { $0 != "." }
        guard !parts.isEmpty, !parts.contains(".."), parts[0] != "~", !path.contains("\0") else { return nil }
        self.path = parts.joined(separator: "/")
        line = numbers.first
    }
}
