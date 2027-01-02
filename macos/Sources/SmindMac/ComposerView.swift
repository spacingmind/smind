import SmindKit
import SwiftUI

struct ComposerView: View {
    @Environment(AppModel.self) private var app
    private var field: PromptController { app.promptField }

    var body: some View {
        let chat = app.chat
        let key = chat.draftKey
        VStack(alignment: .leading, spacing: 8) {
            if let error = chat.error {
                HStack(alignment: .firstTextBaseline) {
                    Label(error, systemImage: "exclamationmark.triangle")
                        .foregroundStyle(.trouble)
                        .textSelection(.enabled)
                    Spacer()
                    Button("Dismiss") { chat.dismissError() }
                        .buttonStyle(.link)
                }
                .font(.ui(.callout))
            }
            ForEach(chat.unsent) { item in
                HStack(alignment: .firstTextBaseline) {
                    Label("Not sent: \(item.prompt)", systemImage: "exclamationmark.triangle")
                        .lineLimit(3)
                        .help(item.prompt)
                        .textSelection(.enabled)
                    Button("Put Back in Composer") { Task { await chat.edit(item) } }.buttonStyle(.link)
                    if let reason = item.cancelReason { Text(reason).foregroundStyle(.secondary) }
                    Spacer()
                    Button("Dismiss") { chat.dismiss(item) }.buttonStyle(.link)
                }
                .font(.ui(.callout))
            }
            ForEach(chat.queued) { QueuedRow(chat: chat, item: $0) }
            QuotaBanner()
            StatusChips()
            if let task = app.selectedTask { BrowserIndicator(task: task) }
            if let task = app.selectedTask { SpawnedBy(task: task) }
            CompletionList(completer: chat.completer) { field.pick($0) }
            VStack(alignment: .leading, spacing: 10) {
                AttachmentTray(chat: chat)
                // Return sends and Option-Return starts a new line, as in other Mac chat apps. An input method that is
                // still composing (Vietnamese Telex, for one) keeps Return for itself.
                PromptField(
                    controller: field, chat: chat, key: key, text: chat.draft(key),
                    placeholder: chat.liveRun == nil ? "Message the agent" : "Queue a message", submit: { send() }
                )
                // In a narrow pane the menus keep their symbols and lose their words, so that the row never needs more room
                // than the pane has.
                ViewThatFits(in: .horizontal) {
                    controls(chat, compact: false)
                    controls(chat, compact: true)
                }
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 9)
            .background(.background.secondary, in: .rect(cornerRadius: 12))
            .overlay { RoundedRectangle(cornerRadius: 12).strokeBorder(.separator) }
            WorkRail()
        }
        .frame(maxWidth: 820)
        .padding(.horizontal, 24)
        .padding(.vertical, 12)
        .frame(maxWidth: .infinity)
        .onChange(of: key) { field.focus() }
        // The pane in use is the one that is typed in, whichever way the keys got here.
        .onAppear { field.gotKeys = { app.workbench.edit { $0.focus(TaskLayout.mainPane) } } }
    }

    private func controls(_ chat: ChatModel, compact: Bool) -> some View {
        HStack(spacing: 8) {
            if chat.attachmentLimits != nil { AttachButton(chat: chat) }
            RunOptionsBar(chat: chat, compact: compact)
            Spacer(minLength: 0)
            if let run = chat.liveRun {
                if canSend {
                    if chat.canSteer {
                        Button("Steer") { send(.steer) }
                            .help("Add this to the running turn")
                    }
                    Button("Send Now") { send(.interrupt) }
                        .keyboardShortcut(.return, modifiers: .command)
                        .help("Stop the running turn and send this (⌘Return)")
                }
                Button { Task { await chat.stop(run) } } label: {
                    Image(systemName: "stop.circle.fill").imageScale(.large)
                }
                .buttonStyle(.plain)
                .help("Stop the current turn")
                .accessibilityLabel("Stop")
            }
            Button { send() } label: { Image(systemName: "arrow.up.circle.fill").imageScale(.large) }
                .buttonStyle(.plain)
                .foregroundStyle(canSend ? AnyShapeStyle(.tint) : AnyShapeStyle(.tertiary))
                .disabled(!canSend)
                .help(chat.liveRun == nil ? "Send" : "Send when the running turn ends")
                .accessibilityLabel("Send")
        }
    }

    private var canSend: Bool {
        let chat = app.chat
        return !chat.draft(chat.draftKey).trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            && !chat.isSending && chat.chatID != nil && chat.options.config != nil
    }

    private func send(_ delivery: ChatModel.Delivery = .queue) {
        // A send that cannot start says why, so Return never does nothing without a sign.
        guard !app.chat.draft(app.chat.draftKey).trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return }
        Task { await app.chat.sendDraft(delivery) }
    }
}

private struct QueuedRow: View {
    let chat: ChatModel
    let item: QueueItem

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            VStack(alignment: .leading, spacing: 2) {
                Label(item.isChildUpdate ? "Child updates" : item.prompt, systemImage: "clock")
                    .lineLimit(1)
                    .help(item.isChildUpdate ? "News from child tasks" : item.prompt)
                if let note = item.note { Text(note).font(.ui(.caption)) }
            }
            .foregroundStyle(.secondary)
            Spacer(minLength: 4)
            if let files = item.attachments, !files.isEmpty {
                Label("\(files.count)", systemImage: "paperclip").help(files.map(\.label).joined(separator: ", "))
            }
            // Its files are with the daemon already and cannot come back.
            if chat.canEdit(item) {
                Button("Edit", systemImage: "pencil") { Task { await chat.edit(item) } }
                    .labelStyle(.iconOnly)
                    .help("Take it back into the message field")
            }
            Button("Cancel", systemImage: "xmark") { Task { await chat.cancel(item) } }
                .labelStyle(.iconOnly)
                .help("Remove it from the queue")
        }
        .buttonStyle(.borderless)
        .font(.ui(.callout))
    }
}
