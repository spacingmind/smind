import Foundation
import Testing
@testable import SmindKit

struct TimelineTests {
    private func timeline(_ json: String) throws -> Timeline {
        Timeline(events: try JSONDecoder().decode([RunEvent].self, from: Data(json.utf8)))
    }

    @Test func textOfOneRoleBecomesOneRow() throws {
        let t = try timeline(#"[{"type":"thinking","text":"hm"},{"type":"chunk","text":"a"},{"type":"chunk","text":"b"},{"type":"chunk","text":""},{"type":"user_message","text":"u"},{"type":"chunk","text":"c"}]"#)
        #expect(t.items.map(\.kind) == [.thinking("hm"), .assistant("ab"), .user("u"), .assistant("c")])
        #expect(t.items.map(\.id) == [0, 1, 2, 3])
    }

    @Test func toolUpdateKeepsWhatItDoesNotMention() throws {
        let t = try timeline(#"[{"type":"tool_call","toolCallId":"1","toolName":"Bash","title":"ls","status":"running","input":{"command":"ls"}},{"type":"chunk","text":"x"},{"type":"tool_call","toolCallId":"1","status":"success","result":"a.txt"}]"#)
        #expect(t.items.count == 2)
        guard case .tool(let call) = t.items[0].kind else { Issue.record("not a tool row"); return }
        #expect(call.headline == "ls")
        #expect(call.status == "success")
        #expect(call.input?["command"]?.stringValue == "ls")
        #expect(call.result?.stringValue == "a.txt")
    }

    @Test func planUpdatesWhereItFirstAppeared() throws {
        let t = try timeline(#"[{"type":"raw","kind":"plan","payload":{"entries":[{"content":"one","status":"pending"},{"content":""}]}},{"type":"chunk","text":"x"},{"type":"raw","kind":"plan","payload":{"entries":[{"content":"one","status":"completed"}]}}]"#)
        #expect(t.items.map(\.kind) == [.plan([PlanEntry(text: "one", status: "completed")]), .assistant("x")])
    }

    @Test func permissionWaitsThenLeavesATrace() throws {
        let ask = #"{"type":"permission_request","requestId":"p","summary":"Run rm","options":[{"id":"y","label":"Allow","kind":"allow_once"},{"id":"n","label":"Deny","kind":"reject_once"}]}"#
        let open = try timeline("[\(ask)]")
        #expect(open.items.isEmpty)
        #expect(open.pendingPermissions.first?.summary == "Run rm")
        #expect(open.pendingPermissions.first?.options.map(\.allows) == [true, false])
        let denied = try timeline(#"[\#(ask),{"type":"permission_resolved","requestId":"p","optionId":"n","reason":"human"}]"#)
        #expect(denied.pendingPermissions.isEmpty)
        #expect(denied.items.map(\.kind) == [.note("You denied: Deny")])
        let auto = try timeline(#"[\#(ask),{"type":"permission_resolved","requestId":"p","optionId":"y","reason":"auto_accept"}]"#)
        #expect(auto.items.map(\.kind) == [.note("Allowed automatically")])
    }

    @Test func aFinishedRunWaitsForNothing() throws {
        var t = try timeline(#"[{"type":"permission_request","requestId":"p"},{"type":"question_request","requestId":"q"}]"#)
        #expect(!t.pendingPermissions.isEmpty && !t.pendingQuestions.isEmpty)
        t.finish()
        #expect(t.pendingPermissions.isEmpty && t.pendingQuestions.isEmpty)
    }

    @Test func unknownEventsAreHarmless() throws {
        let t = try timeline(#"[{"type":"from_the_future","x":1},{"type":"usage","usage":{}},{"type":"done"},{},{"type":"tool_call"},{"type":"raw","kind":"usage_update"},{"type":"raw","kind":"new_thing"}]"#)
        #expect(t.items.map(\.kind) == [.note("Update from the agent: new_thing")])
    }

    @Test func aPermissionKeepsItsDetail() throws {
        let t = try timeline(#"[{"type":"permission_request","requestId":"p","summary":"Write","options":[{"id":"a","label":"Always","kind":"allow_always"},{"id":"o","label":"Once","kind":"allow_once"},{"id":"n","label":"No","kind":"reject_once"}],"detail":{"kind":"write","path":"a.txt","newLines":7,"newBytes":205,"existingLines":240,"existingBytes":3174,"largeShrink":true,"gitRule":{"id":"x","class":"commit","label":"Commit","command":"git commit","perCall":true}}}]"#)
        let request = try #require(t.pendingPermissions.first)
        #expect(request.detail?.size == "240 → 7 lines · 3.1 KB → 0.2 KB")
        #expect(request.offered.map(\.id) == ["o", "n"], "a git rule offers nothing lasting")
        #expect(request.recommended?.id == "o")
    }

    @Test func anUnreadableDetailOrQuestionStillAsks() throws {
        let t = try timeline(#"[{"type":"permission_request","requestId":"p","summary":"Do it","options":[],"detail":{"kind":3}},{"type":"question_request","requestId":"q","question":{"questions":"?"}}]"#)
        #expect(t.pendingPermissions.first?.summary == "Do it")
        #expect(t.pendingQuestions.first?.request.questions == [])
        #expect(QuestionForm(try #require(t.pendingQuestions.first?.request)).answers == nil)
    }

    @Test func aQuestionFormNeedsEveryAnswer() throws {
        let t = try timeline(#"[{"type":"question_request","requestId":"q","question":{"source":"s","questions":[{"id":"1","text":"Where?","kind":"single","options":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"allowOther":true},{"id":"2","text":"Which?","kind":"multi","options":[{"id":"c","label":"C"},{"id":"d","label":"D"}]}]}},{"type":"question_resolved","requestId":"q","reason":"timeout"}]"#)
        #expect(t.pendingQuestions.isEmpty)
        #expect(t.items.map(\.kind) == [.note("Where?: no answer in time")])

        let request = try JSONDecoder().decode(QuestionRequest.self, from: Data(#"{"questions":[{"id":"1","text":"Where?","kind":"single","options":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"allowOther":true},{"id":"2","text":"Which?","kind":"multi","options":[{"id":"c","label":"C"},{"id":"d","label":"D"}]}]}"#.utf8))
        var form = QuestionForm(request)
        let (one, many) = (form.questions[0], form.questions[1])
        form.toggle("a", in: one)
        form.toggle("b", in: one)
        #expect(form.answers == nil)
        form.toggle("c", in: many)
        form.toggle("d", in: many)
        form.toggle("c", in: many)
        #expect(form.answers == [.init(questionId: "1", optionIds: ["b"]), .init(questionId: "2", optionIds: ["d"])])
        form.setText(" elsewhere ", in: one)
        #expect(form.answers?.first == .init(questionId: "1", text: "elsewhere"), "typing replaces the pick")
        form.toggle("a", in: one)
        #expect(form.text(in: "1") == "", "and picking replaces the text")
    }
}
