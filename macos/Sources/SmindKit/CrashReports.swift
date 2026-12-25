import Foundation

/// Small reports of this app's own crashes, on this Mac only, in the shape that `docs/crash-reports.md` describes. macOS
/// writes a long one by itself. This keeps what helps to find the place, and leaves out the text that a crash may carry,
/// which could be a prompt or a file.
public struct CrashReports: Sendable {
    /// Whether the user agreed to keep reports. Off until they say so; a saved yes or no is kept as it is.
    public struct Consent: @unchecked Sendable {
        public static let key = "keepsCrashReports"
        public static let defaultIsOn = false
        private let store: UserDefaults
        /// Held while a report is written and while a "no" is saved, so a write cannot start after a "no" has been returned.
        private static let gate = NSLock()

        public init(_ store: UserDefaults = .standard) { self.store = store }

        public var isOn: Bool {
            get { store.object(forKey: Self.key) as? Bool ?? Self.defaultIsOn }
            nonmutating set {
                Self.gate.lock()
                defer { Self.gate.unlock() }
                store.set(newValue, forKey: Self.key)
            }
        }

        /// Runs `write` only while the answer is yes, and keeps the answer from changing until it is done. False when it did not run.
        @discardableResult
        public func whileOn(_ write: () -> Void) -> Bool {
            Self.gate.lock()
            defer { Self.gate.unlock() }
            guard store.object(forKey: Self.key) as? Bool ?? Self.defaultIsOn else { return false }
            write()
            return true
        }

        /// What the Settings toggle does: saves the answer, and when it is a yes, starts at once with `start`.
        public func choose(_ on: Bool, start: () -> Void) {
            isOn = on
            if on { start() }
        }
    }

    public struct Report: Codable, Equatable, Sendable {
        var schema = 1
        var source = "native-mac"
        public var version: String
        var os: String
        var arch: String
        public var time: Date
        var site: String
        public var panicType: String
        var message = ""
        var messageWithheld = true
        var stack: String
    }

    static let most = 20
    static let mostBytes = 64 << 10

    public let folder: URL
    let system: URL
    let bundleID: String

    /// `system` is where macOS puts its reports.
    public init(folder: URL, system: URL, bundleID: String) { (self.folder, self.system, self.bundleID) = (folder, system, bundleID) }

    private struct Head: Decodable {
        var bundleID: String?
        var app_version: String?
        var os_version: String?
        var timestamp: String?
    }

    private struct Body: Decodable {
        struct Exception: Decodable { var type: String?; var signal: String? }
        struct Frame: Decodable { var imageIndex: Int?; var imageOffset: Int?; var symbol: String?; var symbolLocation: Int? }
        struct Thread: Decodable { var triggered: Bool?; var frames: [Frame]? }
        struct Image: Decodable { var name: String?; var arch: String? }
        var exception: Exception?
        var faultingThread: Int?
        var threads: [Thread]?
        var usedImages: [Image]?
        var lastExceptionBacktrace: [Frame]?
    }

    /// Reads one of the system's reports. Nil when it is another program's, or not one this app understands.
    static func read(_ data: Data, bundleID: String) -> Report? {
        guard let end = data.firstIndex(of: UInt8(ascii: "\n")), let head = try? JSONDecoder().decode(Head.self, from: data[..<end]), head.bundleID == bundleID,
              let body = try? JSONDecoder().decode(Body.self, from: data[data.index(after: end)...]), let threads = body.threads else { return nil }
        let format = DateFormatter()
        format.locale = Locale(identifier: "en_US_POSIX")
        format.dateFormat = "yyyy-MM-dd HH:mm:ss.SS Z"
        guard let time = head.timestamp.flatMap(format.date) else { return nil }
        let index = threads.firstIndex { $0.triggered == true } ?? body.faultingThread ?? 0
        let images = body.usedImages ?? []

        func line(_ number: Int, _ frame: Body.Frame) -> String {
            let image = frame.imageIndex.flatMap { images.indices.contains($0) ? images[$0].name : nil } ?? "?"
            let place = frame.symbol.map { "\($0) + \(frame.symbolLocation ?? 0)" } ?? "+ \(frame.imageOffset ?? 0)"
            return "\(number) \(image) \(place)"
        }
        var stack = threads.indices.contains(index) ? (threads[index].frames ?? []).enumerated().map { line($0, $1) } : []
        if let thrown = body.lastExceptionBacktrace, !thrown.isEmpty { stack = ["thrown at:"] + thrown.enumerated().map { line($0, $1) } + ["caught at:"] + stack }
        var text = stack.joined(separator: "\n")
        if text.utf8.count > mostBytes / 2 { text = String(decoding: Data(text.utf8.prefix(mostBytes / 2)), as: UTF8.self) + "\n(cut)" }
        return Report(
            version: head.app_version ?? "", os: head.os_version ?? "macOS", arch: images.first?.arch ?? "", time: time,
            site: index == 0 ? "mac.main" : "mac.thread", panicType: [body.exception?.type, body.exception?.signal].compactMap { $0 }.joined(separator: " "), stack: text
        )
    }

