import Foundation

/// Older turns that a summary stands in for when the agent starts its next turn. The turns stay stored.
public struct Compaction: Decodable, Identifiable, Equatable, Sendable {
    public struct Omitted: Decodable, Equatable, Sendable {
        public var toolCalls, toolFailures, permissionDecisions: Int?
    }

    public var id: Int64
    public var createdAt: Date
    public var actor: String
    public var summary: String
    public var turnsSummarised: Int
    public var turnsKept: Int
    public var tokenEstimate: Int
    public var omitted: Omitted?
    /// A turn has started from it, so it can no longer be taken back.
    public var delivered: Bool
    public var restoredAt: Date?
    public var active: Bool
}

/// Where a chat went on with another agent.
public struct ChatBoundary: Decodable, Identifiable, Equatable, Sendable {
    public var id: Int64
    public var fromProvider: String
    public var toProvider: String
    public var afterRunId: String?
    /// "switch" or "fallback".
    public var reason: String?
    public var carryMode: String?
}

/// What undoing the file changes of a turn did, or would do.
public struct UndoResult: Decodable, Equatable, Sendable {
    public struct Path: Decodable, Equatable, Sendable {
        public var path: String
        public var action: String?
        public var reason: String?
    }

    public var outcome: String
    public var reason: String?
    public var paths: [Path]?

    var isShared: Bool { reason == "shared_worktree" }
    public var canGoOn: Bool { outcome == "dry_run" || isShared }

    /// Nil when nothing stands in the way.
    public var obstacle: String? {
        switch reason {
        case nil, "": canGoOn ? nil : "Nothing was restored."
        case "changed_since": "A file changed after this turn, so nothing was restored."
        case "secret_path": "This turn changed a credential file, so nothing was restored."
        case "no_record": "The daemon has no record of what this turn changed."
        case "too_large": "This turn changed too much to undo."
        case "run_active": "A turn is still running in this task."
        case "head_moved": "The branch moved after this turn, so nothing was restored."
        case "turn_committed": "This turn made a commit, so nothing was restored."
        case "already_undone": "These files were already undone."
        case "shared_worktree": "Another chat used this worktree during this turn. Its changes to these files go too."
        case "partially_undone": "An earlier undo stopped part way. This finishes the files that still match."
        default: "Nothing was restored."
        }
    }
}

extension ChatModel {
    private struct OfChat: Encodable, Sendable { var chatId: Int64 }

    /// Which agent ran the turn before this one, also when that turn is not on screen.
    public func provider(before run: RunEntry) -> String? {
        guard let index = history.firstIndex(where: { $0.id == run.id }), index > 0 else { return nil }
        return history[index - 1].provider
    }

    public var compaction: Compaction? { compactions.first { $0.active } }

    /// Reads what older daemons do not have, so a failure only means there is nothing to show.
    func loadHistory(of chatID: Int64, _ client: RPCClient) async {
        struct Reply<Item: Decodable & Sendable>: Decodable, Sendable { var items: [Item]? }
        async let found: Reply<Compaction>? = client.call("chat.compactions", OfChat(chatId: chatID))
        async let switches: Reply<ChatBoundary>? = client.call("chat.boundaries", OfChat(chatId: chatID))
        let (compactions, boundaries) = ((try? await found)??.items ?? [], (try? await switches)??.items ?? [])
        guard self.chatID == chatID, !Task.isCancelled else { return }
        if self.compactions != compactions { self.compactions = compactions }
        if self.boundaries != boundaries { self.boundaries = boundaries }
        guard let taskID, history.contains(where: \.hitLimit) else { return }
        struct OfTask: Encodable, Sendable { var taskId: Int64 }
        let all = (try? await client.list("run.list", OfTask(taskId: taskID), of: RunSummary.self)) ?? []
        guard self.chatID == chatID, !Task.isCancelled else { return }
        successors = Dictionary(all.compactMap { run in run.failoverOf.nonEmpty.map { ($0, run) } }, uniquingKeysWith: { first, _ in first })
    }

