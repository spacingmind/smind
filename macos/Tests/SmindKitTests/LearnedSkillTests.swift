import Foundation
import Testing
@testable import SmindKit

struct LearnedSkillTests {
    @Test func aDifferenceKeepsTheOrder() {
        #expect(TextDiff.lines(from: "a\nb\nc\n", to: "a\nx\nc\nd\n") == " a\n-b\n+x\n c\n+d")
        #expect(TextDiff.lines(from: "", to: "a") == "+a")
        #expect(TextDiff.lines(from: "a", to: "a") == " a")
    }

    @Test func limitsOfASkillsText() {
        #expect(SkillText.problem(description: "ok", body: "one") == nil)
        #expect(SkillText.problem(description: " ", body: "one") != nil)
        #expect(SkillText.problem(description: "a\nb", body: "one") != nil)
        #expect(SkillText.problem(description: String(repeating: "a", count: 161), body: "one") != nil)
        #expect(SkillText.problem(description: nil, body: " \n") != nil)
        #expect(SkillText.problem(description: nil, body: String(repeating: "a\n\n", count: 25)) == nil)
        #expect(SkillText.problem(description: nil, body: String(repeating: "a\n", count: 26)) != nil)
    }

    @Test func aProbeSaysWhatItFound() throws {
        let probe = try Wire.decoder().decode(SkillProbe.self, from: Data(#"""
        {"id":1,"proposalId":2,"workspaceId":1,"quick":false,"status":"done","verdict":"hurt","verdictReason":"r","estUSD":0.36,"costUSD":0.45,"startedAt":"2026-01-01T00:00:00Z","elapsedMs":72000,
         "arms":[{"role":"A","status":"done","runId":"9","elapsedMs":10,"costUSD":0.1,"turns":1,"toolCalls":1,"failedToolCalls":0,"permissionDenials":0,"producedDiff":false,"diffBytes":0,"failureRecurred":null}],
         "contrast":{"loaded":true,"noiseFloor":true,"metrics":[{"key":"costUSD","a":0.002,"a2":null,"b":0.5,"deltaAB":0.498,"noise":null,"worse":true},{"key":"turns","a":3,"a2":3,"b":1,"deltaAB":-2,"noise":0,"worse":false}]}}
        """#.utf8))
        #expect(!probe.isRunning && probe.isHarmful && probe.result == "It made things worse")
        #expect(probe.spent == "$0.45, more than the $0.36 that was guessed" && SkillProbe.time(probe.elapsedMs) == "1 min 12 s")
        let metrics = try #require(probe.contrast?.metrics)
        #expect(metrics[0].text(metrics[0].a) == "$0.0020" && metrics[0].change == "+$0.50" && metrics[1].change == "−2")
    }
}
