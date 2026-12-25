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
                .frame(minWidth: CGFloat(WindowLimits.width), minHeight: CGFloat(WindowLimits.contentHeight))
                .task {
                    delegate.hub = app.hub
                    app.hub.startOnce()
                }
        }
        .defaultSize(width: 1180, height: 760)
        .commands { AppCommands(hub: app.hub) }

        Settings { SettingsView().environment(app) }
            .windowResizability(.contentMinSize)

        Window("Usage", id: UsageWindow.id) { UsageWindow().environment(app).modifier(Dressed()) }
            .defaultSize(width: 760, height: 560)

        MenuBarExtra(isInserted: $showsMenuBarItem) { MenuBarItems(hub: app.hub) } label: { MenuBarLabel(hub: app.hub) }
    }
}

@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate {
    var hub: Hub? {
        didSet {
            // Links that opened the app come before its window.
            if !urls.isEmpty { hub?.open(urls) }
            urls = []
        }
    }
    private var urls: [URL] = []

    func applicationDidFinishLaunching(_ notification: Notification) { AttachmentTemp.clean() }

    func application(_ application: NSApplication, open urls: [URL]) {
        if let hub { hub.open(urls) } else { self.urls += urls }
    }

    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        if hub?.mayQuit() == false { return .terminateCancel }
        hub?.drafts.flush()
        return .terminateNow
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

    /// The daemon lives on. A tunnel to another one has no more use, and previewed attachments are cleaned up.
    func applicationWillTerminate(_ notification: Notification) {
        SSHTunnel.closeAll()
        AttachmentTemp.clean()
    }
}

private struct AppCommands: Commands {
    let hub: Hub
    @AppStorage("toolDetail") private var toolDetail = ToolDetail.auto

    private func item(_ id: String, _ title: String? = nil) -> ActionItem { ActionItem(hub, id, title: title) }

    var body: some Commands {
        CommandGroup(replacing: .appInfo) {
            Button("About sMind Native") { AboutPanel.show(hub) }
            item("updates.check")
        }
        CommandGroup(replacing: .newItem) {
            item("home.open")
            item("inbox.open")
            item("task.new")
            item("chat.new")
            Divider()
            item("project.add")
            item("file.open")
            Divider()
            item("task.window")
        }
        CommandGroup(replacing: .saveItem) {
            Button("Save") { if let file = hub.front?.focusedFile { Task { await file.save() } } }
                .keyboardShortcut("s")
                .disabled(hub.front?.focusedFile?.isDirty != true)
            item("tab.close")
            Button("Close Window") { NSApp.keyWindow?.performClose(nil) }
                .keyboardShortcut("w", modifiers: [.command, .shift])
        }
        CommandGroup(after: .textEditing) {
            item("pane.find")
            item("composer.quote")
        }
        CommandGroup(replacing: .sidebar) {
            item("palette.open")
            Divider()
            item("sidebar.toggle", hub.front?.columns == .detailOnly ? "Show Sidebar" : "Hide Sidebar")
            item("panel.toggle", hub.front?.showsSidePanel == true ? "Hide Side Panel" : "Show Side Panel")
            item("panel.files")
            item("panel.changes")
            item("panel.pullRequest")
            item("panel.agents")
            item("terminal.toggle", hub.front?.showsTerminal == true ? "Hide Terminals" : "Show Terminals")
            Divider()
            Picker("Tool Calls", selection: $toolDetail) {
                Text("Fold in Finished Turns").tag(ToolDetail.auto)
                Text("Show Each").tag(ToolDetail.detailed)
                Text("Always Fold").tag(ToolDetail.overview)
            }
            Divider()
            item("zoom.in")
            item("zoom.out")
            item("zoom.reset")
            item("theme.cycle")
            Divider()
            // A menu has nothing of the window's environment.
            if let app = hub.front { Menu("Connection") { ConnectionPicker().environment(app) } }
            item("connection.retry")
            Divider()
        }
        CommandMenu("Go") {
            item("nav.back")
            item("nav.forward")
            Divider()
            item("task.previous")
            item("task.next")
            Menu("Task by Number") {
                ForEach(1..<10) { number in
                    Button("Task \(number)") { hub.main?.goToTask(number) }.keyboardShortcut(KeyEquivalent(Character("\(number)")), modifiers: .control)
                }
            }
            Divider()
            item("composer.focus")
            item("run.stop")
        }
        CommandMenu("Tab") {
            item("terminal.new")
            item("terminal.right")
            item("terminal.below")
            Divider()
            item("tab.next")
            item("tab.previous")
            Menu("Tab by Number") {
                ForEach(1..<10) { number in
                    Button("Tab \(number)") { hub.front?.goToTab(number) }.keyboardShortcut(KeyEquivalent(Character("\(number)")))
                }
            }
            Divider()
            item("pane.split.right")
            item("pane.split.down")
            item("pane.move.next")
            Menu("Focus Pane") {
                item("pane.focus.left", "Left")
                item("pane.focus.right", "Right")
                item("pane.focus.up", "Above")
                item("pane.focus.down", "Below")
            }
            item("pane.close")
        }
        CommandGroup(replacing: .help) {
            item("shortcuts.help")
            item("setup.run")
            Divider()
            item("logs.open")
            item("github.open")
        }
    }
}

/// The system's own panel, with the daemon this app talks to.
enum AboutPanel {
    @MainActor static func show(_ hub: Hub) {
        let version = hub.localDaemon.status?.version?.text
        let daemon = hub.isDaemonHere ? version.map { "Daemon \($0) on this Mac" } ?? "No daemon runs on this Mac" : "Connected to \(hub.connections.selected.name)"
        let style = NSMutableParagraphStyle()
        style.alignment = .center
        NSApp.activate(ignoringOtherApps: true)
        NSApp.orderFrontStandardAboutPanel(options: [
            .credits: NSAttributedString(string: daemon, attributes: [
                .font: NSFont.systemFont(ofSize: NSFont.smallSystemFontSize), .foregroundColor: NSColor.secondaryLabelColor, .paragraphStyle: style,
            ]),
        ])
    }
}
