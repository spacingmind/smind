import AppKit
import SmindKit
import SwiftUI

/// The composer's text. AppKit's text view and not a TextField, because the "@" and "/" lists need the caret, and a
/// copied picture or a dropped file must become an attachment.
struct PromptField: NSViewRepresentable {
    let controller: PromptController
    let chat: ChatModel
    let key: ChatModel.DraftKey?
    let text: String
    let placeholder: String
    let submit: @MainActor () -> Void
    var size = Look.size(.body, .content)
    var color = Look.color("foreground", .labelColor)

    static let maxLines: CGFloat = 10

    func makeNSView(context: Context) -> NSScrollView {
        let view = PromptTextView(frame: .zero)
        view.delegate = controller
        view.font = .systemFont(ofSize: size)
        view.textColor = color
        view.insertionPointColor = color
        view.drawsBackground = false
        view.isRichText = false
        view.importsGraphics = false
        view.allowsUndo = true
        // Prompts hold code: a quote must stay the quote that was typed.
        view.isAutomaticQuoteSubstitutionEnabled = false
        view.isAutomaticDashSubstitutionEnabled = false
        view.isAutomaticTextReplacementEnabled = false
        view.textContainerInset = .zero
        view.textContainer?.lineFragmentPadding = 0
        view.textContainer?.widthTracksTextView = true
        view.isVerticallyResizable = true
        view.isHorizontallyResizable = false
        view.maxSize = NSSize(width: CGFloat.greatestFiniteMagnitude, height: CGFloat.greatestFiniteMagnitude)
        view.autoresizingMask = .width
        let scroll = PromptScrollView()
        scroll.drawsBackground = false
        scroll.hasVerticalScroller = true
        scroll.autohidesScrollers = true
        scroll.verticalScrollElasticity = .none
        scroll.documentView = view
        controller.view = view
        controller.focus()
        return scroll
    }

    func updateNSView(_ scroll: NSScrollView, context: Context) {
        controller.chat = chat
        controller.submit = submit
        controller.show(text, for: key)
        // Setting these while an input method composes would end it.
        if let view = controller.view, !view.hasMarkedText() {
            if view.font?.pointSize != size { view.font = .systemFont(ofSize: size) }
            if view.textColor != color { (view.textColor, view.insertionPointColor) = (color, color) }
        }
        controller.view?.placeholder = placeholder
        controller.view?.setAccessibilityLabel("Message")
        controller.view?.setAccessibilityPlaceholderValue(placeholder)
    }

    func sizeThatFits(_ proposal: ProposedViewSize, nsView scroll: NSScrollView, context: Context) -> CGSize? {
        guard let view = scroll.documentView as? PromptTextView else { return nil }
        let width = proposal.width.map { $0.isFinite ? $0 : 400 } ?? 400
        guard width > 0 else { return nil }
        // SwiftUI asks for several widths before it settles on one, and the last one asked need not be it.
        defer { (scroll as? PromptScrollView)?.fit() }
        return CGSize(width: width, height: Self.height(of: view, in: width))
    }

    /// Leaves the view with this width.
    static func height(of view: PromptTextView, in width: CGFloat) -> CGFloat {
        if view.frame.width != width { view.setFrameSize(NSSize(width: width, height: view.frame.height)) }
        guard let layout = view.layoutManager, let container = view.textContainer else { return 0 }
        layout.ensureLayout(for: container)
        let line = layout.defaultLineHeight(for: view.font ?? .preferredFont(forTextStyle: .body))
        return min(max(layout.usedRect(for: container).height, line), line * maxLines).rounded(.up)
    }
}

/// Moves text between the text view and the chat's draft, and decides what the keys do.
@MainActor
final class PromptController: NSObject, NSTextViewDelegate {
    weak var view: PromptTextView? { didSet { view?.controller = self } }
    var chat: ChatModel?
    var submit: @MainActor () -> Void = {}
    /// Told when typing goes here.
    var gotKeys: @MainActor () -> Void = {}
    private var key: ChatModel.DraftKey?
    // Its own, so that undo never brings back another chat's text.
    private let undo = UndoManager()

    /// SwiftUI may still be adding the view to its window.
    func focus() {
        Task { [weak self] in
            guard let view = self?.view else { return }
            // Someone who walks through the sidebar with the arrow keys must be able to go on.
            if view.window?.firstResponder is NSTableView, NSApp.currentEvent?.type == .keyDown { return }
            view.window?.makeFirstResponder(view)
        }
    }

