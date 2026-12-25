import Foundation
import Testing
@testable import SmindKit

struct SyntaxTests {
    private func marked(_ text: String, _ language: String) throws -> [String] {
        try #require(Syntax(language: language)).tokens(in: text).map { "\($0.kind) \((text as NSString).substring(with: $0.range))" }
    }

    @Test func manyLanguagesShareTheRules() throws {
        #expect(try marked("func a() { // no\n return \"x\\\"y\" + 1.5 }", "go") == [
            "keyword func", "function a", "comment // no", "keyword return", "string \"x\\\"y\"", "number 1.5",
        ])
        #expect(try marked("def f(x): # c\n  '''a\nb'''", "py") == ["keyword def", "function f", "comment # c", "string '''a\nb'''"])
        #expect(try marked("{\"a\": [\"b\", 1, true]}", "json") == ["property \"a\"", "string \"b\"", "number 1", "keyword true"])
        #expect(try marked("on: push # x\nurl: http://a#b", "yaml") == ["property on", "comment # x", "property url"])
        #expect(try marked("echo $# \"a\nb\"", "sh") == ["string \"a\nb\""])
        #expect(try marked("/* open", "swift") == ["comment /* open"], "code that is still arriving")
        #expect(try marked("\"tiếng việt 🙂\" let", "swift") == ["string \"tiếng việt 🙂\"", "keyword let"], "counted in UTF-16")
        #expect(try marked("<a href=\"x\">hi</a>", "html") == ["keyword <a", "property href", "string \"x\"", "keyword </a"])
        #expect(Syntax(language: "") == nil && Syntax(language: "brainfuck") == nil)
        #expect(["a/Makefile", "x.TSX", ".env.local", "README"].map(Syntax.language) == ["makefile", "tsx", "env", ""])
    }

    /// Ten times the text may take about ten times as long. How long that is depends on the machine.
    @Test func timeGrowsWithTheLengthOnly() throws {
        let syntax = try #require(Syntax(language: "swift"))
        func time(_ lines: Int) -> Duration {
            let text = String(repeating: "let value = call(\"text\", 42) // note\n", count: lines)
            return ContinuousClock().measure { #expect(syntax.tokens(in: text).count == lines * 5) }
        }
        #expect(time(20_000) < time(2_000) * 40)
    }

    private func run(_ fields: String) throws -> RunSummary {
        try Wire.decoder().decode(RunSummary.self, from: Data("""
        {"ID":"r","TaskID":1,"ChatID":1,"Provider":"p","Prompt":"x","StartedAt":"2026-12-24T00:00:00Z","FinishedAt":"2026-12-24T00:01:05Z",\(fields)}
        """.utf8))
    }

    @Test func aTurnSaysHowItEnded() throws {
        let now = try Date("2026-12-24T00:02:00Z", strategy: .iso8601)
        func outcome(_ fields: String) throws -> RunOutcome { RunOutcome(try run(fields), now: now) }
        #expect(try outcome(#""Status":"done","StopReason":"end_turn""#).sentence == nil)
        #expect(try outcome(#""Status":"stopped""#).sentence == "Stopped")
        #expect(try outcome(#""Status":"error""#) == outcome(#""Status":"error","FailureKind":"other""#))
        #expect(try outcome(#""Status":"error""#).sentence == "Failed after 1m 5s")
        let capped = try outcome(#""Status":"done","StopReason":"max_tokens","Disposition":"needs-continue""#)
        #expect(capped.sentence == "Stopped at the output limit · not finished" && capped.way == .goOn)
        let limited = try run(#""Status":"error","FailureKind":"rate_limited","FailureWindow":"5-hour","FailureResetAt":"2026-12-24T00:30:00Z""#)
        #expect(RunOutcome(limited, now: now).sentence?.hasPrefix("Rate limited (5-hour window) · resets ") == true)
        #expect(limited.waitText(now) != nil && limited.waitText(now.addingTimeInterval(3600)) == nil)
        let retrying = try outcome(#""Status":"error","FailureKind":"transient_429","FailureAction":{"kind":"auto_retry","attempt":2,"max":5}"#)
        #expect(retrying.sentence == "Provider busy · retrying (2 of 5)" && retrying.way == nil)
        #expect([0.4, 59, 120, 3600, 3725].map(RunOutcome.text) == ["<1s", "59s", "2m", "1h", "1h 2m"])
        #expect([950, 12_345, 1_234_567].map(RunOutcome.count) == ["950", "12.3k", "1.2M"])
    }

    @Test @MainActor func wordsAreFoundInWhatIsWrittenOut() throws {
        let entry = RunEntry(try run(#""Status":"done""#))
        entry.replace(Timeline(events: try JSONDecoder().decode([RunEvent].self, from: Data("""
        [{"type":"thinking","text":"tiếng"},{"type":"chunk","text":"Tiếng Việt, tieng viet"},{"type":"chunk","text":" x"}]
        """.utf8))))
        #expect(ChatFind("tieng", in: [entry]).hits == Array(repeating: .init(runID: "r", itemID: 1), count: 2))
        #expect(ChatFind("x", in: [entry]).hits.first?.itemID == nil)
        #expect(ChatFind("  ", in: [entry]).hits.isEmpty)
    }
}
