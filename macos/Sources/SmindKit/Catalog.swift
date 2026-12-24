import Foundation
import Observation

// What a run can be started with: providers with their models, modes and efforts, and saved profiles.

public struct Provider: Decodable, Identifiable, Equatable, Sendable {
    public var id: String
    public var label: String
    /// The account kind its plan usage belongs to.
    public var accountProvider: String?
    /// "claude-native", "codex-native" or "acp".
    public var runner: String?
    /// "hidden" when the endpoint cannot turn thinking off.
    public var thinking: String?
    public var modes: [Mode]?
    public var defaultMode: String?
    public var supportsAutoAccept: Bool?
    public var liveModeSwitch: Bool?
    public var supportsSteer: Bool?
    public var supportsInterrupt: Bool?
    public var models: [Model]?
    /// The model a run gets when it names none, when the user configured one.
    public var defaultModel: String?
    public var gate: Gate?
    public var modelGates: [String: Gate]?

    public struct Mode: Decodable, Identifiable, Equatable, Sendable {
        public var id: String
        public var label: String
        public var description: String?
        /// Runs without asking.
        public var autoApproves: Bool?
        public var disabled: Bool?
        public var disabledReason: String?
    }

    public struct Model: Decodable, Identifiable, Equatable, Sendable {
        public var id: String
        public var label: String
        public var description: String?
        public var `default`: Bool?
        public var efforts: [Effort]?
        public var defaultEffort: String?
    }

    public struct Effort: Decodable, Identifiable, Equatable, Sendable {
        public var id: String
        public var description: String?
    }

    /// Why a provider or a model cannot run now.
    public struct Gate: Decodable, Equatable, Sendable {
        public var reason: String
        public var until: Date?
        public var action: Action?
        /// Only a warning: a run may still start.
        public var advisory: Bool?

        public struct Action: Decodable, Equatable, Sendable { public var label: String }

        /// The daemon tells of a change, not of a time that passed.
        public func isOver(at now: Date = .now) -> Bool {
            ["out_of_plan", "cooling_down"].contains(reason) && (until.map { $0 <= now } ?? false)
        }

        public var text: String {
            let time = until.map { " until " + $0.formatted(date: .omitted, time: .shortened) } ?? ""
            return switch reason {
            case "plugin_unavailable": "Plugin unavailable"
            case "not_signed_in": "Signed out"
            case "unsupported_by_harness": "Not supported here"
            case "model_not_in_plan": "Not in your plan"
            case "out_of_plan": "Plan used up" + time
            case "cooling_down": "Cooling down" + time
            default: action?.label ?? reason
            }
        }
    }

    public init(id: String, label: String) {
        self.id = id
        self.label = label
    }

    public func gate(forModel model: String) -> Gate? {
        let gate = modelGates?[model] ?? gate
        return gate?.isOver() == true ? nil : gate
    }

    public func canRun(model: String) -> Bool {
        guard let gate = gate(forModel: model) else { return true }
        return gate.advisory == true
    }

    /// The model a run of this id uses: an empty id is the provider's own default.
    public func model(_ id: String) -> Model? {
        models?.first { id.isEmpty ? $0.default == true : $0.id == id }
    }

    /// A model's name for display. An id the list does not have shows as it is.
    public func modelName(_ id: String) -> String {
        if !id.isEmpty { return model(id)?.label ?? id }
        guard let defaultModel, !defaultModel.isEmpty else { return "Default model" }
        return models?.first { $0.id == defaultModel }?.label ?? defaultModel
    }

    public func mode(_ id: String) -> Mode? {
        let id = id.isEmpty ? defaultMode ?? "" : id
        return modes?.first { $0.id == id }
    }

    /// The mode after this one, for the keyboard. Nil when there is no other.
    public func mode(after id: String) -> Mode? {
        let usable = (modes ?? []).filter { $0.disabled != true }
        guard usable.count > 1 else { return nil }
        let index = usable.firstIndex { $0.id == mode(id)?.id } ?? 0
        return usable[(index + 1) % usable.count]
    }

    public struct Thinking: Identifiable, Equatable, Sendable {
        /// Empty for the model's own default.
        public var id: String
        public var label: String
        public var help: String
    }

