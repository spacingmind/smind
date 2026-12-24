import AppKit
import SmindKit
import SwiftUI

struct RootView: View {
    @Environment(AppModel.self) private var app
    @Environment(\.openWindow) private var openWindow
    @Environment(\.openSettings) private var openSettings

    var body: some View {
        @Bindable var app = app
        NavigationSplitView(columnVisibility: $app.columns) {
            SidebarView()
                .navigationSplitViewColumnWidth(min: 200, ideal: 270, max: 420)
        } detail: {
            detail
                .safeAreaInset(edge: .top, spacing: 0) { ConnectionBanner() }
        }
        .navigationTitle(app.selectedTask?.title ?? "sMind")
        .navigationSubtitle(app.selectedTask?.branch ?? "")
        .background(WindowReader { app.window = $0 })
        .onAppear {
            app.hub.openMainWindow = { openWindow(id: "main") }
            app.hub.openSettings = { openSettings() }
        }
        .modifier(FinderOverlay())
        .sheet(item: $app.sheet) { TaskSheetView(sheet: $0) }
        .sheet(isPresented: $app.showsShortcuts) { ShortcutSheet() }
        .alert("That did not work", isPresented: Binding(get: { app.alert != nil }, set: { if !$0 { app.alert = nil } })) {
            Button("OK") {}
        } message: {
            Text(app.alert ?? "")
        }
        .toolbar {
            ToolbarItemGroup(placement: .navigation) {
                Button("Back", systemImage: "chevron.left") { app.go(-1) }.disabled(!app.canGo(-1)).help("Back to the task before")
                Button("Forward", systemImage: "chevron.right") { app.go(1) }.disabled(!app.canGo(1)).help("Forward")
            }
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

/// Tells which window a view is in.
struct WindowReader: NSViewRepresentable {
    let found: @MainActor (NSWindow) -> Void

    final class Reader: NSView {
        var found: (@MainActor (NSWindow) -> Void)?
        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            if let window { found?(window) }
        }
    }

    func makeNSView(context: Context) -> Reader {
        let view = Reader()
        view.found = found
        return view
    }

    func updateNSView(_ view: Reader, context: Context) { view.found = found }
}
