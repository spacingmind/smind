import AppKit
import SmindKit

/// Starts the actions whose keys are more than one press. A menu takes one key only, so this sees the keys before the menus do:
/// the first steps of a chord are taken here, and a one-step binding that shares them waits, as in the web app.
@MainActor
final class ChordDispatcher {
    private var tracker = ChordTracker()
    private var monitor: Any?
    private let hub: Hub

    init(_ hub: Hub) { self.hub = hub }

    func start() {
        guard monitor == nil else { return }
        monitor = NSEvent.addLocalMonitorForEvents(matching: .keyDown) { [weak self] event in
            guard let self else { return event }
            return MainActor.assumeIsolated { self.handle(event) ? nil : event }
        }
    }

    func stop() {
        if let monitor { NSEvent.removeMonitor(monitor) }
        monitor = nil
        tracker.reset()
    }

    /// Whether the key is taken.
    private func handle(_ event: NSEvent) -> Bool {
        // Keys being recorded are the recorder's.
        if hub.shortcuts.isRecording {
            tracker.reset()
            return false
        }
        guard let key = Shortcut(event) else { return false }
        return dispatch(key, isRepeat: event.isARepeat, at: .now)
    }

    func dispatch(_ key: Shortcut, isRepeat: Bool, at now: ContinuousClock.Instant) -> Bool {
        switch tracker.press(key, isRepeat: isRepeat, at: now, in: hub.shortcuts.bound) {
        case .none: return false
        case .pending: return true
        case let .fired(id, steps):
            // A menu starts what has one key.
            guard steps > 1, let app = hub.front else { return false }
            let action = AppAction.named(id)
            guard action.isEnabled(app) else { return false }
            action.run(app)
            return true
        }
    }
}
