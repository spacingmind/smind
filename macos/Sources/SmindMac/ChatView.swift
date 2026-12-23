import SmindKit
import SwiftUI

struct ChatView: View {
    @Environment(AppModel.self) private var app

    var body: some View {
        let chat = app.chat
        VStack(spacing: 0) {
            if chat.chats.count > 1 { ChatPicker() }
            transcript
            ComposerView()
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
                ForEach(chat.chats) { Text($0.title).tag(Optional($0.id)) }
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

struct ComposerView: View {
    @Environment(AppModel.self) private var app
    @State private var text = ""
    @FocusState private var isFocused: Bool

    var body: some View {
        let chat = app.chat
        VStack(alignment: .leading, spacing: 8) {
            if let error = chat.error {
                HStack(alignment: .firstTextBaseline) {
                    Label(error, systemImage: "exclamationmark.triangle")
                        .foregroundStyle(.red)
                        .textSelection(.enabled)
                    Spacer()
                    Button("Dismiss") { chat.dismissError() }
                        .buttonStyle(.link)
                }
                .font(.callout)
            }
            ForEach(chat.queued) { item in
                Label(item.prompt, systemImage: "clock")
                    .lineLimit(1)
                    .font(.callout)
                    .foregroundStyle(.secondary)
                    .help("Queued: starts when the current turn ends")
            }
            HStack(alignment: .bottom, spacing: 10) {
                // Return sends and Option-Return starts a new line, as in other Mac chat apps. An input method that is
                // still composing (Vietnamese Telex, for one) keeps Return for itself.
                TextField(chat.liveRun == nil ? "Message the agent" : "Queue a message", text: $text, axis: .vertical)
                    .textFieldStyle(.plain)
                    .lineLimit(1...10)
                    .focused($isFocused)
                    .onSubmit(send)
                if chat.needsProviderChoice { providerPicker }
                if let run = chat.liveRun {
                    Button { Task { await chat.stop(run) } } label: {
                        Image(systemName: "stop.circle.fill").imageScale(.large)
                    }
                    .buttonStyle(.plain)
                    .help("Stop the current turn")
                    .accessibilityLabel("Stop")
                }
                Button(action: send) { Image(systemName: "arrow.up.circle.fill").imageScale(.large) }
                    .buttonStyle(.plain)
                    .foregroundStyle(canSend ? AnyShapeStyle(.tint) : AnyShapeStyle(.tertiary))
                    .disabled(!canSend)
                    .help("Send")
                    .accessibilityLabel("Send")
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 9)
            .background(.background.secondary, in: .rect(cornerRadius: 12))
            .overlay { RoundedRectangle(cornerRadius: 12).strokeBorder(.separator) }
        }
        .frame(maxWidth: 820)
        .padding(.horizontal, 24)
        .padding(.vertical, 12)
        .frame(maxWidth: .infinity)
        .onAppear { isFocused = true }
        .onChange(of: chat.chatID) { isFocused = true }
    }

    private var providerPicker: some View {
        @Bindable var chat = app.chat
        return Picker("Agent", selection: $chat.newChatProvider) {
            Text("Choose agent").tag(String?.none)
            ForEach(chat.providers) { Text($0.label).tag(Optional($0.id)) }
        }
        .labelsHidden()
        .fixedSize()
    }

    private var canSend: Bool {
        !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && !app.chat.isSending && app.chat.chatID != nil
    }

    private func send() {
        guard canSend else { return }
        let prompt = text
        Task {
            // The text stays until the daemon has accepted it, and anything typed meanwhile is kept.
            if await app.chat.send(prompt), text == prompt { text = "" }
        }
    }
}
