import Foundation
import Observation

/// A newer version of this app.
public struct AppRelease: Equatable, Sendable {
    public var version: String
    public var notes: String?
    var url: URL
    var signature: String

    static let mostNotes = 4000

    /// Said about the address, not about a signature that was never looked at.
    static let insecure = Minisign.Failure(errorDescription: "The update is offered at an address that is not https, so it was refused.")

    struct Feed: Decodable {
        struct Platform: Decodable { var signature: String; var url: URL }
        var version: String
        var notes: String?
        var platforms: [String: Platform]
    }

    /// Nil when the feed has nothing newer. Only whole releases are offered, never the way back.
    init?(_ feed: Data, newerThan current: String) throws {
        let feed = try JSONDecoder().decode(Feed.self, from: feed)
        guard DaemonVersion(current).isOlder(than: DaemonVersion(feed.version)), let file = feed.platforms["darwin-universal"] else { return nil }
        guard file.url.scheme == "https" else { throw Self.insecure }
        version = DaemonVersion(feed.version).text
        notes = feed.notes.nonEmpty.map { $0.count > Self.mostNotes ? $0.prefix(Self.mostNotes) + "…" : $0 }
        (url, signature) = (file.url, file.signature)
    }
}

/// Looks for a newer version of this app, and puts it in this one's place once the user says so.
@MainActor
@Observable
public final class AppUpdater {
    public enum State: Equatable, Sendable {
        case idle
        case checking
        case upToDate
        case available(AppRelease)
        /// Nil until the size is known.
        case downloading(AppRelease, Double?)
        case installing(AppRelease)
        /// In place. This process is still the old one.
        case installed(AppRelease)
        case failed(String, AppRelease?)
    }

    /// What the app hands over, so that all of this runs without a network and without an app.
    public struct Tools: Sendable {
        public var fetch: @Sendable (URL) async throws -> Data
        public var download: @Sendable (URL, @escaping @Sendable (Double) -> Void) async throws -> URL
        /// Unpacks an archive into a folder.
        public var unpack: @Sendable (URL, URL) async throws -> Void
        /// Throws unless the app at this place is whole.
        public var inspect: @Sendable (URL) async throws -> Void

        public init(
            fetch: @escaping @Sendable (URL) async throws -> Data, download: @escaping @Sendable (URL, @escaping @Sendable (Double) -> Void) async throws -> URL,
            unpack: @escaping @Sendable (URL, URL) async throws -> Void, inspect: @escaping @Sendable (URL) async throws -> Void
        ) {
            (self.fetch, self.download, self.unpack, self.inspect) = (fetch, download, unpack, inspect)
        }
    }

    public private(set) var state = State.idle
    /// The version the user does not want to be asked about again until the app starts anew.
    public private(set) var dismissed: String?

    public let current: String
    /// The app's own folder.
    @ObservationIgnored let place: URL
    @ObservationIgnored private let feed: URL
    @ObservationIgnored private let key: Minisign?
    @ObservationIgnored private let tools: Tools
    @ObservationIgnored var verify: (Data, Data, Data) -> Bool = Minisign.ed25519
    @ObservationIgnored private var work: Task<Void, Never>?

    public init(current: String, place: URL, feed: URL, key: String, tools: Tools) {
        (self.current, self.place, self.feed, self.tools) = (current, place, feed, tools)
        self.key = Minisign(tauriKey: key)
    }

    private struct Problem: LocalizedError { var errorDescription: String? }

    public var isBusy: Bool {
        switch state {
        case .checking, .downloading, .installing: true
        default: false
        }
    }

    /// The version to offer without being asked.
    public var offered: AppRelease? {
        if case .available(let release) = state, release.version != dismissed { release } else { nil }
    }

    /// The version that waits, also after the user said Later. A page that tells about it is not an offer.
    public var available: AppRelease? {
        if case .available(let release) = state { release } else { nil }
    }

    public func dismiss() { if case .available(let release) = state { dismissed = release.version } }

    /// Waits until the window can show an offer, for a check that is done before the sidebar has loaded. Nil when
    /// there is nothing to offer, when `isReady` never came true, or when the user turned the offer down meanwhile.
    public func waitToOffer(whenReady isReady: () -> Bool, patience: Duration = .seconds(30), every step: Duration = .milliseconds(250)) async -> AppRelease? {
        let end = ContinuousClock.now + patience
        while !isReady() {
            guard offered != nil, ContinuousClock.now < end, (try? await Task.sleep(for: step)) != nil else { return nil }
        }
        return offered
    }

