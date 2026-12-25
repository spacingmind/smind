import Foundation
import Testing
@testable import SmindKit

@MainActor
@Suite(.timeLimit(.minutes(1)))
struct NoticeTests {
    @MainActor private final class Desk {
        var settings: NoticeSettings = { var s = NoticeSettings(); s.isOn = true; return s }()
        var focus = Notices.Focus()
        var waiting: Set<String> = ["a", "b", "c"]
        var shown: [Banner] = []
        lazy var notices: Notices = {
            let notices = Notices { self.settings }
            notices.focus = { self.focus }
            notices.isWaiting = { self.waiting.contains($0) }
            notices.show = { self.shown.append($0) }
            return notices
        }()
    }

    private func notice(_ run: String, task: Int64 = 1, _ kind: Notice.Kind = .permission) -> Notice {
        Notice(kind: kind, runID: run, taskID: task, chatID: 7)
    }

    @Test func nothingShowsBeforeTheUserAgreed() {
        let desk = Desk()
        desk.settings = NoticeSettings()
        desk.notices.add(notice("a"))
        desk.settings.isOn = false
        desk.notices.add(notice("b"))
        #expect(desk.shown.isEmpty)
        desk.settings.isOn = true
        desk.settings.questions = false
        desk.notices.add(notice("a", .question))
        #expect(desk.shown.isEmpty)
        desk.notices.add(notice("b", .failure))
        #expect(desk.shown.map(\.title) == ["sMind: run failed"])
    }

    @Test func whatIsOnScreenWaitsUntilTheUserLeaves() {
        let desk = Desk(), start = ContinuousClock.now
        desk.focus = .init(tasks: [1])
        desk.notices.add(notice("a"), now: start)
        desk.notices.add(notice("b"), now: start)
        desk.notices.add(notice("c", .failure), now: start)
        desk.notices.tick(start + .seconds(40))
        #expect(desk.shown.isEmpty)
        desk.waiting = ["b"]
        desk.focus = .init()
        desk.notices.tick(start + .seconds(41))
        #expect(desk.shown.map(\.notice.runID) == ["b"], "one was answered, and a failure was seen")
        desk.notices.tick(start + .seconds(50))
        #expect(desk.shown.count == 1)
    }

    @Test func typingHoldsABannerBackForAWhile() {
        let desk = Desk(), start = ContinuousClock.now
        desk.focus = .init(tasks: [2], isTyping: true)
        desk.notices.add(notice("a"), now: start)
        desk.notices.tick(start + .seconds(29))
        #expect(desk.shown.isEmpty)
        desk.notices.tick(start + .seconds(30))
        #expect(desk.shown.count == 1)
    }

    @Test func severalAtOnceShareABanner() {
        let desk = Desk(), start = ContinuousClock.now
        desk.notices.add(notice("a"), now: start)
        desk.notices.add(notice("b", task: 2), now: start + .seconds(1))
        desk.notices.add(notice("c", task: 3), now: start + .seconds(2))
        #expect(desk.shown.count == 1)
        desk.notices.tick(start + .seconds(3))
        #expect(desk.shown.map(\.title) == ["sMind: permission needed", "sMind: 2 things need you"])
        #expect(desk.shown.last?.notice.taskID == 3)
    }

    @Test func aRequestIsNewsOnceAndTheListKeepsUp() async throws {
        func snapshot(_ waiting: [String]) -> SidebarModel.Snapshot {
            .init(sections: [], tasks: [], running: waiting.map {
                RunSummary(id: $0, taskID: 1, chatID: 7, provider: "x", prompt: "", status: .running, startedAt: .now, pendingPermission: true)
            })
        }
        func event(_ topic: String, _ run: String, _ request: String) -> DaemonNotification {
            DaemonNotification(topic: topic, seq: 1, raw: Data(#"{"event":{"payload":{"runId":"\#(run)","taskId":1,"chatId":7,"requestId":"\#(request)"}}}"#.utf8))
        }
        let sidebar = SidebarModel()
        var news: [SidebarModel.News] = []
        sidebar.onNews = { news.append($0) }
        sidebar.apply(snapshot(["old"]))
        #expect(news.isEmpty, "what the app finds when it opens is no news")
        #expect(sidebar.waiting.map(\.id) == ["old"])

        sidebar.handle(event("permission.pending", "a", "1"))
        sidebar.handle(event("permission.pending", "a", "2"))
        #expect(news.count == 1 && sidebar.waiting.map(\.id) == ["old", "a"])
        sidebar.handle(event("permission.resolved", "a", "1"))
        #expect(sidebar.waiting.count == 2, "the turn has another request open")
        sidebar.handle(event("permission.resolved", "a", "2"))
        #expect(sidebar.waiting.map(\.id) == ["old"])

        // As after a time without a connection.
        sidebar.apply(snapshot(["old", "b"]))
        #expect(news.count == 2)
        sidebar.apply(snapshot(["b"]))
        #expect(news.count == 2 && sidebar.waiting.map(\.id) == ["b"])
        sidebar.forgetDaemon()
        #expect(sidebar.waiting.isEmpty)
    }
}

@MainActor
@Suite(.timeLimit(.minutes(1)))
struct FollowTests {
    @Test func itRunsAgainForEachChange() async throws {
        let memory = SidebarModel()
        var seen: [Int] = []
        follow { memory.unread.count } then: { seen.append($0) }
        for id in 1...3 as ClosedRange<Int64> {
            memory.markUnread(id)
            memory.markUnread(id)
            let deadline = ContinuousClock.now + .seconds(20)
            while seen.count <= Int(id), ContinuousClock.now < deadline { try await Task.sleep(for: .milliseconds(10)) }
        }
        #expect(seen == [0, 1, 2, 3])
    }
}
