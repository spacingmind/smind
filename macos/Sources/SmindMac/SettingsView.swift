import SmindKit
import SwiftUI

struct SettingsView: View {
    @Environment(AppModel.self) private var app
    @AppStorage(TerminalSettings.gpuKey) private var usesGPU = true
    @AppStorage(TerminalSettings.fontSizeKey) private var fontSize = TerminalSettings.defaultFontSize
    @AppStorage(TerminalSettings.fontKey) private var fontName = ""
    @AppStorage(TerminalSettings.themeKey) private var theme = TerminalTheme.system
    @AppStorage(TerminalSettings.scrollbackKey) private var scrollback = TerminalSettings.defaultScrollback
    @State private var address = ""

    private var endpoint: Endpoint? { Endpoint(text: address) }

    var body: some View {
        Form {
            Section {
                TextField("Daemon address", text: $address)
                    .onSubmit(connect)
                Button("Connect", action: connect)
                    .disabled(endpoint == nil)
            } footer: {
                Text(endpoint == nil ? "Only a daemon on this Mac works, such as 127.0.0.1:4648." : "This trial connects to a daemon on this Mac.")
                    .foregroundStyle(.secondary)
            }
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
        .frame(width: 440)
        .fixedSize(horizontal: false, vertical: true)
        .onAppear { address = app.endpoint.label }
    }

    private func connect() {
        if let endpoint { app.connect(to: endpoint) }
    }
}
