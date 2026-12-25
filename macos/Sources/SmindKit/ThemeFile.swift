import Foundation

/// A color of a theme, in sRGB from 0 to 1.
public struct ThemeColor: Equatable, Sendable {
    public var red, green, blue: Double
    public var alpha = 1.0

    public init(red: Double, green: Double, blue: Double, alpha: Double = 1) {
        (self.red, self.green, self.blue, self.alpha) = (red, green, blue, alpha)
    }

    /// What a theme file may say: the same as in a plugin, and nothing that could load or run anything.
    private static let grammar: NSRegularExpression = {
        let number = #"[+-]?[0-9]*\.?[0-9]+(?:%|deg)?"#, gap = #"(?:[ \t]*,[ \t]*|[ \t]+)"#
        let call = #"(?:rgb|rgba|hsl|hsla|oklch)\([ \t]*"# + number + gap + number + gap + number + #"(?:[ \t]*[,/][ \t]*[+-]?[0-9]*\.?[0-9]+%?)?[ \t]*\)"#
        let hex = "#(?:[0-9a-fA-F]{3,4}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})"
        // The pattern is a constant, and the tests use it.
        return try! NSRegularExpression(pattern: #"^(?:"# + hex + "|" + call + #"|-?[0-9]*\.?[0-9]+(?:px|rem|em|%)?|transparent)\z"#)
    }()

    static func isSafe(_ text: String) -> Bool {
        text.utf16.count <= 64 && grammar.firstMatch(in: text, range: NSRange(location: 0, length: text.utf16.count)) != nil
    }

    /// Nil for a value that is no color, such as a length.
    public init?(_ text: String) {
        guard Self.isSafe(text) else { return nil }
        if text == "transparent" { self.init(red: 0, green: 0, blue: 0, alpha: 0); return }
        if text.hasPrefix("#") {
            let digits = text.dropFirst().compactMap(\.hexDigitValue)
            let bytes = digits.count < 6 ? digits.map { $0 * 17 } : stride(from: 0, to: digits.count, by: 2).map { digits[$0] * 16 + digits[$0 + 1] }
            let parts = bytes.map { Double($0) / 255 }
            self.init(red: parts[0], green: parts[1], blue: parts[2], alpha: parts.count > 3 ? parts[3] : 1)
            return
        }
        guard let open = text.firstIndex(of: "(") else { return nil }
        let parts = text[text.index(after: open)...].dropLast().split { " \t,/".contains($0) }.map(String.init)
        guard parts.count >= 3 else { return nil }
        /// A number, or a percentage of what counts as all.
        func number(_ part: String, all: Double) -> Double {
            if part.hasSuffix("%") { return (Double(part.dropLast()) ?? 0) / 100 * all }
            return Double(part.hasSuffix("deg") ? String(part.dropLast(3)) : part) ?? 0
        }
        let alpha = parts.count > 3 ? min(max(number(parts[3], all: 1), 0), 1) : 1
        switch text[..<open] {
        case "rgb", "rgba":
            let c = parts.prefix(3).map { min(max(number($0, all: 255) / 255, 0), 1) }
            self.init(red: c[0], green: c[1], blue: c[2], alpha: alpha)
        case "hsl", "hsla":
            let hue = number(parts[0], all: 360), s = min(max(number(parts[1], all: 1), 0), 1), l = min(max(number(parts[2], all: 1), 0), 1)
            func channel(_ n: Double) -> Double {
                let k = (n + hue / 30).truncatingRemainder(dividingBy: 12), k12 = k < 0 ? k + 12 : k
                return l - s * min(l, 1 - l) * max(-1, min(k12 - 3, 9 - k12, 1))
            }
            self.init(red: channel(0), green: channel(8), blue: channel(4), alpha: alpha)
        default:
            let l = number(parts[0], all: 1), c = number(parts[1], all: 0.4), h = number(parts[2], all: 360) * .pi / 180
            let a = c * cos(h), b = c * sin(h)
            let x = pow(l + 0.3963377774 * a + 0.2158037573 * b, 3), y = pow(l - 0.1055613458 * a - 0.0638541728 * b, 3)
            let z = pow(l - 0.0894841775 * a - 1.2914855480 * b, 3)
            func curve(_ v: Double) -> Double { min(max(v <= 0.0031308 ? 12.92 * v : 1.055 * pow(v, 1 / 2.4) - 0.055, 0), 1) }
            self.init(
                red: curve(4.0767416621 * x - 3.3077115913 * y + 0.2309699292 * z), green: curve(-1.2684380046 * x + 2.6097574011 * y - 0.3413193965 * z),
                blue: curve(-0.0041960863 * x - 0.7034186147 * y + 1.7076147010 * z), alpha: alpha
            )
        }
    }

    /// This color moved toward another one.
    func mixed(_ other: ThemeColor, _ part: Double) -> ThemeColor {
        ThemeColor(red: red + (other.red - red) * part, green: green + (other.green - green) * part, blue: blue + (other.blue - blue) * part)
    }

    /// As 0xRRGGBB.
    public var rgb: Int { [red, green, blue].reduce(0) { $0 << 8 | Int((min(max($1, 0), 1) * 255).rounded()) } }
    var hex: String { "#" + String(rgb + 0x1000000, radix: 16).dropFirst() }
    /// Gray says nothing about what a theme's own color is.
    var isGray: Bool { max(red, green, blue) - min(red, green, blue) < 0.15 }
}

/// Colors for light, dark or both, from a file or a plugin of the daemon.
public struct Theme: Codable, Equatable, Sendable {
    public var plugin: String
    public var id: String
    /// Unique among all themes.
    public var qualified: String
    public var label: String
    /// By "light" and "dark", with a value for each of the tokens.
    public var schemes: [String: [String: String]]

