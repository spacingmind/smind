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

extension Pill {
    init(_ outcome: StewardReview.Outcome, prefix: String = "") {
        let symbols: [InboxItem.Tone: String] = [.good: "checkmark", .warning: "exclamationmark.triangle", .bad: "xmark.octagon"]
        self.init(text: prefix + outcome.text, symbol: symbols[outcome.tone], tone: outcome.tone)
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
                    description: Text("Requests, reviews of finished work, failed runs, stalled tasks and news about pull requests you watch show up here.")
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
                    pills
                    if item.isNew { Text("New").font(.ui(.caption).weight(.medium)).foregroundStyle(.tint) }
                    Spacer(minLength: 4)
                    Text(item.createdAt, format: .relative(presentation: .named)).font(.ui(.caption)).foregroundStyle(.secondary)
                }
                Text(item.text).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true).textSelection(.enabled)
                if let profile = item.validatorProfile { Text("Validator: \(profile)").font(.ui(.callout)).foregroundStyle(.secondary) }
                if let axes = item.axes, !axes.isEmpty {
                    HStack { ForEach(Array(axes.enumerated()), id: \.offset) { Pill($0.element.state.outcome, prefix: $0.element.state.name + ": ") } }
                }
                if ["budget", "quota"].contains(item.subKind), let budget = item.budgetUsd {
                    Text("Proposed budget: \(budget, format: .currency(code: "USD"))").font(.ui(.callout)).foregroundStyle(.secondary)
                }
                HStack(spacing: 8) {
                    if item.expands { Button(isOpen ? "Hide" : item.kind == "review" ? "Show Review" : "Answer…", action: toggle) }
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
                if isOpen {
                    if item.kind == "review" { ReviewCard(item: item) } else { RequestCards(item: item) }
                }
            }
        }
        .padding(.vertical, 6)
        .accessibilityElement(children: .contain)
        .accessibilityLabel("\(item.label): \(item.title)")
    }

    @ViewBuilder private var pills: some View {
        if item.kind == "review", let review = item.links.reviewId.flatMap({ app.hub.inbox.reviews[$0] }) {
            Pill(review.outcome)
            if review.isPartial { Pill(text: "Partial") }
        } else {
            Pill(text: item.label, tone: item.tone)
        }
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

private struct ReviewCard: View {
    @Environment(AppModel.self) private var app
    let item: InboxItem
    @State private var error: String?

    var body: some View {
        let id = item.links.reviewId ?? 0
        Group {
            if let review = app.hub.inbox.reviews[id] { StewardReviewView(review: review, open: { app.open(item) }) } else if let error { ErrorText(error) } else {
                ProgressView().controlSize(.small)
            }
        }
        // Again when the daemon said that it changed.
        .task(id: app.hub.inbox.reviewRound) {
            do { try await app.hub.inbox.review(id) } catch { self.error = error.localizedDescription }
        }
    }
}

struct StewardReviewView: View {
    let review: StewardReview
    let open: () -> Void
    @State private var hasCopied = false

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 6) {
                Pill(review.outcome)
                if review.isPartial { Pill(text: "Partial") }
                if let number = review.prNumber { Text("PR #\(String(number))").foregroundStyle(.secondary) }
                Text(review.commit).font(.code(.callout)).foregroundStyle(.secondary)
                if let stale = review.stale.nonEmpty { Text("Stale: \(stale)").foregroundStyle(.caution) }
            }
            if let sentence = review.sentence { Text(sentence).fixedSize(horizontal: false, vertical: true) }
            if review.verdict == "BLOCKED", let why = review.blockedReason.nonEmpty { Text(why).foregroundStyle(.trouble) }
            if let axes = review.axes, !axes.isEmpty {
                part("Review axes") {
                    if review.standardsChanged == true { Pill(text: "Standards file edited in this change", symbol: "exclamationmark.triangle", tone: .warning) }
                    ForEach(Array(axes.enumerated()), id: \.offset) { AxisRow(axis: $0.element) }
                }
            }
            if !review.sortedGates.isEmpty {
                part("Gates") {
                    ForEach(review.sortedGates) { gate in
                        line(["pass": "checkmark", "fail": "xmark.octagon"][gate.state] ?? "minus", gate.id, gate.state + (gate.detail.nonEmpty.map { ". \($0)" } ?? ""))
                            .foregroundStyle(gate.state == "fail" ? .trouble : .primary)
                    }
                }
            }
            if !review.findingsByFile.isEmpty {
                part("Findings") {
                    ForEach(review.findingsByFile) { group in
                        Text((group.axis.map { StewardReview.Axis.name(of: $0) + ": " } ?? "") + group.file).font(.code(.callout).bold())
                        ForEach(Array(group.findings.enumerated()), id: \.offset) { FindingRow(finding: $0.element) }
                    }
                }
            }
            if let frames = review.frames, !frames.isEmpty {
                part("What it looked at") {
                    LazyVGrid(columns: [GridItem(.adaptive(minimum: 200))], alignment: .leading) { ForEach(frames) { FrameView(review: review, frame: $0) } }
                }
            }
            if review.verdict.nonEmpty != nil { VerdictLabel(review: review) }
            HStack {
                if !(review.findings ?? []).isEmpty {
                    Button(hasCopied ? "Copied" : "Copy Findings") {
                        NSPasteboard.general.copy(review.prompt)
                        hasCopied = true
                    }
                    .help("Nothing is sent to the agent by itself")
                }
                if review.prNumber != nil { Button("Open Task", action: open) }
            }
            .controlSize(.small)
        }
        .textSelection(.enabled)
        .cardShape()
    }

    private func part(_ title: String, @ViewBuilder _ content: () -> some View) -> some View {
        VStack(alignment: .leading, spacing: 5) {
            Text(title).font(.ui(.subheadline).bold())
            content()
        }
    }

    private func line(_ symbol: String, _ name: String, _ text: String) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 6) {
            Image(systemName: symbol).imageScale(.small).accessibilityHidden(true)
            Text(name).font(.code(.callout))
            Text(text).font(.ui(.callout)).foregroundStyle(.secondary)
        }
    }

    private struct AxisRow: View {
        let axis: StewardReview.Axis

        var body: some View {
            VStack(alignment: .leading, spacing: 4) {
                HStack {
                    Text(axis.name).bold()
                    Pill(axis.outcome)
                    if let model = axis.model.nonEmpty { Text(model).font(.code(.caption)).foregroundStyle(.secondary) }
                }
                if let summary = axis.summary.nonEmpty { Text(summary).fixedSize(horizontal: false, vertical: true) }
                if let problem = axis.problem { Text(problem).foregroundStyle(.trouble) }
                if let count = axis.count { Text(count).font(.ui(.caption)).foregroundStyle(.secondary) }
                ForEach(axis.criteria ?? []) { criterion in
                    HStack(alignment: .firstTextBaseline, spacing: 6) {
                        Image(systemName: ["met": "checkmark", "unmet": "xmark.octagon"][criterion.status] ?? "questionmark").accessibilityHidden(true).imageScale(.small)
                        Text("\(["met": "Met", "unmet": "Unmet"][criterion.status] ?? "Unverifiable"): \(criterion.id)" + (criterion.evidence.nonEmpty.map { ". \($0)" } ?? ""))
                            .font(.ui(.callout)).fixedSize(horizontal: false, vertical: true)
                    }
                }
            }
        }
    }

    private struct FindingRow: View {
        let finding: StewardReview.Finding

        var body: some View {
            VStack(alignment: .leading, spacing: 2) {
                HStack(alignment: .firstTextBaseline) {
                    Pill(text: finding.severity.nonEmpty ?? "unrated")
                    Text("Line \(String(finding.line)): \(finding.why)").fixedSize(horizontal: false, vertical: true)
                }
                Text("Check: \(finding.check)" + (finding.rule.nonEmpty.map { "\nRule: \($0)" } ?? "")).font(.ui(.caption)).foregroundStyle(.secondary)
            }
        }
    }
}

