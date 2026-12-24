import SmindKit
import SwiftUI

struct ComposerView: View {
    @Environment(AppModel.self) private var app
    @FocusState private var isFocused: Bool

    var body: some View {
        let chat = app.chat
        let key = chat.draftKey
        let text = Binding(get: { chat.draft(key) }, set: { chat.setDraft($0, for: key) })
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
            VStack(alignment: .leading, spacing: 10) {
                // Return sends and Option-Return starts a new line, as in other Mac chat apps. An input method that is
                // still composing (Vietnamese Telex, for one) keeps Return for itself.
                TextField(chat.liveRun == nil ? "Message the agent" : "Queue a message", text: text, axis: .vertical)
                    .textFieldStyle(.plain)
                    .lineLimit(1...10)
                    .focused($isFocused)
                    .onSubmit(send)
                HStack(spacing: 8) {
                    RunOptionsBar(chat: chat)
                    Spacer(minLength: 0)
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

    private var canSend: Bool {
        let chat = app.chat
        return !chat.draft(chat.draftKey).trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            && !chat.isSending && chat.chatID != nil && chat.options.config != nil
    }

    private func send() {
        guard canSend else { return }
        Task { await app.chat.sendDraft() }
    }
}
