import Foundation

/// One file of a unified diff as git writes it.
public struct FileDiff: Equatable, Sendable, Identifiable {
    public enum Side: String, Codable, Sendable { case old, new }

    public struct Line: Equatable, Sendable, Identifiable {
        public enum Kind: Equatable, Sendable { case same, added, removed }
        /// Its place in the file's diff.
        public var id: Int
        public var kind: Kind
        public var text: String
        public var old: Int?
        public var new: Int?
        /// The file ends here without a line break.
        public var endsFile = false
        /// What differs from the line it stands against, in UTF-16 units.
        public var edited: Range<Int>?

        public var side: Side { kind == .removed ? .old : .new }
        public var number: Int? { side == .old ? old : new }
    }

    public struct Hunk: Equatable, Sendable, Identifiable {
        /// A type of its own: hunks and lines are both counted from 0, and a lazy list that holds two rows of one id
        /// drops one of them. The only line of a new file was the one that never showed.
        public struct ID: Hashable, Sendable { public var index: Int }

        public var id: ID
        /// The part of its header after the line numbers: often the function it is in.
        public var context: String
        public var lines: [Line]
        public var range: String

        /// Its own text as a diff.
        public var text: String {
            (["@@ \(range) @@" + (context.isEmpty ? "" : " " + context)] + lines.map { ($0.kind == .added ? "+" : $0.kind == .removed ? "-" : " ") + $0.text }).joined(separator: "\n")
        }
    }

    /// A row of the side-by-side view.
    public struct Pair: Equatable, Sendable, Identifiable {
        public var id: Int
        public var old: Line?
        public var new: Line?
    }

    public var path: String
    /// Set for a renamed or copied file.
    public var oldPath: String?
    public var isBinary = false
    public var hunks: [Hunk] = []
    /// "new file mode 100755", for a diff that is only that.
    public var notes: [String] = []

    public var id: String { path }
    public var added: Int { hunks.reduce(0) { $0 + $1.lines.count { $0.kind == .added } } }
    public var removed: Int { hunks.reduce(0) { $0 + $1.lines.count { $0.kind == .removed } } }
    public var count: Int { hunks.reduce(0) { $0 + $1.lines.count } }

    public init(path: String) { self.path = path }

    public static func parse(_ text: String) -> [FileDiff] {
        var files: [FileDiff] = []
        var file: FileDiff?
        var hunk: Hunk?
        var (old, new, oldLeft, newLeft, next) = (0, 0, 0, 0, 0)

        func endHunk() {
            if var done = hunk {
                done.markEdits()
                file?.hunks.append(done)
            }
            hunk = nil
        }
        func endFile() {
            endHunk()
            if let file { files.append(file) }
            file = nil
        }
        func add(_ kind: Line.Kind, _ text: Substring) {
            hunk?.lines.append(Line(id: next, kind: kind, text: String(text), old: kind == .added ? nil : old, new: kind == .removed ? nil : new))
            next += 1
            if kind != .added { (old, oldLeft) = (old + 1, oldLeft - 1) }
            if kind != .removed { (new, newLeft) = (new + 1, newLeft - 1) }
        }

        // By bytes: Swift takes "\r\n" for one character, and a diff keeps the "\r".
        for bytes in text.utf8.split(separator: UInt8(ascii: "\n"), omittingEmptySubsequences: false) {
            let line = Substring(bytes)
            // While a hunk still has lines to come, they are its text whatever they look like.
            if hunk != nil, oldLeft > 0 || newLeft > 0 {
                switch bytes.first {
                case UInt8(ascii: "+"): add(.added, line.dropFirst()); continue
                case UInt8(ascii: "-"): add(.removed, line.dropFirst()); continue
                case UInt8(ascii: " "), nil: add(.same, line.dropFirst()); continue
                default: break
                }
            }
            if line.hasPrefix("\\") {
                if let last = hunk?.lines.indices.last { hunk?.lines[last].endsFile = true }
            } else if line.hasPrefix("diff --git ") {
                endFile()
                file = FileDiff(path: names(String(line.dropFirst(11))))
                next = 0
            } else if line.hasPrefix("@@ "), let header = Header(line) {
                endHunk()
                if file == nil { file = FileDiff(path: "") }
                (old, oldLeft, new, newLeft) = (header.old, header.oldCount, header.new, header.newCount)
                hunk = Hunk(id: .init(index: file?.hunks.count ?? 0), context: header.context, lines: [], range: header.range)
            } else if hunk == nil, file != nil {
                if line.hasPrefix("+++ "), let name = name(line.dropFirst(4)) {
                    file?.path = name
                } else if line.hasPrefix("rename from ") || line.hasPrefix("copy from ") {
                    file?.oldPath = unquoted(String(line.drop { $0 != " " }.dropFirst().drop { $0 != " " }.dropFirst()))
                } else if line.hasPrefix("rename to ") || line.hasPrefix("copy to ") {
                    file?.path = unquoted(String(line.drop { $0 != " " }.dropFirst().drop { $0 != " " }.dropFirst()))
                } else if line.hasPrefix("Binary files ") || line.hasPrefix("GIT binary patch") {
                    file?.isBinary = true
                } else if line.contains(" mode ") {
                    file?.notes.append(String(line))
                }
            }
        }
        endFile()
        return files
    }

