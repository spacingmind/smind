import Foundation

/// A provider with all that its settings show.
public struct ProviderSetup: Decodable, Identifiable, Equatable, Sendable {
    public struct Folder: Decodable, Equatable, Sendable {
        public var path: String
        /// "settings", "environment" or "default".
        public var source: String
        public var exists: Bool
        public var origin: String { ["settings": "set in sMind", "environment": "from the daemon's environment"][source] ?? "the default of the program" }
    }
    public struct Secret: Decodable, Identifiable, Equatable, Sendable {
        public var name: String
        public var env: String?
        public var label: String?
        public var required: Bool?
        public var isSet: Bool?
        enum CodingKeys: String, CodingKey { case name, env, label, required, isSet = "set", fingerprint }
        /// The last characters of the key.
        public var fingerprint: String?
        public var id: String { name }
        public var title: String { label.nonEmpty ?? env.nonEmpty ?? name }
        public var state: String { isSet == true ? "Set" + (fingerprint.nonEmpty.map { ", ends with \($0)" } ?? "") : "Not set" }
    }
    public struct Entry: Codable, Equatable, Sendable {
        public var id: String
        public var label: String?
        public var description: String?
        public var `default`: Bool?
        public init(id: String) { self.id = id }
    }
    public struct Overlay: Decodable, Equatable, Sendable {
        public var models, additionalModels: [Entry]?
        public var disallowedTools: [String]?
        public var inheritClaudeConfig, allowGatewayAuto: Bool?
    }

    public var id: String
    public var label: String?
    /// "api-key" for one that takes keys as accounts.
    public var credentialKind: String?
    public var accountProvider: String?
    public var models: [Provider.Model]?
    public var defaultModel: String?
    public var modelsDiscovered: Bool?
    /// The provider it is another instance of.
    public var extends: String?
    /// Comes from config.yaml or a recipe.
    public var custom: Bool?
    public var harness: String?
    public var recipe, endpointKind, thinking, vendor: String?
    public var notes: [String]?
    public var unverified: Bool?
    public var plugin: String?
    public var pluginCommand, pluginEnvKeys: [String]?
    public var inactive: Bool?
    public var pluginState: String?
    public var secretSlots, secrets: [Secret]?
    public var instance: Overlay?
    public var env: [String: String]?
    public var envEffective: [String: Folder]?
    public var cooldownUntil: Date?
    public var gate: Provider.Gate?
    public var modes: [Provider.Mode]?

    public var name: String { label.nonEmpty ?? id }

    /// The folder of the program's own settings, which only the two built-in ones let the user choose.
    public var ownFolder: (key: String, title: String)? {
        switch id {
        case "claude-native": ("CLAUDE_CONFIG_DIR", "Claude config folder")
        case "codex-native": ("CODEX_HOME", "Codex home")
        default: nil
        }
    }

    /// The keys to fill in. A plugin names them before any is set.
    public var keys: [Secret] {
        let known = secrets ?? []
        guard plugin != nil, let slots = secretSlots else { return known }
        return slots.map { slot in
            var slot = slot
            if let found = known.first(where: { $0.name == slot.name }) { (slot.isSet, slot.fingerprint, slot.env) = (found.isSet, found.fingerprint, found.env) }
            return slot
        } + known.filter { secret in !slots.contains { $0.name == secret.name } }
    }

    public var kind: String {
        if plugin != nil { return "From a plugin" + (inactive == true ? ", not active" : "") }
        if recipe != nil { return "Added from a recipe" }
        if extends != nil { return "Another login of \(extends ?? ""), with its own folder" }
        if custom == true { return "From config.yaml" }
        return credentialKind == "api-key" ? "Uses an API key" : "Signs in with its own program"
    }

    /// Through a gateway the program must be told that its automatic mode is wanted.
    public var hasGatewayChoice: Bool { instance?.allowGatewayAuto == true || modes?.contains { $0.id == "auto" && $0.disabled == true } == true }
}

public struct ProviderAccount: Decodable, Identifiable, Equatable, Sendable {
    public var id: Int64
    public var provider: String
    public var label: String
    public var credentialType: String
    public var models: [String]?
    public var isKey: Bool { credentialType != "oauth" }
}

