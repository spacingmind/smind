import SmindKit
import SwiftUI

struct SettingsView: View {
    @Environment(AppModel.self) private var app
    @AppStorage(TerminalSettings.gpuKey) private var usesGPU = true
    @AppStorage(TerminalSettings.fontSizeKey) private var fontSize = TerminalSettings.defaultFontSize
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
