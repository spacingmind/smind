import Foundation
import Testing
@testable import SmindKit

struct InboxTests {
    @MainActor
    @Test(.timeLimit(.minutes(1)), arguments: ["permission.pending", "permission.resolved", "question.pending", "question.resolved", "run.status"])
    func liveRequestEventsRefreshWithoutInboxChanged(_ topic: String) async throws {
        let transport = FakeTransport()
        let client = RPCClient(transport: transport)
        await client.start()
        let inbox = Inbox()
        final class Replies: @unchecked Sendable {
            let lock = NSLock()
            var first = true
            func rows() -> String {
                lock.withLock {
                    defer { first = false }
                    return first ? #"[{"key":"permission:1","kind":"permission","title":"t","summary":"s","createdAt":"2026-12-24T00:00:00Z","state":"new","attention":"high","links":{}}]"# : "[]"
                }
            }
        }
        let replies = Replies()
        let server = Task { await transport.serve { _ in "{\"items\":\(replies.rows())}" } }
        defer { server.cancel(); inbox.disconnected(); transport.close() }
        func until(_ condition: () -> Bool) async throws {
            let deadline = ContinuousClock.now + .seconds(20)
            while !condition(), ContinuousClock.now < deadline { try await Task.sleep(for: .milliseconds(10)) }
            #expect(condition())
        }
        inbox.connected(client)
        try await until { inbox.hasLoaded }
        #expect(inbox.items.count == 1)
        // A coalesced inbox fingerprint can miss an entire short-lived request.
        inbox.handle(DaemonNotification(topic: topic, seq: 1, raw: Data("{}".utf8)))
        try await until { inbox.items.isEmpty }
    }

    private func item(_ kind: String, _ more: String = "") throws -> InboxItem {
        try Wire.decoder().decode(InboxItem.self, from: Data("""
        {"key":"\(kind):1","kind":"\(kind)","title":"t","summary":"s","createdAt":"2026-12-24T00:00:00Z","state":"new","attention":"high","taskId":4,"links":{}\(more)}
        """.utf8))
    }

    @Test func everyKindHasAPlaceAlsoOneFromANewerDaemon() throws {
        let items = try ["brand_new", "pr", "permission", "goal_decision", "merge_ready"].map { try item($0) }
        #expect(InboxGroup.all(items).map(\.name) == ["Needs you now", "Goal decisions", "Pull requests", "Other"])
        #expect(items[0].label == "Notice" && items[0].taskID == 4 && !items[0].isAnswered && items[3].isAnswered)
    }

    @Test func aSeenRequestStaysOnTheBadgeUntilItIsAnswered() throws {
        var items = try ["permission", "question", "pr"].map { try item($0) }
        #expect(items.map(\.isOpen) == [true, true, true])
        for index in items.indices { items[index].state = "seen" }
        #expect(items.map(\.isOpen) == [true, true, false])
        for index in items.indices { items[index].state = "snoozed" }
        #expect(items.map(\.isOpen) == [false, false, false])
    }

    @Test func aDecisionShowsItsQuestion() throws {
        let decision = try item("goal_decision", #","subKind":"budget","question":"More money?","options":[{"id":"yes","label":"Yes"}],"budgetUsd":5"#)
        #expect(decision.text == "More money?" && decision.label == "Budget" && decision.options?.first?.id == "yes")
        // #1743 F-12: not "US$5,00" on a Mac set to a region that writes the comma.
        #expect(decision.proposedBudget == "Proposed budget: $5.00")
        #expect(try item("goal_decision", #","subKind":"stall","budgetUsd":5"#).proposedBudget == nil)
    }
}
