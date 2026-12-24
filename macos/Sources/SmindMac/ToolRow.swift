import SmindKit
import SwiftUI

/// One tool call: what it does in one line, and on a click what went in and came out.
struct ToolRow: View {
    let run: RunEntry
    let call: ToolCall
    @AppStorage(InterfaceMode.key) private var mode = InterfaceMode.coding
    @State private var isOpen = false

    var body: some View {
        if mode == .office, call.intent == .command || call.intent == .edit { PlainToolRow(call: call) } else { full }
    }

    private var full: some View {
        DisclosureGroup(isExpanded: $isOpen) {
            // Built only when open: a turn can hold hundreds of calls.
            if isOpen { ToolBody(run: run, call: call).padding(.top, 4) }
        } label: {
            HStack(spacing: 6) {
                ToolStatus(status: call.status)
                Image(systemName: call.symbol).foregroundStyle(.secondary).frame(width: 16).accessibilityLabel(call.kindName)
                Text(call.headline.textLines.first.map(String.init) ?? "")
                    .font(.code(.callout))
                    .lineLimit(1)
                    .truncationMode(.middle)
                    .help(call.headline)
                if let hits = call.hits {
                    Text(hits == 1 ? "1 result" : "\(hits) results").font(.ui(.caption)).foregroundStyle(.secondary).fixedSize()
                }
            }
        }
    }
}

/// A command or an edit without its code, for those who do not read it. Why one failed still shows.
private struct PlainToolRow: View {
    @Environment(AppModel.self) private var app
    let call: ToolCall

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 6) {
                ToolStatus(status: call.status)
                Image(systemName: call.symbol).foregroundStyle(.secondary).frame(width: 16).accessibilityHidden(true)
                if let path = file {
                    Button(call.plainTitle) { app.openFile(path) }.buttonStyle(.link)
                } else {
                    Text(call.plainTitle)
                }
            }
            if call.status == "failure", let line = call.output.textLines.last(where: { !$0.allSatisfy(\.isWhitespace) }) {
                Text(String(line)).font(.ui(.callout)).foregroundStyle(.trouble).lineLimit(2).padding(.leading, 44).help(call.output)
            }
        }
        .font(.ui(.callout))
    }

    /// Only a file of the task can open.
    private var file: String? {
        guard let path = call.filePath, call.intent == .edit else { return nil }
        guard path.hasPrefix("/") else { return path }
        guard let root = app.selectedTask?.worktreePath, path.hasPrefix(root + "/") else { return nil }
        return String(path.dropFirst(root.count + 1))
    }
}

/// Several calls in a row, folded. A failed one always shows.
struct ToolGroupRow: View {
    let run: RunEntry
    let items: [TimelineItem]
    @State private var isOpen = false

    var body: some View {
        let calls = items.compactMap { item -> ToolCall? in if case .tool(let call) = item.kind { call } else { nil } }
        let failed = calls.count { $0.status == "failure" }
        DisclosureGroup(isExpanded: $isOpen) {
            if isOpen {
                VStack(alignment: .leading, spacing: 8) {
                    ForEach(calls, id: \.callID) { ToolRow(run: run, call: $0) }
                }
                .padding(.top, 6)
            }
        } label: {
            HStack(spacing: 6) {
                ToolStatus(status: calls.contains { $0.status == "running" } ? "running" : failed > 0 ? "failure" : "success")
                Text("\(calls.count) tool calls")
                if failed > 0 { Text("\(failed) failed").foregroundStyle(.trouble) }
                Text(summary(of: calls)).foregroundStyle(.secondary).lineLimit(1)
            }
            .font(.ui(.callout))
        }
    }

    /// "5 commands, 2 edits", the most frequent first.
    private func summary(of calls: [ToolCall]) -> String {
        var counts: [(name: String, count: Int)] = []
        for call in calls {
            if let at = counts.firstIndex(where: { $0.name == call.kindName }) { counts[at].count += 1 } else { counts.append((call.kindName, 1)) }
        }
        return counts.sorted { $0.count > $1.count }
            .map { "\($0.count) \($0.name.lowercased())" + ($0.count == 1 ? "" : $0.name.hasSuffix("ch") ? "es" : "s") }
            .joined(separator: ", ")
    }
}

private struct ToolStatus: View {
    let status: String

    var body: some View {
        Group {
            switch status {
            case "success": Image(systemName: "checkmark").foregroundStyle(.fine).accessibilityLabel("Done")
            case "failure": Image(systemName: "xmark").foregroundStyle(.trouble).accessibilityLabel("Failed")
            default: ProgressView().controlSize(.mini).accessibilityLabel("Running")
            }
        }
        .frame(width: 16)
    }
}

