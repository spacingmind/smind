import Foundation
import Observation

/// One panel of a plugin.
public struct PluginPanelID: Hashable, Codable, Sendable {
    public var plugin: String
    public var panel: String
    public init(plugin: String, panel: String) { (self.plugin, self.panel) = (plugin, panel) }

    /// As a tab names it.
    public init?(_ text: String) {
        let parts = text.split(separator: "/", maxSplits: 1).map(String.init)
        guard parts.count == 2 else { return nil }
        self.init(plugin: parts[0], panel: parts[1])
    }
    public var text: String { "\(plugin)/\(panel)" }
}

public struct PluginPanel: Decodable, Equatable, Sendable {
    public var plugin: String
    public var id: String
    public var title: String
    public var icon: String?
    /// task, sidebar or palette.
    public var `where`: String
    public var place: PluginPanelID { PluginPanelID(plugin: plugin, panel: id) }
}

public struct PluginSidebarItem: Decodable, Equatable, Sendable {
    public var plugin: String
    public var id: String
    public var title: String
    public var icon: String?
    public var opens: String
    public var place: PluginPanelID { PluginPanelID(plugin: plugin, panel: opens) }
}

/// The panels of the plugins that are on.
@MainActor
@Observable
public final class PluginPanels: DaemonModel {
    /// What of a panel's description this app can draw.
    nonisolated static let level = 1

    /// Nil until the daemon has said.
    public private(set) var all: [PluginPanel]?
    public private(set) var sidebar: [PluginSidebarItem] = []
    /// Grows when what a panel shows may have changed.
    private var versions: [PluginPanelID: Int] = [:]
    private var pluginVersions: [String: Int] = [:]
    private var round = 0
    public private(set) var client: RPCClient?

    public init() {}

    public subscript(place: PluginPanelID) -> PluginPanel? { all?.first { $0.place == place } }

    /// For tasks: the ones that open as a tab.
    public var forTasks: [PluginPanel] { (all ?? []).filter { $0.where == "task" || $0.where == "palette" } }

    public func version(of place: PluginPanelID) -> Int { round + (versions[place] ?? 0) + (pluginVersions[place.plugin] ?? 0) }

    public func refresh(_ place: PluginPanelID) { versions[place, default: 0] += 1 }

    public func connected(_ client: RPCClient) {
        self.client = client
        load()
    }
    public func disconnected() { client = nil }
    public func forgetDaemon() { (all, sidebar, versions, pluginVersions) = (nil, [], [:], [:]) }

    public func handle(_ n: DaemonNotification) {
        if n.meansRefetch || n.topic == "plugin.updated" || n.topic == "config.updated" { load() }
        guard n.topic == "plugin.event" else { return }
        struct Event: Decodable { var pluginId: String; var panelId: String? }
        guard let event = try? n.decode(Event.self) else { return }
        if let panel = event.panelId { refresh(PluginPanelID(plugin: event.pluginId, panel: panel)) } else { pluginVersions[event.pluginId, default: 0] += 1 }
    }

    private func load() {
        guard let client else { return }
        Task {
            struct Level: Encodable, Sendable { var ui = PluginPanels.level }
            struct Answer: Decodable, Sendable { var panels: [PluginPanel]?; var sidebar: [PluginSidebarItem]? }
            // Without an answer the tabs that are open stay: only a list without them says that they are gone.
            guard let answer = try? await client.call("plugin.panels", Level(), as: Answer.self), client === self.client else { return }
            (all, sidebar) = (answer.panels ?? [], answer.sidebar ?? [])
            round += 1
        }
    }
}

