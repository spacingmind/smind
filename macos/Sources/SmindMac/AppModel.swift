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
    let shells: Shells
    let workbench: Workbench
    let git = GitModel()
    let usage: UsageModel
    let projects = ProjectAdder()
    let worktree = Worktree()
    let documents = Documents()
    let review: Review
    let pullRequest = PullRequestPage()
    private var models: [any DaemonModel] { [sidebar, chat, shells, git, usage, projects, workbench, worktree, documents, pullRequest] }

    let connections: ConnectionList
    let localDaemon: LocalDaemon
    /// Nil in a build without the relay's helper.
    let relay: RelayHelper?
    private var link: DaemonLink
    private let memory: Memory

    static let startsDaemonKey = "startsDaemon"

    /// The user has said where the daemon is, or it was simply there.
    var hasChosenDaemon = UserDefaults.standard.bool(forKey: "hasChosenDaemon") {
        didSet { UserDefaults.standard.set(hasChosenDaemon, forKey: Keys.hasChosenDaemon) }
    }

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

    private func updateWatched() {
        sidebar.watched = isActive ? selectedTaskID : nil
        git.watched = sidebar.watched
    }

    /// The find bar above the chat is open.
    var findsInChat = false

    /// The task sheet on screen.
    var sheet: TaskSheet? {
        didSet {
            // It opens in the main window, which the settings window may cover.
            if sheet != nil { NSApp.windows.first { $0.identifier?.rawValue.contains("main") == true }?.makeKeyAndOrderFront(nil) }
        }
    }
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

    // MARK: - Tabs

    /// Whether a task that was never open here starts with a terminal: as the user left the last one.
    private var opensTerminal: Bool {
        didSet { UserDefaults.standard.set(opensTerminal, forKey: Keys.showsTerminal) }
    }
    /// The task whose terminal opens once the daemon can start one.
    private var wantsTerminal: Int64?

    var showsTerminal: Bool { workbench.layout.tabs.contains { $0.kind == .terminal } }

    /// Hides the task's terminals, or brings them back. Their shells run on meanwhile.
    func toggleTerminal() {
        opensTerminal = !showsTerminal
        if showsTerminal { workbench.edit { $0.close { $0.kind == .terminal } } } else { openTerminals() }
    }

    func openWantedTerminal() {
        guard let wantsTerminal, wantsTerminal == selectedTaskID, connection.phase == .connected, selectedTask != nil else { return }
        self.wantsTerminal = nil
        if !showsTerminal { openTerminals() }
    }

    private func openTerminals() {
        guard let task = selectedTaskID else { return }
        perform { [self] in
            var ids = try await shells.running(in: task)
            if ids.isEmpty { ids = [try await shells.open(in: task, new: true)] }
            guard task == selectedTaskID, !showsTerminal else { return }
            workbench.edit { layout in
                for (index, id) in ids.enumerated() {
                    let tab = PaneTab(.terminal, id)
                    if index > 0 || !layout.open(tab, beside: TaskLayout.mainPane, at: .bottom) { layout.open(tab) }
                }
            }
        }
    }

    /// A new shell, in a tab of the pane or in a pane of its own.
    func newTerminal(in pane: Int? = nil, at edge: TaskLayout.Edge? = nil) {
        guard let task = selectedTaskID else { return }
        opensTerminal = true
        perform { [self] in
            let id = try await shells.open(in: task, new: true)
            workbench.edit(task) { layout in
                let tab = PaneTab(.terminal, id)
                if let edge, layout.open(tab, beside: pane ?? layout.focused, at: edge) { return }
                layout.open(tab, in: pane)
            }
        }
    }

    /// Puts a new shell in the place of one that ended.
    func restart(_ shell: TerminalModel) {
        perform { [self] in
            let id = try await shells.open(in: shell.taskID, new: true)
            if let name = shells.names[shell.id] { shells.rename(id, to: name) }
            workbench.edit(shell.taskID) { $0.replace(PaneTab(.terminal, shell.id).id, with: PaneTab(.terminal, id)) }
        }
    }

    func endShell(_ id: String) {
        workbench.edit { $0.close(PaneTab(.terminal, id).id) }
        Task { await shells.close(id) }
    }

    func closeTab(_ tab: PaneTab? = nil) {
        guard let tab = tab ?? workbench.layout.focusedPane.activeTab else { return }
        if tab.kind == .terminal { opensTerminal = workbench.layout.tabs.count { $0.kind == .terminal } > 1 }
        if tab.kind == .file, let task = workbench.taskID {
            if let file = documents.opened(tab.value, in: task), file.isDirty { return ask(aboutUnsaved: file, tab) }
            documents.close(tab.value, in: task)
        }
        workbench.edit { $0.close(tab.id) }
    }

    func name(of tab: PaneTab) -> String {
        switch tab.kind {
        case .chat: chat.chats.first { $0.id == tab.chatID }?.name ?? "Chat"
        case .terminal: shells.names[tab.value] ?? "Terminal"
        case .file: (tab.value as NSString).lastPathComponent
        case .diff: tab.value.isEmpty ? "All Changes" : (tab.value as NSString).lastPathComponent
        }
    }

    private func ask(aboutUnsaved file: OpenFile, _ tab: PaneTab) {
        let box = NSAlert()
        box.messageText = "Save the changes to \(file.name)?"
        box.informativeText = "They are lost if you do not save them."
        for title in ["Save", "Cancel", "Don’t Save"] { box.addButton(withTitle: title) }
        let answer = box.runModal()
        guard answer != .alertSecondButtonReturn else { return }
        Task {
            if answer == .alertFirstButtonReturn, await !file.save() { return }
            documents.close(file.path, in: file.taskID)
            workbench.edit(file.taskID) { $0.close(tab.id) }
        }
    }

    /// Asks once about every unsaved file before the app quits. True when it may.
    func mayQuit(_ anyway: String = "Quit without Saving") -> Bool {
        let files = documents.unsaved
        guard !files.isEmpty else { return true }
        let box = NSAlert()
        box.messageText = files.count == 1 ? "\(files[0].name) has unsaved changes." : "\(files.count) files have unsaved changes."
        box.informativeText = files.prefix(8).map(\.path).joined(separator: "\n")
        for title in ["Go Back", anyway] { box.addButton(withTitle: title) }
        return box.runModal() == .alertSecondButtonReturn
    }

    // MARK: - Files

    /// The page of the panel beside the panes, and whether it shows.
    var sidePage = SidePanel.Page(rawValue: UserDefaults.standard.string(forKey: Keys.sidePage) ?? "") ?? .files {
        didSet { UserDefaults.standard.set(sidePage.rawValue, forKey: Keys.sidePage) }
    }
    var showsSidePanel = UserDefaults.standard.bool(forKey: Keys.showsSidePanel) {
        didSet { UserDefaults.standard.set(showsSidePanel, forKey: Keys.showsSidePanel) }
    }

    /// The daemon's files are this Mac's files.
    var isDaemonHere: Bool { connections.selected.isLocal }

    private func open(_ tab: PaneTab, at edge: TaskLayout.Edge?) {
        workbench.edit { layout in
            if let edge, layout.open(tab, beside: layout.focused, at: edge) { return }
            layout.open(tab)
        }
    }

    func openFile(_ path: String, line: Int? = nil, at edge: TaskLayout.Edge? = nil) {
        guard let task = selectedTaskID else { return }
        documents.document(path, in: task).line = line
        open(PaneTab(.file, path), at: edge)
    }

    /// An empty path stands for all of the task's changes.
    func openDiff(_ path: String) { open(PaneTab(.diff, path), at: nil) }

    func show(_ page: SidePanel.Page) { (sidePage, showsSidePanel) = (page, true) }

    func revealInTree(_ path: String) {
        show(.files)
        worktree.reveal(path)
    }

    func mention(_ path: String) {
        chat.mention(path)
        if let id = chat.chatID { workbench.show(chat: id) }
    }

    /// The file whose tab has the focus.
    var focusedFile: OpenFile? {
        guard let task = selectedTaskID, let tab = workbench.layout.focusedPane.activeTab, tab.kind == .file else { return nil }
        return documents.opened(tab.value, in: task)
    }

    /// Text from a terminal or a file goes to the agent as part of the next message.
    func send(toChat text: String, about: String, language: String = "") {
        chat.quote(text, language: language, about: about)
        if let id = chat.chatID { workbench.show(chat: id) }
    }

    /// Text that is a message by itself already. The key is of the draft that was open when the user asked for it.
    func write(toChat text: String, _ key: ChatModel.DraftKey?) {
        chat.append(text, to: key)
        if key == chat.draftKey, let id = chat.chatID { workbench.show(chat: id) }
    }

    var selectedTask: TaskItem? { selectedTaskID.flatMap(sidebar.task) }

    private enum Keys {
        static let endpoint = "daemonAddress"
        static let connections = "connections"
        static let hasChosenDaemon = "hasChosenDaemon"
        static let showsTerminal = "showsTerminal"
        static let selectedTask = "selectedTask"
        static let sidePage = "sidePage"
        static let showsSidePanel = "showsSidePanel"
    }

    init() {
        // An address from before there was a list.
        let port = UserDefaults.standard.string(forKey: Keys.endpoint).flatMap(Endpoint.init(text:))?.port ?? Endpoint.default.port
        let connections = ConnectionList(
            local: port, read: { UserDefaults.standard.data(forKey: Keys.connections) }, write: { UserDefaults.standard.set($0, forKey: Keys.connections) }
        )
        self.connections = connections
        localDaemon = LocalDaemon(Self.managed(connections))
        let support = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
        relay = Bundle.main.url(forAuxiliaryExecutable: "smind-link").map { RelayHelper(program: $0, folder: support.appendingPathComponent("dev.spacingmind.native/relay")) }
        let link = DaemonLink(connections.selected, helper: relay)
        self.link = link
        memory = Memory(read: { UserDefaults.standard.data(forKey: $0) }, write: { UserDefaults.standard.set($1, forKey: $0) })
        memory.daemon = connections.selectedID
        chat = ChatModel(memory: memory)
        sidebar = SidebarModel(memory: memory)
        usage = UsageModel(memory: memory)
        shells = Shells(memory: memory)
        review = Review(memory: memory)
        workbench = Workbench(memory: memory, chat: chat)
        connection = DaemonConnection(link)
        opensTerminal = UserDefaults.standard.bool(forKey: Keys.showsTerminal)
        // Come back to the task that was open last time.
        selectedTaskID = UserDefaults.standard.object(forKey: Keys.selectedTask) as? Int64
        openSelection()
    }

    private func openSelection() {
        // First: it knows which of the task's chats was open.
        let isNew = selectedTaskID.map { !workbench.knows($0) } ?? false
        workbench.open(taskID: selectedTaskID)
        chat.open(taskID: selectedTaskID)
        if isNew, opensTerminal { wantsTerminal = selectedTaskID } else { wantsTerminal = nil }
        git.open(taskID: selectedTaskID)
        worktree.open(taskID: selectedTaskID)
    }

    func start() {
        let models = models
        connection.onConnect = { client in for model in models { model.connected(client) } }
        connection.onDisconnect = { for model in models { model.disconnected() } }
        connection.onNotification = { notification in for model in models { model.handle(notification) } }
        connection.start()
    }

    // MARK: - Connections

    private static func managed(_ connections: ConnectionList) -> ManagedDaemon {
        let port = if case .local(let port) = connections.local.kind { port } else { Endpoint.default.port }
        return ManagedDaemon(bundled: Bundle.main.url(forAuxiliaryExecutable: "smind"), port: port)
    }

    /// Called when the connection comes up or goes down.
    func phaseChanged() {
        switch connection.phase {
        case .connecting: return
        case .connected:
            hasChosenDaemon = true
            if isDaemonHere { Task { await localDaemon.refresh() } }
        case .waiting:
            guard isDaemonHere else { return }
            Task {
                if !hasChosenDaemon {
                    await localDaemon.refresh()
                    if sheet == nil, !hasChosenDaemon, connection.phase != .connected { sheet = .firstRun }
                } else if UserDefaults.standard.object(forKey: Self.startsDaemonKey) as? Bool ?? true {
                    if await localDaemon.startIfNeeded() { connection.retryNow() }
                } else {
                    await localDaemon.refresh()
                }
            }
        }
    }

    func runDaemon(_ action: LocalDaemon.Action) {
        Task { if await localDaemon.run(action) { connection.retryNow() } }
    }

    func reconnect() { connect(to: connections.selected) }

    /// Leaves one daemon for another. Everything that is tied to the old one's ids goes. False when the user stays.
    @discardableResult
    func connect(to new: SavedConnection, session: String? = nil) -> Bool {
        // Edits belong to files of the daemon that is left.
        if new.id != connections.selectedID, !mayQuit("Switch without Saving") { return false }
        connections.add(new)
        if new.id != connections.selectedID {
            selectedTaskID = nil
            connections.select(new.id)
            memory.daemon = new.id
            for model in models { model.forgetDaemon() }
            review.forgetDaemon()
        }
        connection.stop()
        for model in models { model.disconnected() }
        let old = link
        Task { await old.close() }
        link = DaemonLink(new, helper: relay, session: session)
        connection = DaemonConnection(link)
        start()
        return true
    }

    /// Opens a connection once, to see that it works before it is saved.
    func tryOut(_ connection: SavedConnection) async throws {
        let link = DaemonLink(connection, helper: relay)
        defer { Task { await link.close() } }
        do { await (try link.connect()).close() } catch ConnectError.passwordNeeded { /* It answers. The password is asked for next. */ }
    }

    func logIn(_ password: String) async throws {
        try await link.logIn(password)
        connection.retryNow()
    }

    func remove(_ connection: SavedConnection) {
        connections.remove(connection.id)
        if case .relay = connection.kind, let relay { perform { try await relay.forget(connection.id) } }
    }

    /// Looks for the daemon on this Mac at another port, which may be another daemon with other files.
    func useLocal(port: Int) {
        let wasHere = isDaemonHere
        guard connections.local.kind != .local(port: port), !wasHere || mayQuit("Switch without Saving") else { return }
        connections.setLocal(port: port)
        localDaemon.use(Self.managed(connections))
        guard wasHere else { return }
        selectedTaskID = nil
        memory.daemon = connections.selectedID
        for model in models { model.forgetDaemon() }
        review.forgetDaemon()
        reconnect()
    }
}
