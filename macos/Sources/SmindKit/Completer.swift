import Foundation
import Observation

/// The list that opens above the composer for `@`, which names a file of the task's worktree, and for `/`, which
/// inserts a plugin's prompt. It only ever changes the text; it never sends. Carets count UTF-16 units, as AppKit does.
@MainActor
@Observable
public final class Completer {
    public enum Row: Identifiable, Equatable, Sendable {
        case file(String)
        case command(SlashCommand)

        public var id: String {
            switch self {
            case .file(let path): "@" + path
            case .command(let command): "/" + command.label
            }
        }
    }

    public struct Edit: Equatable, Sendable {
        public var text: String
        public var caret: Int
    }

    static let limit = 30

    public private(set) var rows: [Row] = []
    public private(set) var active = 0
    public private(set) var isOpen = false
    public private(set) var isLoading = false
    /// Why a plugin's command gave no text.
    public private(set) var error: String?
    public private(set) var isRunning = false

    private var token: Token?
    private var dismissed: Token.Kind?
    private var text = ""
    public private(set) var commands: [SlashCommand] = []
    private var paths: [String] = []
    private var pathsTaskID: Int64?
    private var pathsLoadedAt: ContinuousClock.Instant?
    private var taskID: Int64?
    @ObservationIgnored private var client: RPCClient?
    @ObservationIgnored private var generation = 0

    func connected(_ client: RPCClient) {
        self.client = client
        loadCommands()
    }

    func disconnected() {
        client = nil
        close()
        pathsLoadedAt = nil
        paths = []
        pathsTaskID = nil
        commands = []
        isLoading = false
    }

    func open(taskID: Int64?) {
        self.taskID = taskID
        close()
    }

    func handle(_ n: DaemonNotification) {
        if n.meansRefetch || n.topic == "plugin.updated" { loadCommands() }
        // An agent may have made files.
        if n.meansRefetch || n.topic == "run.status" { pathsLoadedAt = nil }
    }

    // MARK: - Typing

    /// Call when the text or the caret changes.
    public func update(text: String, caret: Int) {
        let next = Token.active(in: text, caret: caret)
        if next?.kind != token?.kind { dismissed = nil }
        if next != token || text != self.text {
            generation += 1
            isRunning = false
            error = nil
            active = 0
        }
        token = next
        self.text = text
        if case .file = next?.kind { loadPathsIfNeeded() }
        refresh()
    }

    public func move(_ step: Int) {
        guard !rows.isEmpty else { return }
        active = (active + step + rows.count) % rows.count
    }

    public func highlight(_ index: Int) { if rows.indices.contains(index) { active = index } }

    /// Closes the list until another token starts.
    public func dismiss() {
        dismissed = token?.kind
        generation += 1
        isRunning = false
        refresh()
    }

    private func close() {
        token = nil
        text = ""
        generation += 1
        isRunning = false
        refresh()
    }

    /// The text with the picked row in place. Nil when there is nothing to pick, the plugin failed, or the text changed
    /// while the plugin was asked.
    public func pick(_ row: Row? = nil) async -> Edit? {
        guard let token, !isRunning, let row = row ?? (rows.indices.contains(active) ? rows[active] : nil) else { return nil }
        switch row {
        case .file(let path): return token.replaced(in: text, with: Mention.token(path) + " ", swallowsSpace: true)
        case .command(let command):
            guard let rpc = command.rpc else { return token.replaced(in: text, with: command.text) }
            struct Params: Encodable, Sendable {
                struct Inner: Encodable, Sendable { var command: String; var args = "" }
                var pluginId, rpc: String
                var params: Inner
            }
            struct Reply: Decodable, Sendable { var prompt: String }
            generation += 1
            let mine = generation
            isRunning = true
            defer { if mine == generation { isRunning = false } }
            do {
                guard let client else { throw ConnectionClosedError(reason: "Not connected to the daemon.") }
                let reply: Lossy<Reply> = try await client.call("plugin.call", Params(
                    pluginId: command.source, rpc: rpc, params: .init(command: command.qualified)
                ))
                guard mine == generation else { return nil }
                guard let prompt = reply.value?.prompt, SlashCommand.isUsable(prompt) else {
                    error = "Plugin \(command.source) did not return prompt text for /\(command.label)."
                    return nil
                }
                return token.replaced(in: text, with: prompt)
            } catch {
                if mine == generation { self.error = error.localizedDescription }
                return nil
            }
        }
    }