    /// The thinking and effort choices for a model. Empty when there is nothing to choose.
    public func thinkingChoices(model id: String) -> [Thinking] {
        let model = model(id)
        let efforts = (model?.efforts ?? []).map { effort in
            Thinking(id: effort.id, label: Self.effortName(effort.id), help: effort.description ?? "")
        }
        switch runner {
        case "claude-native":
            guard thinking != "hidden" else { return [] }
            return [
                Thinking(id: "off", label: "Thinking off", help: "Responds at once."),
                Thinking(id: "", label: "Standard thinking", help: "The model decides how much to think."),
                Thinking(id: "extended", label: "Extended thinking", help: "A large fixed budget for hard turns."),
            ] + efforts.map { Thinking(id: $0.id, label: $0.label + " effort", help: $0.help) }
        case "codex-native":
            guard !efforts.isEmpty else { return [] }
            let name = model?.defaultEffort.map { " (\(Self.effortName($0)))" } ?? ""
            return [Thinking(id: "", label: "Default effort" + name, help: "The model's own default.")]
                + efforts.map { Thinking(id: $0.id, label: $0.label + " effort", help: $0.help) }
        default: return []
        }
    }

    private static func effortName(_ id: String) -> String {
        id == "xhigh" ? "Extra high" : id.prefix(1).uppercased() + id.dropFirst()
    }
}

struct ProviderList: Decodable { var providers: [Provider] }

/// A saved set of run settings.
public struct Profile: Decodable, Identifiable, Equatable, Sendable {
    public var id: Int64
    public var name: String
    public var provider: String
    public var permissionMode: String?
    public var autoAccept: Bool?
    public var thinkingLevel: String?
    public var model: String?
    /// False when the workspace's policy does not let it run there.
    public var available: Bool?
    public var reason: String?

    enum CodingKeys: String, CodingKey {
        case id = "ID", name = "Name", provider = "Provider", permissionMode = "PermissionMode", autoAccept = "AutoAccept"
        case thinkingLevel = "ThinkingLevel", model = "Model", available, reason
    }
}

struct WorkspacePolicy: Decodable, Equatable, Sendable {
    var defaultProfileId: Int64?
    var defaultModel: String?
    var allowProviders: [String]?
    var denyProviders: [String]?
    var allowModels: [String]?
    var denyModels: [String]?

    func allows(provider: String, model: String) -> Bool {
        func allowed(_ id: String, _ allow: [String]?, _ deny: [String]?) -> Bool {
            deny?.contains(id) != true && ((allow ?? []).isEmpty || allow?.contains(id) == true)
        }
        return allowed(provider, allowProviders, denyProviders) && (model.isEmpty || allowed(model, allowModels, denyModels))
    }
}

/// What the next prompt of a chat starts with. An empty mode, model or thinking level is the provider's default.
public struct RunConfig: Codable, Equatable, Sendable {
    public var provider: String
    public var model = ""
    public var permissionMode = ""
    public var autoAccept = false
    public var thinkingLevel = ""
    /// The profile these settings came from. It stays when one of them is changed by hand.
    public var profileID: Int64?

    public init(provider: String) { self.provider = provider }

    init(_ profile: Profile) {
        provider = profile.provider
        model = profile.model ?? ""
        permissionMode = profile.permissionMode ?? ""
        autoAccept = profile.autoAccept ?? false
        thinkingLevel = profile.thinkingLevel ?? ""
        profileID = profile.id
    }

    public func matches(_ profile: Profile) -> Bool { self == RunConfig(profile) }
}

/// Small choices this app remembers, for one daemon at a time since ids belong to one.
@MainActor
public final class Memory {
    private let read: (String) -> Data?
    private let write: (String, Data) -> Void
    public var daemon = ""

    public init(read: @escaping (String) -> Data?, write: @escaping (String, Data) -> Void) {
        self.read = read
        self.write = write
    }

    /// Forgets everything when the app quits.
    public convenience init() {
        final class Box { var values: [String: Data] = [:] }
        let box = Box()
        self.init(read: { box.values[$0] }, write: { box.values[$0] = $1 })
    }

