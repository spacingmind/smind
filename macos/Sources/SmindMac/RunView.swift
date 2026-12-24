import SmindKit
import SwiftUI

/// One turn: the prompt, what the agent did, and what it waits for.
struct RunView: View {
    @Environment(AppModel.self) private var app
    let run: RunEntry
    @AppStorage("toolDetail") private var detail = ToolDetail.auto
    @State private var isHovered = false

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(run.prompt)
                .textSelection(.enabled)
                .padding(.horizontal, 12)
                .padding(.vertical, 8)
                .background(.tint.opacity(0.14), in: .rect(cornerRadius: 12))
                .frame(maxWidth: .infinity, alignment: .trailing)
            if !run.attachments.isEmpty {
                SentAttachments(chat: app.chat, run: run)
                    .frame(maxWidth: .infinity, alignment: .trailing)
            }
            if run.isTruncated {
                Text("The oldest part of this turn is left out because it is very long.")
                    .font(.callout)
                    .foregroundStyle(.secondary)
            }
            ForEach(TimelineGroup.fold(run.items, detail, isRunning: run.isRunning)) { group in
                switch group {
                case .item(let item): TimelineRow(run: run, item: item)
                case .tools(let items): ToolGroupRow(run: run, items: items)
                }
            }
            ForEach(run.pendingPermissions) { PermissionCard(run: run, request: $0) }
            ForEach(run.pendingQuestions) { QuestionCard(run: run, pending: $0) }
            footer
            if !run.isRunning, !run.isLoading { TurnActions(run: run, isVisible: isHovered) }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .contentShape(.rect)
        .onHover { isHovered = $0 }
    }

    @ViewBuilder private var footer: some View {
        if run.isRunning {
            if run.pendingPermissions.isEmpty, run.pendingQuestions.isEmpty { ProgressView().controlSize(.small) }
        } else if run.isLoading, run.items.isEmpty {
            ProgressView().controlSize(.small)
        } else if run.status == .stopped {
            Label("Stopped", systemImage: "stop.circle").foregroundStyle(.secondary)
        } else if run.status == .interrupted {
            Label("Interrupted by a daemon restart", systemImage: "bolt.slash").foregroundStyle(.secondary)
        } else if let error = run.error {
            Label(error, systemImage: "xmark.octagon")
                .foregroundStyle(.red)
                .textSelection(.enabled)
        }
    }
}

private struct TimelineRow: View {
    let run: RunEntry
    let item: TimelineItem

    var body: some View {
        switch item.kind {
        case .assistant(let text): MarkdownView(source: text)
        case .user(let text):
            Text(text)
                .foregroundStyle(.secondary)
                .textSelection(.enabled)
        case .thinking(let text): ThinkingRow(text: text)
        case .tool(let call): ToolRow(run: run, call: call)
        case .plan(let entries): PlanRow(entries: entries)
        case .note(let text):
            Text(text)
                .font(.callout)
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
        .font(.callout)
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
                    case "completed": Image(systemName: "checkmark.circle.fill").foregroundStyle(.green)
                    case "in_progress": Image(systemName: "circle.dotted").foregroundStyle(.tint)
                    default: Image(systemName: "circle").foregroundStyle(.secondary)
                    }
                }
            }
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(.background.secondary, in: .rect(cornerRadius: 10))
    }
}