private extension ToolCall {
    var plainTitle: String {
        if intent == .command { return status == "running" ? "Runs a command" : "Ran a command" }
        let name = filePath.map { ($0 as NSString).lastPathComponent } ?? "a file"
        return status == "running" ? "Edits \(name)" : "Edited \(name)"
    }

    var symbol: String {
        switch intent {
        case .command: "terminal"
        case .read: "doc.text"
        case .edit: "pencil"
        case .search: "magnifyingglass"
        case .fetch: "globe"
        case .other: "wrench.and.screwdriver"
        }
    }

    var kindName: String {
        switch intent {
        case .command: "Command"
        case .read: "Read"
        case .edit: "Edit"
        case .search: "Search"
        case .fetch: "Fetch"
        case .other: "Tool"
        }
    }
}

private struct ToolBody: View {
    @Environment(AppModel.self) private var app
    let run: RunEntry
    let call: ToolCall

    var body: some View {
        let output = call.output
        VStack(alignment: .leading, spacing: 8) {
            switch call.intent {
            case .command where call.command != nil:
                CodeBlock(text: call.command ?? "", language: "sh")
                ForEach(call.heredocs, id: \.self) { heredoc in
                    HeredocView(heredoc: heredoc) { try await app.chat.reveal(heredoc, of: call, in: run) }
                }
                // An error is most often at the end.
                if !output.isEmpty { LongText(text: output, showsEnd: call.status == "failure") }
            case .edit where call.diff != nil:
                let diff = TextExcerpt(call.diff ?? "")
                DiffText(text: diff.lines.joined(separator: "\n"))
                if diff.isCut || diff.cutLines > 0 { Text("Only a part is shown. The changes panel has all of it.").font(.ui(.caption)).foregroundStyle(.secondary) }
                if call.status == "failure", !output.isEmpty { LongText(text: output, showsEnd: true) }
            case .read where !output.isEmpty && call.status != "failure":
                LongText(text: output, firstLine: call.firstLine)
            case .search where !output.isEmpty, .fetch where !output.isEmpty:
                LongText(text: output)
            default:
                if let input = call.input, input != .null { titled("Input", input.displayText) }
                if !output.isEmpty { titled("Result", output) }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func titled(_ title: String, _ text: String) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(title).font(.ui(.caption)).foregroundStyle(.secondary)
            LongText(text: text)
        }
    }
}

/// Output of any length: a few lines, and more on request. A tool can return megabytes, and laying all of that out would
/// freeze the window, so there is an end to "more".
private struct LongText: View {
    private static let fewLines = 12

    let text: String
    var firstLine: Int?
    var showsEnd = false
    @State private var showsAll = false

    var body: some View {
        let excerpt = TextExcerpt(text, fromEnd: showsEnd)
        let lines = excerpt.lines
        let isLong = lines.count > Self.fewLines + 4
        let shown = !isLong || showsAll ? lines[...] : showsEnd ? lines.suffix(Self.fewLines) : lines.prefix(Self.fewLines)
        VStack(alignment: .leading, spacing: 3) {
            ScrollView([.horizontal, .vertical]) {
                HStack(alignment: .top, spacing: 12) {
                    if let firstLine {
                        Text((0..<shown.count).map { String(firstLine + $0) }.joined(separator: "\n"))
                            .foregroundStyle(.tertiary)
                            .multilineTextAlignment(.trailing)
                            .accessibilityHidden(true)
                    }
                    Text(shown.joined(separator: "\n")).textSelection(.enabled)
                }
                .font(.code(.callout))
                .fixedSize()
                .padding(10)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .frame(maxHeight: showsAll ? 420 : 260)
            .background(.background.secondary, in: .rect(cornerRadius: 8))
            .overlay { RoundedRectangle(cornerRadius: 8).strokeBorder(.separator) }
            HStack {
                if isLong {
                    Button(showsAll ? "Show Less" : "Show All \(lines.count) Lines") { showsAll.toggle() }.buttonStyle(.link)
                }
                if excerpt.isCut { Text(showsEnd ? "Only the end is shown." : "Only the start is shown.").foregroundStyle(.secondary) }
                if excerpt.cutLines > 0 { Text("The ends of very long lines are left out.").foregroundStyle(.secondary) }
                if excerpt.isCut || excerpt.cutLines > 0 { Button("Copy All") { NSPasteboard.general.copy(text) }.buttonStyle(.link) }
            }
            .font(.ui(.caption))
        }
    }
}