    public func value<T: Decodable>(_ key: String, as type: T.Type = T.self) -> T? {
        read("\(key)@\(daemon)").flatMap { try? JSONDecoder().decode(T.self, from: $0) }
    }

    public func set<T: Encodable>(_ value: T, for key: String) {
        if let data = try? JSONEncoder().encode(value) { write("\(key)@\(daemon)", data) }
    }
}

/// The run settings of the open chat, and what there is to choose from.
@MainActor
@Observable
public final class RunOptions {
    public private(set) var providers: [Provider] = []
    public private(set) var profiles: [Profile] = []
    public private(set) var hasLoaded = false
    /// Models listed first, by provider.
    public private(set) var pinned: [String: [String]] = [:]
    /// Nil until there is a provider to start with.
    public private(set) var config: RunConfig?
    /// The provider of the chat's earlier turns.
    public private(set) var chatProvider: String?

    private var policy: WorkspacePolicy?
    private var chatID: Int64?

    @ObservationIgnored public let memory: Memory
    @ObservationIgnored private var client: RPCClient?
    @ObservationIgnored private var workspaceID: Int64?
    @ObservationIgnored var onLoad: () -> Void = {}
    /// The user chose the settings here, and no turn has run with them yet.
    @ObservationIgnored private var isPicked = false

    /// How many chats keep settings of their own.
    static let rememberedChats = 300

    init(memory: Memory) { self.memory = memory }

    // MARK: - Reading

    func connected(_ client: RPCClient) {
        self.client = client
        pinned = memory.value("pinnedModels") ?? [:]
        reload()
    }

    func disconnected() { client = nil }

    func handle(_ n: DaemonNotification) {
        if n.meansRefetch || ["provider.", "profile.", "workspace.", "config.", "plugin."].contains(where: n.topic.hasPrefix) { reload() }
    }

    func refresh() { reload() }

    private func reload() {
        struct InWorkspace: Encodable, Sendable { var workspaceId: Int64 }
        guard let client else { return }
        let workspace = workspaceID
        Task { [weak self] in
            let here = InWorkspace(workspaceId: workspace ?? 0)
            async let providers: ProviderList = client.call("provider.list", NoParams())
            async let profiles = client.list("profile.list", here, of: Profile.self)
            let list = try? await providers
            let saved = try? await profiles
            let policy: WorkspacePolicy? = workspace == nil ? nil : try? await client.call("workspace.policy.get", here)
            guard let self, self.workspaceID == workspace else { return }
            if let list { self.providers = list.providers }
            if let saved { self.profiles = saved }
            self.policy = policy
            self.hasLoaded = self.hasLoaded || list != nil
            self.settle()
            self.onLoad()
        }
    }

    /// The chat on screen changed, or what is known about it did.
    func open(chatID: Int64?, provider: String?, workspaceID: Int64?) {
        let isSame = chatID == self.chatID
        // A turn on another provider makes that one the chat's own, also when it was started elsewhere. Only what the
        // user picked here stands against it: what this app filled in must never move a chat to another agent.
        if isSame, let provider, provider != chatProvider, config?.provider != provider, !isPicked { config = nil }
        chatProvider = provider
        self.chatID = chatID
        if !isSame {
            config = nil
            isPicked = false
        }
        if let workspaceID, workspaceID != self.workspaceID {
            self.workspaceID = workspaceID
            reload()
        }
        settle()
    }

    /// Picks the starting settings of a chat: its own from last time, else its provider, else the workspace's default,
    /// else what was last used anywhere.
    private func settle() {
        guard let chatID, config == nil else { return }
        if let own = remembered[chatID], chatProvider == nil || own.provider == chatProvider {
            config = own
        } else if let chatProvider {
            config = RunConfig(provider: chatProvider)
        } else if hasLoaded {
            if let id = policy?.defaultProfileId, let profile = profiles.first(where: { $0.id == id }) {
                config = RunConfig(profile)
                return
            }
            let last: RunConfig? = memory.value("lastRunConfig")
            if var last, let provider = provider(last.provider), provider.canRun(model: last.model) {
                if let profile = last.profileID, !profiles.contains(where: { $0.id == profile }) { last.profileID = nil }
                config = last
            } else {
                let usable = providers.filter { $0.canRun(model: "") }
                config = (usable.first { $0.id == "claude-native" } ?? usable.first).map { RunConfig(provider: $0.id) }
            }
            if let model = policy?.defaultModel, !model.isEmpty { config?.model = model }
        }
    }

