import AppKit
import SmindKit
import SwiftUI

extension InboxItem.Tone {
    var color: Color {
        switch self {
        case .calm: .secondary
        case .good: .fine
        case .warning: .caution
        case .bad: .trouble
        }
    }
}

/// A short word about a state, in its color. The word is always there, so the color is never the only sign.
struct Pill: View {
    let text: String
    var symbol: String?
    var tone = InboxItem.Tone.calm

    var body: some View {
        HStack(spacing: 4) {
            if let symbol { Image(systemName: symbol).accessibilityHidden(true) }
            Text(text)
        }
        .font(.ui(.caption).weight(.medium))
        .foregroundStyle(tone.color)
        .padding(.horizontal, 7)
        .padding(.vertical, 2)
        .background(tone.color.opacity(0.13), in: .capsule)
        .fixedSize()
        .accessibilityElement(children: .combine)
    }
}

/// What waits for the user anywhere, whatever the task. It never approves all, and never merges.
struct InboxView: View {
    @Environment(AppModel.self) private var app
    @State private var selected: String?
    @State private var open: String?
    @State private var error: String?

    var body: some View {
        let inbox = app.hub.inbox
        List(selection: $selected) {
            if let error = error ?? inbox.error { ErrorText(error).selectionDisabled() }
            ForEach(inbox.groups) { group in
                Section(group.name) {
                    ForEach(group.items) { item in
                        InboxRow(item: item, isOpen: open == item.key, toggle: { toggle(item) }, act: act).tag(item.key)
                    }
                }
            }
        }
        .listStyle(.inset)
        .onChange(of: app.hub.inboxItem, initial: true) { _, key in
            guard let key else { return }
            (selected, open, app.hub.inboxItem) = (key, key, nil)
        }
        .overlay {
            if inbox.items.isEmpty, inbox.hasLoaded {
                ContentUnavailableView(
                    "Nothing Needs You", systemImage: "tray",
                    description: Text("Requests, failed runs, stalled tasks and news about pull requests you watch show up here.")
                )
            } else if !inbox.hasLoaded, inbox.error == nil { ProgressView().controlSize(.small) }
        }
        .onKeyPress(keys: [.return, "e", "s", "j", "k"]) { press in
            press.modifiers.isEmpty ? key(press.key, inbox.groups.flatMap(\.items)) : .ignored
        }
    }

    private func toggle(_ item: InboxItem) {
        open = open == item.key ? nil : item.key
        act { try await app.hub.inbox.markSeen(item) }
    }

    private func act(_ action: @escaping @MainActor () async throws -> Void) {
        error = nil
        Task { do { try await action() } catch { self.error = error.localizedDescription } }
    }

    private func key(_ key: KeyEquivalent, _ items: [InboxItem]) -> KeyPress.Result {
        // A letter typed into a field of a card is text.
        if NSApp.keyWindow?.firstResponder is NSText { return .ignored }
        let index = items.firstIndex { $0.key == selected }
        if key == "j" || key == "k" {
            guard !items.isEmpty else { return .ignored }
            selected = items[index.map { min(max($0 + (key == "j" ? 1 : -1), 0), items.count - 1) } ?? 0].key
            return .handled
        }
        guard let index else { return .ignored }
        let item = items[index]
        switch key {
        case .return: if item.expands { toggle(item) } else { app.open(item) }
        case "e" where !item.isAnswered: act { try await app.hub.inbox.resolve(item) }
        case "s" where !item.isAnswered: act { try await app.hub.inbox.snooze(item, .hour) }
        default: return .ignored
        }
        return .handled
    }
}

extension AppModel {
    /// Goes to what an inbox item is about.
    func open(_ item: InboxItem) {
        if item.isAboutHost { hub.show(.fleet) } else if let task = item.taskID { hub.open(task: task) } else { return }
        Task { try? await hub.inbox.markSeen(item) }
    }
}

