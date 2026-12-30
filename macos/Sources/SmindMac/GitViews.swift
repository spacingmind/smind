import AppKit
import SmindKit
import SwiftUI

/// The branch of the task: where it stands, and the next thing to do with it.
struct GitBar: View {
    @Environment(AppModel.self) private var app
    @Environment(\.openURL) private var openURL
    let task: TaskItem
    private var isUpdating: Bool { app.git.updatingPR.contains(task.id) }

    var body: some View {
        if let git = app.git.byTask[task.id], let branch = git.branch {
            HStack(spacing: 8) {
                Image(systemName: "arrow.triangle.branch").accessibilityHidden(true).foregroundStyle(.secondary)
                VStack(alignment: .leading, spacing: 1) {
                    Text(branch.name).lineLimit(1).truncationMode(.middle).textSelection(.enabled)
                    Text(standing(git)).font(.ui(.caption)).foregroundStyle(.secondary).lineLimit(1)
                }
                Spacer(minLength: 4)
                if isUpdating { ProgressView().controlSize(.small) }
                if !git.choices.isEmpty {
                    Menu {
                        ForEach(git.choices) { choice in
                            Button(choice.reason.map { "\(choice.name) (\($0))" } ?? choice.name) { run(choice.kind, git) }.disabled(!choice.isEnabled || isUpdating)
                        }
                        Divider()
                        Button("Change Base…") { app.sheet = .base(task) }
                        Button("Ask the Remote Now") { app.perform { try await app.git.refresh(task.id) } }
                    } label: {
                        Text(git.mainChoice?.name ?? "Branch")
                    } primaryAction: {
                        if let main = git.mainChoice { run(main.kind, git) }
                    }
                    .fixedSize()
                    .disabled(isUpdating)
                }
            }
            .font(.ui(.callout))
            .padding(.horizontal, 12)
            .padding(.vertical, 7)
            if git.hasConflicts {
                HStack {
                    Label("Conflicts with \(git.baseName)", systemImage: "exclamationmark.triangle.fill").foregroundStyle(.caution)
                        .help(git.conflict?.files?.prefix(12).joined(separator: "\n") ?? "")
                    Spacer()
                    Button("Update…") { app.sheet = .update(task) }.disabled(git.actions?["updateFromBase"]?.enabled != true)
                }
                .font(.ui(.callout))
                .padding(.horizontal, 12)
                .padding(.bottom, 7)
            }
            Divider()
        }
    }

    private func standing(_ git: TaskGit) -> String {
        var parts = ["from \(git.base?.ref.nonEmpty ?? "an unknown base")"]
        if let ahead = git.commits?.aheadOfBase, ahead > 0 { parts.append("\(ahead) ahead") }
        if let behind = git.commits?.behindBase, behind > 0 { parts.append("\(behind) behind") }
        if git.isPublished, let ahead = git.origin?.ahead, ahead > 0 { parts.append("\(ahead) to push") }
        if git.origin?.published == false { parts.append("not published") }
        return parts.joined(separator: ", ")
    }

    private func run(_ kind: GitChoice.Kind, _ git: TaskGit) {
        switch kind {
        case .push: app.sheet = .push(task)
        case .update: app.sheet = .update(task)
        case .createPR: app.sheet = .createPR(task)
        case .archive: app.sheet = .archive(task)
        case .viewPR: if let url = git.pr?.webURL { openURL(url) }
        case .updatePR: app.perform { try await app.git.updatePR(task.id) }
        }
    }
}

/// Publishes or pushes the branch, after saying where to.
struct PushSheet: View {
    @Environment(AppModel.self) private var app
    let task: TaskItem
    @State private var done: String?

    var body: some View {
        let git = app.git.byTask[task.id]
        let name = git?.pushName ?? "Push"
        ActionSheet(title: name, action: name, isEnabled: git?.actions?["push"]?.enabled != false, isFinished: done != nil) {
            done = try await app.git.push(task.id).summary
            return false
        } content: {
            Text(done ?? git?.pushPlan ?? "").fixedSize(horizontal: false, vertical: true)
        }
    }
}

