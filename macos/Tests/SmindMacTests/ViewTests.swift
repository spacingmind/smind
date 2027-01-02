import AppKit
import SwiftUI
import Testing
@testable import SmindKit
@testable import SmindMac

/// A daemon made of answers by method and task.
final class ScriptedDaemon: WireTransport, @unchecked Sendable {
    private struct Sent: Decodable {
        struct Params: Decodable { var taskId: Int64? }
        var id: String?
        var method: String
        var params: Params?
    }
    private let answers: AsyncStream<Data>, out: AsyncStream<Data>.Continuation
    private let reply: @Sendable (String, Int64?) -> String?

    init(_ reply: @escaping @Sendable (String, Int64?) -> String?) {
        self.reply = reply
        (answers, out) = AsyncStream.makeStream()
    }

    func send(_ text: String) async throws {
        let sent = try JSONDecoder().decode(Sent.self, from: Data(text.utf8))
        guard let id = sent.id else { return }
        let result = reply(sent.method, sent.params?.taskId).map { "\"result\":\($0)" } ?? #""error":{"message":"no"}"#
        out.yield(Data("{\"id\":\"\(id)\",\(result)}".utf8))
    }

    func receive() async throws -> Data {
        for await answer in answers { return answer }
        throw URLError(.networkConnectionLost)
    }

    func close() { out.finish() }

