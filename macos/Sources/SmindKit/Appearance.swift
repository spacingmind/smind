import Foundation
import Observation

/// How the app looks. The same choices as in the desktop app, by the same names.
public struct Appearance: Codable, Equatable, Sendable {
    public enum Scheme: String, Codable, CaseIterable, Sendable { case light, dark, system }
    public enum WindowScheme: String, Codable, CaseIterable, Sendable { case inherit, light, dark, system }
    /// Neutral is the Mac's own accent color.
    public enum Accent: String, Codable, CaseIterable, Sendable {
        case neutral, blue, green, violet, orange, rose

        /// Nil for the system's.
        public func color(dark: Bool) -> Int? {
            switch self {
            case .neutral: nil
            case .blue: dark ? 0x60A5FA : 0x2563EB
            case .green: dark ? 0x4ADE80 : 0x15803D
            case .violet: dark ? 0xA78BFA : 0x7C3AED
            case .orange: dark ? 0xFB923C : 0xC2410C
            case .rose: dark ? 0xFB7185 : 0xBE123C
            }
        }
    }
    public enum Size: String, Codable, CaseIterable, Sendable {
        case small, medium, large
        var scale: Double { self == .small ? 0.9 : self == .large ? 1.15 : 1 }
    }
    public enum Motion: String, Codable, CaseIterable, Sendable { case system, reduce, allow = "no-preference" }
    public enum Density: String, Codable, CaseIterable, Sendable {
        case compact, comfortable, spacious
        /// How much room there is, against the usual.
        public var room: Double { self == .compact ? 0.6 : self == .spacious ? 1.4 : 1 }
    }
    public enum Material: String, Codable, CaseIterable, Sendable { case sidebar, window, hud, menu }

    /// What each kind of text is for.
    public enum Text: Sendable { case interface, content, code }

    public struct Imported: Codable, Equatable, Sendable {
        public var theme: Theme
        /// One that is off stays in the list, and cannot be chosen.
        public var isOn = true
    }

    public var scheme = Scheme.system
    public var accent = Accent.neutral
    public var highContrast = false
    public var motion = Motion.system
    public var density = Density.comfortable
    public var transcript = Density.comfortable
    public var interface = Size.medium
    public var content = Size.medium
    public var code = Size.medium
    public var zoom = 1.0
    public var hasVibrancy = true
    public var material = Material.sidebar
    public var opacity = 1.0
    public var taskWindows = WindowScheme.inherit
    public var celebrates = false
    /// Kept whole, so that it stays while its plugin or daemon is away.
    public var theme: Theme?
    public var imported: [Imported] = []
    /// Groups that the daemon keeps for all devices.
    public var synced: Set<Group> = []
    /// The web app's zoom, which this app passes on as it is: its own is for this Mac only.
    var webZoom = 100.0

    public init() {}

    private enum CodingKeys: String, CodingKey {
        case scheme, accent, highContrast, motion, density, transcript, interface, content, code, zoom, hasVibrancy, material, opacity, taskWindows, celebrates, theme, imported
        case synced, webZoom
    }

    /// What cannot be read keeps its standard, so that one odd value does not reset the rest.
    public init(from decoder: Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        func read<T: Decodable>(_ key: CodingKeys, _ target: inout T) { if let value = try? values.decode(T.self, forKey: key) { target = value } }
        read(.scheme, &scheme)
        read(.accent, &accent)
        read(.highContrast, &highContrast)
        read(.motion, &motion)
        read(.density, &density)
        read(.transcript, &transcript)
        read(.interface, &interface)
        read(.content, &content)
        read(.code, &code)
        read(.zoom, &zoom)
        read(.hasVibrancy, &hasVibrancy)
        read(.material, &material)
        read(.opacity, &opacity)
        read(.taskWindows, &taskWindows)
        read(.celebrates, &celebrates)
        theme = try? values.decode(Theme.self, forKey: .theme)
        read(.imported, &imported)
        read(.synced, &synced)
        read(.webZoom, &webZoom)
        zoom = Self.zooms.min { abs($0 - zoom) < abs($1 - zoom) } ?? 1
        opacity = min(max(opacity, 0.6), 1)
    }