    private func refresh() {
        switch token?.kind {
        case _ where token == nil || token?.kind == dismissed: rows = []
        case .command: rows = SlashCommand.rank(commands, token?.query ?? "").map(Row.command)
        case .file: rows = Fuzzy.rank(pathsTaskID == taskID ? paths : [], token?.query ?? "", limit: Self.limit).map(Row.file)
        case nil: rows = []
        }
        if case .file = token?.kind, token?.kind != dismissed {
            isOpen = isLoading || !rows.isEmpty
        } else {
            isOpen = !rows.isEmpty
        }
        active = min(active, max(rows.count - 1, 0))
    }

    // MARK: - Loading

    private func loadCommands() {
        guard let client else { return }
        Task { [weak self] in
            // An older daemon, or one with plugins off, has none.
            let found = (try? await client.list("plugin.commands", NoParams(), of: PluginCommand.self)) ?? []
            guard self?.client === client else { return }
            self?.commands = SlashCommand.list(found)
            self?.refresh()
        }
    }

    /// The files of the open task whose path fits best, for a list elsewhere in the app.
    public func files(matching query: String, limit: Int) -> [String] {
        Fuzzy.rank(pathsTaskID == taskID ? paths : [], query.trimmingCharacters(in: .whitespaces), limit: limit)
    }

    /// Reads the files of the open task unless they are known. Views follow `isLoading`.
    public func loadPathsIfNeeded() {
        guard let client, let taskID, !isLoading else { return }
        if pathsTaskID == taskID, let pathsLoadedAt, .now - pathsLoadedAt < .seconds(30) { return }
        struct Params: Encodable, Sendable { var taskId: Int64 }
        struct Reply: Decodable, Sendable { var paths: [String]? }
        isLoading = true
        Task { [weak self] in
            let reply: Reply? = try? await client.call("task.searchIndex", Params(taskId: taskID))
            guard let self, self.client === client else { return }
            self.isLoading = false
            if let reply {
                self.paths = reply.paths ?? []
                self.pathsTaskID = taskID
                self.pathsLoadedAt = .now
            }
            self.refresh()
            if self.taskID != taskID, case .file = self.token?.kind { self.loadPathsIfNeeded() }
        }
    }
}

/// The word the caret is in, when it asks for a list.
struct Token: Equatable {
    enum Kind: Equatable {
        /// Where the `@` is.
        case file(Int)
        case command
    }

    var kind: Kind
    /// From the `@` or `/` to the caret.
    var range: Range<String.Index>
    var query: String

    static func active(in text: String, caret: Int) -> Token? {
        guard caret > 0, caret <= text.utf16.count else { return nil }
        let end = String.Index(utf16Offset: caret, in: text)
        let before = text[..<end]
        // Only at the very start, so that a path or a web address never opens the list.
        if before.first == "/", !before.contains(where: \.isWhitespace) {
            return Token(kind: .command, range: text.startIndex..<end, query: String(before.dropFirst()))
        }
        // From the last "@" back: it must start a word, so that an email address does not count.
        var rest = before
        while let at = rest.lastIndex(of: "@") {
            rest = before[..<at]
            guard rest.last?.isWhitespace != false else { continue }
            let query = before[before.index(after: at)...]
            if query.contains(where: { $0.isWhitespace || "\"'<>".contains($0) }) { return nil }
            return Token(kind: .file(at.utf16Offset(in: text)), range: at..<end, query: String(query))
        }
        return nil
    }

    func replaced(in text: String, with new: String, swallowsSpace: Bool = false) -> Completer.Edit? {
        guard range.upperBound <= text.endIndex else { return nil }
        let head = String(text[..<range.lowerBound]) + new
        var tail = text[range.upperBound...]
        if swallowsSpace, tail.first == " " { tail = tail.dropFirst() }
        return Completer.Edit(text: head + tail, caret: head.utf16.count)
    }
}

enum Mention {
    static func token(_ path: String) -> String { path.contains(where: \.isWhitespace) ? "@\"\(path)\"" : "@\(path)" }

