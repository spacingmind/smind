import Foundation
import Testing
@testable import SmindKit

struct CrashReportTests {
    private static func ips(_ bundle: String = "dev.test", second: Int = 1) -> String {
        """
        {"app_name":"SmindMac","timestamp":"2026-12-24 10:00:0\(second).25 +0700","app_version":"0.2.0","bundleID":"\(bundle)","os_version":"macOS 26.1 (25B1)"}
        {"uptime":1,"exception":{"type":"EXC_BREAKPOINT","signal":"SIGTRAP"},"asi":{"libswiftCore.dylib":["Fatal error: my secret prompt"]},
         "procPath":"/Users/ann/Applications/sMind Native.app/Contents/MacOS/SmindMac","faultingThread":1,
         "threads":[{"frames":[{"imageIndex":0,"imageOffset":1}]},
          {"triggered":true,"name":"secret name","frames":[{"imageIndex":1,"symbol":"_assertionFailure","symbolLocation":12},{"imageIndex":0,"imageOffset":4096},{"imageIndex":9,"imageOffset":7}]}],
         "usedImages":[{"name":"SmindMac","arch":"arm64","path":"/Users/ann/x"},{"name":"libswiftCore.dylib"}]}
        """
    }

    @Test func itSaysWhereAndNotWhatWasSaid() throws {
        let report = try #require(CrashReports.read(Data(Self.ips().utf8), bundleID: "dev.test"))
        #expect(report.stack == "0 libswiftCore.dylib _assertionFailure + 12\n1 SmindMac + 4096\n2 ? + 7")
        #expect(report.panicType == "EXC_BREAKPOINT SIGTRAP" && report.site == "mac.thread" && report.arch == "arm64" && report.messageWithheld)
        let text = String(decoding: try JSONEncoder().encode(report), as: UTF8.self)
        #expect(!text.contains("secret") && !text.contains("ann"))
        #expect(CrashReports.read(Data(Self.ips().utf8), bundleID: "dev.other") == nil)
        #expect(CrashReports.read(Data("{}".utf8), bundleID: "dev.test") == nil)
    }

    @Test func newReportsAreTakenOverOnceAndOldOnesGo() throws {
        let files = FileManager.default
        let root = files.temporaryDirectory.appendingPathComponent("crash-\(UUID().uuidString)")
        defer { try? files.removeItem(at: root) }
        let system = root.appendingPathComponent("system"), folder = root.appendingPathComponent("mine")
        try files.createDirectory(at: system, withIntermediateDirectories: true)
        let reports = CrashReports(folder: folder, system: system, bundleID: "dev.test")
        #expect(reports.collect().isEmpty)
        for second in 1...3 { try Self.ips(second: second).write(to: system.appendingPathComponent("a\(second).ips"), atomically: true, encoding: .utf8) }
        try Self.ips("dev.other").write(to: system.appendingPathComponent("b.ips"), atomically: true, encoding: .utf8)
        #expect(reports.collect().count == 3 && reports.files.count == 3)
        #expect(reports.collect().isEmpty)
        #expect(try files.attributesOfItem(atPath: reports.files[0].path)[.posixPermissions] as? Int == 0o600)
        for number in 0..<30 { try Data("{}".utf8).write(to: folder.appendingPathComponent("crash-2000\(number + 10)-x.json")) }
        _ = reports.collect()
        #expect(reports.files.count == CrashReports.most && reports.files.last?.lastPathComponent.contains("20261224") == true)
        reports.deleteAll()
        #expect(reports.files.isEmpty)

        // A link in the folder's place leads elsewhere.
        try files.removeItem(at: folder)
        try files.createSymbolicLink(at: folder, withDestinationURL: system)
        try Self.ips(second: 9).write(to: system.appendingPathComponent("c.ips"), atomically: true, encoding: .utf8)
        #expect(reports.collect().isEmpty && !files.fileExists(atPath: system.appendingPathComponent("last-read").path))
    }
}