/// What a panel shows, as the plugin describes it. The daemon has checked it, and what this app does not know shows as such.
public indirect enum PluginNode: Equatable, Sendable {
    public enum Tone: String, Sendable { case success, warning, danger, muted }
    public enum Icon: Equatable, Sendable { case name(String), svg(String) }
    public struct Item: Equatable, Sendable {
        public var title: String, subtitle: String, badge: String
        public var icon: Icon?
        public var tone: Tone?
        public var action: PluginAction?
    }
    public struct Column: Equatable, Sendable { public var key: String, label: String; public var isAtEnd: Bool }
    public struct Field: Equatable, Identifiable, Sendable {
        public enum Kind: Equatable, Sendable { case text, secret, toggle, select([Option]) }
        public struct Option: Equatable, Hashable, Sendable { public var value: String, label: String }
        public var name: String, label: String, placeholder: String
        public var kind: Kind
        public var isRequired: Bool
        public var start: JSONValue
        public var id: String { name }
    }
    public struct Form: Equatable, Sendable {
        public var fields: [Field]
        public var submit: String
        public var action: PluginAction?

        public var start: [String: JSONValue] { Dictionary(fields.map { ($0.name, $0.start) }) { first, _ in first } }
        /// Something that has to be there is not.
        public func isBlocked(_ values: [String: JSONValue]) -> Bool {
            fields.contains { $0.isRequired && $0.kind != .toggle && (values[$0.name]?.stringValue ?? "").isEmpty }
        }
    }

    case stack([PluginNode], isRow: Bool, wraps: Bool, gap: Double)
    case heading(String, level: Int)
    case text(String, isSmall: Bool, tone: Tone?)
    case markdown(String)
    case badge(String, icon: Icon?, tone: Tone?)
    case button(String, icon: Icon?, isDangerous: Bool, isDisabled: Bool, action: PluginAction?)
    case list([Item])
    case facts([(key: String, value: String, tone: Tone?)])
    case table([Column], rows: [[String]])
    case code(String)
    case diff(String)
    case progress(Double, label: String, tone: Tone?)
    case form(Form)
    case empty(title: String, text: String, icon: Icon?)
    case error(title: String, text: String)
    case unknown

    static let mostDepth = 16

    /// The whole description. Nil when it is for a newer app.
    public static func parse(_ document: JSONValue?) -> PluginNode? {
        guard case .number(let level)? = document?["ui"], Int(level) <= PluginPanels.level, let root = document?["root"] else { return nil }
        return PluginNode(root, depth: 0)
    }

    private init(_ node: JSONValue, depth: Int) {
        func text(_ key: String) -> String { node[key]?.stringValue ?? "" }
        let tone = node["tone"]?.stringValue.flatMap(Tone.init), icon = Self.icon(node["icon"])
        guard depth <= Self.mostDepth, let type = node["type"]?.stringValue else { self = .unknown; return }
        switch type {
        case "stack", "row":
            let children = (node["children"]?.arrayValue ?? []).map { PluginNode($0, depth: depth + 1) }
            self = .stack(children, isRow: type == "row", wraps: node["wrap"] == .bool(true), gap: ["sm": 6, "lg": 20][text("gap")] ?? 12)
        case "heading": self = .heading(text("text"), level: node["level"].flatMap { if case .number(let n) = $0 { Int(n) } else { nil } } ?? 2)
        case "text": self = .text(text("text"), isSmall: text("size") == "sm", tone: tone)
        case "markdown": self = .markdown(text("text"))
        case "badge": self = .badge(text("text"), icon: icon, tone: tone)
        case "button": self = .button(text("label"), icon: icon, isDangerous: tone == .danger, isDisabled: node["disabled"] == .bool(true), action: node["action"].flatMap(PluginAction.init))
        case "list":
            self = .list((node["items"]?.arrayValue ?? []).map { item in
                Item(title: item["title"]?.stringValue ?? "", subtitle: item["subtitle"]?.stringValue ?? "", badge: item["badge"]?.stringValue ?? "", icon: Self.icon(item["icon"]),
                     tone: item["tone"]?.stringValue.flatMap(Tone.init), action: item["action"].flatMap(PluginAction.init))
            })
        case "keyValue":
            self = .facts((node["items"]?.arrayValue ?? []).map { ($0["key"]?.stringValue ?? "", $0["value"]?.stringValue ?? "", $0["tone"]?.stringValue.flatMap(Tone.init)) })
        case "table":
            let columns = (node["columns"]?.arrayValue ?? []).compactMap { one in one["key"]?.stringValue.map { Column(key: $0, label: one["label"]?.stringValue ?? "", isAtEnd: one["align"]?.stringValue == "end") } }
            self = .table(columns, rows: (node["rows"]?.arrayValue ?? []).map { row in columns.map { Self.cell(row[$0.key]) } })
        case "code": self = .code(text("text"))
        case "diff": self = .diff(text("text"))
        case "progress":
            var value = 0.0
            if case .number(let number)? = node["value"], number.isFinite { value = min(1, max(0, number)) }
            self = .progress(value, label: text("label"), tone: tone)
        case "form":
            let fields = (node["fields"]?.arrayValue ?? []).compactMap(Self.field), submit = node["submit"]
            self = .form(Form(fields: fields, submit: submit?["label"]?.stringValue ?? "Send", action: submit?["action"].flatMap(PluginAction.init)))
        case "empty": self = .empty(title: text("title"), text: text("text"), icon: icon)
        case "error": self = .error(title: text("title"), text: text("text"))
        default: self = .unknown
        }
    }

    private static func icon(_ value: JSONValue?) -> Icon? { value?.stringValue.map(Icon.name) ?? value?["svg"]?.stringValue.map(Icon.svg) }

    private static func cell(_ value: JSONValue?) -> String {
        switch value {
        case .bool(let isTrue): isTrue ? "Yes" : "No"
        case .number(let number): number == number.rounded() && abs(number) < 1e15 ? String(Int64(number)) : String(number)
        case .string(let text): text
        default: ""
        }
    }

    private static func field(_ value: JSONValue) -> Field? {
        guard let name = value["name"]?.stringValue, !name.isEmpty else { return nil }
        let kind: Field.Kind = switch value["type"]?.stringValue {
        case "toggle": .toggle
        case "secret": .secret
        case "select": .select((value["options"]?.arrayValue ?? []).map { .init(value: $0["value"]?.stringValue ?? "", label: $0["label"]?.stringValue ?? "") })
        default: .text
        }
        let start: JSONValue = kind == .toggle ? .bool(value["default"] == .bool(true)) : .string(value["default"]?.stringValue ?? "")
        return Field(name: name, label: value["label"]?.stringValue ?? "", placeholder: value["placeholder"]?.stringValue ?? "", kind: kind, isRequired: value["required"] == .bool(true), start: start)
    }

    public static func == (a: PluginNode, b: PluginNode) -> Bool { String(describing: a) == String(describing: b) }
}

