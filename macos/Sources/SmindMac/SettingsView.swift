import SmindKit
import SwiftUI

struct SettingsView: View {
    var body: some View {
        TabView {
            GeneralPreferences().tabItem { Label("General", systemImage: "gearshape") }
            NoticePreferences().tabItem { Label("Notifications", systemImage: "bell.badge") }
            ShortcutList(isEditable: true).padding(16).tabItem { Label("Shortcuts", systemImage: "keyboard") }
            TerminalPreferences().tabItem { Label("Terminal", systemImage: "terminal") }
            DaemonSettings().tabItem { Label("Daemon", systemImage: "gearshape.2") }
            ConnectionSettings().tabItem { Label("Connections", systemImage: "network") }
        }
        .frame(width: 620, height: 480)
    }
}

private struct GeneralPreferences: View {
    @AppStorage(MenuBarItems.isShownKey) private var showsMenuBarItem = true

    var body: some View {
        Form {
            Section("App") {
                Toggle(isOn: $showsMenuBarItem) {
                    Text("Show in the menu bar")
                    Text("How many runs wait for you. The Dock icon shows the number either way. Closing the window leaves the app open.")
                }
            }
        }
        .formStyle(.grouped)
    }
}

private struct TerminalPreferences: View {
    @AppStorage(TerminalSettings.gpuKey) private var usesGPU = true
    @AppStorage(TerminalSettings.fontSizeKey) private var fontSize = TerminalSettings.defaultFontSize
    @AppStorage(TerminalSettings.fontKey) private var fontName = ""
    @AppStorage(TerminalSettings.themeKey) private var theme = TerminalTheme.system
    @AppStorage(TerminalSettings.scrollbackKey) private var scrollback = TerminalSettings.defaultScrollback

    var body: some View {
        Form {
            Section("Terminal") {
                Picker("Font", selection: $fontName) {
                    Text("System").tag("")
                    ForEach(TerminalSettings.fontFamilies, id: \.self) { Text($0).tag($0) }
                }
                Picker("Colors", selection: $theme) {
                    Text("Follow the System").tag(TerminalTheme.system)
                    ForEach(TerminalTheme.all) { Text($0.name).tag($0.id) }
                }
                Picker("Lines kept", selection: $scrollback) {
                    ForEach([1000, 5000, 20_000, 100_000], id: \.self) { Text($0.formatted()).tag($0) }
                }
                Stepper("Font size: \(Int(fontSize))", value: $fontSize, in: 9...24)
                Toggle("Draw with the GPU", isOn: $usesGPU)
            }
        }
        .formStyle(.grouped)
    }
}
