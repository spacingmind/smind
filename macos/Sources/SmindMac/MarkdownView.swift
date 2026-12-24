import SmindKit
import SwiftUI

struct MarkdownView: View {
    let source: String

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
                .font(level == 1 ? .title2.bold() : level == 2 ? .title3.bold() : .headline)
                .padding(.top, 4)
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
        case .code(_, let text): CodeBlock(text: text)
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
        return (try? AttributedString(markdown: text, options: options)) ?? AttributedString(text)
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

struct CodeBlock: View {
    let text: String

    var body: some View {
        ScrollView(.horizontal) {
            Text(text)
                .font(.callout.monospaced())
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
