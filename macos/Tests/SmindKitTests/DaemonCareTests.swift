import Foundation
import Testing
@testable import SmindKit

struct DaemonCareTests {
    @MainActor @Test func newestReadWins() async throws {
        let doing = Doing()
        let (gate, open) = AsyncStream<Void>.makeStream()
        let old = Task { await doing.read("list") { for await _ in gate { break }; return "old" } }
        while !doing.isBusy { await Task.yield() }
        #expect(await doing.read("list") { "new" } == "new")
        #expect(!doing.isBusy, "the overtaken one holds up nobody")
        open.yield()
        #expect(await old.value == nil)
        let given = Task { await doing.read("list") { try await Task.sleep(for: .seconds(50)); return "" } }
        while !doing.isBusy { await Task.yield() }
        given.cancel()
        #expect(await given.value == nil)
        #expect(!doing.isBusy && doing.errors.isEmpty)
        struct Problem: Error {}
        #expect(await doing.read("list") { () -> String in throw Problem() } == nil)
        #expect(doing.errors["list"] != nil)
        #expect(await doing.read("list") { 1 } == 1)
        #expect(doing.errors["list"] == nil)
    }

    @Test func saysWhichOfTheTwoIsOlder() {
        let info = DaemonInfo(version: "v0.25.0")
        #expect(info.difference(from: "0.29.2")?.contains("older") == true)
        #expect(info.difference(from: "0.20.0")?.contains("newer") == true)
        #expect(info.difference(from: "0.25.0") == nil)
        #expect(DaemonInfo(version: "dev").difference(from: "0.25.0") == nil, "a build of one's own has no place in the row")
    }

    @Test func aFailedPushSaysWhy() {
        #expect(PhonePush(deviceId: "a", sent: true).text == "Sent")
        #expect(PhonePush(deviceId: "a", sent: false, error: "seal_failed").text.contains("encrypted"))
        #expect(PhonePush(deviceId: "a", sent: false, error: "MessageTooBig").text.contains("MessageTooBig"))
    }
}

@MainActor
struct DoingTests {
    @Test func theSameThingNeverRunsTwice() async {
        struct Problem: LocalizedError { var errorDescription: String? { "no" } }
        let doing = Doing()
        let (gate, open) = AsyncStream<Void>.makeStream()
        let first = Task { await doing.run("save") { for await _ in gate { break } } }
        while !doing.isBusy { await Task.yield() }
        #expect(await doing.run("save") {} == false)
        #expect(await doing.run("other") {})
        open.yield()
        #expect(await first.value)
        #expect(await doing.run("save") { throw Problem() } == false)
        #expect(doing.errors["save"] == "no" && !doing.isBusy)
        #expect(await doing.run("save") {})
        #expect(doing.errors["save"] == nil)
    }

    @Test func aPageReadsAgainOnlyForItsTopics() {
        let changes = Changes()
        func event(_ topic: String) -> DaemonNotification { DaemonNotification(topic: topic, seq: 1, raw: Data("{}".utf8)) }
        let before = changes.count(["provider.", "account."])
        changes.handle(event("run.status"))
        #expect(changes.count(["provider.", "account."]) == before)
        changes.handle(event("account.removed"))
        #expect(changes.count(["provider.", "account."]) == before + 1)
    }
}