public struct ProviderRecipe: Decodable, Identifiable, Equatable, Sendable {
    public struct Model: Decodable, Equatable, Sendable { public var id: String; public var label: String }
    public var id, label, description: String
    public var endpointKind: String
    public var models: [Model]?
    public var modelsRequired: Bool?
    public var notes: [String]?
    public var docs: String?
    public var unverified: Bool?
    public var unverifiedAspects: [String]?
    public var needsBaseUrl, needsKey: Bool?
    public var page: URL? { docs.flatMap(URL.init(string:)).flatMap { $0.scheme == "https" ? $0 : nil } }
}

/// A folder in the user's home that looks like another login of Claude Code or Codex.
public struct LoginFolder: Decodable, Identifiable, Equatable, Sendable {
    public var name, dir, extends, suggestedId, suggestedLabel: String
    public var id: String { dir }
}

/// The daemon's calls about providers. A key goes to the daemon and never comes back.
public struct ProviderSettings: Sendable {
    let client: RPCClient
    public init(_ client: RPCClient) { self.client = client }

    private struct ByID: Encodable, Sendable { var id: Int64 }
    private struct Named: Encodable, Sendable { var provider: String }

    public func providers() async throws -> [ProviderSetup] {
        struct Params: Encodable, Sendable { var includeInactive = true }
        struct Reply: Decodable, Sendable { var providers: [ProviderSetup]? }
        let reply: Reply = try await client.call("provider.list", Params())
        return reply.providers ?? []
    }

    public func accounts() async throws -> [ProviderAccount] { try await client.list("account.list", NoParams()) }

    public func recipes() async throws -> [ProviderRecipe] {
        struct Reply: Decodable, Sendable { var recipes: [ProviderRecipe]? }
        let reply: Reply = try await client.call("provider.recipes", NoParams())
        return reply.recipes ?? []
    }

    public func loginFolders() async throws -> [LoginFolder] {
        struct Reply: Decodable, Sendable { var suggestions: [LoginFolder]? }
        let reply: Reply = try await client.call("provider.dirSuggestions", NoParams())
        return reply.suggestions ?? []
    }

    /// Whether the program is there and signed in. Takes some seconds, and costs nothing.
    public func test(_ provider: String) async throws -> ProviderCheck {
        struct Reply: Decodable, Sendable { var ok: Bool; var detail: String? }
        let reply: Reply = try await client.call("provider.test", Named(provider: provider))
        return ProviderCheck(ok: reply.ok, detail: reply.detail ?? "")
    }

    public func reload() async throws { try await client.send("provider.reload", NoParams()) }
    public func endCooldown(_ provider: String) async throws { try await client.send("provider.clearCooldown", Named(provider: provider)) }

    /// An empty model is the program's own default.
    public func setDefaultModel(_ model: String, of provider: String) async throws {
        struct Params: Encodable, Sendable { var provider, model: String }
        try await client.send("provider.setDefaultModel", Params(provider: provider, model: model))
    }

    /// Nil goes back to the default.
    public func setFolder(_ path: String?, key: String, of provider: String) async throws {
        struct Params: Encodable, Sendable {
            var provider, key: String
            var value: String?
            enum CodingKeys: String, CodingKey { case provider, key, value }
            func encode(to encoder: Encoder) throws {
                var values = encoder.container(keyedBy: CodingKeys.self)
                try values.encode(provider, forKey: .provider)
                try values.encode(key, forKey: .key)
                // The daemon tells null from nothing at all.
                try values.encode(value, forKey: .value)
            }
        }
        try await client.send("provider.setEnv", Params(provider: provider, key: key, value: value(path)))
    }
    private func value(_ path: String?) -> String? { path?.trimmingCharacters(in: .whitespaces) }

    public static func isFolder(_ path: String) -> Bool { path.hasPrefix("/") || path.hasPrefix("~/") }

    public func setKey(_ value: String, name: String, of provider: String) async throws {
        struct Params: Encodable, Sendable { var instanceId, name, value: String }
        try await client.send("provider.setSecret", Params(instanceId: provider, name: name, value: value))
    }

