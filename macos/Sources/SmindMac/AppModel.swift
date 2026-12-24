import Foundation
import Observation
import SmindKit

/// The app's state: one connection, and the three models fed by it.
@MainActor
@Observable
final class AppModel {
    private(set) var connection: DaemonConnection
    let sidebar: SidebarModel
    let chat: ChatModel
    let terminal = TerminalModel()

    private(set) var endpoint: Endpoint
    private let memory: Memory

    var selectedTaskID: Int64? {
        didSet {
            guard selectedTaskID != oldValue else { return }
            UserDefaults.standard.set(selectedTaskID, forKey: Keys.selectedTask)
            openSelection()
        }
    }

    /// The task sheet on screen.
    var sheet: TaskSheet?
    /// Why an action without a sheet of its own failed.
    var alert: String?

    /// Runs a task action that has no sheet, and shows its failure.
    func perform(_ action: @escaping @MainActor () async throws -> Void) {
        Task {
            do { try await action() } catch { alert = error.localizedDescription }
        }
    }

    var showsTerminal: Bool {
        didSet { UserDefaults.standard.set(showsTerminal, forKey: Keys.showsTerminal) }
    }

    var selectedTask: TaskItem? { selectedTaskID.flatMap(sidebar.task) }

    private enum Keys {
        static let endpoint = "daemonAddress"
        static let showsTerminal = "showsTerminal"
        static let selectedTask = "selectedTask"
    }

    init() {
        let endpoint = UserDefaults.standard.string(forKey: Keys.endpoint).flatMap(Endpoint.init(text:)) ?? .default
        self.endpoint = endpoint
        memory = Memory(read: { UserDefaults.standard.data(forKey: $0) }, write: { UserDefaults.standard.set($1, forKey: $0) })
        memory.daemon = endpoint.label
        chat = ChatModel(memory: memory)
        sidebar = SidebarModel(memory: memory)
        connection = DaemonConnection(endpoint: endpoint)
        showsTerminal = UserDefaults.standard.bool(forKey: Keys.showsTerminal)
        // Come back to the task that was open last time.
        selectedTaskID = UserDefaults.standard.object(forKey: Keys.selectedTask) as? Int64
        openSelection()
    }

    private func openSelection() {
        chat.open(taskID: selectedTaskID)
        terminal.open(taskID: selectedTaskID)
    }

    func start() {
        let sidebar = sidebar, chat = chat, terminal = terminal
        connection.onConnect = { client in
            sidebar.connected(client)
            chat.connected(client)
            terminal.connected(client)
        }
        connection.onDisconnect = {
            sidebar.disconnected()
            chat.disconnected()
            terminal.disconnected()
        }
        connection.onNotification = { notification in
            sidebar.handle(notification)
            chat.handle(notification)
        }
        connection.start()
    }

    func reconnect() { connect(to: endpoint) }

    func connect(to endpoint: Endpoint) {
        if endpoint != self.endpoint {
            // Task ids belong to one daemon.
            selectedTaskID = nil
            self.endpoint = endpoint
            memory.daemon = endpoint.label
            sidebar.forgetDaemon()
            chat.forgetDaemon()
            terminal.forgetDaemon()
            UserDefaults.standard.set(endpoint.label, forKey: Keys.endpoint)
        }
        connection.stop()
        sidebar.disconnected()
        chat.disconnected()
        terminal.disconnected()
        connection = DaemonConnection(endpoint: endpoint)
        start()
    }
}