/// Brings in what the base got since. When that stops on a conflict, the agent can finish it.
struct UpdateSheet: View {
    @Environment(AppModel.self) private var app
    let task: TaskItem
    @State private var rebases = false
    @State private var done: String?
    @State private var conflict: UpdateConflict?

    var body: some View {
        let git = app.git.byTask[task.id]
        if let conflict {
            ActionSheet(title: "The \(conflict.operation) stopped on conflicts", action: "Ask the Agent to Finish", isEnabled: app.chat.chatID != nil) {
                guard await app.chat.send(conflict.prompt) else { throw ActionFailure(app.chat.error ?? "The message was not sent.") }
                if let id = app.chat.chatID { app.workbench.show(chat: id) }
                return true
            } content: {
                Text("The worktree is in the middle of it. Finish it there, or let the agent do it.").fixedSize(horizontal: false, vertical: true)
                VStack(alignment: .leading, spacing: 3) {
                    ForEach(conflict.files.prefix(10), id: \.self) { Text($0).font(.code(.callout)).lineLimit(1).truncationMode(.head) }
                    if conflict.files.count > 10 { Text("and \(conflict.files.count - 10) more").foregroundStyle(.secondary) }
                }
            }
        } else {
            ActionSheet(
                title: git?.updateName ?? "Update", action: "Update", isEnabled: git?.actions?["updateFromBase"]?.enabled != false, isFinished: done != nil,
                mustStay: true
            ) {
                defer { app.worktree.refresh() }
                do { done = try await app.git.update(task.id, rebasing: rebases).summary } catch let stopped as UpdateConflict { conflict = stopped }
                return false
            } content: {
                Text(done ?? git?.updatePlan(rebasing: rebases) ?? "").fixedSize(horizontal: false, vertical: true)
                if done == nil {
                    Toggle("Rebase instead of merge", isOn: $rebases)
                    if rebases, git?.isPublished == true {
                        Label("The branch is already published. After a rebase it cannot be pushed as usual.", systemImage: "exclamationmark.triangle")
                            .font(.ui(.callout)).foregroundStyle(.caution).fixedSize(horizontal: false, vertical: true)
                    }
                }
            }
        }
    }
}

struct ActionFailure: LocalizedError {
    let errorDescription: String?
    init(_ text: String) { errorDescription = text }
}

/// Measures the task against another branch.
struct BaseSheet: View {
    @Environment(AppModel.self) private var app
    let task: TaskItem
    @State private var base = ""

    var body: some View {
        let name = base.trimmingCharacters(in: .whitespaces)
        ActionSheet(title: "Base of \(task.title)", action: "Save", isEnabled: !name.isEmpty) {
            try await app.git.setBase(name, of: task.id)
            app.worktree.refresh()
            return true
        } content: {
            Text("Changes, updates and a new pull request are measured against this branch. No files change.")
                .foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            BranchField(base: $base, workspaceID: task.workspaceID)
        }
        .onAppear { base = app.git.byTask[task.id]?.base?.ref ?? "" }
    }
}

/// A branch name, with the workspace's branches to pick from.
struct BranchField: View {
    @Environment(AppModel.self) private var app
    @Binding var base: String
    let workspaceID: Int64
    @State private var known: [String] = []

    var body: some View {
        HStack {
            TextField("Base branch", text: $base).textFieldStyle(.roundedBorder)
            Menu("Branches") { ForEach(known, id: \.self) { name in Button(name) { base = name } } }.fixedSize().disabled(known.isEmpty)
        }
        .task(id: workspaceID) { known = (try? await app.sidebar.branches(in: workspaceID))?.branches.map { list in
            list.reduce(into: [String]()) { if !$0.contains($1.name) { $0.append($1.name) } }
        } ?? [] }
    }
}

