import Foundation

/// What a permission request is about to do, for its card. Every field but `kind` may be missing.
public struct PermissionDetail: Decodable, Equatable, Sendable {
    /// "write", "edit", "execute", "browser" or "other".
    public var kind: String
    public var path: String?
    public var newBytes: Int?
    public var newLines: Int?
    public var existingBytes: Int?
    public var existingLines: Int?
    public var replacesExisting: Bool?
    public var outsideWorktree: Bool?
    /// Most of an existing file would be lost.
    public var largeShrink: Bool?
    public var preview: String?
    /// Lines that start with " ", "+", "-" or "@@".
    public var diff: String?
    /// With the bodies of its heredocs left out: see `heredocs`.
    public var command: String?
    public var heredocs: [Heredoc]?
    public var truncated: Bool?
    public var redacted: Bool?
    public var gitRule: GitRule?
    public var policy: Policy?
    /// Set only when the daemon would save this command as always allowed in the project.
    public var grant: GrantOffer?

    public struct Heredoc: Decodable, Equatable, Hashable, Sendable {
        public var index: Int
        public var bytes: Int
    }

    public struct GitRule: Decodable, Equatable, Sendable {
        public var label: String
        public var command: String
        public var remote: String?
        public var branch: String?
        public var stagedFiles: [String]?
        public var stagedTruncated: Bool?
        public var note: String?
    }

    public struct Policy: Decodable, Equatable, Sendable {
        public var ruleId: String?
        public var why: String?
        public var normalized: String?
    }

    public struct GrantOffer: Decodable, Equatable, Sendable {
        public var command: String
        public var project: String
        public var folder: String?
        public var expiresInDays: Int
        /// "readonly", or a command that runs code of the project.
        public var `class`: String
        public var optInLabel: String?
        public var note: String?

        /// Goes by the class: anything not known to be read-only runs code the agent can change.
        public var needsOptIn: Bool { self.class != "readonly" }
    }

    /// "240 → 7 lines · 3.1 KB → 0.2 KB", or "new file · 12 lines · 0.4 KB".
    public var size: String? {
        func kb(_ bytes: Int) -> String { String(format: "%.1f KB", Double(bytes) / 1024) }
        func count(_ lines: Int) -> String { "\(lines) \(lines == 1 ? "line" : "lines")" }
        var parts: [String] = []
        if isNewFile { parts.append("new file") }
        if let newLines { parts.append((existingLines.map { "\($0) → " } ?? "") + count(newLines)) }
        if let newBytes { parts.append((existingBytes.map { "\(kb($0)) → " } ?? "") + kb(newBytes)) }
        return parts.isEmpty ? nil : parts.joined(separator: " · ")
    }

    public var isNewFile: Bool {
        kind == "write" && replacesExisting != true && existingLines == nil && existingBytes == nil
    }
}

public struct HeredocBody: Decodable, Equatable, Sendable {
    public var text: String
    /// Something in it looked like a secret and is masked.
    public var redacted: Bool
    public var truncated: Bool
}

/// What an agent may be told with a denial.
public enum DenyReason {
    public static let maxLength = 500
}

extension String {
    /// Cut the way the daemon counts: in Unicode scalars, not in characters.
    public func clamped(to count: Int) -> String {
        unicodeScalars.count <= count ? self : String(String.UnicodeScalarView(unicodeScalars.prefix(count)))
    }
}

/// A part of an event the app can do without: one it cannot read must not take the whole event with it.
public struct Lossy<Value: Decodable & Sendable>: Decodable, Sendable {
    public var value: Value?
    public init(from decoder: any Decoder) { value = try? Value(from: decoder) }
}

extension Lossy: Equatable where Value: Equatable {}
