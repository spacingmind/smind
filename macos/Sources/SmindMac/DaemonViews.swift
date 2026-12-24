import AppKit
import SmindKit
import SwiftUI

/// Says so when the daemon is away or old, with the next step. What is on screen stays, as last known.
struct ConnectionBanner: View {
    @Environment(AppModel.self) private var app
    @AppStorage("dismissedDaemonUpdate") private var dismissed = ""

    var body: some View {
        let daemon = app.localDaemon
        if case .waiting(let reason) = app.connection.phase {
            if case .passwordNeeded(let wrong) = app.connection.problem {
                PasswordBar(name: app.connections.selected.name, wrong: wrong)
            } else {
                let isTooOld = app.isDaemonHere && daemon.status?.owner == DaemonStatus.Owner.none && daemon.status?.isTooOldForDatabase == true
                bar("bolt.horizontal.circle", isTooOld ? DaemonError.tooOldForDatabase.localizedDescription : daemon.error ?? reason) {
                    if app.isDaemonHere, let status = daemon.status, status.owner == .none {
                        DaemonStartButton(status: status)
                    }
                    Button("Retry Now") { app.connection.retryNow() }
                    if !app.isDaemonHere { Button("Use This Mac") { app.connect(to: app.connections.local) } }
                }
            }
        } else if app.isDaemonHere, daemon.isUpdateOffered, let version = daemon.status?.version, let bundled = daemon.bundled, dismissed != "\(version.text) \(bundled.text)" {
            bar("arrow.down.circle", "The daemon (\(version.text)) is older than this app (\(bundled.text)).") {
                Button("Update…") { app.sheet = .updateDaemon }
                Button("Not Now") { dismissed = "\(version.text) \(bundled.text)" }
            }
        }
    }

    private func bar(_ symbol: String, _ text: String, @ViewBuilder _ buttons: () -> some View) -> some View {
        HStack(spacing: 10) {
            Image(systemName: symbol).foregroundStyle(.orange)
            Text(text).lineLimit(4).textSelection(.enabled)
            Spacer(minLength: 8)
            buttons()
        }
        .bannerShape()
    }
}

extension View {
    func bannerShape() -> some View {
        font(.callout).padding(.horizontal, 14).padding(.vertical, 8).background(.bar).overlay(alignment: .bottom) { Divider() }
    }
}

/// Starts the installed daemon, or offers to install the one inside of the app.
struct DaemonStartButton: View {
    @Environment(AppModel.self) private var app
    let status: DaemonStatus

    var body: some View {
        let daemon = app.localDaemon
        if daemon.running != nil { ProgressView().controlSize(.small) } else if status.isInstalled, !status.isTooOldForDatabase {
            Button("Start Daemon") { app.runDaemon(.start) }
        } else if daemon.bundled != nil {
            Button(status.isInstalled ? "Update Daemon…" : "Install Daemon…") { app.sheet = .updateDaemon }
        }
    }
}

private struct PasswordBar: View {
    @Environment(AppModel.self) private var app
    let name: String
    let wrong: String?
    @State private var password = ""
    @State private var isBusy = false
    @State private var error: String?

    var body: some View {
        HStack(spacing: 10) {
            Image(systemName: "lock.fill").foregroundStyle(.orange)
            Text(error ?? wrong ?? "\(name) wants its password.").foregroundStyle(error ?? wrong == nil ? Color.primary : .red)
            Spacer(minLength: 8)
            SecureField("Password", text: $password).textFieldStyle(.roundedBorder).frame(width: 200).onSubmit(logIn)
            Button("Log In", action: logIn).disabled(password.isEmpty || isBusy)
        }
        .bannerShape()
    }

    private func logIn() {
        guard !password.isEmpty, !isBusy else { return }
        isBusy = true
        Task {
            do {
                try await app.logIn(password)
                error = nil
            } catch { self.error = error.localizedDescription }
            password = ""
            isBusy = false
        }
    }
}

/// Before the daemon is installed or replaced: what that means for what runs now.
struct UpdateDaemonSheet: View {
    @Environment(AppModel.self) private var app