    // MARK: - Choosing

    public func provider(_ id: String) -> Provider? { providers.first { $0.id == id } }
    public var provider: Provider? { config.flatMap { provider($0.provider) } }
    public var profile: Profile? { config?.profileID.flatMap { id in profiles.first { $0.id == id } } }
    /// The settings came from a profile and were then changed.
    public var isCustom: Bool { profile.map { config?.matches($0) == false } ?? false }
    /// The next turn moves this chat to another provider.
    public var switchesProvider: Bool { chatProvider != nil && config != nil && config?.provider != chatProvider }

    /// Why a choice cannot run, or nil.
    public func obstacle(provider: String, model: String) -> String? {
        if policy?.allows(provider: provider, model: model) == false { return "Not allowed in this workspace" }
        guard let info = self.provider(provider), !info.canRun(model: model) else { return nil }
        return info.gate(forModel: model)?.text
    }

    public func choose(provider: String, model: String) {
        change { config in
            if config.provider != provider {
                // Modes and levels belong to a provider.
                config = RunConfig(provider: provider)
            }
            config.model = model
            let choices = self.provider(provider)?.thinkingChoices(model: model) ?? []
            if !choices.contains(where: { $0.id == config.thinkingLevel }) { config.thinkingLevel = "" }
        }
    }

    public func choose(mode: String) { change { $0.permissionMode = mode } }
    public func choose(autoAccept: Bool) { change { $0.autoAccept = autoAccept } }
    public func choose(thinking: String) { change { $0.thinkingLevel = thinking } }

    /// Nil lets go of the profile and keeps its settings.
    public func choose(profile: Profile?) {
        change { config in
            if let profile { config = RunConfig(profile) } else { config.profileID = nil }
        }
    }

    public func undoSwitch() {
        guard let chatProvider else { return }
        change { $0 = RunConfig(provider: chatProvider) }
    }

    public func nextThinking() {
        guard let config, let choices = provider?.thinkingChoices(model: config.model), !choices.isEmpty else { return }
        let index = choices.firstIndex { $0.id == config.thinkingLevel } ?? 0
        choose(thinking: choices[(index + 1) % choices.count].id)
    }

    public func togglePin(_ model: String, of provider: String) {
        var models = pinned[provider] ?? []
        if let index = models.firstIndex(of: model) { models.remove(at: index) } else { models.append(model) }
        pinned[provider] = models.isEmpty ? nil : models
        memory.set(pinned, for: "pinnedModels")
    }

    public func isPinned(_ model: String, of provider: String) -> Bool { pinned[provider]?.contains(model) == true }

    private func change(_ edit: (inout RunConfig) -> Void) {
        var config = config ?? RunConfig(provider: "")
        edit(&config)
        guard !config.provider.isEmpty else { return }
        self.config = config
        isPicked = true
        if let chatID { remember(config, in: chatID) } else { memory.set(config, for: "lastRunConfig") }
    }

    /// A turn of this chat started with these settings.
    func used(_ config: RunConfig, in chatID: Int64) {
        if chatID == self.chatID { isPicked = false }
        remember(config, in: chatID)
    }

    /// Keeps what a chat runs with, for when it is opened again and for new chats.
    private func remember(_ config: RunConfig, in chatID: Int64) {
        memory.set(config, for: "lastRunConfig")
        var all = remembered
        all[chatID] = config
        for old in all.keys.sorted().dropLast(Self.rememberedChats) { all[old] = nil }
        memory.set(all, for: "runConfigs")
    }

    private var remembered: [Int64: RunConfig] { memory.value("runConfigs") ?? [:] }

    func forgetDaemon() {
        config = nil
        chatID = nil
        workspaceID = nil
        chatProvider = nil
        policy = nil
        providers = []
        profiles = []
        hasLoaded = false
    }
}