struct CreatePRSheet: View {
    @Environment(AppModel.self) private var app
    @Environment(\.dismiss) private var dismiss
    @Environment(\.openURL) private var openURL
    @AppStorage("draftPullRequests") private var isDraft = true
    let task: TaskItem
    @State private var base = ""
    @State private var preview: PRPreview?
    /// What the user wrote. Until then the daemon's proposal shows, and follows the base.
    @State private var title: String?
    @State private var text: String?
    @State private var error: String?
    @State private var existing: URL?
    @State private var isBusy = false

    private var ownBase: String? {
        let base = base.trimmingCharacters(in: .whitespaces)
        return base.isEmpty || base == app.git.byTask[task.id]?.base?.ref ? nil : base
    }

    private var new: NewPR {
        NewPR(taskID: task.id, base: ownBase, title: (title ?? preview?.defaults.title ?? "").trimmingCharacters(in: .whitespacesAndNewlines),
              body: text ?? preview?.defaults.body ?? "", isDraft: isDraft)
    }

    var body: some View {
        let git = app.git.byTask[task.id]
        VStack(alignment: .leading, spacing: 12) {
            Text("New Pull Request").font(.ui(.headline))
            HStack {
                Text(preview?.head.branch ?? git?.branch?.name ?? "").lineLimit(1).truncationMode(.middle)
                Image(systemName: "arrow.right").accessibilityLabel("into").foregroundStyle(.secondary)
                BranchField(base: $base, workspaceID: task.workspaceID)
            }
            if let parent = git?.base?.parentBranch.nonEmpty {
                Text(base == parent ? "Stacked on \(parent)." : "The parent task's branch is not published yet, so this goes to \(base).")
                    .font(.ui(.callout)).foregroundStyle(.secondary)
            }
            ForEach(preview?.blockers ?? [], id: \.code) { blocker in
                Label(blocker.reason, systemImage: "exclamationmark.triangle.fill").foregroundStyle(.caution).fixedSize(horizontal: false, vertical: true)
            }
            TextField("Title", text: Binding(get: { title ?? preview?.defaults.title ?? "" }, set: { title = $0 })).textFieldStyle(.roundedBorder)
            TextEditor(text: Binding(get: { text ?? preview?.defaults.body ?? "" }, set: { text = $0 }))
                .font(.code(.body))
                .frame(minHeight: 160)
                .overlay { RoundedRectangle(cornerRadius: 5).strokeBorder(.separator) }
                .accessibilityLabel("Description")
            HStack {
                Toggle("Draft", isOn: $isDraft)
                Spacer()
                if let preview {
                    let waiting = preview.uncommitted.count
                    Text("\(preview.commitCount) commit\(preview.commitCount == 1 ? "" : "s")" + (waiting > 0 ? ", \(waiting) uncommitted file\(waiting == 1 ? "" : "s") not included" : ""))
                        .font(.ui(.callout)).foregroundStyle(.secondary)
                } else if error == nil { ProgressView().controlSize(.small) }
            }
            if preview?.isCopy == true {
                Text("This opens from a rebased copy of the branch. Later commits are not added by themselves.").font(.ui(.callout)).foregroundStyle(.secondary)
            }
            if let error {
                HStack {
                    ErrorText(error)
                    if let existing { Button("View It") { openURL(existing) } }
                }
            }
            HStack {
                Spacer()
                Button("Cancel", role: .cancel) { dismiss() }.keyboardShortcut(.cancelAction).disabled(isBusy)
                Button("Create") { create() }
                    .keyboardShortcut(.defaultAction)
                    .disabled(isBusy || preview == nil || preview?.blockers?.isEmpty == false || new.problem != nil)
                    .help(new.problem ?? "")
            }
        }
        .padding(20)
        .frame(width: 580)
        .interactiveDismissDisabled(isBusy)
        .onAppear { base = git?.base?.prDefault.nonEmpty ?? git?.base?.ref ?? "" }
        .task(id: base) {
            // Not for every letter of a name that is being typed.
            try? await Task.sleep(for: .milliseconds(preview == nil ? 0 : 500))
            guard !Task.isCancelled else { return }
            do { (preview, error) = (try await app.git.preview(task.id, base: ownBase), nil) } catch {
                if !Task.isCancelled { (preview, self.error) = (nil, error.localizedDescription) }
            }
        }
    }

