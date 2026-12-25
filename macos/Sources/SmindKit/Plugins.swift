import Foundation

/// What a plugin will do once it is on. The user reads it first and answers with its fingerprint.
public struct PluginConsent: Decodable, Equatable, Sendable {
    public struct Hook: Decodable, Equatable, Sendable {
        public var event: String
        public var onError: String?
        var text: String { "\(event) (on error: \(onError ?? "open"))" }
    }
    public struct Server: Decodable, Equatable, Sendable {
        public var name: String
        public var transport: String
        public var command: [String]?
        public var url: String?
        public var env: [String: String]?
        public var headers: [String: String]?
        public var lazy: Bool?
        public var target: String { transport == "stdio" ? "\(transport) \((command ?? []).joined(separator: " "))" : "\(transport) \(url ?? "")" }
        var summary: String {
            var parts = ["\(name): \(target)"]
            if let env, !env.isEmpty { parts.append("with \(env.keys.sorted().joined(separator: ", "))") }
            if let headers, !headers.isEmpty { parts.append("headers \(headers.keys.sorted().joined(separator: ", "))") }
            if lazy == true { parts.append("lazy") }
            return parts.joined(separator: ", ")
        }
    }
    public struct Agent: Decodable, Equatable, Sendable {
        public var id: String
        public var command: [String]
    }
    public struct Profile: Decodable, Equatable, Sendable {
        public var name: String
        public var provider: String
        /// What it may do that others may not.
        public var escalations: [String]?
        public var isRisky: Bool { escalations?.isEmpty == false }
    }
    public struct Change: Equatable, Sendable {
        public enum Kind: String, Sendable { case added = "New", removed = "Gone", changed = "Different" }
        public var kind: Kind
        public var what: String
        public var text: String
    }

    public var id: String
    public var name: String
    public var version: String
    public var description: String?
    public var source: String
    public var sourceKind: String
    public var hash: String
    public var dataOnly: Bool
    public var process: [String]?
    public var capabilities: [String]?
    public var hookEvents: [Hook]?
    public var mcpServers: [Server]?
    public var acpProviders: [Agent]?
    public var skills: [String]?
    public var profiles: [Profile]?
    public var linkWarning: String?
    public var fingerprint: String

    /// Every part of it in words, for the user to read before saying yes.
    public var rows: [(title: String, lines: [String])] {
        let all: [(String, [String])] = [
            ("Source", ["\(sourceKind): \(source)"]), ("Version", [version]), ("Content hash", [hash]),
            ("May", capabilities ?? []),
            ("Runs", process.map { [$0.joined(separator: " ")] } ?? []),
            ("Tool servers", (mcpServers ?? []).map(\.summary)),
            ("Agents", (acpProviders ?? []).map { "\($0.id): \($0.command.joined(separator: " "))" }),
            ("Is told about", (hookEvents ?? []).map(\.text)),
            ("Skills", skills ?? []),
            ("Profiles", (profiles ?? []).map { "\($0.name), for \($0.provider)" }),
        ]
        return all.filter { !$0.1.isEmpty && $0.1 != [""] }.map { (title: $0.0, lines: $0.1) }
    }

    /// What another version of the plugin says that this one does not, and the other way round.
    public func changes(to next: PluginConsent) -> [Change] {
        var all: [Change] = version == next.version ? [] : [Change(kind: .changed, what: "Version", text: "\(version) → \(next.version)")]
        func compare<T>(_ what: String, _ old: [T]?, _ new: [T]?, _ key: (T) -> String, _ show: (T) -> String) {
            let before = Dictionary((old ?? []).map { (key($0), show($0)) }) { $1 }, after = Dictionary((new ?? []).map { (key($0), show($0)) }) { $1 }
            for item in new ?? [] {
                let name = key(item), text = show(item)
                if let was = before[name] { if was != text { all.append(Change(kind: .changed, what: what, text: "\(was) → \(text)")) } } else { all.append(Change(kind: .added, what: what, text: text)) }
            }
            for item in old ?? [] where after[key(item)] == nil { all.append(Change(kind: .removed, what: what, text: show(item))) }
        }
        func runs(_ consent: PluginConsent) -> [String]? { consent.process.flatMap { $0.isEmpty ? nil : [$0.joined(separator: " ")] } }
        compare("Program", runs(self), runs(next), { _ in "" }, { $0 })
        compare("May", capabilities, next.capabilities, { $0 }, { $0 })
        compare("Tool server", mcpServers, next.mcpServers, \.name) { "\($0.name): \($0.target)" }
        compare("Agent", acpProviders, next.acpProviders, \.id) { "\($0.id): \($0.command.joined(separator: " "))" }
        compare("Is told about", hookEvents, next.hookEvents, \.event, \.text)
        compare("Profile", profiles, next.profiles, \.name) { $0.isRisky ? "\($0.name): \($0.escalations!.joined(separator: "; "))" : $0.name }
        compare("Skill", skills, next.skills, { $0 }, { $0 })
        return all
    }
}

