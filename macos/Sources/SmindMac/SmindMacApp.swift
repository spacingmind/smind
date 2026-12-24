import AppKit
import SmindKit
import SwiftUI

@main
struct SmindMacApp: App {
    @State private var app = AppModel()

    var body: some Scene {
        Window("sMind Native", id: "main") {
            RootView()
                .environment(app)
                .frame(minWidth: 760, minHeight: 480)
                .task { app.start() }
        }
        .defaultSize(width: 1180, height: 760)
        .commands { AppCommands(app: app) }

        Settings { SettingsView().environment(app) }
    }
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
            Picker("Tool Calls", selection: $toolDetail) {
                Text("Fold in Finished Turns").tag(ToolDetail.auto)
                Text("Show Each").tag(ToolDetail.detailed)
                Text("Always Fold").tag(ToolDetail.overview)
            }
            Button("Reconnect to Daemon") { app.reconnect() }
                .keyboardShortcut("r")
        }
    }
}
