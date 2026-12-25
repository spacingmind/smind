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
        try await Task.sleep(for: .seconds(3))
        #expect(connection.phase != .connecting, "still \(connection.phase) after 3 s of silence")
    }
}