    private func create() {
        isBusy = true
        Task {
            defer { isBusy = false }
            do {
                _ = try await app.git.create(new)
                app.show(.pullRequest)
                dismiss()
            } catch {
                self.error = error.localizedDescription
                existing = (error as? RPCError)?.data?["url"]?.stringValue.flatMap(URL.init(string:)).flatMap { $0.scheme == "https" ? $0 : nil }
            }
        }
    }
}

struct ErrorText: View {
    let text: String
    init(_ text: String) { self.text = text }
    var body: some View { Text(text).font(.ui(.callout)).foregroundStyle(.trouble).textSelection(.enabled).fixedSize(horizontal: false, vertical: true).announces(text) }
}

// MARK: - Pull request

struct PullRequestPanel: View {
    @Environment(AppModel.self) private var app
    @Environment(\.openURL) private var openURL
    let task: TaskItem

    var body: some View {
        let page = app.pullRequest
        let hasPR = app.git.byTask[task.id]?.pr != nil
        Group {
            if !hasPR {
                ContentUnavailableView {
                    Label("No Pull Request", systemImage: "arrow.triangle.pull")
                } actions: {
                    if let choice = app.git.byTask[task.id]?.choices.first(where: { $0.kind == .createPR }) {
                        Button(choice.name) { app.sheet = .createPR(task) }.disabled(!choice.isEnabled).help(choice.reason ?? "")
                    }
                }
            } else if let details = page.details {
                ScrollView {
                    VStack(alignment: .leading, spacing: 18) {
                        head(details, page)
                        checks(details)
                        if !app.family.validations.isEmpty { ValidationList() }
                        reviews(details)
                        threads(details)
                    }
                    .padding(14)
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
            } else if let error = page.error {
                ContentUnavailableView {
                    Label("Cannot Show the Pull Request", systemImage: "exclamationmark.triangle")
                } description: { Text(error) } actions: { Button("Try Again") { Task { await page.refresh() } } }
            } else {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .onAppear { page.show(taskID: hasPR ? task.id : nil) }
        .onChange(of: "\(task.id) \(hasPR)") { page.show(taskID: hasPR ? task.id : nil) }
        .onDisappear { page.show(taskID: nil) }
    }

    @ViewBuilder private func head(_ pr: PRDetails, _ page: PullRequestPage) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(pr.title).font(.ui(.headline)).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
            HStack(spacing: 8) {
                Text("#\(pr.number)").foregroundStyle(.secondary)
                Text(pr.state == "merged" ? "Merged" : pr.state == "closed" ? "Closed" : pr.draft ? "Draft" : "Open")
                    .foregroundStyle(pr.state == "merged" ? .purple : pr.state == "closed" ? .trouble : .fine)
                if pr.mergeable == "conflicting" { Text("Conflicts").foregroundStyle(.caution) }
                Spacer()
                if page.isLoading { ProgressView().controlSize(.mini) }
                Button("Refresh", systemImage: "arrow.clockwise") { Task { await page.refresh() } }.labelStyle(.iconOnly).buttonStyle(.borderless)
                if let url = pr.webURL { Button("Open on GitHub", systemImage: "arrow.up.forward.square") { openURL(url) }.labelStyle(.iconOnly).buttonStyle(.borderless) }
            }
            .font(.ui(.callout))
            if let old = PullRequest.reason(stale: pr.stale) { Label(old, systemImage: "info.circle").font(.ui(.callout)).foregroundStyle(.secondary) }
            if let error = page.error { ErrorText(error) }
            Toggle(isOn: Binding(get: { page.watch?.isActive == true }, set: { on in app.perform { try await page.watch(on) } })) {
                Text("Watch this pull request")
                Text("sMind looks at it now and then, also while this page is closed, and tells you what changed.").font(.ui(.caption)).foregroundStyle(.secondary)
            }
            .toggleStyle(.switch)
            .controlSize(.small)
            .disabled(pr.state != "open" && page.watch?.isActive != true)
            if app.hub.tools.isOn("automations") {
                FollowUpRow(task: task, number: pr.number, isWatched: page.watch?.isActive == true)
            }
            if !pr.body.isEmpty {
                DisclosureGroup("Description") { MarkdownView(source: pr.body + (pr.bodyTruncated ? "\n\n…" : "")).padding(.top, 6) }
            }
        }
    }

    private func section(_ title: String, _ note: String, @ViewBuilder _ content: () -> some View) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                Text(title).font(.ui(.subheadline).bold())
                Text(note).font(.ui(.callout)).foregroundStyle(.secondary)
            }
            content()
        }
    }

    private func checks(_ pr: PRDetails) -> some View {
        let checks = pr.checks
        return section("Checks", checks.total == 0 ? "none" : [
            checks.failed > 0 ? "\(checks.failed) failed" : nil, checks.pending > 0 ? "\(checks.pending) running" : nil, checks.passed > 0 ? "\(checks.passed) passed" : nil,
        ].compactMap { $0 }.joined(separator: ", ")) {
            ForEach(checks.sorted) { CheckRow(check: $0, pr: pr) }
            if checks.truncated { Text("GitHub has more checks than are shown here.").font(.ui(.caption)).foregroundStyle(.secondary) }
        }
    }

    private func reviews(_ pr: PRDetails) -> some View {
        section("Reviews", pr.reviews.summary) {
            ForEach(Array((pr.reviews.items ?? []).enumerated()), id: \.offset) { _, review in
                VStack(alignment: .leading, spacing: 3) {
                    HStack(spacing: 5) {
                        Image(systemName: review.state == "approved" ? "checkmark.circle.fill" : review.state == "changes_requested" ? "exclamationmark.bubble.fill" : "bubble.left").accessibilityHidden(true)
                            .foregroundStyle(review.state == "approved" ? .fine : review.state == "changes_requested" ? .caution : .secondary)
                        Text(review.author).bold() + Text(" \(review.stateName)")
                    }
                    if !review.body.isEmpty { MarkdownView(source: review.body + (review.bodyTruncated ? " …" : "")) }
                }
                .font(.ui(.callout))
            }
            if let waiting = pr.reviews.awaiting, !waiting.isEmpty { Text("Waiting for \(waiting.formatted())").font(.ui(.callout)).foregroundStyle(.secondary) }
        }
    }

    private func threads(_ pr: PRDetails) -> some View {
        let all = pr.threads.items ?? []
        return section("Conversations", all.isEmpty ? "none" : "\(pr.unresolved.count) unresolved") {
            if !pr.unresolved.isEmpty { Button("Send All Unresolved to the Agent") { app.write(toChat: pr.promptForUnresolved(), app.chat.draftKey) } }
            ForEach(all.filter { !$0.isResolved } + all.filter(\.isResolved)) { ConversationView(thread: $0, pr: pr) }
            if pr.threads.truncated { Text("GitHub has more conversations than are shown here.").font(.ui(.caption)).foregroundStyle(.secondary) }
        }
    }
}

