import SmindKit
import SwiftUI

/// One turn: the prompt, what the agent did, and what it waits for.
struct RunView: View {
    @Environment(AppModel.self) private var app
    let run: RunEntry

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(run.prompt)
                .textSelection(.enabled)
                .padding(.horizontal, 12)
                .padding(.vertical, 8)
                .background(.tint.opacity(0.14), in: .rect(cornerRadius: 12))
                .frame(maxWidth: .infinity, alignment: .trailing)
            if run.isTruncated {
                Text("The oldest part of this turn is left out because it is very long.")
                    .font(.callout)
                    .foregroundStyle(.secondary)
            }
            ForEach(run.items) { TimelineRow(item: $0) }
            ForEach(run.pendingPermissions) { PermissionCard(run: run, request: $0) }
            if run.hasPendingQuestion {
                Label("The agent has a question. Answer it in the sMind app.", systemImage: "questionmark.bubble")
                    .foregroundStyle(.orange)
            }
            footer
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    @ViewBuilder private var footer: some View {
        if run.isRunning {
            if run.pendingPermissions.isEmpty { ProgressView().controlSize(.small) }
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
    let item: TimelineItem

    var body: some View {
        switch item.kind {
        case .assistant(let text): MarkdownView(source: text)
        case .user(let text):
            Text(text)
                .foregroundStyle(.secondary)
                .textSelection(.enabled)
        case .thinking(let text): ThinkingRow(text: text)
        case .tool(let call): ToolRow(call: call)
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

private struct ToolRow: View {
    /// A tool can return megabytes, and laying that out would freeze the window.
    static let shownCharacters = 6000

    let call: ToolCall
    @State private var isOpen = false

    var body: some View {
        DisclosureGroup(isExpanded: $isOpen) {
            VStack(alignment: .leading, spacing: 8) {
                if let input = call.input { block("Input", input) }
                if let result = call.result { block("Result", result) }
            }
            .padding(.top, 4)
        } label: {
            HStack(spacing: 6) {
                icon.frame(width: 16)
                Text(call.headline)
                    .font(.callout.monospaced())
                    .lineLimit(1)
                    .truncationMode(.middle)
            }
        }
    }

    @ViewBuilder private var icon: some View {
        switch call.status {
        case "success": Image(systemName: "checkmark").foregroundStyle(.green).accessibilityLabel("Done")
        case "failure": Image(systemName: "xmark").foregroundStyle(.red).accessibilityLabel("Failed")
        default: ProgressView().controlSize(.mini).accessibilityLabel("Running")
        }
    }

    private func block(_ title: String, _ value: JSONValue) -> some View {
        let text = value.displayText
        let shown = text.prefix(Self.shownCharacters)
        return VStack(alignment: .leading, spacing: 3) {
            Text(title).font(.caption).foregroundStyle(.secondary)
            CodeBlock(text: String(shown))
            if shown.endIndex != text.endIndex {
                Text("Only the start is shown.").font(.caption).foregroundStyle(.secondary)
            }
        }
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

private struct PermissionCard: View {
    @Environment(AppModel.self) private var app
    let run: RunEntry
    let request: PendingPermission
    @State private var isAnswering = false

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Label("Permission needed", systemImage: "hand.raised.fill")
                .font(.headline)
                .foregroundStyle(.orange)
            Text(request.summary)
                .font(.callout.monospaced())
                .textSelection(.enabled)
            HStack {
                ForEach(request.options) { option in
                    Button(option.label, role: option.allows ? nil : .destructive) { answer(option) }
                }
            }
            .disabled(isAnswering)
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(.orange.opacity(0.1), in: .rect(cornerRadius: 12))
        .overlay { RoundedRectangle(cornerRadius: 12).strokeBorder(.orange.opacity(0.35)) }
    }

    private func answer(_ option: PermissionOption) {
        isAnswering = true
        Task {
            await app.chat.answer(request, with: option, in: run)
            isAnswering = false
        }
    }
}
