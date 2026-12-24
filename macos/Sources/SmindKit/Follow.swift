import Observation

/// Runs `then` with what `read` gives, now and whenever it changes, for as long as the app runs.
@MainActor
public func follow<Value: Equatable>(_ read: @escaping @MainActor () -> Value, then: @escaping @MainActor (Value) -> Void) {
    Follower(read: read, then: then).look()
}

@MainActor
private final class Follower<Value: Equatable> {
    private let read: @MainActor () -> Value
    private let then: @MainActor (Value) -> Void
    private var last: Value?

    init(read: @escaping @MainActor () -> Value, then: @escaping @MainActor (Value) -> Void) { (self.read, self.then) = (read, then) }

    func look() {
        // The change is announced before it is made, so it is read a moment later.
        let value = withObservationTracking(read) { Task { @MainActor in self.look() } }
        guard value != last else { return }
        last = value
        then(value)
    }
}
