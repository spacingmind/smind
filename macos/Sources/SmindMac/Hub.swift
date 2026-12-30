import AppKit
import Foundation
import Observation
import SmindKit

/// The app's state that all windows share: one connection, and the models fed by it.
@MainActor
@Observable
final class Hub {
    private(set) var connection: DaemonConnection
    let sidebar: SidebarModel
    let usage: UsageModel
    let git = GitModel()
    let projects = ProjectAdder()
    let review: Review
    let unsaved = Unsaved()
    let documents = Documents()
    let layouts: Layouts
    let shellNames: ShellNames
    let connections: ConnectionList
    let localDaemon: LocalDaemon
    /// Nil in a build without the relay's helper.
    let relay: RelayHelper?
    let memory: Memory
    let notices = NoticeCenter()
    let updater = AppUpdater.forThisApp()
    let crashes = CrashKeeper()
    let agents = AgentHealth()
    let inbox = Inbox()
    let care = DaemonCare()
    let tools = ToolSets()
    let changes = Changes()
    let panels = PluginPanels()
    private var link: DaemonLink
    @ObservationIgnored private(set) lazy var chords = ChordDispatcher(self)
    let shortcuts = ShortcutTable(
        AppAction.all.map { .init(id: $0.id, title: $0.title, section: $0.section.rawValue, standard: $0.standard.map(Chord.init)) },
        fixed: AppAction.fixed, read: { UserDefaults.standard.data(forKey: "shortcuts") }, write: { UserDefaults.standard.set($0, forKey: "shortcuts") }
    )

    /// The main window first.
    private(set) var windows: [AppModel] = []
    var main: AppModel? { windows.first { $0.isMain } }

    private var models: [any DaemonModel] { [sidebar, usage, git, projects, layouts, documents, inbox, care, tools, changes, panels, Look.store] + windows.flatMap(\.models) }

    static let startsDaemonKey = "startsDaemon"

    /// The user has said where the daemon is, or it was simply there.
    var hasChosenDaemon = UserDefaults.standard.bool(forKey: Keys.hasChosenDaemon) {
        didSet { UserDefaults.standard.set(hasChosenDaemon, forKey: Keys.hasChosenDaemon) }
    }

    private enum Keys {
        static let endpoint = "daemonAddress"
        static let connections = "connections"
        static let hasChosenDaemon = "hasChosenDaemon"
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
        drafts = Drafts(memory: memory)
        sidebar = SidebarModel(memory: memory)
        usage = UsageModel(memory: memory)
        review = Review(memory: memory)
        layouts = Layouts(memory: memory)
        shellNames = ShellNames(memory: memory)
        connection = DaemonConnection(link)
        projects.clientID = { [sidebar] in sidebar.clientID }
        notices.attach(self)
        tools.onChange = { [weak self] in
            guard let self else { return }
            for window in windows { window.checkPage() }
            if !tools.isOn("automations") { sidebar.filter.automations = false }
            if settingsPage == .memory && !tools.isOn("memory") { settingsPage = .general }
        }
    }

    func add(_ window: AppModel) {
        windows.append(window)
        if let client = connection.client { for model in window.models { model.connected(client) } }
        focusChanged()
    }

    // MARK: - Windows for one task

    static let mostTaskWindows = 8
    @ObservationIgnored private var controllers: [TaskWindowController] = []

    /// Gives a task a window of its own, or shows the one it has.
    func openWindow(for task: TaskItem) {
        if let app = windows.first(where: { !$0.isMain && $0.selectedTaskID == task.id }) { return bringForward(app) }
        guard controllers.count < Self.mostTaskWindows, let slot = (1...Self.mostTaskWindows).first(where: { slot in !controllers.contains { $0.slot == slot } }) else {
            front?.alert = "\(Self.mostTaskWindows) task windows are open already. Close one first."
            return
        }
        // The main window lets go of it first, so that the task is never open twice.
        if main?.selectedTaskID == task.id { main?.selectedTaskID = nil }
        let app = AppModel(hub: self, task: task.id)
        if let main { app.worktree.adopt(task.id, from: main.worktree) }
        let controller = TaskWindowController(app, slot: slot)
        controllers.append(controller)
        controller.showWindow(nil)
        NSApp.activate(ignoringOtherApps: true)
    }

