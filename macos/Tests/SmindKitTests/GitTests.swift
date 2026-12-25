import Foundation
import Testing
@testable import SmindKit

struct GitTests {
    private func usage(_ id: Int, _ used: Double, resets: String = "2026-12-24T08:00:00Z", fetched: String = "2026-12-24T04:55:00Z") throws -> AccountUsage {
        try Wire.decoder().decode(AccountUsage.self, from: Data("""
        {"accountId":\(id),"key":"k","provider":"claude","displayName":"acc \(id)","stale":false,"report":{"status":"available",
         "fetchedAt":"\(fetched)","windows":[{"id":"5h","label":"5-hour","usedPct":\(used),"resetsAt":"\(resets)"},{"id":"w","label":"Weekly","usedPct":null}]}}
        """.utf8))
    }
    private let now = Wire.parseDate("2026-12-24T05:00:00Z")!

    @Test func aPlanWarnsOnlyWhenEveryAccountRunsOut() throws {
        func pick(_ usages: [AccountUsage], dismissed: Set<String> = []) -> QuotaNotice? {
            QuotaNotice.pick(usages, accountProvider: "claude", label: "Claude", dismissed: dismissed, now: now)
        }
        #expect(try pick([usage(1, 80)]) == nil)
        let notice = try #require(try pick([usage(1, 93.7)]))
        #expect(notice.text.hasPrefix("Claude: 5-hour window 93% used, resets "))
        #expect(try pick([usage(1, 93.7)], dismissed: [notice.key]) == nil)
        #expect(try pick([usage(1, 100), usage(2, 10)]) == nil)
        let both = try #require(try pick([usage(1, 100), usage(2, 100)]))
        #expect(both.isUsedUp && both.text.contains("used up"))
        #expect(try pick([usage(1, 99, fetched: "2026-12-24T04:00:00Z")]) == nil, "too old to rely on")
        #expect(try pick([usage(1, 99, resets: "2026-12-24T04:59:00Z")]) == nil, "already reset")
    }

    @Test func aPullRequestSaysWhatNeedsAttentionFirst() throws {
        func pr(_ more: String) throws -> PullRequest {
            try Wire.decoder().decode(PullRequest.self, from: Data(#"{"number":4,"url":"https://github.com/a/b/pull/4","title":"t","draft":false,"fetchedAt":"","stale":"",\#(more)}"#.utf8))
        }
        let failing = try pr(#""state":"open","mergeable":"conflicting","checks":{"state":"failure","passed":1,"failed":2,"pending":0,"total":3}"#)
        #expect(failing.headline == "2 failing" && failing.needsWork)
        #expect(try pr(#""state":"open","reviewDecision":"changes_requested""#).headline == "Changes requested")
        let merged = try pr(#""state":"merged","mergeable":"conflicting""#)
        #expect(merged.headline == nil && !merged.needsWork && merged.stateName == "Merged")
        var bad = merged
        bad.url = "file:///etc/passwd"
        #expect(bad.webURL == nil)
    }

    @Test func aBudgetIsReadAsTyped() {
        #expect(["5", "$5.50", " 0.99 ", "5,5"].map(Budget.amount) == [5, 5.5, 0.99, 5.5])
        #expect(["", "0", "-1", "1.234", "1e3", "abc", "1.2.3", "$"].allSatisfy { Budget.amount($0) == nil })
        var task = TaskItem(id: 1, workspaceID: 1, spaceID: nil, parentID: nil, title: "t", status: "")
        #expect(Budget(task) == nil)
        task.budgetUsd = 10
        task.budgetSpentUsd = 8.004
        #expect(Budget(task)?.isNear == true)
        task.budgetUnknownRuns = 2
        #expect(Budget(task)?.text == "$8.00+ / $10.00")
        task.budgetSpentUsd = 9.996
        #expect(Budget(task)?.text == "Over budget")
    }

    @Test func aRepositoryIsNamedInManyWays() {
        #expect(CloneSource.expanded("owner/repo.git") == "https://github.com/owner/repo.git")
        #expect(["https://x.y/a/b", "a/b/c", "a", "../b", "a/"].allSatisfy { CloneSource.expanded($0) == nil })
        #expect(["https://github.com/o/r.git", "git@host:o/r", "o/r", "ssh://git@h:22/o/r/"].map(CloneSource.folderName) == ["r", "r", "r", "r"])
        #expect(CloneSource.folderName("https://github.com") == "")
    }

    @Test func missingFolderErrorBecomesPlainSentence() {
        let raw = #"workspace path "/tmp/nope": stat /tmp/nope: no such file or directory"#
        #expect(ProjectAdder.openFolderError(raw) == "This folder does not exist on this Mac.")
        #expect(ProjectAdder.openFolderError(raw, host: "build-box") == "This folder does not exist on build-box.")
        #expect(ProjectAdder.openFolderError("path is not a directory") == "This path is a file, not a folder.")
        #expect(ProjectAdder.openFolderError("permission denied") == nil)
    }

    @MainActor @Test func openFolderTranslatesMissingPathRPCError() async {
        let transport = FakeTransport()
        let rpc = RPCClient(transport: transport)
        await rpc.start()
        defer { Task { await rpc.close() } }
        let adder = ProjectAdder()
        adder.connected(rpc)
        let pending = Task { try await adder.open("/tmp/nope") }
        let req = await transport.next()
        transport.push(#"{"id":"\#(req.id!)","error":{"message":"workspace path \"/tmp/nope\": stat /tmp/nope: no such file or directory"}}"#)
        do {
            _ = try await pending.value
            Issue.record("expected FolderError")
        } catch {
            #expect(error.localizedDescription == "This folder does not exist on this Mac.")
        }
    }
}