    /// A folder that is a link leads somewhere else, so it is not used.
    private var isUsable: Bool {
        (try? FileManager.default.attributesOfItem(atPath: folder.path))?[.type] as? FileAttributeType != .typeSymbolicLink
    }

    public var files: [URL] {
        guard isUsable else { return [] }
        return ((try? FileManager.default.contentsOfDirectory(at: folder, includingPropertiesForKeys: nil)) ?? [])
            .filter { $0.lastPathComponent.hasPrefix("crash-") && $0.pathExtension == "json" }.sorted { $0.lastPathComponent < $1.lastPathComponent }
    }

    /// Like `collect()`, and nothing at all while the user has not agreed.
    /// Each write is made under the consent's lock and only while the answer is yes. When a "no" has been saved, nothing more is written.
    public func collect(consent: Consent) -> [Report] { collect(permit: { consent.whileOn($0) }) }

    /// Takes over what the system wrote since the last time. Returns the new reports, the oldest first.
    public func collect() -> [Report] { collect(permit: { $0(); return true }) }

    /// `permit` runs a write, or refuses it by returning false. The folder, each report and the mark are each one write. After a refusal nothing more is written.
    func collect(permit: (() -> Void) -> Bool) -> [Report] {
        guard isUsable else { return [] }
        let known = Set(files.map(\.lastPathComponent)), files = FileManager.default
        let mark = folder.appendingPathComponent("last-read")
        let last = (try? String(contentsOf: mark, encoding: .utf8)).flatMap { TimeInterval($0) }.map(Date.init(timeIntervalSince1970:)) ?? .distantPast
        // Two seconds of slack, for the file system's clock. One that is known already is not taken twice.
        var found: [Report] = []
        for file in (try? files.contentsOfDirectory(at: system, includingPropertiesForKeys: [.contentModificationDateKey, .fileSizeKey])) ?? [] where file.pathExtension == "ips" {
            let about = try? file.resourceValues(forKeys: [.contentModificationDateKey, .fileSizeKey])
            guard let changed = about?.contentModificationDate, changed > last - 2, about?.fileSize ?? 0 < 8 << 20,
                  let data = try? Data(contentsOf: file), let report = Self.read(data, bundleID: bundleID), !known.contains(Self.name(of: report)) else { continue }
            found.append(report)
        }
        found.sort { $0.time < $1.time }
        var made = false
        guard permit({ made = (try? files.createDirectory(at: folder, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])) != nil }), made else { return [] }
        let encoder = JSONEncoder()
        encoder.dateEncodingStrategy = .iso8601
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys, .withoutEscapingSlashes]
        var written: [Report] = []
        for report in found {
            guard let data = try? encoder.encode(report) else { continue }
            guard permit({ _ = files.createFile(atPath: folder.appendingPathComponent(Self.name(of: report)).path, contents: data, attributes: [.posixPermissions: 0o600]) }) else { return written }
            written.append(report)
        }
        guard permit({
            _ = files.createFile(atPath: mark.path, contents: Data("\(Date.now.timeIntervalSince1970)".utf8), attributes: [.posixPermissions: 0o600])
            for old in self.files.dropLast(Self.most) { try? files.removeItem(at: old) }
        }) else { return written }
        return found
    }

    public func deleteAll() { for file in files { try? FileManager.default.removeItem(at: file) } }

    static func name(of report: Report) -> String {
        let format = DateFormatter()
        format.locale = Locale(identifier: "en_US_POSIX")
        format.timeZone = TimeZone(identifier: "UTC")
        format.dateFormat = "yyyyMMdd'T'HHmmssSSS'Z'"
        return "crash-\(format.string(from: report.time))-\(report.source)-\(report.site).json"
    }
}
