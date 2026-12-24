import SmindKit
import SwiftUI

struct ChatView: View {
    @Environment(AppModel.self) private var app
    @State private var isDropTarget = false
    @State private var sheet: ChatSheet?

    var body: some View {
        let chat = app.chat
        VStack(spacing: 0) {
            if !chat.chats.isEmpty { ChatBar(sheet: $sheet) }
            if let task = app.selectedTask { SetupBanner(task: task) }
            if let compaction = chat.compaction { CompactionBanner(compaction: compaction) }
            transcript
            ComposerView()
        }
        .dropDestination(for: URL.self) { urls, _ in chat.attach(urls) } isTargeted: { isDropTarget = $0 }
        .overlay {
            if isDropTarget, chat.attachmentLimits != nil {
                RoundedRectangle(cornerRadius: 12)
                    .strokeBorder(.tint, style: StrokeStyle(lineWidth: 2, dash: [6]))
                    .background(.tint.opacity(0.08), in: .rect(cornerRadius: 12))
                    .padding(8)
                    .allowsHitTesting(false)
            }
        }
        .sheet(item: $sheet) { ChatSheetView(sheet: $0) }
        .environment(\.askChat) { sheet = $0 }
        // An agent's text is untrusted: only web links may leave the app.
        .environment(\.openURL, OpenURLAction { url in
            ["http", "https"].contains(url.scheme?.lowercased() ?? "") ? .systemAction : .discarded
        })
    }

    @ViewBuilder private var transcript: some View {
        let chat = app.chat
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 22) {
                if chat.hasEarlierRuns {
                    Button("Load Earlier Turns") { chat.loadEarlierRuns() }
                        .frame(maxWidth: .infinity)
                }
                if !chat.hasEarlierRuns, let open = chat.chat, let fork = open.fork { ForkOrigin(chat: open, fork: fork) }
                ForEach(chat.runs) { run in
                    // One view per turn, so that the scroll view can find it.
                    VStack(alignment: .leading, spacing: 22) {
                        ProviderDivider(run: run)
                        RunView(run: run)
                    }
                }
            }
            .frame(maxWidth: 820)
            .padding(.horizontal, 24)
            .padding(.vertical, 18)
            .frame(maxWidth: .infinity)
        }
        .defaultScrollAnchor(.bottom)
        // A new scroll view per chat, so each one opens at its end.
        .id(chat.chatID)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .overlay {
            if chat.runs.isEmpty {
                if chat.isLoading {
                    ProgressView()
                } else if chat.chatID != nil {
                    ContentUnavailableView(
                        "New Chat", systemImage: "bubble.left.and.text.bubble.right",
                        description: Text("Write a prompt below to start the agent.")
                    )
                } else if app.connection.phase == .connected {
                    ContentUnavailableView {
                        Label("No Chat", systemImage: "bubble.left.and.text.bubble.right")
                    } actions: {
                        Button("New Chat") { Task { await chat.newChat() } }
                    }
                }
            }
        }
    }
}