private struct CheckRow: View {
    @Environment(AppModel.self) private var app
    @Environment(\.openURL) private var openURL
    let check: PRDetails.Check
    let pr: PRDetails
    @State private var showsLog = false
    @State private var log: CheckLog?
    @State private var error: String?
    @State private var isSending = false

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 7) {
                Button { showsLog.toggle() } label: {
                    HStack(spacing: 7) {
                        if check.state == "pending" { ProgressView().controlSize(.mini) } else {
                            Image(systemName: check.state == "failure" ? "xmark.circle.fill" : check.state == "success" ? "checkmark.circle.fill" : "minus.circle")
                                .accessibilityLabel(["failure": "Failed", "success": "Passed"][check.state] ?? "Skipped")
                                .foregroundStyle(check.state == "failure" ? .trouble : check.state == "success" ? .fine : .secondary)
                        }
                        Text(check.name).lineLimit(1).truncationMode(.middle)
                    }
                    .contentShape(.rect)
                }
                .buttonStyle(.plain)
                .help(showsLog ? "Hide the log" : "Show the end of the log")
                Spacer(minLength: 4)
                if let duration = check.duration { Text(duration.formatted(.units(allowed: [.hours, .minutes, .seconds], width: .narrow, maximumUnitCount: 2))).foregroundStyle(.secondary) }
                Button("Send to Agent", systemImage: "text.bubble") { send() }.labelStyle(.iconOnly).buttonStyle(.borderless).disabled(isSending)
                    .help("Put this check and its log in the message")
                if let url = check.url.flatMap(URL.init(string:)), url.scheme == "https" {
                    Button("Open \(check.name)", systemImage: "arrow.up.forward.square") { openURL(url) }.labelStyle(.iconOnly).buttonStyle(.borderless)
                }
            }
            if showsLog {
                if let log {
                    ScrollView([.vertical, .horizontal]) { Text(log.text.isEmpty ? "The log is empty." : log.text).font(.code(.caption)).textSelection(.enabled).fixedSize().padding(8) }
                        .defaultScrollAnchor(.bottomLeading)
                        .frame(maxWidth: .infinity, maxHeight: 260, alignment: .leading)
                        .background(.background.secondary, in: .rect(cornerRadius: 6))
                } else if let error { ErrorText(error) } else { ProgressView().controlSize(.small) }
            }
        }
        .font(.ui(.callout))
        .task(id: "\(showsLog) \(check.state)") {
            guard showsLog else { return }
            do { (log, error) = (try await app.pullRequest.log(of: check), nil) } catch { self.error = error.localizedDescription }
        }
    }

    private func send() {
        isSending = true
        let key = app.chat.draftKey
        Task {
            // A check without a log is still worth its name.
            let log = try? await app.pullRequest.log(of: check)
            app.write(toChat: pr.prompt(check, log: log), key)
            isSending = false
        }
    }
}

