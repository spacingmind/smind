import SmindKit
import SwiftUI

struct MarkdownView: View {
    let source: String
    @Environment(\.soughtText) private var sought

    var body: some View {
        VStack(alignment: .leading, spacing: 9) {
            // Blocks only ever grow at the end while text streams in, so their position identifies them.
            ForEach(Array(MarkdownBlock.parse(source).enumerated()), id: \.offset) { _, block in view(block) }
        }
        .textSelection(.enabled)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    @ViewBuilder private func view(_ block: MarkdownBlock) -> some View {
        switch block {
        case .heading(let level, let text):
            Text(inline(text))
                .font(level == 1 ? .content(.title2).bold() : level == 2 ? .content(.title3).bold() : .content(.headline))
                .padding(.top, 4)
                .accessibilityAddTraits(.isHeader)
        case .paragraph(let text): Text(inline(text)).lineSpacing(3)
        case .listItem(let marker, let depth, let text):
            HStack(alignment: .firstTextBaseline, spacing: 7) {
                Text(marker).foregroundStyle(.secondary).monospacedDigit()
                Text(inline(text)).lineSpacing(3)
            }
            .padding(.leading, CGFloat(min(depth, 6)) * 18)
        case .quote(let text):
            Text(inline(text))
                .foregroundStyle(.secondary)
                .padding(.leading, 11)
                .overlay(alignment: .leading) { Capsule().fill(.separator).frame(width: 3) }
        case .code(let language, let text): CodeBlock(text: text, language: language)
        case .rule: Divider()
        case .table(let header, let alignments, let rows): table(header, alignments, rows)
        }
    }

    private func table(_ header: [String], _ alignments: [MarkdownBlock.Alignment], _ rows: [[String]]) -> some View {
        Grid(alignment: .topLeading, horizontalSpacing: 18, verticalSpacing: 7) {
            GridRow {
                ForEach(Array(header.enumerated()), id: \.offset) { column, text in
                    cell(text, alignments[column])
                        .bold()
                        .gridColumnAlignment(alignments[column].horizontal)
                }
            }
            ForEach(Array(rows.enumerated()), id: \.offset) { _, row in
                Divider()
                GridRow {
                    ForEach(Array(row.enumerated()), id: \.offset) { column, text in cell(text, alignments[column]) }
                }
            }
        }
        .padding(10)
        .overlay { RoundedRectangle(cornerRadius: 8).strokeBorder(.separator) }
    }

    private func cell(_ text: String, _ alignment: MarkdownBlock.Alignment) -> some View {
        Text(inline(text)).multilineTextAlignment(alignment.text)
    }

    private func inline(_ text: String) -> AttributedString {
        let options = AttributedString.MarkdownParsingOptions(interpretedSyntax: .inlineOnlyPreservingWhitespace)
        return ((try? AttributedString(markdown: text, options: options)) ?? AttributedString(text)).marking(sought)
    }
}

private extension MarkdownBlock.Alignment {
    var horizontal: HorizontalAlignment {
        switch self {
        case .leading: .leading
        case .center: .center
        case .trailing: .trailing
        }
    }

    var text: TextAlignment {
        switch self {
        case .leading: .leading
        case .center: .center
        case .trailing: .trailing
        }
    }
}

extension EnvironmentValues {
    /// What the user searches for. Views mark it where it occurs.
    @Entry var soughtText = ""
}

extension AttributedString {
    func marking(_ sought: String) -> AttributedString {
        guard !sought.isEmpty else { return self }
        var marked = self
        let text = String(characters)
        for range in ChatFind.ranges(of: sought, in: text) {
            let start = marked.index(marked.startIndex, offsetByCharacters: text.distance(from: text.startIndex, to: range.lowerBound))
            let end = marked.index(start, offsetByCharacters: text.distance(from: range.lowerBound, to: range.upperBound))
            marked[start..<end].backgroundColor = .yellow.opacity(0.45)
        }
        return marked
    }

    /// Code in color. A very long one stays plain, since it would hold up the window.
    @MainActor init(code: String, language: String) {
        self.init(code)
        guard code.utf16.count <= 60_000, let syntax = Syntax(language: language) else { return }
        let colored = NSMutableAttributedString(string: code)
        for token in syntax.tokens(in: code) { colored.addAttribute(.foregroundColor, value: token.kind.color, range: token.range) }
        self = AttributedString(colored)
    }
}

extension Syntax.Kind {
    /// System colors, so that they suit light and dark, or those of the user's theme.
    @MainActor var color: NSColor {
        switch self {
        case .comment: Look.color("syntax-comment", .secondaryLabelColor)
        case .string: Look.color("syntax-string", .systemRed)
        case .number: Look.color("syntax-number", .systemBlue)
        case .keyword: Look.color("syntax-keyword", .systemPink)
        case .type: Look.color("syntax-type", .systemTeal)
        case .function: Look.color("syntax-function", .systemIndigo)
        case .property: Look.color("syntax-attr", .systemBrown)
        }
    }
}

struct CodeBlock: View {
    let text: String
    var language = ""
    @Environment(\.soughtText) private var sought

    var body: some View {
        ScrollView(.horizontal) {
            Text(AttributedString(code: text, language: language).marking(sought))
                .font(.code(.callout))
                .textSelection(.enabled)
                .fixedSize(horizontal: true, vertical: true)
                .padding(10)
        }
        .scrollIndicators(.automatic)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(.background.secondary, in: .rect(cornerRadius: 8))
        .overlay { RoundedRectangle(cornerRadius: 8).strokeBorder(.separator) }
    }
}