    /// Lets a summary stand in for all but the last turns.
    public func compact(keeping turns: Int) async throws {
        struct Params: Encodable, Sendable { var chatId: Int64; var keepTurns: Int }
        guard let chatID else { return }
        let client = try connected()
        try await client.send("chat.compact", Params(chatId: chatID, keepTurns: turns))
        await loadHistory(of: chatID, client)
    }

    /// Takes the summary back, as long as no turn has started from it.
    public func restoreCompaction() async throws {
        guard let chatID else { return }
        let client = try connected()
        try await client.send("chat.compactRestore", OfChat(chatId: chatID))
        await loadHistory(of: chatID, client)
    }

    /// Goes back to just before the chat moved to another agent. Later turns leave the chat.
    public func rewind(to boundary: ChatBoundary) async throws {
        struct Params: Encodable, Sendable { var chatId, boundaryId: Int64 }
        guard let chatID else { return }
        try await connected().send("chat.rewind", Params(chatId: chatID, boundaryId: boundary.id))
        reload()
    }

    /// Puts the files a turn changed back as they were before it. The chat stays.
    public func undoFiles(of run: RunEntry, after preview: UndoResult?) async throws -> UndoResult {
        struct Params: Encodable, Sendable { var runId: String; var dryRun: Bool; var confirmShared: Bool }
        return try await connected().call("turn.undo", Params(
            runId: run.id, dryRun: preview == nil, confirmShared: preview?.isShared == true
        ))
    }

    /// The summary of earlier turns that the agent got when the chat moved to it.
    public func carriedSummary(of run: RunEntry) async throws -> String {
        struct Params: Encodable, Sendable { var runId: String }
        struct Reply: Decodable, Sendable { var summary: String }
        let reply: Reply = try await connected().call("run.carriedSummary", Params(runId: run.id))
        return reply.summary
    }

    /// The whole chat as one page that needs nothing from the network.
    public func exportHTML() async throws -> String {
        guard let chat else { return "" }
        let client = try connected()
        var turns: [ChatPage.Turn] = []
        for row in history {
            // Turns further up may not be loaded, and reading one may have failed.
            let entry = runs.first { $0.id == row.id && !$0.isLoading && $0.hasLog } ?? RunEntry(row)
            if entry.isLoading {
                do { try await Self.readLog(entry, client) } catch {
                    // A page with a hole in it would look like the whole chat.
                    throw AttachmentError(errorDescription: "The answer to “\(row.prompt.prefix(60))” could not be read, so nothing was exported. \(error.localizedDescription)")
                }
            }
            try Task.checkCancellation()
            var turn = ChatPage.Turn(run: row, items: entry.items, isTruncated: entry.isTruncated)
            for file in entry.attachments where file.isImage && file.hasBytes {
                if let data = try? await contents(of: file, in: entry), data.count <= ChatPage.maxImageBytes { turn.images[file.id] = data }
            }
            turn.attachments = entry.attachments
            turns.append(turn)
        }
        return ChatPage(title: chat.name, turns: turns).html { [options] in options.provider($0)?.label ?? $0 }
    }
}

/// A chat as a web page. Every text in it is untrusted and escaped, and it loads nothing.
struct ChatPage {
    static let maxImageBytes = 5 << 20

    struct Turn {
        var run: RunSummary
        var items: [TimelineItem]
        var isTruncated = false
        var attachments: [Attachment] = []
        var images: [String: Data] = [:]
    }

    var title: String
    var turns: [Turn]
    var date = Date()

    static func escape(_ text: String) -> String {
        var out = ""
        out.reserveCapacity(text.utf8.count)
        for character in text.unicodeScalars {
            switch character {
            case "&": out += "&amp;"
            case "<": out += "&lt;"
            case ">": out += "&gt;"
            case "\"": out += "&quot;"
            case "'": out += "&#39;"
            default: out.unicodeScalars.append(character)
            }
        }
        return out
    }

