import AppKit
import SmindKit
import SwiftUI

/// Everything the user can start from a menu, the palette or the keyboard, in one list. The window it acts on is the
/// one in front.
@MainActor
struct AppAction: Identifiable {
    enum Section: String, CaseIterable { case general = "General", navigation = "Navigation", tabs = "Tabs and Panes", agent = "Agent" }

    var id: String
    var title: String
    var section: Section
    var symbol = "command"
    var standard: Shortcut?
    /// Other words that find it.
    var words: [String] = []
    /// Not in the palette: it opens the palette, or needs a number.
    var isHidden = false
    var tool: String?
    var isEnabled: @MainActor (AppModel) -> Bool = { _ in true }
    var run: @MainActor (AppModel) -> Void

    static let all: [AppAction] = general + navigation + tabs + agent
    private static let byID = Dictionary(uniqueKeysWithValues: all.map { ($0.id, $0) })
    static func named(_ id: String) -> AppAction {
        guard let found = byID[id] else { preconditionFailure("no action \(id)") }
        return found
    }

    /// Menu items that are no actions of this list.
    static let fixed: [Shortcut: String] = {
        var keys = [Shortcut("s"): "Save", Shortcut("w", [.command, .shift]): "Close Window"]
        for number in 1...9 {
            keys[Shortcut("\(number)")] = "Tab \(number)"
            keys[Shortcut("\(number)", [.control])] = "Task \(number)"
        }
        return keys
    }()

    private static func hasTask(_ app: AppModel) -> Bool { app.selectedTask != nil }

    private static let general: [AppAction] = [
        AppAction(id: "palette.open", title: "Command Palette…", section: .general, standard: Shortcut("k"), isHidden: true) { $0.finder = $0.finder == .commands ? nil : .commands },
        AppAction(id: "shortcuts.help", title: "Keyboard Shortcuts", section: .general, symbol: "keyboard", standard: Shortcut("/"), words: ["keys", "help"]) { $0.showsShortcuts = true },
        AppAction(id: "settings.open", title: "Settings…", section: .general, symbol: "gearshape", words: ["preferences"]) { $0.hub.openSettings() },
        AppAction(id: "connection.retry", title: "Reconnect to Daemon", section: .general, symbol: "arrow.clockwise", standard: Shortcut("r"), words: ["reload", "refresh"]) { $0.hub.reconnect() },
        AppAction(id: "setup.run", title: "Run Setup Again…", section: .general, symbol: "wand.and.stars", words: ["welcome", "agents"]) {
            $0.hub.bringForward()
            $0.hub.main?.sheet = .firstRun
        },
        AppAction(id: "updates.check", title: "Check for Updates…", section: .general, symbol: "arrow.down.circle", words: ["upgrade", "version"]) { $0.hub.checkForUpdates() },
        AppAction(id: "usage.open", title: "Usage", section: .general, symbol: "gauge.with.dots.needle.67percent", standard: Shortcut("u", [.command, .shift]), words: ["plan", "limits", "tokens", "cost", "quota"]) { $0.hub.openUsage() },
        AppAction(id: "zoom.in", title: "Zoom In", section: .general, symbol: "plus.magnifyingglass", standard: Shortcut("="), words: ["bigger", "larger", "text"]) { _ in Look.settings.zoomIn() },
        AppAction(id: "zoom.out", title: "Zoom Out", section: .general, symbol: "minus.magnifyingglass", standard: Shortcut("-"), words: ["smaller", "text"]) { _ in Look.settings.zoomOut() },
        AppAction(id: "zoom.reset", title: "Actual Size", section: .general, symbol: "1.magnifyingglass", standard: Shortcut("0"), words: ["zoom", "reset", "100%"]) { _ in Look.settings.zoom = 1 },
        AppAction(id: "theme.cycle", title: "Switch Between Light, Dark and System", section: .general, symbol: "circle.lefthalf.filled", standard: Shortcut("t", [.command, .option]), words: ["theme", "appearance"]) { _ in
            Look.settings.nextScheme()
        },
        AppAction(id: "logs.open", title: "Open Log Folder", section: .general, symbol: "folder", words: ["diagnostics"]) { _ in NSWorkspace.shared.open(AppLog.folder) },
        AppAction(id: "github.open", title: "sMind on GitHub", section: .general, symbol: "arrow.up.right.square", words: ["source", "issues"]) { _ in
            if let url = URL(string: "https://github.com/spacingmind/smind") { NSWorkspace.shared.open(url) }
        },
    ]

    func isVisible(in hub: Hub) -> Bool { tool.map { hub.tools.isOn($0) } ?? true }

    private static func open(_ page: AppModel.Page, words: [String]) -> AppAction {
        AppAction(id: "\(page.rawValue).open", title: page.title, section: .navigation, symbol: page.symbol,
                  words: words, tool: page.rawValue, isEnabled: { $0.isMain && $0.pages.contains(page) }) { $0.show(page) }
    }

