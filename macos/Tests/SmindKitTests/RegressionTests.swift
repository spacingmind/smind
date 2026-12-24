import Foundation
import Testing
@testable import SmindKit

/// Bugs that a review found and no test had caught.
@MainActor
@Suite(.timeLimit(.minutes(1)))
struct RegressionTests {
    private func eventually(_ what: Comment, _ condition: () -> Bool) async throws {
        for _ in 0..<500 {
            if condition() { return }
            try await Task.sleep(for: .milliseconds(10))
        }
        Issue.record(what)
        throw CancellationError()
    }

    private func served(_ reply: @escaping @Sendable (FakeTransport.Sent) -> String?) async -> (RPCClient, FakeTransport, Task<Void, Never>) {
        let transport = FakeTransport()
        let client = RPCClient(transport: transport)
        await client.start()
        return (client, transport, Task { await transport.serve(reply) })
    }

    // MARK: - Files and diffs

    /// The colors are computed in the background, and meet a diff that has changed since.
    @Test func colorsOfAnOldDiffNeverLieOverNewText() throws {
        func diff(_ line: String) throws -> FileDiff {
            try #require(FileDiff.parse("diff --git a/a.swift b/a.swift\n--- a/a.swift\n+++ b/a.swift\n@@ -1 +1 @@\n-let x = 1\n+\(line)\n").first)
        }
        let syntax = try #require(Syntax(language: "swift"))
        let old = try diff("let aLongName = \"a long text that the file had before\""), new = try diff("let b")
        let colors = FileDiff.Colors(old, syntax)
        #expect(old.hunks.flatMap(\.lines).contains { !colors.tokens(of: $0).isEmpty })
        for line in new.hunks.flatMap(\.lines) {
            for token in colors.tokens(of: line) { #expect(NSMaxRange(token.range) <= line.text.utf16.count, "\(line.text)") }
        }
        let added = try #require(new.hunks.flatMap(\.lines).first { $0.text == "let b" })
        #expect(colors.tokens(of: added).isEmpty)
    }

    /// Reading an unedited file again takes a moment, in which the user may start to type.
    @Test func whatIsTypedWhileAFileIsReadAgainStays() async throws {
        let client = FakeTransport()
        let rpc = RPCClient(transport: client)
        await rpc.start()
        func stat(_ mtime: String) -> String { #"{"size":3,"mtime":"\#(mtime)","kind":"text","mime":"text/plain","ext":"txt","mismatch":false,"previewable":true}"# }
        func answer(_ method: String, _ result: String) async {
            let sent = await client.next()
            #expect(sent.method == method)
            client.push("{\"id\":\"\(sent.id ?? "")\",\"result\":\(result)}")
        }
        let file = OpenFile(taskID: 1, path: "a.txt", client: rpc)
        let first = Task { await file.load() }
        await answer("file.stat", stat("1"))
        await answer("file.read", #"{"content":"one","mtime":"1"}"#)
        await first.value
        #expect(file.text == "one")

        let again = Task { await file.check() }
        await answer("file.stat", stat("2"))
        // It asks twice: whether it changed, then what it is now.
        await answer("file.stat", stat("2"))
        let read = await client.next()
        file.text = "one and mine"
        client.push("{\"id\":\"\(read.id ?? "")\",\"result\":{\"content\":\"two\",\"mtime\":\"2\"}}")
        await again.value
        #expect(file.text == "one and mine" && file.isDirty && file.conflict == .changed)
    }

    @Test func aCommitMessageStaysWithItsTask() async throws {
        let (client, transport, server) = await served { sent in
            switch sent.method {
            case "task.commit": FakeTransport.later
            case "task.files": #"{"files":[]}"#
            case "task.diff": #"{"diff":""}"#
            case "file.list": "[]"
            default: nil
            }
        }
        defer { server.cancel() }
        let tree = Worktree()
        tree.connected(client)
        tree.open(taskID: 1)
        tree.message = "feat: one"
        let commit = Task { try await tree.commit(tree.message) }
        try await eventually("it is under way") { tree.isBusy }
        tree.open(taskID: 2)
        #expect(tree.message == "" && !tree.isBusy && tree.lastCommit == nil)
        tree.message = "feat: two"
        // The answer for the first task comes while the second is open. Its request is the only one without an answer.
        for id in 1...30 { transport.push(#"{"id":"\#(id)","result":{"commit":"abcdef123","subject":"feat: one","files":1}}"#) }
        _ = try await commit.value
        #expect(tree.message == "feat: two" && tree.lastCommit == nil)
        tree.open(taskID: 1)
        #expect(tree.message == "" && tree.lastCommit?.subject == "feat: one" && !tree.isBusy)
    }

    @Test func aLineNumberFromAProgramIsNotTrusted() {
        #expect(FilePlace("a.go:999999999999", in: nil)?.line == nil)
        #expect(FilePlace("a.go:12:3", in: nil) == FilePlace("a.go:12", in: nil))
        let text = "a\nbb\nccc" as NSString
        let started = ContinuousClock.now
        #expect([0, 1, 2, 3, 4, 99_999_999, .max].map(text.start(ofLine:)) == [0, 0, 2, 5, 8, 8, 8])
        #expect(ContinuousClock.now - started < .seconds(1))
        #expect(("" as NSString).start(ofLine: 9) == 0)
    }

    // MARK: - Output

    @Test func outputOfWindowsProgramsKeepsItsLines() {
        let text = (1...3000).map { "line \($0)" }.joined(separator: "\r\n")
        let excerpt = TextExcerpt(text)
        #expect(excerpt.lines.count == 3000 && excerpt.lines.last == "line 3000" && !excerpt.isCut && excerpt.cutLines == 0)
        #expect("a\r\nb\nc".textLines.map(String.init) == ["a", "b", "c"])
        #expect(MarkdownBlock.parse("# A\r\n\r\ntext") == MarkdownBlock.parse("# A\n\ntext"))
    }

    @Test func whatIsLeftOutIsSaid() {
        let wide = TextExcerpt("short\n" + String(repeating: "x", count: 5000))
        #expect(wide.cutLines == 1 && !wide.isCut && wide.lines[1].count == 2000)
        let long = String(repeating: "ab\n", count: 40_000)
        #expect(TextExcerpt(long).isCut && TextExcerpt(long, fromEnd: true).isCut && !TextExcerpt("ab").isCut)
    }

    // MARK: - Connections

    @Test func aPasswordBelongsToTheAddressItWasTypedFor() {
        var entry = AddressEntry()
        entry.address = "https://mine"
        entry.probe = DaemonProbe(isDaemon: true, version: "1.0.0", needsPassword: true)
        entry.password = "correct horse"
        entry.address = "https://mine"
        #expect(entry.password == "correct horse")
        entry.address = "https://minx"
        #expect(entry.password.isEmpty && entry.probe == nil)
    }

    @Test func noAddressStopsTheApp() {
        for bad in ["http://a%20b", "http://a b", "http://a%2fb", "http://%", "http://a%00", "http://[::1", "http://a\\b", "http://a%25b:1"] {
            #expect(throws: ConnectError.self, "\(bad)") { try Endpoint(address: bad) }
        }
        for good in ["http://box", "https://tiếng-việt.example:9", "http://my_box:4648", "http://[fe80::1]:4648"] {
            if let endpoint = try? Endpoint(address: good) { #expect(endpoint.socketURL.host() != nil, "\(good)") }
        }
    }

    /// A network that is gone says nothing at all.
    @Test func aSilentDaemonIsNotCalledConnected() async throws {
        let (transport, next) = (FakeTransport(), FakeTransport())
        let left = Unchecked(value: NSMutableArray(array: [transport, next]))
        let connection = DaemonConnection(
            connect: {
                let transport = left.value.firstObject as! FakeTransport
                if left.value.count > 1 { left.value.removeObject(at: 0) }
                return RPCClient(transport: transport)
            },
            heartbeat: (.milliseconds(50), .milliseconds(200)), sleep: { _ in try await Task.sleep(for: .milliseconds(10)) }
        )
        // Answers for a while, then no more.
        let first = Task {
            await transport.serve { $0.method == "events.subscribe" ? "{}" : FakeTransport.later }
        }
        let second = Task { await next.serve { _ in "[]" } }
        defer {
            first.cancel()
            second.cancel()
            connection.stop()
        }
        connection.start()
        try await eventually("connects") { connection.phase == .connected }
        let old = connection.client
        try await eventually("it notices, and connects again") { connection.phase == .connected && connection.client !== old }
        let new = connection.client
        try await Task.sleep(for: .milliseconds(600))
        #expect(connection.phase == .connected && connection.client === new, "one that answers is left alone")
    }

    @Test func anOldDaemonIsNamedAsSuch() async throws {
        let transport = FakeTransport()
        let connection = DaemonConnection(connect: { RPCClient(transport: transport) }, sleep: { _ in try await Task.sleep(for: .seconds(60)) })
        let server = Task {
            let sent = await transport.next()
            transport.push("{\"id\":\"\(sent.id ?? "")\",\"error\":{\"message\":\"unknown topic \\\"task.git\\\"\"}}")
        }
        defer {
            server.cancel()
            connection.stop()
        }
        connection.start()
        try await eventually("it gives up on it") { if case .waiting = connection.phase { true } else { false } }
        #expect(connection.problem == .daemonTooOld)
    }

    @Test func aLostAnswerIsNotCalledAFailure() async throws {
        let transport = FakeTransport()
        let client = RPCClient(transport: transport)
        await client.start()
        let call = Task { try await client.send("task.archive", NoParams()) }
        _ = await transport.next()
        transport.drop()
        await #expect { try await call.value } throws: { $0.localizedDescription.contains("before you try again") }
    }

    // MARK: - Chats

    private nonisolated static let chatReplies: @Sendable (FakeTransport.Sent) -> String? = { sent in
        switch sent.method {
        case "chat.list": #"[{"ID":10,"TaskID":1,"Title":"a"}]"#
        case "task.get": #"{"ID":1,"WorkspaceID":1,"Title":"t","Status":"idle"}"#
        case "run.list": #"[{"ID":"r1","TaskID":1,"ChatID":10,"Provider":"fake","Prompt":"first","Status":"done","StartedAt":"2026-12-24T00:00:00Z"}]"#
        case "chat.queueList": #"{"items":null}"#
        default: nil
        }
    }

    /// A page with a hole in it looks like the whole chat.
    @Test func anExportWithoutAnAnswerFails() async throws {
        let (client, _, server) = await served(Self.chatReplies)
        defer { server.cancel() }
        let chat = ChatModel()
        chat.open(taskID: 1)
        chat.connected(client)
        try await eventually("the turn shows, and why it could not be read") { chat.runs.first?.error != nil }
        let failure = await #expect(throws: AttachmentError.self) { _ = try await chat.exportHTML() }
        #expect(failure?.errorDescription?.contains("“first”") == true && failure?.errorDescription?.contains("nothing was exported") == true)
    }

    @Test func aRetryKeepsWhatThePromptNamed() throws {
        let decoder = JSONDecoder()
        let all = try decoder.decode([SmindKit.Attachment].self, from: Data("""
        [{"id":"1","kind":"image","name":"a.png"},{"id":"2","kind":"file_ref","path":"src/b.go"},
         {"id":"3","kind":"file_ref","path":"gone.go"},{"id":"4","kind":"issue","number":7,"title":"Bug","repo":"a/b"}]
        """.utf8))
        let chat = ChatModel()
        chat.name(all, with: "look at @src/b.go", in: .chat(5))
        #expect(chat.references(.chat(5)).map(\.id) == ["3", "4"], "one in the text needs no chip, and files with bytes are attached again")
        #expect(chat.references(.chat(6)).isEmpty)
        chat.drop(chat.references(.chat(5))[0], from: .chat(5))
        #expect(chat.references(.chat(5)).map(\.id) == ["4"])
        chat.forgetDaemon()
        #expect(chat.references(.chat(5)).isEmpty)
    }
}
