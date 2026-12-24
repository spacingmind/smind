import AppKit
import SmindKit
import SwiftUI

/// The app's looks, for every window. A view that reads them draws again when they change.
@MainActor
enum Look {
    static let store = AppearanceStore(
        read: { UserDefaults.standard.data(forKey: "appearance") }, write: { UserDefaults.standard.set($0, forKey: "appearance") }
    )

    static var settings: Appearance {
        get { store.settings }
        set { store.settings = newValue }
    }

    // MARK: - Colors

    /// A color of the chosen theme, which follows light and dark. The standard one stays where the theme has none.
    static func color(_ token: String, _ standard: NSColor) -> NSColor { color(token, standard, of: settings.theme) }

    /// The same, or nil while there is no theme.
    static func themed(_ token: String, _ standard: NSColor) -> Color? { settings.theme.map { Color(nsColor: color(token, standard, of: $0)) } }

    private static func color(_ token: String, _ standard: NSColor, of theme: Theme?) -> NSColor {
        guard let theme else { return standard }
        return dynamic { theme.color(token, dark: $0).map { NSColor($0) } ?? standard }
    }

    /// What is chosen or can be pressed. Nil for the Mac's own accent color.
    static var tint: Color? {
        let accent = settings.accent, theme = settings.theme
        if accent == .neutral, theme == nil { return nil }
        return Color(nsColor: dynamic { isDark in
            if let own = accent.color(dark: isDark) { return NSColor(rgb: own) }
            return theme?.accent(dark: isDark).map { NSColor($0) } ?? .controlAccentColor
        })
    }
    static var accent: Color { tint ?? .accentColor }

    private static func dynamic(_ color: @escaping @Sendable (Bool) -> NSColor) -> NSColor {
        NSColor(name: nil) { @Sendable appearance in color(appearance.isDark) }
    }

    // MARK: - Light and dark

    static func appearance(_ scheme: Appearance.Scheme) -> NSAppearance? {
        let wantsContrast = settings.highContrast || NSWorkspace.shared.accessibilityDisplayShouldIncreaseContrast
        // Without a choice of the user's the system's own appearance does it all.
        if scheme == .system, !settings.highContrast { return nil }
        let isDark = scheme == .dark || scheme == .system && UserDefaults.standard.string(forKey: "AppleInterfaceStyle") == "Dark"
        let plain: NSAppearance.Name = isDark ? .darkAqua : .aqua
        guard wantsContrast else { return NSAppearance(named: plain) }
        return NSAppearance(named: isDark ? .accessibilityHighContrastDarkAqua : .accessibilityHighContrastAqua) ?? NSAppearance(named: plain)
    }

    /// Dresses the app and its windows.
    static func apply(to windows: [(window: NSWindow, isTask: Bool)]) {
        let app = appearance(settings.scheme)
        if NSApp.appearance != app { NSApp.appearance = app }
        for (window, isTask) in windows {
            let own: NSAppearance? = switch isTask ? settings.taskWindows : .inherit {
            case .inherit: nil
            case .light: appearance(.light)
            case .dark: appearance(.dark)
            // Named, since nil would mean that it does as the app does.
            case .system: appearance(.system) ?? NSAppearance(named: UserDefaults.standard.string(forKey: "AppleInterfaceStyle") == "Dark" ? .darkAqua : .aqua)
            }
            if window.appearance != own { window.appearance = own }
            window.alphaValue = settings.opacity
        }
    }

    // MARK: - Motion and room

    /// Nothing moves that does not have to.
    static var isStill: Bool {
        switch settings.motion {
        case .system: NSWorkspace.shared.accessibilityDisplayShouldReduceMotion
        case .reduce: true
        case .allow: false
        }
    }

    /// Room between the parts of a chat.
    static func room(_ usual: CGFloat) -> CGFloat { (usual * settings.transcript.room).rounded() }

    // MARK: - Text

    static func size(_ style: Font.TextStyle, _ text: Appearance.Text) -> CGFloat {
        NSFont.preferredFont(forTextStyle: style.native).pointSize * settings.scale(text)
    }
}

extension NSAppearance {
    var isDark: Bool { [.darkAqua, .accessibilityHighContrastDarkAqua].contains(bestMatch(from: [.aqua, .darkAqua, .accessibilityHighContrastAqua, .accessibilityHighContrastDarkAqua])) }
}

extension NSColor {
    convenience init(_ color: ThemeColor) { self.init(srgbRed: color.red, green: color.green, blue: color.blue, alpha: color.alpha) }
}

private extension Font.TextStyle {
    var native: NSFont.TextStyle {
        switch self {
        case .largeTitle: .largeTitle
        case .title: .title1
        case .title2: .title2
        case .title3: .title3
        case .headline: .headline
        case .subheadline: .subheadline
        case .callout: .callout
        case .footnote: .footnote
        case .caption: .caption1
        case .caption2: .caption2
        default: .body
        }
    }
}

