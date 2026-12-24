import Foundation

public struct ToolCall: Equatable, Sendable {
    public var callID: String
    public var name: String?
    public var title: String?
    public var status: String
    public var input: JSONValue?
    public var result: JSONValue?
    /// Bodies that the shown command leaves out.
    public var heredocs: [PermissionDetail.Heredoc] = []

    /// What a call does, whichever name its agent gives it: Claude's "Bash" and ACP's "execute" are one thing.
    public enum Intent: Equatable, Sendable { case command, read, edit, search, fetch, other }

    public var intent: Intent {
        switch name?.trimmingCharacters(in: .whitespaces).lowercased() {
        case "bash", "bashoutput", "killshell", "execute": return .command
        case "read", "notebookread": return .read
        case "edit", "multiedit", "write", "notebookedit", "delete", "move": return .edit
        case "grep", "glob", "search": return .search
        case "webfetch", "websearch", "fetch": return .fetch
        default: break
        }
        // An unknown tool goes by the shape of its input. An edit has a path too, so it comes before a read.
        if string("command", "cmd") != nil { return .command }
        if string("old_string", "new_string", "new_text", "content", "contents") != nil { return .edit }
        if string("file_path", "filePath", "abs_path") != nil { return .read }
        if string("pattern", "query", "regex") != nil { return .search }
        if string("url") != nil { return .fetch }
        return string("path") != nil ? .read : .other
    }

    /// One line that says what this call is about.
    public var headline: String {
        let own: String? = switch intent {
        case .command: command
        case .read:
            filePath.map { path in
                let from = number("offset", "start_line"), count = number("limit", "line_count")
                guard from != nil || count != nil else { return path }
                let start = from ?? 1
                return "\(path):\(start)" + (count.map { "-\(start + $0 - 1)" } ?? "")
            }
        case .edit: filePath
        case .search:
            switch (string("pattern", "query", "regex"), string("path", "glob", "include")) {
            case (let what?, let place?): "\(what) in \(place)"
            case (let what, let place): what ?? place
            }
        case .fetch: string("url", "query")
        case .other: nil
        }
        return own ?? title ?? name ?? "Tool call"
    }

    public var command: String? { string("command", "cmd") }

    public var filePath: String? {
        switch intent {
        case .read, .edit: string("file_path", "filePath", "path", "abs_path")
        default: nil
        }
    }

    /// Where the lines of a read start in their file. Nil when the agent already put numbers in front of them.
    public var firstLine: Int? {
        let start = output.prefix(12).drop { $0 == " " }
        let afterNumber = start.drop { $0.isNumber }
        if afterNumber.count < start.count, let mark = afterNumber.first, "→\t".contains(mark) { return nil }
        return max(1, number("offset", "start_line") ?? 1)
    }

    /// The result as text, out of whatever the agent wrapped it in.
    public var output: String {
        guard let result, result != .null else { return "" }
        if let blocks = result.arrayValue {
            let texts = blocks.compactMap { $0.stringValue ?? $0["text"]?.stringValue ?? $0["content"]?["text"]?.stringValue }
            if !texts.isEmpty { return texts.joined(separator: "\n") }
        }
        return result.displayText
    }

    /// An edit as lines that start with "+" or "-". The daemon passes on what the agent asked for, not a patch, so all
    /// of the old text comes before all of the new. Nil when the call does not carry the text.
    public var diff: String? {
        func lines(_ sign: String, _ text: String?) -> [String] {
            guard let text, !text.isEmpty else { return [] }
            var parts = text.split(separator: "\n", omittingEmptySubsequences: false)
            if parts.last == "" { parts.removeLast() }
            return parts.map { sign + $0 }
        }
        func pair(_ value: JSONValue?) -> [String] {
            func first(_ names: String...) -> String? { names.lazy.compactMap { value?[$0]?.stringValue }.first }
            return lines("-", first("old_string", "oldText", "old_text"))
                + lines("+", first("new_string", "newText", "new_text", "content", "contents"))
        }
        var all = pair(input)
        // Claude's MultiEdit has a list of edits, and ACP sends each edit as a block of the result.
        if all.isEmpty { all = (input?["edits"]?.arrayValue ?? []).flatMap(pair) }
        if all.isEmpty { all = (result?.arrayValue ?? []).filter { $0["type"]?.stringValue == "diff" }.flatMap(pair) }
        return all.isEmpty ? nil : all.joined(separator: "\n")
    }

    /// "3 results", when the search says so or lists them.
    public var hits: Int? {
        let text = output.trimmingCharacters(in: .whitespacesAndNewlines)
        guard intent == .search, status != "failure", !text.isEmpty else { return nil }
        let lower = text.lowercased()
        if lower.hasPrefix("found "), let count = Int(lower.dropFirst(6).prefix { $0.isNumber }) { return count }
        if lower.hasPrefix("no matches found") || lower.hasPrefix("no files found") { return 0 }
        return text.split(separator: "\n", omittingEmptySubsequences: false).count
    }

    private func string(_ names: String...) -> String? {
        names.lazy.compactMap { self.input?[$0]?.stringValue }.first { !$0.isEmpty }
    }

    private func number(_ names: String...) -> Int? {
        names.lazy.compactMap { name -> Int? in
            guard case .number(let n)? = self.input?[name] else { return nil }
            return Int(exactly: n)
        }.first
    }
}

/// How much of the tool calls a chat shows.
public enum ToolDetail: String, CaseIterable, Sendable {
    /// Folds long runs of calls once their turn has ended.
    case auto
    case detailed
    case overview
}

/// What a chat draws: one row, or several tool calls in a row folded into one.
public enum TimelineGroup: Identifiable, Equatable, Sendable {
    case item(TimelineItem)
    case tools([TimelineItem])

    public var id: Int {
        switch self {
        case .item(let item): item.id
        // A call keeps its own id, so a group must not look like its first call.
        case .tools(let items): -1 - (items.first?.id ?? 0)
        }
    }

    public static func fold(_ items: [TimelineItem], _ detail: ToolDetail, isRunning: Bool) -> [TimelineGroup] {
        if detail == .detailed || (detail == .auto && isRunning) { return items.map(TimelineGroup.item) }
        let least = detail == .auto ? 3 : 2
        var groups: [TimelineGroup] = []
        var calls: [TimelineItem] = []
        func flush() {
            groups += calls.count < least ? calls.map(TimelineGroup.item) : [.tools(calls)]
            calls = []
        }
        for item in items {
            if case .tool = item.kind {
                calls.append(item)
            } else {
                flush()
                groups.append(.item(item))
            }
        }
        flush()
        return groups
    }
}