    /// A check that the user did not ask for keeps its failures to itself.
    public func check(isManual: Bool) async {
        switch state {
        case .checking, .downloading, .installing, .installed: return
        default: break
        }
        let before = state
        state = .checking
        do {
            state = try AppRelease(await tools.fetch(feed), newerThan: current).map(State.available) ?? .upToDate
        } catch {
            state = isManual ? .failed(error.localizedDescription, nil) : before
        }
    }

    public func install(_ release: AppRelease) {
        guard !isBusy else { return }
        state = .downloading(release, nil)
        work = Task {
            do {
                try await replace(with: release)
                state = .installed(release)
            } catch {
                // Whoever pressed Cancel knows.
                state = error is CancellationError || Task.isCancelled ? .available(release) : .failed(error.localizedDescription, release)
            }
            work = nil
        }
    }

    /// Only while it downloads. Putting the app in place takes a moment and is not to be left half done.
    public func cancel() { if case .downloading = state { work?.cancel() } }

    func finished() async { await work?.value }

    private func replace(with release: AppRelease) async throws {
        let files = FileManager.default
        if place.path.contains("/AppTranslocation/") || !files.isWritableFile(atPath: place.deletingLastPathComponent().path) {
            throw Problem(errorDescription: "This app cannot replace itself where it is. Move sMind Native to the Applications folder, open it from there and try again.")
        }
        let archive = try await tools.download(release.url) { [weak self] part in
            Task { @MainActor in
                if let self, case .downloading(let now, _) = self.state, now == release { self.state = .downloading(release, part) }
            }
        }
        defer { try? files.removeItem(at: archive) }
        try Task.checkCancellation()
        state = .installing(release)
        guard let key else { throw Minisign.refused }
        // Before anything of it is unpacked.
        let verify = verify
        struct Check: @unchecked Sendable { let run: () throws -> Void }
        let check = Check { try key.check(Data(contentsOf: archive, options: .mappedIfSafe), release.signature, release.version, verify) }
        try await Task.detached { try check.run() }.value

        // On the same disk, so that the last step is only a rename.
        let folder = try files.url(for: .itemReplacementDirectory, in: .userDomainMask, appropriateFor: place, create: true)
        defer { try? files.removeItem(at: folder) }
        let unpacked = folder.appendingPathComponent("new", isDirectory: true)
        try files.createDirectory(at: unpacked, withIntermediateDirectories: true)
        try await tools.unpack(archive, unpacked)
        guard let new = try files.contentsOfDirectory(at: unpacked, includingPropertiesForKeys: nil).first(where: { $0.pathExtension == "app" }) else {
            throw Problem(errorDescription: "The download holds no app.")
        }
        let (mine, theirs) = (Self.info(of: place), Self.info(of: new))
        guard let id = theirs?["CFBundleIdentifier"] as? String, id == mine?["CFBundleIdentifier"] as? String,
              theirs?["CFBundleShortVersionString"] as? String == release.version else {
            throw Problem(errorDescription: "The download is not version \(release.version) of this app.")
        }
        try await tools.inspect(new)

        let old = folder.appendingPathComponent("old.app")
        try files.moveItem(at: place, to: old)
        do { try files.moveItem(at: new, to: place) } catch {
            try? files.moveItem(at: old, to: place)
            throw error
        }
    }

    /// With the system's own programs.
    public nonisolated static func unpack(_ archive: URL, into folder: URL) async throws {
        guard try await Command.run("/usr/bin/ditto", ["-x", "-k", archive.path, folder.path], limit: .seconds(120)).status == 0 else {
            throw Problem(errorDescription: "The download is damaged.")
        }
    }

    public nonisolated static func inspect(_ app: URL) async throws {
        guard try await Command.run("/usr/bin/codesign", ["--verify", "--deep", "--strict", app.path], limit: .seconds(120)).status == 0 else {
            throw Problem(errorDescription: "The download is damaged: its app does not pass the system’s check.")
        }
    }

    private static func info(of app: URL) -> [String: Any]? {
        guard let data = try? Data(contentsOf: app.appendingPathComponent("Contents/Info.plist")) else { return nil }
        return try? PropertyListSerialization.propertyList(from: data, format: nil) as? [String: Any]
    }
}
