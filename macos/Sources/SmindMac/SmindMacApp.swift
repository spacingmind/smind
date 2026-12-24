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
        CommandGroup(after: .textEditing) {
            Button("Find in Chat") { app.findsInChat = true }
                .keyboardShortcut("f")
                .disabled(app.chat.chatID == nil)
        }
        CommandGroup(after: .sidebar) {
            Toggle("Show Terminal", isOn: $app.showsTerminal)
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
