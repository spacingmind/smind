import AppKit
import SmindKit
import SwiftUI

/// A chat action that asks before it acts.
enum ChatSheet: Identifiable {
    case rename(Chat)
    case archive(Chat)
    case fork(RunEntry)
    case retry(RunEntry)
    case compact
    case undo(RunEntry)
    case rewind(ChatBoundary)

    var id: String {
        switch self {
        case .rename(let chat): "rename-\(chat.id)"
        case .archive(let chat): "archive-\(chat.id)"
        case .fork(let run): "fork-\(run.id)"
        case .retry(let run): "retry-\(run.id)"
        case .compact: "compact"
        case .undo(let run): "undo-\(run.id)"
        case .rewind(let boundary): "rewind-\(boundary.id)"
        }
    }
}

struct ChatSheetView: View {
    let sheet: ChatSheet

    var body: some View {
        switch sheet {
        case .rename(let chat): RenameChatSheet(chat: chat)
        case .archive(let chat): ArchiveChatSheet(chat: chat)
        case .fork(let run): BranchSheet(run: run, isRetry: false)
        case .retry(let run): BranchSheet(run: run, isRetry: true)
        case .compact: CompactSheet()
        case .undo(let run): UndoFilesSheet(run: run)
        case .rewind(let boundary): RewindSheet(boundary: boundary)
        }
    }
}

/// The open chat's name, and what can be done with it.
struct ChatBar: View {
    @Environment(AppModel.self) private var app
    @Binding var sheet: ChatSheet?

    var body: some View {
        let chat = app.chat
        HStack(spacing: 8) {
            // Its tab names it already, unless the name is too long for a tab.
            if let name = chat.chat?.name, name.count > 24 { Text(name).font(.ui(.callout)).foregroundStyle(.secondary).lineLimit(1) }
            Spacer()
            OutlineButton()
            Button("Find in Chat", systemImage: "magnifyingglass") { app.findsInChat.toggle() }
                .labelStyle(.iconOnly)
                .buttonStyle(.borderless)
                .help("Find in this chat (⌘F)")
            if let open = chat.chat {
                Menu {
                    Button("Rename…") { sheet = .rename(open) }
                    Button("Archive…") { sheet = .archive(open) }.disabled(chat.liveRun != nil)
                    Divider()
                    Button(chat.compaction == nil ? "Compact…" : "Compact Again…") { sheet = .compact }
                        .disabled(chat.liveRun != nil || chat.runs.count < 2)
                    Button("Export as HTML…") { app.exportChat(open) }.disabled(chat.runs.isEmpty)
                } label: {
                    Image(systemName: "ellipsis.circle")
                }
                .menuStyle(.button)
                .buttonStyle(.borderless)
                .menuIndicator(.hidden)
                .fixedSize()
                .accessibilityLabel("Chat actions")
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 6)
        .overlay(alignment: .bottom) { Divider() }
    }
}

/// Says where a forked chat comes from.
struct ForkOrigin: View {
    @Environment(AppModel.self) private var app
    let chat: Chat
    let fork: Chat.Fork
    @State private var summary: String?
    @State private var error: String?
    @State private var isOpen = false

    var body: some View {
        let parent = app.chat.chats.first { $0.id == fork.parentChatId }
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 6) {
                Image(systemName: "arrow.triangle.branch").accessibilityHidden(true)
                Text(parent.map { "Forked from “\($0.name)”" } ?? "Forked from an archived chat")
                if let parent { Button("Show") { app.chat.open(chatID: parent.id) }.buttonStyle(.link) }
            }
            if fork.isSummary {
                DisclosureGroup("The agent got a summary of the turns before", isExpanded: $isOpen) {
                    if let summary {
                        CodeBlock(text: summary)
                    } else if let error {
                        Text(error).foregroundStyle(.trouble)
                    } else if isOpen {
                        ProgressView().controlSize(.small).task {
                            do { summary = try await app.chat.forkSummary(of: chat) } catch { if !Task.isCancelled, !(error is CancellationError) { self.error = error.localizedDescription } }
                        }
                    }
                }
            }
        }
        .font(.ui(.callout))
        .foregroundStyle(.secondary)
    }
}

/// What can be done with a turn that has ended. Quiet until the pointer is over the turn.
struct TurnActions: View {
    @Environment(AppModel.self) private var app
    @Environment(\.askChat) private var ask
    let run: RunEntry
    let isVisible: Bool