    func html(label: (String) -> String) -> String {
        var body = ""
        var provider: String?
        for turn in turns {
            if let provider, provider != turn.run.provider {
                body += "<p class=\"boundary\">Continued on \(Self.escape(label(turn.run.provider)))</p>\n"
            }
            provider = turn.run.provider
            body += section(turn, label: label(turn.run.provider))
        }
        let name = Self.escape(title)
        return """
        <!DOCTYPE html>
        <html lang="en">
        <head>
        <meta charset="utf-8">
        <meta name="viewport" content="width=device-width, initial-scale=1">
        <meta name="referrer" content="no-referrer">
        <meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline'">
        <title>\(name)</title>
        <style>
        :root { color-scheme: light dark; }
        body { font: 15px/1.5 system-ui, sans-serif; max-width: 860px; margin: 0 auto; padding: 24px; }
        section { margin: 28px 0; }
        pre { white-space: pre-wrap; overflow-wrap: anywhere; font: inherit; margin: 0; }
        .code { font: 13px/1.45 ui-monospace, monospace; }
        .prompt, details { background: rgb(128 128 128 / 12%); border-radius: 8px; padding: 10px 12px; margin: 10px 0; }
        .meta, .note, .boundary { color: rgb(128 128 128); font-size: 13px; }
        .boundary { text-align: center; }
        .error { color: rgb(200 50 50); }
        img { max-width: 100%; }
        </style>
        </head>
        <body>
        <h1>\(name)</h1>
        <p class="meta">Exported \(Self.escape(date.formatted(date: .long, time: .shortened))). A chat can hold sensitive content.</p>
        \(turns.isEmpty ? "<p>No turns in this chat.</p>" : body)
        </body>
        </html>

        """
    }

    private func section(_ turn: Turn, label: String) -> String {
        var out = "<section>\n<p class=\"meta\">\(Self.escape(turn.run.startedAt.formatted(date: .abbreviated, time: .shortened))) · \(Self.escape(label))</p>\n"
        out += "<div class=\"prompt\"><pre>\(Self.escape(turn.run.prompt))</pre>\(turn.attachments.map { attachment($0, turn) }.joined())</div>\n"
        if turn.isTruncated { out += "<p class=\"note\">The oldest part of this turn is left out because it is very long.</p>\n" }
        for item in turn.items { out += row(item) }
        if let error = turn.run.error, !error.isEmpty { out += "<p class=\"error\">\(Self.escape(error))</p>\n" }
        return out + "</section>\n"
    }

    private func attachment(_ file: Attachment, _ turn: Turn) -> String {
        let name = Self.escape(file.label)
        guard let data = turn.images[file.id], let type = file.mimeType, type.hasPrefix("image/") else { return "<p class=\"meta\">Attached: \(name)</p>" }
        return "<p><img alt=\"\(name)\" src=\"data:\(Self.escape(type));base64,\(data.base64EncodedString())\"></p>"
    }

    private func row(_ item: TimelineItem) -> String {
        func text(_ text: String, _ kind: String = "") -> String { "<pre\(kind)>\(Self.escape(text))</pre>" }
        func fold(_ title: String, _ content: String) -> String { "<details><summary>\(Self.escape(title))</summary>\(content)</details>\n" }
        switch item.kind {
        case .assistant(let words): return "<p>\(text(words))</p>\n"
        case .user(let words): return "<div class=\"prompt\">\(text(words))</div>\n"
        case .thinking(let words): return fold("Thinking", text(words))
        case .note(let words): return "<p class=\"note\">\(Self.escape(words))</p>\n"
        case .plan(let entries):
            return "<ul>" + entries.map { "<li>\(Self.escape($0.text)) <span class=\"meta\">\(Self.escape($0.status))</span></li>" }.joined() + "</ul>\n"
        case .tool(let call):
            let parts = [call.command, call.diff, call.output].compactMap { $0.nonEmpty }
            return fold(call.headline, parts.map { text($0, " class=\"code\"") }.joined(separator: "<hr>"))
        }
    }
}
