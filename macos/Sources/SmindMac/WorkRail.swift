import SmindKit
import SwiftUI

/// Where a sub-task came from: the way back, just above the message field.
struct SpawnedBy: View {
    @Environment(AppModel.self) private var app
    let task: TaskItem

    var body: some View {
        if let id = task.parentID {
            if let parent = app.sidebar.task(id) {
                Button { app.select(id) } label: { Label("Sub-task of \(parent.title)", systemImage: "arrow.turn.left.up").lineLimit(1) }
                    .buttonStyle(.link).font(.content(.callout)).help("Open the task that made this one")
            } else if app.sidebar.hasLoaded {
                Label("Sub-task of an archived task", systemImage: "arrow.turn.left.up").font(.content(.callout)).foregroundStyle(.secondary)
            }
        }
    }
}

/// The tasks below the open one, in one row under the message field.
struct WorkRail: View {
    @Environment(AppModel.self) private var app
    @State private var isOpen = false

    var body: some View {
        let family = app.family
        // Those of the task before are not this one's.
        if family.taskID == app.selectedTaskID, let node = family.node, let summary = family.tree?.childSummary ?? node.trouble(at: .now) {
            ScrollView(.horizontal) {
                HStack(spacing: 6) {
                    if family.tree?.childSummary != nil {
                        Button { isOpen.toggle() } label: { Chip(symbol: "list.bullet.indent", text: "Sub-tasks: \(summary)") }
                            .popover(isPresented: $isOpen, arrowEdge: .top) { ChildList { isOpen = false } }
                    }
                    if let trouble = node.trouble(at: .now) { Chip(symbol: "hourglass", text: trouble, color: .caution) }
                    if let used = node.usage.subtree.text {
                        Chip(symbol: "sum", text: "Task \(used)").help("This task and all below it" + (node.usage.own.text.map { ". This one alone: \($0)" } ?? ""))
                    }
                    ForEach(family.children, id: \.key) { child in
                        if child.isRemote { chip(child) } else { Button { app.select(child.id) } label: { chip(child) } }
                    }
                }
                .buttonStyle(.plain)
            }
            .scrollIndicators(.hidden)
        }
    }

    private func chip(_ child: TaskTree.Node) -> some View {
        HStack(spacing: 5) {
            Circle().fill(child.tone.color).frame(width: 7, height: 7)
            Text(child.name).lineLimit(1).frame(maxWidth: 180).fixedSize(horizontal: true, vertical: false)
            if let host = child.host { Text(host).foregroundStyle(.secondary) }
            if child.trouble(at: .now) != nil { Image(systemName: "hourglass").foregroundStyle(.caution) }
        }
        .modifier(ChipShape())
        .help(child.trouble(at: .now) ?? child.state)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("\(child.name), \(child.state)")
    }

    private struct ChildList: View {
        @Environment(AppModel.self) private var app
        let close: () -> Void

        var body: some View {
            let nodes = Array((app.family.tree?.nodes ?? []).dropFirst())
            VStack(alignment: .leading, spacing: 10) {
                Text("Sub-tasks").font(.content(.headline))
                ScrollView {
                    VStack(alignment: .leading, spacing: 8) {
                        ForEach(nodes, id: \.key) { node in
                            HStack {
                                Text(node.name).lineLimit(1).padding(.leading, CGFloat(min(node.depth - 1, 5)) * 12)
                                Spacer()
                                Pill(text: node.state, tone: node.tone)
                                Button("Open") {
                                    close()
                                    app.select(node.id)
                                }
                                .controlSize(.small)
                                .disabled(node.isRemote)
                                .help(node.isRemote ? "It is on \(node.host ?? "another computer"), and can only be looked at" : "")
                            }
                        }
                    }
                }
                .frame(maxHeight: 320)
                HStack {
                    Button("Show in Agents") {
                        close()
                        app.show(.agents)
                    }
                    if let task = app.selectedTask {
                        Button("Archive Finished…") {
                            close()
                            app.sheet = .archiveFinished(task)
                        }
                    }
                }
                .controlSize(.small)
            }
            .padding(14)
            .frame(width: 400)
        }
    }
}

/// A turn that the daemon started to tell the agent of its child tasks. Nobody typed it, so it is no bubble.
struct ChildUpdateView: View {
    let prompt: String
    @Environment(\.soughtText) private var sought

    var body: some View {
        let update = ChildUpdate(prompt)
        VStack(alignment: .leading, spacing: 6) {
            Label("News from sub-tasks", systemImage: "arrow.turn.right.up")
            if update.blocks.isEmpty { Text(AttributedString(prompt).marking(sought)) }
            ForEach(Array(update.blocks.enumerated()), id: \.offset) { _, block in
                Text(AttributedString(block.line).marking(sought)).foregroundStyle(block.isTrouble ? AnyShapeStyle(.caution) : AnyShapeStyle(.secondary))
                if let response = block.response {
                    DisclosureGroup("What it said") { Text(AttributedString(response).marking(sought)).frame(maxWidth: .infinity, alignment: .leading).padding(.top, 4) }
                }
            }
        }
        .font(.content(.callout))
        .foregroundStyle(.secondary)
        .textSelection(.enabled)
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}