private struct FrameView: View {
    @Environment(AppModel.self) private var app
    let review: StewardReview
    let frame: StewardReview.Frame
    @State private var image: NSImage?
    @State private var failed = false

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            Group {
                if let image { Image(nsImage: image).resizable().scaledToFit().accessibilityLabel("Picture of \(frame.name)") } else if failed { Text("Not available").foregroundStyle(.secondary) } else { ProgressView().controlSize(.small) }
            }
            .frame(maxWidth: .infinity, minHeight: 110)
            .background(.quaternary.opacity(0.4), in: .rect(cornerRadius: 6))
            Text("\(frame.name) · \(frame.viewport) px, \(frame.theme)").font(.ui(.caption)).foregroundStyle(.secondary)
        }
        .task {
            image = (try? await app.hub.inbox.frame(frame.name, of: review)).flatMap(NSImage.init(data:))
            failed = image == nil
        }
    }
}

/// Whether the user agrees. It is kept to judge the reviewer by, and changes nothing about the review.
private struct VerdictLabel: View {
    @Environment(AppModel.self) private var app
    let review: StewardReview
    @State private var reason = ""
    @State private var isBusy = false
    @State private var error: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text("Your call on this verdict").font(.ui(.subheadline).bold())
            if let label = review.humanLabel {
                Text((label.label == "agree" ? "You agreed" : "You disagreed") + (label.reason.nonEmpty.map { ": \($0)" } ?? "")).foregroundStyle(.secondary)
            }
            TextField("Why? Needed to disagree.", text: $reason, axis: .vertical).lineLimit(1...4).textFieldStyle(.roundedBorder)
            HStack {
                Button("Agree") { save(true) }
                Button("Disagree") { save(false) }.disabled(reason.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                Text("Kept to judge the reviewer by. The review does not change.").font(.ui(.caption)).foregroundStyle(.secondary)
            }
            .controlSize(.small)
            .disabled(isBusy)
            if let error { ErrorText(error) }
        }
    }

    private func save(_ agrees: Bool) {
        (isBusy, error) = (true, nil)
        Task {
            do {
                try await app.hub.inbox.label(review, agrees: agrees, reason: reason.trimmingCharacters(in: .whitespacesAndNewlines))
                reason = ""
            } catch { self.error = error.localizedDescription }
            isBusy = false
        }
    }
}