    /// The window closes. What was typed in it is there when the task opens again.
    func closed(_ controller: TaskWindowController) {
        controllers.removeAll { $0 === controller }
        let app = controller.app
        if let task = app.selectedTaskID { main?.worktree.adopt(task, from: app.worktree) }
        windows.removeAll { $0 === app }
        for model in app.models { model.disconnected() }
        if front === app { front = main }
        focusChanged()
    }

    /// These tasks are archived or deleted: no window goes on showing one.
    func leave(_ tasks: Set<Int64>) {
        for task in tasks { documents.close(task: task) }
        for controller in controllers where controller.app.selectedTaskID.map(tasks.contains) == true { controller.close() }
        if let task = main?.selectedTaskID, tasks.contains(task) { main?.selectedTaskID = nil }
    }

    /// Light or dark, and how much shines through.
    func dress() {
        guard NSApp != nil else { return }
        Look.apply(to: windows.compactMap { app in app.window.map { ($0, !app.isMain) } })
    }

    // MARK: - What the user looks at

    private func isOnScreen(_ app: AppModel) -> Bool {
        guard let window = app.window else { return false }
        return window.isVisible && !window.isMiniaturized && window.occlusionState.contains(.visible)
    }

    private var active: AppModel? { windows.first { $0.window?.isKeyWindow == true } ?? windows.first { $0.window?.isMainWindow == true } }

    /// The window that menus and shortcuts act on. Stays the last one while the settings are in front.
    private(set) var front: AppModel?

    /// The tasks in front of the user, and whether they are writing to an agent.
    var focus: Notices.Focus {
        guard NSApp?.isActive == true else { return Notices.Focus() }
        return Notices.Focus(
            tasks: Set(windows.filter(isOnScreen).compactMap(\.selectedTaskID)),
            isTyping: active?.window?.firstResponder is PromptTextView
        )
    }

    /// Called when a window or the app comes to the front or leaves it, and when a window shows another task.
    func focusChanged() {
        let next = active ?? front ?? main
        if next !== front { front = next }
        sidebar.watched = focus.tasks
        git.watched = NSApp?.isActive == true ? (active ?? main)?.selectedTaskID : nil
        git.open(Set(windows.compactMap(\.selectedTaskID)))
        if NSApp?.isActive == true {
            usage.refreshIfOld()
            // `smind tools` in a terminal only edits config.yaml, so no notice says that a set changed.
            tools.refresh()
        }
        notices.tick()
    }

    /// Shows a task where it is open, else in the main window. Its chat too, when there is one to show.
    func open(task: Int64, chat: Int64? = nil) {
        guard let app = windows.first(where: { $0.selectedTaskID == task }) ?? main else { return }
        bringForward(app)
        guard sidebar.task(task) == nil else { return show(task, chat, in: app) }
        let daemon = connections.selectedID
        Task {
            let isThere = await sidebar.find(task)
            // The user may have left for another daemon meanwhile.
            guard daemon == connections.selectedID else { return }
            switch isThere {
            case true?: show(task, chat, in: app)
            case false?: app.alert = "This task is not there any more."
            case nil: app.alert = "The task cannot be shown until this app is connected to the daemon."
            }
        }
    }

    private func show(_ task: Int64, _ chat: Int64?, in app: AppModel) {
        // Before the task: it opens at the chat that its layout names.
        if let chat { app.workbench.edit(task) { $0.open(.chat(chat)) } }
        app.selectedTaskID = task
    }