private struct ConversationView: View {
    @Environment(AppModel.self) private var app
    let thread: PRDetails.Conversation
    let pr: PRDetails
    @State private var isOpen: Bool

    init(thread: PRDetails.Conversation, pr: PRDetails) {
        self.thread = thread
        self.pr = pr
        _isOpen = State(initialValue: !thread.isResolved)
    }

    var body: some View {
        DisclosureGroup(isExpanded: $isOpen) {
            VStack(alignment: .leading, spacing: 8) {
                ForEach(Array((thread.comments ?? []).enumerated()), id: \.offset) { _, comment in
                    VStack(alignment: .leading, spacing: 2) {
                        Text(comment.author).bold()
                        MarkdownView(source: comment.body + (comment.bodyTruncated ? " …" : ""))
                    }
                }
                HStack {
                    Button("Send to Agent") { app.write(toChat: pr.prompt(thread), app.chat.draftKey) }
                    // GitHub's text: only a file of this worktree opens.
                    if !thread.isOutdated, let place = FilePlace(thread.place, in: nil) { Button("Open File") { app.openFile(place.path, line: place.line) } }
                }
            }
            .padding(.vertical, 6)
        } label: {
            HStack {
                Text(thread.place).lineLimit(1).truncationMode(.head)
                Spacer()
                if thread.isResolved { Text("Resolved").foregroundStyle(.secondary) } else if thread.isOutdated { Text("Outdated").foregroundStyle(.secondary) }
            }
        }
        .font(.ui(.callout))
    }
}
