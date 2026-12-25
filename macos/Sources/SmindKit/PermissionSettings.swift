import Foundation

/// What agents may do in a project without asking, and who answers what they ask.
public struct ProjectPermissions: Decodable, Equatable, Sendable {
    public struct Preset: Decodable, Identifiable, Equatable, Sendable {
        public var name, title, description, mode: String
        /// It makes agents of its own that keep running.
        public var supervisor, sentinel: Bool?
        public var id: String { name }
    }

    public struct Scope: Decodable, Identifiable, Equatable, Sendable {
        public var id, title, covers: String
        public var values: [String]
        public var defaults: [String: String]
        public var value: String
        /// The user has answered it. Without that it follows the mode.
        public var stored: Bool
    }

    /// What holds whatever the user chooses.
    public struct Floor: Decodable, Identifiable, Equatable, Sendable {
        public var id, covers, level: String
        public var title: String {
            switch id {
            case "no-add-all": "Stage named files only"
            case "no-force-push": "No force pushes"
            case "no-install-state": "Install state is off limits"
            case "no-merge": "No merging or releasing"
            case "no-secrets": "No secrets in the transcript"
            case "money-infra": "Money and infrastructure"
            default: (id.prefix(1).uppercased() + id.dropFirst()).replacingOccurrences(of: "-", with: " ").replacingOccurrences(of: "_", with: " ")
            }
        }
    }

    public struct Applied: Decodable, Equatable, Sendable { public var missing: [String]? }

    public var mode: String
    public var preset: String
    public var presets: [Preset]
    public var configured: Bool
    public var scopes: [Scope]
    public var floors: [Floor]
    /// The rules that come from it, as the daemon reads them.
    public var rules: String
    public var applied: Applied?

    public static func title(of value: String) -> String {
        switch value {
        case "allow": "Allow"
        case "ask": "Ask me"
        case "deny": "Refuse"
        default: value
        }
    }
}

/// Answers that are not saved yet.
public struct PermissionAnswers: Codable, Equatable, Sendable {
    public var preset, mode: String
    public private(set) var scopes: [String: String] = [:]

    public init(_ saved: ProjectPermissions) { (preset, mode) = (saved.preset, saved.mode) }

    public func value(of scope: ProjectPermissions.Scope) -> String { scopes[scope.id] ?? (scope.stored ? scope.value : scope.defaults[mode] ?? scope.value) }

    public mutating func choose(_ value: String, for scope: ProjectPermissions.Scope) { scopes[scope.id] = value == scope.value && scope.stored ? nil : value }

    public mutating func choose(_ preset: ProjectPermissions.Preset) { (self.preset, mode) = (preset.name, preset.mode) }

    public func isChange(of saved: ProjectPermissions) -> Bool {
        preset != saved.preset || mode != saved.mode || saved.scopes.contains { value(of: $0) != $0.value }
    }

    /// The first time, everything that the page showed. Later only what is different.
    func toSave(over saved: ProjectPermissions) -> PermissionAnswers {
        var next = self
        next.scopes = Dictionary(
            saved.scopes.map { ($0.id, value(of: $0)) }.filter { pair in !saved.configured || saved.scopes.first { $0.id == pair.0 }?.value != pair.1 },
            uniquingKeysWith: { _, last in last }
        )
        return next
    }
}

/// An answer that the Steward gave in the user's place.
public struct StewardDecision: Decodable, Identifiable, Equatable, Sendable {
    public var requestId: String
    public var taskId: Int64
    public var at: Date
    public var decision, tool, target, reason: String
    public var overridden: Bool
    public var id: String { "\(requestId) \(at.timeIntervalSince1970)" }
    public var canOverride: Bool { decision != "error" && !overridden }
}

/// A command that the user chose to always allow in a project.
public struct SavedGrant: Decodable, Identifiable, Equatable, Sendable {
    public var id: Int64
    public var workspaceId: Int64
    public var command: String
    public var folder: String?
    public var `class`: String
    public var runnerOptIn: Bool?
    public var createdAt: Date
    public var expiresAt: Date?
    public var useCount: Int
    public var lastUsedAt: Date?
    public var status: String

    public var runsCode: Bool { self.class != "readonly" }
    public var isActive: Bool { status == "active" }
    /// Why it does nothing, or nil.
    public var problem: String? {
        switch status {
        case "active": runsCode && runnerOptIn != true ? "It would run the project's code, which was not allowed, so it is never used." : nil
        case "expired": "It ran out. The command asks again."
        case "void": "The project's tool servers changed, so it no longer counts. The command asks again."
        case "revoked": "Taken back. The command asks again."
        default: status
        }
    }
}

/// The user's own file of rules, read by the daemon and never written.
public struct PolicyFile: Decodable, Equatable, Sendable {
    public struct Rule: Decodable, Identifiable, Equatable, Sendable {
        public var id, action: String
        public var why, tool, argv0, subcommand: String?
        public var seats, workspaces: [String]?

        public var scope: String {
            var parts: [String] = []
            if let seats, !seats.isEmpty { parts.append("roles " + seats.joined(separator: ", ")) }
            if let workspaces, !workspaces.isEmpty { parts.append("projects " + workspaces.joined(separator: ", ")) }
            for (name, value) in [("tool", tool), ("program", argv0), ("command", subcommand)] { if let value, !value.isEmpty { parts.append("\(name) \(value)") } }
            return parts.isEmpty ? "Everywhere" : parts.joined(separator: " · ")
        }
    }