    /// Shows a draft that did not come from typing here.
    func show(_ text: String, for key: ChatModel.DraftKey?) {
        guard let view else { return }
        let isOther = key != self.key
        self.key = key
        guard isOther || view.string != text else { return }
        // An input method may hold letters the draft does not have yet. They are not to be thrown away.
        if !isOther, view.hasMarkedText() { return }
        view.unmarkText()
        view.string = text
        view.setSelectedRange(NSRange(location: text.utf16.count, length: 0))
        undo.removeAllActions()
        view.needsDisplay = true
    }

    func pick(_ row: Completer.Row? = nil) {
        guard let chat else { return }
        Task { [weak self] in
            guard let edit = await chat.complete(row), let view = self?.view else { return }
            let all = NSRange(location: 0, length: view.string.utf16.count)
            if view.string != edit.text, view.shouldChangeText(in: all, replacementString: edit.text) {
                view.replaceCharacters(in: all, with: edit.text)
                view.didChangeText()
            }
            view.setSelectedRange(NSRange(location: edit.caret, length: 0))
            view.scrollRangeToVisible(view.selectedRange())
            view.window?.makeFirstResponder(view)
        }
    }

    private func updateCompleter() {
        guard let view, let chat, view.window?.firstResponder === view else { return }
        let selection = view.selectedRange()
        chat.completer.update(text: view.string, caret: selection.length == 0 ? selection.location : 0)
    }

    // MARK: - NSTextViewDelegate

    func textDidChange(_ notification: Notification) {
        guard let view else { return }
        chat?.setDraft(view.string, for: key)
        updateCompleter()
        view.needsDisplay = true
    }

    func textViewDidChangeSelection(_ notification: Notification) {
        // While text changes, the selection is told first, with a caret that does not fit the draft yet.
        guard let view, chat?.draft(key) == view.string else { return }
        updateCompleter()
    }

    func undoManager(for view: NSTextView) -> UndoManager? { undo }

    func textView(_ view: NSTextView, doCommandBy selector: Selector) -> Bool {
        // An input method that is still composing (Vietnamese Telex, for one) keeps its keys for itself.
        guard let chat, !view.hasMarkedText() else { return false }
        let list = chat.completer
        let hasRows = list.isOpen && !list.rows.isEmpty
        switch selector {
        case #selector(NSResponder.insertNewline(_:)):
            if hasRows {
                pick()
            } else if NSApp.currentEvent?.modifierFlags.contains(.shift) == true {
                view.insertNewlineIgnoringFieldEditor(nil)
            } else {
                submit()
            }
        case #selector(NSResponder.insertTab(_:)):
            if hasRows { pick() } else { view.window?.selectNextKeyView(nil) }
        case #selector(NSResponder.insertBacktab(_:)):
            view.window?.selectPreviousKeyView(nil)
        case #selector(NSResponder.moveUp(_:)) where hasRows: list.move(-1)
        case #selector(NSResponder.moveDown(_:)) where hasRows: list.move(1)
        // Never the system's own word list, which Escape opens in a text view.
        // It closes our list, else it stops the running turn, as in the web app.
        case #selector(NSResponder.cancelOperation(_:)):
            if list.isOpen { list.dismiss() } else if let run = chat.liveRun { Task { await chat.stop(run) } }
        default: return false
        }
        return true
    }
}

/// Keeps its text as wide as itself. Measuring sets other widths, which the text had then kept: it broke early in a wide field.
final class PromptScrollView: NSScrollView {
    override func tile() {
        super.tile()
        fit()
    }

    func fit() {
        guard let documentView, contentView.bounds.width > 0, documentView.frame.width != contentView.bounds.width else { return }
        documentView.setFrameSize(NSSize(width: contentView.bounds.width, height: documentView.frame.height))
    }
}

final class PromptTextView: NSTextView {
    weak var controller: PromptController?
    var placeholder = "" { didSet { if placeholder != oldValue { needsDisplay = true } } }

    override func draw(_ dirtyRect: NSRect) {
        super.draw(dirtyRect)
        guard string.isEmpty else { return }
        placeholder.draw(at: .zero, withAttributes: [
            .font: font ?? .preferredFont(forTextStyle: .body), .foregroundColor: NSColor.placeholderTextColor,
        ])
    }

    override func becomeFirstResponder() -> Bool {
        let has = super.becomeFirstResponder()
        // Later, since SwiftUI may be building views now.
        if has { Task { [weak controller] in controller?.gotKeys() } }
        return has
    }

    override func resignFirstResponder() -> Bool {
        controller?.chat?.completer.dismiss()
        return super.resignFirstResponder()
    }

    override func paste(_ sender: Any?) {
        if controller?.chat?.attach(pasteboard: .general) != true { pasteAsPlainText(sender) }
    }