    public init(plugin: String, id: String, qualified: String, label: String, schemes: [String: [String: String]]) {
        (self.plugin, self.id, self.qualified, self.label, self.schemes) = (plugin, id, qualified, label, schemes)
    }

    /// The names every scheme gives a value to, without the two dashes in front. The same list as in the daemon.
    public static let tokens = """
        accent accent-foreground background border border-hover card card-border card-foreground card-selected chart-1 chart-2 chart-3
        chart-4 chart-5 destructive destructive-foreground diff-added diff-added-foreground diff-addition diff-deletion diff-removed
        diff-removed-foreground find-highlight find-highlight-active foreground foreground-inverse foreground-muted foreground-subtle
        foreground-subtlest git-added git-deleted git-descendant git-ignored git-modified git-none git-renamed git-untracked header hover
        input input-bg input-bg-focused input-border input-border-focused input-border-hover interaction-confirmation-foreground
        interaction-confirmation-surface menu menu-hover muted muted-foreground panel popover popover-border popover-foreground
        popover-header primary primary-foreground ring secondary secondary-foreground selected sidebar sidebar-accent
        sidebar-accent-foreground sidebar-border sidebar-foreground sidebar-primary sidebar-primary-foreground sidebar-ring success
        success-foreground surface surface-hover syntax-attr syntax-builtin syntax-comment syntax-function syntax-keyword syntax-meta
        syntax-number syntax-regexp syntax-string syntax-symbol syntax-type tag terminal-bg terminal-black terminal-blue
        terminal-bright-black terminal-bright-blue terminal-bright-cyan terminal-bright-green terminal-bright-magenta terminal-bright-red
        terminal-bright-white terminal-bright-yellow terminal-cursor terminal-cursor-accent terminal-cyan terminal-fg terminal-green
        terminal-magenta terminal-red terminal-selection terminal-selection-inactive terminal-white terminal-yellow toast tooltip
        tooltip-foreground tooltip-tag tooltip-tag-foreground warning warning-foreground
        """.split(whereSeparator: \.isWhitespace).map(String.init)

    public static let formatVersion = 1
    static let source = "imported"
    public static let mostBytes = 256 * 1024
    public static let mostFiles = 50, mostKept = 100

    public func has(dark: Bool) -> Bool { schemes[dark ? "dark" : "light"] != nil }

    public func color(_ token: String, dark: Bool) -> ThemeColor? { schemes[dark ? "dark" : "light"]?["--" + token].flatMap(ThemeColor.init) }

    /// The theme's own color for what is chosen or can be pressed. Some themes have plain black buttons.
    public func accent(dark: Bool) -> ThemeColor? {
        let colors = ["primary", "sidebar-primary", "ring"].compactMap { color($0, dark: dark) }
        return colors.first { !$0.isGray } ?? colors.first
    }

    /// The sixteen colors of a terminal, plain ones first.
    public func terminalColors(dark: Bool) -> [ThemeColor]? {
        let names = ["black", "red", "green", "yellow", "blue", "magenta", "cyan", "white"]
        let colors = (names.map { "terminal-" + $0 } + names.map { "terminal-bright-" + $0 }).compactMap { color($0, dark: dark) }
        return colors.count == 16 ? colors : nil
    }

    /// What it lacks, for the user.
    public var gap: String? {
        switch (has(dark: false), has(dark: true)) {
        case (true, false): "It has no dark colors, so the standard ones stay in dark mode."
        case (false, true): "It has no light colors, so the standard ones stay in light mode."
        default: nil
        }
    }

    /// Whether every scheme has a safe value for each token and nothing else. A daemon could send anything.
    public var isUsable: Bool { !schemes.isEmpty && schemes.allSatisfy { ["light", "dark"].contains($0.key) && Self.problems($0.key, $0.value).isEmpty } }

