import Foundation
import Observation

/// What the model needs from a terminal emulator. SwiftTerm is behind this, so another engine replaces one file.
@MainActor
public protocol TerminalScreen: AnyObject {
    /// Raw PTY output. A character may be split across two calls.
    func feed(_ bytes: Data)
    /// Clears the screen and the scrollback.
    func reset()
}

/// The terminal of the selected task: a shell the daemon owns, which this app only attaches to. Leaving the task or
/// losing the connection detaches and the shell keeps running.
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

    public private(set) var phase: Phase = .idle

    /// Nil while no terminal is on screen: the model then stays detached.
    @ObservationIgnored public weak var screen: (any TerminalScreen)? {
        didSet { if screen !== oldValue { reattach() } }
    }

    @ObservationIgnored private var client: RPCClient?
    @ObservationIgnored private var taskID: Int64?
    /// The shell each task was last attached to. After a reconnect only that shell counts: silently showing another
    /// one, or starting a new one, would hide that the old one ended.
    @ObservationIgnored private var sessions: [Int64: String] = [:]
    @ObservationIgnored private var session: Task<Void, Never>?
    @ObservationIgnored private var input: AsyncStream<String>.Continuation?
    @ObservationIgnored private var resizing: Task<Void, Never>?
    @ObservationIgnored private var size: (cols: Int, rows: Int)?

    private struct ByTask: Encodable, Sendable { var taskId: Int64 }
    private struct ByTerminal: Encodable, Sendable { var terminalId: String }
    private struct Write: Encodable, Sendable { var terminalId: String; var data: String }
    private struct Resize: Encodable, Sendable { var terminalId: String; var cols: Int; var rows: Int }
    private struct Created: Decodable, Sendable { var terminalId: String }
    private struct Output: Decodable { var data: Data }

    public init() {}

    public func open(taskID: Int64?) {
        guard taskID != self.taskID else { return }
        self.taskID = taskID
        // At once: finding or starting the new task's shell takes a moment, and until then the old task's prompt would
        // look like this one's.
        screen?.reset()
        reattach()
    }

    public func connected(_ client: RPCClient) {
        self.client = client
        reattach()
    }

    public func disconnected() {
        client = nil
        detach()
    }

    /// Forgets what is tied to ids of the daemon this app leaves for another one.
    public func forgetDaemon() { sessions = [:] }

    /// Starts a new shell after the old one ended.
    public func restart() {
        if let taskID { sessions[taskID] = nil }
        reattach()
    }

    /// Ends the shell itself, not only this app's view of it.
    public func closeShell() async {
        guard let client, let taskID, let id = sessions[taskID] else { return }
        try? await client.send("terminal.close", ByTerminal(terminalId: id))
    }

    /// Keyboard and paste input, in order.
    public func type(_ text: String) { input?.yield(text) }

    /// The emulator's size changed. Only the size a drag ends on is sent, since each one makes the shell redraw.
    public func resize(cols: Int, rows: Int) {
        guard cols > 0, rows > 0, size?.cols != cols || size?.rows != rows else { return }
        size = (cols, rows)
        resizing?.cancel()
        resizing = Task { [weak self] in
            try? await Task.sleep(for: Self.resizeDelay)
            guard !Task.isCancelled, let self, self.phase == .live, let client = self.client,
                  let taskID = self.taskID, let id = self.sessions[taskID] else { return }
            try? await client.send("terminal.resize", Resize(terminalId: id, cols: cols, rows: rows))
        }
    }

    // MARK: - Session

    private func detach() {
        session?.cancel()
        session = nil
        input?.finish()
        input = nil
        phase = .idle
    }

    private func reattach() {
        detach()
        guard let client, let taskID, screen != nil else { return }
        phase = .opening
        session = Task { [weak self] in
            do {
                guard let id = try await self?.findOrCreate(taskID, client) else { return }
                try await self?.run(id, taskID, client)
            } catch {
                guard let self, !Task.isCancelled, !(error is ConnectionClosedError) else { return }
                self.phase = .failed(error.localizedDescription)
            }
        }
    }

    /// The task's own shell if it had one, else any running one, else a new one. Nil when its own shell has ended.
    private func findOrCreate(_ taskID: Int64, _ client: RPCClient) async throws -> String? {
        let all = try await client.list("terminal.list", ByTask(taskId: taskID), of: TerminalSession.self)
        try Task.checkCancellation()
        let running = all.filter { $0.status == "running" }
        if let own = sessions[taskID] {
            if running.contains(where: { $0.id == own }) { return own }
            phase = .ended
            return nil
        }
        if let first = running.first { return first.id }
        let created: Created = try await client.call("terminal.create", ByTask(taskId: taskID))
        return created.terminalId
    }

    private func run(_ id: String, _ taskID: Int64, _ client: RPCClient) async throws {
        // Recorded before the check: a shell created for a task the user just left must be found again, not leaked.
        sessions[taskID] = id
        try Task.checkCancellation()
        if let size {
            try? await client.send("terminal.resize", Resize(terminalId: id, cols: size.cols, rows: size.rows))
            try Task.checkCancellation()
        }
        let (keys, keyboard) = AsyncStream<String>.makeStream()
        input = keyboard
        let writer = Task {
            for await text in keys { try? await client.send("terminal.write", Write(terminalId: id, data: text)) }
        }
        defer { writer.cancel() }
        phase = .live
        attach: while true {
            // Attaching replays the retained output first, so it always starts from an empty screen.
            screen?.reset()
            for try await event in await client.stream("terminal.attach", ByTerminal(terminalId: id)) {
                // Output that was already on its way when the user left this task.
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
