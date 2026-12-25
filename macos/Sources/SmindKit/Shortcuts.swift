import Foundation
import Observation

/// A key with its modifiers, as "cmd+shift+k".
public struct Shortcut: Hashable, Sendable, Codable, CustomStringConvertible {
    public enum Modifier: String, CaseIterable, Sendable {
        // In the order the system draws them.
        case control = "ctrl", option = "opt", shift, command = "cmd"

        var symbol: String {
            switch self {
            case .control: "⌃"
            case .option: "⌥"
            case .shift: "⇧"
            case .command: "⌘"
            }
        }
    }

    /// One lower-case character, or a name from `named`.
    public var key: String
    public var modifiers: Set<Modifier>

    static let named: [String: String] = [
        "left": "←", "right": "→", "up": "↑", "down": "↓", "return": "↩", "escape": "⎋", "tab": "⇥", "space": "Space", "delete": "⌫",
    ]

    public init(_ key: String, _ modifiers: Set<Modifier> = [.command]) {
        self.key = key.lowercased()
        self.modifiers = modifiers
    }

    public init?(text: String) {
        // The key itself may be a plus.
        var parts = text.lowercased().split(separator: "+", omittingEmptySubsequences: false).map(String.init)
        if text.hasSuffix("+") { parts = Array(parts.dropLast(2)) + ["+"] }
        guard let key = parts.popLast(), key.count == 1 || Self.named[key] != nil else { return nil }
        let modifiers = parts.map(Modifier.init(rawValue:))
        guard !modifiers.contains(nil) else { return nil }
        self.init(key, Set(modifiers.compactMap { $0 }))
    }

    public var text: String { (Modifier.allCases.filter(modifiers.contains).map(\.rawValue) + [key]).joined(separator: "+") }

    /// As menus draw it.
    public var description: String {
        Modifier.allCases.filter(modifiers.contains).map(\.symbol).joined() + (Self.named[key] ?? key.uppercased())
    }

    public init(from decoder: any Decoder) throws {
        let box = try decoder.singleValueContainer()
        guard let found = Shortcut(text: try box.decode(String.self)) else {
            throw DecodingError.dataCorruptedError(in: box, debugDescription: "not a shortcut")
        }
        self = found
    }

    public func encode(to encoder: any Encoder) throws {
        var box = encoder.singleValueContainer()
        try box.encode(text)
    }

    /// Why this cannot start an action, if it cannot.
    public var problem: String? {
        if modifiers.isDisjoint(with: [.command, .control]), key != "escape" { return "Add ⌘ or ⌃. Other keys are for typing." }
        if modifiers == [.command], ["q", "h", "m", "c", "v", "x", "a", "z", ","].contains(key) || self == Shortcut("z", [.command, .shift]) {
            return "\(self) belongs to the system or to editing."
        }
        if modifiers.contains(.command), ["space", "tab"].contains(key) { return "\(self) belongs to the system." }
        return nil
    }
}

/// One or more key presses in a row, as "cmd+k s": the spelling of the web app's chords, which any number of steps may make.
public struct Chord: Hashable, Sendable, Codable, CustomStringConvertible {
    public var steps: [Shortcut]

    public init(_ steps: [Shortcut]) {
        precondition(!steps.isEmpty, "a chord has a step")
        self.steps = steps
    }

    public init(_ step: Shortcut) { self.init([step]) }

    public init?(text: String) {
        let parts = text.split(separator: " ", omittingEmptySubsequences: false).map { Shortcut(text: String($0)) }
        guard !parts.isEmpty, !parts.contains(nil) else { return nil }
        self.init(parts.compactMap { $0 })
    }

    public var text: String { steps.map(\.text).joined(separator: " ") }
    public var isSingle: Bool { steps.count == 1 }

    /// As the web app draws it: "⌘K then S".
    public var description: String { steps.map(\.description).joined(separator: " then ") }

    public init(from decoder: any Decoder) throws {
        let box = try decoder.singleValueContainer()
        guard let found = Chord(text: try box.decode(String.self)) else {
            throw DecodingError.dataCorruptedError(in: box, debugDescription: "not a shortcut")
        }
        self = found
    }

    public func encode(to encoder: any Encoder) throws {
        var box = encoder.singleValueContainer()
        try box.encode(text)
    }

    /// Why this cannot start an action, if it cannot. Only the first step must stay clear of typing: what comes after it is not typed.
    public var problem: String? { steps[0].problem }
}

