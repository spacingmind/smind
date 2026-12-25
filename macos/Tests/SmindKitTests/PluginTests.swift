import Foundation
import Testing
@testable import SmindKit

@MainActor
struct PluginTests {
    private func node(_ json: String) throws -> PluginNode? {
        PluginNode.parse(try Wire.decoder().decode(JSONValue.self, from: Data(#"{"ui":1,"root":\#(json)}"#.utf8)))
    }
    private func consent(_ more: String = "", version: String = "1") throws -> PluginConsent {
        try Wire.decoder().decode(PluginConsent.self, from: Data(#"{"id":"a","name":"A","version":"\#(version)","source":"/a","sourceKind":"dir","hash":"h","dataOnly":false,"fingerprint":"f"\#(more)}"#.utf8))
    }

    @Test func aPanelIsReadOrSaysThatItCannotBe() throws {
        #expect(PluginNode.parse(.object(["ui": .number(2), "root": .object([:])])) == nil)
        #expect(PluginNode.parse(nil) == nil)
        #expect(try node(#"{"type":"video"}"#) == .unknown)
        #expect(try node(#"{"type":"stack","children":[{"type":"text","text":"a","tone":"danger"},3],"gap":"sm"}"#) == .stack([.text("a", isSmall: false, tone: .danger), .unknown], isRow: false, wraps: false, gap: 6))
        #expect(try node(#"{"type":"progress","value":7}"#) == .progress(1, label: "", tone: nil))
        #expect(try node(#"{"type":"table","columns":[{"key":"n","label":"N","align":"end"},{"key":"ok","label":"OK"}],"rows":[{"n":120,"ok":true},{"n":1.5,"ok":null}]}"#)
            == .table([.init(key: "n", label: "N", isAtEnd: true), .init(key: "ok", label: "OK", isAtEnd: false)], rows: [["120", "Yes"], ["1.5", ""]]))
        var deep = #"{"type":"text","text":"x"}"#
        for _ in 0..<20 { deep = #"{"type":"stack","children":[\#(deep)]}"# }
        #expect("\(try #require(try node(deep)))".contains("unknown"))
    }

    @Test func aClickOnlyDoesWhatIsKnown() throws {
        func action(_ json: String) throws -> PluginAction? { PluginAction(try Wire.decoder().decode(JSONValue.self, from: Data(json.utf8))) }
        #expect(try action(#"{"kind":"rpc","rpc":"r","params":{"a":1}}"#) == .call("r", params: ["a": .number(1)]))
        #expect(try action(#"{"kind":"openUrl","url":"https://example.com/a"}"#) == .web(URL(string: "https://example.com/a")!))
        for bad in [#"{"kind":"openUrl","url":"javascript:alert(1)"}"#, #"{"kind":"openUrl","url":"https://me:pw@example.com"}"#, #"{"kind":"openUrl","url":"file:///etc/passwd"}"#, #"{"kind":"shell","run":"x"}"#, #"{"kind":"rpc"}"#] {
            #expect(try action(bad) == nil)
        }
    }

    @Test func aFormWaitsForWhatItNeeds() throws {
        let shown = try node(#"{"type":"form","id":"f","fields":[{"name":"t","type":"text","label":"T","required":true},{"name":"on","type":"toggle","label":"On","required":true},{"name":"s","type":"select","label":"S","options":[{"value":"a","label":"A"}],"default":"a"}],"submit":{"label":"Go","action":{"kind":"rpc","rpc":"r"}}}"#)
        guard case .form(let form)? = shown else { return #expect(Bool(false)) }
        var values = form.start
        #expect(values == ["t": .string(""), "on": .bool(false), "s": .string("a")] && form.isBlocked(values))
        values["t"] = .string("x")
        #expect(!form.isBlocked(values) && form.submit == "Go")
    }

    @Test func anUpdateSaysWhatChanges() throws {
        let old = try consent(#","process":["a"],"capabilities":["tasks.read"],"skills":["s"]"#)
        let new = try consent(#","process":["b"],"capabilities":["tasks.read","tasks.write"],"mcpServers":[{"name":"m","transport":"stdio","command":["x","y"],"env":{"K":"v"}}]"#, version: "2")
        #expect(old.changes(to: new) == [
            .init(kind: .changed, what: "Version", text: "1 → 2"), .init(kind: .changed, what: "Program", text: "a → b"), .init(kind: .added, what: "May", text: "tasks.write"),
            .init(kind: .added, what: "Tool server", text: "m: stdio x y"), .init(kind: .removed, what: "Skill", text: "s"),
        ])
        #expect(old.changes(to: old).isEmpty)
        #expect(new.rows.first { $0.title == "Tool servers" }?.lines == ["m: stdio x y, with K"])
        // A value may be a secret.
        #expect(!new.rows.contains { $0.lines.contains { $0.contains("v\"") } })
    }

    @Test func toolServerConsentShowsHeaderNamesAndLazyWithoutValues() throws {
        let withHeaders = try consent(#","mcpServers":[{"name":"api","transport":"http","url":"https://example.com/mcp","headers":{"X-Team":"eng","Authorization":"Bearer top-secret"},"lazy":true}]"#)
        let lines = withHeaders.rows.first { $0.title == "Tool servers" }?.lines ?? []
        #expect(lines == ["api: http https://example.com/mcp, headers Authorization, X-Team, lazy"])
        #expect(!lines.contains { $0.contains("top-secret") || $0.contains("eng") })
    }

    @Test func placesOfPanels() {
        #expect(PluginPanelID("a/b") == PluginPanelID(plugin: "a", panel: "b") && PluginPanelID("a/b")?.text == "a/b" && PluginPanelID("a") == nil)
    }
}