    static func client(_ reply: @escaping @Sendable (String, Int64?) -> String?) async -> RPCClient {
        let client = RPCClient(transport: ScriptedDaemon(reply))
        await client.start()
        return client
    }
}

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

    /// The least that the guidelines for accessible text ask for.
    @Test func wordsInColorCanBeRead() throws {
        func light(_ color: NSColor) throws -> Double {
            let color = try #require(color.usingColorSpace(.sRGB))
            func part(_ value: CGFloat) -> Double { value <= 0.03928 ? value / 12.92 : pow((value + 0.055) / 1.055, 2.4) }
            return 0.2126 * part(color.redComponent) + 0.7152 * part(color.greenComponent) + 0.0722 * part(color.blueComponent)
        }
        for name in [NSAppearance.Name.aqua, .darkAqua] {
            try #require(NSAppearance(named: name)).performAsCurrentDrawingAppearance {
                for color in [Color.fine, .caution, .trouble] {
                    for ground in [NSColor.windowBackgroundColor, .textBackgroundColor] {
                        guard let words = try? light(NSColor(color)), let paper = try? light(ground) else { return #expect(Bool(false)) }
                        #expect((max(words, paper) + 0.05) / (min(words, paper) + 0.05) >= 4.5, "\(color) in \(name.rawValue)")
                    }
                }
            }
        }
    }

    @Test func optionalPagesFollowTheDaemon() async throws {
        let app = AppModel(), tools = app.hub.tools
        let goals = AppAction.named("goals.open"), automations = AppAction.named("automations.open")
        #expect(app.pages == [.home, .inbox])

        let older = await ScriptedDaemon.client { _, _ in nil }
        tools.connected(older)
        for _ in 0..<20 where !tools.unavailable { try await settle() }
        #expect(app.pages == AppModel.Page.allCases)
        #expect(goals.isVisible(in: app.hub) && automations.isVisible(in: app.hub))
        #expect(goals.isEnabled(app) && automations.isEnabled(app))
        goals.run(app)
        #expect(app.page == .goals)
        tools.disconnected()
        await older.close()

        let client = await ScriptedDaemon.client { method, _ in
            guard method == "tools.list" else { return nil }
            return #"{"sets":[{"id":"goals","title":"Goals","summary":"","key":"tools.goals","enabled":false,"restart":false,"tools":[],"loosens":false,"confirm":""}]}"#
        }
        tools.connected(client)
        for _ in 0..<20 where tools.sets == nil { try await settle() }
        #expect(app.page == .home)
        #expect(app.pages == [.home, .inbox])
        #expect(!goals.isVisible(in: app.hub) && !automations.isVisible(in: app.hub))
        #expect(!goals.isEnabled(app) && !automations.isEnabled(app))
        tools.disconnected()
        await client.close()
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

        let rows = 6 + app.pages.count
        var found: NSOutlineView?
        for _ in 0..<40 where (found?.numberOfRows ?? 0) < rows {
            try await settle()
            found = outline(in: content)
        }
        let list = try #require(found)
        // The pages, two workspaces, a space and three tasks. AppKit may add a row of its own, which selects nothing below.
        #expect(list.numberOfRows >= rows)
        print("Rows of the sidebar:", (0..<list.numberOfRows).map { Int(list.rect(ofRow: $0).height) })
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

    /// A theme, a zoom and a scheme reach the views and windows, and going back leaves nothing of them.
    @Test func theLooksReachTheWindows() throws {
        let before = Look.settings
        defer { Look.settings = before; Look.apply(to: []) }
        Look.settings = Appearance()
        let plain = Look.size(.body, .content)
        let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 200, height: 100), styleMask: [.titled], backing: .buffered, defer: true)
        window.isReleasedWhenClosed = false
        var tokens = Dictionary(uniqueKeysWithValues: Theme.tokens.map { ("--" + $0, "#102030") })
        tokens["--primary"] = "#ff0000"
        Look.settings.theme = Theme(plugin: "test", id: "t", qualified: "test:t", label: "T", schemes: ["dark": tokens])
        Look.settings.zoom = 1.5
        Look.settings.scheme = .dark
        Look.settings.taskWindows = .light
        Look.settings.opacity = 0.8
        Look.apply(to: [(window, true)])
        #expect(Look.size(.body, .content) == plain * 1.5)
        #expect(NSApp.appearance?.isDark == true && window.appearance?.isDark == false)
        #expect(abs(window.alphaValue - 0.8) < 0.01)
        func shown(_ color: NSColor, _ name: NSAppearance.Name) -> NSColor? {
            var found: NSColor?
            NSAppearance(named: name)?.performAsCurrentDrawingAppearance { found = color.usingColorSpace(.sRGB) }
            return found
        }
        let color = Look.color("background", .white)
        #expect(shown(color, .darkAqua) == NSColor(rgb: 0x102030).usingColorSpace(.sRGB))
        #expect(shown(color, .aqua) == NSColor.white.usingColorSpace(.sRGB), "the theme has no light colors")
        #expect(TerminalTheme.named(TerminalTheme.system, isDark: true)?.background == 0x102030 && TerminalTheme.named(TerminalTheme.system, isDark: false) == nil)

        Look.settings = Appearance()
        Look.apply(to: [(window, true)])
        #expect(NSApp.appearance == nil && window.appearance == nil && window.alphaValue == 1)
        #expect(Look.tint == nil && Look.color("background", .white) == .white)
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
            ("about", AnyView(AboutSettings())),
            ("appearance", AnyView(AppearanceSettings())),
            ("general settings", AnyView(Form { WorkPreferences(); ScratchSettings(); PushSettings() })),
            ("panes", AnyView(WorkbenchView(task: task).frame(width: 700, height: 500))),
            ("settings", AnyView(SettingsView())),
            ("files", AnyView(SidePanel(task: task))),
            ("a file", AnyView(FileTab(file: app.documents.document("a.md", in: 1), task: task))),
            ("setup output", AnyView(SetupSheet(taskID: 1))),
            ("daemon settings", AnyView(DaemonSettings())),
            ("connections", AnyView(ConnectionSettings())),
            ("add a connection", AnyView(AddConnectionSheet())),
            ("update the daemon", AnyView(UpdateDaemonSheet())),
            ("restart the daemon", AnyView(RestartDaemonSheet())),
            ("first run", AnyView(FirstRunSheet())),
            ("agents", AnyView(AgentChecklist())),
            ("push", AnyView(PushSheet(task: task))),
            ("update", AnyView(UpdateSheet(task: task))),
            ("a new pull request", AnyView(CreatePRSheet(task: task))),
            ("base", AnyView(BaseSheet(task: task))),
            ("a pull request", AnyView(PullRequestPanel(task: task))),
            ("a diff", AnyView(DiffTab(path: "", task: task))),
            ("app update", AnyView(AppUpdateSheet())),
            ("inbox", AnyView(InboxView().frame(width: 700, height: 500))),
            ("issue", AnyView(IssueSheet(number: 7, workspaceID: 1))),
            ("related", AnyView(RelatedBar())),
            ("a validation", AnyView(ValidationCard(validation: try decoder.decode(Validation.self, from: Data("""
            {"id":1,"taskId":1,"commitSha":"abcdef0123","status":"fail","verdict":{"status":"fail","summary":"s"},"notReadyReason":"r","validatorTaskId":3,"evidenceDir":"/tmp"}
            """.utf8)), head: "1234567"))),
            ("validations", AnyView(ValidationList())),
            ("usage", AnyView(UsageWindow().frame(width: 700, height: 500))),
            ("usage in the sidebar", AnyView(UsageSummary())),
            ("agents panel", AnyView(AgentsPanel(task: task))),
            ("work rail", AnyView(VStack { WorkRail(); SpawnedBy(task: TaskItem(id: 2, workspaceID: 1, spaceID: nil, parentID: 1, title: "c", status: "created")) })),
            ("news of children", AnyView(ChildUpdateView(prompt: "- task #2 \"c\" run r: done\n<child-response task=\"2\">x</child-response>"))),
            ("home", AnyView(HomeView())),
            ("agents sheet", AnyView(AgentsSheet())),
            ("palette", AnyView(FinderView(kind: .commands))),
            ("quick open", AnyView(FinderView(kind: .files))),
            ("shortcuts", AnyView(ShortcutSheet())),
            ("changing shortcuts", AnyView(ShortcutList(isEditable: true))),
            ("notifications", AnyView(NoticePreferences())),
            ("the whole window", AnyView(RootView().frame(width: 700, height: 500))),
            ("turn", AnyView(RunView(run: run).frame(width: 500))),
            ("chat", AnyView(ChatView().frame(width: 700, height: 500))),
        ]
        app.selectedTaskID = 1
        defer { app.selectedTaskID = nil }
        app.workbench.edit { layout in
            layout.open(.chat(1))
            layout.open(PaneTab(.terminal, "x"), beside: 0, at: .bottom)
            layout.open(PaneTab(.terminal, "y"), beside: 0, at: .right)
        }
        for (name, view) in views {
            let content = NSHostingView(rootView: view.environment(app))
            let window = show(content, size: NSSize(width: 720, height: 560))
            try await settle()
            // These show nothing while there is nothing to say.
            let isQuiet = ["related", "usage in the sidebar"].contains(name)
            #expect(isQuiet || content.fittingSize.height > 14, "\(name)")
            window.close()
        }
    }

    // MARK: - What a review found

    private func find<V: NSView>(_ type: V.Type, in view: NSView) -> V? {
        if let found = view as? V { return found }
        for child in view.subviews { if let found = find(type, in: child) { return found } }
        return nil
    }

    private func all<V: NSView>(_ type: V.Type, in view: NSView) -> [V] {
        view.subviews.reduce(into: (view as? V).map { [$0] } ?? []) { $0 += all(type, in: $1) }
    }

    private func wait<T>(for what: Comment, _ find: () -> T?) async throws -> T {
        for _ in 0..<100 {
            if let found = find() { return found }
            try await Task.sleep(for: .milliseconds(50))
        }
        return try #require(find(), what)
    }

    /// What the main window shows of the open task.
    private struct OpenTask: View {
        @Environment(AppModel.self) private var app
        var body: some View { if let task = app.selectedTask { WorkbenchView(task: task) } }
    }

    private func makeApp(tasks ids: ClosedRange<Int64>) -> AppModel {
        let app = AppModel()
        let tasks = ids.map { TaskItem(id: $0, workspaceID: 1, spaceID: nil, parentID: nil, title: "task \($0)", status: "created", branch: "b") }
        app.sidebar.apply(.init(
            sections: [.init(workspace: Workspace(id: 1, title: "one", path: "/one"), nodes: SidebarTree.build(spaces: [], tasks: tasks))], tasks: tasks, running: []
        ))
        return app
    }

    private nonisolated static let files: @Sendable (String, Int64?) -> String? = { method, task in
        switch method {
        case "file.stat": #"{"size":3,"mtime":"1","kind":"text","mime":"text/plain","ext":"txt","mismatch":false,"previewable":true}"#
        case "file.read": "{\"content\":\"of task \(task ?? 0)\",\"mtime\":\"1\"}"
        default: nil
        }
    }

    private func type(_ text: String, into view: NSTextView) {
        view.insertText(text, replacementRange: NSRange(location: (view.string as NSString).length, length: 0))
    }

    /// Two tasks have the same file open. What is typed must land in the one on screen.
    @Test func editsLandInTheTaskOnScreen() async throws {
        let app = makeApp(tasks: 1...2)
        app.documents.connected(await ScriptedDaemon.client(Self.files))
        defer { app.selectedTaskID = nil }
        for id: Int64 in [1, 2] {
            app.selectedTaskID = id
            app.openFile("a.txt")
        }
        app.selectedTaskID = 1
        let content = NSHostingView(rootView: OpenTask().frame(width: 700, height: 500).environment(app))
        let window = show(content, size: NSSize(width: 700, height: 500))
        defer { window.close() }
        let first = try await wait(for: "the first task's file shows") { find(CodeTextView.self, in: content).flatMap { $0.string == "of task 1" ? $0 : nil } }
        type("!", into: first)
        app.selectedTaskID = 2
        let second = try await wait(for: "the second task's file shows") { find(CodeTextView.self, in: content).flatMap { $0.string == "of task 2" ? $0 : nil } }
        type("?", into: second)
        #expect(app.documents.document("a.txt", in: 1).text == "of task 1!")
        #expect(app.documents.document("a.txt", in: 2).text == "of task 2?")
    }

    @Test func anEditorThatGetsAnotherFileWritesToThatOne() async throws {
        let documents = Documents()
        documents.connected(await ScriptedDaemon.client(Self.files))
        let (one, two) = (documents.document("a.txt", in: 1), documents.document("a.txt", in: 2))
        _ = try await wait(for: "both are read") { one.phase == .text && two.phase == .text ? true : nil }
        let content = NSHostingView(rootView: CodeEditor(file: one, theme: nil, scale: 1) { _, _ in }.frame(width: 400, height: 300))
        let window = show(content, size: NSSize(width: 400, height: 300))
        defer { window.close() }
        let view = try await wait(for: "the editor shows") { find(CodeTextView.self, in: content) }
        content.rootView = CodeEditor(file: two, theme: nil, scale: 1) { _, _ in }.frame(width: 400, height: 300)
        try await settle()
        #expect(view.string == "of task 2")
        type("?", into: view)
        #expect(one.text == "of task 1" && two.text == "of task 2?")
    }

    /// The agent goes on writing while its diff is on screen. Colors computed for longer lines once stopped the app here.
    @Test func aDiffMayChangeWhileItShows() async throws {
        let app = makeApp(tasks: 1...1)
        let version = Counter()
        let client = await ScriptedDaemon.client { method, _ in
            let long = version.value.isMultiple(of: 2)
            let line = long ? "let aVeryLongName = \\\"a long text that is colored to its end\\\" // and a comment" : "let b"
            return switch method {
            case "task.files": #"{"files":[{"path":"a.swift","status":"modified","staged":false}]}"#
            case "task.diff": "{\"diff\":\"diff --git a/a.swift b/a.swift\\n--- a/a.swift\\n+++ b/a.swift\\n@@ -1 +1 @@\\n-let x = 1\\n+\(line)\\n\"}"
            case "file.list": "[]"
            default: nil
            }
        }
        app.worktree.connected(client)
        app.selectedTaskID = 1
        defer { app.selectedTaskID = nil }
        let content = NSHostingView(rootView: DiffTab(path: "a.swift", task: try #require(app.selectedTask)).frame(width: 700, height: 400).environment(app))
        let window = show(content, size: NSSize(width: 700, height: 400))
        defer { window.close() }
        for round in 0..<8 {
            version.value = round
            let before = app.worktree.version
            app.worktree.refresh()
            _ = try await wait(for: "the diff is read") { app.worktree.version > before ? true : nil }
            // Once right after the change, once with the new colors.
            content.layoutSubtreeIfNeeded()
            content.displayIfNeeded()
            try await settle()
        }
        let lines = app.worktree.diffs["a.swift"]?.hunks.flatMap(\.lines).map(\.text) ?? []
        #expect(lines.contains("let b"))
    }

    /// The only line of a new file, in both layouts. It once shared its place in the list with the hunk's header, and did not show.
    @Test func theOnlyLineOfANewFileShows() async throws {
        let app = makeApp(tasks: 1...1)
        let client = await ScriptedDaemon.client { method, _ in
            switch method {
            case "task.files": #"{"files":[{"path":"a.txt","status":"added","staged":false}]}"#
            case "task.diff": #"{"diff":"diff --git a/a.txt b/a.txt\nnew file mode 100644\n--- /dev/null\n+++ b/a.txt\n@@ -0,0 +1 @@\n+hello\n"}"#
            case "file.list": "[]"
            default: nil
            }
        }
        app.worktree.connected(client)
        app.selectedTaskID = 1
        defer { app.selectedTaskID = nil }
        _ = try await wait(for: "the diff is read") { app.worktree.diffs["a.txt"]?.added == 1 ? true : nil }
        let key = "diffSideBySide", old = UserDefaults.standard.object(forKey: key)
        defer { UserDefaults.standard.set(old, forKey: key) }
        for sideBySide in [false, true] {
            UserDefaults.standard.set(sideBySide, forKey: key)
            let content = NSHostingView(rootView: DiffTab(path: "a.txt", task: try #require(app.selectedTask)).frame(width: 700, height: 300).environment(app))
            let window = show(content, size: NSSize(width: 700, height: 300))
            defer { window.close() }
            _ = try await wait(for: "the line is drawn, side by side: \(sideBySide)") { hasGreenRow(content) ? true : nil }
        }
    }

    /// Whether a line across at least a third of the view has the ground of an added line.
    private func hasGreenRow(_ view: NSView) -> Bool {
        guard let picture = view.bitmapImageRepForCachingDisplay(in: view.bounds) else { return false }
        view.cacheDisplay(in: view.bounds, to: picture)
        let columns = Array(stride(from: 0, to: picture.pixelsWide, by: 8))
        return stride(from: 0, to: picture.pixelsHigh, by: 4).contains { y in
            let green = columns.count { x in
                guard let color = picture.colorAt(x: x, y: y)?.usingColorSpace(.sRGB) else { return false }
                return color.greenComponent - color.redComponent > 0.03 && color.greenComponent - color.blueComponent > 0.03
            }
            return green > columns.count / 3
        }
    }

    /// SwiftUI measures with several widths. The text must end up with the one of its field.
    @Test func thePromptIsAsWideAsItsField() async throws {
        let chat = ChatModel(), controller = PromptController()
        chat.open(taskID: 1)
        let text = String(repeating: "several words in one long line ", count: 12)
        let field = PromptField(controller: controller, chat: chat, key: chat.draftKey, text: text, placeholder: "", submit: {})
        let content = NSHostingView(rootView: HStack { field.frame(minHeight: 54, alignment: .top) }.padding(12).frame(width: 640))
        let window = show(content, size: NSSize(width: 640, height: 300))
        defer { window.close() }
        try await settle()
        let view = try #require(controller.view), scroll = try #require(view.enclosingScrollView)
        _ = PromptField.height(of: view, in: 170)
        scroll.tile()
        #expect(scroll.frame.width > 600 && view.frame.width == scroll.contentView.bounds.width)
        #expect(scroll.frame.height >= PromptField.height(of: view, in: scroll.frame.width) - 1, "it grows with its text")
    }

    /// Of two terminals on screen, the one of the pane in use has the keys, and a click on the other tells its pane.
    @Test func typingGoesToTheTerminalOfThePaneInUse() async throws {
        let frame = NSRect(x: 0, y: 0, width: 300, height: 200)
        let first = SmindTerminalView(frame: frame), second = SmindTerminalView(frame: frame.offsetBy(dx: 300, dy: 0))
        let both = NSView(frame: NSRect(x: 0, y: 0, width: 600, height: 200))
        first.ownsKeys = true
        both.addSubview(first)
        both.addSubview(second)
        let window = show(both, size: both.frame.size)
        defer { window.close() }
        _ = try await wait(for: "the first one has the keys") { window.firstResponder === first ? true : nil }
        first.ownsKeys = false
        second.ownsKeys = true
        _ = try await wait(for: "the second one has them") { window.firstResponder === second ? true : nil }
        let told = Counter()
        first.gotKeys = { told.value += 1 }
        window.makeFirstResponder(first)
        _ = try await wait(for: "its pane knows") { told.value == 1 ? true : nil }
    }

    /// A task is open in one window only, and takes along what was typed.
    @Test func aTaskMovesToItsOwnWindowAndBack() async throws {
        let app = makeApp(tasks: 1...3), hub = app.hub
        defer { app.selectedTaskID = nil }
        app.selectedTaskID = 1
        app.chat.setDraft("half a thought", for: app.chat.draftKey)
        app.worktree.message = "fix: it"
        hub.openWindow(for: try #require(app.selectedTask))
        let other = try #require(hub.windows.last)
        #expect(hub.windows.count == 2 && !other.isMain && other.selectedTaskID == 1 && app.selectedTaskID == nil)
        #expect(other.chat.draft(other.chat.draftKey) == "half a thought" && other.worktree.message == "fix: it")
        _ = try await wait(for: "it is on screen") { other.window?.isVisible == true ? true : nil }

        app.select(1)
        #expect(app.selectedTaskID == nil, "its own window has it")
        app.select(2)
        other.select(3)
        #expect(app.selectedTaskID == 3 && other.selectedTaskID == 1, "a task window keeps its task")
        hub.openWindow(for: try #require(app.sidebar.task(1)))
        #expect(hub.windows.count == 2)

        other.worktree.message = "fix: that"
        other.window?.performClose(nil)
        _ = try await wait(for: "it closes") { hub.windows.count == 1 ? true : nil }
        app.select(1)
        #expect(app.selectedTaskID == 1 && app.worktree.message == "fix: that")

        hub.openWindow(for: try #require(app.sidebar.task(2)))
        hub.leave([1, 2])
        #expect(hub.windows.count == 1 && app.selectedTaskID == nil, "a task that is gone has no window")
    }

    /// The banner of a new project sits above the task's panes. It once covered their tab strip.
    @Test func theProjectBannerDoesNotCoverTheTabStrip() async throws {
        let app = makeApp(tasks: 1...1)
        app.selectedTaskID = 1
        app.workbench.edit { $0.open(.chat(1)) }
        defer {
            app.hub.newProject = nil
            app.selectedTaskID = nil
        }
        let content = NSHostingView(rootView: WorkArea().frame(width: 900, height: 600).environment(app))
        let window = show(content, size: NSSize(width: 900, height: 600))
        defer { window.close() }
        // SwiftUI's own buttons say nothing of their text to AppKit, so this goes by the place of the tab strip: it is
        // the highest list that scrolls. The window's coordinates start at the bottom.
        func stripTop() -> CGFloat? { all(NSScrollView.self, in: content).map { $0.convert($0.bounds, to: nil).maxY }.max() }
        let before = try await wait(for: "the panes show") { stripTop() }
        app.hub.newProject = Workspace(id: 1, title: "one", path: "/one")
        _ = try await wait(for: "the strip moves below the banner") { stripTop().flatMap { $0 <= before - 20 ? $0 : nil } }
    }

    /// A task window has no navigation stack, and its title bar said "Untitled" instead of the task.
    @Test func aTaskWindowIsNamedAfterItsTask() async throws {
        let app = makeApp(tasks: 1...2), hub = app.hub
        defer { app.selectedTaskID = nil }
        app.selectedTaskID = 1
        hub.openWindow(for: try #require(app.selectedTask))
        let other = try #require(hub.windows.last)
        defer { other.window?.performClose(nil) }
        let window = try await wait(for: "it is on screen") { other.window.flatMap { $0.isVisible ? $0 : nil } }
        #expect(window.title == "task 1" && window.subtitle == "b")

        let renamed = TaskItem(id: 1, workspaceID: 1, spaceID: nil, parentID: nil, title: "renamed", status: "created", branch: "c")
        app.sidebar.apply(.init(
            sections: [.init(workspace: Workspace(id: 1, title: "one", path: "/one"), nodes: SidebarTree.build(spaces: [], tasks: [renamed]))],
            tasks: [renamed], running: []
        ))
        _ = try await wait(for: "the title follows the rename") { window.title == "renamed" && window.subtitle == "c" ? true : nil }
    }

    /// Add Project hands over to the New Task sheet inside one window. The cursor has to be in its Title field.
    @Test func theNewTaskSheetThatAddProjectOpensHasTheCursorInTitle() async throws {
        let app = makeApp(tasks: 1...1)
        let content = NSHostingView(rootView: Color.clear.frame(width: 600, height: 500).modifier(WindowParts()).environment(app))
        let window = show(content, size: NSSize(width: 600, height: 500))
        defer {
            app.sheet = nil
            window.close()
        }
        window.makeKeyAndOrderFront(nil)
        // The fields of the sheet on screen, the highest first.
        func fields() -> [NSTextField] {
            guard let root = window.attachedSheet?.contentView else { return [] }
            return all(NSTextField.self, in: root).filter(\.isEditable).sorted { $0.convert($0.bounds, to: nil).maxY > $1.convert($1.bounds, to: nil).maxY }
        }
        func isAddProject() -> Bool { fields().contains { $0.placeholderString == "Folder" } }
        app.sheet = .addProject
        _ = try await wait(for: "Add Project shows") { isAddProject() ? true : nil }
        app.sheet = .newTask(workspaceID: 1)
        _ = try await wait(for: "the New Task sheet shows") { !fields().isEmpty && !isAddProject() ? true : nil }
        // A field that is typed in holds the window's editor. The title is the highest field of the sheet.
        _ = try await wait(for: "the cursor is in the Title field") { () -> Bool? in
            guard let title = fields().first, let editor = window.attachedSheet?.firstResponder as? NSTextView, editor.isDescendant(of: title) else { return nil }
            return true
        }
    }

    @Test func thePaletteTakesTheArrowKeys() async throws {
        let app = makeApp(tasks: 1...3)
        app.finder = .commands
        let content = NSHostingView(rootView: Color.clear.modifier(FinderOverlay()).environment(app))
        let window = show(content, size: NSSize(width: 800, height: 600))
        defer { window.close() }
        let field = try await wait(for: "the field shows") { find(NSTextField.self, in: content) }
        window.makeFirstResponder(field)
        let editor = try #require(field.currentEditor() as? NSTextView)
        type("task", into: editor)
        try await settle()
        editor.doCommand(by: #selector(NSResponder.moveDown(_:)))
        try await settle()
        editor.doCommand(by: #selector(NSResponder.insertNewline(_:)))
        #expect(app.finder == nil && app.selectedTaskID == 2, "the second task, newest first")
        app.selectedTaskID = nil
    }

    private final class Told { var texts: [String] = [] }
    private final class Counter: @unchecked Sendable { var value = 0 }

    /// The same port again leaves nothing, so there is nothing to lose.
    @Test func returnInThePortFieldKeepsUnsavedEdits() async throws {
        let app = makeApp(tasks: 1...1)
        app.documents.connected(await ScriptedDaemon.client(Self.files))
        let file = app.documents.document("a.txt", in: 1)
        _ = try await wait(for: "it is read") { file.phase == .text ? true : nil }
        file.text = "mine"
        guard case .local(let port) = app.connections.local.kind else { throw CancellationError() }
        app.hub.useLocal(port: port)
        #expect(app.documents.unsaved.map(\.text) == ["mine"])
    }

    /// Task 1 of one daemon is not task 1 of the next.
    @Test func nothingOfADaemonStaysWhenItIsLeft() async throws {
        let app = makeApp(tasks: 1...1)
        let task = try #require(app.sidebar.task(1)), other = SavedConnection(id: "left-in-a-test", name: "Other", kind: .url("ws://127.0.0.1:9"))
        defer {
            app.hub.connection.stop()
            app.connections.select(app.connections.local.id)
            app.connections.remove(other.id)
        }
        app.sheet = .budget(task)
        app.hub.settingsWorkspace = 1
        app.open(panel: PluginPanelID(plugin: "p", panel: "q"))
        #expect(app.panel != nil)
        #expect(app.hub.connect(to: other))
        #expect(app.sheet == nil && app.panel == nil && app.hub.settingsWorkspace == nil && app.selectedTaskID == nil)
        app.sheet = .addConnection
        #expect(app.sheet?.isTiedToDaemon == false, "the sheet that switches ends by itself")
        app.sheet = nil
    }

    @Test func aHiddenSheetStillTellsThatItFailed() async throws {
        let (go, start) = AsyncStream<Void>.makeStream()
        struct Failure: LocalizedError { var errorDescription: String? { "no network" } }
        for hides in [true, false] {
            let work = SheetWork()
            let told = Told()
            let task = Task {
                await work.finishes({
                    for await _ in go { break }
                    throw Failure()
                }, orTells: { told.texts.append($0) })
            }
            _ = try await wait(for: "it works") { work.isBusy ? true : nil }
            if hides { work.hide() }
            start.yield()
            #expect(await !task.value)
            #expect(told.texts == (hides ? ["no network"] : []) && work.error == (hides ? nil : "no network"))
        }
    }

    @Test func draggedTabRejectsForeignTasks() {
        let tab = DraggedTab(id: "file:README.md", taskID: 1)
        #expect(tab.belongs(to: 1))
        #expect(!tab.belongs(to: 2))
        #expect(!tab.belongs(to: nil))
        #expect(!DraggedTab(id: "file:README.md", taskID: nil).belongs(to: nil))
    }

    @Test func attachmentTempCleanRemovesPreviewFolder() throws {
        let base = FileManager.default.temporaryDirectory.appendingPathComponent("smind-test-\(UUID().uuidString)", isDirectory: true)
        let preview = AttachmentTemp.folder(in: base).appendingPathComponent("run-1/secret.txt")
        try FileManager.default.createDirectory(at: preview.deletingLastPathComponent(), withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: base) }
        try Data("secret".utf8).write(to: preview)
        #expect(FileManager.default.fileExists(atPath: preview.path))
        AttachmentTemp.clean(in: base)
        #expect(!FileManager.default.fileExists(atPath: AttachmentTemp.folder(in: base).path))
    }

    @Test func reconnectKeepsTheLinkWhenSelectionDidNotChange() {
        let hub = Hub()
        defer { hub.connection.stop() }
        let before = hub.connection
        hub.reconnect()
        #expect(hub.connection === before)
    }

    @Test func leavingArchivedTaskDropsItsUnsavedDocuments() async throws {
        let app = makeApp(tasks: 1...2)
        app.documents.connected(await ScriptedDaemon.client(Self.files))
        let one = app.documents.document("a.txt", in: 1)
        let two = app.documents.document("b.txt", in: 2)
        _ = try await wait(for: "both read") { one.phase == .text && two.phase == .text ? true : nil }
        one.text = "edit-1"
        two.text = "edit-2"
        app.hub.leave([1])
        #expect(app.documents.unsaved.map(\.taskID) == [2])
    }
}
