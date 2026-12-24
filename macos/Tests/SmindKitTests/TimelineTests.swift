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

    private func call(_ json: String) throws -> ToolCall {
        guard case .tool(let call) = try timeline("[{\"type\":\"tool_call\",\"toolCallId\":\"1\",\(json)}]").items[0].kind else {
            throw CancellationError()
        }
        return call
    }

    @Test func aToolIsNamedByWhatItDoes() throws {
        let bash = try call(#""toolName":"Bash","title":"t","input":{"command":"make"},"heredocs":[{"index":0,"bytes":9}]"#)
        #expect(bash.intent == .command)
        #expect(bash.headline == "make")
        #expect(bash.heredocs.count == 1)
        #expect(try call(#""toolName":"mystery","input":{"file_path":"a.go"}"#).intent == .read)
        #expect(try call(#""toolName":"mystery","input":{"file_path":"a.go","content":""}"#).intent == .read)
        #expect(try call(#""toolName":"mystery","input":{"path":"a.go","new_string":"x"}"#).intent == .edit)
        let read = try call(#""toolName":"read","title":"Read a.go","input":{"path":"a.go","offset":10,"limit":5}"#)
        #expect(read.headline == "a.go:10-14")
        #expect(read.firstLine == 10)
        #expect(try call(#""toolName":"Read","input":{"file_path":"a"},"result":"     1→package a""#).firstLine == nil)
        #expect(try call(#""toolName":"Grep","input":{"pattern":"foo","path":"src"}"#).headline == "foo in src")
        #expect(try call(#""toolName":"think","title":"Pondering","input":[1]"#).headline == "Pondering")
        #expect(try call(#""toolName":"think""#).headline == "think")
    }

    @Test func anEditReadsAsADiffWhereverItsTextIs() throws {
        #expect(try call(#""toolName":"Edit","input":{"file_path":"a","old_string":"x\ny\n","new_string":"z"}"#).diff == "-x\n-y\n+z")
        #expect(try call(#""toolName":"MultiEdit","input":{"edits":[{"old_string":"a","new_string":"b"},{"old_string":"c","new_string":""}]}"#).diff == "-a\n+b\n-c")
        #expect(try call(#""toolName":"edit","result":[{"type":"content","content":{"type":"text","text":"ok"}},{"type":"diff","path":"a","oldText":null,"newText":"n"}]"#).diff == "+n")
        #expect(try call(#""toolName":"delete","input":{"path":"a"}"#).diff == nil)
    }

    @Test func outputIsTheTextAndNotItsWrapping() throws {
        #expect(try call(#""result":[{"type":"content","content":{"type":"text","text":"a"}},{"type":"text","text":"b"},"c"]"#).output == "a\nb\nc")
        #expect(try call(#""result":null"#).output == "")
        #expect(try call(#""toolName":"Grep","status":"success","result":"Found 12 files\na""#).hits == 12)
        #expect(try call(#""toolName":"Grep","status":"success","result":"No matches found""#).hits == 0)
        #expect(try call(#""toolName":"Glob","status":"success","result":"a\nb""#).hits == 2)
        #expect(try call(#""toolName":"Grep","status":"failure","result":"boom""#).hits == nil)
    }

    @Test func callsInARowFoldOnceTheTurnHasEnded() throws {
        func kinds(_ detail: ToolDetail, isRunning: Bool = false) throws -> [Int] {
            let calls = (1...5).map { #"{"type":"tool_call","toolCallId":"\#($0)"}"# }
            let t = try timeline("[\(calls[0...1].joined(separator: ",")),{\"type\":\"chunk\",\"text\":\"x\"},\(calls[2...4].joined(separator: ","))]")
            let groups = TimelineGroup.fold(t.items, detail, isRunning: isRunning)
            #expect(Set(groups.map(\.id)).count == groups.count)
            return groups.map { if case .tools(let items) = $0 { items.count } else { 1 } }
        }
        #expect(try kinds(.auto) == [1, 1, 1, 3])
        #expect(try kinds(.auto, isRunning: true) == [1, 1, 1, 1, 1, 1])
        #expect(try kinds(.overview, isRunning: true) == [2, 1, 3])
        #expect(try kinds(.detailed) == [1, 1, 1, 1, 1, 1])
    }

    @Test func aSteerIsOneRow() throws {
        let events = try JSONDecoder().decode([RunEvent].self, from: Data("""
        [{"type":"user_steer","text":"stop that","steerId":"a","steerState":"sent"},{"type":"chunk","text":"ok"},
         {"type":"user_steer","text":"stop that","steerId":"a","steerState":"echoed"},
         {"type":"user_steer","text":"later","steerId":"b","steerState":"sent"},
         {"type":"user_steer","text":"later","steerId":"b","steerState":"queued"}]
        """.utf8))
        #expect(Timeline(events: events).items.map(\.kind) == [
            .note("You steered: stop that"), .assistant("ok"), .note("Queued instead of steering: later"),
        ])
    }

    @Test func toolServersAndOptionsAreNotRows() throws {
        let log = #"""
        [{"type":"mcp_servers","mcpServers":[{"name":"files","transport":"stdio","status":"failed","reason":"command_not_found"}]},
         {"type":"raw","kind":"config_option_update","payload":{}},
         {"type":"mcp_servers","mcpServers":[{"name":"files","transport":"stdio","status":"active"},{"name":"web","transport":"sse","status":"dropped","reason":"new"}]}]
        """#
        let timeline = Timeline(events: try JSONDecoder().decode([RunEvent].self, from: Data(log.utf8)))
        #expect(timeline.items.isEmpty)
        #expect(timeline.optionsVersion == 1)
        #expect(timeline.toolServers.map(\.state) == ["Active", "Not active: no reason given"])
    }

    @Test func providerHostsAreRead() throws {
        let host = try Wire.decoder().decode(ProviderHost.self, from: Data(#"{"host":"api.example.com","provider":"Example","state":"degraded","since":"2026-01-02T03:04:05Z","lastErr":"timeout"}"#.utf8))
        #expect(host.name == "Example (api.example.com)" && !host.isFine && host.since != nil)
    }
}
