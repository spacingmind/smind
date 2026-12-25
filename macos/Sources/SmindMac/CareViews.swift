import AppKit
import SmindKit
import SwiftUI

/// How much of the developer side shows, what new tasks get, and the way back to the guide.
struct WorkPreferences: View {
    static let budgetsKey = "showsTaskBudgets"

    @Environment(AppModel.self) private var app
    @AppStorage(InterfaceMode.key) private var mode = InterfaceMode.coding
    @AppStorage(WorkPreferences.budgetsKey) private var showsBudgets = false
    @AppStorage("getStartedDismissed") private var isGuideDismissed = false

    var body: some View {
        Section("Work") {
            Picker(selection: $mode) {
                Text("Coding").tag(InterfaceMode.coding)
                Text("Office").tag(InterfaceMode.office)
            } label: {
                Text("Interface")
                Text(mode == .coding ? "Commands and edits show in full." : "One plain line for each command and edit, and ideas for a first task on the home page.")
            }
            .pickerStyle(.segmented)
            Toggle(isOn: $showsBudgets) {
                Text("Task budgets")
                Text("Offers a budget above the message field of every task. A task that has one always shows it.")
            }
            LabeledContent {
                Button("Show Guide") {
                    isGuideDismissed = false
                    app.hub.bringForward()
                    app.hub.main?.show(.home)
                }
            } label: {
                Text("Get started guide")
                Text("It shows on the home page until an agent is ready to work.")
            }
        }
    }
}

struct ScratchSettings: View {
    @Environment(AppModel.self) private var app
    @State private var asks = false

    var body: some View {
        let care = app.hub.care
        Section {
            if let usage = care.scratch {
                LabeledContent {
                    Text(DaemonCare.size(usage.totalBytes)).monospacedDigit()
                } label: {
                    Text("Disk usage")
                    Text(usage.dirs == 0 ? "Nothing is stored for any task." : "^[\(usage.dirs) task folder](inflect: true), ^[\(usage.totalFiles) file](inflect: true)")
                }
                LabeledContent {
                    Text(DaemonCare.size(usage.reclaimableBytes)).monospacedDigit()
                    Button("Clean Up…") { asks = true }.disabled(usage.reclaimableDirs == 0 || care.busy.contains(.clean))
                } label: {
                    Text("Can be freed")
                    Text("From ^[\(usage.reclaimableDirs) closed or unknown task](inflect: true). The folder of a running task stays.")
                }
            } else if care.busy.contains(.scratch) {
                ProgressView().controlSize(.small)
            } else if care.errors[.scratch] == nil {
                Text("Not connected to a daemon.").foregroundStyle(.secondary)
            }
            if let freed = care.freed { Text(freed).foregroundStyle(.secondary) }
            if let error = care.errors[.clean] ?? care.errors[.scratch] {
                HStack {
                    ErrorText(error)
                    Spacer()
                    Button("Try Again") { Task { await care.readScratch() } }
                }
            }
        } header: {
            Text("Scratch Space")
                .task(id: app.connection.phase == .connected) { await care.readScratch() }
                .confirmationDialog("Delete the scratch files of closed tasks?", isPresented: $asks) {
                    Button("Delete", role: .destructive) { Task { await care.cleanScratch() } }
                } message: {
                    Text("They are gone for good. Worktrees, chats and branches are not touched.")
                }
        } footer: {
            Text("Temporary files that agents write for a task, outside of its worktree.").foregroundStyle(.secondary)
        }
    }
}

/// Phones that get the daemon's notifications.
struct PushSettings: View {
    @Environment(AppModel.self) private var app

    var body: some View {
        let care = app.hub.care
        Section {
            LabeledContent {
                Button(care.busy.contains(.push) ? "Sending…" : "Send a Test") { Task { await care.testPush() } }
                    .disabled(care.busy.contains(.push) || app.connection.phase != .connected)
            } label: {
                Text("Paired phones")
                Text(care.devices.map { "\($0.count { $0.push == true }) with notifications on" } ?? "The number is not known on this daemon.")
            }
            if let pushes = care.pushes {
                if pushes.isEmpty { Text("No phone has notifications set up yet. Open sMind on your phone to register it.").foregroundStyle(.secondary) }
                ForEach(pushes) { push in
                    LabeledContent(care.devices?.first { $0.id == push.id }?.name ?? String(push.id.prefix(8))) {
                        Text(push.text).foregroundStyle(push.sent ? AnyShapeStyle(.fine) : AnyShapeStyle(.secondary))
                    }
                }
            }
            if let error = care.errors[.push] { ErrorText(error) }
        } header: {
            Text("Phones")
                .task(id: app.connection.phase == .connected) { await care.readDevices() }
        } footer: {
            Text("The daemon tells your paired phones when a task finishes or needs you.").foregroundStyle(.secondary)
        }
    }
}

struct AboutSettings: View {
    @Environment(AppModel.self) private var app

    var body: some View {
        let care = app.hub.care, updater = app.hub.updater
        Form {
            Section("Versions") {
                LabeledContent("sMind Native", value: updater.current + (AppUpdater.isRelease ? "" : " (a build from a branch)"))
                LabeledContent {
                    Text(app.connection.phase == .connected ? care.info?.version ?? "Unknown" : "Not connected").textSelection(.enabled)
                } label: {
                    Text("Daemon")
                    if let difference = care.info?.difference(from: updater.current) { Text(difference) }
                }
                if let info = care.info, app.connection.phase == .connected {
                    if let platform = info.platform { LabeledContent("Runs on", value: platform) }
                    if let started = info.startedAt { LabeledContent("Up since", value: started.formatted(date: .abbreviated, time: .shortened)) }
                }
            }
            Section("Updates") {
                LabeledContent {
                    Button("Check…") { app.hub.checkForUpdates() }
                } label: {
                    Text("App updates")
                    if let release = updater.available { Text("Version \(release.version) is out.") }
                }
                LabeledContent("Release notes") {
                    Button("Open on GitHub") {
                        if let url = URL(string: "https://github.com/spacingmind/smind/releases") { NSWorkspace.shared.open(url) }
                    }
                }
            }
            Section {
                LabeledContent("Sessions") {
                    if care.busy.contains(.sessions) { ProgressView().controlSize(.small) }
                    Button("Run Checks") { Task { await care.checkSessions() } }.disabled(care.busy.contains(.sessions) || app.connection.phase != .connected)
                }
                if let sessions = care.sessions {
                    ForEach(sessions.rows, id: \.name) { row in LabeledContent(row.name) { Text(row.count, format: .number).monospacedDigit() } }
                }
                if let error = care.errors[.sessions] { ErrorText(error) }
                LabeledContent("Logs") { Button("Open Log Folder") { NSWorkspace.shared.open(AppLog.folder) } }
            } header: {
                Text("Diagnostics")
            } footer: {
                Text("What the daemon can still read of the sessions that agents keep for your runs.").foregroundStyle(.secondary)
            }
        }
        .formStyle(.grouped)
    }
}
