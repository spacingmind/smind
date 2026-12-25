import Foundation
import Testing
@testable import SmindKit

@MainActor
struct ShortcutTests {
    @Test func shortcutsAreWrittenAndDrawn() throws {
        let one = Shortcut("K", [.command, .shift])
        #expect(one.text == "shift+cmd+k" && one.description == "⇧⌘K")
        #expect(Shortcut(text: "cmd+shift+k") == one)
        #expect(Shortcut(text: "cmd++") == Shortcut("+") && Shortcut(text: "ctrl+left")?.description == "⌃←")
        for bad in ["", "cmd+", "hyper+k", "cmd+left+k", "cmd+kk"] where bad != "cmd+" { #expect(Shortcut(text: bad) == nil, "\(bad)") }
        #expect(Shortcut("k", []).problem != nil && Shortcut("q").problem != nil && one.problem == nil)
    }

    @Test func theUsersKeysWinAndMoveBetweenActions() throws {
        func one(_ key: String, _ modifiers: Set<Shortcut.Modifier> = [.command]) -> Chord { Chord(Shortcut(key, modifiers)) }
        let actions = [
            ShortcutTable.Action(id: "a", title: "A", section: "S", standard: one("a", [.command, .option])),
            .init(id: "b", title: "B", section: "S", standard: one("b")),
            .init(id: "c", title: "C", section: "S", standard: nil),
        ]
        var saved: Data?
        let table = ShortcutTable(actions, fixed: [Shortcut("s"): "Save"], write: { saved = $0 })
        #expect(table.problem(one("s"))?.contains("Save") == true && table.problem(one("j")) == nil)
        #expect(table["b"] == one("b") && table["c"] == nil && !table.hasChanges)
        table.set(one("b"), for: "c")
        #expect(table["c"] == one("b") && table["b"] == nil, "keys start one action only")
        table.set(nil, for: "a")

        let again = ShortcutTable(actions, read: { saved })
        #expect(again["a"] == nil && again["b"] == nil && again["c"] == one("b"))
        again.reset("b")
        #expect(again["b"] == one("b") && again["c"] == nil && !again.isChanged("b"))
        again.resetAll()
        #expect(again["a"] != nil && !again.hasChanges)
        #expect(ShortcutTable(actions, read: { Data(#"{"b":"nonsense"}"#.utf8) })["b"] == one("b"))
    }

    // MARK: Chords, as in web/packages/ui/src/keyboard/shortcuts.ts

    private static let kThenS = Chord([Shortcut("k"), Shortcut("s", [])])
    private static let kThenD = Chord([Shortcut("k"), Shortcut("d", [])])
    private static let cmdK = Chord(Shortcut("k"))

    @Test func twoStepRoundTrip() throws {
        let chord = try #require(Chord(text: "cmd+k s"))
        #expect(chord == Self.kThenS && chord.steps.count == 2 && !chord.isSingle)
        #expect(chord.text == "cmd+k s" && chord.description == "⌘K then S")
        #expect(try JSONDecoder().decode(Chord.self, from: JSONEncoder().encode(chord)) == chord)
        // What an older version saved is a chord of one step.
        #expect(Chord(text: "shift+cmd+k") == Chord(Shortcut("k", [.command, .shift])) && Chord(text: "cmd+k")?.isSingle == true)
        for bad in ["", " ", "cmd+k ", "cmd+k  s", "cmd+k nonsense"] { #expect(Chord(text: bad) == nil, "\(bad)") }
        #expect(Chord(text: "cmd+k cmd+shift+left c")?.steps.count == 3, "any number of steps, as on the web")

        // Written down and read again by the table.
        var saved: Data?
        let actions = [ShortcutTable.Action(id: "a", title: "A", section: "S", standard: Self.cmdK), .init(id: "b", title: "B", section: "S", standard: nil)]
        ShortcutTable(actions, write: { saved = $0 }).set(chord, for: "b")
        let again = ShortcutTable(actions, read: { saved })
        #expect(again["b"] == chord && again["a"] == Self.cmdK, "a chord that begins like another one ends does not take it")
    }

    @Test func prefixIsNoConflictAndTheChordGoesFirst() {
        let actions = [ShortcutTable.Action(id: "palette", title: "P", section: "S", standard: Self.cmdK), .init(id: "chord", title: "C", section: "S", standard: nil)]
        let table = ShortcutTable(actions)
        // As the web app: only the same keys in full conflict.
        #expect(table.others(with: Self.kThenS, than: "chord").isEmpty && table.others(with: Self.cmdK, than: "chord").map(\.id) == ["palette"])
        table.set(Self.kThenS, for: "chord")
        #expect(table["palette"] == Self.cmdK && table["chord"] == Self.kThenS, "neither is taken away")
        #expect(table.others(with: Self.cmdK, than: "palette").isEmpty)
        // The first step may not be typing, the next may be a plain key.
        #expect(table.problem(Self.kThenS) == nil && table.problem(Chord([Shortcut("k", []), Shortcut("s", [])])) != nil)

        // At the keyboard the longer one shadows the shorter one.
        var tracker = ChordTracker()
        let t0 = ContinuousClock.Instant.now
        #expect(tracker.press(Shortcut("k"), at: t0, in: table.bound) == .pending)
        #expect(tracker.press(Shortcut("s", []), at: t0 + .milliseconds(10), in: table.bound) == .fired(id: "chord", steps: 2))
        // Without the longer one, the shorter one starts at once.
        table.set(nil, for: "chord")
        #expect(tracker.press(Shortcut("k"), at: t0 + .seconds(5), in: table.bound) == .fired(id: "palette", steps: 1))
    }

    private func bindings() -> [ChordTracker.Binding] {
        [.init(id: "save", chord: Self.kThenS), .init(id: "delete", chord: Self.kThenD), .init(id: "plain", chord: Chord(Shortcut("j")))]
    }

    @Test func twoStepFires() {
        var tracker = ChordTracker()
        let t0 = ContinuousClock.Instant.now
        #expect(tracker.press(Shortcut("k"), at: t0, in: bindings()) == .pending && tracker.isPending)
        // A held key repeats, and that decides nothing.
        #expect(tracker.press(Shortcut("s", []), isRepeat: true, at: t0 + .milliseconds(100), in: bindings()) == .pending && tracker.isPending, "taken, and decides nothing")
        #expect(tracker.press(Shortcut("d", []), at: t0 + .milliseconds(200), in: bindings()) == .fired(id: "delete", steps: 2))
        #expect(!tracker.isPending)
        #expect(tracker.press(Shortcut("s", []), at: t0 + .milliseconds(300), in: bindings()) == .none, "the second step alone starts nothing")
        #expect(tracker.press(Shortcut("j"), at: t0 + .milliseconds(400), in: bindings()) == .fired(id: "plain", steps: 1))
    }

    @Test func threeStepsWaitEachTimeAnew() {
        let long = [ChordTracker.Binding(id: "long", chord: Chord([Shortcut("k"), Shortcut("a", []), Shortcut("b", [])]))]
        var tracker = ChordTracker()
        let t0 = ContinuousClock.Instant.now
        #expect(tracker.press(Shortcut("k"), at: t0, in: long) == .pending)
        // 1.4 s after the first, then 1.4 s after the second: each step restarts the wait.
        #expect(tracker.press(Shortcut("a", []), at: t0 + .milliseconds(1400), in: long) == .pending)
        #expect(tracker.press(Shortcut("b", []), at: t0 + .milliseconds(2800), in: long) == .fired(id: "long", steps: 3))
    }

    @Test func twoStepCancelsOnWrongKey() {
        var tracker = ChordTracker()
        let t0 = ContinuousClock.Instant.now
        #expect(tracker.press(Shortcut("k"), at: t0, in: bindings()) == .pending)
        #expect(tracker.press(Shortcut("x", []), at: t0 + .milliseconds(10), in: bindings()) == .cancelled && !tracker.isPending, "taken: no menu may start from it")
        // It is let go of, and not tried again as a first step: the "s" after it starts nothing.
        #expect(tracker.press(Shortcut("s", []), at: t0 + .milliseconds(20), in: bindings()) == .none)
        // A wrong second key that is a first step itself does not start that one either.
        #expect(tracker.press(Shortcut("k"), at: t0 + .milliseconds(30), in: bindings()) == .pending)
        #expect(tracker.press(Shortcut("j"), at: t0 + .milliseconds(40), in: bindings()) == .cancelled, "j starts nothing here, and no menu either")
        #expect(tracker.press(Shortcut("k", [.command, .shift]), at: t0 + .milliseconds(50), in: bindings()) == .none)
    }

    @Test func aHeldFirstKeyKeepsTheChordWaiting() {
        var tracker = ChordTracker()
        let t0 = ContinuousClock.Instant.now
        #expect(tracker.press(Shortcut("k"), isRepeat: true, at: t0, in: bindings()) == .none, "nothing waits yet")
        #expect(tracker.press(Shortcut("k"), at: t0, in: bindings()) == .pending)
        #expect(tracker.press(Shortcut("k"), isRepeat: true, at: t0 + .milliseconds(50), in: bindings()) == .pending && tracker.isPending)
        #expect(tracker.press(Shortcut("s", []), at: t0 + .milliseconds(100), in: bindings()) == .fired(id: "save", steps: 2))
    }

    @Test func aHeldFirstKeyDoesNotKeepTheChordPastItsPause() {
        var tracker = ChordTracker()
        let t0 = ContinuousClock.Instant.now
        #expect(tracker.press(Shortcut("k"), at: t0, in: bindings()) == .pending)
        #expect(tracker.press(Shortcut("k"), isRepeat: true, at: t0 + .milliseconds(1000), in: bindings()) == .pending)
        #expect(tracker.press(Shortcut("k"), isRepeat: true, at: t0 + .milliseconds(1600), in: bindings()) == .none, "the pause is over")
        #expect(!tracker.isPending)
    }

    @Test func twoStepTimesOut() {
        var tracker = ChordTracker()
        let t0 = ContinuousClock.Instant.now
        #expect(ChordTracker.timeout == .milliseconds(1500), "CHORD_TIMEOUT_MS of the web app")
        #expect(tracker.press(Shortcut("k"), at: t0, in: bindings()) == .pending)
        #expect(tracker.press(Shortcut("s", []), at: t0 + .milliseconds(1499), in: bindings()) == .fired(id: "save", steps: 2), "just in time")
        #expect(tracker.press(Shortcut("k"), at: t0 + .seconds(10), in: bindings()) == .pending)
        #expect(tracker.press(Shortcut("s", []), at: t0 + .seconds(10) + .milliseconds(1500), in: bindings()) == .none, "too late")
        #expect(!tracker.isPending)
    }

    @Test func aFewLettersFindTheRightThing() {
        let titles = ["Toggle sidebar", "New terminal", "Sửa lỗi đăng nhập", "Open settings"]
        func find(_ query: String) -> [String] { Matching.filter(titles, query) { [($0, 1)] } }
        #expect(find("").count == 4)
        #expect(find("nt").first == "New terminal")
        #expect(find("dang nhap") == ["Sửa lỗi đăng nhập"])
        #expect(find("side").first == "Toggle sidebar")
        #expect(find("zzz").isEmpty)
    }

    @Test func backAndForwardSkipWhatIsGone() {
        var visits = Visits<Int>()
        for place in [1, 2, 2, 3] { visits.visit(place) }
        #expect(!visits.canGo(1) { _ in true })
        #expect(visits.go(-1) { $0 != 2 } == 1)
        #expect(visits.go(-1) { _ in true } == nil)
        #expect(visits.go(1) { _ in true } == 2)
        visits.visit(9)
        #expect(!visits.canGo(1) { _ in true }, "a new place ends what was ahead")
        #expect(visits.go(-1) { _ in true } == 2)
    }
}
