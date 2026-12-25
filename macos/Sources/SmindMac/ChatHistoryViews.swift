import SmindKit
import SwiftUI

/// Says that the agent goes on from a summary of the older turns.
struct CompactionBanner: View {
    @Environment(AppModel.self) private var app
    let compaction: Compaction
    @State private var isOpen = false

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                Image(systemName: "rectangle.compress.vertical").accessibilityHidden(true)
                Text("A summary stands in for \(compaction.turnsSummarised) older turns. The last \(compaction.turnsKept) go to the agent word for word.")
                    .fixedSize(horizontal: false, vertical: true)
                Spacer()
                Button(isOpen ? "Hide Summary" : "Show Summary") { isOpen.toggle() }.buttonStyle(.link)
                Button("Restore") { app.perform { try await app.chat.restoreCompaction() } }
                    .disabled(compaction.delivered || app.chat.liveRun != nil)
                    .help(compaction.delivered ? "A turn has already started from the summary" : "The agent keeps its own earlier session")
            }
            if isOpen {
                if let omitted = compaction.omitted {
                    Text("Left out: \(omitted.toolCalls ?? 0) tool calls (\(omitted.toolFailures ?? 0) failed), \(omitted.permissionDecisions ?? 0) permission decisions. About \(compaction.tokenEstimate) tokens. The full history stays stored.")
                        .foregroundStyle(.secondary)
                }
                ScrollView { CodeBlock(text: compaction.summary) }.frame(maxHeight: 240)
            }
        }
        .font(.ui(.callout))
        .padding(.horizontal, 14)
        .padding(.vertical, 8)
        .background(.bar)
        .overlay(alignment: .bottom) { Divider() }
    }
}

/// Marks where the chat went on with another agent.
struct ProviderDivider: View {
    @Environment(AppModel.self) private var app
    @Environment(\.askChat) private var ask
    let run: RunEntry
    @State private var summary: String?
    @State private var error: String?
    @State private var isOpen = false

    var body: some View {
        let chat = app.chat
        let boundary = chat.boundaries.first { $0.afterRunId == run.id }
        if boundary != nil || chat.provider(before: run).map({ $0 != run.provider }) == true {
            let carry = run.summary.carry ?? boundary?.carryMode
            VStack(alignment: .leading, spacing: 6) {
                HStack {
                    VStack { Divider() }
                    Text(text(boundary, carry)).fixedSize()
                    if let boundary {
                        Button("Rewind…") { ask(.rewind(boundary)) }
                            .buttonStyle(.link)
                            .disabled(chat.liveRun != nil)
                            .help("Go back to just before this point")
                    }
                    VStack { Divider() }
                }
                if carry == "summary" {
                    DisclosureGroup("What the new agent was told", isExpanded: $isOpen) {
                        if let summary { CodeBlock(text: summary) } else if let error { Text(error).foregroundStyle(.trouble) } else if isOpen {
                            ProgressView().controlSize(.small).task {
                                do { summary = try await chat.carriedSummary(of: run) } catch { self.error = error.localizedDescription }
                            }
                        }
                    }
                }
            }
            .font(.ui(.callout))
            .foregroundStyle(.secondary)
        }
    }

    private func text(_ boundary: ChatBoundary?, _ carry: String?) -> String {
        var text = "Continued on \(app.chat.options.provider(run.provider)?.label ?? run.provider)"
        if boundary?.reason == "fallback" { text += " (fallback)" }
        switch carry {
        case "native": text += " · resumed its own session"
        case "summary": text += " · earlier turns as a summary"
        case "none": text += " · without the earlier turns"
        default: break
        }
        return text
    }
}

struct RewindSheet: View {
    @Environment(AppModel.self) private var app
    let boundary: ChatBoundary

    var body: some View {
        let from = app.chat.options.provider(boundary.fromProvider)?.label ?? boundary.fromProvider
        ActionSheet(title: "Rewind the chat?", action: "Rewind", isDestructive: true) {
            try await app.chat.rewind(to: boundary)
            return true
        } content: {
            Text("The chat goes back to just before it moved to another agent, and continues with \(from). The turns after that point leave the chat. Files are not changed.")
                .fixedSize(horizontal: false, vertical: true)
        }
    }
}

struct CompactSheet: View {
    @Environment(AppModel.self) private var app
    @State private var turns = 6

    var body: some View {
        ActionSheet(title: "Compact this chat", action: "Compact") {
            try await app.chat.compact(keeping: turns)
            return true
        } content: {
            Text("The agent's next turn starts from a summary of the older turns, which leaves more room. The full history stays here, and you can go back until that turn starts.")
                .fixedSize(horizontal: false, vertical: true)
            Stepper("Keep the last \(turns) turns word for word", value: $turns, in: 1...200)
        }
    }
}

struct UndoFilesSheet: View {
    @Environment(AppModel.self) private var app
    let run: RunEntry
    @State private var result: UndoResult?
    @State private var error: String?

    var body: some View {
        ActionSheet(
            title: "Undo the file changes of this turn?", action: "Undo Changes", isDestructive: true, isEnabled: result?.canGoOn == true,
            isFinished: result.map { !$0.canGoOn } ?? false, mustStay: true
        ) {
            let done = try await app.chat.undoFiles(of: run, after: result)
            guard done.outcome == "refused" else { return true }
            result = done
            return false
        } content: {
            if let result {
                if let obstacle = result.obstacle {
                    Label(obstacle, systemImage: "exclamationmark.triangle").fixedSize(horizontal: false, vertical: true)
                }
                if let paths = result.paths, !paths.isEmpty {
                    ScrollView {
                        VStack(alignment: .leading, spacing: 3) {
                            ForEach(paths, id: \.path) { file in
                                Text([file.path, file.action, file.reason].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · "))
                                    .font(.code(.callout)).lineLimit(1).truncationMode(.middle)
                            }
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .frame(maxHeight: 200)
                }
                if result.canGoOn {
                    Text("Only the files this turn changed go back. The chat stays, nothing is committed, and nothing outside the worktree is undone.")
                        .foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
                }
            } else if let error {
                Text(error).foregroundStyle(.trouble)
            } else {
                ProgressView().frame(maxWidth: .infinity)
            }
        }
        .task {
            do { result = try await app.chat.undoFiles(of: run, after: nil) } catch { self.error = error.localizedDescription }
        }
    }
}
