import PDFKit
import SmindKit
import SwiftUI
import WebKit

/// A file of the task: text to edit, or a picture, a PDF or a page to look at.
struct FileTab: View {
    @Environment(AppModel.self) private var app
    @AppStorage("previewsMarkup") private var previews = true
    let file: OpenFile
    let task: TaskItem

    var body: some View {
        VStack(spacing: 0) {
            header
            Divider()
            if let conflict = file.conflict { banner(conflict) }
            if let error = file.error { notice(error) { Button("OK") { file.dismissError() } } }
            content.frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    private var header: some View {
        HStack(spacing: 8) {
            Text(file.path).lineLimit(1).truncationMode(.head).textSelection(.enabled)
            if file.isDirty { Text("Edited").foregroundStyle(.secondary) }
            Spacer()
            if app.worktree.changed.contains(where: { $0.path == file.path }) { Button("Show Changes") { app.openDiff(file.path) }.buttonStyle(.link) }
            if file.phase == .text, file.isMarkup {
                Picker("View", selection: $previews) {
                    Text("Preview").tag(true)
                    Text("Text").tag(false)
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .fixedSize()
            }
            if file.phase == .text {
                Button("Save") { Task { await file.save() } }.disabled(!file.isDirty || file.isSaving)
            }
        }
        .font(.ui(.callout))
        .padding(.horizontal, 12)
        .padding(.vertical, 6)
        .contextMenu { FileActions(path: file.path, task: task) }
    }

    @ViewBuilder private var content: some View {
        switch file.phase {
        case .loading: ProgressView()
        case .failed(let reason):
            ContentUnavailableView {
                Label("Cannot Open This File", systemImage: "doc.badge.ellipsis")
            } description: { Text(reason) } actions: { Button("Try Again") { Task { await file.load() } } }
        case .other(let stat):
            ContentUnavailableView {
                Label("No Preview", systemImage: "doc")
            } description: {
                Text("\(stat.mime.isEmpty ? "This kind of file" : stat.mime), \(stat.size.formatted(.byteCount(style: .file)))")
            } actions: {
                Button("Open as Text") { Task { await file.load(asText: true) } }
                if app.isDaemonHere, OpenWith.isDocument(file.path) { Button("Open in Default App") { app.openInDefaultApp(file.path, of: task) } }
            }
        case .preview(let stat, let data):
            if stat.kind == "pdf" { PDFPage(data: data) } else if let image = NSImage(data: data) { ImagePage(image: image, size: stat.size) } else {
                ContentUnavailableView("This picture cannot be read", systemImage: "photo")
            }
        case .text where previews && file.isMarkup && file.line == nil: MarkupPreview(file: file)
        case .text:
            CodeEditor(file: file, theme: Look.settings.theme, scale: Look.settings.scale(.code)) { text, lines in
                app.send(toChat: text, about: "From \(file.path), \(lines):", language: Syntax.language(path: file.path))
            }
        }
    }

    private func banner(_ conflict: OpenFile.Conflict) -> some View {
        notice(conflict == .deleted ? "This file was deleted on disk. Your edits are only here." : "This file changed on disk since you opened it.") {
            if conflict == .changed { Button("Take the New Version") { Task { await file.load() } } }
            Button(conflict == .deleted ? "Save Again" : "Overwrite") { Task { await file.save(overwriting: true) } }
        }
    }

    private func notice(_ text: String, @ViewBuilder _ buttons: () -> some View) -> some View {
        HStack {
            Image(systemName: "exclamationmark.triangle.fill").accessibilityHidden(true).foregroundStyle(.caution)
            Text(text).fixedSize(horizontal: false, vertical: true)
            Spacer()
            buttons()
        }
        .font(.ui(.callout))
        .padding(.horizontal, 12)
        .padding(.vertical, 7)
        .background(.bar)
        .overlay(alignment: .bottom) { Divider() }
    }
}

private struct ImagePage: View {
    let image: NSImage
    let size: Int64
    @State private var isFullSize = false

    var body: some View {
        let pixels = image.representations.map { CGSize(width: $0.pixelsWide, height: $0.pixelsHigh) }.max { $0.width < $1.width } ?? image.size
        VStack(spacing: 0) {
            if isFullSize {
                ScrollView([.horizontal, .vertical]) { Image(nsImage: image).accessibilityLabel("Picture") }
            } else {
                Image(nsImage: image).resizable().scaledToFit().accessibilityLabel("Picture").frame(maxWidth: image.size.width, maxHeight: image.size.height).padding().frame(maxWidth: .infinity, maxHeight: .infinity)
            }
            HStack {
                Text("\(Int(pixels.width)) × \(Int(pixels.height)), \(size.formatted(.byteCount(style: .file)))").foregroundStyle(.secondary)
                Spacer()
                Toggle("Actual size", isOn: $isFullSize)
            }
            .font(.ui(.callout))
            .padding(8)
        }
    }
}

private struct PDFPage: NSViewRepresentable {
    let data: Data

    func makeNSView(context: Context) -> PDFView {
        let view = PDFView()
        view.autoScales = true
        return view
    }

    func updateNSView(_ view: PDFView, context: Context) {
        if view.document?.dataRepresentation() != data, context.coordinator.data != data {
            context.coordinator.data = data
            view.document = PDFDocument(data: data)
        }
    }

    final class Coordinator { var data: Data? }
    func makeCoordinator() -> Coordinator { Coordinator() }
}

private struct MarkupPreview: View {
    let file: OpenFile

    var body: some View {
        switch (file.path as NSString).pathExtension.lowercased() {
        case "svg":
            if let image = NSImage(data: Data(file.text.utf8)) { ImagePage(image: image, size: Int64(file.text.utf8.count)) } else {
                ContentUnavailableView("This picture cannot be read", systemImage: "photo")
            }
        case "html", "htm": WebPage(html: file.text)
        default: ScrollView { MarkdownView(source: file.text).padding(20).frame(maxWidth: 860).frame(maxWidth: .infinity) }
        }
    }
}

/// A page from the worktree is untrusted: no scripts, nothing from the network, and links go nowhere.
private struct WebPage: NSViewRepresentable {
    let html: String

    func makeNSView(context: Context) -> WKWebView {
        let settings = WKWebViewConfiguration()
        settings.websiteDataStore = .nonPersistent()
        settings.defaultWebpagePreferences.allowsContentJavaScript = false
        let view = WKWebView(frame: .zero, configuration: settings)
        view.navigationDelegate = context.coordinator
        return view
    }

    func updateNSView(_ view: WKWebView, context: Context) {
        guard context.coordinator.html != html else { return }
        context.coordinator.html = html
        let policy = "<meta http-equiv=\"Content-Security-Policy\" content=\"default-src 'none'; style-src 'unsafe-inline'; img-src data:; font-src data:\">"
        view.loadHTMLString(policy + html, baseURL: nil)
    }

    func makeCoordinator() -> Coordinator { Coordinator() }

    @MainActor
    final class Coordinator: NSObject, WKNavigationDelegate {
        var html: String?

        func webView(_ view: WKWebView, decidePolicyFor action: WKNavigationAction) async -> WKNavigationActionPolicy {
            action.navigationType == .other && ["about", nil].contains(action.request.url?.scheme) ? .allow : .cancel
        }
    }
}

// MARK: - Editor

/// AppKit's text view: it brings undo, find and input methods, and stays quick with long files.
struct CodeEditor: NSViewRepresentable {
    @AppStorage(TerminalSettings.fontSizeKey) private var fontSize = TerminalSettings.defaultFontSize
    let file: OpenFile
    /// Of the user's theme, so that a change of it reaches the text.
    let theme: Theme?
    let scale: Double
    /// Hands picked text to the agent, with the lines it is from.
    let send: (String, String) -> Void

    func makeCoordinator() -> Coordinator { Coordinator(file) }

    func makeNSView(context: Context) -> NSScrollView {
        let view = CodeTextView(usingTextLayoutManager: false)
        view.delegate = context.coordinator
        view.isRichText = false
        view.allowsUndo = true
        view.usesFindBar = true
        view.isIncrementalSearchingEnabled = true
        view.isAutomaticQuoteSubstitutionEnabled = false
        view.isAutomaticDashSubstitutionEnabled = false
        view.isAutomaticTextReplacementEnabled = false
        view.isAutomaticSpellingCorrectionEnabled = false
        view.textColor = .labelColor
        view.backgroundColor = .textBackgroundColor
        view.textContainerInset = NSSize(width: 4, height: 6)
        // Long lines scroll sideways, as code should.
        view.isHorizontallyResizable = true
        view.isVerticallyResizable = true
        view.autoresizingMask = .width
        let endless = NSSize(width: CGFloat.greatestFiniteMagnitude, height: CGFloat.greatestFiniteMagnitude)
        view.maxSize = endless
        view.textContainer?.size = endless
        view.textContainer?.widthTracksTextView = false
        view.setAccessibilityLabel(file.path)
        let scroll = NSScrollView()
        scroll.hasVerticalScroller = true
        scroll.hasHorizontalScroller = true
        scroll.autohidesScrollers = true
        scroll.documentView = view
        let ruler = LineNumbers(view, scroll)
        scroll.verticalRulerView = ruler
        scroll.hasVerticalRuler = true
        scroll.rulersVisible = true
        context.coordinator.view = view
        return scroll
    }

    func updateNSView(_ scroll: NSScrollView, context: Context) {
        guard let view = context.coordinator.view else { return }
        context.coordinator.use(file)
        view.send = send
        let font = NSFont.monospacedSystemFont(ofSize: fontSize * scale, weight: .regular)
        if view.font != font { view.font = font }
        context.coordinator.wear(theme)
        context.coordinator.show(file.text)
        if let line = file.line {
            context.coordinator.go(to: line)
            // Not now: this runs while SwiftUI updates its views.
            Task { if file.line == line { file.line = nil } }
        }
    }

    @MainActor
    final class Coordinator: NSObject, NSTextViewDelegate {
        private var file: OpenFile
        weak var view: CodeTextView?
        private var coloring: Task<Void, Never>?
        private var syntax: Syntax?

        private var theme: Theme?

        func wear(_ theme: Theme?) {
            guard theme != self.theme, let view else { return }
            self.theme = theme
            view.textColor = Look.color("foreground", .labelColor)
            view.backgroundColor = Look.color("background", .textBackgroundColor)
            view.insertionPointColor = view.textColor ?? .textColor
            color(after: .zero)
        }

        init(_ file: OpenFile) {
            self.file = file
            syntax = Syntax(language: Syntax.language(path: file.path))
        }

        /// What is typed goes to the file on screen, also when SwiftUI uses the same view for another one.
        func use(_ file: OpenFile) {
            guard file !== self.file, let view else { return }
            view.unmarkText()
            self.file = file
            syntax = Syntax(language: Syntax.language(path: file.path))
            view.setAccessibilityLabel(file.path)
            view.string = file.text
            view.undoManager?.removeAllActions(withTarget: view)
            view.setSelectedRange(NSRange(location: 0, length: 0))
            color(after: .zero)
        }

        /// Shows text that did not come from typing here.
        func show(_ text: String) {
            guard let view, view.string != text, !view.hasMarkedText() else { return }
            let place = view.selectedRange()
            view.string = text
            view.undoManager?.removeAllActions(withTarget: view)
            view.setSelectedRange(NSRange(location: min(place.location, text.utf16.count), length: 0))
            color(after: .zero)
        }

        func textDidChange(_ notification: Notification) {
            guard let view else { return }
            file.text = view.string
            color(after: .milliseconds(120))
            view.enclosingScrollView?.verticalRulerView?.needsDisplay = true
        }

        func go(to line: Int) {
            guard let view else { return }
            let text = view.string as NSString
            let at = text.start(ofLine: line)
            let range = text.lineRange(for: NSRange(location: min(at, text.length), length: 0))
            view.setSelectedRange(range)
            // It may not have its size yet.
            Task {
                view.scrollRangeToVisible(range)
                view.showFindIndicator(for: range)
                view.window?.makeFirstResponder(view)
            }
        }

        /// Colors lie over the text and are not part of it, so undo and saving never see them.
        private func color(after delay: Duration) {
            coloring?.cancel()
            guard let syntax, let view, view.string.utf16.count <= 400_000 else { return }
            let text = view.string
            coloring = Task { [weak view] in
                try? await Task.sleep(for: delay)
                guard !Task.isCancelled else { return }
                let tokens = await Task.detached { syntax.tokens(in: text) }.value
                guard !Task.isCancelled, let view, view.string == text, let layout = view.layoutManager else { return }
                layout.removeTemporaryAttribute(.foregroundColor, forCharacterRange: NSRange(location: 0, length: text.utf16.count))
                for token in tokens { layout.addTemporaryAttribute(.foregroundColor, value: token.kind.color, forCharacterRange: token.range) }
            }
        }
    }
}

final class CodeTextView: NSTextView {
    var send: (String, String) -> Void = { _, _ in }

    override func menu(for event: NSEvent) -> NSMenu? {
        let menu = super.menu(for: event)
        if selectedRange().length > 0 {
            let item = NSMenuItem(title: "Send Selection to Agent", action: #selector(sendSelection), keyEquivalent: "")
            item.target = self
            menu?.insertItem(item, at: 0)
            menu?.insertItem(.separator(), at: 1)
        }
        return menu
    }

    @objc private func sendSelection() {
        let text = string as NSString, range = selectedRange()
        guard range.length > 0 else { return }
        func line(_ at: Int) -> Int { text.substring(to: at).utf8.count { $0 == UInt8(ascii: "\n") } + 1 }
        let (first, last) = (line(range.location), line(max(range.location, NSMaxRange(range) - 1)))
        send(text.substring(with: range), first == last ? "line \(first)" : "lines \(first)-\(last)")
    }

    /// A new line starts below the text of the one before.
    override func insertNewline(_ sender: Any?) {
        let text = string as NSString, at = selectedRange().location
        let line = text.substring(with: NSRange(location: text.lineRange(for: NSRange(location: at, length: 0)).location, length: at - text.lineRange(for: NSRange(location: at, length: 0)).location))
        super.insertNewline(sender)
        let indent = String(line.prefix { $0 == " " || $0 == "\t" })
        if !indent.isEmpty { insertText(indent, replacementRange: selectedRange()) }
    }
}

/// The numbers beside the text.
private final class LineNumbers: NSRulerView {
    private weak var text: NSTextView?

    init(_ text: NSTextView, _ scroll: NSScrollView) {
        self.text = text
        super.init(scrollView: scroll, orientation: .verticalRuler)
        clientView = text
        ruleThickness = 40
        clipsToBounds = true
        scroll.contentView.postsBoundsChangedNotifications = true
        NotificationCenter.default.addObserver(self, selector: #selector(moved), name: NSView.boundsDidChangeNotification, object: scroll.contentView)
    }

    required init(coder: NSCoder) { fatalError("not used") }

    @objc private func moved() { needsDisplay = true }

    override func drawHashMarksAndLabels(in rect: NSRect) {
        guard let text, let layout = text.layoutManager, let container = text.textContainer else { return }
        let string = text.string as NSString
        let shown = layout.characterRange(forGlyphRange: layout.glyphRange(forBoundingRect: text.visibleRect, in: container), actualGlyphRange: nil)
        let style: [NSAttributedString.Key: Any] = [
            .font: NSFont.monospacedDigitSystemFont(ofSize: max(9, (text.font?.pointSize ?? 12) - 2), weight: .regular), .foregroundColor: NSColor.tertiaryLabelColor,
        ]
        let shift = convert(NSPoint.zero, from: text).y + text.textContainerOrigin.y
        var number = string.substring(to: shown.location).utf8.count { $0 == UInt8(ascii: "\n") } + 1
        func draw(at y: CGFloat, height: CGFloat) {
            let label = String(number) as NSString, size = label.size(withAttributes: style)
            label.draw(at: NSPoint(x: ruleThickness - size.width - 6, y: y + shift + (height - size.height) / 2), withAttributes: style)
            number += 1
        }
        var at = string.lineRange(for: NSRange(location: min(shown.location, string.length), length: 0)).location
        while at < string.length, at <= NSMaxRange(shown) {
            let line = string.lineRange(for: NSRange(location: at, length: 0))
            let box = layout.lineFragmentRect(forGlyphAt: layout.glyphIndexForCharacter(at: at), effectiveRange: nil)
            draw(at: box.minY, height: box.height)
            at = NSMaxRange(line)
        }
        // The empty line at the end has no letters of its own.
        if at >= string.length, string.length == 0 || string.character(at: string.length - 1) == 10 {
            let box = layout.extraLineFragmentRect
            draw(at: box.minY, height: box.height)
        }
        let width = max(40, CGFloat(String(number).count) * 8 + 16)
        if abs(width - ruleThickness) > 1 { DispatchQueue.main.async { [weak self] in self?.ruleThickness = width } }
    }
}