public struct Plugin: Decodable, Identifiable, Equatable, Sendable {
    public struct Conflict: Decodable, Equatable, Sendable {
        public var kind: String
        public var name: String
        public var reason: String
    }
    public struct Pending: Decodable, Equatable, Sendable { public var consent: PluginConsent }

    public var id: String
    public var name: String
    public var version: String
    /// dir, link, git, archive or builtin.
    public var sourceKind: String
    public var enabled: Bool
    /// On, and plugins as a whole are on too.
    public var active: Bool
    public var consent: PluginConsent
    public var pending: Pending?
    public var lastError: String?
    public var conflicts: [Conflict]?
    public var installedAt: Date
    public var updatedAt: Date

    /// Its files are read where they are, so there is nothing to update.
    public var isLinked: Bool { sourceKind == "link" }
    /// Where a newer version comes from has to be said.
    public var needsSource: Bool { sourceKind != "dir" }
}

public struct PluginList: Decodable, Sendable {
    public var globalEnabled: Bool
    public var plugins: [Plugin]?
}

/// A plugin that is a part of the daemon.
public struct BuiltInPlugin: Decodable, Identifiable, Equatable, Sendable {
    public var id: String
    public var name: String
    public var description: String?
    public var skills: Int
    public var commands: Int
    public var profiles: Int
    /// It is offered to everyone.
    public static let recommended = "engineering"
}

public struct PluginUpdate: Decodable, Sendable {
    public var applied: Bool
    public var pending: Bool
    public var plugin: Plugin
    /// What came of it. The daemon takes in the same files again without saying that they are the same.
    public func text(before old: Plugin) -> String {
        if pending { return "Another version of \(plugin.name) waits for your word." }
        return applied && plugin.consent.hash != old.consent.hash ? "\(plugin.name) is now at version \(plugin.version)." : "\(plugin.name) is up to date."
    }
}

/// Plugins on the daemon. It lets nobody but the person at its own computer change them.
@MainActor
public struct Plugins {
    let client: RPCClient
    public init(_ client: RPCClient) { self.client = client }

    private struct ByID: Encodable, Sendable { var id: String }

    public func list() async throws -> PluginList { try await client.call("plugin.list", NoParams()) }

    /// Nothing from an older daemon.
    public func builtIns() async -> [BuiltInPlugin] {
        struct Answer: Decodable, Sendable { var builtins: [BuiltInPlugin]? }
        return ((try? await client.call("plugin.builtins", NoParams(), as: Answer.self))?.builtins) ?? []
    }

    /// A folder, a Git address with a full commit, or an archive with its hash. It stays off.
    public func install(_ source: String) async throws -> Plugin {
        struct Source: Encodable, Sendable { var source: String }
        return try await client.call("plugin.install", Source(source: source.trimmingCharacters(in: .whitespacesAndNewlines)))
    }

    /// With the fingerprint of what the user has read. The daemon refuses when the plugin says something else by now.
    public func enable(_ id: String, read consent: PluginConsent) async throws {
        struct Yes: Encodable, Sendable { var id, confirm: String }
        try await client.send("plugin.enable", Yes(id: id, confirm: consent.fingerprint))
    }

    public func disable(_ id: String) async throws { try await client.send("plugin.disable", ByID(id: id)) }
    public func reload(_ id: String) async throws { try await client.send("plugin.reload", ByID(id: id)) }

    public func remove(_ id: String, keepingData: Bool) async throws {
        struct Removal: Encodable, Sendable { var id: String; var keepData: Bool }
        try await client.send("plugin.remove", Removal(id: id, keepData: keepingData))
    }

    private struct Update: Encodable, Sendable { var id: String; var source: String?; var apply: Bool? }
    public func check(_ id: String, source: String?) async throws -> PluginUpdate {
        try await client.call("plugin.update", Update(id: id, source: source?.trimmingCharacters(in: .whitespacesAndNewlines)))
    }

    /// Lets the version in that waits. `read` is what the user said yes to: another one may have taken its place.
    public func apply(_ id: String, read consent: PluginConsent) async throws {
        guard let now = try await list().plugins?.first(where: { $0.id == id })?.pending else { throw RPCError(message: "This version does not wait any more.") }
        guard now.consent.fingerprint == consent.fingerprint else { throw RPCError(message: "Another version waits by now. Read that one first.") }
        try await client.send("plugin.update", Update(id: id, apply: true))
    }
}
