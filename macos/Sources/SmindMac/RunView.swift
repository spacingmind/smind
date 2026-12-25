import AppKit
import SmindKit
import SwiftUI

/// One turn: the prompt, what the agent did, and what it waits for.
struct RunView: View {
    @Environment(AppModel.self) private var app
    let run: RunEntry
    @AppStorage("toolDetail") private var detail = ToolDetail.auto
    @State private var isHovered = false
    @Environment(\.soughtText) private var sought

    var body: some View {
        VStack(alignment: .leading, spacing: Look.room(12)) {
            if run.summary.origin == "child_event" { ChildUpdateView(prompt: run.prompt) } else {
                Text(AttributedString(run.prompt).marking(sought))
                    .textSelection(.enabled)
                    .padding(.horizontal, 12)
                    .padding(.vertical, 8)
                    .background(.tint.opacity(0.14), in: .rect(cornerRadius: 12))
                    .frame(maxWidth: .infinity, alignment: .trailing)
                    .accessibilityElement(children: .contain)
                    .accessibilityLabel("Your message")
            }
            if !run.attachments.isEmpty {
                SentAttachments(chat: app.chat, run: run)
                    .frame(maxWidth: .infinity, alignment: .trailing)
            }
            if run.isTruncated {
                Text("The oldest part of this turn is left out because it is very long.")
                    .font(.content(.callout))
                    .foregroundStyle(.secondary)
            }
            ForEach(TimelineGroup.fold(run.items, detail, isRunning: run.isRunning)) { group in
                Group {
                    switch group {
                    case .item(let item): TimelineRow(run: run, item: item)
                    case .tools(let items): ToolGroupRow(run: run, items: items)
                    }
                }
                .id(RowID(runID: run.id, itemID: group.id))
            }
            ForEach(run.pendingPermissions) { PermissionCard(run: run, request: $0) }
            ForEach(run.pendingQuestions) { QuestionCard(run: run, pending: $0) }
            footer
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .contain)
        .accessibilityLabel("Turn")
        .contentShape(.rect)
        .onHover { isHovered = $0 }
        // Beside its text, which has the system's menu.
        .contextMenu { if !run.isRunning { TurnMenu(run: run) } else { Button("Copy Prompt") { NSPasteboard.general.copy(run.prompt) } } }
    }

    @ViewBuilder private var footer: some View {
        if run.isRunning {
            if run.pendingPermissions.isEmpty, run.pendingQuestions.isEmpty { ProgressView().controlSize(.small) }
        } else if run.isLoading, run.items.isEmpty {
            ProgressView().controlSize(.small)
        } else {
            if run.error != nil { FailureBox(run: run) }
            RunFooter(run: run, isVisible: isHovered)
        }
    }
}

/// A row's place in the whole chat, for scrolling to it.
struct RowID: Hashable {
    var runID: String
    var itemID: Int
}

private struct TimelineRow: View {
    let run: RunEntry
    let item: TimelineItem
    @Environment(\.soughtText) private var sought

    var body: some View {
        switch item.kind {
        case .assistant(let text): MarkdownView(source: text)
        case .user(let text):
            Text(AttributedString(text).marking(sought))
                .foregroundStyle(.secondary)
                .textSelection(.enabled)
        case .thinking(let text): ThinkingRow(text: text)
        case .tool(let call): ToolRow(run: run, call: call)
        case .plan(let entries): PlanRow(entries: entries)
        case .note(let text):
            Text(AttributedString(text).marking(sought))
                .font(.content(.callout))
                .foregroundStyle(.secondary)
        }
    }
}

private struct ThinkingRow: View {
    let text: String
    @State private var isOpen = false

    var body: some View {
        DisclosureGroup("Thinking", isExpanded: $isOpen) {
            Text(text)
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.top, 4)
        }
        .font(.content(.callout))
        .foregroundStyle(.secondary)
    }
}

private struct PlanRow: View {
    let entries: [PlanEntry]

    var body: some View {
        VStack(alignment: .leading, spacing: 5) {
            ForEach(Array(entries.enumerated()), id: \.offset) { _, entry in
                Label {
                    Text(entry.text).strikethrough(entry.status == "completed")
                } icon: {
                    switch entry.status {
                    case "completed": Image(systemName: "checkmark.circle.fill").accessibilityLabel("Done").foregroundStyle(.fine)
                    case "in_progress": Image(systemName: "circle.dotted").accessibilityLabel("Now").foregroundStyle(.tint)
                    default: Image(systemName: "circle").accessibilityLabel("Later").foregroundStyle(.secondary)
                    }
                }
            }
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(.background.secondary, in: .rect(cornerRadius: 10))
    }
}
