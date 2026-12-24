import Foundation

/// The block structure of an agent's Markdown. Emphasis, links and inline code inside a block are left to the view's
/// own inline parser. Written for text that is still arriving: an open code fence is already a code block.
public enum MarkdownBlock: Equatable, Sendable {
    case heading(level: Int, text: String)
    case paragraph(String)
    /// `marker` is "•", the number as written, or a box for a task ("☐", "☑"); `depth` counts nesting.
    case listItem(marker: String, depth: Int, text: String)
    case quote(String)
    case code(language: String, text: String)
    case rule
    /// Every row has as many cells as the header.
    case table(header: [String], alignments: [Alignment], rows: [[String]])

    public enum Alignment: Equatable, Sendable { case leading, center, trailing }

    public static func parse(_ source: String) -> [MarkdownBlock] {
        var blocks: [MarkdownBlock] = []
        var paragraph: [Substring] = []
        var quote: [String] = []
        var isInTable = false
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
            if case .table(let header, let alignments, var rows)? = blocks.last, isInTable, startsTableRow(text) {
                let cells = cells(text).prefix(header.count)
                rows.append(cells + Array(repeating: "", count: header.count - cells.count))
                blocks[blocks.count - 1] = .table(header: header, alignments: alignments, rows: rows)
                continue
            }
            isInTable = false
            if text.isEmpty {
                flush()
            } else if let last = paragraph.last, let alignments = tableDelimiter(text), cells(last).count == alignments.count {
                // The header looked like the last line of a paragraph until its delimiter row arrived.
                paragraph.removeLast()
                flush()
                blocks.append(.table(header: cells(last), alignments: alignments, rows: []))
                isInTable = true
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

    /// A table goes on until a line that starts another kind of block.
    private static func startsTableRow(_ text: Substring) -> Bool {
        !text.isEmpty && text.first != ">" && !text.hasPrefix("```") && !text.hasPrefix("~~~")
            && heading(text) == nil && !isRule(text) && listItem(text) == nil
    }

    /// "| --- | :-: |", or nil when the line is not a delimiter row.
    private static func tableDelimiter(_ text: Substring) -> [Alignment]? {
        guard text.contains("|"), text.allSatisfy({ "|-: \t".contains($0) }) else { return nil }
        var alignments: [Alignment] = []
        for cell in cells(text) {
            let dashes = cell.drop(while: { $0 == ":" }).prefix(while: { $0 == "-" })
            let left = cell.hasPrefix(":"), right = cell.hasSuffix(":")
            guard !dashes.isEmpty, cell.count == dashes.count + (left ? 1 : 0) + (right ? 1 : 0) else { return nil }
            alignments.append(right ? (left ? .center : .trailing) : .leading)
        }
        return alignments
    }

    /// The cells of a table row. A pipe inside a cell is written "\|".
    private static func cells(_ line: Substring) -> [String] {
        var cells = [""]
        var isEscaped = false
        for character in line.trimmingCharacters(in: .whitespaces) {
            if character == "|", !isEscaped {
                cells.append("")
            } else {
                if character == "|" { cells[cells.count - 1].removeLast() }
                cells[cells.count - 1].append(character)
            }
            isEscaped = character == "\\" && !isEscaped
        }
        // The pipes around a row are optional.
        if cells.count > 1, cells.first == "" { cells.removeFirst() }
        if cells.count > 1, cells.last == "" { cells.removeLast() }
        return cells.map { $0.trimmingCharacters(in: .whitespaces) }
    }

    private static func listItem(_ text: Substring) -> (String, String)? {
        if let mark = text.first, "-*+".contains(mark), text.dropFirst().first == " " {
            let item = text.dropFirst(2).trimmingCharacters(in: .whitespaces)
            switch item.prefix(4).lowercased() {
            case "[ ] ": return ("☐", String(item.dropFirst(4)))
            case "[x] ": return ("☑", String(item.dropFirst(4)))
            default: return ("•", item)
            }
        }
        let digits = text.prefix(while: \.isNumber)
        let rest = text.dropFirst(digits.count)
        guard (1...9).contains(digits.count), let end = rest.first, end == "." || end == ")", rest.dropFirst().first == " " else { return nil }
        return ("\(digits)\(end)", rest.dropFirst(2).trimmingCharacters(in: .whitespaces))
    }
}