    private struct Header {
        var old, oldCount, new, newCount: Int
        var context, range: String

        init?(_ line: Substring) {
            guard let end = line.dropFirst(3).range(of: " @@") else { return nil }
            range = String(line[line.index(line.startIndex, offsetBy: 3)..<end.lowerBound])
            context = line[end.upperBound...].trimmingCharacters(in: .whitespaces)
            let sides = range.split(separator: " ").map { $0.dropFirst().split(separator: ",").map { Int($0) } }
            guard sides.count == 2, let old = sides[0].first ?? nil, let new = sides[1].first ?? nil else { return nil }
            (self.old, self.new) = (old, new)
            oldCount = sides[0].count > 1 ? sides[0][1] ?? 0 : 1
            newCount = sides[1].count > 1 ? sides[1][1] ?? 0 : 1
        }
    }

    /// "b/some/path", as in "+++ b/some/path". Nil for /dev/null.
    private static func name(_ text: Substring) -> String? {
        // Git ends a name that has spaces with a tab.
        let name = unquoted(String(text.last == "\t" ? text.dropLast() : text))
        return name == "/dev/null" ? nil : name.hasPrefix("b/") ? String(name.dropFirst(2)) : name
    }

    /// The path in "a/path b/path", where both are the same unless a later line says otherwise.
    private static func names(_ text: String) -> String {
        if text.hasSuffix("\""), let start = text.range(of: " \"b/") { return String(unquoted(String(text[start.lowerBound...].dropFirst())).dropFirst(2)) }
        let half = text.utf8.count / 2
        let second = String(decoding: text.utf8.dropFirst(half + 1), as: UTF8.self)
        return second.hasPrefix("b/") ? String(second.dropFirst(2)) : text
    }

    /// Git quotes names with unusual bytes, and writes those in octal.
    static func unquoted(_ name: String) -> String {
        guard name.count > 1, name.hasPrefix("\""), name.hasSuffix("\"") else { return name }
        var bytes: [UInt8] = []
        var rest = Array(name.utf8.dropFirst().dropLast())[...]
        while let byte = rest.popFirst() {
            guard byte == UInt8(ascii: "\\"), let code = rest.popFirst() else {
                bytes.append(byte)
                continue
            }
            switch code {
            case UInt8(ascii: "n"): bytes.append(10)
            case UInt8(ascii: "t"): bytes.append(9)
            case UInt8(ascii: "r"): bytes.append(13)
            case UInt8(ascii: "0")...UInt8(ascii: "3") where rest.count >= 2:
                let digits = [code, rest.removeFirst(), rest.removeFirst()]
                bytes.append(digits.reduce(0) { $0 &* 8 &+ ($1 &- 48) })
            default: bytes.append(code)
            }
        }
        return String(decoding: bytes, as: UTF8.self)
    }
}

