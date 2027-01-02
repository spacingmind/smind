import AppKit
import Foundation
import Observation
import SmindKit
import SwiftUI
import UniformTypeIdentifiers

/// What one window shows: its task, tabs and panels. What all windows share is the hub's.
@MainActor
@Observable
final class AppModel {
    let hub: Hub
    let chat: ChatModel
    let shells: Shells
    let workbench: Workbench
    let worktree = Worktree()
    let pullRequest = PullRequestPage()
    let family = TaskFamily()
    var models: [any DaemonModel] { [chat, shells, worktree, pullRequest, family] }

    /// The window with the sidebar, of which there is one. Every other window shows one task.
    let isMain: Bool
    @ObservationIgnored weak var window: NSWindow? {
        didSet { if isMain, let window, let new = HidingWindowDelegate.adopt(window) { closing = new } }
    }
    @ObservationIgnored private var closing: HidingWindowDelegate?

    var connection: DaemonConnection { hub.connection }
    var sidebar: SidebarModel { hub.sidebar }
    var usage: UsageModel { hub.usage }
    var git: GitModel { hub.git }
    var projects: ProjectAdder { hub.projects }
    var review: Review { hub.review }
    var documents: Documents { hub.documents }
    var connections: ConnectionList { hub.connections }
    var localDaemon: LocalDaemon { hub.localDaemon }
    var relay: RelayHelper? { hub.relay }

    var selectedTaskID: Int64? {
        didSet {
            guard selectedTaskID != oldValue else { return }
            if isMain { UserDefaults.standard.set(selectedTaskID, forKey: Keys.selectedTask) }
            if let selectedTaskID { visits.visit(selectedTaskID) }
            chatSheet = nil
            hub.focusChanged()
            openSelection()
        }
    }
    var visits = Visits<Int64>()

    /// What the main window shows while no task is open.
    enum Page: String, CaseIterable { case home, inbox, goals, automations }
    var pages: [Page] {
        Page.allCases.filter {
            switch $0 {
            case .home, .inbox: true
            case .goals, .automations: hub.tools.isOn($0.rawValue)
            }
        }
    }

    func checkPage() {
        if !pages.contains(page) { page = .home }
    }

    private(set) var page = Page.home
    /// A plugin's panel in place of the page.
    private(set) var panel: PluginPanelID?

    func show(_ page: Page) {
        self.page = page
        panel = nil
        selectedTaskID = nil
    }

    func leaveDaemon() {
        panel = nil
        if sheet?.isTiedToDaemon == true { sheet = nil }
    }

    /// As a tab of the open task, or as a page when it is one or no task is open.
    func open(panel place: PluginPanelID) {
        guard let found = hub.panels[place], found.where != "sidebar", selectedTaskID != nil else { return showPage(of: place) }
        open(PaneTab(.plugin, place.text), at: nil)
    }

    private func showPage(of place: PluginPanelID) {
        guard isMain else {
            hub.bringForward(hub.main)
            hub.main?.showPage(of: place)
            return
        }
        panel = place
        selectedTaskID = nil
    }

    /// Whether the sidebar shows.
    var columns = NavigationSplitViewVisibility.automatic
    var finder: Finder?
    var showsShortcuts = false
    @ObservationIgnored let promptField = PromptController()

    /// The find bar above the chat is open.
    var findsInChat = false

