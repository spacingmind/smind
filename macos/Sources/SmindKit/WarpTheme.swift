import Foundation

/// A theme of the Warp terminal: a background, a text color, an accent and the sixteen terminal colors, in a small YAML
/// file. Every other color is mixed from them. Only lines of `key: value` nested by spaces are read.
struct WarpTheme {
    var name: String
    var isDark: Bool
    var background, text, accent: ThemeColor
    private var normal: [String: ThemeColor] = [:]
    private var bright: [String: ThemeColor] = [:]

    private static let colors = ["black", "red", "green", "yellow", "blue", "magenta", "cyan", "white"]

    /// The values by their path, as in "terminal_colors.normal.red".
    private static func values(_ text: String) throws -> [String: String] {
        func refuse(_ line: Int, _ why: String) -> Theme.Refusal { Theme.Refusal(reasons: ["Line \(line + 1): \(why)."]) }
        var values: [String: String] = [:], path: [(indent: Int, key: String)] = []
        let lines = text.replacingOccurrences(of: "\r\n", with: "\n").split(separator: "\n", omittingEmptySubsequences: false)
        guard lines.count <= 400 else { throw Theme.Refusal(reasons: ["The file has more than 400 lines."]) }
        for (number, line) in lines.enumerated() {
            let body = line.trimmingCharacters(in: .whitespaces)
            if body.isEmpty || body.hasPrefix("#") || body == "---" { continue }
            if line.contains("\t") { throw refuse(number, "tabs are not supported") }
            guard let colon = body.firstIndex(of: ":"), colon > body.startIndex else { throw refuse(number, "expected \"key: value\"") }
            let key = body[..<colon].trimmingCharacters(in: CharacterSet(charactersIn: " '\""))
            guard !key.isEmpty, key.allSatisfy({ $0.isASCII && ($0.isLetter || $0.isNumber || "_-".contains($0)) }) else { throw refuse(number, "a key this app cannot read") }
            let indent = line.prefix { $0 == " " }.count
            while let last = path.last, last.indent >= indent { path.removeLast() }
            guard path.count < 4 else { throw refuse(number, "nested too deeply") }
            path.append((indent, key))
            var value = body[body.index(after: colon)...].trimmingCharacters(in: .whitespaces)
            if let quote = value.first, quote == "'" || quote == "\"" {
                guard let end = value.dropFirst().firstIndex(of: quote) else { throw refuse(number, "a quote is not closed") }
                value = String(value[value.index(after: value.startIndex)..<end])
            } else {
                if let first = value.first, "&*!|>{[-?@`%".contains(first) { throw refuse(number, "a value this app cannot read") }
                if let comment = value.range(of: " #") { value = value[..<comment.lowerBound].trimmingCharacters(in: .whitespaces) }
            }
            let name = path.map(\.key).joined(separator: ".")
            guard values.updateValue(value, forKey: name) == nil else { throw refuse(number, "\"\(key)\" is set twice") }
        }
        return values
    }

    init(_ file: String) throws {
        let values = try Self.values(file)
        var reasons: [String] = []
        /// A color, or the first one of a gradient.
        func color(_ path: String) -> ThemeColor {
            let value = [path, path + ".left", path + ".top"].compactMap { values[$0] }.first { !$0.isEmpty } ?? ""
            if value.hasPrefix("#"), let color = ThemeColor(value) { return ThemeColor(red: color.red, green: color.green, blue: color.blue) }
            reasons.append(value.isEmpty ? "\(path) is missing." : "\(path) is not a color like #1a2b3c.")
            return ThemeColor(red: 0, green: 0, blue: 0)
        }
        (background, text, accent) = (color("background"), color("foreground"), color("accent"))
        for name in Self.colors {
            normal[name] = color("terminal_colors.normal." + name)
            bright[name] = color("terminal_colors.bright." + name)
        }
        let details = values["details"] ?? "darker"
        if !["darker", "lighter"].contains(details) { reasons.append("details must be darker or lighter.") }
        name = values["name"] ?? ""
        isDark = details != "lighter"
        if !reasons.isEmpty { throw Theme.Refusal(reasons: reasons) }
    }

    /// The whole set, mixed the same way as in the other apps: surfaces go from the background toward the text.
    var tokens: [String: String] {
        let white = ThemeColor(red: 1, green: 1, blue: 1), black = ThemeColor(red: 0, green: 0, blue: 0)
        func n(_ name: String) -> ThemeColor { normal[name] ?? text }
        func b(_ name: String) -> ThemeColor { bright[name] ?? text }
        func lift(_ part: Double) -> ThemeColor { background.mixed(text, part) }
        func dim(_ part: Double) -> ThemeColor { text.mixed(background, part) }
        func tint(_ color: ThemeColor, _ part: Double) -> ThemeColor { background.mixed(color, part) }
        var all: [(names: String, color: ThemeColor)] = [
            ("background foreground-inverse primary-foreground sidebar-primary-foreground terminal-bg terminal-cursor-accent", background),
            ("foreground accent-foreground primary secondary-foreground card-foreground popover-foreground tooltip-foreground sidebar-foreground sidebar-accent-foreground git-none terminal-fg", text),
            ("ring input-border-focused sidebar-primary sidebar-ring terminal-cursor", accent),
            ("accent", tint(accent, 0.25)), ("terminal-selection", tint(accent, 0.35)),
            ("foreground-muted", dim(0.25)), ("tooltip-tag-foreground", dim(0.3)), ("syntax-meta", dim(0.35)), ("muted-foreground git-descendant", dim(0.4)),
            ("foreground-subtle", dim(0.45)), ("syntax-comment", dim(0.5)), ("git-ignored", dim(0.55)), ("foreground-subtlest", dim(0.6)),
            ("header panel sidebar", lift(0.03)), ("card", lift(0.04)), ("surface", lift(0.05)), ("popover input-bg", lift(0.06)),
            ("muted popover-header input-bg-focused hover menu toast", lift(0.08)), ("secondary card-selected surface-hover sidebar-accent sidebar-border", lift(0.1)),
            ("card-border border input selected", lift(0.12)), ("popover-border input-border menu-hover tooltip tag", lift(0.14)),
            ("terminal-selection-inactive", lift(0.15)), ("border-hover", lift(0.18)), ("input-border-hover tooltip-tag", lift(0.2)),
            ("destructive-foreground success-foreground", white), ("warning-foreground", black),
            ("destructive diff-removed-foreground git-deleted syntax-regexp", n("red")), ("diff-removed diff-deletion", tint(n("red"), 0.2)),
            ("chart-2 success diff-added-foreground git-added interaction-confirmation-foreground syntax-string", n("green")),
            ("diff-added diff-addition", tint(n("green"), 0.2)), ("interaction-confirmation-surface", tint(n("green"), 0.16)),
            ("chart-3 warning find-highlight-active git-modified syntax-attr", n("yellow")), ("find-highlight", tint(n("yellow"), 0.3)),
            ("chart-1 git-renamed syntax-function", n("blue")), ("chart-4 syntax-keyword", n("magenta")), ("chart-5 git-untracked syntax-type", n("cyan")),
            ("syntax-builtin", b("cyan")), ("syntax-number", b("yellow")), ("syntax-symbol", b("blue")),
        ]
        for name in Self.colors { all += [("terminal-" + name, n(name)), ("terminal-bright-" + name, b(name))] }
        let known = Set(Theme.tokens)
        var tokens: [String: String] = [:]
        for entry in all {
            for name in entry.names.split(separator: " ").map(String.init) where known.contains(name) { tokens["--" + name] = entry.color.hex }
        }
        return tokens
    }
}
