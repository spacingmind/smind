import SmindKit
import SwiftUI

/// What goes on around the open chat, in one row above the message field.
struct StatusChips: View {
    @Environment(AppModel.self) private var app
    @Environment(\.openURL) private var openURL

    var body: some View {
        let chat = app.chat
        let git = chat.taskID.flatMap { app.git.byTask[$0] }
        let other = otherRunningChat
        if chat.liveRun != nil || other != nil || git?.hasChanges == true || git?.pr != nil || git?.hasConflicts == true {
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
                if waits { Image(systemName: "hand.raised.fill").foregroundStyle(.orange) } else { ProgressView().controlSize(.mini) }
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
            HStack(spacing: 5) {
                Image(systemName: "plus.forwardslash.minus").foregroundStyle(.secondary)
                Text("+\(diff.insertions.formatted(.number.notation(.compactName)))").foregroundStyle(.green)
                Text("−\(diff.deletions.formatted(.number.notation(.compactName)))").foregroundStyle(.red)
            }
            .modifier(ChipShape())
            .help(diff.files == 1 ? "1 changed file" : "\(diff.files) changed files")
            .accessibilityElement(children: .ignore)
            .accessibilityLabel("\(diff.insertions) lines added, \(diff.deletions) deleted")
        }
        if let pr = git.pr {
            Button { if let url = pr.webURL { openURL(url) } } label: {
                Chip(
                    symbol: "arrow.triangle.pull", text: "#\(pr.number) \(pr.stateName)" + (pr.headline.map { " · \($0)" } ?? ""),
                    color: pr.needsWork ? .orange : nil
                )
            }
            .help([pr.title, pr.staleReason].compactMap { $0 }.joined(separator: "\n"))
        }
        if git.hasConflicts {
            Chip(symbol: "exclamationmark.triangle", text: "Conflicts with \(git.baseName)", color: .orange)
                .help(git.conflict?.files?.prefix(12).joined(separator: "\n") ?? "")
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
                    .foregroundStyle(notice.isUsedUp ? .red : .orange)
                Spacer()
                Button("Dismiss") { app.usage.dismiss(notice) }.buttonStyle(.link)
            }
            .font(.callout)
        }
    }
}

struct Chip: View {
    let symbol: String
    let text: String
    var color: Color?

    var body: some View {
        HStack(spacing: 5) {
            Image(systemName: symbol).foregroundStyle(color.map(AnyShapeStyle.init) ?? AnyShapeStyle(.secondary))
            Text(text).lineLimit(1)
        }
        .modifier(ChipShape())
    }
}

struct ChipShape: ViewModifier {
    func body(content: Content) -> some View {
        content
            .font(.callout)
            .padding(.horizontal, 9)
            .padding(.vertical, 4)
            .background(.background.secondary, in: .capsule)
            .overlay { Capsule().strokeBorder(.separator) }
            .contentShape(.capsule)
    }
}
