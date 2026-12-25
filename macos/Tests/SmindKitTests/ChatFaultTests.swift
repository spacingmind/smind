import Foundation
import Testing
@testable import SmindKit

/// Proofs for the review of SmindKit (goal-1/review/kit.md). Each test states what the app should do; a test that
/// fails shows the finding.
@MainActor
@Suite(.timeLimit(.minutes(1)))
struct ChatFaultTests {
    private func task(_ id: Int64) -> TaskItem { TaskItem(id: id, workspaceID: 1, parentID: nil, title: "t\(id)", status: "created") }

    private func queue(chat: Int64, _ items: String) -> DaemonNotification {
        DaemonNotification(topic: "chat.queueUpdated", seq: 1, raw: Data(#"{"event":{"payload":{"chatId":\#(chat),"items":\#(items)}}}"#.utf8))
    }

    /// F-K1: the unread marks of the daemon switched to are wiped by the switch itself.
    @Test func switchingDaemonKeepsTheNewDaemonsUnreadMarks() throws {
        var store: [String: Data] = [:]
        let memory = Memory(read: { store[$0] }, write: { store[$0] = $1 })
        memory.daemon = "A"
        let sidebar = SidebarModel(memory: memory)
        sidebar.apply(.init(sections: [], tasks: [task(7)], running: []))   // A has loaded: hasLoaded is true
        // What Hub.leaveDaemon does: the new daemon's id first, then every model forgets.
        memory.daemon = "B"
        memory.set(Set<Int64>([7]), for: "unreadTasks")                      // B's marks, saved earlier
        sidebar.forgetDaemon()
        #expect(memory.value("unreadTasks", as: Set<Int64>.self) == [7], "B's saved unread marks were overwritten")
    }

    /// F-K2: text typed and not sent is dropped when the app moves to another daemon (and never written down).
    @Test func anUnsentDraftSurvivesLeavingADaemonAndComingBack() {
        let chat = ChatModel()
        chat.setDraft("half a thought", for: .chat(5))
        chat.forgetDaemon()
        #expect(chat.draft(.chat(5)) == "half a thought")
    }

    /// F-K3: a queued prompt that the daemon gave up on while the user was in another chat is never shown.
    @Test func aPromptTheDaemonGaveUpOnShowsAlsoWhenTheChatIsOpenedLater() {
        let chat = ChatModel()
        chat.open(chatID: 5)
        chat.handle(queue(chat: 5, #"[{"ID":1,"Prompt":"run the migration","Status":"queued","Source":"user"}]"#))
        #expect(chat.queued.map(\.id) == [1])
        chat.open(chatID: 6)   // the user goes to another chat; the daemon cancels the prompt meanwhile
        chat.open(chatID: 5)   // and comes back: load() reads queueList, which lists the cancelled item
        chat.handle(queue(chat: 5, #"[{"ID":1,"Prompt":"run the migration","Status":"cancelled","CancelKind":"auto","CancelReason":"provider is cooling down","Source":"user"}]"#))
        #expect(chat.unsent.map(\.prompt) == ["run the migration"], "the user's prompt is gone without a trace")
    }

    /// F-K6: this app has one identity at a daemon. After a switch the layouts speak under another id than the sidebar.
    @Test func theAppKeepsOneClientIDAtEachDaemon() {
        var store: [String: Data] = [:]
        let memory = Memory(read: { store[$0] }, write: { store[$0] = $1 })
        memory.daemon = "A"
        let layouts = Layouts(memory: memory), sidebar = SidebarModel(memory: memory)
        #expect(layouts.clientID == sidebar.clientID, "same id at the first daemon")
        memory.daemon = "B"
        layouts.forgetDaemon()
        sidebar.forgetDaemon()
        #expect(layouts.clientID == sidebar.clientID, "layouts still use \(layouts.clientID), the sidebar \(sidebar.clientID)")
    }

    /// F-K8: changing a goal's title must not send the autonomy, budget and weight the sheet was opened with: another
    /// client may have changed them since, and the stale values would be written back.
    @Test func editingATitleSendsOnlyTheTitle() throws {
        let goal = try JSONDecoder().decode(Goal.self, from: Data(#"{"id":3,"title":"Ship","criteria":"c","budgetUsd":50,"weight":5,"autonomy":"L1","state":"active"}"#.utf8))
        var draft = GoalDraft(goal)
        draft.title = "Ship it"
        let json = try JSONEncoder().encode(draft.fields(changing: goal))
        let sent = try #require(try JSONSerialization.jsonObject(with: json) as? [String: Any])
        #expect(Set(sent.keys) == ["title"], "sent: \(sent)")
    }

    /// F-K8 (reloaded goal): sheet opened with goal A (L2, $50), parent reloads goal B (L1, $20), user edits only the title.
    @Test func editingATitleAfterReloadSendsOnlyTheTitle() throws {
        let goalA = try JSONDecoder().decode(Goal.self, from: Data(#"{"id":3,"title":"Ship","criteria":"c","budgetUsd":50,"weight":5,"autonomy":"L2","state":"active"}"#.utf8))
        let goalB = try JSONDecoder().decode(Goal.self, from: Data(#"{"id":3,"title":"Ship","criteria":"c","budgetUsd":20,"weight":5,"autonomy":"L1","state":"active"}"#.utf8))
        var draft = GoalDraft(goalA)
        draft.title = "Ship it"
        let json = try JSONEncoder().encode(draft.fields(changing: goalB))
        let sent = try #require(try JSONSerialization.jsonObject(with: json) as? [String: Any])
        #expect(Set(sent.keys) == ["title"], "sent: \(sent)")
    }

    /// F-K2: drafts are cached in memory per daemon, debounced on edit, flushed on leave/switch/quit, and dropped when empty or gone.
    @Test func draftsCacheDebounceFlushAndDrop() async throws {
        var store: [String: Data] = [:]
        var reads = 0
        var writes = 0
        let memory = Memory(
            read: { key in reads += 1; return store[key] },
            write: { key, data in writes += 1; store[key] = data }
        )
        memory.daemon = "A"
        let drafts = Drafts(memory: memory, saveDelay: .milliseconds(60))
        let chat = ChatModel(memory: memory, drafts: drafts)
        let readsAfterInit = reads

        // Repeated reads hit the in-memory cache, not Memory.
        chat.open(chatID: 10)
        chat.setDraft("h", for: .chat(10))
        chat.setDraft("he", for: .chat(10))
        chat.setDraft("hello", for: .chat(10))
        _ = chat.draft(.chat(10))
        _ = chat.draft(.chat(10))
        #expect(reads == readsAfterInit, "draft() decoded Memory on read")
        #expect(writes == 0, "setDraft() encoded Memory on every key press")

        // Leaving the chat flushes immediately.
        chat.open(chatID: 11)
        #expect(writes == 1)
        #expect(memory.value("draftTexts", as: [String: String].self) == ["chat:10": "hello"])

        // Debounced write persists after the pause.
        chat.setDraft("later", for: .chat(11))
        let deadline = ContinuousClock.now + .seconds(20)
        while writes < 2 && ContinuousClock.now < deadline {
            try await Task.sleep(for: .milliseconds(20))
        }
        #expect(writes == 2)
        #expect(memory.value("draftTexts", as: [String: String].self)?["chat:11"] == "later")

        // Emptying a draft removes it from storage.
        chat.setDraft("", for: .chat(11))
        drafts.flush()
        #expect(memory.value("draftTexts", as: [String: String].self)?["chat:11"] == nil)

        // Switching daemon flushes A's pending draft under A and loads B's once.
        chat.setDraft("unsaved on A", for: .chat(12))
        memory.daemon = "B"
        memory.set(["chat:10": "on B"], for: "draftTexts")
        chat.forgetDaemon()
        #expect(chat.draft(.chat(10)) == "on B")
        #expect(chat.draft(.chat(12)) == "")
        #expect(memory.value("draftTexts", as: [String: String].self, daemon: "A")?["chat:12"] == "unsaved on A")

        // Dropping entries when a chat is archived or a task is deleted.
        chat.setDraft("doomed chat", for: .chat(20))
        chat.setDraft("doomed task", for: .task(30))
        chat.handle(DaemonNotification(topic: "chat.archived", seq: 2, raw: Data(#"{"event":{"payload":{"chat":{"ID":20,"TaskID":99,"Title":"x","ArchivedAt":"2026-12-25T00:00:00Z"}}}}"#.utf8)))
        chat.handle(DaemonNotification(topic: "task.deleted", seq: 3, raw: Data(#"{"event":{"payload":{"id":30,"workspaceId":1,"spaceId":null}}}"#.utf8)))
        #expect(chat.draft(.chat(20)) == "")
        #expect(chat.draft(.task(30)) == "")
    }

    /// F-K3: unsent shows only auto-cancelled items from the last 7 days, newest 3.
    @Test func unsentShowsOnlyRecentNewestThree() {
        let now = Date()
        let fmt = ISO8601DateFormatter()
        let old = fmt.string(from: now.addingTimeInterval(-8 * 24 * 60 * 60))
        let d1 = fmt.string(from: now.addingTimeInterval(-4 * 60 * 60))
        let d2 = fmt.string(from: now.addingTimeInterval(-3 * 60 * 60))
        let d3 = fmt.string(from: now.addingTimeInterval(-2 * 60 * 60))
        let d4 = fmt.string(from: now.addingTimeInterval(-1 * 60 * 60))
        let items = """
        [
          {"ID":1,"Prompt":"too old","Status":"cancelled","CancelKind":"auto","UpdatedAt":"\(old)"},
          {"ID":2,"Prompt":"fourth","Status":"cancelled","CancelKind":"auto","UpdatedAt":"\(d1)"},
          {"ID":3,"Prompt":"third","Status":"cancelled","CancelKind":"auto","UpdatedAt":"\(d2)"},
          {"ID":4,"Prompt":"second","Status":"cancelled","CancelKind":"auto","UpdatedAt":"\(d3)"},
          {"ID":5,"Prompt":"newest","Status":"cancelled","CancelKind":"auto","UpdatedAt":"\(d4)"}
        ]
        """
        let chat = ChatModel()
        chat.open(chatID: 5)
        chat.handle(queue(chat: 5, items))
        #expect(chat.unsent.map(\.id) == [5, 4, 3])
    }

    /// F-K9: a daemon that takes the socket and then says nothing must not keep the app in "Connecting" for good. The
    /// heartbeat only starts after events.subscribe has been answered.
    @Test func aSilentDaemonEndsTheConnectingPhase() async throws {
        let transport = FakeTransport()
        let connection = DaemonConnection(
            connect: { RPCClient(transport: transport) },
            heartbeat: (.milliseconds(50), .milliseconds(100)),
            handshakeTimeout: .milliseconds(100),
            sleep: { _ in try await Task.sleep(for: .seconds(10)) }
        )
        connection.start()
        defer { connection.stop() }
        try await eventually("the silent daemon is given up") { connection.phase != .connecting }
    }

    /// F-K9 (hung connect): a `connect` closure that ignores cancellation must not block the timeout, and any client it
    /// returns later must be closed.
    @Test func aHungConnectThatIgnoresCancellationTimesOutAndClosesLateClient() async throws {
        final class LateBox: @unchecked Sendable {
            private let lock = NSLock()
            private var continuation: CheckedContinuation<RPCClient, Never>?
            func wait() async -> RPCClient {
                await withCheckedContinuation { c in
                    lock.lock()
                    continuation = c
                    lock.unlock()
                }
            }
            func release(_ client: RPCClient) {
                lock.lock()
                let c = continuation
                continuation = nil
                lock.unlock()
                c?.resume(returning: client)
            }
        }
        let box = LateBox()
        let lateTransport = FakeTransport()
        let connection = DaemonConnection(
            connect: { await box.wait() },
            heartbeat: (.milliseconds(50), .milliseconds(100)),
            handshakeTimeout: .milliseconds(100),
            sleep: { _ in try await Task.sleep(for: .seconds(10)) }
        )
        connection.start()
        defer { connection.stop() }
        try await eventually("a connect() that ignores cancellation is given up") { connection.phase != .connecting }

        // When the hung connect eventually returns a client, it must be closed rather than leaked.
        let lateClient = RPCClient(transport: lateTransport)
        box.release(lateClient)
        try await eventually("the late client is closed") { lateTransport.isClosed }
    }

    /// A loaded machine may hold a task back for seconds, so a fixed sleep says nothing about the code.
    private func eventually(_ what: Comment, _ condition: () -> Bool) async throws {
        let deadline = ContinuousClock.now + .seconds(20)
        while !condition(), ContinuousClock.now < deadline { try await Task.sleep(for: .milliseconds(10)) }
        #expect(condition(), what)
    }
}