    public struct Entry: Decodable, Identifiable, Equatable, Sendable {
        public var id: Int64
        public var createdAt: Date
        public var taskId: Int64?
        public var seat, tool, target, decision, ruleId: String?
    }

    public var enabled, valid, exists: Bool
    public var error, path: String?
    public var rules: [Rule]?
}

/// Which profiles, providers and models may run in a project, and what a new chat there starts with.
public struct ProjectPolicy: Codable, Equatable, Sendable {
    public enum Rule: Sendable { case none, allow, deny }
    public static let dataClasses = [("open-source", "Open source"), ("private", "Private"), ("secret", "Secret")]

    public var dataClass = "private"
    public var allowProfiles, denyProfiles: [Int64]
    public var allowProviders, denyProviders, allowModels, denyModels: [String]
    public var defaultProfileId: Int64?
    public var defaultModel = ""

    enum CodingKeys: String, CodingKey { case dataClass, allowProfiles, denyProfiles, allowProviders, denyProviders, allowModels, denyModels, defaultProfileId, defaultModel }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        func list<T: Decodable>(_ key: CodingKeys) throws -> [T] { try c.decodeIfPresent([T].self, forKey: key) ?? [] }
        dataClass = try c.decodeIfPresent(String.self, forKey: .dataClass) ?? "private"
        (allowProfiles, denyProfiles) = try (list(.allowProfiles), list(.denyProfiles))
        (allowProviders, denyProviders) = try (list(.allowProviders), list(.denyProviders))
        (allowModels, denyModels) = try (list(.allowModels), list(.denyModels))
        defaultProfileId = try c.decodeIfPresent(Int64.self, forKey: .defaultProfileId)
        defaultModel = try c.decodeIfPresent(String.self, forKey: .defaultModel) ?? ""
    }

    public static func rule<T: Equatable>(_ id: T, _ allow: [T], _ deny: [T]) -> Rule { deny.contains(id) ? .deny : allow.contains(id) ? .allow : .none }

    public static func set<T: Equatable>(_ rule: Rule, for id: T, _ allow: inout [T], _ deny: inout [T]) {
        allow.removeAll { $0 == id }
        deny.removeAll { $0 == id }
        if rule == .allow { allow.append(id) }
        if rule == .deny { deny.append(id) }
    }
}

/// The calls behind the permission settings.
public struct PermissionSettings: Sendable {
    private struct None: Encodable, Sendable {}
    private struct Project: Encodable, Sendable { var workspaceId: Int64; var preset: String?; var requestId: String? }
    let client: RPCClient

    public init(_ client: RPCClient) { self.client = client }

    /// With answers, how it would be. Nothing is saved.
    public func permissions(of project: Int64, with answers: PermissionAnswers? = nil) async throws -> ProjectPermissions {
        struct Params: Encodable, Sendable { var workspaceId: Int64; var preview: PermissionAnswers? }
        return try await client.call("workspace.permissions.get", Params(workspaceId: project, preview: answers))
    }

    public func save(_ answers: PermissionAnswers, over saved: ProjectPermissions, in project: Int64) async throws -> ProjectPermissions {
        struct Params: Encodable, Sendable { var workspaceId: Int64; var preset, mode: String; var scopes: [String: String] }
        let answers = answers.toSave(over: saved)
        return try await client.call("workspace.permissions.apply", Params(workspaceId: project, preset: answers.preset, mode: answers.mode, scopes: answers.scopes))
    }

    /// Makes a preset's agents again, where some of them are gone.
    public func apply(preset: String, in project: Int64) async throws -> ProjectPermissions.Applied {
        struct Reply: Decodable, Sendable { var applied: ProjectPermissions.Applied }
        return try await client.call("workspace.mode.applyPreset", Project(workspaceId: project, preset: preset), as: Reply.self).applied
    }

    public func decisions(in project: Int64) async throws -> [StewardDecision] {
        struct Reply: Decodable, Sendable { var decisions: [StewardDecision]? }
        return try await client.call("workspace.mode.get", Project(workspaceId: project), as: Reply.self).decisions ?? []
    }

    public func override(_ request: String, in project: Int64) async throws { try await client.send("workspace.mode.override", Project(workspaceId: project, requestId: request)) }

    public func grants() async throws -> [SavedGrant] {
        struct Reply: Decodable, Sendable { var grants: [SavedGrant]? }
        return try await client.call("permission.grants.list", None(), as: Reply.self).grants ?? []
    }

    public func revoke(_ grant: Int64) async throws {
        struct Params: Encodable, Sendable { var grantId: Int64 }
        try await client.send("permission.grants.revoke", Params(grantId: grant))
    }

    public func policyFile() async throws -> PolicyFile { try await client.call("policy.get", None()) }

    public func log() async throws -> [PolicyFile.Entry] {
        struct Params: Encodable, Sendable { var limit = 50 }
        struct Reply: Decodable, Sendable { var rows: [PolicyFile.Entry]? }
        return try await client.call("policy.audit", Params(), as: Reply.self).rows ?? []
    }

    public func policy(of project: Int64) async throws -> ProjectPolicy { try await client.call("workspace.policy.get", Project(workspaceId: project)) }

    public func save(_ policy: ProjectPolicy, in project: Int64) async throws {
        struct Params: Encodable, Sendable { var workspaceId: Int64; var policy: ProjectPolicy }
        try await client.send("workspace.policy.set", Params(workspaceId: project, policy: policy))
    }
}