    // MARK: - Files

    public struct Refusal: LocalizedError, Equatable {
        public var reasons: [String]
        public var errorDescription: String? { reasons.joined(separator: "\n") }
    }

    private static func some(_ names: [String]) -> String {
        names.prefix(5).joined(separator: ", ") + (names.count > 5 ? " and \(names.count - 5) more" : "")
    }

    private static func problems(_ scheme: String, _ values: [String: String]) -> [String] {
        let known = Set(tokens.map { "--" + $0 })
        let unknown = values.keys.filter { !known.contains($0) }.sorted(), missing = known.subtracting(values.keys).sorted()
        let unsafe = values.filter { known.contains($0.key) && !ThemeColor.isSafe($0.value) }.keys.sorted()
        return (unknown.isEmpty ? [] : ["\(scheme): unknown \(some(unknown))."])
            + (missing.isEmpty ? [] : ["\(scheme): \(missing.count) of \(tokens.count) colors are missing (\(some(missing)))."])
            + (unsafe.isEmpty ? [] : ["\(scheme): no color this app can read for \(some(unsafe))."])
    }

    private static func slug(_ text: String) -> String {
        var name = text.lowercased()
        for end in [".json", ".yaml", ".yml", ".smind-theme"] where name.hasSuffix(end) { name.removeLast(end.count) }
        let slug = name.split { !($0.isASCII && ($0.isLetter || $0.isNumber)) }.joined(separator: "-").prefix(64)
        return String(slug).trimmingCharacters(in: CharacterSet(charactersIn: "-"))
    }

    /// Reads a theme file of smind, or one of the Warp terminal. It is data: nothing in it runs.
    public static func parse(_ data: Data, name: String) throws -> Theme {
        guard data.count <= mostBytes else { throw Refusal(reasons: ["The file is larger than \(mostBytes / 1024) KB."]) }
        guard let text = String(data: data, encoding: .utf8) else { throw Refusal(reasons: ["The file is not text."]) }
        let isWarp = [".yaml", ".yml"].contains { name.lowercased().hasSuffix($0) }
        var label = "", id = "", schemes: [String: [String: String]] = [:]
        if isWarp {
            let warp = try WarpTheme(text)
            (label, schemes) = (String(warp.name.prefix(48)).trimmingCharacters(in: .whitespaces), [warp.isDark ? "dark" : "light": warp.tokens])
        } else {
            struct File: Decodable { var smindTheme: Int?; var id: String?; var label: String?; var light: [String: String]?; var dark: [String: String]? }
            guard let object = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else { throw Refusal(reasons: ["The file is not a JSON object."]) }
            guard object["light"] != nil || object["dark"] != nil else {
                let isEditors = object["colors"] != nil || object["tokenColors"] != nil
                throw Refusal(reasons: [isEditors ? "This looks like a theme of an editor. Only sMind and Warp themes can be read." : "The file has neither light nor dark colors."])
            }
            guard let file = try? JSONDecoder().decode(File.self, from: data) else { throw Refusal(reasons: ["A value in the file is not of the right kind."]) }
            if let version = file.smindTheme, version != formatVersion { throw Refusal(reasons: ["The file is of version \(version) of the format. This app reads version \(formatVersion)."]) }
            if let light = file.light { schemes["light"] = light }
            if let dark = file.dark { schemes["dark"] = dark }
            label = file.label?.trimmingCharacters(in: .whitespaces) ?? ""
            id = file.id ?? ""
            var reasons = schemes.sorted { $0.key > $1.key }.flatMap { problems($0.key, $0.value) }
            if !id.isEmpty, slug(id) != id { reasons.append("The id must be of up to 64 lowercase letters, digits and single dashes.") }
            if label.count > 48 { reasons.append("The label is longer than 48 characters.") }
            if !reasons.isEmpty { throw Refusal(reasons: reasons) }
        }
        if id.isEmpty { id = [slug(label), slug(name), "theme"].first { !$0.isEmpty } ?? "theme" }
        return Theme(plugin: source, id: id, qualified: "@imported:" + id, label: label.isEmpty ? id : label, schemes: schemes)
    }

    /// The theme as a file that this app, the other apps and a plugin can read.
    public func file() throws -> Data {
        struct File: Encodable { var smindTheme: Int; var id, label: String; var light, dark: [String: String]? }
        let name = Self.slug(id)
        let file = File(smindTheme: Self.formatVersion, id: name.isEmpty ? "theme" : name, label: String(label.prefix(48)), light: schemes["light"], dark: schemes["dark"])
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
        return try encoder.encode(file)
    }

    public var fileName: String { (Self.slug(id).isEmpty ? "theme" : Self.slug(id)) + ".smind-theme.json" }
}