private struct InboxRow: View {
    @Environment(AppModel.self) private var app
    let item: InboxItem
    let isOpen: Bool
    let toggle: () -> Void
    let act: (@escaping @MainActor () async throws -> Void) -> Void

    private var symbol: String {
        switch item.kind {
        case "permission": "hand.raised"
        case "question": "questionmark.bubble"
        case "goal_decision", "goal_digest": "target"
        case "stall": "hourglass"
        case "host_pair", "host_down", "host_pressure": "desktopcomputer"
        case "host_refused", "run_failed", "handoff_blocked", "line_stop", "run_interrupted": "xmark.octagon"
        case "pr", "merge_ready": "arrow.triangle.pull"
        case "connectivity_down": "wifi.slash"
        case "plugin_notice": "puzzlepiece.extension"
        default: "checkmark.seal"
        }
    }

    var body: some View {
        let inbox = app.hub.inbox
        HStack(alignment: .top, spacing: 12) {
            Image(systemName: symbol).foregroundStyle(item.isUrgent ? AnyShapeStyle(.caution) : AnyShapeStyle(.secondary)).frame(width: 22).padding(.top, 2)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 6) {
                HStack(spacing: 6) {
                    Text(item.title.isEmpty ? "Task" : item.title).fontWeight(item.isNew ? .semibold : nil).lineLimit(1)
                    Pill(text: item.label, tone: item.tone)
                    if item.isNew { Text("New").font(.ui(.caption).weight(.medium)).foregroundStyle(.tint) }
                    Spacer(minLength: 4)
                    Text(item.createdAt, format: .relative(presentation: .named)).font(.ui(.caption)).foregroundStyle(.secondary)
                }
                Text(item.text).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true).textSelection(.enabled)
                if let profile = item.validatorProfile { Text("Validator: \(profile)").font(.ui(.callout)).foregroundStyle(.secondary) }
                if let text = item.proposedBudget { Text(text).font(.ui(.callout)).foregroundStyle(.secondary) }
                HStack(spacing: 8) {
                    if item.expands { Button(isOpen ? "Hide" : "Answer…", action: toggle) }
                    ForEach(item.options ?? []) { option in Button(option.label) { act { try await inbox.answer(item, with: option) } } }
                    if item.isAboutHost { Button("Show Computers") { app.open(item) } } else if item.taskID != nil { Button("Open Task") { app.open(item) } }
                    if item.isNew { Button("Mark as Seen") { act { try await inbox.markSeen(item) } } }
                    if !item.isAnswered {
                        Menu("Snooze") {
                            ForEach(Snooze.allCases, id: \.self) { time in Button(time.title) { act { try await inbox.snooze(item, time) } } }
                        }
                        .fixedSize()
                        Button("Resolve") { act { try await inbox.resolve(item) } }.help("Takes it off this list. Nothing else changes.")
                    }
                }
                .controlSize(.small)
                if isOpen { RequestCards(item: item) }
            }
        }
        .padding(.vertical, 6)
        .accessibilityElement(children: .contain)
        .accessibilityLabel("\(item.label): \(item.title)")
    }
}

/// The same cards as in the task's chat, fed from the run's log.
private struct RequestCards: View {
    @Environment(AppModel.self) private var app
    let item: InboxItem
    @State private var run: RunEntry?
    @State private var hasLoaded = false
    @State private var error: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if let error { ErrorText(error) } else if !hasLoaded { ProgressView().controlSize(.small) }
            if let run {
                let permissions = run.pendingPermissions.filter { $0.id == item.links.permissionRequestId }
                let questions = run.pendingQuestions.filter { $0.id == item.links.questionRequestId }
                ForEach(permissions) { PermissionCard(run: run, request: $0) }
                ForEach(questions) { QuestionCard(run: run, pending: $0) }
                if permissions.isEmpty, questions.isEmpty { Text("This was already answered.").foregroundStyle(.secondary) }
            }
        }
        .task(id: item.key) {
            do { run = try await app.hub.inbox.run(of: item) } catch { self.error = error.localizedDescription }
            hasLoaded = true
        }
    }
}
