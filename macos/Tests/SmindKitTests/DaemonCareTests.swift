import Foundation
import Testing
@testable import SmindKit

struct DaemonCareTests {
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
        let first = Task { await doing.run("save") { try await Task.sleep(for: .milliseconds(50)) } }
        while !doing.isBusy { await Task.yield() }
        #expect(await doing.run("save") {} == false)
        #expect(await doing.run("other") {})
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