    private static let navigation: [AppAction] = [
        AppAction(id: "sidebar.toggle", title: "Toggle Sidebar", section: .navigation, symbol: "sidebar.left", standard: Shortcut("b"), isEnabled: { $0.isMain }) { app in
            app.columns = app.columns == .detailOnly ? .all : .detailOnly
        },
        AppAction(id: "panel.toggle", title: "Toggle Side Panel", section: .navigation, symbol: "sidebar.right", standard: Shortcut("0", [.command, .option]), isEnabled: hasTask) { $0.showsSidePanel.toggle() },
        AppAction(id: "panel.files", title: "Show Files", section: .navigation, symbol: "folder", standard: Shortcut("e", [.command, .shift]), isEnabled: hasTask) { $0.show(.files) },
        AppAction(id: "panel.changes", title: "Show Changes", section: .navigation, symbol: "plus.forwardslash.minus", standard: Shortcut("g", [.command, .shift]), words: ["diff"], isEnabled: hasTask) { $0.show(.changes) },
        AppAction(id: "panel.pullRequest", title: "Show Pull Request", section: .navigation, symbol: "arrow.triangle.pull", standard: Shortcut("p", [.command, .shift]), isEnabled: hasTask) { $0.show(.pullRequest) },
        AppAction(id: "panel.agents", title: "Show Agents", section: .navigation, symbol: "list.bullet.indent", standard: Shortcut("a", [.command, .shift]), words: ["sub-tasks", "tree", "context", "cost"], isEnabled: hasTask) { $0.show(.agents) },
        AppAction(id: "home.open", title: "Home", section: .navigation, symbol: "house", standard: Shortcut("h", [.command, .shift]), words: ["start"], isEnabled: { $0.isMain }) { $0.show(.home) },
        AppAction(id: "inbox.open", title: "Inbox", section: .navigation, symbol: "tray", standard: Shortcut("i", [.command, .shift]), words: ["waiting", "approve"], isEnabled: { $0.isMain }) { $0.show(.inbox) },
        open(.goals, words: ["outcome", "budget", "company"]),
        open(.automations, words: ["schedule", "cron"]),
        AppAction(id: "task.new", title: "New Task…", section: .navigation, symbol: "square.and.pencil", standard: Shortcut("n", [.command, .shift]), isEnabled: { !$0.sidebar.sections.isEmpty }) { $0.newTask() },
        AppAction(id: "task.window", title: "Open Task in Its Own Window", section: .navigation, symbol: "macwindow.on.rectangle", standard: Shortcut("n", [.command, .control]), isEnabled: { $0.isMain && $0.selectedTask != nil }) { app in
            if let task = app.selectedTask { app.hub.openWindow(for: task) }
        },
        AppAction(id: "project.add", title: "Add Project…", section: .navigation, symbol: "folder.badge.plus", standard: Shortcut("o"), words: ["workspace", "clone", "repository"], isEnabled: { $0.sidebar.hasLoaded }) { $0.sheet = .addProject },
        AppAction(id: "task.previous", title: "Previous Task", section: .navigation, symbol: "chevron.up", standard: Shortcut("["), isEnabled: { $0.isMain }) { $0.stepTask(-1) },
        AppAction(id: "task.next", title: "Next Task", section: .navigation, symbol: "chevron.down", standard: Shortcut("]"), isEnabled: { $0.isMain }) { $0.stepTask(1) },
        AppAction(id: "nav.back", title: "Back", section: .navigation, symbol: "chevron.left", standard: Shortcut("left", [.control, .command]), isEnabled: { $0.canGo(-1) }) { $0.go(-1) },
        AppAction(id: "nav.forward", title: "Forward", section: .navigation, symbol: "chevron.right", standard: Shortcut("right", [.control, .command]), isEnabled: { $0.canGo(1) }) { $0.go(1) },
        AppAction(id: "file.open", title: "Quick Open…", section: .navigation, symbol: "doc.text.magnifyingglass", standard: Shortcut("p"), words: ["file", "go to"], isEnabled: hasTask) { $0.finder = $0.finder == .files ? nil : .files },
        AppAction(id: "pane.find", title: "Find…", section: .navigation, symbol: "magnifyingglass", standard: Shortcut("f"), words: ["search"], isEnabled: hasTask) { $0.find() },
    ]