    public func clearKey(_ name: String, of provider: String) async throws {
        struct Params: Encodable, Sendable { var instanceId, name: String }
        try await client.send("provider.clearSecret", Params(instanceId: provider, name: name))
    }

    // MARK: - Accounts

    public func addAccount(provider: String, label: String, key: String, address: String) async throws {
        struct Params: Encodable, Sendable { var provider, label, credential: String; var baseUrl: String? }
        try await client.send("account.add", Params(provider: provider, label: label, credential: key, baseUrl: address.isEmpty ? nil : address))
    }

    public func rename(_ account: Int64, to label: String) async throws {
        struct Params: Encodable, Sendable { var id: Int64; var label: String }
        try await client.send("account.rename", Params(id: account, label: label))
    }

    public func setKey(_ key: String, address: String, of account: Int64) async throws {
        struct Params: Encodable, Sendable { var id: Int64; var credential: String; var baseUrl: String? }
        try await client.send("account.updateCredential", Params(id: account, credential: key, baseUrl: address.isEmpty ? nil : address))
    }

    public func remove(_ account: Int64) async throws { try await client.send("account.remove", ByID(id: account)) }

    /// Turns under way that use one of these.
    public func running(on providers: Set<String>) async throws -> Int {
        struct ByStatus: Encodable, Sendable { var status = "running" }
        return try await client.list("run.list", ByStatus(), of: RunSummary.self).count { providers.contains($0.provider) }
    }

    // MARK: - Instances

    public func add(_ folder: LoginFolder) async throws {
        try await addInstance(of: folder.extends, id: folder.suggestedId, label: folder.suggestedLabel, folder: folder.dir)
    }

    public func addInstance(of base: String, id: String, label: String, folder: String) async throws {
        struct Params: Encodable, Sendable { var extends, id, label, dir: String }
        try await client.send("provider.addInstance", Params(extends: base, id: id, label: label, dir: folder))
    }

    public struct FromRecipe: Encodable, Sendable {
        public var recipe: String
        public var id, label, baseUrl: String?
        public var models: [String]
        public var secrets: [String: String]?
        public init(recipe: String, id: String = "", label: String = "", baseUrl: String = "", models: [String], key: String = "") {
            self.recipe = recipe
            (self.id, self.label, self.baseUrl) = (id.isEmpty ? nil : id, label.isEmpty ? nil : label, baseUrl.isEmpty ? nil : baseUrl)
            self.models = models
            secrets = key.isEmpty ? nil : ["api-key": key]
        }
    }
    public func add(_ new: FromRecipe) async throws { try await client.send("provider.addFromRecipe", new) }

    /// Only what is not nil changes.
    public struct Change: Encodable, Sendable {
        public var id: String
        public var models, additionalModels: [ProviderSetup.Entry]?
        public var disallowedTools: [String]?
        public var inheritClaudeConfig, allowGatewayAuto: Bool?
        public init(id: String) { self.id = id }
    }
    public func update(_ change: Change) async throws { try await client.send("provider.updateInstance", change) }
}

extension ProviderSetup {
    /// For a report of a problem. No key is in it.
    public func diagnostic(accounts: [ProviderAccount], check: ProviderCheck?, usage: [AccountUsage], now: Date = .now) -> String {
        var lines = [
            "sMind provider diagnostic", "Generated: \(now.ISO8601Format())", "Provider: \(name) (\(id))", "Kind: \(kind)  Credentials: \(credentialKind ?? "none")",
            "Models: \(models?.count ?? 0) (\(modelsDiscovered == true ? "reported by the agent" : "built-in list"))",
            "Check: " + (check.map { check in
                switch check.state {
                case .ready: "ready"
                case .notInstalled: "not installed"
                case .signedOut: "signed out"
                case .failed(let why): "failed: \(why)"
                }
            } ?? "not run"),
            "Accounts: \(accounts.count)",
        ]
        for account in accounts {
            let report = usage.first { $0.accountId == account.id }?.report
            lines.append("- account \(account.id) [\(account.credentialType)] usage=\(report?.status ?? "none"), plan=\(report?.planLabel ?? "-"), updated=\(report?.fetchedAt ?? "-")")
        }
        return lines.joined(separator: "\n") + "\n"
    }
}