    // MARK: - Zoom

    /// As in the desktop app.
    public static let zooms = [0.5, 0.67, 0.8, 0.9, 1, 1.1, 1.25, 1.5, 1.75, 2]
    public var canZoomIn: Bool { zoom < 2 }
    public var canZoomOut: Bool { zoom > 0.5 }
    public mutating func zoomIn() { zoom = Self.zooms.first { $0 > zoom + 0.001 } ?? zoom }
    public mutating func zoomOut() { zoom = Self.zooms.last { $0 < zoom - 0.001 } ?? zoom }

    public func scale(_ text: Text) -> Double {
        zoom * (text == .interface ? interface : text == .content ? content : code).scale
    }

    /// Light, dark, system, and around again.
    public mutating func nextScheme() { scheme = scheme == .light ? .dark : scheme == .dark ? .system : .light }

    // MARK: - Themes

    /// Adds themes, and puts a newer version of one in its place, also where it is in use.
    public mutating func add(_ themes: [Theme]) {
        for new in themes {
            if let index = imported.firstIndex(where: { $0.theme.qualified == new.qualified }) { imported[index].theme = new } else { imported.append(Imported(theme: new)) }
            if theme?.qualified == new.qualified { theme = new }
        }
        imported = Array(imported.prefix(Theme.mostKept))
    }

    public mutating func setOn(_ isOn: Bool, _ qualified: String) {
        guard let index = imported.firstIndex(where: { $0.theme.qualified == qualified }) else { return }
        imported[index].isOn = isOn
        if !isOn, theme?.qualified == qualified { theme = nil }
    }

    public mutating func remove(_ qualified: String) {
        imported.removeAll { $0.theme.qualified == qualified }
        if theme?.qualified == qualified { theme = nil }
    }

    // MARK: - Groups that can be shared

    public enum Group: String, Codable, CaseIterable, Sendable { case theme, accent, fonts, density, accessibility }

    func value(of group: Group) -> JSONValue {
        switch group {
        case .theme: .object(["preference": .string(scheme.rawValue)])
        case .accent: .object(["id": .string(accent.rawValue)])
        case .fonts: .object(["interface": .string(interface.rawValue), "content": .string(content.rawValue), "code": .string(code.rawValue)])
        case .density: .object(["density": .string(density.rawValue), "zoom": .number(webZoom), "transcript": .string(transcript.rawValue)])
        case .accessibility: .object(["motion": .string(motion.rawValue), "highContrast": .bool(highContrast)])
        }
    }

    /// Takes a value of the daemon. False, and nothing changes, when it is not one this app knows.
    mutating func take(_ value: JSONValue, for group: Group) -> Bool {
        guard case .object(let fields) = value else { return false }
        func field<T: RawRepresentable>(_ name: String, _ type: T.Type = T.self) -> T? where T.RawValue == String {
            if case .string(let text)? = fields[name] { T(rawValue: text) } else { nil }
        }
        switch group {
        case .theme:
            guard let new = field("preference", Scheme.self) else { return false }
            scheme = new
        case .accent:
            guard let new = field("id", Accent.self) else { return false }
            accent = new
        case .fonts:
            guard let i = field("interface", Size.self), let c = field("content", Size.self), let k = field("code", Size.self) else { return false }
            (interface, content, code) = (i, c, k)
        case .density:
            guard let d = field("density", Density.self), let t = field("transcript", Density.self), case .number(let z)? = fields["zoom"] else { return false }
            (density, transcript, webZoom) = (d, t, z)
        case .accessibility:
            guard let m = field("motion", Motion.self), case .bool(let high)? = fields["highContrast"] else { return false }
            (motion, highContrast) = (m, high)
        }
        return true
    }
}

