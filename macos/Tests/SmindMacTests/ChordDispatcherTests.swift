import AppKit
import Testing
@testable import SmindKit
@testable import SmindMac

/// Keys as events, through the recorder and the dispatcher that see them in the app.
@MainActor
@Suite(.serialized)
struct ChordDispatcherTests {
    // Key codes of a US keyboard: what Shortcut(event) reads the letters from.
    private static let codes: [String: UInt16] = ["k": 40, "s": 1, "j": 38, "x": 7]

    private func key(_ letter: String, _ flags: NSEvent.ModifierFlags = [.command], isRepeat: Bool = false) -> NSEvent {
        NSEvent.keyEvent(
            with: .keyDown, location: .zero, modifierFlags: flags, timestamp: 0, windowNumber: 0, context: nil,
            characters: letter, charactersIgnoringModifiers: letter, isARepeat: isRepeat, keyCode: Self.codes[letter] ?? 0
        )!
    }

    private func returnKey() -> NSEvent {
        NSEvent.keyEvent(
            with: .keyDown, location: .zero, modifierFlags: [], timestamp: 0, windowNumber: 0, context: nil,
            characters: "\r", charactersIgnoringModifiers: "\r", isARepeat: false, keyCode: 36
        )!
    }

    /// A hub with ⌘K S on one action and ⌘J on another, and what the dispatcher started.
    private func setUp() -> (hub: Hub, dispatcher: ChordDispatcher, started: Started) {
        let hub = Hub()
        hub.shortcuts.resetAll()
        let started = Started()
        hub.shortcuts.set(Chord([Shortcut("k"), Shortcut("s", [])]), for: "panel.files")
        hub.shortcuts.set(Chord(Shortcut("j")), for: "panel.changes")
        return (hub, ChordDispatcher(hub) { started.ids.append($0); return true }, started)
    }

    final class Started { var ids: [String] = [] }

    private func take(_ dispatcher: ChordDispatcher, _ event: NSEvent) -> Bool { dispatcher.handle(Shortcut(event), isRepeat: event.isARepeat) }

    @Test func aWrongSecondKeyIsTakenAndNoMenuStartsFromIt() {
        let (hub, dispatcher, started) = setUp()
        defer { hub.shortcuts.resetAll() }
        #expect(take(dispatcher, key("k")), "the first step is taken")
        // ⌘J is a shortcut of its own, one step: after ⌘K it only ends the chord. Returned to AppKit, a menu would start it.
        #expect(take(dispatcher, key("j")), "the key that does not go on with the chord is taken")
        #expect(started.ids.isEmpty)
        // Let go of: the keys alone are the menus' again.
        #expect(!take(dispatcher, key("j")), "⌘J by itself is a menu's")
        #expect(started.ids.isEmpty)
    }

    @Test func aRecordedChordIsTakenThenStartsTheAction() {
        let (hub, dispatcher, started) = setUp()
        defer { hub.shortcuts.resetAll() }
        // What the recorder makes of the keys: ⌘K, S, Return.
        var capture = ShortcutCapture(.chord)
        #expect(capture.take(key("k")) == .going)
        #expect(capture.take(key("s", [])) == .going)
        guard case let .finished(recorded?) = capture.take(returnKey()) else {
            Issue.record("Return did not save the chord")
            return
        }
        #expect(recorded == Chord([Shortcut("k"), Shortcut("s", [])]))
        hub.shortcuts.set(recorded, for: "panel.changes")
        #expect(hub.shortcuts["panel.files"] == nil, "the keys moved to the other action")

        // And what the keyboard makes of them.
        #expect(take(dispatcher, key("k")) && started.ids.isEmpty, "the first step starts nothing")
        #expect(take(dispatcher, key("s", [])))
        #expect(started.ids == ["panel.changes"])
        // The chord is done: the same second key alone starts nothing and is nobody's.
        #expect(!take(dispatcher, key("s", [])))
        #expect(started.ids == ["panel.changes"])
    }

    @Test func keysBeingRecordedAreNotDispatched() {
        let (hub, dispatcher, started) = setUp()
        defer { hub.shortcuts.resetAll() }
        hub.shortcuts.isRecording = true
        #expect(!take(dispatcher, key("k")))
        hub.shortcuts.isRecording = false
        #expect(take(dispatcher, key("k")), "the chord was not begun while recording")
        hub.shortcuts.isRecording = true
        #expect(!take(dispatcher, key("s", [])), "recording lets go of a chord that waits")
        hub.shortcuts.isRecording = false
        #expect(started.ids.isEmpty)
    }

    @Test func aHeldKeyIsTheStepJustTaken() {
        let (hub, dispatcher, started) = setUp()
        defer { hub.shortcuts.resetAll() }
        #expect(take(dispatcher, key("k")))
        #expect(take(dispatcher, key("k", isRepeat: true)), "repeating ⌘K does not end the chord, nor reach a menu")
        #expect(take(dispatcher, key("s", [])))
        #expect(started.ids == ["panel.files"])
    }
}
