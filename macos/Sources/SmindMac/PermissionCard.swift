import SmindKit
import SwiftUI

struct PermissionCard: View {
    @Environment(AppModel.self) private var app
    let run: RunEntry
    let request: PendingPermission
    @State private var answering = Answering()
    @State private var givesReason = false
    @State private var reason = ""

    var body: some View {
        AskCard(title: "Permission needed", symbol: "hand.raised.fill") {
            Text(request.summary)
                .textSelection(.enabled)
            if let detail = request.detail { PermissionDetailView(request: request, detail: detail) }
            AnswerError(text: answering.error)
            buttons.disabled(answering.isBusy)
            if givesReason { reasonField.disabled(answering.isBusy) }
            if let offer = request.detail?.grant, let once = request.offered.first(where: { $0.kind == "allow_once" }) {
                GrantControl(offer: offer) { projectCode in
                    answering.run { try await app.chat.alwaysAllow(request, with: once, projectCode: projectCode, in: run) }
                }
                .disabled(answering.isBusy)
            }
        }
    }

    private var buttons: some View {
        // Long labels take a row of their own rather than being cut off.
        ViewThatFits(in: .horizontal) {
            HStack { options }
            VStack(alignment: .leading) { options }
        }
    }

    @ViewBuilder private var options: some View {
        ForEach(request.offered) { option in
            if option.id == request.recommended?.id {
                Button(option.label) { answer(option) }.buttonStyle(.borderedProminent)
            } else {
                Button(option.label, role: option.allows ? nil : .destructive) { answer(option) }
            }
        }
        if request.offered.contains(where: { !$0.allows }) {
            Button(givesReason ? "Hide Reason" : "Deny with Reason…") { givesReason.toggle() }
                .buttonStyle(.link)
        }
    }

    private var reasonField: some View {
        VStack(alignment: .leading, spacing: 4) {
            TextField("Tell the agent what to do instead", text: $reason, axis: .vertical)
                .lineLimit(2...4)
                .onChange(of: reason) { reason = reason.clamped(to: DenyReason.maxLength) }
            Text("Sent with your denial.").font(.caption).foregroundStyle(.secondary)
        }
    }

    private func answer(_ option: PermissionOption) {
        answering.run { try await app.chat.answer(request, with: option, reason: reason, in: run) }
    }
}

private struct PermissionDetailView: View {
    @Environment(AppModel.self) private var app
    let request: PendingPermission
    let detail: PermissionDetail
    @State private var showsBody: Bool

    init(request: PendingPermission, detail: PermissionDetail) {
        self.request = request
        self.detail = detail
        // Open when the text itself is what to judge: a new file, or an edit that loses most of one.
        _showsBody = State(initialValue: detail.isNewFile || detail.largeShrink == true)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 7) {
            if let path = detail.path {
                Text(path)
                    .font(.callout.monospaced())
                    .lineLimit(1)
                    .truncationMode(.middle)
                    .help(path)
                    .textSelection(.enabled)
            }
            if let size = detail.size { Text(size).foregroundStyle(.secondary) }
            if detail.replacesExisting == true { warning("Replaces an existing file") }
            if detail.outsideWorktree == true { warning("Outside the task's folder") }
            if detail.largeShrink == true, let old = detail.existingLines, let new = detail.newLines {
                Label("Overwrites \(old) lines with \(new): most of the file will be lost", systemImage: "exclamationmark.triangle.fill")
                    .foregroundStyle(.red)
            }
            if detail.redacted == true { Text("The existing contents are hidden.").foregroundStyle(.secondary) }
            if let text = detail.diff ?? detail.preview {
                DisclosureGroup(detail.diff == nil ? "Preview" : "Changes", isExpanded: $showsBody) {
                    if detail.diff == nil { CodeBlock(text: text) } else { DiffText(text: text) }
                }
            }
            if let rule = detail.gitRule { gitRule(rule) }
            if let policy = detail.policy, let id = policy.ruleId {
                Label("Rule \(id)" + (policy.why.map { ": \($0)" } ?? ""), systemImage: "checklist").foregroundStyle(.secondary)
            }
            if detail.gitRule == nil, let command = detail.policy?.normalized ?? detail.command { CodeBlock(text: command) }
            if detail.truncated == true { Text("Only a part is shown.").foregroundStyle(.secondary) }
            ForEach(detail.heredocs ?? [], id: \.self) { heredoc in
                HeredocView(heredoc: heredoc) { try await app.chat.reveal(heredoc, of: request) }
            }
        }
        .font(.callout)
    }

    private func warning(_ text: String) -> some View {
        Label(text, systemImage: "exclamationmark.triangle").foregroundStyle(.orange)
    }

    @ViewBuilder private func gitRule(_ rule: PermissionDetail.GitRule) -> some View {
        Label(rule.label, systemImage: "arrow.triangle.branch").foregroundStyle(.secondary)
        CodeBlock(text: rule.command)
        let target = [rule.remote.map { "Remote \($0)" }, rule.branch.map { "Branch \($0)" }].compactMap { $0 }
        if !target.isEmpty { Text(target.joined(separator: " · ")).foregroundStyle(.secondary) }
        if let files = rule.stagedFiles, !files.isEmpty {
            let more = files.count - 8
            Text(files.prefix(8).joined(separator: "\n") + (more > 0 || rule.stagedTruncated == true ? "\nand more" : ""))
                .font(.callout.monospaced())
                .textSelection(.enabled)
        }
        if let note = rule.note { Text(note).foregroundStyle(.secondary) }
    }
}