/// Keeps the looks of this Mac, shares the groups the user wants shared, and knows the themes of the daemon's plugins.
@MainActor
@Observable
public final class AppearanceStore: DaemonModel {
    public var settings: Appearance {
        didSet {
            guard settings != oldValue else { return }
            if let data = try? JSONEncoder().encode(settings) { write(data) }
            for group in Appearance.Group.allCases where settings.synced.contains(group) {
                if !oldValue.synced.contains(group) { agreed[group] = nil }
                if settings.value(of: group) != agreed[group] { push(group) }
            }
        }
    }
    public private(set) var plugins: [Theme] = []
    /// False on a daemon that keeps no looks. Nil until it has answered.
    public private(set) var canSync: Bool?

    @ObservationIgnored private let write: (Data) -> Void
    @ObservationIgnored private var client: RPCClient?
    /// What this app and the daemon last had in common.
    @ObservationIgnored private var agreed: [Appearance.Group: JSONValue] = [:]
    @ObservationIgnored private var pushing: Task<Void, Never>?

    public init(read: () -> Data?, write: @escaping (Data) -> Void) {
        self.write = write
        settings = read().flatMap { try? JSONDecoder().decode(Appearance.self, from: $0) } ?? Appearance()
    }

    /// Themes to choose from.
    public var themes: [Theme] { plugins + settings.imported.filter(\.isOn).map(\.theme) }

    public func connected(_ client: RPCClient) {
        self.client = client
        loadThemes(from: client)
        Task { await pull() }
    }

    /// A plugin turned on, off, updated or removed after the connection came up changes the themes on offer.
    public func handle(_ n: DaemonNotification) {
        guard let client, n.meansRefetch || n.topic == "plugin.updated" || n.topic == "config.updated" else { return }
        loadThemes(from: client)
    }

    @ObservationIgnored private var themeRound = 0

    private func loadThemes(from client: RPCClient) {
        themeRound += 1
        let round = themeRound
        Task {
            let found = try? await client.list("plugin.themes", NoParams(), of: Theme.self)
            // An older answer never replaces a newer one.
            guard client === self.client, round == themeRound, let found else { return }
            plugins = found.filter(\.isUsable)
            // A newer version of the plugin may have other colors.
            if let new = plugins.first(where: { $0.qualified == settings.theme?.qualified }) { settings.theme = new }
        }
    }

    public func disconnected() { client = nil }

    public func forgetDaemon() { (plugins, canSync, agreed) = ([], nil, [:]) }

    /// The daemon's value wins on a new connection: another device may have changed it. What the user changes here
    /// while the answer is under way wins over that.
    private func pull() async {
        struct Entry: Decodable, Sendable { var value: JSONValue }
        struct Reply: Decodable, Sendable { var groups: [String: Entry]? }
        guard let client else { return }
        let before = settings
        do {
            let reply: Reply = try await client.call("appearance.get", NoParams())
            guard client === self.client else { return }
            canSync = true
            var new = settings
            for group in Appearance.Group.allCases where new.synced.contains(group) && new.value(of: group) == before.value(of: group) {
                if let value = reply.groups?[group.rawValue]?.value, new.take(value, for: group) { agreed[group] = new.value(of: group) }
            }
            settings = new
            for group in new.synced where new.value(of: group) != agreed[group] { push(group) }
        } catch is RPCError {
            if client === self.client { canSync = false }
        } catch {}
    }

    /// One after the other, so that the last choice is the one that stays. One that fails goes with the next connection.
    private func push(_ group: Appearance.Group) {
        struct Params: Encodable, Sendable { var group: String; var value: JSONValue }
        guard let client, canSync == true else { return }
        let previous = pushing
        pushing = Task {
            await previous?.value
            let value = settings.value(of: group)
            guard client === self.client, value != agreed[group] else { return }
            if (try? await client.send("appearance.set", Params(group: group.rawValue, value: value))) != nil, client === self.client { agreed[group] = value }
        }
    }
}