/// The system's text styles in the size the user chose, which macOS itself does not scale.
@MainActor
extension Font {
    /// Lists, forms, buttons and labels.
    static func ui(_ style: TextStyle) -> Font { scaled(style, .interface) }
    /// What people and agents write.
    static func content(_ style: TextStyle) -> Font { scaled(style, .content) }
    static func code(_ style: TextStyle) -> Font { scaled(style, .code).monospaced() }

    private static func scaled(_ style: TextStyle, _ text: Appearance.Text) -> Font {
        if Look.settings.scale(text) == 1 { return .system(style) }
        return .system(size: Look.size(style, text), weight: style == .headline ? .semibold : .regular)
    }
}

/// What every window takes from the looks. Nothing here comes and goes, since a view would lose its state.
struct Dressed: ViewModifier {
    func body(content: Content) -> some View {
        let looks = Look.settings
        content
            .environment(\.font, looks.scale(.interface) == 1 ? nil : .ui(.body))
            .controlSize(looks.zoom >= 1.25 ? .large : looks.zoom <= 0.8 ? .small : .regular)
            .environment(\.defaultMinListRowHeight, (24 * looks.density.room * max(looks.zoom, 0.8)).rounded())
            .environment(\.sidebarRowSize, looks.density == .compact ? .small : looks.density == .spacious ? .large : .medium)
            .tint(Look.tint)
            .foregroundStyle(Look.themed("foreground", .labelColor).map { AnyShapeStyle($0) } ?? AnyShapeStyle(.primary))
            .environment(\.backgroundStyle, Look.themed("background", .windowBackgroundColor).map { AnyShapeStyle($0) })
            .scrollContentBackground(looks.theme == nil ? .automatic : .hidden)
            .transaction { change in
                guard Look.isStill else { return }
                change.animation = nil
                change.disablesAnimations = true
            }
    }
}

/// Behind the sidebar. Nothing by default: the system's own material is there.
struct SidebarBackground: View {
    var body: some View {
        let looks = Look.settings
        if let color = Look.themed("sidebar", .windowBackgroundColor) {
            color.ignoresSafeArea()
        } else if !looks.hasVibrancy {
            Color(nsColor: .windowBackgroundColor).ignoresSafeArea()
        } else if looks.material != .sidebar {
            MaterialView(material: looks.material).ignoresSafeArea()
        }
    }

    /// The list's own background goes when there is another one.
    static var isOwn: Bool { Look.settings.theme != nil || !Look.settings.hasVibrancy || Look.settings.material != .sidebar }
}

private struct MaterialView: NSViewRepresentable {
    let material: Appearance.Material

    func makeNSView(context: Context) -> NSVisualEffectView {
        let view = NSVisualEffectView()
        view.blendingMode = .behindWindow
        view.state = .followsWindowActiveState
        return view
    }

    func updateNSView(_ view: NSVisualEffectView, context: Context) {
        view.material = switch material {
        case .sidebar: .sidebar
        case .window: .windowBackground
        case .hud: .hudWindow
        case .menu: .menu
        }
    }
}

/// A check mark that draws itself when the open task's turn is done or its pull request is merged. Only for what
/// happens while the user looks.
struct FinishedMark: View {
    @Environment(AppModel.self) private var app
    let task: TaskItem

    private struct Seen: Equatable {
        var task: Int64
        var end: RunStatus?
        var isMerged: Bool
    }
    @State private var isShown = false
    @State private var drawn = 0.0

    var body: some View {
        let seen = Seen(task: task.id, end: app.sidebar.latestStatus(of: task.id), isMerged: app.git.byTask[task.id]?.pr?.state == "merged")
        ZStack {
            if isShown {
                CheckMark().trim(from: 0, to: drawn).stroke(.green, style: StrokeStyle(lineWidth: 4, lineCap: .round, lineJoin: .round))
                    .frame(width: 30, height: 22)
                    .padding(16)
                    .background(.regularMaterial, in: .circle)
                    .padding(.top, 16)
                    .accessibilityHidden(true)
            }
        }
        .allowsHitTesting(false)
        .onChange(of: seen) { old, new in
            guard Look.settings.celebrates, !Look.isStill, old.task == new.task else { return isShown = false }
            guard old.end == .running && new.end == .done || !old.isMerged && new.isMerged else { return }
            (isShown, drawn) = (true, 0)
            withAnimation(.easeOut(duration: 0.5)) { drawn = 1 }
            Task {
                try? await Task.sleep(for: .milliseconds(1400))
                isShown = false
            }
        }
    }

    private struct CheckMark: Shape {
        func path(in rect: CGRect) -> Path {
            Path { path in
                path.move(to: CGPoint(x: rect.minX, y: rect.midY))
                path.addLine(to: CGPoint(x: rect.minX + rect.width * 0.36, y: rect.maxY))
                path.addLine(to: CGPoint(x: rect.maxX, y: rect.minY))
            }
        }
    }
}