/// Which keys start which action: the app's choice, unless the user made another.
@MainActor
@Observable
public final class ShortcutTable {
    public struct Action: Identifiable, Equatable, Sendable {
        public var id: String
        public var title: String
        public var section: String
        public var standard: Chord?

        public init(id: String, title: String, section: String, standard: Chord?) {
            (self.id, self.title, self.section, self.standard) = (id, title, section, standard)
        }
    }

    public let actions: [Action]
    /// Keys of menu items that stay as they are, with the items' names.
    public let fixed: [Shortcut: String]
    /// Nil inside for an action whose keys the user took away.
    private var chosen: [String: Chord?]
    @ObservationIgnored private let write: (Data) -> Void

    public init(_ actions: [Action], fixed: [Shortcut: String] = [:], read: () -> Data? = { nil }, write: @escaping (Data) -> Void = { _ in }) {
        self.actions = actions
        self.fixed = fixed
        self.write = write
        let saved = read().flatMap { try? JSONDecoder().decode([String: String].self, from: $0) } ?? [:]
        // An unreadable entry falls back to the standard.
        chosen = saved.reduce(into: [:]) { result, entry in
            if entry.value.isEmpty { result[entry.key] = .some(nil) } else if let chord = Chord(text: entry.value) { result[entry.key] = chord }
        }
    }

    public subscript(_ id: String) -> Chord? {
        if let mine = chosen[id] { return mine }
        return actions.first { $0.id == id }?.standard
    }

    public func isChanged(_ id: String) -> Bool { chosen[id] != nil }
    public var hasChanges: Bool { !chosen.isEmpty }

    /// Other actions that these keys start.
    /// Only the same keys in full count, as in the web app: a chord that begins as another one ends does not take it away, it comes first.
    public func others(with chord: Chord, than id: String) -> [Action] { actions.filter { $0.id != id && self[$0.id] == chord } }

    /// Why no action may have these keys, if so.
    public func problem(_ chord: Chord) -> String? {
        chord.problem ?? fixed[chord.steps[0]].map { "\(chord.steps[0]) is “\($0)”, which stays as it is." }
    }

    /// What the keyboard may start: every action that has keys.
    public var bound: [ChordTracker.Binding] { actions.compactMap { action in self[action.id].map { .init(id: action.id, chord: $0) } } }

    /// Whether keys are being recorded, when none may start anything.
    @ObservationIgnored public var isRecording = false

    /// Takes the keys away from any other action. Nil leaves the action without any.
    public func set(_ chord: Chord?, for id: String) {
        if let chord { for other in others(with: chord, than: id) { chosen[other.id] = .some(nil) } }
        chosen[id] = .some(chord)
        if chord == actions.first(where: { $0.id == id })?.standard { chosen[id] = nil }
        save()
    }

    /// Back to the standard, which another action may have taken meanwhile.
    public func reset(_ id: String) { set(actions.first { $0.id == id }?.standard, for: id) }

    public func resetAll() {
        chosen = [:]
        save()
    }

    private func save() {
        if let data = try? JSONEncoder().encode(chosen.mapValues { $0?.text ?? "" }) { write(data) }
    }
}

/// Follows the keys pressed against the chords, as the web app does: the first steps of a chord are taken, the last starts the action,
/// a wrong key or a pause of `timeout` lets go. A chord whose first step is also a one-step binding comes first.
public struct ChordTracker: Sendable {
    /// How long a chord waits for its next step: `CHORD_TIMEOUT_MS` of the web app, in web/packages/ui/src/keyboard/shortcuts.ts.
    public static let timeout = Duration.milliseconds(1500)

    public struct Binding: Equatable, Sendable {
        public var id: String
        public var chord: Chord
        public init(id: String, chord: Chord) { (self.id, self.chord) = (id, chord) }
    }

    public enum Outcome: Equatable, Sendable {
        /// Not part of any chord.
        case none
        /// Taken as a step that is not the last: nothing else may see the key.
        case pending
        /// A key that did not go on with the chord that waited: the chord is let go of, and the key is taken with it, so that
        /// nothing else starts from it.
        case cancelled
        /// The last step of this action's chord, or its only one.
        case fired(id: String, steps: Int)
    }

    private var candidates: [String] = []
    private var step = 0
    private var lastStep = ContinuousClock.Instant.now

    public init() {}

    public var isPending: Bool { step > 0 }

