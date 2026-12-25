import AppKit
import SmindKit
import SwiftUI

/// A window for one task, without the sidebar. AppKit's, because the hub has to know each one, and closes it when its
/// task goes.
@MainActor
final class TaskWindowController: NSWindowController, NSWindowDelegate {
    let app: AppModel
    /// Tells its place on the screen from the others'.
    let slot: Int

    init(_ app: AppModel, slot: Int) {
        (self.app, self.slot) = (app, slot)
        let content = NSHostingController(rootView: TaskWindowView().environment(app))
        // The title is set below. Through the scene it was "Untitled" in this window, which has no navigation stack.
        content.sceneBridgingOptions = [.toolbars]
        let window = NSWindow(contentViewController: content)
        window.styleMask = [.titled, .closable, .miniaturizable, .resizable, .fullSizeContentView]
        window.toolbarStyle = .unified
        window.isReleasedWhenClosed = false
        window.tabbingMode = .disallowed
        window.setContentSize(NSSize(width: 1100, height: 740))
        super.init(window: window)
        window.delegate = self
        let name = "task-window-\(slot)"
        if !window.setFrameUsingName(name) {
            window.center()
            // Not all on one spot.
            window.setFrameOrigin(NSPoint(x: window.frame.origin.x + CGFloat(slot * 26), y: window.frame.origin.y - CGFloat(slot * 26)))
        }
        window.setFrameAutosaveName(name)
        followTitle()
    }

    /// Names the window after its task, and again when the task is renamed or moves to another branch.
    private func followTitle() {
        withObservationTracking {
            window?.title = app.windowTitle
            window?.subtitle = app.selectedTask?.branch ?? ""
        } onChange: { [weak self] in
            Task { @MainActor in self?.followTitle() }
        }
    }

    @available(*, unavailable)
    required init?(coder: NSCoder) { fatalError("not from a nib") }

    func windowWillClose(_ notification: Notification) { app.hub.closed(self) }
}

private struct TaskWindowView: View {
    var body: some View {
        WorkArea()
            .frame(minWidth: 560, minHeight: 400)
            .modifier(WindowParts())
            .modifier(Dressed())
    }
}
