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
    /// It was over its limit, and the daemon waits this long before it tries again.
    public var cooldownUntil: Date?
    public func rests(at now: Date = .now) -> Date? { cooldownUntil.flatMap { $0 > now ? $0 : nil } }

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

    /// What a turn ran with.
    init(_ run: RunSummary) {
        provider = run.provider
        model = run.model ?? ""
        permissionMode = run.permissionMode ?? ""
        autoAccept = run.autoAccept ?? false
        thinkingLevel = run.thinkingLevel ?? ""
        profileID = run.profileID.flatMap { $0 == 0 ? nil : $0 }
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

    /// `daemon` names another daemon than the selected one, for a write that comes after a switch.
    public func value<T: Decodable>(_ key: String, as type: T.Type = T.self, daemon other: String? = nil) -> T? {
        read("\(key)@\(other ?? daemon)").flatMap { try? JSONDecoder().decode(T.self, from: $0) }
    }

    public func set<T: Encodable>(_ value: T, for key: String, daemon other: String? = nil) {
        if let data = try? JSONEncoder().encode(value) { write("\(key)@\(other ?? daemon)", data) }
    }
}

/// The run settings of the open chat, and what there is to choose from.
@MainActor
@Observable
public final class RunOptions {
    public private(set) var providers: [Provider] = []
    public private(set) var profiles: [Profile] = []
    /// What a new chat starts with where its workspace has no default. This app's own choice.
    public private(set) var defaultProfileID: Int64?
    /// The agents are known, and what the open chat's workspace allows and prefers.
    public var hasLoaded: Bool { loadedWorkspace != nil && loadedWorkspace == workspaceID }
    /// All that decides the settings of the open chat is known.
    public var isSettled: Bool { hasLoaded && basis != nil }
    /// Models listed first, by provider.
    public private(set) var pinned: [String: [String]] = [:]
    /// Nil until there is a provider to start with.
    public private(set) var config: RunConfig?
    /// The provider of the chat's earlier turns.
    public var chatProvider: String? { basis?.config?.provider }
    private var basis: Basis?
    private var loadedWorkspace: Int64?

    private var policy: WorkspacePolicy?
    private var chatID: Int64?

    @ObservationIgnored public let memory: Memory
    @ObservationIgnored private(set) var client: RPCClient?
    private var workspaceID: Int64?
    @ObservationIgnored var onLoad: () -> Void = {}
    /// The user chose the settings here, and no turn has run with them yet.
    @ObservationIgnored private var isPicked = false
    /// Whether each provider's binary is installed, as reported by `AgentHealth`.
    @ObservationIgnored private var health: [String: ProviderCheck] = [:]

    private func isInstalled(_ id: String) -> Bool {
        switch health[id]?.state {
        case .ready, .signedOut: true
        default: false
        }
    }

    private func isNotInstalled(_ id: String) -> Bool { health[id]?.state == .notInstalled }

    /// Updates which providers are installed so an unpicked default (such as the home composer) avoids uninstalled agents.
    public func updateHealth(_ checks: [String: ProviderCheck]) {
        health = checks
        guard let chatID, !isPicked, basis?.config == nil, picks[chatID] == nil else { return }
        if let current = config, isNotInstalled(current.provider) {
            config = nil
            settle()
        }
    }

    /// How many chats keep settings of their own.
    static let rememberedChats = 300

    init(memory: Memory) { self.memory = memory }

    // MARK: - Reading

