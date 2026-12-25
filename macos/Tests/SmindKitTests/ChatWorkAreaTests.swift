import Foundation
import Testing
@testable import SmindKit

/// Proof tests of the work-area review (not part of the product). Each test fails today and says what the finding is.
@MainActor
@Suite(.serialized, .timeLimit(.minutes(2)))
struct ChatWorkAreaTests {
    // MARK: - helpers

    private func eventually(
        _ what: Comment, within limit: Duration = .seconds(10), sourceLocation: SourceLocation = #_sourceLocation,
        _ condition: () -> Bool
    ) async throws {
        let end = ContinuousClock.now + limit
        while !condition() {
            if ContinuousClock.now > end {
                Issue.record(what, sourceLocation: sourceLocation)
                throw CancellationError()
            }
            try await Task.sleep(for: .milliseconds(10))
        }
    }

    private func withApp(_ body: (LiveDaemonTests.App, TaskItem) async throws -> Void) async throws {
        struct NewWorkspace: Encodable, Sendable { var path: String; var title = "demo"; var routingPolicy = "priority" }
        struct NewTask: Encodable, Sendable { var workspaceId: Int64; var title: String }
        let daemon = try LiveDaemon()
        defer { daemon.cleanUp() }
        try await daemon.start()
        let app = LiveDaemonTests.App(daemon)
        app.connection.start()
        defer { app.connection.stop() }
        try await eventually("connects") { app.connection.phase == .connected }
        let workspace: Workspace = try await app.call("workspace.create", NewWorkspace(path: daemon.repo.path))
        let task: TaskItem = try await app.call("task.create", NewTask(workspaceId: workspace.id, title: "First"))
        try await eventually("the task reaches the sidebar") { app.sidebar.task(task.id) != nil }
        try await body(app, try #require(app.sidebar.task(task.id)))
    }

    // MARK: - Fake daemon helpers

    private func served(_ reply: @escaping @Sendable (FakeTransport.Sent) -> String?) async -> (RPCClient, FakeTransport, Task<Void, Never>) {
        let transport = FakeTransport()
        let client = RPCClient(transport: transport)
        await client.start()
        return (client, transport, Task { await transport.serve(reply) })
    }

    private nonisolated static func chatReplies(queue: String) -> @Sendable (FakeTransport.Sent) -> String? {
        { sent in
            switch sent.method {
            case "chat.list": #"[{"ID":10,"TaskID":1,"Title":"a"}]"#
            case "task.get": #"{"ID":1,"WorkspaceID":1,"Title":"t","Status":"idle"}"#
            case "run.list": "[]"
            case "chat.queueList": queue
            default: nil
            }
        }
    }

    // MARK: - Finding P2: an auto-cancelled prompt is lost when the chat was not open while it queued

    /// ChatModel.show(queue:) (ChatModel.swift:811) keeps an auto-cancelled item only if its id was in `queued` before.
    /// Opening a chat (or coming back to it, or reconnecting after a restart) starts with `queued == []`, so a prompt
    /// that the daemon cancelled in the meantime (delivery failed, cooldown, budget) is never offered back. The web
    /// shows it on first sight (use-chat-queue.ts).
    @Test func anAutoCancelledPromptIsShownEvenIfTheChatWasNotOpenWhenItQueued() async throws {
        let item = #"{"ID":7,"Prompt":"fix the flaky test","Status":"cancelled","CancelKind":"auto","CancelReason":"delivery failed"}"#
        let (client, _, server) = await served(Self.chatReplies(queue: #"{"items":[\#(item)]}"#))
        defer { server.cancel() }
        let chat = ChatModel()
        chat.open(taskID: 1)
        chat.connected(client)
        try await eventually("the chat loads") { chat.chatID != nil && !chat.isLoading }
        try await Task.sleep(for: .milliseconds(200))
        #expect(chat.unsent.map(\.id) == [7], "the user's prompt \"fix the flaky test\" vanished without a trace")
    }

    // MARK: - Finding P2: drafts live in memory only

    /// Drafts (ChatModel.swift:67) is a plain in-memory object; the web keeps a draft per task in localStorage.
    /// A relaunch (quit, crash, the self-update restart) or a daemon switch (forgetDaemon) drops every unsent text.
    @Test func anUnsentDraftSurvivesARelaunch() {
        let memory = Memory()
        let drafts = Drafts(memory: memory)
        let before = ChatModel(memory: memory, drafts: drafts)
        before.setDraft("a long prompt the user typed", for: .chat(10))
        drafts.flush()
        let after = ChatModel(memory: memory)
        #expect(after.draft(.chat(10)) == "a long prompt the user typed", "the draft is gone after a new ChatModel on the same Memory")
    }

    @Test func switchingDaemonDoesNotDropDraftsSilently() {
        let chat = ChatModel()
        chat.setDraft("typed for chat 10", for: .chat(10))
        chat.forgetDaemon()
        #expect(chat.draft(.chat(10)) == "typed for chat 10", "forgetDaemon() wipes every draft with no prompt (only unsaved files get one)")
    }

    // MARK: - Finding P3: the @-completer shows the old daemon's paths after a daemon switch

    /// Completer.disconnected() clears only `pathsLoadedAt`. `paths` and `pathsTaskID` stay, and task ids are small
    /// integers that two daemons both have, so task 1 of the new daemon is offered the files of task 1 of the old one.
    @Test func theCompleterDoesNotOfferAnotherDaemonsFiles() async throws {
        let (clientA, _, serverA) = await served { sent in
            switch sent.method {
            case "task.searchIndex": #"{"paths":["secret-of-daemon-a.go"]}"#
            case "chat.list": "[]"
            case "task.get": #"{"ID":1,"WorkspaceID":1,"Title":"t","Status":"idle"}"#
            case "run.list": "[]"
            case "chat.queueList": #"{"items":null}"#
            default: nil
            }
        }
        defer { serverA.cancel() }
        let chat = ChatModel()
        chat.open(taskID: 1)
        chat.connected(clientA)
        try await eventually("the first daemon's files load") {
            chat.completer.loadPathsIfNeeded()
            return !chat.completer.files(matching: "", limit: 5).isEmpty
        }
        // The user connects to another daemon (Hub.connect → disconnected, forgetDaemon, connected).
        chat.disconnected()
        chat.forgetDaemon()
        let (clientB, _, serverB) = await served { sent in sent.method == "task.searchIndex" ? FakeTransport.later : nil }
        defer { serverB.cancel() }
        chat.connected(clientB)
        #expect(chat.completer.files(matching: "", limit: 5).isEmpty, "offers: \(chat.completer.files(matching: "", limit: 5))")
    }
}