/// What a click in a panel asks for.
public enum PluginAction: Equatable, Sendable {
    case call(String, params: [String: JSONValue])
    case prompt(String)
    case command(String)
    case open(panel: String, context: JSONValue?)
    case web(URL)

    init?(_ value: JSONValue) {
        func text(_ key: String) -> String? { value[key]?.stringValue.flatMap { $0.isEmpty ? nil : $0 } }
        switch value["kind"]?.stringValue {
        case "rpc":
            guard let name = text("rpc") else { return nil }
            if case .object(let params)? = value["params"] { self = .call(name, params: params) } else { self = .call(name, params: [:]) }
        case "prompt": guard let prompt = text("text") else { return nil }; self = .prompt(prompt)
        case "command": guard let name = text("name") else { return nil }; self = .command(name)
        case "openPanel": guard let panel = text("panel") else { return nil }; self = .open(panel: panel, context: value["context"])
        case "openUrl": guard let url = text("url").flatMap(Self.webPage) else { return nil }; self = .web(url)
        default: return nil
        }
    }

    /// Only a page of the web, and with no login in its address.
    public static func webPage(_ text: String) -> URL? {
        guard let url = URL(string: text), ["http", "https"].contains(url.scheme?.lowercased()), url.host?.isEmpty == false, url.user == nil, url.password == nil else { return nil }
        return url
    }
}

/// A panel on screen: what it shows, and what its buttons do.
@MainActor
@Observable
public final class PluginPanelModel {
    public let place: PluginPanelID
    public let taskID: Int64?
    /// Nil until the plugin has answered.
    public private(set) var shown: PluginNode?
    /// Why there is nothing, or nothing new.
    public private(set) var error: String?
    /// What went wrong with a click.
    public var trouble: String?
    public private(set) var isBusy = false
    /// Waits for the user's yes.
    public var askedPage: URL?
    @ObservationIgnored private var generation = 0