/// Text in the form of a unified diff, one color per kind of line.
struct DiffText: View {
    let text: String

    var body: some View {
        ScrollView([.horizontal, .vertical]) {
            Text(colored)
                .font(.callout.monospaced())
                .textSelection(.enabled)
                .fixedSize()
                .padding(10)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
        .frame(maxHeight: 260)
        .background(.background.secondary, in: .rect(cornerRadius: 8))
        .overlay { RoundedRectangle(cornerRadius: 8).strokeBorder(.separator) }
    }

    private var colored: AttributedString {
        var all = AttributedString()
        for line in text.split(separator: "\n", omittingEmptySubsequences: false) {
            var part = AttributedString(line + "\n")
            switch line.first {
            case "+": part.foregroundColor = .green
            case "-": part.foregroundColor = .red
            case "@": part.foregroundColor = .secondary
            default: break
            }
            all += part
        }
        return all
    }
}

/// A heredoc's body is not part of the event stream, so it loads when first asked for.
struct HeredocView: View {
    let heredoc: PermissionDetail.Heredoc
    let load: @MainActor () async throws -> HeredocBody
    @State private var isOpen = false
    @State private var content: HeredocBody?
    @State private var error: String?

    var body: some View {
        DisclosureGroup("Heredoc (\(heredoc.bytes) bytes)", isExpanded: $isOpen) {
            if let content {
                CodeBlock(text: content.text)
                if content.redacted { Text("Something that looks like a secret is masked.").foregroundStyle(.secondary) }
                if content.truncated { Text("Only the start is shown.").foregroundStyle(.secondary) }
            } else if let error {
                HStack {
                    Text(error).foregroundStyle(.red)
                    Button("Try Again") { self.error = nil }
                }
            } else {
                ProgressView()
                    .controlSize(.small)
                    .task {
                        do { content = try await load() } catch {
                            self.error = error.localizedDescription
                        }
                    }
            }
        }
    }
}

/// Saves the command as always allowed in the project, with its exact scope shown first.
private struct GrantControl: View {
    let offer: PermissionDetail.GrantOffer
    let save: (_ projectCode: Bool) -> Void
    @State private var allowsProjectCode = false

    var body: some View {
        DisclosureGroup("Always allow in this project…") {
            VStack(alignment: .leading, spacing: 8) {
                CodeBlock(text: offer.command)
                LabeledContent("Project", value: offer.project + (offer.folder.map { $0.isEmpty ? "" : " (\($0))" } ?? ""))
                LabeledContent("Lasts", value: "\(offer.expiresInDays) days, or until you revoke it")
                if let note = offer.note { Text(note).foregroundStyle(.secondary) }
                if offer.needsOptIn {
                    Toggle(
                        offer.optInLabel ?? "Also allow running this project's code (the agent can change it)",
                        isOn: $allowsProjectCode
                    )
                }
                Button("Always Allow in This Project") { save(offer.needsOptIn && allowsProjectCode) }
                    .disabled(offer.needsOptIn && !allowsProjectCode)
            }
            .padding(.top, 4)
        }
        .font(.callout)
    }
}
