import SmindKit
import SwiftUI

/// What goes on around the open chat, in one row above the message field.
struct StatusChips: View {
    @Environment(AppModel.self) private var app
    @AppStorage(WorkPreferences.budgetsKey) private var offersBudget = false

    var body: some View {
        let chat = app.chat
        let git = chat.taskID.flatMap { app.git.byTask[$0] }
        let other = otherRunningChat
        let task = app.selectedTask
        let budget = task.flatMap(Budget.init)
        // The limit is one for the whole tree, so only its root can get one.
        let offers = offersBudget && budget == nil && task?.parentID == nil && task != nil
        if offers || chat.liveRun != nil || other != nil || git?.hasChanges == true || git?.pr != nil || git?.hasConflicts == true || budget != nil || !app.family.validations.isEmpty {
            ScrollView(.horizontal) {
                HStack(spacing: 6) {
                    if let run = chat.liveRun { working(run) }
                    if let other {
                        Button { chat.open(chatID: other.id) } label: {
                            Chip(symbol: "arrow.triangle.branch", text: "Also running: \(other.name)")
                        }
                        .help("Another chat is running in this worktree")
                    }
                    if let git { gitChips(git) }
                    ValidationChip()
                    if let budget, let task {
                        Button { app.sheet = .budget(task) } label: {
                            Chip(symbol: "dollarsign.circle", text: budget.text, color: budget.isOver ? .trouble : budget.isNear ? .caution : nil)
                        }
                        .help("Budget of this task and its sub-tasks")
                    } else if offers, let task {
                        Button { app.sheet = .budget(task) } label: { Chip(symbol: "dollarsign.circle", text: "Set budget") }
                            .help("Limit what this task and its sub-tasks may cost")
                    }
                }
                .buttonStyle(.plain)
            }
            .scrollIndicators(.hidden)
        }
    }

    private var otherRunningChat: Chat? {
        let chat = app.chat
        guard let taskID = chat.taskID else { return nil }
        let running = app.sidebar.runningChats(of: taskID)
        return chat.chats.first { $0.id != chat.chatID && running.contains($0.id) }
    }

    @ViewBuilder private func working(_ run: RunEntry) -> some View {
        let waits = !run.pendingPermissions.isEmpty || !run.pendingQuestions.isEmpty
        TimelineView(.periodic(from: .now, by: 1)) { timeline in
            HStack(spacing: 6) {
                if waits { Image(systemName: "hand.raised.fill").accessibilityHidden(true).foregroundStyle(.caution) } else { ProgressView().controlSize(.mini) }
                Text(app.connection.phase != .connected ? "Reconnecting" : waits ? "Waiting for you" : "Working")
                Text(Duration.seconds(max(0, timeline.date.timeIntervalSince(run.startedAt))).formatted(.time(pattern: .minuteSecond)))
                    .monospacedDigit()
                    .foregroundStyle(.secondary)
            }
            .modifier(ChipShape())
        }
    }

    @ViewBuilder private func gitChips(_ git: TaskGit) -> some View {
        if git.hasChanges, let diff = git.diff {
            Button { app.openDiff("") } label: { HStack(spacing: 5) {
                Image(systemName: "plus.forwardslash.minus").accessibilityHidden(true).foregroundStyle(.secondary)
                Text("+\(diff.insertions.formatted(.number.notation(.compactName)))").foregroundStyle(.fine)
                Text("−\(diff.deletions.formatted(.number.notation(.compactName)))").foregroundStyle(.trouble)
            }
            .modifier(ChipShape()) }
            .help(diff.files == 1 ? "1 changed file" : "\(diff.files) changed files")
            .accessibilityElement(children: .ignore)
            .accessibilityLabel("\(diff.insertions) lines added, \(diff.deletions) deleted")
        }
        if let pr = git.pr {
            Button { app.show(.pullRequest) } label: {
                Chip(
                    symbol: "arrow.triangle.pull", text: "#\(pr.number) \(pr.stateName)" + (pr.headline.map { " · \($0)" } ?? ""),
                    color: pr.needsWork ? .caution : nil
                )
            }
            .help([pr.title, pr.staleReason].compactMap { $0 }.joined(separator: "\n"))
        }
        if git.hasConflicts {
            Chip(symbol: "exclamationmark.triangle", text: "Conflicts with \(git.baseName)", color: .caution)
                .help(git.conflict?.files?.prefix(12).joined(separator: "\n") ?? "")
        }
    }
}

