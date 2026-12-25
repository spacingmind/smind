import Foundation
import Testing
@testable import SmindKit

@MainActor
@Suite(.timeLimit(.minutes(1)))
struct AppUpdaterTests {
    // Made with a key of its own, by an independent implementation.
    private nonisolated static let key = "dW50cnVzdGVkIGNvbW1lbnQ6IG1pbmlzaWduIHB1YmxpYyBrZXkKUldSemJXbHVaR3RsZVFPaEI3L3p6aEMrSFhEZEdPZEx3SmxuNU5Zd202VU5YeDNjaG1RU1ZURzQK"
    private nonisolated static let signature = "dW50cnVzdGVkIGNvbW1lbnQ6IHNpZ25hdHVyZQpSVVJ6YldsdVpHdGxlYnVYRVlYT2NPeUd2eXozdGdLWGIxK25LK3kxMlM5ajBQOW9mcVFQd0ZqYzk4clQ2ZW9oV09HRjVEcGNqK09aWEFZek5DeHhTUXBnRi9MSWR6SitCQWs9CnRydXN0ZWQgY29tbWVudDogdGltZXN0YW1wOjEJZmlsZTphcHAuemlwCXZlcnNpb246MS4yLjMKL2JBclpGVytSYnZ3WWdJOElZalJhUTBKN1FXZERjYkg5TkZSTVVNeDc0M2plR0hGWXVQTFUrMDRYcjZXQUtSRE5Jc1dKZGlwVFRyR2lPeUZ5TkFqQnc9PQo="
    private nonisolated static let archive = Data("the app, zipped\n".utf8)

    @Test func theHashIsBlake2b() {
        func hex(_ text: String) -> String { Blake2b.hash(Data(text.utf8)).map { String(format: "%02x", $0) }.joined() }
        #expect(hex("abc") == "ba80a53f981c4d0d6a2797b69f12f6e94c212f14685ac4b74b12bb6fdbffa2d17d87c5392aab792dc252d5de4533cc9518d38aa8dbf1925ab92386edd4009923")
        #expect(hex(String(repeating: "x", count: 300)).hasPrefix("fe42f4108dd98f9b4f19fb21f386dfbe9a860256176e0312a1f0de66a3aed2a5"))
        #expect(hex("").hasPrefix("786a02f742015903c6c6fd852552d272"))
        #expect(hex(String(repeating: "y", count: 128)).hasPrefix("71a796ac8d94e4f83af8d4698529be64"))
    }

