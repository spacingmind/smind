import Foundation

/// Something that agents of a project remember across chats.
public struct MemoryEntry: Decodable, Identifiable, Equatable, Sendable {
    public enum Kind: String, CaseIterable, Codable, Sendable {
        case fact, preference, decision, openQuestion = "open_question"
        /// Of a newer daemon.
        case other

        public init(from decoder: any Decoder) throws { self = Kind(rawValue: try decoder.singleValueContainer().decode(String.self)) ?? .other }
        public static var known: [Kind] { [.fact, .preference, .decision, .openQuestion] }
        public var title: String {
            switch self {
            case .fact: "Fact"
            case .preference: "Preference"
            case .decision: "Decision"
            case .openQuestion: "Open question"
            case .other: "Other"
            }
        }
    }

    public var id: Int64
    public var taskId: Int64?
    public var scope: String
    public var kind: Kind
    public var body: String
    public var status: String
    public var version: Int
    public var author: String
    public var updatedAt: Date?

    /// No chat reads it until the user agrees.
    public var isPending: Bool { status == "pending" }
    public var isMine: Bool { author == "human" }
    /// The task whose agent wrote it.
    public var authorTask: Int64? { author.hasPrefix("agent:task:") ? Int64(author.dropFirst("agent:task:".count)) : nil }
}

public struct AgentMemory: Sendable {
    public static let longest = 2000
    let client: RPCClient

    public init(_ client: RPCClient) { self.client = client }

    private struct ID: Encodable, Sendable { var id: Int64; var version: Int? }

    public func entries(in project: Int64, status: String, query: String) async throws -> [MemoryEntry] {
        struct Params: Encodable, Sendable { var workspaceId: Int64; var status, query: String }
        struct Reply: Decodable, Sendable { var entries: [MemoryEntry]? }
        return try await client.call("memory.list", Params(workspaceId: project, status: status, query: query), as: Reply.self).entries ?? []
    }

    public func add(_ kind: MemoryEntry.Kind, _ body: String, in project: Int64) async throws {
        struct Params: Encodable, Sendable { var workspaceId: Int64; var kind: MemoryEntry.Kind; var body: String }
        try await client.send("memory.set", Params(workspaceId: project, kind: kind, body: body.trimmingCharacters(in: .whitespacesAndNewlines)))
    }

    /// Refused when the entry was changed since it was read.
    public func change(_ entry: MemoryEntry, to kind: MemoryEntry.Kind, _ body: String) async throws {
        struct Params: Encodable, Sendable { var id: Int64; var version: Int; var kind: MemoryEntry.Kind; var body: String }
        try await client.send("memory.set", Params(id: entry.id, version: entry.version, kind: kind, body: body.trimmingCharacters(in: .whitespacesAndNewlines)))
    }

    public func approve(_ entry: MemoryEntry) async throws { try await client.send("memory.activate", ID(id: entry.id, version: entry.version)) }
    public func delete(_ id: Int64) async throws { try await client.send("memory.delete", ID(id: id)) }
}

/// What every new chat of a project is told before the first message.
public struct AgentContext: Codable, Equatable, Sendable {
    public var snapshot, git, tree, commands: Bool
    public var byteCap: Int
    public var notes: String
}

public struct AgentContextView: Decodable, Equatable, Sendable {
    public var context: AgentContext
    /// Word for word what comes before the first message.
    public var preview: String
    public var maxNotesBytes, minByteCap, maxByteCap: Int

    /// With a draft, how it would look. Nothing is saved.
    public static func read(_ client: RPCClient, project: Int64, draft: AgentContext?) async throws -> AgentContextView {
        struct Params: Encodable, Sendable { var workspaceId: Int64; var draft: AgentContext? }
        return try await client.call("workspace.agentContext.get", Params(workspaceId: project, draft: draft))
    }

    @discardableResult
    public static func save(_ client: RPCClient, project: Int64, _ context: AgentContext) async throws -> AgentContextView {
        struct Params: Encodable, Sendable { var workspaceId: Int64; var context: AgentContext }
        return try await client.call("workspace.agentContext.set", Params(workspaceId: project, context: context))
    }

    /// Why the daemon would refuse it, or nil.
    public func problem(_ draft: AgentContext) -> String? {
        if draft.notes.utf8.count > maxNotesBytes { return "The notes are too long: \(draft.notes.utf8.count) of \(maxNotesBytes) bytes." }
        if !(minByteCap...max(minByteCap, maxByteCap)).contains(draft.byteCap) { return "The size has to be from \(minByteCap) to \(maxByteCap) bytes." }
        return nil
    }
}

/// What every new chat, in every project, is told about the company.
public struct CompanyProfile: Codable, Equatable, Sendable {
    public var product, customers, voice, neverDo, links: String

    public static var fields: [(title: String, help: String, path: WritableKeyPath<CompanyProfile, String>)] {
        [
            ("Product", "What the company sells.", \.product), ("Customers", "Who buys it, and what they care about.", \.customers),
            ("Voice", "How the company speaks to people.", \.voice), ("Never do", "What an agent must never do or promise.", \.neverDo),
            ("Links", "Pages that an agent may point to.", \.links),
        ]
    }
}

public struct CompanyView: Decodable, Equatable, Sendable {
    public var profile: CompanyProfile
    public var preview: String
    public var maxFieldBytes, maxBytes, promptCapBytes: Int

    private struct None: Encodable, Sendable {}

    public static func read(_ client: RPCClient) async throws -> CompanyView { try await client.call("company.profile.get", None()) }

    @discardableResult
    public static func save(_ client: RPCClient, _ profile: CompanyProfile) async throws -> CompanyView {
        struct Params: Encodable, Sendable { var profile: CompanyProfile }
        return try await client.call("company.profile.set", Params(profile: profile))
    }

    /// Why the daemon would refuse it, or nil.
    public func problem(_ draft: CompanyProfile) -> String? {
        let sizes = CompanyProfile.fields.map { ($0.title, draft[keyPath: $0.path].trimmingCharacters(in: .whitespacesAndNewlines).utf8.count) }
        if let long = sizes.first(where: { $0.1 > maxFieldBytes }) { return "\(long.0) is too long: \(long.1) of \(maxFieldBytes) bytes." }
        let total = sizes.reduce(0) { $0 + $1.1 }
        return total > maxBytes ? "All of it is too long: \(total) of \(maxBytes) bytes." : nil
    }
}
