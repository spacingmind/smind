import SmindKit
import SwiftUI

struct ChatView: View {
    @Environment(AppModel.self) private var app
    @State private var isDropTarget = false
    @State private var query = ""

    var body: some View {
        let chat = app.chat
        VStack(spacing: 0) {
            if !chat.chats.isEmpty { ChatBar(sheet: Bindable(app).chatSheet) }
            if let task = app.selectedTask { SetupBanner(task: task) }
            if let compaction = chat.compaction { CompactionBanner(compaction: compaction) }
            if app.findsInChat { FindBar(query: $query) }
            transcript.environment(\.font, .content(.body)).environment(\.soughtText, app.findsInChat ? query.trimmingCharacters(in: .whitespacesAndNewlines) : "")
            // Without it, the chips of the message field seemed to lie on the last lines of the chat.
            Divider()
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
        .modifier(AnnouncesTurns(chat: app.chat))
        .environment(\.askChat) { app.chatSheet = $0 }
        // An agent's text is untrusted: only web links may leave the app.
        .environment(\.openURL, OpenURLAction { url in
            ["http", "https"].contains(url.scheme?.lowercased() ?? "") ? .systemAction : .discarded
        })
    }

    @ViewBuilder private var transcript: some View {
        let chat = app.chat
        ScrollViewReader { reader in
            scroll
                .task(id: chat.target) { await show(chat.target, reader) }
        }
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

    private var scroll: some View {
        let chat = app.chat
        // The older turns are a lazy list. The newest ones are laid out in full, so that the end of the chat never rests
        // on an estimated height, which showed an empty area after a very long turn (see ChatLayout).
        let split = ChatLayout.firstEager(of: chat.runs.count)
        let older = chat.runs[..<split], newest = chat.runs[split...]
        let hasTop = chat.hasEarlierRuns || !older.isEmpty || (chat.chat?.fork != nil)
        return ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                if hasTop {
                    LazyVStack(alignment: .leading, spacing: Look.room(22)) {
                        if chat.hasEarlierRuns {
                            Button("Load Earlier Turns") { chat.loadEarlierRuns() }
                                .frame(maxWidth: .infinity)
                        }
                        if !chat.hasEarlierRuns, let open = chat.chat, let fork = open.fork { ForkOrigin(chat: open, fork: fork) }
                        ForEach(older) { turn($0) }
                    }
                    .padding(.bottom, newest.isEmpty ? 0 : Look.room(22))
                }
                VStack(alignment: .leading, spacing: Look.room(22)) {
                    ForEach(newest) { turn($0) }
                }
            }
            .frame(maxWidth: 820)
            .padding(.horizontal, 24)
            .padding(.vertical, 18)
            .frame(maxWidth: .infinity)
        }
        .defaultScrollAnchor(.bottom)
        .accessibilityRotor("Turns", entries: chat.runs, entryID: \.id, entryLabel: \.prompt)
    }

    /// One view per turn, so that the scroll view can find it.
    private func turn(_ run: RunEntry) -> some View {
        VStack(alignment: .leading, spacing: Look.room(22)) {
            ProviderDivider(run: run)
            RunView(run: run)
        }
    }

    /// A lazy list knows where a turn is only roughly until it has drawn it, so this goes in steps.
    private func show(_ target: ChatModel.Target?, _ reader: ScrollViewProxy) async {
        guard let target else { return }
        for _ in 0..<50 where !app.chat.runs.contains(where: { $0.id == target.runID && !$0.isLoading }) {
            try? await Task.sleep(for: .milliseconds(50))
            if Task.isCancelled { return }
        }
        reader.scrollTo(target.runID, anchor: .top)
        guard let item = target.itemID else { return }
        try? await Task.sleep(for: .milliseconds(80))
        reader.scrollTo(RowID(runID: target.runID, itemID: item), anchor: .center)
    }
}