    func open(_ urls: [URL]) {
        bringForward()
        // Anything else that says it is ours only brings the app to the front.
        if let link = urls.lazy.compactMap(DeepLink.init).first { open(task: link.taskID) }
    }

    /// Set by the main window. It can open that window again after it was closed.
    @ObservationIgnored var openMainWindow: () -> Void = {}
    @ObservationIgnored var openSettings: () -> Void = {}
    /// The item that the inbox opens with, by its key.
    var inboxItem: String?
    /// The page that the settings show.
    var settingsPage = SettingsPage.general

    /// What was typed in the settings and not saved.
    let drafts: Drafts
    /// The project that the settings show, where they are about one.
    var settingsWorkspace: Int64?

    /// What the profile settings open with, taken by them once.
    var profileToWrite: ProfileDraft?

    func write(_ profile: ProfileDraft) {
        profileToWrite = profile
        show(.profiles)
    }

    /// A project that was just added, whose agents nobody has told yet what they may do.
    var newProject: Workspace?

    func show(_ page: SettingsPage) {
        settingsPage = page
        openSettings()
    }
    @ObservationIgnored var openUsage: () -> Void = {}

    func bringForward(_ app: AppModel? = nil) {
        NSApp.activate(ignoringOtherApps: true)
        if let window = (app ?? main)?.window {
            if window.isMiniaturized { window.deminiaturize(nil) }
            window.makeKeyAndOrderFront(nil)
        } else {
            openMainWindow()
        }
    }

    /// Follows the system's word on windows, once.
    private func watchWindows() {
        for name in [
            NSApplication.didBecomeActiveNotification, NSApplication.didResignActiveNotification,
            NSWindow.didBecomeKeyNotification, NSWindow.didChangeOcclusionStateNotification,
            NSWindow.didMiniaturizeNotification, NSWindow.willCloseNotification,
        ] {
            NotificationCenter.default.addObserver(forName: name, object: nil, queue: .main) { [weak self] _ in
                // Afterwards: some of these come before the change.
                Task { @MainActor in self?.focusChanged() }
            }
        }
        // Plan usage goes stale while the app stays in front.
        Timer.scheduledTimer(withTimeInterval: 60, repeats: true) { [weak self] _ in
            MainActor.assumeIsolated { if NSApp.isActive { self?.usage.refreshIfOld() } }
        }
    }

    // MARK: - Connection

    @ObservationIgnored private var hasStarted = false

    /// The window may appear more than once.
    func startOnce() {
        guard !hasStarted else { return }
        hasStarted = true
        chords.start()
        watchWindows()
        notices.start()
        crashes.look()
        follow { Look.settings } then: { [weak self] _ in self?.dress() }
        NSWorkspace.shared.notificationCenter.addObserver(forName: NSWorkspace.accessibilityDisplayOptionsDidChangeNotification, object: nil, queue: .main) { [weak self] _ in
            Task { @MainActor in self?.dress() }
        }
        DistributedNotificationCenter.default().addObserver(forName: Notification.Name("AppleInterfaceThemeChangedNotification"), object: nil, queue: .main) { [weak self] _ in
            // The system has not changed its own setting yet.
            Task { @MainActor in
                try? await Task.sleep(for: .milliseconds(100))
                self?.dress()
            }
        }
        follow { [sidebar] in sidebar.waiting.count } then: { NSApp.dockTile.badgeLabel = $0 > 0 ? "\($0)" : nil }
        focusChanged()
        start()
        guard AppUpdater.isRelease else { return }
        Task {
            await updater.check(isManual: false)
            // The check can be done before the window has its sidebar, so it waits for that.
            // Never over something the user is in the middle of. The sidebar offers it too.
            let release = await updater.waitToOffer(whenReady: { [weak self] in self?.main?.sidebar.hasLoaded == true })
            if release != nil, let main, main.sidebar.hasLoaded, main.sheet == nil { main.sheet = .appUpdate }
        }
    }

