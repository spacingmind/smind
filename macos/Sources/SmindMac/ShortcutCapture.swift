import AppKit
import SmindKit

/// What the keys pressed while recording mean, apart from the window they come from. As in the web app, "Change" takes one press and
/// "Record chord…" takes each press as a step until Return ends it.
struct ShortcutCapture: Equatable {
    enum Mode { case single, chord }

    /// A key pressed: what it makes as a shortcut, and what it is.
    struct Press {
        var shortcut: Shortcut?
        var keyCode: UInt16
        var isBare: Bool

        var isEscape: Bool { keyCode == 53 }
        var isReturn: Bool { keyCode == 36 || keyCode == 76 }
        var isDelete: Bool { isBare && (keyCode == 51 || keyCode == 117) }

        init(shortcut: Shortcut?, keyCode: UInt16, isBare: Bool) { (self.shortcut, self.keyCode, self.isBare) = (shortcut, keyCode, isBare) }

        init(_ event: NSEvent) {
            self.init(shortcut: Shortcut(event), keyCode: event.keyCode, isBare: event.modifierFlags.isDisjoint(with: [.command, .control, .option]))
        }
    }

    enum Result: Equatable {
        case going
        case cancelled
        /// Nil takes the keys away.
        case finished(Chord?)
    }

    let mode: Mode
    private(set) var steps: [Shortcut] = []

    init(_ mode: Mode) { self.mode = mode }

    /// What the button says meanwhile.
    var prompt: String {
        switch mode {
        case .single: "Press keys"
        case .chord: steps.isEmpty ? "Press keys, Return to save" : Chord(steps).description + " then…"
        }
    }

    mutating func take(_ event: NSEvent) -> Result { take(Press(event)) }

    mutating func take(_ press: Press) -> Result {
        switch mode {
        case .single:
            if press.isDelete { return .finished(nil) }
            if press.isEscape, press.isBare { return .cancelled }
            return press.shortcut.map { .finished(Chord($0)) } ?? .going
        case .chord:
            // Escape is also a step once there is one before it.
            if press.isEscape, steps.isEmpty { return .cancelled }
            if press.isReturn { return steps.isEmpty ? .going : .finished(Chord(steps)) }
            if press.isDelete, steps.isEmpty { return .finished(nil) }
            if let shortcut = press.shortcut { steps.append(shortcut) }
            return .going
        }
    }
}
