import Foundation
import Testing
@testable import SmindKit

@MainActor
struct CompleterTests {
    private func query(_ text: String, _ caret: Int? = nil) -> String? {
        Token.active(in: text, caret: caret ?? text.utf16.count)?.query
    }

    @Test func findsTheWordThatAsksForAList() {
        #expect(query("/re") == "re")
        #expect(query("/re view") == nil)
        #expect(query("see /re") == nil)
        #expect(query("look at @src/a") == "src/a")
        #expect(query("@") == "")
        #expect(query("a@b.com") == nil)
        #expect(query("@one two") == nil)
        #expect(query("@one two", 4) == "one")
        #expect(query("hỏi 🐛 @tệp") == "tệp")
        #expect(query("", 0) == nil)
        #expect(query("abc", 9) == nil)
    }

    @Test func puttingAFileInKeepsTheRest() throws {
        let text = "🐛 @no then"
        let token = try #require(Token.active(in: text, caret: 6))
        let edit = try #require(token.replaced(in: text, with: Mention.token("notes.md") + " ", swallowsSpace: true))
        #expect(edit.text == "🐛 @notes.md then")
        #expect(edit.caret == 13)
    }

    @Test func onlyMentionsStillInTheTextCount() {
        let picked = ["a.go", "a.go", "b c.go", "gone.go"]
        #expect(Mention.paths(in: "@a.go.bak, @a.go, and @\"b c.go\"", picked: picked) == ["a.go", "b c.go"])
        #expect(Mention.paths(in: "x@a.go", picked: picked) == [])
    }

    @Test func filesByNameComeBeforeScatteredLetters() {
        let paths = ["src/file-explorer-pane.tsx", "e/d/i/t/o/r.go", "src/my-editor.tsx", "src/editor.tsx", "none"]
        #expect(Fuzzy.rank(paths, "editor", limit: 9) == ["src/editor.tsx", "src/my-editor.tsx", "e/d/i/t/o/r.go"])
        #expect(Fuzzy.rank(paths, "", limit: 2).count == 2)
    }

    @Test func commandsComeFromPluginsAndNeverSend() async throws {
        let transport = FakeTransport()
        let server = Task { await transport.serve { request in
            switch request.method {
            case "plugin.commands": #"[{"plugin":"b","name":"review","qualified":"b:review","rpc":"make"},{"plugin":"a","name":"review","qualified":"a:review","description":"Look","prompt":"Review this: "}]"#
            case "plugin.call": #"{"prompt":"From b"}"#
            default: "null"
            }
        } }
        defer { server.cancel() }
        let completer = Completer()
        let client = RPCClient(transport: transport)
        await client.start()
        completer.connected(client)
        completer.update(text: "/rev", caret: 4)
        for _ in 0..<200 where completer.rows.isEmpty { try await Task.sleep(for: .milliseconds(10)) }
        #expect(completer.rows.map(\.id) == ["/review", "/b:review"])
        #expect(await completer.pick() == .init(text: "Review this: ", caret: 13))
        completer.move(-1)
        #expect(completer.active == 1)
        #expect(await completer.pick() == .init(text: "From b", caret: 6))
        completer.dismiss()
        #expect(!completer.isOpen)
        completer.update(text: "/revi", caret: 5)
        #expect(!completer.isOpen)
        completer.update(text: "", caret: 0)
        completer.update(text: "/", caret: 1)
        #expect(completer.isOpen)
    }
}