    private static let tabs: [AppAction] = [
        AppAction(id: "chat.new", title: "New Chat", section: .tabs, symbol: "plus.bubble", standard: Shortcut("n"), isEnabled: hasTask) { app in Task { await app.chat.newChat() } },
        AppAction(id: "terminal.new", title: "New Terminal", section: .tabs, symbol: "terminal", standard: Shortcut("t"), words: ["shell"], isEnabled: hasTask) { $0.newTerminal() },
        AppAction(id: "terminal.right", title: "New Terminal to the Right", section: .tabs, symbol: "rectangle.split.2x1", standard: Shortcut("d"), words: ["split"], isEnabled: hasTask) { $0.newTerminal(at: .right) },
        AppAction(id: "terminal.below", title: "New Terminal Below", section: .tabs, symbol: "rectangle.split.1x2", standard: Shortcut("d", [.command, .shift]), words: ["split"], isEnabled: hasTask) { $0.newTerminal(at: .bottom) },
        AppAction(id: "terminal.toggle", title: "Show or Hide Terminals", section: .tabs, symbol: "terminal", standard: Shortcut("`", [.control]), isEnabled: hasTask) { $0.toggleTerminal() },
        AppAction(id: "tab.close", title: "Close Tab", section: .tabs, symbol: "xmark", standard: Shortcut("w")) { $0.closeTabOrWindow() },
        AppAction(id: "tab.next", title: "Next Tab", section: .tabs, symbol: "arrow.right.to.line", standard: Shortcut("]", [.command, .shift]), isEnabled: hasTask) { $0.stepTab(1) },
        AppAction(id: "tab.previous", title: "Previous Tab", section: .tabs, symbol: "arrow.left.to.line", standard: Shortcut("[", [.command, .shift]), isEnabled: hasTask) { $0.stepTab(-1) },
        AppAction(id: "pane.split.right", title: "Move Tab to the Right", section: .tabs, symbol: "rectangle.righthalf.inset.filled.arrow.right", standard: Shortcut("\\"), words: ["split", "pane"], isEnabled: { $0.canMoveTab }) { $0.moveTab(to: .right) },
        AppAction(id: "pane.split.down", title: "Move Tab Below", section: .tabs, symbol: "rectangle.bottomhalf.inset.filled", standard: Shortcut("\\", [.command, .shift]), words: ["split", "pane"], isEnabled: { $0.canMoveTab }) { $0.moveTab(to: .bottom) },
        AppAction(id: "pane.move.next", title: "Move Tab to the Next Pane", section: .tabs, symbol: "arrow.right.square", standard: Shortcut("m", [.command, .shift]), isEnabled: { $0.canMoveTab && $0.workbench.layout.panes.count > 1 }) { $0.moveTabToNextPane() },
        AppAction(id: "pane.close", title: "Close Pane", section: .tabs, symbol: "xmark.rectangle", standard: Shortcut("w", [.command, .option]), isEnabled: { $0.workbench.layout.panes.count > 1 }) { $0.closePane() },
        focus("left", .left), focus("right", .right), focus("up", .top), focus("down", .bottom),
    ]

    private static func focus(_ name: String, _ edge: TaskLayout.Edge) -> AppAction {
        AppAction(
            id: "pane.focus.\(name)", title: "Focus Pane \(["left": "Left", "right": "Right", "up": "Above", "down": "Below"][name] ?? "")", section: .tabs,
            symbol: "arrow.\(name)", standard: Shortcut(name, [.command, .option]), isEnabled: { $0.workbench.layout.pane(toward: edge) != nil }
        ) { app in if let pane = app.workbench.layout.pane(toward: edge) { app.workbench.edit { $0.focus(pane) } } }
    }

    private static let agent: [AppAction] = [
        AppAction(id: "composer.focus", title: "Write to the Agent", section: .agent, symbol: "character.cursor.ibeam", standard: Shortcut("l"), words: ["composer", "focus", "message"], isEnabled: hasTask) { $0.focusComposer() },
        AppAction(id: "composer.quote", title: "Quote Selection in Message", section: .agent, symbol: "text.quote", standard: Shortcut("l", [.command, .shift]), words: ["add to chat", "send selection"], isEnabled: hasTask) { $0.quoteSelection() },
        AppAction(id: "run.stop", title: "Stop the Running Turn", section: .agent, symbol: "stop.circle", standard: Shortcut("."), words: ["interrupt", "cancel"], isEnabled: { $0.chat.liveRun != nil }) { app in
            if let run = app.chat.liveRun { Task { await app.chat.stop(run) } }
        },
    ]
}

extension Shortcut {
    var keyboard: KeyboardShortcut {
        let special: [String: KeyEquivalent] = [
            "left": .leftArrow, "right": .rightArrow, "up": .upArrow, "down": .downArrow, "return": .return, "escape": .escape, "tab": .tab, "space": .space, "delete": .delete,
        ]
        var flags: EventModifiers = []
        for modifier in modifiers {
            switch modifier {
            case .command: flags.insert(.command)
            case .option: flags.insert(.option)
            case .control: flags.insert(.control)
            case .shift: flags.insert(.shift)
            }
        }
        return KeyboardShortcut(special[key] ?? KeyEquivalent(Character(key)), modifiers: flags)
    }
}