    var body: some View {
        HStack(spacing: 10) {
            if !run.reply.isEmpty {
                Button("Copy Reply", systemImage: "doc.on.doc") {
                    NSPasteboard.general.clearContents()
                    NSPasteboard.general.setString(run.reply, forType: .string)
                }
                .help("Copy the agent's reply as Markdown")
            }
            if run.status == .done {
                Button("Fork from Here", systemImage: "arrow.triangle.branch") { ask(.fork(run)) }
                    .help("Go on from this turn in a new chat")
            }
            if app.selectedTask?.hasGit == true {
                Button("Undo File Changes", systemImage: "arrow.uturn.backward") { ask(.undo(run)) }
                    .help("Put the files this turn changed back as they were")
            }
            EfficiencyButton(run: run)
            Button("Edit and Retry", systemImage: "arrow.counterclockwise") { ask(.retry(run)) }
                .help("Change this prompt and send it in a new chat")
        }
        .labelStyle(.iconOnly)
        .buttonStyle(.borderless)
        .foregroundStyle(.secondary)
        // Dimmed, not hidden: a view that is nearly transparent leaves the accessibility tree, and then VoiceOver
        // cannot reach these.
        .opacity(isVisible ? 1 : 0.4)
    }
}

/// The same with words, for a right click.
struct TurnMenu: View {
    @Environment(AppModel.self) private var app
    @Environment(\.askChat) private var ask
    let run: RunEntry

    var body: some View {
        Button("Copy Prompt") { NSPasteboard.general.copy(run.prompt) }
        if !run.reply.isEmpty {
            Button("Copy Reply") { NSPasteboard.general.copy(run.reply) }
            Button("Quote Reply in Message") { app.send(toChat: run.reply, about: "") }
        }
        Divider()
        if run.status == .done { Button("Fork from Here…") { ask(.fork(run)) } }
        Button("Edit and Retry…") { ask(.retry(run)) }
        if app.selectedTask?.hasGit == true { Button("Undo File Changes…") { ask(.undo(run)) } }
    }
}

extension EnvironmentValues {
    /// Opens a chat sheet.
    @Entry var askChat: @MainActor (ChatSheet) -> Void = { _ in }
}

private struct RenameChatSheet: View {
    @Environment(AppModel.self) private var app
    let chat: Chat
    @State private var title = ""

    var body: some View {
        ActionSheet(
            title: "Rename chat", action: "Rename", isEnabled: !title.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        ) {
            try await app.chat.rename(chat, to: title)
            return true
        } content: {
            TextField("Name", text: $title).textFieldStyle(.roundedBorder)
        }
        .onAppear { title = chat.title }
    }
}

private struct ArchiveChatSheet: View {
    @Environment(AppModel.self) private var app
    let chat: Chat

    var body: some View {
        ActionSheet(title: "Archive “\(chat.name)”?", action: "Archive", isDestructive: true) {
            try await app.chat.archive(chat)
            return true
        } content: {
            Text("Its history stays with the task, but the chat leaves this list.").fixedSize(horizontal: false, vertical: true)
        }
    }
}

private struct BranchSheet: View {
    @Environment(AppModel.self) private var app
    let run: RunEntry
    let isRetry: Bool
    /// Set when the agent's own session cannot branch.
    @State private var obstacle: String?

    var body: some View {
        ActionSheet(
            title: isRetry ? "Edit and retry" : "Fork from here",
            action: obstacle != nil ? "Go On with a Summary" : isRetry ? "Edit in a New Chat" : "Fork", mustStay: true
        ) {
            do {
                if isRetry {
                    try await app.chat.retry(run, withSummary: obstacle != nil)
                } else {
                    try await app.chat.fork(at: run, withSummary: obstacle != nil)
                }
                return true
            } catch let failure as ForkUnavailable {
                obstacle = failure.reason
                return false
            }
        } content: {
            Text(explanation).fixedSize(horizontal: false, vertical: true)
        }
    }

    private var explanation: String {
        if let obstacle {
            return "The agent's own session cannot be branched here (\(obstacle)). A new chat can start from a short account of the earlier turns instead: the agent will not remember its tool calls or its reasoning."
        }
        return isRetry
            ? "A new chat opens that ends just before this turn, with this prompt ready to change and send. This chat stays as it is. Files are not changed."
            : "A new chat goes on from this turn. The agent keeps its memory of the conversation up to here. Files are not changed."
    }
}
