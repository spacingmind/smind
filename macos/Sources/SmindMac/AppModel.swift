import AppKit
import Foundation
import Observation
import SmindKit
import UniformTypeIdentifiers

/// The app's state: one connection, and the models fed by it.
@MainActor
@Observable
final class AppModel {
    private(set) var connection: DaemonConnection
    let sidebar: SidebarModel
    let chat: ChatModel
    let terminal = TerminalModel()
    let git = GitModel()
    let usage: UsageModel
    let projects = ProjectAdder()
    private var models: [any DaemonModel] { [sidebar, chat, terminal, git, usage, projects] }

    private(set) var endpoint: Endpoint
    private let memory: Memory

    var selectedTaskID: Int64? {
        didSet {
            guard selectedTaskID != oldValue else { return }
            UserDefaults.standard.set(selectedTaskID, forKey: Keys.selectedTask)
            updateWatched()
            openSelection()
        }
    }

    /// Whether the user can see this app now.
    var isActive = false {
        didSet {
            updateWatched()
            if isActive { usage.refreshIfOld() }
        }
    }

    private func updateWatched() { sidebar.watched = isActive ? selectedTaskID : nil }

    /// The find bar above the chat is open.
    var findsInChat = false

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

    /// Asks where to put the page, then writes it.
    func exportChat(_ chat: Chat) {
        perform { [self] in
            let page = try await self.chat.exportHTML()
            let panel = NSSavePanel()
            panel.allowedContentTypes = [.html]
            panel.nameFieldStringValue = chat.name.replacingOccurrences(of: "/", with: "-")
            guard panel.runModal() == .OK, let url = panel.url else { return }
            try page.write(to: url, atomically: true, encoding: .utf8)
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
        usage = UsageModel(memory: memory)
        connection = DaemonConnection(endpoint: endpoint)
        showsTerminal = UserDefaults.standard.bool(forKey: Keys.showsTerminal)
        // Come back to the task that was open last time.
        selectedTaskID = UserDefaults.standard.object(forKey: Keys.selectedTask) as? Int64
        openSelection()
    }

    private func openSelection() {
        chat.open(taskID: selectedTaskID)
        terminal.open(taskID: selectedTaskID)
        git.open(taskID: selectedTaskID)
    }

    func start() {
        let models = models
        connection.onConnect = { client in for model in models { model.connected(client) } }
        connection.onDisconnect = { for model in models { model.disconnected() } }
        connection.onNotification = { notification in for model in models { model.handle(notification) } }
        connection.start()
    }

    func reconnect() { connect(to: endpoint) }

    func connect(to endpoint: Endpoint) {
        if endpoint != self.endpoint {
            // Task ids belong to one daemon.
            selectedTaskID = nil
            self.endpoint = endpoint
            memory.daemon = endpoint.label
            for model in models { model.forgetDaemon() }
            UserDefaults.standard.set(endpoint.label, forKey: Keys.endpoint)
        }
        connection.stop()
        for model in models { model.disconnected() }
        connection = DaemonConnection(endpoint: endpoint)
        start()
    }
}