extension Chord {
    /// What a menu item can take: one step. A chord of more is followed by `ChordDispatcher`.
    var keyboard: KeyboardShortcut? { isSingle ? steps[0].keyboard : nil }
}

/// A menu item for an action, with the user's keys. It acts on the window in front.
struct ActionItem: View {
    let hub: Hub
    let id: String
    var title: String?

    init(_ hub: Hub, _ id: String, title: String? = nil) { (self.hub, self.id, self.title) = (hub, id, title) }

    var body: some View {
        let action = AppAction.named(id), app = hub.front
        if action.isVisible(in: hub) {
            Button(title ?? action.title) { if let app { action.run(app) } }
                .keyboardShortcut(hub.shortcuts[id]?.keyboard)
                .disabled(app.map { !action.isEnabled($0) } ?? true)
        }
    }
}

extension AppModel {
    /// A list over the window that finds things by a few letters.
    enum Finder: Equatable { case commands, files }

    /// In what has the focus: a terminal and a text view bring their own find bar.
    func find() {
        if workbench.layout.focusedPane.activeTab?.kind == .chat {
            findsInChat = true
        } else {
            let item = NSMenuItem()
            item.tag = NSTextFinder.Action.showFindInterface.rawValue
            NSApp.sendAction(#selector(NSResponder.performTextFinderAction(_:)), to: nil, from: item)
        }
    }

    func stepTab(_ by: Int) { if let tab = workbench.layout.neighbour(by) { workbench.edit { $0.activate(tab.id) } } }

    func goToTab(_ number: Int) {
        let tabs = workbench.layout.focusedPane.tabs
        if tabs.indices.contains(number - 1) { workbench.edit { $0.activate(tabs[number - 1].id) } }
    }

    func stepTask(_ by: Int) {
        let order = sidebar.visible(git: git.byTask)
        guard !order.isEmpty else { return }
        guard let index = order.firstIndex(where: { $0.id == selectedTaskID }) else { return select(order[by > 0 ? 0 : order.count - 1].id) }
        select(order[(index + by + order.count) % order.count].id)
    }

    func goToTask(_ number: Int) {
        let order = sidebar.visible(git: git.byTask)
        if order.indices.contains(number - 1) { select(order[number - 1].id) }
    }

    /// ⌘W closes a tab first, as in other apps with tabs. In another window it closes that one.
    func closeTabOrWindow() {
        if let key = NSApp.keyWindow, key !== window { return key.performClose(nil) }
        if selectedTask == nil || workbench.layout.tabs.isEmpty { window?.performClose(nil) } else { closeTab() }
    }

    /// Chats stay in the main pane.
    var canMoveTab: Bool { selectedTask != nil && workbench.layout.focusedPane.activeTab.map { $0.kind != .chat } == true }

    func moveTab(to edge: TaskLayout.Edge) {
        let pane = workbench.layout.focusedPane
        if let tab = pane.activeTab { workbench.edit { $0.open(tab, beside: pane.id, at: edge) } }
    }

    func moveTabToNextPane() {
        let layout = workbench.layout
        guard let tab = layout.focusedPane.activeTab, let index = layout.panes.firstIndex(where: { $0.id == layout.focused }) else { return }
        let next = layout.panes[(index + 1) % layout.panes.count]
        workbench.edit { $0.move(tab.id, to: next.id) }
    }

    /// Asks once if any file has unsaved changes, and ends any terminal shells in the pane.
    func closePane() { closeTabs(workbench.layout.focusedPane.tabs) }

    func focusComposer() {
        if let chatID = chat.chatID, workbench.layout.main.activeTab?.kind != .chat { workbench.show(chat: chatID) }
        promptField.focus()
    }

    /// Whatever text is selected, wherever it is: the view that has it copies it, and the clipboard gets back what it had.
    func quoteSelection() {
        let board = NSPasteboard.general, before = board.changeCount
        let kept = (board.pasteboardItems ?? []).map { item in
            let copy = NSPasteboardItem()
            for type in item.types { if let data = item.data(forType: type) { copy.setData(data, forType: type) } }
            return copy
        }
        NSApp.sendAction(#selector(NSText.copy(_:)), to: nil, from: nil)
        guard board.changeCount != before, let text = board.string(forType: .string) else { return NSSound.beep() }
        board.clearContents()
        board.writeObjects(kept)
        send(toChat: text, about: "")
        focusComposer()
    }

    // MARK: - Back and forward

    private func exists(_ task: Int64) -> Bool { sidebar.task(task).map { $0.archivedAt == nil } ?? false }

    func canGo(_ step: Int) -> Bool { visits.canGo(step, exists: exists) }

    func go(_ step: Int) {
        if let task = visits.go(step, exists: exists) { select(task) }
    }
}
