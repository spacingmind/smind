import Foundation

/// How the chat window lays out the turns of a chat.
///
/// A lazy list only knows the height of what it has drawn. A turn that grows while it streams, or that is far taller
/// than the others, leaves the end of the list on an estimate, and the window then shows an empty area there until the
/// user scrolls. So the newest turns are always laid out in full, whatever their height, and only the older ones, which
/// no longer change, are left to the lazy list.
public enum ChatLayout {
    /// How many of the newest turns are laid out in full.
    public static let eagerTurns = 3

    /// The index of the first turn that is laid out in full, among `count` turns. The last turn is always one of them.
    public static func firstEager(of count: Int) -> Int { max(0, count - eagerTurns) }
}

/// What a window says of what it shows.
public enum WindowTitle {
    /// The task's name, else the page of the main window, else the app's. A task window is never without a name.
    public static func text(task: String?, page: String?) -> String {
        for candidate in [task, page] {
            if let text = candidate?.trimmingCharacters(in: .whitespacesAndNewlines), !text.isEmpty { return text }
        }
        return "sMind"
    }
}

/// How small the main window may get.
public enum WindowLimits {
    public static let width = 760.0
    /// The whole window, title bar and toolbar included.
    public static let height = 480.0
    /// What the title bar and the unified toolbar take of the window: SwiftUI's minimum applies to what is below them.
    public static let chromeHeight = 52.0

    /// What the window's content asks for, so that the window itself comes down to `height`.
    public static var contentHeight: Double { height - chromeHeight }
}
