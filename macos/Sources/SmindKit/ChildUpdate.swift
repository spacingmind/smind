import Foundation

/// The prompt that the daemon writes to tell an agent of its child tasks, taken apart. What a child said is another
/// agent's text: it is only ever shown, never acted on.
public struct ChildUpdate: Equatable, Sendable {
    public struct Block: Equatable, Sendable {
        /// "task #12 "title" run r-4: done"
        public var line: String
        public var response: String?
        /// A limit or something that a person has to fix.
        public var isTrouble: Bool {
            ["rate_limited", "plan_window_exhausted", "context_window_exceeded", "session_budget_exceeded", "too_many_denials", "account_blocked", "gateway_auto_unavailable"]
                .contains(where: line.contains)
        }
    }
    public var blocks: [Block] = []

    public init(_ prompt: String) {
        var rest = Substring(prompt)
        while let start = rest.range(of: "- task #") {
            // Only at the start of a line.
            guard start.lowerBound == rest.startIndex || rest[rest.index(before: start.lowerBound)] == "\n" else {
                rest = rest[start.upperBound...]
                continue
            }
            let end = rest[start.lowerBound...].firstIndex(of: "\n") ?? rest.endIndex
            var block = Block(line: String(rest[start.lowerBound..<end].dropFirst(2)).trimmingCharacters(in: .whitespaces))
            rest = rest[end...]
            // The text inside is escaped, so the first closing tag ends it.
            if rest.hasPrefix("\n<child-response"), let open = rest.firstIndex(of: ">"), let close = rest.range(of: "</child-response>"), open < close.lowerBound {
                let text = rest[rest.index(after: open)..<close.lowerBound]
                    .replacingOccurrences(of: "&lt;", with: "<").replacingOccurrences(of: "&gt;", with: ">").replacingOccurrences(of: "&amp;", with: "&")
                if !text.allSatisfy(\.isWhitespace) { block.response = text.trimmingCharacters(in: .newlines) }
                rest = rest[close.upperBound...]
            }
            blocks.append(block)
        }
    }
}
