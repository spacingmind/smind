import Foundation

extension StringProtocol {
    /// Its lines, whichever way they end. Swift takes "\r\n" for one character, which a split at "\n" does not see.
    public var textLines: [SubSequence] { split(omittingEmptySubsequences: false) { $0 == "\n" || $0 == "\r\n" } }
}

/// As much of a long text as can be laid out without freezing the window, and what it leaves out.
public struct TextExcerpt: Equatable, Sendable {
    public static let mostCharacters = 60_000
    static let longestLine = 2000

    public var lines: [String]
    /// The text goes on after this, or before it when it was read from the end.
    public var isCut: Bool
    /// The ends of these many lines are missing.
    public var cutLines: Int

    public init(_ text: String, fromEnd: Bool = false) {
        let part = fromEnd ? text.suffix(Self.mostCharacters) : text.prefix(Self.mostCharacters)
        isCut = part.startIndex != text.startIndex || part.endIndex != text.endIndex
        var cut = 0
        lines = part.textLines.map { line in
            let start = line.prefix(Self.longestLine)
            if start.endIndex != line.endIndex { cut += 1 }
            return String(start)
        }
        cutLines = cut
    }
}

extension NSString {
    /// Where a line starts, in UTF-16 units. A number past the end gives the end.
    public func start(ofLine line: Int) -> Int {
        var at = 0, number = 1
        while number < line, at < length {
            at = NSMaxRange(lineRange(for: NSRange(location: at, length: 0)))
            number += 1
        }
        return at
    }
}
