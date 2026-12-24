import Foundation

/// The agent's session cannot branch at this turn. A new chat can still start from a summary of the turns before.
public struct ForkUnavailable: Error, Equatable, Sendable {
    public var reason: String
}

/// Actions on chats. Each throws the daemon's own words, for the sheet that asked.
extension ChatModel {
    public func rename(_ chat: Chat, to title: String) async throws {
        struct Params: Encodable, Sendable { var id: Int64; var title: String }
        let title = title.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !title.isEmpty, title != chat.title else { return }
        let renamed: Chat = try await connected().call("chat.rename", Params(id: chat.id, title: title))
        update(renamed)
    }

    /// Its history stays with the task, but it leaves the list. The daemon refuses while it runs.
    public func archive(_ chat: Chat) async throws {
        struct Params: Encodable, Sendable { var id: Int64 }
        try await connected().send("chat.archive", Params(id: chat.id))
    }

    /// Goes on from this turn in a new chat. The first try branches the agent's own session, which keeps its memory.
    /// When that throws `ForkUnavailable`, a second one with a summary is possible.
    public func fork(at run: RunEntry, withSummary: Bool = false) async throws {
        guard let chatID else { return }
        show(new: try await fork(chatID, at: run.id, kind: "fork", withSummary: withSummary))
    }

    /// Opens a new chat that ends just before this turn, with its prompt in the message field to change and send. This
    /// chat stays as it is.
    public func retry(_ run: RunEntry, withSummary: Bool = false) async throws {
        guard let chatID, let taskID else { return }
        // First, so that a file that cannot be read leaves no empty chat behind.
        var files: [(Attachment, Data)] = []
        for file in run.attachments where file.hasBytes { files.append((file, try await contents(of: file, in: run))) }
        let new: Chat
        if let anchor = anchor(before: run.id) {
            new = try await fork(chatID, at: anchor, kind: "retry", withSummary: withSummary)
        } else if let origin = chat?.fork {
            new = try await fork(origin.parentChatId, at: origin.forkedAtRunId, kind: "retry", withSummary: withSummary)
        } else {
            struct Params: Encodable, Sendable { var taskId: Int64 }
            new = try await connected().call("chat.create", Params(taskId: taskID))
        }
        setDraft(run.prompt, for: .chat(new.id))
        // Otherwise the prompt could go to another model than the one it was written for.
        options.seed(RunConfig(run.summary), in: new.id)
        name(run.attachments, with: run.prompt, in: .chat(new.id))
        for (file, data) in files {
            attach(file.name ?? file.id, file.mimeType ?? "application/octet-stream", data, to: .chat(new.id))
        }
        show(new: new)
    }

    /// The last turn before this one that ended well: only such a turn can be branched from.
    func anchor(before runID: String) -> String? {
        guard let index = history.firstIndex(where: { $0.id == runID }) else { return nil }
        return history[..<index].last { $0.status == .done }?.id
    }

    /// What a chat forked with a summary told its agent about the turns before.
    public func forkSummary(of chat: Chat) async throws -> String {
        struct Params: Encodable, Sendable { var chatId: Int64 }
        struct Reply: Decodable, Sendable { var seed: String }
        let reply: Reply = try await connected().call("chat.forkSeed", Params(chatId: chat.id))
        return reply.seed
    }

    private func fork(_ chatID: Int64, at runID: String, kind: String, withSummary: Bool) async throws -> Chat {
        struct Params: Encodable, Sendable { var chatId: Int64; var atRunId, mode, kind: String }
        do {
            return try await connected().call("chat.fork", Params(
                chatId: chatID, atRunId: runID, mode: withSummary ? "seeded" : "native", kind: kind
            ))
        } catch let failure as RPCError where failure.code == "fork_unavailable" && !withSummary {
            let reason = failure.data?["reason"]?.stringValue ?? ""
            // These pass: the same fork can work a moment later, so there is no reason to give up the agent's memory.
            if ["native_session_in_use", "rebuild_busy"].contains(reason) {
                throw RPCError(message: "The session cannot be forked right now: \(Self.words(for: reason)).", code: failure.code)
            }
            guard failure.data?["seededAvailable"] == .bool(true) else { throw failure }
            throw ForkUnavailable(reason: Self.words(for: reason))
        }
    }

    private static func words(for reason: String) -> String {
        switch reason {
        case "fork_unsupported": "this agent has no session fork"
        case "native_session_missing": "its session file is gone"
        case "native_session_in_use": "the chat is still running"
        case "slice_not_found": "this turn cannot be told apart in the session"
        case "format_drift": "the session format was not recognised"
        case "provider_cannot_rebuild": "no session was recorded for this turn"
        case "rebuild_busy": "the daemon is busy, try again"
        default: "unavailable"
        }
    }
}
