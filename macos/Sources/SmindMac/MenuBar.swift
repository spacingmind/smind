import AppKit
import SmindKit
import SwiftUI

/// The item in the menu bar: how many turns wait for the user, and the way to each.
struct MenuBarItems: View {
    static let isShownKey = "showsMenuBarItem"
    private static let most = 8

    let hub: Hub

    var body: some View {
        let waiting = hub.sidebar.waiting
        Text(Self.summary(waiting.count))
        // The newest first.
        ForEach(waiting.suffix(Self.most).reversed()) { run in
            Button("\(hub.sidebar.task(run.taskID)?.title ?? "A task")\(run.isQuestion ? " has a question" : " needs your approval")") {
                hub.open(task: run.taskID, chat: run.chatID)
            }
        }
        if waiting.count > Self.most { Text("and \(waiting.count - Self.most) more") }
        Divider()
        Button("Open sMind Native") { hub.bringForward() }
        Button("New Task…") {
            hub.bringForward()
            hub.main?.newTask()
        }
        .disabled(hub.sidebar.sections.isEmpty)
        Divider()
        Button("Quit sMind Native") { NSApp.terminate(nil) }
    }

    static func summary(_ count: Int) -> String {
        count == 0 ? "Nothing waiting for you" : "\(count) waiting for you"
    }
}

struct MenuBarLabel: View {
    let hub: Hub

    var body: some View {
        let count = hub.sidebar.waiting.count
        HStack(spacing: 3) {
            Image(systemName: count > 0 ? "bubble.left.and.exclamationmark.bubble.right.fill" : "bubble.left.and.text.bubble.right")
            if count > 0 { Text("\(count)") }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("sMind: \(MenuBarItems.summary(count))")
    }
}

/// Closing the main window only puts it away: the app goes on telling what wants the user, and quits with ⌘Q.
/// Everything else a window asks is still answered by its own delegate.
final class HidingWindowDelegate: NSObject, NSWindowDelegate {
    // Only used on the main thread, by a method that says so to nobody.
    nonisolated(unsafe) private weak var original: (any NSWindowDelegate)?

    @MainActor static func adopt(_ window: NSWindow) -> HidingWindowDelegate? {
        guard !(window.delegate is HidingWindowDelegate) else { return nil }
        let new = HidingWindowDelegate()
        new.original = window.delegate
        window.delegate = new
        return new
    }

    func windowShouldClose(_ window: NSWindow) -> Bool {
        window.orderOut(nil)
        return false
    }

    nonisolated override func responds(to selector: Selector!) -> Bool { super.responds(to: selector) || original?.responds(to: selector) == true }
    nonisolated override func forwardingTarget(for selector: Selector!) -> Any? { original }
}
