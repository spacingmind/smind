import AppKit
import SmindKit
import SwiftUI

@main
struct SmindMacApp: App {
    @State private var app = AppModel()
    @AppStorage(MenuBarItems.isShownKey) private var showsMenuBarItem = true
    @NSApplicationDelegateAdaptor private var delegate: AppDelegate

    var body: some Scene {
        Window("sMind Native", id: "main") {
            RootView()
                .environment(app)
                .frame(minWidth: 760, minHeight: 480)
                .task {
                    delegate.hub = app.hub
                    app.hub.startOnce()
                }
        }
        .defaultSize(width: 1180, height: 760)
        .commands { AppCommands(app: app) }

        Settings { SettingsView().environment(app) }

        MenuBarExtra(isInserted: $showsMenuBarItem) { MenuBarItems(hub: app.hub) } label: { MenuBarLabel(hub: app.hub) }
    }
}

@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate {
    var hub: Hub?

    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        hub?.mayQuit() == false ? .terminateCancel : .terminateNow
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { false }

    /// The Dock icon was clicked.
    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows: Bool) -> Bool {
        if !hasVisibleWindows { hub?.bringForward() }
        return hasVisibleWindows
    }

    /// The Dock icon's own menu.
    func applicationDockMenu(_ sender: NSApplication) -> NSMenu? {
        guard let hub, !hub.sidebar.waiting.isEmpty else { return nil }
        let menu = NSMenu()
        for run in hub.sidebar.waiting.suffix(8).reversed() {
            let item = NSMenuItem(title: hub.sidebar.task(run.taskID)?.title ?? "A task", action: #selector(openWaiting), keyEquivalent: "")
            (item.target, item.representedObject) = (self, run)
            menu.addItem(item)
        }
        return menu
    }

    @objc private func openWaiting(_ item: NSMenuItem) {
        if let run = item.representedObject as? SidebarModel.WaitingRun { hub?.open(task: run.taskID, chat: run.chatID) }
    }

    /// The daemon lives on. A tunnel to another one has no more use.
    func applicationWillTerminate(_ notification: Notification) { SSHTunnel.closeAll() }
}

private struct AppCommands: Commands {
    @Bindable var app: AppModel
    @AppStorage("toolDetail") private var toolDetail = ToolDetail.auto

    /// In what has the focus: a terminal and a text view bring their own find bar.
    private func find() {
        if app.workbench.layout.focusedPane.activeTab?.kind == .chat {
            app.findsInChat = true
        } else {
            let item = NSMenuItem()
            item.tag = NSTextFinder.Action.showFindInterface.rawValue
            NSApp.sendAction(#selector(NSResponder.performTextFinderAction(_:)), to: nil, from: item)
        }
    }

    private func step(_ by: Int) { if let tab = app.workbench.layout.neighbour(by) { app.workbench.edit { $0.activate(tab.id) } } }

    private func go(_ index: Int) {
        let tabs = app.workbench.layout.focusedPane.tabs
        if tabs.indices.contains(index) { app.workbench.edit { $0.activate(tabs[index].id) } }
    }

    var body: some Commands {
        CommandGroup(replacing: .newItem) {
            Button("New Task…") { app.newTask() }
                .keyboardShortcut("n", modifiers: [.command, .shift])
                .disabled(app.sidebar.sections.isEmpty)
            Button("New Chat") { Task { await app.chat.newChat() } }
                .keyboardShortcut("n")
                .disabled(app.selectedTask == nil)
            Divider()
            Button("Add Project…") { app.sheet = .addProject }
                .keyboardShortcut("o")
                .disabled(!app.sidebar.hasLoaded)
        }
        // ⌘W closes a tab first, as in other apps with tabs.
        CommandGroup(replacing: .saveItem) {
            Button("Save") { if let file = app.focusedFile { Task { await file.save() } } }
                .keyboardShortcut("s")
                .disabled(app.focusedFile?.isDirty != true)
            Button("Close Tab") {
                if NSApp.keyWindow?.identifier?.rawValue.contains("main") == false || app.workbench.layout.tabs.isEmpty {
                    NSApp.keyWindow?.performClose(nil)
                } else {
                    app.closeTab()
                }
            }
            .keyboardShortcut("w")
            Button("Close Window") { NSApp.keyWindow?.performClose(nil) }
                .keyboardShortcut("w", modifiers: [.command, .shift])
        }
        CommandMenu("Tab") {
            Group {
            Button("New Terminal") { app.newTerminal() }.keyboardShortcut("t")
            Button("New Terminal to the Right") { app.newTerminal(at: .right) }.keyboardShortcut("d")
            Button("New Terminal Below") { app.newTerminal(at: .bottom) }.keyboardShortcut("d", modifiers: [.command, .shift])
            Divider()
            Button("Next Tab") { step(1) }.keyboardShortcut("]", modifiers: [.command, .shift])
            Button("Previous Tab") { step(-1) }.keyboardShortcut("[", modifiers: [.command, .shift])
            ForEach(1..<10) { number in
                Button("Tab \(number)") { go(number - 1) }.keyboardShortcut(KeyEquivalent(Character("\(number)")))
            }
            }
            .disabled(app.selectedTask == nil)
        }
        CommandGroup(after: .textEditing) {
            Button("Find…") { find() }
                .keyboardShortcut("f")
                .disabled(app.selectedTask == nil)
        }
        CommandGroup(after: .sidebar) {
            Toggle("Show Terminal", isOn: Binding(get: { app.showsTerminal }, set: { _ in app.toggleTerminal() }))
                .disabled(app.selectedTask == nil)
                .keyboardShortcut("`", modifiers: .control)
            Button("Show Files") { app.show(.files) }.keyboardShortcut("e", modifiers: [.command, .shift]).disabled(app.selectedTask == nil)
            Button("Show Changes") { app.show(.changes) }.keyboardShortcut("g", modifiers: [.command, .shift]).disabled(app.selectedTask == nil)
            Button("Show Pull Request") { app.show(.pullRequest) }.keyboardShortcut("p", modifiers: [.command, .shift]).disabled(app.selectedTask == nil)
            Toggle("Side Panel", isOn: $app.showsSidePanel).keyboardShortcut("0", modifiers: [.command, .option]).disabled(app.selectedTask == nil)
            Picker("Tool Calls", selection: $toolDetail) {
                Text("Fold in Finished Turns").tag(ToolDetail.auto)
                Text("Show Each").tag(ToolDetail.detailed)
                Text("Always Fold").tag(ToolDetail.overview)
            }
            // A menu has nothing of the window's environment.
            Menu("Connection") { ConnectionPicker().environment(app) }
            Button("Reconnect to Daemon") { app.hub.reconnect() }
                .keyboardShortcut("r")
        }
    }
}
