import Foundation
import Testing
@testable import SmindKit

struct TaskFamilyTests {
    @Test func newsOfChildrenIsTakenApart() {
        let update = ChildUpdate("""
        Updates from your tasks:

        - task #12 "a - task #1 b" run r-1: done
        <child-response task="12" untrusted="true">
        use &lt;b&gt; &amp;amp; go
        - task #99 not a line of its own
        </child-response>
        - task #13 "c" run r-2: error · rate_limited
        """)
        #expect(update.blocks == [
            .init(line: #"task #12 "a - task #1 b" run r-1: done"#, response: "use <b> &amp; go\n- task #99 not a line of its own"),
            .init(line: #"task #13 "c" run r-2: error · rate_limited"#),
        ])
        #expect(!update.blocks[0].isTrouble && update.blocks[1].isTrouble)
        #expect(ChildUpdate("hello").blocks.isEmpty)
    }

    private func relations(_ json: String) throws -> [Relation] { try Wire.decoder().decode([Relation].self, from: Data(json.utf8)) }

    @Test func whatWantsALookComesFirst() throws {
        let all = try relations("""
        [{"type":"same-issue","direction":"peer","taskId":2,"taskTitle":"b","issueNumber":7},
         {"type":"validates","direction":"incoming","taskId":3,"taskTitle":"","state":"pass"},
         {"type":"validates","direction":"incoming","taskId":4,"taskTitle":"d","state":"fail","commitSha":"abcdef0123"},
         {"type":"continues","direction":"outgoing","taskId":5,"taskTitle":"e","archived":true},
         {"type":"remote","direction":"peer","taskTitle":"f","hostAlias":"mini"},
         {"type":"brand-new","taskId":6,"taskTitle":"g"}]
        """)
        let groups = RelationGroup.all(all, issues: [9])
        #expect(groups.map(\.name) == ["Validations", "Same Issue", "Issues and PRs", "Remote", "Other", "Continues"])
        #expect(groups[0].active.map(\.title) == ["d", "Task 3"] && groups[0].summary == "1 fail · 1 pass" && groups[0].wantsALook)
        #expect(groups[0].active[0].label == "Validated by" && groups[0].active[0].commit == "abcdef0")
        #expect(groups[2].summary == "1" && groups[5].summary == "1 archived")
        #expect(groups[5].archived[0].opens == nil && groups[3].active[0].opens == nil && groups[1].active[0].opens == 2)
        #expect(groups[4].active[0].label == "Brand new")
    }

    @Test func aPullRequestOfSeveralTasksIsListedOnce() throws {
        let tasks = try Wire.decoder().decode([IssueTask].self, from: Data("""
        [{"ID":1,"Title":"a","Status":"done","validations":[{"id":5,"taskId":1,"commitSha":"abc","status":"pass"}],"prSummary":{"number":3,"repo":"O/r"}},
         {"ID":2,"Title":"b","Status":"created","ArchivedAt":"2026-12-24T00:00:00Z","prSummary":{"number":3,"repo":"o/R","title":"PR","url":"file:///etc"}},
         {"ID":3,"Title":"c","Status":"created","prSummary":{"number":1,"repo":"o/r","url":"https://x.test/1"}}]
        """.utf8))
        let work = IssueWork(tasks)
        #expect(work.pullRequests.map(\.number) == [1, 3] && work.pullRequests[1].title == "PR" && work.pullRequests[1].page == nil && work.pullRequests[0].page != nil)
        #expect(work.checks.map(\.task.id) == [1])
    }

    @Test func aValidationFallsBehindItsBranch() throws {
        let check = try Wire.decoder().decode(Validation.self, from: Data(#"{"id":1,"taskId":2,"commitSha":"abcdef0123","status":"pass","verdict":null}"#.utf8))
        #expect(!check.isBehind("abcdef0") && !check.isBehind("abcdef0123") && !check.isBehind(nil) && check.isBehind("1234567"))
    }

    @Test func aNodeSaysWhatStopsIt() throws {
        func node(_ more: String) throws -> TaskTree.Node {
            try Wire.decoder().decode(TaskTree.Node.self, from: Data(#"{"id":1,"title":"","depth":0,"counts":{"running":2,"failed":0,"done":1},"usage":{"own":{"runs":0},"subtree":{"runs":2,"inputTokens":1200,"outputTokens":null}}\#(more)}"#.utf8))
        }
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        let limited = try node(#","run":{"state":"error","failureKind":"rate_limited"}"#)
        #expect(limited.trouble(at: now) == "At its limit" && limited.name == "Task 1" && limited.counts.text == "2 running · 1 done")
        #expect(limited.usage.own.text == nil && limited.usage.subtree.text != nil)
        let since = now.addingTimeInterval(-1230).formatted(.iso8601)
        #expect(try node(#","stalled":true,"stalledSince":"\#(since)","run":{"state":"idle"}"#).trouble(at: now) == "No run for 20 min")
        #expect(try node(#","run":{"state":"done","disposition":"needs-continue"}"#).state == "Stopped at a limit")
    }

    @Test @MainActor func loadChunksLargeTreesWithinRunListCap() async throws {
        final class Recorded: @unchecked Sendable {
            let lock = NSLock()
            var chunkSizes: [Int] = []
        }
        let recorded = Recorded()
        let transport = FakeTransport()
        let client = RPCClient(transport: transport)
        let nodesJSON = (1...505).map { id in
            #"{"id":\#(id),"title":"t\#(id)","depth":\#(id == 1 ? 0 : 1),"run":{"state":"idle"},"counts":{},"usage":{"own":{},"subtree":{}}}"#
        }.joined(separator: ",")
        let server = Task {
            await transport.serve { sent in
                switch sent.method {
                case "task.tree":
                    return #"{"nodes":[\#(nodesJSON)]}"#
                case "run.list":
                    let ids = (sent.params?["taskIds"]?.arrayValue ?? []).compactMap { value -> Int64? in
                        if case .number(let n) = value { Int64(n) } else { nil }
                    }
                    recorded.lock.withLock { recorded.chunkSizes.append(ids.count) }
                    guard ids.count <= TaskFamily.runListChunk else { return nil }
                    let matching = [Int64(1), Int64(505)].filter(ids.contains).map { id in
                        #"{"ID":"r\#(id)","TaskID":\#(id),"ChatID":1,"Provider":"fake","Prompt":"hi","Status":"done","StartedAt":"2026-12-25T00:00:00Z"}"#
                    }.joined(separator: ",")
                    return "[\(matching)]"
                case "task.get", "tree.overview":
                    return "{}"
                case "validation.list":
                    return "[]"
                default:
                    return nil
                }
            }
        }
        defer {
            server.cancel()
            Task { await client.close() }
        }
        await client.start()
        let family = TaskFamily()
        family.connected(client)
        family.open(taskID: 1)
        let deadline = ContinuousClock.now + .seconds(20)
        while family.tree == nil && ContinuousClock.now < deadline {
            try await Task.sleep(for: .milliseconds(20))
        }
        #expect(family.tree?.nodes.count == 505)
        #expect(recorded.lock.withLock { recorded.chunkSizes } == [500, 5])
        #expect(family.runs[1]?.id == "r1" && family.runs[505]?.id == "r505")
    }
}
