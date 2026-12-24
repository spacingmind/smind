import Foundation
import Testing
@testable import SmindKit

struct ToolServerTests {
    @Test func aStoredValueStaysOnlyUnderItsOwnName() throws {
        let server = try Wire.decoder().decode(ToolServer.self, from: Data(#"{"id":3,"name":"web","transport":"http","url":"https://x","headers":{"Auth":"[redacted]"},"enabled":true}"#.utf8))
        var draft = ToolServerDraft(server)
        #expect(draft.problem == nil && draft.params.headers == ["Auth": "[redacted]"])
        draft.headers[0].name = "Other"
        #expect(draft.problem == "Other needs a value.")
        draft.headers[0].value = "v"
        #expect(draft.problem == nil && draft.params.headers == ["Other": "v"])
        draft.headers.append(.init(name: "Other", value: "w"))
        #expect(draft.problem != nil)
        // The other kind does not carry them along.
        draft.transport = "stdio"
        draft.command = "run"
        #expect(draft.problem == nil && draft.params.headers.isEmpty && draft.params.url.isEmpty)
    }

    @Test func namesAndHostsAreChecked() {
        var draft = ToolServerDraft()
        draft.command = "x"
        for name in ["", "a b", "é", "a/b"] {
            draft.name = name
            #expect(draft.problem != nil)
        }
        draft.name = "a-B_9"
        #expect(draft.problem == nil)
        #expect(GitHubAccess.isHost("github.example.com:8443") && !GitHubAccess.isHost("https://github.com") && !GitHubAccess.isHost("a b"))
    }
}
