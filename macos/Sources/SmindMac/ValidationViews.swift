import AppKit
import SmindKit
import SwiftUI

/// How the open task's newest check went, among the chips above the message field. A click shows all of them.
struct ValidationChip: View {
    @Environment(AppModel.self) private var app
    @State private var isOpen = false

    var body: some View {
        if app.family.taskID == app.selectedTaskID, let newest = app.family.validations.first {
            let isBehind = newest.isBehind(app.selectedTaskID.flatMap { app.git.byTask[$0]?.pr?.headSha })
            Button { isOpen.toggle() } label: {
                Chip(
                    symbol: "checkmark.seal", text: "Validation: \(newest.label.lowercased())" + (newest.mergeReady == true && !isBehind ? ", ready to merge" : "") + (isBehind ? ", out of date" : ""),
                    color: isBehind || newest.tone == .calm ? nil : newest.tone.color
                )
            }
            .popover(isPresented: $isOpen, arrowEdge: .top) {
                ScrollView { ValidationList().padding(14) }.frame(width: 460).frame(maxHeight: 420)
            }
        }
    }
}

/// The newest check, and the ones before it.
struct ValidationList: View {
    @Environment(AppModel.self) private var app
    @State private var showsAll = false

    var body: some View {
        let all = app.family.validations
        let head = app.selectedTaskID.flatMap { app.git.byTask[$0]?.pr?.headSha }
        VStack(alignment: .leading, spacing: 10) {
            Text("Validation").font(.ui(.headline))
            if let newest = all.first { ValidationCard(validation: newest, head: head) } else { Text("No validation yet.").foregroundStyle(.secondary) }
            if all.count > 1 {
                DisclosureGroup("Earlier validations (\(all.count - 1))", isExpanded: $showsAll) {
                    VStack(spacing: 8) { ForEach(all.dropFirst()) { ValidationCard(validation: $0, head: head) } }.padding(.top, 6)
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

struct ValidationCard: View {
    @Environment(AppModel.self) private var app
    let validation: Validation
    let head: String?

    var body: some View {
        let reason = validation.notReadyReason.nonEmpty
        VStack(alignment: .leading, spacing: 6) {
            HStack {
                Pill(text: validation.label, tone: validation.tone)
                if validation.mergeReady == true { Text("Ready to merge").foregroundStyle(.green) } else {
                    Text("Not ready to merge" + (reason.map { ": \($0)" } ?? "")).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
                }
            }
            if let text = validation.verdict?.summary.nonEmpty ?? validation.verdict?.blockedReason.nonEmpty {
                Text(text).fixedSize(horizontal: false, vertical: true).textSelection(.enabled)
            }
            let about = ["Commit \(validation.commit)", validation.contractVersion.map { "contract version \($0)" }, validation.validatorProfile.nonEmpty].compactMap { $0 }
            Text(about.joined(separator: " · ")).font(.ui(.caption)).foregroundStyle(.secondary)
            if validation.isBehind(head) {
                Label(head.map { "The pull request is at \($0.prefix(7)) now" } ?? "The branch has moved on since", systemImage: "clock.arrow.circlepath").font(.ui(.caption)).foregroundStyle(.orange)
            }
            if let when = validation.finishedAt ?? validation.createdAt {
                Text("\(validation.finishedAt == nil ? "Started" : "Finished") \(when, format: .relative(presentation: .named))").font(.ui(.caption)).foregroundStyle(.secondary)
            }
            HStack {
                if let id = validation.validatorTaskId { Button("Open Validator") { app.select(id) } }
                // A folder of the daemon's computer.
                if app.isDaemonHere, let folder = validation.evidenceDir.nonEmpty { Button("Show Evidence") { NSWorkspace.shared.selectFile(nil, inFileViewerRootedAtPath: folder) } }
            }
            .controlSize(.small)
        }
        .cardShape()
    }
}
