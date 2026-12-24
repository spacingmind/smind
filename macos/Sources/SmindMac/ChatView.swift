import SmindKit
import SwiftUI

struct ChatView: View {
    @Environment(AppModel.self) private var app
    @State private var isDropTarget = false

    var body: some View {
        let chat = app.chat
        VStack(spacing: 0) {
            if chat.chats.count > 1 { ChatPicker() }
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
                ForEach(chat.runs) { RunView(run: $0) }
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
                }
            }
        }
    }
}

private struct ChatPicker: View {
    @Environment(AppModel.self) private var app

    var body: some View {
        let chat = app.chat
        HStack {
            Picker("Chat", selection: Binding(get: { chat.chatID }, set: { if let id = $0 { chat.open(chatID: id) } })) {
                ForEach(chat.chats) { Text($0.name).tag(Optional($0.id)) }
            }
            .labelsHidden()
            .fixedSize()
            Spacer()
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 6)
        .overlay(alignment: .bottom) { Divider() }
    }
}
