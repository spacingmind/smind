import AppKit
import SmindKit
import SwiftUI

struct RootView: View {
    @Environment(AppModel.self) private var app

    var body: some View {
        @Bindable var app = app
        NavigationSplitView {
            SidebarView()
                .navigationSplitViewColumnWidth(min: 200, ideal: 270, max: 420)
        } detail: {
            detail
                .safeAreaInset(edge: .top, spacing: 0) { ConnectionBanner() }
        }
        .navigationTitle(app.selectedTask?.title ?? "sMind")
        .navigationSubtitle(app.selectedTask?.branch ?? "")
        .onAppear { app.isActive = NSApp.isActive }
        .onReceive(NotificationCenter.default.publisher(for: NSApplication.didBecomeActiveNotification)) { _ in app.isActive = true }
        .onReceive(NotificationCenter.default.publisher(for: NSApplication.didResignActiveNotification)) { _ in app.isActive = false }
        // Plan usage goes stale while the app stays in front.
        .onReceive(Timer.publish(every: 60, on: .main, in: .common).autoconnect()) { _ in if app.isActive { app.usage.refreshIfOld() } }
        .sheet(item: $app.sheet) { TaskSheetView(sheet: $0) }
        .alert("That did not work", isPresented: Binding(get: { app.alert != nil }, set: { if !$0 { app.alert = nil } })) {
            Button("OK") {}
        } message: {
            Text(app.alert ?? "")
        }
        .toolbar {
            if let task = app.selectedTask, task.worktreePath != nil, app.isDaemonHere {
                ToolbarItem(placement: .primaryAction) { OpenInButton(task: task) }
            }
            ToolbarItem(placement: .primaryAction) {
                Toggle(isOn: Binding(get: { app.showsTerminal }, set: { _ in app.toggleTerminal() })) { Label("Terminal", systemImage: "terminal") }
                    .help("Show or hide the task's terminal")
                    .disabled(app.selectedTask == nil)
            }
            ToolbarItem(placement: .primaryAction) {
                Toggle(isOn: $app.showsSidePanel) { Label("Files and Changes", systemImage: "sidebar.right") }
                    .help("Show or hide the task's files and changes")
                    .disabled(app.selectedTask == nil)
            }
        }
    }

    @ViewBuilder private var detail: some View {
        @Bindable var app = app
        if let task = app.selectedTask {
            WorkbenchView(task: task)
                .inspector(isPresented: $app.showsSidePanel) {
                    SidePanel(task: task).inspectorColumnWidth(min: 240, ideal: 320, max: 620)
                }
                // Whatever may have touched the files, open ones look again.
                .onChange(of: app.worktree.version) { Task { await app.documents.check(task: task.id) } }
        } else {
            ContentUnavailableView(
                "No Task Selected", systemImage: "sidebar.left", description: Text("Choose a task to see its chat.")
            )
        }
    }
}

/// Says so when the daemon is away. Everything on screen stays, as last known.
private struct ConnectionBanner: View {
    @Environment(AppModel.self) private var app

    var body: some View {
        if case .waiting(let reason) = app.connection.phase {
            HStack(spacing: 10) {
                Image(systemName: "bolt.horizontal.circle")
                    .foregroundStyle(.orange)
                Text(reason)
                    .lineLimit(2)
                    .textSelection(.enabled)
                Spacer(minLength: 8)
                Button("Retry Now") { app.connection.retryNow() }
            }
            .font(.callout)
            .padding(.horizontal, 14)
            .padding(.vertical, 8)
            .background(.bar)
            .overlay(alignment: .bottom) { Divider() }
        }
    }
}
