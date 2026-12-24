import SmindKit
import SwiftUI

/// The open task and all below it: who runs, how full its context is, what it cost.
struct AgentsPanel: View {
    @Environment(AppModel.self) private var app
    let task: TaskItem

    var body: some View {
        let family = app.family
        ScrollView {
            VStack(alignment: .leading, spacing: 10) {
                if let error = family.error {
                    HStack(alignment: .firstTextBaseline) {
                        ErrorText(error)
                        Spacer()
                        Button("Try Again") { family.refresh() }.controlSize(.small)
                    }
                } else if family.isStale { Text("As last known. Not connected.").font(.ui(.callout)).foregroundStyle(.secondary) }
                if let board = family.overview { boardView(board) }
                if let tree = family.tree {
                    ForEach(tree.nodes, id: \.key) { AgentRow(node: $0) }
                    if tree.truncated == true { Text("Only a part of the tree is shown.").font(.ui(.callout)).foregroundStyle(.secondary) }
                    if tree.nodes.count > 1 { Button("Archive Finished Sub-tasks…") { app.sheet = .archiveFinished(task) }.controlSize(.small) }
                } else if family.error == nil { ProgressView().controlSize(.small).frame(maxWidth: .infinity) }
            }
            .padding(10)
        }
    }

    @ViewBuilder private func boardView(_ board: TreeOverview) -> some View {
        if board.total ?? 0 > 1 || board.workstreams?.isEmpty == false {
            VStack(alignment: .leading, spacing: 6) {
                HStack(spacing: 6) {
                    Pill(text: "Done \(board.done ?? 0) of \(board.total ?? 0)")
                    if let count = board.running, count > 0 { Pill(text: "Running \(count)", tone: .good) }
                    if let count = board.blocked, count > 0 { Pill(text: "Blocked \(count)", tone: .warning) }
                    if let count = board.failed, count > 0 { Pill(text: "Failed \(count)", tone: .bad) }
                }
                ForEach(board.workstreams ?? [], id: \.authorTaskId) { stream in
                    Text("**\(stream.authorTitle.nonEmpty ?? "Task \(stream.authorTaskId)")** \(stream.lastBody ?? "")").font(.ui(.callout)).lineLimit(3)
                }
            }
        }
    }
}

private struct AgentRow: View {
    @Environment(AppModel.self) private var app
    let node: TaskTree.Node

    var body: some View {
        let run = node.isRemote ? nil : app.family.runs[node.id]
        VStack(alignment: .leading, spacing: 5) {
            HStack(spacing: 6) {
                Text(node.name).fontWeight(.medium).lineLimit(2)
                Spacer(minLength: 4)
                if node.id == app.family.taskID, let newest = app.family.validations.first { Pill(text: newest.label, symbol: "checkmark.seal", tone: newest.tone) }
                Pill(text: node.state, tone: node.tone)
            }
            let about = [node.tier, run?.profileID.flatMap { id in app.chat.options.profiles.first { $0.id == id }?.name }, run?.usage?.model.nonEmpty ?? run?.model.nonEmpty]
                .compactMap { $0 }.joined(separator: " · ")
            if !about.isEmpty { Text(about).font(.ui(.caption)).foregroundStyle(.secondary) }
            if let share = run?.usage?.contextShare {
                ProgressView(value: share) { Text("Context \(share, format: .percent.precision(.fractionLength(0)))").font(.ui(.caption)).foregroundStyle(.secondary) }
                    .tint(share > 0.85 ? .orange : nil)
            }
            HStack(spacing: 10) {
                if let run { Elapsed(run: run) }
                if let own = node.usage.own.text { Text(own).help("Used by this task alone") }
                if let cost = node.usage.subtree.costUsd { Text(cost, format: .currency(code: "USD")).help("Cost of this task and all below it") }
            }
            .font(.ui(.caption))
            .foregroundStyle(.secondary)
            if let count = node.run.pendingPermissions, count > 0 { Text(count == 1 ? "1 permission waits" : "\(count) permissions wait").font(.ui(.caption)).foregroundStyle(.caution) }
            if let trouble = node.trouble(at: .now) { Text(trouble).font(.ui(.caption)).foregroundStyle(.caution) }
            edges
            HStack {
                if node.isRemote {
                    Label("Read-only, on \(node.host ?? "another computer")", systemImage: "desktopcomputer").font(.ui(.caption)).foregroundStyle(.secondary)
                } else {
                    if node.id != app.selectedTaskID { Button("Open") { app.select(node.id) } }
                    if let run, run.status == .running { Button("Stop") { app.perform { try await app.family.stop(run) } }.help("Stops its current turn") }
                }
            }
            .controlSize(.small)
        }
        .padding(10)
        .background(.background.secondary, in: .rect(cornerRadius: 8))
        .overlay { RoundedRectangle(cornerRadius: 8).strokeBorder(node.run.state == "error" ? AnyShapeStyle(.red.opacity(0.5)) : AnyShapeStyle(.separator)) }
        .padding(.leading, CGFloat(min(node.depth, 5)) * 14)
        .accessibilityElement(children: .contain)
        .accessibilityLabel("\(node.name), \(node.state)")
    }

    @ViewBuilder private var edges: some View {
        ForEach(Array((app.family.tree?.relations ?? []).filter { $0.fromTaskId == node.id }.enumerated()), id: \.offset) { _, edge in
            let text = "\(edge.label) \(edge.title)" + (edge.state.nonEmpty.map { " · \($0)" } ?? "")
            if let id = edge.opens { Button(text) { app.select(id) }.buttonStyle(.link).font(.ui(.caption)) } else { Text(text).font(.ui(.caption)).foregroundStyle(.secondary) }
        }
    }
}

/// How long a turn has run, or did.
private struct Elapsed: View {
    let run: RunSummary

    var body: some View {
        if run.status == .running {
            TimelineView(.periodic(from: .now, by: 1)) { text(until: $0.date) }
        } else if let end = run.finishedAt { text(until: end) }
    }

    private func text(until end: Date) -> some View {
        Text(Duration.seconds(max(0, end.timeIntervalSince(run.startedAt))).formatted(.units(allowed: [.hours, .minutes, .seconds], width: .narrow, maximumUnitCount: 2))).monospacedDigit()
    }
}