    func connected(_ client: RPCClient) {
        self.client = client
        pinned = memory.value("pinnedModels") ?? [:]
        defaultProfileID = memory.value("defaultProfile")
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
            // Not awaited one after the other: the message field waits for all three.
            async let rules: WorkspacePolicy? = workspace == nil ? nil : try? client.call("workspace.policy.get", here)
            let list = try? await providers
            let saved = try? await profiles
            let policy = await rules
            guard let self, self.workspaceID == workspace else { return }
            if let list { self.providers = list.providers }
            if let saved { self.profiles = saved }
            self.policy = policy
            if list != nil { self.loadedWorkspace = workspace }
            self.settle()
            self.onLoad()
        }
    }

    /// The turn that decides what a chat goes on with: its own last one, or for a new fork the one it was forked at.
    struct Basis: Equatable, Sendable {
        var runID: String?
        var config: RunConfig?
        static let nothing = Basis()
    }

    /// The chat on screen changed, or what is known about it did. Without a basis its turns are not read yet, and
    /// nothing is filled in that they could prove wrong.
    func open(chatID: Int64?, workspaceID: Int64?, basis: Basis?) {
        let isSame = chatID == self.chatID
        let old = self.basis
        self.chatID = chatID
        self.basis = basis
        if !isSame {
            config = nil
            isPicked = false
        } else if let basis, basis != old, let config, let chatID {
            if isPicked {
                // The user chose this for the next turn, whatever ran meanwhile.
                remember(config, in: chatID)
            } else if let ran = basis.config, ran.provider != config.provider || ran.model != config.model {
                // A turn was started elsewhere with other settings. What this app filled in, or used before, must not
                // move the chat back.
                self.config = nil
            }
        }
        if let workspaceID, workspaceID != self.workspaceID {
            self.workspaceID = workspaceID
            policy = nil
            reload()
        }
        settle()
    }

    /// Picks the starting settings of a chat: what the user chose here for its next turn, else what its last turn ran
    /// with, else the workspace's default, else what was last used anywhere.
    private func settle() {
        guard let chatID, let basis, config == nil else { return }
        if let pick = picks[chatID], pick.after == basis.runID {
            config = pick.config
        } else if let ran = basis.config {
            config = ran
        } else if hasLoaded {
            if let id = policy?.defaultProfileId, let profile = profiles.first(where: { $0.id == id }) {
                config = RunConfig(profile)
                return
            }
            if policy?.defaultModel?.isEmpty != false, let id = defaultProfileID, let profile = profiles.first(where: { $0.id == id && $0.available != false }) {
                config = RunConfig(profile)
                return
            }
            let last: RunConfig? = memory.value("lastRunConfig")
            if var last, let provider = provider(last.provider), provider.canRun(model: last.model), !isNotInstalled(last.provider) {
                if let profile = last.profileID, !profiles.contains(where: { $0.id == profile }) { last.profileID = nil }
                config = last
            } else {
                let usable = providers.filter { $0.canRun(model: "") }
                let installed = usable.filter { isInstalled($0.id) }
                if let first = installed.first {
                    config = RunConfig(provider: first.id)
                } else {
                    let candidates = usable.filter { !isNotInstalled($0.id) }
                    let pool = candidates.isEmpty ? usable : candidates
                    config = (pool.first { $0.id == "claude-native" } ?? pool.first).map { RunConfig(provider: $0.id) }
                }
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

    func choose(_ config: RunConfig) { change { $0 = config } }
    public func choose(mode: String) { change { $0.permissionMode = mode } }
    public func choose(autoAccept: Bool) { change { $0.autoAccept = autoAccept } }
    public func choose(thinking: String) { change { $0.thinkingLevel = thinking } }

    /// Nil lets go of the profile and keeps its settings.
    public func choose(profile: Profile?) {
        change { config in
            if let profile { config = RunConfig(profile) } else { config.profileID = nil }
        }
    }

    public func setDefault(profile id: Int64?) {
        defaultProfileID = id
        memory.set(id, for: "defaultProfile")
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
        // What the turn ran with counts from now on, and the daemon knows that.
        picks[chatID] = nil
        memory.set(config, for: "lastRunConfig")
    }

    /// Keeps what the user chose for the next turn of a chat, for when it is opened again.
    private func remember(_ config: RunConfig, in chatID: Int64) {
        memory.set(config, for: "lastRunConfig")
        var all = picks
        all[chatID] = Pick(config: config, after: basis?.runID)
        for old in all.keys.sorted().dropLast(Self.rememberedChats) { all[old] = nil }
        picks = all
    }

    /// Starts a new chat with the settings of another turn.
    func seed(_ config: RunConfig, in chatID: Int64) {
        var all = picks
        all[chatID] = Pick(config: config, after: nil)
        picks = all
    }

    private struct Pick: Codable {
        var config: RunConfig
        /// The chat's last turn at that time. Settings chosen before a newer turn are out of date.
        var after: String?
    }

    private var picks: [Int64: Pick] {
        get { memory.value("picks") ?? [:] }
        set { memory.set(newValue, for: "picks") }
    }

    func forgetDaemon() {
        config = nil
        chatID = nil
        workspaceID = nil
        basis = nil
        loadedWorkspace = nil
        isPicked = false
        health = [:]
        policy = nil
        providers = []
        profiles = []
    }
}