    public init(_ place: PluginPanelID, taskID: Int64? = nil) { (self.place, self.taskID) = (place, taskID) }

    public func load(_ client: RPCClient) async {
        struct Context: Encodable, Sendable { var taskId: Int64 }
        struct View: Encodable, Sendable { var pluginId, panelId: String; var ui = PluginPanels.level; var context: Context? }
        struct Answer: Decodable, Sendable { var view: JSONValue? }
        generation += 1
        let mine = generation
        let view = View(pluginId: place.plugin, panelId: place.panel, context: taskID.map { Context(taskId: $0) })
        do {
            var answer: Answer?
            // Just turned on, or the daemon just started: its program takes a moment.
            for _ in 0..<10 where answer == nil {
                do { answer = try await client.call("plugin.view", view) } catch let error as RPCError where error.code == "plugin_unavailable" {
                    try await Task.sleep(for: .milliseconds(500))
                    guard mine == generation else { return }
                }
            }
            if answer == nil { answer = try await client.call("plugin.view", view) }
            guard mine == generation else { return }
            shown = PluginNode.parse(answer?.view)
            error = shown == nil ? "This panel is for a newer version of the app." : nil
            // What a click ran into is old news once the plugin shows its panel again, as after a restart.
            if shown != nil { trouble = nil }
        } catch {
            guard mine == generation, !Task.isCancelled, !(error is CancellationError) else { return }
            self.error = Self.words(for: error)
        }
    }

    static func words(for error: Error) -> String {
        switch (error as? RPCError)?.code {
        case "ui_level_too_low": "This panel is for a newer version of the app."
        case "view_invalid": "The plugin sent something that is no panel. \(error.localizedDescription)"
        case "plugin_unavailable": "The plugin does not run."
        case "unknown_panel": "This panel is not there any more."
        default: error.localizedDescription
        }
    }

    /// Text goes to `write`, which puts it in a draft and never sends it. False from there is that no chat is open.
    public func run(_ action: PluginAction, values: [String: JSONValue]? = nil, client: RPCClient, write: (String) -> Bool, open: (PluginPanelID) -> Void, refresh: () -> Void) async {
        guard !isBusy else { return }
        trouble = nil
        func put(_ text: String) { if !write(text) { trouble = "Open a chat first. The text goes there." } }
        switch action {
        case .web(let page): askedPage = page
        case .prompt(let text): put(text)
        case .open(let panel, _): open(PluginPanelID(plugin: place.plugin, panel: panel))
        case .call(let name, var params):
            if let values { params["values"] = .object(values) }
            if await call(place.plugin, name, params, client) != nil { refresh() }
        case .command(let name):
            isBusy = true
            let known = try? await client.list("plugin.commands", NoParams(), of: PluginCommand.self)
            isBusy = false
            guard let known else { return trouble = "The daemon did not answer." }
            guard let command = known.first(where: { $0.qualified == name }) else { return trouble = "There is no command \(name)." }
            if let prompt = command.prompt, !prompt.isEmpty { return put(prompt) }
            guard let rpc = command.rpc, !rpc.isEmpty, let answer = await call(command.plugin, rpc, ["command": .string(command.qualified), "args": .string("")], client) else { return }
            guard let prompt = answer["prompt"]?.stringValue, SlashCommand.isUsable(prompt) else { return trouble = "The plugin \(command.plugin) gave no text for \(name)." }
            put(prompt)
        }
    }

    private func call(_ plugin: String, _ name: String, _ params: [String: JSONValue], _ client: RPCClient) async -> JSONValue? {
        struct Call: Encodable, Sendable { var pluginId, rpc: String; var params: [String: JSONValue] }
        isBusy = true
        defer { isBusy = false }
        do { return try await client.call("plugin.call", Call(pluginId: plugin, rpc: name, params: params), as: JSONValue?.self) ?? .null } catch {
            trouble = Self.words(for: error)
            return nil
        }
    }
}
