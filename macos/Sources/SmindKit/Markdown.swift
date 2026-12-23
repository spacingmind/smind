import Foundation

/// The block structure of an agent's Markdown. Emphasis, links and inline code inside a block are left to the view's
/// own inline parser. Written for text that is still arriving: an open code fence is already a code block.
public enum MarkdownBlock: Equatable, Sendable {
    case heading(level: Int, text: String)
    case paragraph(String)
    /// `marker` is "•" or the number as written; `depth` counts nesting.
    case listItem(marker: String, depth: Int, text: String)
    case quote(String)
    case code(language: String, text: String)
    case rule

    public static func parse(_ source: String) -> [MarkdownBlock] {
        var blocks: [MarkdownBlock] = []
        var paragraph: [Substring] = []
        var quote: [String] = []
        var fence: (mark: Character, count: Int, indent: Int, language: String, lines: [Substring])?

        func flush() {
            if !paragraph.isEmpty { blocks.append(.paragraph(paragraph.joined(separator: "\n"))) }
            if !quote.isEmpty { blocks.append(.quote(quote.joined(separator: "\n"))) }
            paragraph = []
            quote = []
        }

        // Swift reads "\r\n" as one character, which a split on "\n" would miss.
        let source = source.replacingOccurrences(of: "\r\n", with: "\n")
        for line in source.split(separator: "\n", omittingEmptySubsequences: false) {
            let indent = line.prefix(while: { $0 == " " }).count
            let text = line.dropFirst(indent)
            if var open = fence {
                let run = text.prefix(while: { $0 == open.mark }).count
                if run >= open.count, text.dropFirst(run).allSatisfy(\.isWhitespace) {
                    blocks.append(.code(language: open.language, text: open.lines.joined(separator: "\n")))
                    fence = nil
                } else {
                    open.lines.append(line.dropFirst(min(indent, open.indent)))
                    fence = open
                }
                continue
            }
            if let mark = text.first, mark == "`" || mark == "~" {
                let run = text.prefix(while: { $0 == mark }).count
                let info = text.dropFirst(run)
                if run >= 3, !(mark == "`" && info.contains("`")) {
                    flush()
                    let language = info.split(separator: " ").first.map(String.init) ?? ""
                    fence = (mark, run, indent, language, [])
                    continue
                }
            }
            if text.isEmpty {
                flush()
            } else if text.first == ">" {
                if !paragraph.isEmpty { flush() }
                let rest = text.dropFirst()
                quote.append(String(rest.first == " " ? rest.dropFirst() : rest))
            } else if let heading = heading(text) {
                flush()
                blocks.append(heading)
            } else if isRule(text) {
                flush()
                blocks.append(.rule)
            } else if let (marker, item) = listItem(text) {
                flush()
                blocks.append(.listItem(marker: marker, depth: indent / 2, text: item))
            } else if indent >= 2, paragraph.isEmpty, quote.isEmpty, case .listItem(let marker, let depth, let old)? = blocks.last {
                blocks[blocks.count - 1] = .listItem(marker: marker, depth: depth, text: old + "\n" + text)
            } else {
                if !quote.isEmpty { flush() }
                paragraph.append(text)
            }
        }
        flush()
        if let open = fence { blocks.append(.code(language: open.language, text: open.lines.joined(separator: "\n"))) }
        return blocks
    }

    private static func heading(_ text: Substring) -> MarkdownBlock? {
        let level = text.prefix(while: { $0 == "#" }).count
        let rest = text.dropFirst(level)
        guard (1...6).contains(level), rest.first == " " else { return nil }
        return .heading(level: level, text: rest.trimmingCharacters(in: .whitespaces))
    }

    private static func isRule(_ text: Substring) -> Bool {
        let marks = text.filter { !$0.isWhitespace }
        guard marks.count >= 3, let first = marks.first, "-*_".contains(first) else { return false }
        return marks.allSatisfy { $0 == first }
    }

    private static func listItem(_ text: Substring) -> (String, String)? {
        if let mark = text.first, "-*+".contains(mark), text.dropFirst().first == " " {
            return ("•", text.dropFirst(2).trimmingCharacters(in: .whitespaces))
        }
        let digits = text.prefix(while: \.isNumber)
        let rest = text.dropFirst(digits.count)
        guard (1...9).contains(digits.count), let end = rest.first, end == "." || end == ")", rest.dropFirst().first == " " else { return nil }
        return ("\(digits)\(end)", rest.dropFirst(2).trimmingCharacters(in: .whitespaces))
    }
}