    /// The picked paths whose token is still in the text, each once.
    static func paths(in text: String, picked: [String]) -> [String] {
        var seen = Set<String>()
        return picked.filter { path in
            guard !seen.contains(path) else { return false }
            var rest = text[...]
            while let found = rest.range(of: token(path)) {
                let previous = found.lowerBound == text.startIndex ? nil : text[text.index(before: found.lowerBound)]
                let next = text[found.upperBound...].first
                // Not "@src/a.go.bak" for "src/a.go".
                if previous?.isWhitespace != false, next.map({ $0.isWhitespace || ",;:!?)]".contains($0) }) != false {
                    seen.insert(path)
                    return true
                }
                rest = text[found.upperBound...]
            }
            return false
        }
    }
}

struct PluginCommand: Decodable, Sendable {
    var plugin: String
    var name: String
    var qualified: String
    var description: String?
    var prompt: String?
    var rpc: String?
}

public struct SlashCommand: Equatable, Sendable {
    /// What follows the "/": the bare name, or `plugin:name` when another plugin has that name.
    public var label: String
    public var description: String
    /// The plugin it comes from.
    public var source: String
    public var text: String
    /// Asks the plugin for the text.
    var rpc: String?
    public var asksPlugin: Bool { rpc != nil }
    var qualified: String
    var names: [String]

    static let maxPrompt = 16 * 1024

    static func isUsable(_ prompt: String) -> Bool {
        !prompt.allSatisfy(\.isWhitespace) && prompt.utf16.count <= maxPrompt && !prompt.contains("\0")
    }

    static func list(_ commands: [PluginCommand]) -> [SlashCommand] {
        var claimed = Set<String>()
        let sorted = commands.enumerated().sorted { ($0.element.plugin, $0.offset) < ($1.element.plugin, $1.offset) }
        return sorted.map { _, command in
            let bare = command.name.lowercased(), qualified = command.qualified.lowercased()
            let ownsName = claimed.insert(bare).inserted
            return SlashCommand(
                label: ownsName ? command.name : command.qualified, description: command.description ?? "",
                source: command.plugin, text: command.prompt ?? "", rpc: command.rpc.flatMap { $0.isEmpty ? nil : $0 },
                qualified: command.qualified, names: ownsName ? [bare, qualified] : [qualified]
            )
        }
    }

    static func rank(_ commands: [SlashCommand], _ query: String) -> [SlashCommand] {
        guard !query.isEmpty else { return commands }
        let query = query.lowercased()
        let first = commands.filter { $0.names.contains { $0.hasPrefix(query) } }
        return first + commands.filter { command in
            !first.contains(command) && command.names.contains { $0.contains(query) }
        }
    }
}

enum Fuzzy {
    /// Higher is better, nil is no match. A part of the file's name beats letters scattered over the path.
    static func score(_ query: [UInt8], _ path: String) -> Double? {
        let whole = Array(path.lowercased().utf8)
        let slash = UInt8(ascii: "/")
        let name = whole[(whole.dropLast().lastIndex(of: slash).map { $0 + 1 } ?? 0)...]
        if query.count <= name.count {
            for start in name.startIndex...(name.endIndex - query.count) where name[start..<start + query.count].elementsEqual(query) {
                return 1000 + (start == name.startIndex ? 100 : 0) - Double(name.count)
            }
        }
        var score = 0.0, next = 0, previous = -1
        for (index, byte) in whole.enumerated() where next < query.count && byte == query[next] {
            if previous == index - 1 { score += 3 }
            if index == 0 || whole[index - 1] == slash { score += 5 }
            previous = index
            next += 1
        }
        return next == query.count ? score - Double(whole.count) * 0.01 : nil
    }

    static func rank(_ paths: [String], _ query: String, limit: Int) -> [String] {
        guard !query.isEmpty else { return Array(paths.prefix(limit)) }
        let query = Array(query.lowercased().utf8)
        return paths.compactMap { path in score(query, path).map { (path, $0) } }
            .sorted { $0.1 != $1.1 ? $0.1 > $1.1 : $0.0.utf8.count < $1.0.utf8.count }
            .prefix(limit).map(\.0)
    }
}
