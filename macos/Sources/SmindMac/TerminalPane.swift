import AppKit
import SmindKit
@preconcurrency import SwiftTerm
import SwiftUI

struct TerminalPane: View {
    @Environment(AppModel.self) private var app
    @AppStorage(TerminalSettings.gpuKey) private var usesGPU = true
    @AppStorage(TerminalSettings.fontKey) private var fontName = ""
    @AppStorage(TerminalSettings.fontSizeKey) private var fontSize = TerminalSettings.defaultFontSize
    @AppStorage(TerminalSettings.themeKey) private var theme = TerminalTheme.system
    @AppStorage(TerminalSettings.followsCodeKey) private var followsCode = true
    @AppStorage(TerminalSettings.scrollbackKey) private var scrollback = TerminalSettings.defaultScrollback
    let shell: TerminalModel
    let task: TaskItem
    let pane: Int

    var body: some View {
        TerminalHost(
            shell: shell, looks: TerminalLooks(
                usesGPU: usesGPU, font: fontName,
                fontSize: fontSize * (followsCode ? Look.settings.scale(.code) : Look.settings.zoom),
                light: TerminalTheme.named(theme, isDark: false), dark: TerminalTheme.named(theme, isDark: true), scrollback: scrollback
            ),
            open: { app.openFile($0.path, line: $0.line) },
            send: { app.send(toChat: $0, about: "From the terminal:") }, worktree: task.worktreePath,
            ownsKeys: app.workbench.layout.focused == pane, gotKeys: { app.workbench.edit { $0.focus(pane) } }
        )
        .padding(.leading, 6)
        .background(background)
        .overlay { status }
    }

    private var background: SwiftUI.Color {
        let light = TerminalTheme.named(theme, isDark: false), dark = TerminalTheme.named(theme, isDark: true)
        return SwiftUI.Color(nsColor: NSColor(name: nil) { @Sendable appearance in
            (appearance.isDark ? dark : light).map { NSColor(rgb: $0.background) } ?? .textBackgroundColor
        })
    }

    @ViewBuilder private var status: some View {
        switch shell.phase {
        case .live: EmptyView()
        // Nothing reaches the shell until the daemon is there again.
        case .idle: if app.connection.phase != .connected { Text("Not connected to the daemon. Typing is not sent.").padding(10).background(.regularMaterial, in: .rect(cornerRadius: 8)) }
        case .opening: ProgressView()
        case .ended: notice("The shell has ended.", action: "Start a New Shell") { app.restart(shell) }
        case .failed(let reason): notice(reason, action: "Try Again") { shell.retry() }
        }
    }

    private func notice(_ text: String, action: String, _ run: @escaping () -> Void) -> some View {
        VStack(spacing: 10) {
            Text(text).multilineTextAlignment(.center)
            Button(action, action: run)
        }
        .padding(18)
        .background(.regularMaterial, in: .rect(cornerRadius: 12))
        .padding()
    }
}

struct TerminalLooks: Equatable {
    var usesGPU = false
    var font = ""
    var fontSize = TerminalSettings.defaultFontSize
    var light: TerminalTheme?
    var dark: TerminalTheme?
    var scrollback = TerminalSettings.defaultScrollback
}

/// SwiftTerm's view inside SwiftUI.
private struct TerminalHost: NSViewRepresentable {
    let shell: TerminalModel
    let looks: TerminalLooks
    let open: (FilePlace) -> Void
    let send: (String) -> Void
    let worktree: String?
    let ownsKeys: Bool
    let gotKeys: () -> Void

    func makeCoordinator() -> Coordinator { Coordinator(shell) }

    func makeNSView(context: Context) -> SmindTerminalView {
        let view = SmindTerminalView(frame: CGRect(x: 0, y: 0, width: 640, height: 320))
        view.terminalDelegate = context.coordinator
        context.coordinator.view = view
        update(view, context.coordinator)
        let size = view.getTerminal().getDims()
        shell.resize(cols: size.cols, rows: size.rows)
        // Attaching changes what the pane shows, which SwiftUI does not allow while it is building views.
        let coordinator = context.coordinator
        Task { coordinator.attach() }
        return view
    }

    func updateNSView(_ view: SmindTerminalView, context: Context) { update(view, context.coordinator) }

    static func dismantleNSView(_ view: SmindTerminalView, coordinator: Coordinator) {
        view.terminalDelegate = nil
        Task { coordinator.detach() }
    }

    private func update(_ view: SmindTerminalView, _ coordinator: Coordinator) {
        view.looks = looks
        view.send = send
        view.gotKeys = gotKeys
        view.ownsKeys = ownsKeys
        coordinator.open = open
        coordinator.worktree = worktree
    }

    @MainActor
    final class Coordinator: TerminalScreen, @preconcurrency TerminalViewDelegate {
        private let model: TerminalModel
        weak var view: SmindTerminalView?
        var open: (FilePlace) -> Void = { _ in }
        var worktree: String?
        private var isGone = false

        init(_ model: TerminalModel) { self.model = model }

        func attach() { if !isGone { model.screen = self } }

        func detach() {
            isGone = true
            if model.screen === self { model.screen = nil }
        }

        // MARK: TerminalScreen

        func feed(_ bytes: Data) { view?.feed(byteArray: ArraySlice(bytes)) }