/// How the workspace's setup script went in this task's worktree. Silent when it went well.
struct SetupBanner: View {
    @Environment(AppModel.self) private var app
    let task: TaskItem
    @State private var showsLog = false

    var body: some View {
        let status = task.setupStatus ?? ""
        let log = (task.setupLog ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        if task.untrustedSource == true || ["running", "failed", "blocked"].contains(status) {
            VStack(alignment: .leading, spacing: 8) {
                HStack {
                    if status == "running" { ProgressView().controlSize(.small) } else {
                        Image(systemName: status == "failed" ? "exclamationmark.triangle.fill" : "lock.fill").accessibilityHidden(true).foregroundStyle(.caution)
                    }
                    Text(text(status)).fixedSize(horizontal: false, vertical: true)
                    Spacer()
                    if !log.isEmpty { Button(showsLog ? "Hide Output" : "Show Output") { showsLog.toggle() }.buttonStyle(.link) }
                    if status != "running" {
                        Button(status == "failed" ? "Run Setup Again" : "Run Setup") { app.perform { try await app.sidebar.runSetup(task) } }
                    }
                }
                if showsLog, !log.isEmpty { ScrollView { CodeBlock(text: log) }.frame(maxHeight: 220) }
            }
            .font(.ui(.callout))
            .padding(.horizontal, 14)
            .padding(.vertical, 8)
            .background(.bar)
            .overlay(alignment: .bottom) { Divider() }
        }
    }

    private func text(_ status: String) -> String {
        if task.untrustedSource == true, status != "running" {
            return "This task comes from a fork. Its setup script waits for you: look at the code first."
        }
        return switch status {
        case "running": "Setting up the worktree"
        case "failed": task.setupError.flatMap { $0.isEmpty ? nil : "Setup failed: \($0)" } ?? "Setup failed"
        default: "Setup has not run"
        }
    }
}

/// Warns before the plan of the chosen agent runs out.
struct QuotaBanner: View {
    @Environment(AppModel.self) private var app

    var body: some View {
        if let notice = app.usage.notice(for: app.chat.options.provider) {
            HStack {
                Label(notice.text, systemImage: "gauge.with.dots.needle.100percent")
                    .foregroundStyle(notice.isUsedUp ? .trouble : .caution)
                Spacer()
                Button("Dismiss") { app.usage.dismiss(notice) }.buttonStyle(.link)
            }
            .font(.ui(.callout))
        } else if let provider = app.chat.options.provider, let until = provider.rests() {
            CooldownRow(provider: provider, until: until)
        }
    }
}

/// A provider that the daemon leaves alone for a while, after it was over its limit.
private struct CooldownRow: View {
    @Environment(AppModel.self) private var app
    let provider: Provider
    let until: Date

    var body: some View {
        HStack {
            Label("\(provider.label) was over its limit. sMind waits until \(until.formatted(date: .omitted, time: .shortened)).", systemImage: "hourglass").foregroundStyle(.caution)
            Spacer()
            Button("Try Again Now") { app.perform { try await app.usage.endCooldown(of: provider.id) } }.buttonStyle(.link)
                .help("Ends the wait. Turns that were put off for it start again.")
        }
        .font(.ui(.callout))
    }
}

struct Chip: View {
    let symbol: String
    let text: String
    var color: Color?

    var body: some View {
        HStack(spacing: 5) {
            Image(systemName: symbol).accessibilityHidden(true).foregroundStyle(color.map(AnyShapeStyle.init) ?? AnyShapeStyle(.secondary))
            Text(text).lineLimit(1)
        }
        .modifier(ChipShape())
    }
}

struct ChipShape: ViewModifier {
    func body(content: Content) -> some View {
        content
            .font(.ui(.callout))
            .padding(.horizontal, 9)
            .padding(.vertical, 4)
            .background(.background.secondary, in: .capsule)
            .overlay { Capsule().strokeBorder(.separator) }
            .contentShape(.capsule)
    }
}