    /// The task sheet on screen.
    var sheet: TaskSheet? {
        didSet {
            // The settings window may cover the one it opens in.
            if sheet != nil { window?.makeKeyAndOrderFront(nil) }
        }
    }
    /// The chat sheet on screen, which is about the open task.
    var chatSheet: ChatSheet?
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
            if let name = shells.names[shell.id] { shells.names.set(name, for: id) }
            workbench.edit(shell.taskID) { $0.replace(PaneTab(.terminal, shell.id).id, with: PaneTab(.terminal, id)) }
        }
    }

    func endShell(_ id: String) {
        opensTerminal = workbench.layout.tabs.count { $0.kind == .terminal } > 1
        workbench.edit { $0.close(PaneTab(.terminal, id).id) }
        Task { await shells.close(id) }
    }

    func closeTab(_ tab: PaneTab? = nil) {
        guard let tab = tab ?? workbench.layout.focusedPane.activeTab else { return }
        if tab.kind == .terminal {
            endShell(tab.value)
            return
        }
        if tab.kind == .file, let task = workbench.taskID {
            if let file = documents.opened(tab.value, in: task), file.isDirty { return ask(aboutUnsaved: file, tab) }
            documents.close(tab.value, in: task)
        }
        workbench.edit { $0.close(tab.id) }
    }

    func closeTabs(_ tabs: [PaneTab]) {
        guard let task = workbench.taskID else { return }
        let dirty = tabs.filter { $0.kind == .file }.compactMap { documents.opened($0.value, in: task) }.filter(\.isDirty)
        guard Self.mayLose(dirty, "Close without Saving") else { return }
        for tab in tabs {
            if tab.kind == .file { documents.close(tab.value, in: task) }
            closeTab(tab)
        }
    }

    func name(of tab: PaneTab) -> String {
        switch tab.kind {
        case .chat: chat.chats.first { $0.id == tab.chatID }?.name ?? "Chat"
        case .terminal: shells.names[tab.value] ?? "Terminal"
        case .file: (tab.value as NSString).lastPathComponent
        case .plugin: PluginPanelID(tab.value).flatMap { hub.panels[$0]?.title ?? $0.panel } ?? "Plugin"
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

    /// Asks once about every unsaved file before it is lost. True when it may be.
    static func mayLose(_ files: [OpenFile], _ anyway: String) -> Bool {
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
    var isDaemonHere: Bool { hub.isDaemonHere }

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

    /// The diff that shows because its file was selected. The next file selected takes its tab.
    @ObservationIgnored private var previewedDiff: (task: Int64, path: String)?

    func previewDiff(_ path: String) {
        guard let task = selectedTaskID else { return }
        let tab = PaneTab(.diff, path)
        workbench.edit { layout in
            guard !layout.tabs.contains(tab) else { return layout.activate(tab.id) }
            if let old = previewedDiff, old.task == task, layout.tabs.contains(PaneTab(.diff, old.path)) {
                layout.replace(PaneTab(.diff, old.path).id, with: tab)
                layout.activate(tab.id)
            } else {
                layout.open(tab)
            }
            previewedDiff = (task, path)
        }
    }

    func keepDiff(_ path: String) {
        openDiff(path)
        if previewedDiff?.path == path { previewedDiff = nil }
    }

    // MARK: - Where typing goes

    func activate(_ tab: PaneTab) {
        workbench.edit { $0.activate(tab.id) }
        giveKeys()
    }

    /// A click in a pane that no text field or terminal took for itself.
    func clicked(pane: Int) {
        let isOther = workbench.layout.focused != pane
        if isOther { workbench.edit { $0.focus(pane) } }
        // What is typed after a click elsewhere must not still go to a shell.
        if workbench.layout.focusedPane.activeTab?.kind == .terminal || (isOther && window?.firstResponder is SmindTerminalView) { giveKeys() }
    }

    /// Typing follows the user's click, also when what is on screen does not change by it.
    private func giveKeys() {
        guard let task = selectedTaskID, let tab = workbench.layout.focusedPane.activeTab else { return }
        switch tab.kind {
        // One that is only being opened takes the keys once it is on screen.
        case .terminal: shells.shell(tab.value, in: task).screen?.takeKeys()
        case .chat: promptField.focus()
        case .file, .diff, .plugin: if window?.firstResponder is SmindTerminalView { window?.makeFirstResponder(nil) }
        }
    }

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
    /// What the window's title bar says: the open task, else the page of the main window.
    var windowTitle: String { WindowTitle.text(task: selectedTask?.title, page: isMain ? page.title : nil) }

    private enum Keys {
        static let showsTerminal = "showsTerminal"
        static let selectedTask = "selectedTask"
        static let sidePage = "sidePage"
        static let showsSidePanel = "showsSidePanel"
    }

    /// The main window, with a hub of its own unless it is given one, or a window for one task.
    init(hub: Hub = Hub(), task: Int64? = nil) {
        self.hub = hub
        isMain = task == nil
        chat = ChatModel(memory: hub.memory, drafts: hub.drafts)
        shells = Shells(names: hub.shellNames)
        workbench = Workbench(layouts: hub.layouts, chat: chat)
        opensTerminal = UserDefaults.standard.bool(forKey: Keys.showsTerminal)
        // Come back to the task that was open last time.
        selectedTaskID = task ?? UserDefaults.standard.object(forKey: Keys.selectedTask) as? Int64
        if let selectedTaskID { visits.visit(selectedTaskID) }
        hub.add(self)
        openSelection()
    }

    private func openSelection() {
        // First: it knows which of the task's chats was open.
        let isNew = selectedTaskID.map { !workbench.knows($0) } ?? false
        workbench.open(taskID: selectedTaskID)
        chat.open(taskID: selectedTaskID)
        if isNew, opensTerminal { wantsTerminal = selectedTaskID } else { wantsTerminal = nil }
        worktree.open(taskID: selectedTaskID)
        family.open(taskID: selectedTaskID)
    }

    /// Goes to a task as the user asked: in this window, or in the one that has it already. A task is never open twice,
    /// so what is typed for it is in one place.
    func select(_ task: Int64?) {
        guard let task, task != selectedTaskID else {
            if isMain, task == nil { selectedTaskID = nil }
            return
        }
        if isMain, !hub.windows.contains(where: { $0.selectedTaskID == task }) { selectedTaskID = task } else { hub.open(task: task) }
    }
}