        /// RIS clears the screen and the modes, ED 3 the scrollback.
        func reset() { view?.feed(text: "\u{1b}c\u{1b}[3J") }

        func takeKeys() { view?.takeKeys() }

        // MARK: TerminalViewDelegate

        func send(source: TerminalView, data: ArraySlice<UInt8>) { model.type(String(decoding: data, as: UTF8.self)) }

        func sizeChanged(source: TerminalView, newCols: Int, newRows: Int) { model.resize(cols: newCols, rows: newRows) }

        /// Terminal output is untrusted: only web links and files of the task open.
        func requestOpenLink(source: TerminalView, link: String, params: [String: String]) {
            if let url = URL(string: link), ["http", "https"].contains(url.scheme?.lowercased() ?? "") {
                NSWorkspace.shared.open(url)
            } else if let place = FilePlace(link, in: worktree) {
                open(place)
            }
        }

        func setTerminalTitle(source: TerminalView, title: String) {}
        func hostCurrentDirectoryUpdate(source: TerminalView, directory: String?) {}
        func scrolled(source: TerminalView, position: Double) {}
        func rangeChanged(source: TerminalView, startY: Int, endY: Int) {}
    }
}

/// Turns SwiftTerm's Metal renderer on once the view is in a window, which it needs, and stays on the Core Graphics
/// one when Metal is not available.
final class SmindTerminalView: TerminalView {
    var looks = TerminalLooks() {
        didSet {
            guard looks != oldValue || !hasLooks else { return }
            hasLooks = true
            font = TerminalSettings.font(looks.font, size: looks.fontSize)
            getTerminal().changeScrollback(looks.scrollback)
            applyRenderer()
            applyColors()
        }
    }
    private var hasLooks = false
    /// Hands text to the agent.
    var send: (String) -> Void = { _ in }

    /// Whether its pane is the one in use. Of several terminals on screen, only that one takes the keys by itself.
    var ownsKeys = false { didSet { if ownsKeys, !oldValue { takeKeys() } } }
    /// Told when a click, or anything else, brought the keys here.
    var gotKeys: () -> Void = {}
    private var keyWatch: NSKeyValueObservation?

    /// Later, since SwiftUI may be building views now.
    func takeKeys() {
        Task { [weak self] in
            guard let self, let window, window.firstResponder !== self else { return }
            window.makeFirstResponder(self)
        }
    }

    /// While the terminal has the keys, some shortcuts of the menus did not get past it.
    override func performKeyEquivalent(with event: NSEvent) -> Bool {
        if super.performKeyEquivalent(with: event) { return true }
        guard window?.firstResponder === self, event.modifierFlags.contains(.command) else { return false }
        return NSApp.mainMenu?.performKeyEquivalent(with: event) == true
    }

    override func menu(for event: NSEvent) -> NSMenu? {
        let menu = super.menu(for: event) ?? NSMenu()
        if menu.items.isEmpty {
            menu.addItem(withTitle: "Copy", action: #selector(copy(_:)), keyEquivalent: "")
            menu.addItem(withTitle: "Paste", action: #selector(paste(_:)), keyEquivalent: "")
        }
        menu.addItem(.separator())
        let item = NSMenuItem(title: "Send Selection to Agent", action: #selector(sendSelection), keyEquivalent: "")
        item.target = self
        item.isEnabled = selectionActive
        menu.autoenablesItems = false
        menu.addItem(item)
        return menu
    }

    @objc private func sendSelection() {
        if let text = getSelection(), !text.isEmpty { send(text) }
    }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        applyRenderer()
        applyColors()
        // SwiftTerm does not let its own answer to this be overridden, so the window is asked.
        keyWatch = window?.observe(\.firstResponder, options: .new) { [weak self] window, _ in
            MainActor.assumeIsolated {
                guard let self, window.firstResponder === self, !self.ownsKeys else { return }
                Task { self.gotKeys() }
            }
        }
        if ownsKeys { window?.makeFirstResponder(self) }
    }

    override func viewDidChangeEffectiveAppearance() {
        super.viewDidChangeEffectiveAppearance()
        applyColors()
    }

    /// SwiftTerm resolves a color once, when it is set, so a dynamic one does not follow light and dark by itself.
    private func applyColors() {
        let isDark = effectiveAppearance.isDark
        if let theme = isDark ? looks.dark : looks.light {
            installColors(theme.colors.map(SwiftTerm.Color.init(rgb:)))
            nativeForegroundColor = NSColor(rgb: theme.text)
            nativeBackgroundColor = NSColor(rgb: theme.background)
            caretColor = NSColor(rgb: theme.cursor)
        } else {
            installColors(TerminalTheme.ansi(isDark: isDark).map(SwiftTerm.Color.init(rgb:)))
            effectiveAppearance.performAsCurrentDrawingAppearance {
                nativeForegroundColor = .textColor
                nativeBackgroundColor = .textBackgroundColor
                caretColor = .textColor
            }
        }
        // Setting them does not redraw text already on screen. These do, and are what a shell changing them goes through.
        let terminal = getTerminal()
        setForegroundColor(source: terminal, color: terminal.foregroundColor)
        setBackgroundColor(source: terminal, color: terminal.backgroundColor)
    }

    private func applyRenderer() {
        guard window != nil else { return }
        try? setUseMetal(looks.usesGPU)
    }
}