    var body: some View {
        let daemon = app.localDaemon
        let isInstalled = daemon.status?.isInstalled == true
        let running = app.connection.phase == .connected && app.isDaemonHere ? app.sidebar.runningCount : 0
        ActionSheet(title: isInstalled ? "Update the daemon" : "Install the daemon", action: isInstalled ? "Update" : "Install", isEnabled: daemon.bundled != nil) {
            guard await app.localDaemon.run(.install) else { throw ActionFailure(app.localDaemon.error ?? "That did not work.") }
            app.localDaemon.dismissError()
            app.connection.retryNow()
            return true
        } content: {
            VStack(alignment: .leading, spacing: 10) {
                Text("This app brings version \(daemon.bundled?.text ?? "unknown")." + (daemon.status?.version.map { " Version \($0.text) runs now." } ?? ""))
                if running > 0 {
                    Label(running == 1 ? "One turn is running. It will be stopped." : "\(running) turns are running. They will be stopped.", systemImage: "exclamationmark.triangle.fill")
                        .foregroundStyle(.orange)
                }
                if daemon.isBundledUnreleased { UnreleasedWarning() }
                Text("The daemon keeps running when you quit this app. The sMind desktop app uses the same one.").foregroundStyle(.secondary)
            }
            .fixedSize(horizontal: false, vertical: true)
        }
        .task { await daemon.refresh() }
    }
}

/// Shown wherever the user can install the daemon of such a build.
struct UnreleasedWarning: View {
    var body: some View {
        Label(
            "This is a build from a branch and not a release. Its daemon may change your sMind database so that the released sMind app can no longer open it. Make a copy of the .smind folder first if you use that app too.",
            systemImage: "exclamationmark.triangle.fill"
        )
        .foregroundStyle(.orange)
        .fixedSize(horizontal: false, vertical: true)
    }
}

struct DaemonSettings: View {
    @Environment(AppModel.self) private var app
    @AppStorage(AppModel.startsDaemonKey) private var starts = true
    @State private var takesOver = false
    @State private var port = ""

    var body: some View {
        let daemon = app.localDaemon
        let status = daemon.status
        Form {
            Section("The daemon on this Mac") {
                LabeledContent("Status", value: status.map { $0.isReachable ? "Running" : "Not running" } ?? "Checking")
                if let version = status?.version { LabeledContent("Version", value: version.text) }
                LabeledContent("Looked after by", value: owner(status))
                if case .untouchable(let why) = status?.owner { Text(why).foregroundStyle(.secondary) }
                if status?.isTooOldForDatabase == true, status?.isReachable != true {
                    Text("A newer sMind has changed the database. The installed daemon is too old to open it.").foregroundStyle(.orange)
                }
                if let error = daemon.error { ErrorText(error) }
                HStack {
                    if let status {
                        switch status.owner {
                        case .none: DaemonStartButton(status: status)
                        case .ours:
                            Button("Restart") { app.runDaemon(.restart) }.disabled(!status.isInstalled)
                                .help(status.isInstalled ? "Turns that run now are stopped" : "This one was started another way. Install the app's own first.")
                            if daemon.bundled != nil { Button(daemon.isUpdateOffered ? "Update…" : "Install This App's Version…") { app.sheet = .updateDaemon } }
                        case .someoneElses: Button("Take Over…") { takesOver = true }
                        case .untouchable: EmptyView()
                        }
                    }
                    Spacer()
                    if daemon.running != nil { ProgressView().controlSize(.small) }
                    Button("Show Log") { NSWorkspace.shared.activateFileViewerSelecting([daemon.daemon.layout.log]) }
                }
                .disabled(daemon.running != nil)
            }
            Section {
                Toggle("Start it when this app opens", isOn: $starts)
                TextField("Port", text: $port).onSubmit(setPort)
            } footer: {
                Text("Where this app looks for it. The daemon itself takes its port from its own settings.").foregroundStyle(.secondary)
            }
            Button("Run Setup Again…") { app.sheet = .firstRun }
        }
        .formStyle(.grouped)
        .task {
            port = app.connections.local.detail.split(separator: ":").last.map(String.init) ?? ""
            while !Task.isCancelled {
                await daemon.refresh()
                try? await Task.sleep(for: .seconds(3))
            }
        }
        .confirmationDialog("Look after the running daemon?", isPresented: $takesOver) {
            Button("Take Over") { app.runDaemon(.takeOver) }
        } message: {
            Text("It keeps running. From then on this app may restart and update it.")
        }
    }

    private func owner(_ status: DaemonStatus?) -> String {
        switch status?.owner {
        case .ours: "The sMind apps"
        case .someoneElses: "Nobody. It was started another way."
        case .untouchable: "Another program"
        case .some(.none), nil: "Nobody"
        }
    }

    private func setPort() {
        guard let number = Int(port.trimmingCharacters(in: .whitespaces)), (1...65535).contains(number) else { return }
        app.useLocal(port: number)
    }
}