    func checkForUpdates() {
        bringForward()
        main?.sheet = .appUpdate
        Task { await updater.check(isManual: true) }
    }

    private func start() {
        connection.onConnect = { [weak self] client in
            // What an agent can do is another daemon's word now.
            self?.agents.reset()
            for model in self?.models ?? [] { model.connected(client) }
        }
        connection.onDisconnect = { [weak self] in for model in self?.models ?? [] { model.disconnected() } }
        connection.onNotification = { [weak self] notification in for model in self?.models ?? [] { model.handle(notification) } }
        connection.onPhase = { [weak self] _ in self?.phaseChanged() }
        connection.start()
    }

    private static func managed(_ connections: ConnectionList) -> ManagedDaemon {
        let port = if case .local(let port) = connections.local.kind { port } else { Endpoint.default.port }
        return ManagedDaemon(bundled: Bundle.main.url(forAuxiliaryExecutable: "smind"), port: port)
    }

    /// The daemon's files are this Mac's files.
    var isDaemonHere: Bool { connections.selected.isLocal }

    @ObservationIgnored private var lastLogLine: String?

    private func log(_ line: String) {
        guard line != lastLogLine else { return }
        lastLogLine = line
        AppLog.write(line)
    }

    private func phaseChanged() {
        switch connection.phase {
        case .connecting: return
        case .connected:
            log("connected (\(connections.selected.kind.word))")
            hasChosenDaemon = true
            if isDaemonHere { Task { await localDaemon.refresh() } }
        case .waiting:
            log("not connected (\(connections.selected.kind.word): \(connection.problem?.logWord ?? "lost"))")
            guard isDaemonHere else { return }
            Task {
                if !hasChosenDaemon {
                    await localDaemon.refresh()
                    if let main, main.sheet == nil, !hasChosenDaemon, connection.phase != .connected { main.sheet = .firstRun }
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

    func reconnect() {
        if link.connection == connections.selected { connection.reconnect() }
        else { connect(to: connections.selected) }
    }

    /// Asks once about every unsaved file, in all windows.
    func mayQuit(_ anyway: String = "Quit without Saving") -> Bool { AppModel.mayLose(documents.unsaved, anyway) }

    /// Asks once about unsaved files of these tasks before archiving or deleting them.
    func mayLeave(_ tasks: Set<Int64>, _ anyway: String) -> Bool { AppModel.mayLose(documents.unsaved(in: tasks), anyway) }

    private func leaveDaemon() {
        for controller in controllers { controller.close() }
        main?.selectedTaskID = nil
        main?.leaveDaemon()
        (settingsWorkspace, newProject, inboxItem) = (nil, nil, nil)
        memory.daemon = connections.selectedID
        for model in models { model.forgetDaemon() }
        review.forgetDaemon()
        shellNames.forgetDaemon()
        notices.forgetDaemon()
    }

    /// Leaves one daemon for another. Everything that is tied to the old one's ids goes. False when the user stays.
    @discardableResult
    func connect(to new: SavedConnection, session: String? = nil, confirmed: Bool = false) -> Bool {
        // Edits belong to files of the daemon that is left.
        if !confirmed, new.id != connections.selectedID, !mayQuit("Switch without Saving") { return false }
        connections.add(new)
        if new.id != connections.selectedID {
            connections.select(new.id)
            leaveDaemon()
        }
        connection.stop()
        lastLogLine = nil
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
        if case .relay = connection.kind, let relay { main?.perform { try await relay.forget(connection.id) } }
    }

    /// Looks for the daemon on this Mac at another port, which may be another daemon with other files.
    func useLocal(port: Int) {
        let wasHere = isDaemonHere
        guard connections.local.kind != .local(port: port), !wasHere || mayQuit("Switch without Saving") else { return }
        connections.setLocal(port: port)
        localDaemon.use(Self.managed(connections))
        guard wasHere else { return }
        leaveDaemon()
        reconnect()
    }
}
