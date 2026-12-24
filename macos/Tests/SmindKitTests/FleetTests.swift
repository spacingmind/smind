import Foundation
import Testing
@testable import SmindKit

struct FleetTests {
    private func grant(_ ops: String, _ more: String = "") throws -> FleetHost.Grant {
        try Wire.decoder().decode(FleetHost.Grant.self, from: Data(#"{"ops":[\#(ops)],"workspacesRead":{"all":true},"workspacesWrite":[],"providers":[],"maxLiveAgents":2,"maxWallSeconds":7200,"maxCostUsd":5\#(more)}"#.utf8))
    }

    @Test func aGrantSaysWhatIsMissing() throws {
        var one = try grant(#""read","create""#)
        #expect(one.problem != nil)
        one.set(project: 3, true)
        #expect(one.problem == nil && one.summary == "Make tasks. At most 2 agents at once, 120 min per run, $5.00 in 24 hours")
        one.set(.project, true)
        #expect(one.problem != nil)
        one.projectRoots = ["code"]
        #expect(one.problem != nil)
        one.projectRoots = FleetHost.Grant.roots(" /a \n\n/b\n/a")
        #expect(one.problem == nil && one.projectRoots == ["/a", "/b"])
        one.set(.project, false)
        one.set(.create, false)
        #expect(one.projectRoots == nil && one.ops == ["read"] && one.summary.hasPrefix("It may only read"))
        // What this app does not show goes back as it came.
        let sent = try JSONDecoder().decode(JSONValue.self, from: JSONEncoder().encode(try grant(#""read""#, #","permissionMode":"default""#)))
        #expect(sent["workspacesRead"]?["all"] == .bool(true) && sent["permissionMode"]?.stringValue == "default")
    }

    @Test func labelsFollowTheDaemonsRules() {
        var labels = FleetLabels(["os": "linux", "gpu": "yes"])
        #expect(labels.problem == nil && !labels.isChanged && labels.rows.map(\.key) == ["gpu", "os"])
        labels.rows[0].value = "no"
        labels.rows.remove(at: 1)
        #expect(labels.change.set == ["gpu": "no"] && labels.change.remove == ["os"])
        for (key, value) in [("", "x"), ("Os", "x"), ("api-token", "x"), ("gpu", "x"), ("a", ""), ("a", "X Y")] {
            var bad = labels
            var row = FleetLabels.Row()
            (row.key, row.value) = (key, value)
            bad.rows.append(row)
            #expect(bad.problem != nil, "\(key)=\(value)")
        }
    }

    @Test func theCodeHasToBeTheSame() throws {
        let host = try Wire.decoder().decode(FleetHost.self, from: Data(#"{"hostId":"h","alias":"mac","label":"","state":"pending","labels":{},"pendingApproval":true,"link":"disabled","outboundEnabled":false,"inbound":{"enabled":false,"grant":{"ops":["read"],"workspacesRead":{"all":true},"workspacesWrite":[],"providers":[],"maxLiveAgents":0,"maxWallSeconds":0,"maxCostUsd":0}},"sas":"123456","createdAt":"2026-01-01T00:00:00Z"}"#.utf8))
        #expect(host.code == "123 456" && host.isCode("123 456") && !host.isCode("") && !host.isCode("123457") && host.linkTitle == "Waits for your yes")
        #expect(Fleet.problem(alias: "") == nil && Fleet.problem(alias: "a-1") == nil && Fleet.problem(alias: "1a") != nil)
    }
}
