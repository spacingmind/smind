import Foundation
import Testing
@testable import SmindKit

struct WireTests {
    @Test(arguments: [
        ("2026-12-23T09:51:28.030830792Z", 1_798_019_488.030830792),
        ("2026-12-23T09:51:28Z", 1_798_019_488),
        ("2026-12-23T16:51:28.5+07:00", 1_798_019_488.5),
    ])
    func readsGoDates(text: String, seconds: Double) throws {
        let date = try #require(Wire.parseDate(text))
        #expect(abs(date.timeIntervalSince1970 - seconds) < 0.001)
    }

    @Test func refusesOtherText() {
        #expect(Wire.parseDate("yesterday") == nil)
        #expect(Wire.parseDate("2026-12-23T09:51:28.Z") == nil)
    }

    @Test func readsAStoreRow() throws {
        let row = #"{"ID":1,"WorkspaceID":1,"SpaceID":null,"ParentTaskID":3,"Title":"T","Status":"created","WorktreePath":"/w","Branch":null,"ArchivedAt":null,"Extra":{}}"#
        let task = try Wire.decoder().decode(TaskItem.self, from: Data(row.utf8))
        #expect(task.parentID == 3)
        #expect(task.spaceID == nil)
        #expect(task.worktreePath == "/w")
    }

    @Test func jsonValueKeepsIntegersWhole() {
        let value = JSONValue.object(["n": .number(3), "ok": .bool(true)])
        #expect(value.displayText.contains("3"))
        #expect(!value.displayText.contains("3.0"))
        #expect(JSONValue.string("plain").displayText == "plain")
    }

    @Test(arguments: [
        ("4650", "127.0.0.1:4650"), ("127.0.0.1", "127.0.0.1:4648"), ("localhost:9", "localhost:9"),
        ("http://127.0.0.1:4648/", "127.0.0.1:4648"), ("[::1]:5000", "[::1]:5000"),
    ])
    func acceptsThisMachine(text: String, label: String) {
        #expect(Endpoint(text: text)?.label == label)
    }

    /// The token goes to whatever this accepts, so every other host is refused.
    @Test(arguments: [
        "192.168.1.5:4648", "example.com", "127.0.0.1.example.com", "http://127.0.0.1@example.com", "https://localhost",
        "user@localhost", "0", "70000", "localhost:70000", "",
    ])
    func refusesOtherMachines(text: String) {
        #expect(Endpoint(text: text) == nil)
    }

    /// #1743 F-13: no method name and no code in front of what the user reads.
    @Test func anErrorTextHasNoMethodNameInFrontOfIt() {
        #expect(RPCError(message: #"plugin.install: bad_source: "/x" is not a directory"#, code: "bad_source").errorDescription == #""/x" is not a directory"#)
        #expect(RPCError(message: "plugin.view: plugin a panel b: view_invalid at $.root", code: "view_invalid").errorDescription == "plugin a panel b: view_invalid at $.root")
        #expect(RPCError(message: "task.create: not_found: no such task", code: "not_found").errorDescription == "no such task")
        #expect(RPCError(message: "plugin.call: api_key: missing", code: "invalid").errorDescription == "api_key: missing")
        for text in ["Could not reach github.com: timeout", "no such file", "see 1.5: later", "plugin.x:", "version 1.2: bad"] {
            #expect(RPCError(message: text).errorDescription == text, "\(text)")
        }
    }
}
