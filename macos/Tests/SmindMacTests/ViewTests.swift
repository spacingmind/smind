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

    @Test func thePromptFieldKeepsTheDraftAndSendsOnReturn() async throws {
        let chat = ChatModel()
        chat.open(taskID: 1)
        let key = try #require(chat.draftKey)
        let controller = PromptController()
        var submits = 0
        func field() -> PromptField {
            PromptField(controller: controller, chat: chat, key: key, text: chat.draft(key), placeholder: "Message", submit: { submits += 1 })
        }
        let content = NSHostingView(rootView: field().frame(width: 300))
        let window = show(content, size: NSSize(width: 300, height: 300))
        defer { window.close() }
        try await settle()
        let view = try #require(controller.view)
        let oneLine = content.fittingSize.height

        view.insertText("xin chào", replacementRange: NSRange(location: NSNotFound, length: 0))
        #expect(chat.draft(key) == "xin chào")
        view.doCommand(by: #selector(NSResponder.insertNewline(_:)))
        #expect(submits == 1)
        #expect(chat.draft(key) == "xin chào", "Return sends and adds no line")

        // Telex: the letters are still being composed, so Return belongs to the input method.
        view.setMarkedText("vieej", selectedRange: NSRange(location: 5, length: 0), replacementRange: NSRange(location: NSNotFound, length: 0))
        _ = controller.textView(view, doCommandBy: #selector(NSResponder.insertNewline(_:)))
        #expect(submits == 1)
        view.insertText("việ", replacementRange: NSRange(location: NSNotFound, length: 0))
        #expect(chat.draft(key) == "xin chàoviệ")

        chat.setDraft("1\n2\n3", for: key)
        content.rootView = field().frame(width: 300)
        try await settle()
        #expect(view.string == "1\n2\n3")
        #expect(content.fittingSize.height > oneLine * 2)
    }

    /// What VoiceOver finds in a view: labels, titles and help texts of it and everything under it.
    private func spoken(_ element: Any, _ depth: Int = 0) -> [String] {
        guard depth < 40, let element = element as? NSAccessibilityProtocol else { return [] }
        let own = [element.accessibilityLabel(), element.accessibilityTitle(), element.accessibilityHelp()].compactMap { $0 }
        return own + (element.accessibilityChildren() ?? []).flatMap { spoken($0, depth + 1) }
    }

    /// They used to be in the accessibility tree only while the pointer was over the turn.
    @Test func aTurnsActionsAreThereWithoutThePointer() async throws {
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .iso8601
        let row = #"{"ID":"r","TaskID":1,"ChatID":1,"Provider":"fake","Prompt":"hi","Status":"done","StartedAt":"2026-12-24T00:00:00Z"}"#
        let run = RunEntry(try decoder.decode(RunSummary.self, from: Data(row.utf8)))
        run.replace(Timeline(events: try decoder.decode([RunEvent].self, from: Data(#"[{"type":"chunk","text":"yes"}]"#.utf8))))
        run.isLoading = false
        let content = NSHostingView(rootView: RunView(run: run).frame(width: 500).environment(AppModel()))
        let window = show(content, size: NSSize(width: 520, height: 300))
        defer { window.close() }
        try await settle()
        let words = spoken(content).joined(separator: "\n")
        for action in ["Copy Reply", "Fork from Here", "Edit and Retry"] { #expect(words.contains(action), "\(words)") }
    }

    /// Each sheet, card and row lays out without a daemon: one that reads a model it was not given stops the app here.
    @Test func everySheetAndTurnDraws() async throws {
        let app = AppModel()
        let task = TaskItem(id: 1, workspaceID: 1, spaceID: nil, parentID: nil, title: "task", status: "created", branch: "b")
        app.sidebar.apply(.init(
            sections: [.init(workspace: Workspace(id: 1, title: "one", path: "/one"), nodes: SidebarTree.build(spaces: [], tasks: [task]))],
            tasks: [task], running: []
        ))
        let events = """
        [{"type":"chunk","text":"# Title\\n- [x] a\\n\\n|a|b|\\n|-|-|\\n|1|2|"},
         {"type":"tool_call","toolCallId":"1","toolName":"Bash","status":"success","input":{"command":"ls"},"result":"a"},
         {"type":"tool_call","toolCallId":"2","toolName":"Edit","status":"success","input":{"file_path":"a","old_string":"x","new_string":"y"}},
         {"type":"tool_call","toolCallId":"3","toolName":"Read","status":"failure","input":{"file_path":"a"},"result":"no"}]
        """
        let row = """
        {"ID":"r","TaskID":1,"ChatID":1,"Provider":"fake","Prompt":"hi","Status":"done","StartedAt":"2026-12-24T00:00:00Z",
         "attachments":[{"id":"1","kind":"image","name":"a.png"},{"id":"2","kind":"file_ref","path":"b.go"}]}
        """
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .iso8601
        let run = RunEntry(try decoder.decode(RunSummary.self, from: Data(row.utf8)))
        run.replace(Timeline(events: try decoder.decode([RunEvent].self, from: Data(events.utf8))))
        run.isLoading = false
        let chat = try decoder.decode(Chat.self, from: Data(#"{"ID":1,"TaskID":1,"Title":"c","fork":{"parentChatId":2,"forkedAtRunId":"x","mode":"seeded"}}"#.utf8))
        let workspace = app.sidebar.sections[0].workspace
        var blocked = task
        blocked.setupStatus = "failed"
        blocked.setupLog = "no"
        var capped = task
        capped.budgetUsd = 5
        let boundary = try decoder.decode(ChatBoundary.self, from: Data(#"{"id":1,"fromProvider":"a","toProvider":"b"}"#.utf8))
        let compaction = try decoder.decode(Compaction.self, from: Data("""
        {"id":1,"createdAt":"2026-12-24T00:00:00Z","actor":"human","summary":"s","turnsSummarised":2,"turnsKept":1,
         "tokenEstimate":9,"delivered":false,"active":true}
        """.utf8))
        let views: [(String, AnyView)] = [
            ("new task", AnyView(TaskSheetView(sheet: .newTask(workspaceID: 1)))),
            ("new sub-task", AnyView(TaskSheetView(sheet: .newTask(workspaceID: 1, parent: task)))),
            ("archive", AnyView(TaskSheetView(sheet: .archive(task)))),
            ("archived", AnyView(TaskSheetView(sheet: .archived(app.sidebar.sections[0].workspace)))),
            ("archive finished", AnyView(TaskSheetView(sheet: .archiveFinished(task)))),
            ("stop", AnyView(TaskSheetView(sheet: .stopTree(task)))),
            ("rename chat", AnyView(ChatSheetView(sheet: .rename(chat)))),
            ("archive chat", AnyView(ChatSheetView(sheet: .archive(chat)))),
            ("fork", AnyView(ChatSheetView(sheet: .fork(run)))),
            ("retry", AnyView(ChatSheetView(sheet: .retry(run)))),
            ("fork origin", AnyView(ForkOrigin(chat: chat, fork: try #require(chat.fork)))),
            ("compact", AnyView(ChatSheetView(sheet: .compact))),
            ("undo files", AnyView(ChatSheetView(sheet: .undo(run)))),
            ("rewind", AnyView(ChatSheetView(sheet: .rewind(boundary)))),
            ("compaction", AnyView(CompactionBanner(compaction: compaction))),
            ("setup", AnyView(SetupBanner(task: blocked))),
            ("budget", AnyView(TaskSheetView(sheet: .budget(capped)))),
            ("new space", AnyView(TaskSheetView(sheet: .newSpace(workspace)))),
            ("delete space", AnyView(TaskSheetView(sheet: .deleteSpace(Space(id: 1, workspaceID: 1, title: "s"))))),
            ("workspace settings", AnyView(TaskSheetView(sheet: .workspace(workspace)))),
            ("readiness", AnyView(TaskSheetView(sheet: .readiness(workspace)))),
            ("delete workspace", AnyView(TaskSheetView(sheet: .deleteWorkspace(workspace)))),
            ("add project", AnyView(TaskSheetView(sheet: .addProject))),
            ("sidebar", AnyView(SidebarView())),
            ("turn", AnyView(RunView(run: run).frame(width: 500))),
            ("chat", AnyView(ChatView().frame(width: 700, height: 500))),
        ]
        for (name, view) in views {
            let content = NSHostingView(rootView: view.environment(app))
            let window = show(content, size: NSSize(width: 720, height: 560))
            try await settle()
            #expect(content.fittingSize.height > 20, "\(name)")
            window.close()
        }
    }
}
