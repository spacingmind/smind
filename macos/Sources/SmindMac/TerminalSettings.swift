import AppKit
import SmindKit
@preconcurrency import SwiftTerm

/// How terminals look. Kept in the app's preferences.
enum TerminalSettings {
    static let gpuKey = "terminalUsesGPU"
    static let fontKey = "terminalFont"
    static let fontSizeKey = "terminalFontSize"
    static let defaultFontSize = 12.0
    static let followsCodeKey = "terminalFollowsCodeSize"
    static let themeKey = "terminalTheme"
    static let scrollbackKey = "terminalScrollback"
    static let defaultScrollback = 5000

    static func font(_ name: String, size: Double) -> NSFont {
        (name.isEmpty ? nil : NSFontManager.shared.font(withFamily: name, traits: .fixedPitchFontMask, weight: 5, size: size))
            ?? .monospacedSystemFont(ofSize: size, weight: .regular)
    }

    /// Families whose letters all have one width.
    @MainActor static let fontFamilies: [String] = NSFontManager.shared.availableFontFamilies.filter { family in
        NSFontManager.shared.availableMembers(ofFontFamily: family)?.contains { member in
            (member.count > 3 ? member[3] as? UInt : nil).map { NSFontTraitMask(rawValue: $0).contains(.fixedPitchFontMask) } ?? false
        } ?? false
    }
}

/// A color theme: background, text, cursor, and the sixteen colors that programs name by number.
struct TerminalTheme: Identifiable, Equatable, Sendable {
    var id: String
    var name: String
    var background: Int
    var text: Int
    var cursor: Int
    var colors: [Int]

    /// Follows the system: its window colors, with one set of sixteen for light and one for dark.
    static let system = "system"

    /// Nil when the terminal looks as macOS does. The app's own theme also colors terminals that follow the app.
    @MainActor static func named(_ id: String, isDark: Bool) -> TerminalTheme? {
        if let own = all.first(where: { $0.id == id }) { return own }
        let theme = id == system ? Look.settings.theme : Look.store.themes.first { $0.qualified == id }
        return theme.flatMap { TerminalTheme($0, isDark: isDark) }
    }

    init(id: String, name: String, background: Int, text: Int, cursor: Int, colors: [Int]) {
        (self.id, self.name, self.background, self.text, self.cursor, self.colors) = (id, name, background, text, cursor, colors)
    }

    init?(_ theme: Theme, isDark: Bool) {
        guard let colors = theme.terminalColors(dark: isDark), let background = theme.color("terminal-bg", dark: isDark), let text = theme.color("terminal-fg", dark: isDark) else { return nil }
        self.init(
            id: theme.qualified, name: theme.label, background: background.rgb, text: text.rgb,
            cursor: (theme.color("terminal-cursor", dark: isDark) ?? text).rgb, colors: colors.map(\.rgb)
        )
    }

    static func ansi(isDark: Bool) -> [Int] { (isDark ? dark : light).colors }

    private static let light = TerminalTheme(
        id: "light", name: "Light", background: 0xFFFFFF, text: 0x262626, cursor: 0x0D0D0D,
        colors: [0x5C5C5C, 0xBA2424, 0x167333, 0xB35F00, 0x0B66D8, 0x7F56D9, 0x07807F, 0x8A8A8A,
                 0x888888, 0xE03131, 0x1E8A3E, 0xE07B00, 0x0066DD, 0x9E77ED, 0x0AA7A7, 0x0D0D0D]
    )
    private static let dark = TerminalTheme(
        id: "dark", name: "Dark", background: 0x202020, text: 0xD4D4D4, cursor: 0xF8F8F8,
        colors: [0x363636, 0xFF5C5C, 0x46BF72, 0xFF8A30, 0x4099FF, 0xA888F2, 0x42C8C8, 0xADADAD,
                 0x747474, 0xFF9999, 0x87D9A4, 0xFFB26B, 0x80BEFF, 0xC0A8FF, 0x8EE5E5, 0xF8F8F8]
    )

    static let all: [TerminalTheme] = [
        light, dark,
        TerminalTheme(
            id: "solarized-light", name: "Solarized Light", background: 0xFDF6E3, text: 0x657B83, cursor: 0x586E75,
            colors: [0x073642, 0xDC322F, 0x859900, 0xB58900, 0x268BD2, 0xD33682, 0x2AA198, 0xEEE8D5,
                     0x002B36, 0xCB4B16, 0x586E75, 0x657B83, 0x839496, 0x6C71C4, 0x93A1A1, 0xFDF6E3]
        ),
        TerminalTheme(
            id: "solarized-dark", name: "Solarized Dark", background: 0x002B36, text: 0x839496, cursor: 0x93A1A1,
            colors: [0x073642, 0xDC322F, 0x859900, 0xB58900, 0x268BD2, 0xD33682, 0x2AA198, 0xEEE8D5,
                     0x586E75, 0xCB4B16, 0x586E75, 0x657B83, 0x839496, 0x6C71C4, 0x93A1A1, 0xFDF6E3]
        ),
        TerminalTheme(
            id: "dracula", name: "Dracula", background: 0x282A36, text: 0xF8F8F2, cursor: 0xF8F8F2,
            colors: [0x21222C, 0xFF5555, 0x50FA7B, 0xF1FA8C, 0xBD93F9, 0xFF79C6, 0x8BE9FD, 0xF8F8F2,
                     0x6272A4, 0xFF6E6E, 0x69FF94, 0xFFFFA5, 0xD6ACFF, 0xFF92DF, 0xA4FFFF, 0xFFFFFF]
        ),
        TerminalTheme(
            id: "nord", name: "Nord", background: 0x2E3440, text: 0xD8DEE9, cursor: 0xD8DEE9,
            colors: [0x3B4252, 0xBF616A, 0xA3BE8C, 0xEBCB8B, 0x81A1C1, 0xB48EAD, 0x88C0D0, 0xE5E9F0,
                     0x4C566A, 0xBF616A, 0xA3BE8C, 0xEBCB8B, 0x81A1C1, 0xB48EAD, 0x8FBCBB, 0xECEFF4]
        ),
    ]
}

extension Theme {
    var isForTerminals: Bool { [false, true].contains { TerminalTheme(self, isDark: $0) != nil } }
}

extension NSColor {
    convenience init(rgb: Int) {
        self.init(srgbRed: CGFloat(rgb >> 16 & 0xFF) / 255, green: CGFloat(rgb >> 8 & 0xFF) / 255, blue: CGFloat(rgb & 0xFF) / 255, alpha: 1)
    }
}

extension SwiftTerm.Color {
    convenience init(rgb: Int) {
        self.init(red: UInt16(rgb >> 16 & 0xFF) * 257, green: UInt16(rgb >> 8 & 0xFF) * 257, blue: UInt16(rgb & 0xFF) * 257)
    }
}
