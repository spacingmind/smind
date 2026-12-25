import Foundation
import Testing
@testable import SmindKit

/// The minor findings of the work area review (#1746): what was swallowed, repeated or overwritten.
@MainActor
@Suite(.serialized, .timeLimit(.minutes(2)))
struct WorkAreaMinorTests {
    // MARK: - helpers

    private func eventually(
        _ what: Comment, within limit: Duration = .seconds(20), sourceLocation: SourceLocation = #_sourceLocation,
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

    /// What the fake daemon was asked, in order.
    private final class Log: @unchecked Sendable {
        private let lock = NSLock()
        private var all: [FakeTransport.Sent] = []
        func add(_ sent: FakeTransport.Sent) { lock.withLock { all.append(sent) } }
        func sent(_ method: String) -> [FakeTransport.Sent] { lock.withLock { all.filter { $0.method == method } } }
    }

    private func served(_ log: Log = Log(), _ reply: @escaping @Sendable (FakeTransport.Sent) -> String?) async -> (RPCClient, FakeTransport, Task<Void, Never>) {
        let transport = FakeTransport()
        let client = RPCClient(transport: transport)
        await client.start()
        return (client, transport, Task { await transport.serve { sent in
            log.add(sent)
            return reply(sent)
        } })
    }

    // MARK: - Pull request page

    private func focus(_ sent: FakeTransport.Sent) -> Double? {
        if case .object(let params) = sent.params, case .number(let id)? = params["taskId"] { return id }
        return nil
    }

    @Test func closingThePullRequestPageOfOneWindowKeepsTheFocusOfAnother() async throws {
        let log = Log()
        let (client, _, server) = await served(log) { $0.method == "task.prDetailsFocus" ? "{}" : nil }
        defer { server.cancel() }
        let (first, second) = (PullRequestPage(), PullRequestPage())
        first.connected(client)
        second.connected(client)
        defer {
            first.show(taskID: nil)
            second.show(taskID: nil)
        }
        first.show(taskID: 1)
        second.show(taskID: 2)
        try await eventually("both pages said what they show") {
            let said = log.sent("task.prDetailsFocus").compactMap(focus)
            return said.contains(1) && said.contains(2)
        }
        second.show(taskID: nil)
        try await eventually("the focus goes back to the page that is still on screen") { log.sent("task.prDetailsFocus").last.flatMap(focus) == 1 }
        #expect(log.sent("task.prDetailsFocus").allSatisfy { focus($0) != nil }, "no window says that nothing is shown while another shows a page")
    }

    @Test func theLastPageToCloseClearsTheFocus() async throws {
        let log = Log()
        let (client, _, server) = await served(log) { $0.method == "task.prDetailsFocus" ? "{}" : nil }
        defer { server.cancel() }
        let page = PullRequestPage()
        page.connected(client)
        page.show(taskID: 3)
        try await eventually("the page said what it shows") { log.sent("task.prDetailsFocus").compactMap(focus).contains(3) }
        page.show(taskID: nil)
        try await eventually("the daemon is told that none is shown") { log.sent("task.prDetailsFocus").last.map { focus($0) == nil } == true }
    }

    private func details(_ title: String) -> String {
        """
        {"taskId":1,"number":7,"repo":"a/b","url":"https://github.com/a/b/pull/7","title":"\(title)","state":"open","draft":false,
         "mergeable":"mergeable","reviewDecision":"","body":"","bodyTruncated":false,
         "checks":{"state":"success","passed":0,"failed":0,"pending":0,"total":0,"truncated":false},
         "reviews":{"approvals":0,"truncated":false},"threads":{"truncated":false},"fetchedAt":"","stale":""}
        """
    }

    @Test func anOlderPullRequestLoadNeverReplacesANewerOne() async throws {
        let log = Log()
        let (client, transport, server) = await served(log) { sent in
            switch sent.method {
            case "task.prDetailsFocus": "{}"
            case "pr.watches": #"{"watches":[]}"#
            // Both answers are given by the test, in the other order.
            case "task.prDetails": FakeTransport.later
            default: nil
            }
        }
        defer { server.cancel() }
        let page = PullRequestPage()
        page.connected(client)
        page.show(taskID: 1)
        defer { page.show(taskID: nil) }
        try await eventually("the first load asked") { log.sent("task.prDetails").count == 1 }
        let refresh = Task { await page.refresh() }
        try await eventually("the second load asked") { log.sent("task.prDetails").count == 2 }
        let (older, newer) = (log.sent("task.prDetails")[0], log.sent("task.prDetails")[1])
        transport.push(#"{"id":"\#(newer.id!)","result":\#(details("newer"))}"#)
        await refresh.value
        try await eventually("the newer answer shows") { page.details?.title == "newer" }
        transport.push(#"{"id":"\#(older.id!)","result":\#(details("older"))}"#)
        try await eventually("the older answer has come back and been dealt with") { !page.isLoading }
        #expect(page.details?.title == "newer")
    }

    // MARK: - Chat

    private func openChat(_ log: Log = Log(), queue: String = #"{"items":null}"#, runs: String = "[]", extra: @escaping @Sendable (FakeTransport.Sent) -> String? = { _ in nil }) async throws -> (ChatModel, Task<Void, Never>) {
        let (client, _, server) = await served(log) { sent in
            switch sent.method {
            case "chat.list": #"[{"ID":10,"TaskID":1,"Title":"a"}]"#
            case "task.get": #"{"ID":1,"WorkspaceID":1,"Title":"t","Status":"idle"}"#
            case "run.list": runs
            case "chat.queueList": queue
            default: extra(sent)
            }
        }
        let chat = ChatModel()
        chat.open(taskID: 1)
        chat.connected(client)
        try await eventually("the chat loads") { chat.chatID == 10 && !chat.isLoading }
        return (chat, server)
    }

    private func item(_ json: String) throws -> QueueItem { try JSONDecoder().decode(QueueItem.self, from: Data(json.utf8)) }

    @Test func aQueuedPromptThatCouldNotBeTakenBackSaysSo() async throws {
        let (chat, server) = try await openChat()
        defer { server.cancel() }
        // The daemon has no such item any more: it started.
        let started = try item(#"{"ID":4,"Prompt":"fix it","Status":"queued"}"#)
        #expect(await chat.cancel(started) == false)
        #expect(chat.error != nil, "the user sees why nothing happened")
        chat.dismissError()
        await chat.edit(started)
        #expect(chat.error != nil)
        #expect(chat.draft(chat.draftKey) == "", "the text is not put back while it may still run")
    }

    @Test func aSendWhileAnotherIsUnderWayIsSaidNotSwallowed() async throws {
        let (chat, server) = try await openChat()
        defer { server.cancel() }
        chat.isSending = true
        #expect(await chat.send("hello") == false)
        #expect(chat.error == ChatModel.sendingNow)
    }

    @Test func referencesBeyondTheLimitAreSaidNotDropped() async throws {
        let log = Log()
        let limits = #"{"attachments":{"maxCount":1,"maxImageBytes":100,"maxFileBytes":100,"maxTotalBytes":200,"images":[]}}"#
        let (chat, server) = try await openChat(log) { sent in
            switch sent.method {
            case "daemon.info": limits
            case "run.start": #"{"runId":"r1"}"#
            default: nil
            }
        }
        defer { server.cancel() }
        try await eventually("the limits are known") { chat.attachmentLimits != nil }
        chat.options.choose(provider: "fake", model: "")
        chat.mention("a.go")
        chat.mention("b.go")
        await chat.sendDraft()
        #expect(log.sent("run.start").count == 1, "the prompt itself goes")
        let error = try #require(chat.error, "one file reference did not fit and the user is told")
        #expect(error.contains("1 of"))
    }

    @Test func editingAQueuedPromptKeepsTheFilesItNamed() async throws {
        let (chat, server) = try await openChat { sent in sent.method == "chat.queueCancel" ? "{}" : nil }
        defer { server.cancel() }
        let queued = try item("""
        {"ID":5,"Prompt":"look at @src/a.go and the issue","Status":"queued",
         "attachments":[{"id":"1","kind":"file_ref","path":"src/a.go"},{"id":"2","kind":"issue","number":7,"title":"Bug"}]}
        """)
        #expect(chat.canEdit(queued))
        await chat.edit(queued)
        #expect(chat.draft(chat.draftKey) == "look at @src/a.go and the issue")
        #expect(chat.references(chat.draftKey).map(\.id) == ["2"], "the issue comes back as a chip, the file is in the text")
        #expect(chat.error == nil)
    }

    @Test func editingAQueuedPromptWithPicturesIsRefusedAndLeavesItQueued() async throws {
        let log = Log()
        let (chat, server) = try await openChat(log) { sent in sent.method == "chat.queueCancel" ? "{}" : nil }
        defer { server.cancel() }
        let queued = try item(#"{"ID":6,"Prompt":"see this","Status":"queued","attachments":[{"id":"1","kind":"image","name":"a.png"}]}"#)
        #expect(!chat.canEdit(queued))
        await chat.edit(queued)
        #expect(log.sent("chat.queueCancel").isEmpty, "taking it out of the queue would lose the picture")
        #expect(chat.error != nil)
    }

    @Test func theFindBarSearchesOnceForEachChangeOfQueryOrRuns() async throws {
        let runs = #"[{"ID":"r1","TaskID":1,"ChatID":10,"Provider":"fake","Prompt":"find the needle","Status":"done","StartedAt":"2026-12-24T00:00:00Z"}]"#
        let (chat, server) = try await openChat(runs: runs)
        defer { server.cancel() }
        try await eventually("the turn shows") { chat.runs.count == 1 }
        let before = chat.findScans
        #expect(chat.hits(for: "needle").count == 1)
        for _ in 0..<5 { _ = chat.hits(for: "needle") }
        #expect(chat.findScans == before + 1, "five more draws search nothing")
        #expect(chat.hits(for: "hay").isEmpty)
        #expect(chat.findScans == before + 2, "a new query is searched")
        #expect(chat.hits(for: "needle").count == 1)
        #expect(chat.findScans == before + 3)
    }

    // MARK: - Terminal

    private func written(_ sent: FakeTransport.Sent) -> String? {
        guard sent.method == "terminal.write", case .object(let params)? = sent.params, case .string(let text)? = params["data"] else { return nil }
        return text
    }

    /// The text of every write until one says `last`, whatever else the shell asks for meanwhile.
    private func writes(until last: String, _ transport: FakeTransport) async -> [String] {
        var all: [String] = []
        while all.last != last {
            let sent = await transport.next()
            guard let text = written(sent) else { continue }
            all.append(text)
            // One write waits for the answer to the one before.
            if let id = sent.id { transport.push(#"{"id":"\#(id)","result":null}"#) }
        }
        return all
    }

    @Test func typingWhileTheShellOpensIsHeldBackAndSentOnceItIsThere() async throws {
        let transport = FakeTransport()
        let client = RPCClient(transport: transport)
        await client.start()
        let shells = Shells()
        shells.connected(client)
        let shell = shells.shell("one", in: 1)
        // The shell holds its screen weakly.
        let screen = LiveDaemonTests.RecordingScreen()
        defer { withExtendedLifetime(screen) {} }
        shell.screen = screen
        let list = await transport.next()
        #expect(list.method == "terminal.list")
        #expect(shell.phase == .opening)
        shell.type("ls")
        shell.type(" -l\n")
        transport.push(#"{"id":"\#(list.id!)","result":[{"ID":"one","Status":"running"}]}"#)
        try await eventually("the shell is live") { shell.phase == .live }
        shell.type("exit\n")
        #expect(await writes(until: "exit\n", transport) == ["ls -l\n", "exit\n"], "what was typed while it opened is not lost, and stays in order")
    }

    @Test func textTypedForAShellThatEndedIsNotWrittenToALaterAttach() async throws {
        let transport = FakeTransport()
        let client = RPCClient(transport: transport)
        await client.start()
        let shells = Shells()
        shells.connected(client)
        let shell = shells.shell("gone", in: 1)
        // The shell holds its screen weakly.
        let screen = LiveDaemonTests.RecordingScreen()
        defer { withExtendedLifetime(screen) {} }
        shell.screen = screen
        let list = await transport.next()
        shell.type("rm -rf build\n")
        transport.push(#"{"id":"\#(list.id!)","result":[]}"#)
        try await eventually("the shell is known to have ended") { shell.phase == .ended }
        shell.retry()
        let again = await transport.next()
        #expect(again.method == "terminal.list")
        transport.push(#"{"id":"\#(again.id!)","result":[{"ID":"gone","Status":"running"}]}"#)
        try await eventually("it is live") { shell.phase == .live }
        shell.type("x")
        #expect(await writes(until: "x", transport) == ["x"], "the old text is gone")
    }
}
