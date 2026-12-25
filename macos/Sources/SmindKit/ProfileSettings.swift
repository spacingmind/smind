import Foundation

/// A saved profile, all of it: what its runs use and what they are told and may do.
public struct ProfileRecord: Decodable, Identifiable, Equatable, Sendable {
    public var id: Int64
    public var name: String
    public var provider: String
    public var permissionMode, thinkingLevel, model, notes, onRateLimit, questions, instructions, childPolicy: String?
    public var autoAccept, agentQuestions, orchestrationTools, codeMode, readOnly: Bool?
    public var fallbackProfileID: Int64?
    public var skills: [String]?
    public var childProfileIDs: [Int64]?
    /// Limits that its provider cannot keep.
    public var limitsNotEnforced: [String]?
    /// The plugin that brings it.
    public var owner: String?
    /// As the daemon wrote it, to tell whether somebody else changed it since.
    public var updatedAt: String?

    enum CodingKeys: String, CodingKey {
        case id = "ID", name = "Name", provider = "Provider", permissionMode = "PermissionMode", thinkingLevel = "ThinkingLevel", model = "Model", notes = "Notes"
        case onRateLimit = "OnRateLimit", questions = "Questions", instructions = "Instructions", childPolicy = "ChildPolicy", autoAccept = "AutoAccept"
        case agentQuestions = "AgentQuestions", orchestrationTools = "OrchestrationTools", codeMode, readOnly, fallbackProfileID = "FallbackProfileID"
        case skills = "Skills", childProfileIDs = "ChildProfileIDs", limitsNotEnforced, owner, updatedAt = "UpdatedAt"
    }

    /// A plugin's profile changes with its plugin, and no profile of the user may name it.
    public var isOwned: Bool { readOnly == true || owner?.isEmpty == false }
}

/// A profile while it is being written.
public struct ProfileDraft: Equatable, Sendable {
    /// What its agents may do with other tasks. A seat that is not managed keeps the behaviour of a plain run.
    public enum Tools: String, CaseIterable, Sendable { case unmanaged, on, off }
    public enum Children: String, CaseIterable, Sendable { case none, leaf, profiles }
    public enum Limit: String, CaseIterable, Sendable { case none, wait, fallback }

    public static let longestInstructions = 16_384

    public var id: Int64?
    public var name = ""
    public private(set) var provider = "claude-native"
    public var model = ""
    public var permissionMode = ""
    public var autoAccept = false
    public var agentQuestions = false
    public var codeMode = false
    public var thinkingLevel = ""
    public var notes = ""
    public var tools = Tools.unmanaged {
        didSet { if tools == .off { children = .none } }
    }
    public var instructions = ""
    public var skills: [String] = []
    public var children = Children.none
    public var childIDs: [Int64] = []
    public var onLimit = Limit.none
    public var fallbackID: Int64?
    /// Has no field anywhere, and a save would drop it if it were not sent back.
    private var questions = ""
    private var updatedAt: String?

    public init() {}

    public init(_ config: RunConfig) {
        (provider, model, permissionMode, autoAccept, thinkingLevel) = (config.provider, config.model, config.permissionMode, config.autoAccept, config.thinkingLevel)
    }

    public init(_ profile: ProfileRecord) {
        (id, name, provider) = (profile.id, profile.name, profile.provider)
        model = profile.model ?? ""
        permissionMode = profile.permissionMode ?? ""
        autoAccept = profile.autoAccept == true
        agentQuestions = profile.agentQuestions == true
        codeMode = profile.codeMode == true
        thinkingLevel = profile.thinkingLevel ?? ""
        notes = profile.notes ?? ""
        tools = profile.orchestrationTools.map { $0 ? .on : .off } ?? .unmanaged
        instructions = profile.instructions ?? ""
        skills = profile.skills ?? []
        children = Children(rawValue: profile.childPolicy ?? "") ?? .none
        childIDs = profile.childProfileIDs ?? []
        onLimit = Limit(rawValue: profile.onRateLimit ?? "") ?? .none
        fallbackID = profile.fallbackProfileID
        questions = profile.questions ?? ""
        updatedAt = profile.updatedAt
    }

    /// Modes, levels and questions belong to a provider, so another one starts without them.
    public mutating func choose(provider id: String, model: String, from info: Provider?) {
        if id != provider { (provider, permissionMode, autoAccept, agentQuestions) = (id, "", false, false) }
        self.model = model
        let choices = info?.thinkingChoices(model: model) ?? []
        if !choices.contains(where: { $0.id == thinkingLevel }) { thinkingLevel = "" }
    }

    /// Why it cannot be saved, or nil.
    public func problem(among profiles: [ProfileRecord]) -> String? {
        if name.trimmingCharacters(in: .whitespaces).isEmpty { return "It needs a name." }
        if instructions.utf8.count > Self.longestInstructions { return "The instructions are too long: \(instructions.utf8.count) of \(Self.longestInstructions) bytes." }
        if children == .profiles, childIDs.isEmpty { return "Choose the profiles that it may start." }
        if onLimit == .fallback {
            guard let fallbackID else { return "Choose the profile that takes over." }
            if profiles.first(where: { $0.id == fallbackID })?.provider == provider { return "The profile that takes over has to use another provider." }
        }
        return nil
    }

