import Foundation
import Testing
@testable import SmindKit

struct AutomationTests {
    private func date(_ text: String) -> Date { Wire.parseDate(text)! }

    @Test func schedulesAreReadAsTheDaemonDoes() throws {
        let now = date("2026-12-24T11:58:30Z")
        func next(_ spec: String, _ count: Int = 1) throws -> [Date] { try Cron(spec).next(count, after: now) }
        #expect(try next("0 3 * * *", 2) == [date("2026-12-25T03:00:00Z"), date("2026-12-26T03:00:00Z")])
        #expect(try next("*/15 * * * *") == [date("2026-12-24T12:00:00Z")])
        #expect(try next("5/20 12 * * *", 3) == ["2026-12-24T12:05:00Z", "2026-12-24T12:25:00Z", "2026-12-24T12:45:00Z"].map(date))
        #expect(try next("@weekly") == [date("2026-12-27T00:00:00Z")] && next("0 0 * * 7") == next("0 0 * * SUN"))
        // Either of the two days is enough.
        #expect(try next("0 0 1 * fri", 3) == ["2026-12-25T00:00:00Z", "2027-01-01T00:00:00Z", "2027-01-08T00:00:00Z"].map(date))
        #expect(try next("0 0 29 feb *") == [date("2028-02-29T00:00:00Z")])
        #expect(try next("0 0 30 2 *").isEmpty)
        for bad in ["", "* * * *", "* * * * *", "0/4 * * * *", "60 * * * *", "0 5-3 * * *", "0 0 0 * *", "0 0 * 13 *", "a * * * *", "0,,5 * * * *", "0 * * * */0", "0,2 1 * * *", "0,58 0,23 * * *"] {
            #expect(throws: Cron.Mistake.self, "\(bad)") { try Cron(bad) }
        }
        // Midnight is no neighbour of the evening before when the days are apart.
        #expect(try next("0,58 0,23 * * mon").count == 1)
    }

    @Test func whatNoFormShowsComesBack() throws {
        let json = #"""
        {"id":7,"name":"n","enabled":true,"workspaceId":2,"signal":{"kind":"smind.event","eventKinds":["run.failed"]},"status":"paused","pausedReason":"x","budgetBlocked":false,"memoryEnabled":true,
         "template":{"profileId":1,"model":"m","mode":"default","autoAccept":true,"titleTemplate":"t","promptTemplate":"p","budgetUsd":2,"maxRunMinutes":5,"baseRef":"main","workflowId":9},
         "rails":{"maxRunsPerHour":2,"pauseAfterFailures":3,"memoryEnabled":true,"memoryMaxBytes":100,"pollMinutes":7}}
        """#
        let one = try Wire.decoder().decode(Automation.self, from: Data(json.utf8))
        #expect(one.state == .paused && one.definition.problem == nil)
        let back = try JSONDecoder().decode(JSONValue.self, from: JSONEncoder().encode(one.definition))
        let sent = try JSONDecoder().decode(JSONValue.self, from: Data(json.utf8))
        guard case .object(let back) = back, case .object(let sent) = sent else { Issue.record("no objects"); return }
        for key in ["name", "workspaceId", "signal", "template", "rails"] { #expect(back[key] == sent[key], "\(key)") }
    }

    @Test func aFollowUpNeedsNoProfile() {
        var one = FollowUp.definition(for: 1, in: 2, chat: 3, pr: 4)
        #expect(one.problem == nil)
        one.signal.prEvents = []
        #expect(one.problem != nil)
        var other = Automation.Definition()
        other.signal.cron = "0 3 * * *"
        (other.name, other.workspaceId, other.template.titleTemplate, other.template.promptTemplate) = ("n", 1, "t", "p")
        #expect(other.problem == "Choose a profile.")
        other.choose(signal: "github.workflow_run")
        #expect(other.signal.cron == nil && other.signal.branch == "develop" && other.problem == "Name the workflow.")
    }
}
