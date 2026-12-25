import Foundation
import Testing
@testable import SmindKit

/// What of a plugin the app shows has to follow the plugin while the app is open (#1743).
@MainActor
@Suite(.timeLimit(.minutes(1)))
struct PluginRefreshTests {
    private final class Flag: @unchecked Sendable {
        private let lock = NSLock()
        private var value = false
        var isOn: Bool { get { lock.withLock { value } } set { lock.withLock { value = newValue } } }
    }

    private func until(_ condition: () -> Bool) async throws {
        let deadline = ContinuousClock.now + .seconds(20)
        while !condition(), ContinuousClock.now < deadline { try await Task.sleep(for: .milliseconds(10)) }
    }

    /// F-02: the theme of a plugin that is turned on after the app connected is offered without a new start.
    @Test func aPluginThemeAppearsWhenThePluginIsTurnedOn() async throws {
        let on = Flag(), asked = Flag()
        let theme = Theme(plugin: "pulse", id: "sand", qualified: "pulse:sand", label: "Pulse Sand", schemes: ["light": Dictionary(uniqueKeysWithValues: Theme.tokens.map { ("--" + $0, "#112233") })])
        let themes = String(decoding: try JSONEncoder().encode([theme]), as: UTF8.self)
        let transport = FakeTransport()
        let server = Task { await transport.serve { request in
            switch request.method {
            case "plugin.themes":
                defer { asked.isOn = true }
                return on.isOn ? themes : "[]"
            case "appearance.get": return #"{"groups":{}}"#
            default: return "null"
            }
        } }
        let client = RPCClient(transport: transport)
        await client.start()
        defer { server.cancel(); transport.close() }
        let store = AppearanceStore(read: { nil }, write: { _ in })
        store.connected(client)
        // The plugin must not be on before the first look has its answer, however late that is.
        try await until { asked.isOn }
        #expect(asked.isOn && store.themes.isEmpty)
        try await Task.sleep(for: .milliseconds(100))
        on.isOn = true
        store.handle(DaemonNotification(topic: "plugin.event", seq: 1, raw: Data("{}".utf8)))
        try await Task.sleep(for: .milliseconds(100))
        #expect(store.themes.isEmpty, "a plugin's own event is no change of the plugins")
        store.handle(DaemonNotification(topic: "plugin.updated", seq: 2, raw: Data("{}".utf8)))
        try await until { !store.themes.isEmpty }
        #expect(store.themes.map(\.qualified) == ["pulse:sand"])
    }

    /// F-04: a click that met a plugin that was gone leaves no banner once the panel shows again.
    @Test func theBannerGoesWhenThePanelIsBack() async throws {
        let transport = FakeTransport()
        let server = Task { await transport.serve { _ in #"{"view":{"ui":1,"root":{"type":"text","text":"back"}}}"# } }
        let client = RPCClient(transport: transport)
        await client.start()
        defer { server.cancel(); transport.close() }
        let model = PluginPanelModel(PluginPanelID(plugin: "a", panel: "p"))
        model.trouble = "The plugin does not run."
        await model.load(client)
        #expect(model.shown != nil && model.trouble == nil)
    }
}