    public mutating func reset() { (candidates, step) = ([], 0) }

    /// `now` is the clock's, passed in to be set by a test.
    public mutating func press(_ key: Shortcut, isRepeat: Bool = false, at now: ContinuousClock.Instant, in bindings: [Binding]) -> Outcome {
        if step > 0, now - lastStep >= Self.timeout { reset() }
        // A key held down is the step that was just taken, not another one. Holding it does not keep the chord waiting past its pause.
        if isRepeat { return step > 0 ? .pending : .none }
        if step == 0 { return begin(key, now, bindings) }
        var next: [String] = []
        for id in candidates {
            guard let chord = bindings.first(where: { $0.id == id })?.chord, chord.steps.indices.contains(step), chord.steps[step] == key else { continue }
            if step + 1 == chord.steps.count {
                reset()
                return .fired(id: id, steps: chord.steps.count)
            }
            next.append(id)
        }
        // A wrong key lets go, and is not the start of another chord.
        guard !next.isEmpty else {
            reset()
            return .cancelled
        }
        (candidates, step, lastStep) = (next, step + 1, now)
        return .pending
    }

    private mutating func begin(_ key: Shortcut, _ now: ContinuousClock.Instant, _ bindings: [Binding]) -> Outcome {
        var longer: [String] = []
        var single: Binding?
        for binding in bindings where binding.chord.steps[0] == key {
            if binding.chord.steps.count > 1 { longer.append(binding.id) } else if single == nil { single = binding }
        }
        if !longer.isEmpty {
            (candidates, step, lastStep) = (longer, 1, now)
            return .pending
        }
        return single.map { .fired(id: $0.id, steps: 1) } ?? .none
    }
}

/// Finds what the user means by a few letters in order, as the web app's palette does.
public enum Matching {
    static func fold(_ text: String) -> [Character] {
        // "đ" is a letter of its own and not a "d" with a mark.
        Array(text.folding(options: [.caseInsensitive, .diacriticInsensitive], locale: nil).replacingOccurrences(of: "đ", with: "d"))
    }

    /// Nil when the letters are not all there. More for letters side by side and at the start of words.
    public static func score(_ text: String, _ query: String) -> Double? { score(fold(text), fold(query)) }

    static func score(_ text: [Character], _ query: [Character]) -> Double? {
        var (total, from) = (0.0, 0)
        for letter in query {
            guard let at = text[from...].firstIndex(of: letter) else { return nil }
            if at == from, from > 0 { total += 8 } else if at == 0 || " -_/.:".contains(text[at - 1]) { total += 5 } else { total += 1 }
            from = at + 1
        }
        return total - Double(text.count) * 0.01
    }

    /// The best first. Everything, in its own order, for an empty query.
    public static func filter<Item>(_ items: [Item], _ query: String, limit: Int = .max, _ texts: (Item) -> [(String, Double)]) -> [Item] {
        let query = fold(query.trimmingCharacters(in: .whitespacesAndNewlines))
        guard !query.isEmpty else { return Array(items.prefix(limit)) }
        let scored = items.enumerated().compactMap { index, item -> (Int, Double)? in
            texts(item).compactMap { text, weight in score(fold(text), query).map { $0 * weight } }.max().map { (index, $0) }
        }
        return scored.sorted { ($0.1, -$0.0) > ($1.1, -$1.0) }.prefix(limit).map { items[$0.0] }
    }
}

/// Where the user has been, to go back and forward.
public struct Visits<Place: Equatable & Sendable>: Sendable {
    static var most: Int { 50 }
    private var places: [Place] = []
    private var index = -1

    public init() {}

    public mutating func visit(_ place: Place) {
        guard places.indices.contains(index) ? places[index] != place : true else { return }
        places = Array(places.prefix(index + 1).suffix(Self.most - 1)) + [place]
        index = places.count - 1
    }

    private func next(_ step: Int, _ exists: (Place) -> Bool) -> Int? {
        var at = index + step
        while places.indices.contains(at) {
            if exists(places[at]), places[at] != places[index] { return at }
            at += step
        }
        return nil
    }

    /// Skips places that are gone.
    public func canGo(_ step: Int, exists: (Place) -> Bool) -> Bool { next(step, exists) != nil }

    public mutating func go(_ step: Int, exists: (Place) -> Bool) -> Place? {
        guard let at = next(step, exists) else { return nil }
        index = at
        return places[at]
    }
}
