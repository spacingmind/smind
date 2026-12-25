import AppKit
import SwiftUI
import Testing
@testable import SmindKit
@testable import SmindMac

/// Recording keys in the shortcut list: "Change" takes one press, "Record Chord…" each press as a step, as in the web app.
@MainActor
struct ShortcutViewTests {
    private func press(_ key: Shortcut?, code: UInt16 = 40, bare: Bool = false) -> ShortcutCapture.Press { .init(shortcut: key, keyCode: code, isBare: bare) }
    private let escape = ShortcutCapture.Press(shortcut: Shortcut("escape", []), keyCode: 53, isBare: true)
    private let enter = ShortcutCapture.Press(shortcut: Shortcut("return", []), keyCode: 36, isBare: true)
    private let delete = ShortcutCapture.Press(shortcut: Shortcut("delete", []), keyCode: 51, isBare: true)

    private func taking(_ mode: ShortcutCapture.Mode, _ press: ShortcutCapture.Press) -> ShortcutCapture.Result {
        var capture = ShortcutCapture(mode)
        return capture.take(press)
    }

    @Test func changeTakesOnePressAndEscapeLeavesIt() {
        #expect(taking(.single, press(Shortcut("k", [.command, .shift]))) == .finished(Chord(Shortcut("k", [.command, .shift]))))
        #expect(taking(.single, escape) == .cancelled)
        #expect(taking(.single, delete) == .finished(nil), "clear")
        // ⌘⎋ is a shortcut and no way out.
        let modified = press(Shortcut("escape", [.command]), code: 53)
        #expect(taking(.single, modified) == .finished(Chord(Shortcut("escape", [.command]))))
        #expect(taking(.single, press(nil)) == .going, "a key that is none")
    }

    @Test func recordingAChordTakesStepsUntilReturn() {
        var capture = ShortcutCapture(.chord)
        #expect(capture.prompt == "Press keys, Return to save")
        #expect(capture.take(enter) == .going, "nothing to save yet")
        #expect(capture.take(press(Shortcut("k"))) == .going)
        #expect(capture.prompt == "⌘K then…")
        #expect(capture.take(press(Shortcut("s", []), bare: true)) == .going)
        #expect(capture.take(enter) == .finished(Chord([Shortcut("k"), Shortcut("s", [])])))
    }

    @Test func escapeCancelsOnlyBeforeTheFirstStep() {
        var empty = ShortcutCapture(.chord)
        #expect(empty.take(escape) == .cancelled)
        var started = ShortcutCapture(.chord)
        _ = started.take(press(Shortcut("k")))
        #expect(started.take(escape) == .going, "a step after the first")
        #expect(started.take(enter) == .finished(Chord([Shortcut("k"), Shortcut("escape", [])])))
        var clearing = ShortcutCapture(.chord)
        #expect(clearing.take(delete) == .finished(nil), "clear")
        var later = ShortcutCapture(.chord)
        _ = later.take(press(Shortcut("k")))
        #expect(later.take(delete) == .going, "a step too")
    }

    @Test func theListDrawsChordsAndTheRecorder() async throws {
        let hub = Hub()
        defer { hub.shortcuts.resetAll() }
        let id = try #require(hub.shortcuts.actions.first?.id)
        hub.shortcuts.set(Chord([Shortcut("k", [.command, .option]), Shortcut("s", [])]), for: id)
        #expect(hub.shortcuts[id]?.description == "⌥⌘K then S")
        #expect(hub.shortcuts[id]?.keyboard == nil, "a menu cannot show a chord")
        let view = ShortcutList(isEditable: true).environment(AppModel(hub: hub))
        let host = NSHostingView(rootView: view)
        host.frame = NSRect(x: 0, y: 0, width: 520, height: 560)
        host.layoutSubtreeIfNeeded()
        #expect(host.fittingSize.width > 0)
    }
}
