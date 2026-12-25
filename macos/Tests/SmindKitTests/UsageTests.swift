import Foundation
import Testing
@testable import SmindKit

struct UsageTests {
    private static let now = Date(timeIntervalSince1970: 1_800_000_000)

    /// A window of ten hours that began `passed` hours before the numbers were read, an hour ago.
    private func pace(used: Double, passed: Double, more: String = "", stale: Bool = false) throws -> UsagePace? {
        let sampled = Self.now.addingTimeInterval(-3600), resets = sampled.addingTimeInterval((10 - passed) * 3600)
        let window = try JSONDecoder().decode(AccountUsage.Window.self, from: Data("""
        {"id":"w","label":"5h","usedPct":\(used),"durationSeconds":36000,"resetsAt":"\(resets.formatted(.iso8601))"\(more)}
        """.utf8))
        return UsagePace(window, fetchedAt: sampled.formatted(.iso8601), isStale: stale, now: Self.now)
    }

    @Test func aPaceIsCarriedToTheReset() throws {
        #expect(try pace(used: 20, passed: 5)?.verdict == .onTrack)
        #expect(try pace(used: 47, passed: 5)?.verdict == .tight)
        let gone = try #require(try pace(used: 80, passed: 5))
        #expect(gone.verdict == .runsOut && abs(gone.projected - 160) < 0.01)
        #expect(gone.runsOut == Self.now.addingTimeInterval(-3600 + 1.25 * 3600))
        #expect(try pace(used: 0, passed: 5)?.verdict == .onTrack)
    }

    @Test func noPaceIsMadeUp() throws {
        #expect(try pace(used: 20, passed: 0.5) == nil, "too early")
        #expect(try pace(used: 100, passed: 5) == nil, "it is there already")
        #expect(try pace(used: 98, passed: 5) == nil, "it would have run out by now")
        #expect(try pace(used: 20, passed: 5, stale: true) == nil)
        #expect(try pace(used: 20, passed: 9.5) == nil, "it has reset")
        #expect(try pace(used: 20, passed: 5, more: #","status":"rejected""#) == nil)
    }

    private func rows(_ json: String) throws -> [UsageRow] { try JSONDecoder().decode([UsageRow].self, from: Data(json.utf8)) }

    @Test func whatWasNotToldIsNotZero() throws {
        let all = try rows("""
        [{"scope":"runs","key":"1","count":2,"inputTokens":10,"outputTokens":0,"cacheReadTokens":0,"cacheWriteTokens":0,"reasoningTokens":0,"costUsd":1,"unreported":["outputTokens"]},
         {"scope":"runs","key":"2","count":1,"inputTokens":5,"outputTokens":0,"cacheReadTokens":0,"cacheWriteTokens":0,"reasoningTokens":0,"unreported":["outputTokens","inputTokens"]},
         {"scope":"runs","key":"3","count":1,"inputTokens":7,"outputTokens":3,"cacheReadTokens":0,"cacheWriteTokens":0,"reasoningTokens":0,"costUsd":4}]
        """)
        #expect(all[0][.outputTokens] == nil && all[2][.outputTokens] == 3)
        let sum = try #require(UsageRow.sum(all, .inputTokens))
        #expect(sum.value == 17 && sum.isPartial)
        let spaces = UsageRow.merge(all) { $0.key == "3" ? "b" : "a" }
        #expect(spaces.map(\.key) == ["b", "a"] && spaces[1].count == 3 && spaces[1][.outputTokens] == nil && spaces[1].costUsd == 1)
    }

    @Test func aDayIsWhatTheCalendarSays() throws {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = try #require(TimeZone(identifier: "Europe/Berlin"))
        // Clocks went back on 25 October 2026.
        let now = try #require(calendar.date(from: DateComponents(year: 2026, month: 10, day: 27, hour: 3)))
        let days = UsageDay.last(7, now: now, calendar)
        #expect(days.count == 7 && days.allSatisfy { calendar.component(.hour, from: $0) == 0 })
        #expect(zip(days, days.dropFirst()).map { $1.timeIntervalSince($0) / 3600 } == [24, 24, 24, 24, 25, 24])
    }

    @MainActor @Test func thePinsStartFromWhatTheDaemonMarks() throws {
        let usage = UsageModel()
        let row = #"{"accountId":1,"provider":"claude","displayName":"me","report":{"status":"available","windows":[{"id":"5h","label":"5h","usedPct":3,"summary":true},{"id":"wk","label":"week","remainingPct":40}],"balances":[{"label":"c","remaining":3,"unit":"usd"},{"label":7}]}}"#
        let sent = DaemonNotification(topic: "account.usage", seq: 1, raw: Data(#"{"event":{"payload":{"usage":\#(row)}}}"#.utf8))
        usage.handle(sent)
        let account = try #require(usage.accounts.first), windows = try #require(account.report?.windows)
        #expect(usage.pinned.map(\.window.id) == ["5h"] && windows[1].used == 60)
        #expect(account.report?.balances?.compactMap(\.value?.text) == [3.formatted(.currency(code: "USD")) + " left"], "a strange one is left out, not the account")
        usage.togglePin(windows[1], of: account)
        #expect(Set(usage.pinned.map(\.window.id)) == ["5h", "wk"])
        usage.togglePin(windows[0], of: account)
        usage.togglePin(windows[1], of: account)
        #expect(usage.pinned.isEmpty && usage.pins == [])
    }

    @Test func planRowExplainsWhenThereAreNoNumbers() throws {
        func decode(_ json: String) throws -> AccountUsage {
            try JSONDecoder().decode(AccountUsage.self, from: Data(json.utf8))
        }
        let unchecked = try decode(#"{"accountId":1,"provider":"claude"}"#)
        #expect(unchecked.problem == nil)
        #expect(unchecked.emptyNote?.contains("Not checked yet") == true)

        let checking = try decode(#"{"accountId":2,"provider":"claude","inFlight":true}"#)
        #expect(checking.emptyNote?.contains("Checking") == true)

        let blocked = try decode(#"{"accountId":3,"provider":"claude","refreshBlocked":"rejected"}"#)
        #expect(blocked.emptyNote == "Sign in again first")

        let emptyAvailable = try decode(#"{"accountId":4,"provider":"claude","report":{"status":"available"}}"#)
        #expect(emptyAvailable.problem == nil)
        #expect(emptyAvailable.emptyNote?.contains("No usage limits") == true)

        let unknownProblem = try decode(#"{"accountId":5,"provider":"claude","report":{"status":"unavailable","problem":{"kind":"other"}}}"#)
        #expect(unknownProblem.problem != nil)
    }
}