    #if canImport(CryptoKit)
    @Test func onlyTheReleaseKeyAndTheNamedVersionPass() throws {
        let key = try #require(Minisign(tauriKey: Self.key))
        try key.check(Self.archive, signature: Self.signature, version: "1.2.3")
        #expect(throws: Minisign.refused) { try key.check(Self.archive, signature: Self.signature, version: "1.2.4") }
        #expect(throws: Minisign.refused) { try key.check(Self.archive + Data([0]), signature: Self.signature, version: "1.2.3") }
        #expect(throws: Minisign.refused) { try key.check(Self.archive, signature: "", version: "1.2.3") }
        let file = String(decoding: try #require(Data(base64Encoded: Self.signature)), as: UTF8.self)
        let forged = Data(file.replacingOccurrences(of: "version:1.2.3", with: "version:9.9.9").utf8).base64EncodedString()
        #expect(throws: Minisign.refused) { try key.check(Self.archive, signature: forged, version: "9.9.9") }
    }
    #endif

    private func makeApp(_ version: String, id: String = "dev.test", at url: URL) throws {
        let contents = url.appendingPathComponent("Contents")
        try FileManager.default.createDirectory(at: contents, withIntermediateDirectories: true)
        let info = ["CFBundleIdentifier": id, "CFBundleShortVersionString": version]
        try PropertyListSerialization.data(fromPropertyList: info, format: .xml, options: 0).write(to: contents.appendingPathComponent("Info.plist"))
    }

    private func version(at url: URL) -> String? {
        guard let data = try? Data(contentsOf: url.appendingPathComponent("Contents/Info.plist")) else { return nil }
        return (try? PropertyListSerialization.propertyList(from: data, format: nil) as? [String: Any])?["CFBundleShortVersionString"] as? String
    }

    private struct Scene {
        var root: URL
        var updater: AppUpdater
        var app: URL { root.appendingPathComponent("My App.app") }
    }

    /// What the archive holds is made by `unpack`.
    private func scene(current: String = "1.2.2", feed: String? = nil, holds: String = "1.2.3", id: String = "dev.test", isSigned: Bool = true, inspect: Bool = true) throws -> Scene {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("update-\(UUID().uuidString)")
        let app = root.appendingPathComponent("My App.app")
        try makeApp(current, at: app)
        let text = feed ?? #"{"version":"1.2.3","notes":"Better.","platforms":{"darwin-universal":{"signature":"\#(Self.signature)","url":"https://example.com/a.zip"}}}"#
        let made = root.appendingPathComponent("made/My App.app")
        try makeApp(holds, id: id, at: made)
        struct No: LocalizedError { var errorDescription: String? { "broken" } }
        let tools = AppUpdater.Tools(
            fetch: { _ in Data(text.utf8) },
            download: { _, tell in
                tell(0.5)
                let file = root.appendingPathComponent("a.zip")
                try Self.archive.write(to: file)
                return file
            },
            unpack: { _, folder in try FileManager.default.copyItem(at: made, to: folder.appendingPathComponent("My App.app")) },
            inspect: { _ in if !inspect { throw No() } }
        )
        let updater = AppUpdater(current: current, place: app, feed: URL(string: "https://example.com/f")!, key: Self.key, tools: tools)
        updater.verify = { _, _, _ in isSigned }
        return Scene(root: root, updater: updater)
    }

    @Test func aNewerReleaseIsOfferedAndTakesTheAppsPlace() async throws {
        let scene = try scene()
        defer { try? FileManager.default.removeItem(at: scene.root) }
        await scene.updater.check(isManual: false)
        let release = try #require(scene.updater.offered)
        #expect(release.version == "1.2.3" && release.notes == "Better.")
        scene.updater.dismiss()
        #expect(scene.updater.offered == nil)
        scene.updater.install(release)
        await scene.updater.finished()
        #expect(scene.updater.state == .installed(release) && version(at: scene.app) == "1.2.3")
        await scene.updater.check(isManual: true)
        #expect(scene.updater.state == .installed(release), "it only waits for a restart")
    }

    @Test func anythingWrongLeavesTheOldApp() async throws {
        for scene in [
            try scene(isSigned: false), try scene(holds: "1.2.4"), try scene(id: "dev.other"), try scene(inspect: false),
        ] {
            defer { try? FileManager.default.removeItem(at: scene.root) }
            await scene.updater.check(isManual: true)
            guard case .available(let release) = scene.updater.state else { throw CancellationError() }
            scene.updater.install(release)
            await scene.updater.finished()
            guard case .failed(_, let again) = scene.updater.state else {
                Issue.record("it was installed")
                continue
            }
            #expect(again == release && version(at: scene.app) == "1.2.2")
        }
    }

    @Test func oldOtherAndBrokenFeedsOfferNothing() async throws {
        func feed(_ version: String, _ url: String = "https://example.com/a.zip") -> String {
            #"{"version":"\#(version)","platforms":{"darwin-universal":{"signature":"x","url":"\#(url)"}}}"#
        }
        for text in [feed("1.2.2"), feed("1.0.0"), feed("1.3.0-beta.1"), #"{"version":"2.0.0","platforms":{"windows-x86_64":{"signature":"x","url":"https://a"}}}"#] {
            let scene = try scene(feed: text)
            defer { try? FileManager.default.removeItem(at: scene.root) }
            await scene.updater.check(isManual: true)
            #expect(scene.updater.state == .upToDate, "\(text)")
        }
        for text in ["no", feed("2.0.0", "http://example.com/a.zip")] {
            let scene = try scene(feed: text)
            defer { try? FileManager.default.removeItem(at: scene.root) }
            await scene.updater.check(isManual: false)
            #expect(scene.updater.state == .idle)
            await scene.updater.check(isManual: true)
            guard case .failed = scene.updater.state else {
                Issue.record("\(text)")
                continue
            }
        }
    }

    /// #1743 F-07: Later says no to the sheet, not to knowing that a version waits.
    @Test func aVersionTheUserPutOffIsStillAvailable() async throws {
        let scene = try scene()
        defer { try? FileManager.default.removeItem(at: scene.root) }
        await scene.updater.check(isManual: false)
        let release = try #require(scene.updater.offered)
        scene.updater.dismiss()
        #expect(scene.updater.offered == nil && scene.updater.available == release)
    }

    /// #1743 F-09: the address is what is wrong, so that is what the user reads.
    @Test func aNonHttpsAddressIsRefusedAsAnAddress() async throws {
        let scene = try scene(feed: #"{"version":"2.0.0","platforms":{"darwin-universal":{"signature":"x","url":"http://example.com/a.zip"}}}"#)
        defer { try? FileManager.default.removeItem(at: scene.root) }
        await scene.updater.check(isManual: true)
        guard case .failed(let why, nil) = scene.updater.state else { throw CancellationError() }
        #expect(why.contains("https") && !why.contains("signed"), "\(why)")
    }

    /// #1743 F-08: a check that ends before the window has its sidebar still opens the offer.
    @Test func theOfferWaitsForTheWindow() async throws {
        let scene = try scene()
        defer { try? FileManager.default.removeItem(at: scene.root) }
        await scene.updater.check(isManual: false)
        var asked = 0
        let offer = await scene.updater.waitToOffer(whenReady: {
            asked += 1
            return asked > 3
        }, patience: .seconds(5), every: .milliseconds(5))
        #expect(offer?.version == "1.2.3" && asked == 4)
        asked = 0
        #expect(await scene.updater.waitToOffer(whenReady: { asked += 1; return false }, patience: .milliseconds(50), every: .milliseconds(5)) == nil && asked > 1)
        scene.updater.dismiss()
        #expect(await scene.updater.waitToOffer(whenReady: { false }, patience: .seconds(5), every: .milliseconds(5)) == nil, "nothing to offer, nothing to wait for")
    }
}
