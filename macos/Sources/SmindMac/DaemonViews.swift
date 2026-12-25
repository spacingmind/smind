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
                PasswordBar(name: app.connections.selected.name, wrong: wrong).id(app.connections.selectedID)
            } else {
                let status = app.isDaemonHere ? daemon.status : nil
                bar("bolt.horizontal.circle", (status?.obstacle ?? (app.isDaemonHere ? daemon.error : nil)) ?? reason) {
                    if let status, status.owner == .none {
                        DaemonStartButton(status: status)
                    } else if let status, status.owner == .ours, status.isRunningTooOld, daemon.bundled != nil {
                        Button("Update Daemon…") { app.sheet = .updateDaemon }
                    }
                    Button("Retry Now") { app.connection.retryNow() }
                    if !app.isDaemonHere { Button("Use This Mac") { app.hub.connect(to: app.connections.local) } }
                }
            }
        } else if app.isDaemonHere, daemon.isUpdateOffered, let version = daemon.status?.version, let bundled = daemon.bundled, dismissed != "\(version.text) \(bundled.text)" {
            bar("arrow.down.circle", "The daemon (\(version.text)) is older than this app (\(bundled.text)).") {
                Button("Update…") { app.sheet = .updateDaemon }
                Button("Not Now") { dismissed = "\(version.text) \(bundled.text)" }
            }
        } else if app.isMain, let project = app.hub.newProject {
            bar("checkmark.shield", "Choose what agents may do in \(project.title) without asking.") {
                Button("Set Up…") {
                    app.hub.settingsWorkspace = project.id
                    app.hub.newProject = nil
                    app.hub.show(.permissions)
                }
                Button("Not Now") { app.hub.newProject = nil }
            }
        } else if app.isMain, app.hub.crashes.latest != nil {
            bar("exclamationmark.triangle", "sMind Native quit unexpectedly the last time. A report is on this Mac. Nothing was sent.") {
                Button("Show Report") {
                    app.hub.crashes.reveal()
                    app.hub.crashes.latest = nil
                }
                Button("Dismiss") { app.hub.crashes.latest = nil }
            }
        }
    }

    private func bar(_ symbol: String, _ text: String, @ViewBuilder _ buttons: () -> some View) -> some View {
        HStack(spacing: 10) {
            Image(systemName: symbol).accessibilityHidden(true).foregroundStyle(.caution)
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
        if daemon.running != nil { ProgressView().controlSize(.small) } else if status.canStart {
            Button("Start Daemon") { app.hub.runDaemon(.start) }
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
            Image(systemName: "lock.fill").accessibilityHidden(true).foregroundStyle(.caution)
            Text(error ?? wrong ?? "\(name) wants its password.").foregroundStyle(error ?? wrong == nil ? Color.primary : .trouble)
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
                try await app.hub.logIn(password)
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
    @State private var turns = EndingTurns.Answer.asking

    var body: some View {
        let daemon = app.localDaemon
        let isInstalled = daemon.status?.isInstalled == true
        ActionSheet(title: isInstalled ? "Update the daemon" : "Install the daemon", action: isInstalled ? "Update" : "Install", isEnabled: daemon.bundled != nil && turns != .asking) {
            guard await app.localDaemon.run(.install) else { throw ActionFailure(app.localDaemon.error ?? "That did not work.") }
            app.localDaemon.dismissError()
            app.connection.retryNow()
            return true
        } content: {
            VStack(alignment: .leading, spacing: 10) {
                Text("This app brings version \(daemon.bundled?.text ?? "unknown")." + (daemon.status?.version.map { " Version \($0.text) runs now." } ?? ""))
                EndingTurns(state: $turns)
                if daemon.isBundledUnreleased { UnreleasedWarning() }
                if daemon.status?.isReachable == true { Text("Open terminals end, since they belong to the daemon.") }
                Text("The daemon keeps running when you quit this app. The sMind desktop app uses the same one.").foregroundStyle(.secondary)
            }
            .fixedSize(horizontal: false, vertical: true)
        }
    }
}

struct RestartDaemonSheet: View {
    @Environment(AppModel.self) private var app
    @State private var turns = EndingTurns.Answer.asking

    var body: some View {
        ActionSheet(title: "Restart the daemon?", action: "Restart", isEnabled: turns != .asking) {
            guard await app.localDaemon.run(.restart) else { throw ActionFailure(app.localDaemon.error ?? "That did not work.") }
            app.localDaemon.dismissError()
            app.connection.retryNow()
            return true
        } content: {
            VStack(alignment: .leading, spacing: 10) {
                EndingTurns(state: $turns)
                Text("Every app that uses this daemon loses its connection for a moment, and its terminals end.").foregroundStyle(.secondary)
            }
            .fixedSize(horizontal: false, vertical: true)
        }
    }
}

/// Which turns end with the daemon on this Mac. It is asked itself: the app may be connected to another one.
struct EndingTurns: View {
    enum Answer: Equatable { case asking, nothingRuns, unknown, running(Int) }

    @Environment(AppModel.self) private var app
    @Binding var state: Answer

    var body: some View {
        Group {
            switch state {
            case .asking: ProgressView().controlSize(.small)
            case .nothingRuns, .running(0): EmptyView()
            case .unknown: warning("The daemon does not say whether turns are running. Any that do will be stopped.")
            case .running(let count): warning(count == 1 ? "One turn is running. It will be stopped." : "\(count) turns are running. They will be stopped.")
            }
        }
        .task {
            await app.localDaemon.refresh()
            guard app.localDaemon.status?.isReachable == true else { return state = .nothingRuns }
            state = await app.localDaemon.runningTurns().map { Answer.running($0) } ?? .unknown
        }
    }

    private func warning(_ text: String) -> some View { Label(text, systemImage: "exclamationmark.triangle.fill").foregroundStyle(.caution) }
}

/// Shown wherever the user can install the daemon of such a build.
struct UnreleasedWarning: View {
    var body: some View {
        Label(
            "This is a build from a branch and not a release. Its daemon may change your sMind database so that the released sMind app can no longer open it. Make a copy of the .smind folder first if you use that app too.",
            systemImage: "exclamationmark.triangle.fill"
        )
        .foregroundStyle(.caution)
        .fixedSize(horizontal: false, vertical: true)
    }
}

struct DaemonSettings: View {
    @Environment(AppModel.self) private var app
    @AppStorage(Hub.startsDaemonKey) private var starts = true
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
                if let obstacle = status?.obstacle { Text(obstacle).foregroundStyle(.caution).fixedSize(horizontal: false, vertical: true) }
                if let error = daemon.error { ErrorText(error) }
                HStack {
                    if let status {
                        switch status.owner {
                        case .none: DaemonStartButton(status: status)
                        case .ours:
                            Button("Restart…") { app.sheet = .restartDaemon }.disabled(!status.isInstalled || status.isInstalledTooOld)
                                .help(status.isInstalled ? "Starts the installed daemon again" : "This one was started another way. Install the app's own first.")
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
            showPort()
            while !Task.isCancelled {
                await daemon.refresh()
                try? await Task.sleep(for: .seconds(3))
            }
        }
        .confirmationDialog("Look after the running daemon?", isPresented: $takesOver) {
            Button("Take Over") { app.hub.runDaemon(.takeOver) }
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

    private func showPort() { port = app.connections.local.detail.split(separator: ":").last.map(String.init) ?? "" }

    private func setPort() {
        if let number = Int(port.trimmingCharacters(in: .whitespaces)), (1...65535).contains(number) { app.hub.useLocal(port: number) }
        // The user may have stayed, or typed what is no port.
        showPort()
    }
}
