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
            WorkArea()
        }
        .onAppear {
            app.hub.openMainWindow = { openWindow(id: "main") }
            app.hub.openSettings = { openSettings() }
            app.hub.openUsage = { openWindow(id: UsageWindow.id) }
        }
        .toolbar {
            ToolbarItemGroup(placement: .navigation) {
                Button("Back", systemImage: "chevron.left") { app.go(-1) }.disabled(!app.canGo(-1)).help("Back to the task before")
                Button("Forward", systemImage: "chevron.right") { app.go(1) }.disabled(!app.canGo(1)).help("Forward")
            }
        }
        .modifier(WindowParts())
        .modifier(Dressed())
    }
}

/// What every window has around its content: its sheets, alerts and the palette.
struct WindowParts: ViewModifier {
    @Environment(AppModel.self) private var app

    func body(content: Content) -> some View {
        @Bindable var app = app
        content
            .navigationTitle(app.windowTitle)
            .navigationSubtitle(app.selectedTask?.branch ?? "")
            .background(WindowReader {
                app.window = $0
                app.hub.dress()
            })
            .modifier(FinderOverlay())
            .sheet(item: $app.sheet) { TaskSheetView(sheet: $0) }
            .sheet(item: $app.chatSheet) { ChatSheetView(sheet: $0) }
            .sheet(isPresented: $app.showsShortcuts) { ShortcutSheet() }
            .alert("That did not work", isPresented: Binding(get: { app.alert != nil }, set: { if !$0 { app.alert = nil } })) {
                Button("OK") {}
            } message: {
                Text(app.alert ?? "")
            }
    }
}

/// The open task with its panel and toolbar.
struct WorkArea: View {
    @Environment(AppModel.self) private var app

    var body: some View {
        @Bindable var app = app
        // The banner is a row of the column and not an inset: the side panel's inspector sits between this and the
        // task's panes, and an inset set from outside of it did not move the panes, so it covered their tab strip.
        VStack(spacing: 0) {
            ConnectionBanner()
            detail
                .overlay(alignment: .top) { if let task = app.selectedTask { FinishedMark(task: task) } }
        }
            .background { Look.themed("background", .windowBackgroundColor)?.ignoresSafeArea() }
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
                .safeAreaInset(edge: .top, spacing: 0) { RelatedBar() }
                .inspector(isPresented: $app.showsSidePanel) {
                    SidePanel(task: task).inspectorColumnWidth(min: 240, ideal: 320, max: 620)
                }
                // Whatever may have touched the files, open ones look again.
                .onChange(of: app.worktree.version) { Task { await app.documents.check(task: task.id) } }
        } else if app.isMain, app.selectedTaskID != nil, !app.sidebar.hasLoaded {
            // The task of last time. What the daemon knows of it is still to come.
            ProgressView().controlSize(.small).opacity(app.connection.phase == .connected ? 1 : 0).frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if app.isMain, app.selectedTaskID != nil {
            // Archived elsewhere, or of another daemon.
            Color.clear.onAppear { app.show(app.page) }
        } else if app.isMain, let panel = app.panel {
            PluginPanelView(place: panel, taskID: nil)
                .id(panel)
                .navigationTitle(app.hub.panels[panel]?.title ?? panel.panel)
                // The plugin was turned off meanwhile.
                .onChange(of: app.hub.panels.all) { if app.hub.panels.all != nil, app.hub.panels[panel] == nil { app.show(app.page) } }
        } else if app.isMain {
            switch app.page {
            case .home: HomeView()
            case .inbox: InboxView()
            case .goals: GoalsPage()
            case .automations: AutomationsPage()
            }
        } else {
            ContentUnavailableView("This task is not there any more", systemImage: "archivebox")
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
