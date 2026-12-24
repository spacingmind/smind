import AppKit
import SmindKit
@preconcurrency import SwiftTerm
import SwiftUI

struct TerminalPane: View {
    @Environment(AppModel.self) private var app
    @AppStorage(TerminalSettings.gpuKey) private var usesGPU = true
    @AppStorage(TerminalSettings.fontSizeKey) private var fontSize = TerminalSettings.defaultFontSize
    let task: TaskItem

    var body: some View {
        TerminalHost(model: app.terminal, usesGPU: usesGPU, fontSize: fontSize)
            .padding(.leading, 6)
            .background(SwiftUI.Color(nsColor: .textBackgroundColor))
            .overlay { status }
    }

    @ViewBuilder private var status: some View {
        switch app.terminal.phase {
        case .live, .idle: EmptyView()
        case .opening: ProgressView()
        case .ended: notice("The shell has ended.", action: "Start a New Shell")
        case .failed(let reason): notice(reason, action: "Try Again")
        }
    }

    private func notice(_ text: String, action: String) -> some View {
        VStack(spacing: 10) {
            Text(text).multilineTextAlignment(.center)
            Button(action) { app.terminal.restart() }
        }
        .padding(18)
        .background(.regularMaterial, in: .rect(cornerRadius: 12))
        .padding()
    }
}

enum TerminalSettings {
    static let gpuKey = "terminalUsesGPU"
    static let fontSizeKey = "terminalFontSize"
    static let defaultFontSize = 12.0
}

/// SwiftTerm's view inside SwiftUI. The only file that knows which terminal engine is used.
private struct TerminalHost: NSViewRepresentable {
    let model: TerminalModel
    let usesGPU: Bool
    let fontSize: Double

    func makeCoordinator() -> Coordinator { Coordinator(model) }

    func makeNSView(context: Context) -> SmindTerminalView {
        let view = SmindTerminalView(frame: CGRect(x: 0, y: 0, width: 640, height: 320))
        view.terminalDelegate = context.coordinator
        context.coordinator.view = view
        update(view)
        let size = view.getTerminal().getDims()
        model.resize(cols: size.cols, rows: size.rows)
        // Attaching changes what the pane shows, which SwiftUI does not allow while it is building views.
        let coordinator = context.coordinator
        Task { model.screen = coordinator }
        return view
    }

    func updateNSView(_ view: SmindTerminalView, context: Context) { update(view) }

    static func dismantleNSView(_ view: SmindTerminalView, coordinator: Coordinator) {
        view.terminalDelegate = nil
        Task { coordinator.detach() }
    }

    private func update(_ view: SmindTerminalView) {
        if view.font.pointSize != fontSize { view.font = .monospacedSystemFont(ofSize: fontSize, weight: .regular) }
        view.wantsGPU = usesGPU
    }

    @MainActor
    final class Coordinator: TerminalScreen, @preconcurrency TerminalViewDelegate {
        private let model: TerminalModel
        weak var view: SmindTerminalView?

        init(_ model: TerminalModel) { self.model = model }

        func detach() {
            if model.screen === self { model.screen = nil }
        }

        // MARK: TerminalScreen

        func feed(_ bytes: Data) { view?.feed(byteArray: ArraySlice(bytes)) }

        /// RIS clears the screen and the modes, ED 3 the scrollback.
        func reset() { view?.feed(text: "\u{1b}c\u{1b}[3J") }

        // MARK: TerminalViewDelegate

        func send(source: TerminalView, data: ArraySlice<UInt8>) { model.type(String(decoding: data, as: UTF8.self)) }

        func sizeChanged(source: TerminalView, newCols: Int, newRows: Int) { model.resize(cols: newCols, rows: newRows) }

        /// Terminal output is untrusted: only web links open.
        func requestOpenLink(source: TerminalView, link: String, params: [String: String]) {
            guard let url = URL(string: link), ["http", "https"].contains(url.scheme?.lowercased() ?? "") else { return }
            NSWorkspace.shared.open(url)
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
    var wantsGPU = false {
        didSet { applyRenderer() }
    }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        applyRenderer()
        applyColors()
        if window != nil { window?.makeFirstResponder(self) }
    }

    override func viewDidChangeEffectiveAppearance() {
        super.viewDidChangeEffectiveAppearance()
        applyColors()
    }

    /// SwiftTerm resolves a color once, when it is set, so a dynamic one does not follow light and dark by itself.
    private func applyColors() {
        effectiveAppearance.performAsCurrentDrawingAppearance {
            nativeForegroundColor = .textColor
            nativeBackgroundColor = .textBackgroundColor
        }
        // Setting them does not redraw text already on screen. These do, and are what a shell changing them goes through.
        let terminal = getTerminal()
        setForegroundColor(source: terminal, color: terminal.foregroundColor)
        setBackgroundColor(source: terminal, color: terminal.backgroundColor)
    }

    private func applyRenderer() {
        guard window != nil else { return }
        try? setUseMetal(wantsGPU)
    }
}
