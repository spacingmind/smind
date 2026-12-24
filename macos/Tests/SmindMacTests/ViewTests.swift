import AppKit
import SwiftUI
import Testing
@testable import SmindKit
@testable import SmindMac

/// Views in a real window, for what only AppKit decides.
@MainActor
@Suite(.serialized, .timeLimit(.minutes(1)))
struct ViewTests {
    private func show(_ view: NSView, size: NSSize) -> NSWindow {
        _ = NSApplication.shared
        let window = NSWindow(contentRect: NSRect(origin: .zero, size: size), styleMask: [.titled], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = view
        window.orderFrontRegardless()
        return window
    }

    private func settle() async throws { try await Task.sleep(for: .milliseconds(150)) }

    private func outline(in view: NSView) -> NSOutlineView? {
        if let found = view as? NSOutlineView { return found }
        for child in view.subviews {
            if let found = outline(in: child) { return found }
        }
        return nil
    }

    /// Ids of workspaces, spaces and tasks overlap. Each task must be selected by its own row and by no other.
    @Test func aSidebarRowSelectsOnlyItself() async throws {
        func task(_ id: Int64, space: Int64? = nil) -> TaskItem {
            TaskItem(id: id, workspaceID: 1, spaceID: space, parentID: nil, title: "task \(id)", status: "created")
        }
        let tasks = [task(1), task(2), task(3, space: 1)]
        let nodes = SidebarTree.build(spaces: [Space(id: 1, workspaceID: 1, title: "Backend")], tasks: tasks)
        let app = AppModel()
        app.sidebar.apply(.init(
            sections: [
                .init(workspace: Workspace(id: 1, title: "one", path: "/one"), nodes: nodes),
                .init(workspace: Workspace(id: 2, title: "two", path: "/two"), nodes: []),
            ],
            tasks: tasks, running: []
        ))
        app.selectedTaskID = 1
        defer { app.selectedTaskID = nil }
        let content = NSHostingView(rootView: NavigationSplitView { SidebarView() } detail: { EmptyView() }.environment(app))
        let window = show(content, size: NSSize(width: 700, height: 500))
        defer { window.close() }

        var found: NSOutlineView?
        for _ in 0..<40 where (found?.numberOfRows ?? 0) < 6 {
            try await settle()
            found = outline(in: content)
        }
        let list = try #require(found)
        #expect(list.numberOfRows == 6, "two workspaces, a space and three tasks")
        #expect(list.selectedRowIndexes.count == 1, "one task, one highlighted row")

        var rowsOf: [Int64: Int] = [:]
        for row in 0..<list.numberOfRows {
            app.selectedTaskID = nil
            try await settle()
            list.selectRowIndexes([row], byExtendingSelection: false)
            try await settle()
            if let id = app.selectedTaskID { rowsOf[id, default: 0] += 1 }
        }
        #expect(rowsOf == [1: 1, 2: 1, 3: 1])
    }

    @Test func theTerminalFollowsLightAndDark() async throws {
        let terminal = SmindTerminalView(frame: NSRect(x: 0, y: 0, width: 400, height: 200))
        let window = show(terminal, size: NSSize(width: 400, height: 200))
        defer { window.close() }
        func brightness(_ color: NSColor) throws -> CGFloat { try #require(color.usingColorSpace(.sRGB)).brightnessComponent }

        window.appearance = NSAppearance(named: .darkAqua)
        try await settle()
        #expect(try brightness(terminal.nativeBackgroundColor) < 0.3)
        #expect(try brightness(terminal.nativeForegroundColor) > 0.7)
        window.appearance = NSAppearance(named: .aqua)
        try await settle()
        #expect(try brightness(terminal.nativeBackgroundColor) > 0.7)
        #expect(try brightness(terminal.nativeForegroundColor) < 0.3)
    }
}