extension FileDiff {
    /// The colors of a diff's lines. Looked up by the line itself: while a changed file is colored again, the colors of
    /// the old text must not land on the new one, where they may not even fit.
    public struct Colors: Sendable {
        private var byLine: [Key: [Syntax.Token]] = [:]
        private struct Key: Hashable { var id: Int; var text: String }

        public init() {}

        public init(_ diff: FileDiff, _ syntax: Syntax) {
            for hunk in diff.hunks {
                let tokens = hunk.tokens(syntax)
                for line in hunk.lines { byLine[Key(id: line.id, text: line.text)] = tokens[line.id] }
            }
        }

        public func tokens(of line: Line) -> [Syntax.Token] { byLine[Key(id: line.id, text: line.text)] ?? [] }
    }
}

extension FileDiff.Hunk {
    /// Removed lines beside the added ones that follow them.
    public var pairs: [FileDiff.Pair] {
        var pairs: [FileDiff.Pair] = []
        var (removed, added): ([FileDiff.Line], [FileDiff.Line]) = ([], [])
        func flush() {
            for index in 0..<max(removed.count, added.count) {
                let old = index < removed.count ? removed[index] : nil, new = index < added.count ? added[index] : nil
                pairs.append(FileDiff.Pair(id: (old ?? new)?.id ?? 0, old: old, new: new))
            }
            (removed, added) = ([], [])
        }
        for line in lines {
            switch line.kind {
            case .removed:
                if !added.isEmpty { flush() }
                removed.append(line)
            case .added: added.append(line)
            case .same:
                flush()
                pairs.append(FileDiff.Pair(id: line.id, old: line, new: line))
            }
        }
        flush()
        return pairs
    }

    /// Marks what changed inside of a line, where the old and the new one have enough in common.
    mutating func markEdits() {
        var index = Dictionary(uniqueKeysWithValues: lines.indices.map { (lines[$0].id, $0) })
        for pair in pairs where pair.old?.id != pair.new?.id {
            guard let old = pair.old, let new = pair.new else { continue }
            let (a, b) = (Array(old.text.utf16), Array(new.text.utf16))
            guard a.count < 1000, b.count < 1000 else { continue }
            var start = 0, end = 0
            while start < min(a.count, b.count), a[start] == b[start] { start += 1 }
            while end < min(a.count, b.count) - start, a[a.count - 1 - end] == b[b.count - 1 - end] { end += 1 }
            // Never inside of a character that takes two units.
            if start > 0, UTF16.isLeadSurrogate(a[start - 1]) { start -= 1 }
            if end > 0, UTF16.isTrailSurrogate(a[a.count - end]) { end -= 1 }
            guard (start + end) * 3 >= max(a.count, b.count) else { continue }
            if let at = index.removeValue(forKey: old.id) { lines[at].edited = start..<(a.count - end) }
            if let at = index.removeValue(forKey: new.id) { lines[at].edited = start..<(b.count - end) }
        }
    }
}

extension FileDiff.Hunk {
    /// Colors by line id. Each side is read as one text, so that a comment over several lines stays one.
    public func tokens(_ syntax: Syntax) -> [Int: [Syntax.Token]] {
        var found: [Int: [Syntax.Token]] = [:]
        for side in [FileDiff.Side.old, .new] {
            let lines = lines.filter { $0.kind == .same || $0.side == side }
            var starts: [Int] = [], length = 0
            for line in lines {
                starts.append(length)
                length += line.text.utf16.count + 1
            }
            var at = 0
            for token in syntax.tokens(in: lines.map(\.text).joined(separator: "\n")) {
                while at + 1 < lines.count, starts[at + 1] <= token.range.location { at += 1 }
                var index = at
                while index < lines.count, starts[index] < token.range.upperBound {
                    let from = max(token.range.location - starts[index], 0)
                    let to = min(token.range.upperBound - starts[index], lines[index].text.utf16.count)
                    // The new side comes last and owns the lines that both have.
                    if from < to, lines[index].kind != .same || side == .new {
                        found[lines[index].id, default: []].append(Syntax.Token(range: NSRange(location: from, length: to - from), kind: token.kind))
                    }
                    index += 1
                }
            }
        }
        return found
    }
}