    /// Without this the menu's Paste, and with it Command-V, is off while the clipboard holds a picture.
    override func validateUserInterfaceItem(_ item: any NSValidatedUserInterfaceItem) -> Bool {
        if item.action == #selector(paste(_:)), controller?.chat?.attachmentLimits != nil,
           NSPasteboard.general.availableType(from: [.fileURL, .png, .tiff, .init("public.jpeg")]) != nil { return true }
        return super.validateUserInterfaceItem(item)
    }

    // A file dropped on the text is an attachment and not its path.

    private func holdsFiles(_ info: any NSDraggingInfo) -> Bool {
        controller?.chat?.attachmentLimits != nil && info.draggingPasteboard.canReadObject(
            forClasses: [NSURL.self], options: [.urlReadingFileURLsOnly: true]
        )
    }

    override func draggingEntered(_ info: any NSDraggingInfo) -> NSDragOperation {
        holdsFiles(info) ? .copy : super.draggingEntered(info)
    }

    override func draggingUpdated(_ info: any NSDraggingInfo) -> NSDragOperation {
        holdsFiles(info) ? .copy : super.draggingUpdated(info)
    }

    override func prepareForDragOperation(_ info: any NSDraggingInfo) -> Bool {
        holdsFiles(info) || super.prepareForDragOperation(info)
    }

    override func performDragOperation(_ info: any NSDraggingInfo) -> Bool {
        if holdsFiles(info) { return controller?.chat?.attach(pasteboard: info.draggingPasteboard) == true }
        return super.performDragOperation(info)
    }

    override func concludeDragOperation(_ info: (any NSDraggingInfo)?) {
        if let info, holdsFiles(info) { return }
        super.concludeDragOperation(info)
    }
}

/// The files or commands that fit the word at the caret. The keys stay with the text field.
struct CompletionList: View {
    let completer: Completer
    let pick: (Completer.Row) -> Void

    var body: some View {
        if completer.isOpen {
            VStack(alignment: .leading, spacing: 0) {
                if completer.rows.isEmpty {
                    Text("Looking for files…").foregroundStyle(.secondary).padding(8)
                } else {
                    ScrollViewReader { scroll in
                        ScrollView {
                            LazyVStack(alignment: .leading, spacing: 1) {
                                ForEach(Array(completer.rows.enumerated()), id: \.element.id) { index, row in
                                    Button { pick(row) } label: { CompletionRow(row: row, isActive: index == completer.active) }
                                        .buttonStyle(.plain)
                                        .id(row.id)
                                }
                            }
                            .padding(4)
                        }
                        .frame(maxHeight: min(CGFloat(completer.rows.count) * 27 + 8, 224))
                        .onChange(of: completer.active) {
                            if completer.rows.indices.contains(completer.active) { scroll.scrollTo(completer.rows[completer.active].id) }
                        }
                        .announces(completer.rows.indices.contains(completer.active) ? completer.rows[completer.active].id : nil)
                    }
                }
                if completer.isRunning {
                    Label("Asking the plugin…", systemImage: "puzzlepiece").foregroundStyle(.secondary).padding(8)
                } else if let error = completer.error {
                    Label(error, systemImage: "exclamationmark.triangle").foregroundStyle(.trouble).padding(8)
                }
            }
            .font(.ui(.callout))
            .background(.background.secondary, in: .rect(cornerRadius: 10))
            .overlay { RoundedRectangle(cornerRadius: 10).strokeBorder(.separator) }
        }
    }
}

private struct CompletionRow: View {
    let row: Completer.Row
    let isActive: Bool

    var body: some View {
        HStack(spacing: 8) {
            switch row {
            case .file(let path):
                let trimmed = path.hasSuffix("/") ? String(path.dropLast()) : path
                let name = (trimmed as NSString).lastPathComponent
                Image(systemName: path.hasSuffix("/") ? "folder" : "doc").accessibilityHidden(true).foregroundStyle(.secondary)
                Text(name).lineLimit(1).layoutPriority(1)
                Text((trimmed as NSString).deletingLastPathComponent)
                    .foregroundStyle(.secondary).lineLimit(1).truncationMode(.head)
            case .command(let command):
                Text("/" + command.label).fontWeight(.medium).lineLimit(1).layoutPriority(1)
                Text(command.description).foregroundStyle(.secondary).lineLimit(1)
                Spacer(minLength: 8)
                Text("from \(command.source)").foregroundStyle(.tertiary).lineLimit(1)
            }
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 8)
        .frame(height: 26)
        .background(isActive ? AnyShapeStyle(.tint.opacity(0.2)) : AnyShapeStyle(.clear), in: .rect(cornerRadius: 6))
        .contentShape(.rect)
        .accessibilityAddTraits(isActive ? .isSelected : [])
    }
}
