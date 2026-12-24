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