    struct Params: Encodable, Equatable, Sendable {
        var id: Int64?
        var name, provider, permissionMode, thinkingLevel, model, notes, onRateLimit, questions, instructions, childPolicy: String
        var autoAccept, agentQuestions, codeMode: Bool
        var orchestrationTools: Bool?
        var fallbackProfileId: Int64?
        var skills: [String]
        var childProfileIds: [Int64]
        var expectedUpdatedAt: String?
    }

    func params(for info: Provider?) -> Params {
        let isPlain = tools == .unmanaged && instructions.allSatisfy(\.isWhitespace) && skills.isEmpty && children == .none
        return Params(
            id: id, name: name.trimmingCharacters(in: .whitespaces), provider: provider, permissionMode: permissionMode, thinkingLevel: thinkingLevel, model: model,
            notes: notes, onRateLimit: onLimit.rawValue, questions: questions, instructions: instructions, childPolicy: isPlain ? "" : children.rawValue,
            autoAccept: autoAccept && info?.supportsAutoAccept == true, agentQuestions: agentQuestions && info?.canAsk == true, codeMode: codeMode,
            orchestrationTools: tools == .unmanaged ? nil : tools == .on, fallbackProfileId: onLimit == .fallback ? fallbackID : nil,
            skills: skills, childProfileIds: children == .profiles ? childIDs : [], expectedUpdatedAt: updatedAt
        )
    }
}

extension Provider {
    /// Its agents can put a question to the user in the middle of a run, when that is allowed.
    public var canAsk: Bool { runner == "codex-native" || runner == "acp" }
}

public struct SkillEntry: Decodable, Identifiable, Equatable, Sendable {
    public var name: String
    public var description: String?
    public var owner: String?
    public var id: String { name }
}

/// How the prompts of the built-in roles differ from the ones that this daemon brings.
public struct RolePack: Decodable, Equatable, Sendable {
    public struct Field: Decodable, Identifiable, Equatable, Sendable {
        public var name: String
        /// A prompt, or a capability: something that the role may do.
        public var kind: String
        public var state: String
        public var diff: String
        public var stored, want: String?
        public var id: String { name }
        public var isCapability: Bool { kind == "capability" }
        public var isCurrent: Bool { state == "current" }

        public var title: String {
            switch name {
            case "permissionMode": "Permission mode"
            case "orchestrationTools": "Orchestration tools"
            case "childPolicy": "Child policy"
            case "onRateLimit": "On rate limit"
            default: name.prefix(1).uppercased() + name.dropFirst()
            }
        }
    }

    public struct Seat: Decodable, Identifiable, Equatable, Sendable {
        public var name: String
        public var status: String
        public var untouched: Bool
        public var fields: [Field]
        public var id: String { name }
        public var changed: [Field] { fields.filter { !$0.isCurrent } }
        /// Written without being named, since the user never touched this role.
        public func isTakenByDefault(_ field: Field) -> Bool { untouched && field.kind == "prompt" && field.state == "stale" }
    }

    public struct Outcome: Decodable, Equatable, Sendable {
        public struct Result: Decodable, Identifiable, Equatable, Sendable {
            public var seat: String
            public var fields: [String]?
            public var outcome: String
            public var error: String?
            public var id: String { seat + outcome }

            public var text: String {
                switch outcome {
                case "updated": "Updated \(seat): \((fields ?? []).joined(separator: ", "))"
                case "changed_meanwhile": "\(seat) was changed in the meantime. Look at it again."
                default: "\(seat) was not updated: \(error ?? outcome)"
                }
            }
        }
        public var backupDir: String?
        public var results: [Result]?
    }

    public var packVersion: Int
    public var seatsWithUpdates: Int
    public var seats: [Seat]
    public var open: [Seat] { seats.filter { $0.status == "ok" && !$0.changed.isEmpty } }
    public var defaults: Int { open.reduce(0) { sum, seat in sum + seat.fields.count(where: seat.isTakenByDefault) } }
}

/// The calls behind the profile settings.
public struct ProfileSettings: Sendable {
    struct None: Encodable, Sendable {}
    struct ID: Encodable, Sendable { var id: Int64 }
    let client: RPCClient

    public init(_ client: RPCClient) { self.client = client }

    public func profiles() async throws -> [ProfileRecord] { try await client.list("profile.list", None()) }
    public func providers() async throws -> [Provider] { try await client.call("provider.list", None(), as: ProviderList.self).providers }
    public func skills() async throws -> [SkillEntry] { try await client.list("skill.list", None()) }

    @discardableResult
    public func save(_ draft: ProfileDraft, provider: Provider?) async throws -> ProfileRecord {
        try await client.call(draft.id == nil ? "profile.create" : "profile.update", draft.params(for: provider))
    }

    public func delete(_ id: Int64) async throws { try await client.send("profile.delete", ID(id: id)) }

    public func rolePack() async throws -> RolePack { try await client.call("profile.rolePack.check", None()) }

    /// Takes the named fields as `role.field`, or with none all that nobody touched.
    public func apply(_ fields: [String]) async throws -> RolePack.Outcome {
        struct Params: Encodable, Sendable { var take: [String] }
        return try await client.call("profile.rolePack.apply", Params(take: fields))
    }
}
