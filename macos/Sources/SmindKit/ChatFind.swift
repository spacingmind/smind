import Foundation

/// Finds words in the turns that are on screen.
public struct ChatFind: Equatable, Sendable {
    public struct Hit: Equatable, Sendable {
        public var runID: String
        /// Nil for the prompt.
        public var itemID: Int?
    }

    public private(set) var hits: [Hit] = []

    @MainActor
    public init(_ query: String, in runs: [RunEntry]) {
        let query = query.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !query.isEmpty else { return }
        for run in runs {
            hits += Array(repeating: Hit(runID: run.id), count: Self.ranges(of: query, in: run.prompt).count)
            for item in run.items {
                guard let text = item.kind.searchable else { continue }
                hits += Array(repeating: Hit(runID: run.id, itemID: item.id), count: Self.ranges(of: query, in: text).count)
            }
        }
    }

    public static func ranges(of query: String, in text: String) -> [Range<String.Index>] {
        guard !query.isEmpty else { return [] }
        var found: [Range<String.Index>] = []
        var start = text.startIndex
        while let range = text.range(of: query, options: [.caseInsensitive, .diacriticInsensitive], range: start..<text.endIndex), !range.isEmpty {
            found.append(range)
            start = range.upperBound
        }
        return found
    }
}

extension TimelineItem.Kind {
    /// What is written out in a chat. Thoughts and tool calls are folded, so a hit there could not be seen.
    var searchable: String? {
        switch self {
        case .assistant(let text), .user(let text), .note(let text): text
        default: nil
        }
    }
}
