import Foundation
import Testing
@testable import SmindKit

struct ThemeTests {
    static let warp = """
    # A theme
    name: Night
    accent: '#7fdbca'
    background: '#011627'
    foreground: '#d6deeb' # text
    details: darker
    terminal_colors:
      normal:
        black: '#011627'
        red: '#ef5350'
        green: '#22da6e'
        yellow: '#addb67'
        blue: '#82aaff'
        magenta: '#c792ea'
        cyan: '#21c7a8'
        white: '#ffffff'
      bright:
        black: '#575656'
        red: '#ef5350'
        green: '#22da6e'
        yellow: '#ffeb95'
        blue: '#82aaff'
        magenta: '#c792ea'
        cyan: '#7fdbca'
        white: '#ffffff'
    """

    @Test func readsTheColorsAThemeMayUse() {
        #expect(ThemeColor("#fff")?.rgb == 0xFFFFFF)
        #expect(ThemeColor("#12345680")?.rgb == 0x123456)
        #expect(abs((ThemeColor("#12345680")?.alpha ?? 0) - 0.5) < 0.01)
        #expect(ThemeColor("rgb(255, 0, 0)")?.rgb == 0xFF0000)
        #expect(ThemeColor("rgb(100% 0% 0% / 50%)")?.alpha == 0.5)
        #expect(ThemeColor("hsl(120, 100%, 25%)")?.rgb == 0x008000)
        #expect(ThemeColor("hsl(-120deg 100% 50%)")?.rgb == 0x0000FF)
        #expect(ThemeColor("oklch(1 0 0)")?.rgb == 0xFFFFFF)
        #expect(ThemeColor("oklch(0.628 0.2577 29.23)")?.rgb == 0xFF0000)
        #expect(ThemeColor("transparent")?.alpha == 0)
        #expect(ThemeColor("4px") == nil && ThemeColor.isSafe("4px"), "a length is allowed, and is no color")
        for bad in ["url(x)", "red", "#12", "rgb(1,2)", "var(--x)", "#fff;", "#fff\n", "calc(1+1)"] { #expect(!ThemeColor.isSafe(bad), "\(bad)") }
    }

    @Test func aWarpThemeBecomesAWholeOne() throws {
        let theme = try Theme.parse(Data(Self.warp.utf8), name: "night.yaml")
        #expect(theme.label == "Night" && theme.qualified == "@imported:night" && theme.isUsable)
        #expect(theme.has(dark: true) && !theme.has(dark: false) && theme.gap?.contains("light") == true)
        #expect(theme.schemes["dark"]?.count == Theme.tokens.count)
        #expect(theme.color("background", dark: true)?.rgb == 0x011627)
        #expect(theme.accent(dark: true)?.rgb == 0x7FDBCA, "its buttons are the color of text, which is no accent")
        #expect(theme.terminalColors(dark: true)?.map(\.rgb).prefix(2) == [0x011627, 0xEF5350])
        // Exported and read again it is the same.
        let again = try Theme.parse(theme.file(), name: theme.fileName)
        #expect(again == theme)
    }

    @Test(arguments: [
        ("a:\n  - x", "expected"), ("a: &x '#fff'", "cannot read"), ("a: b\na: c", "twice"), ("a:\n\tb: c", "tabs"), ("a: 'x", "not closed"), ("name: x", "background is missing"),
        ("background: red", "not a color"),
    ])
    func saysWhyAWarpFileIsRefused(file: String, why: String) {
        #expect { try Theme.parse(Data(file.utf8), name: "x.yml") } throws: { $0.localizedDescription.contains(why) }
    }

    @Test func saysWhyAThemeFileIsRefused() throws {
        func why(_ text: String) -> String {
            do { _ = try Theme.parse(Data(text.utf8), name: "x.json"); return "" } catch { return error.localizedDescription }
        }
        #expect(why("no").contains("JSON"))
        #expect(why("{}").contains("neither"))
        #expect(why(#"{"tokenColors":[]}"#) != why("{}") && why(#"{"dark":{},"smindTheme":2}"#).contains("version 2"))
        #expect(why(##"{"dark":{"--background":"url(x)","--nope":"#fff"}}"##).contains("--nope"))
        let good = try Theme.parse(Data(Self.warp.utf8), name: "a.yml")
        var bad = good
        bad.schemes["dark"]?["--ring"] = "expression(1)"
        let file = String(decoding: try bad.file(), as: UTF8.self)
        #expect(!bad.isUsable && why(file).contains("--ring"))
        #expect(why(String(repeating: "x", count: 300_000)).contains("larger"))
    }
}

struct AppearanceTests {
    @Test func zoomGoesInSteps() {
        var looks = Appearance()
        looks.zoomIn()
        #expect(looks.zoom == 1.1)
        for _ in 0..<20 { looks.zoomIn() }
        #expect(looks.zoom == 2 && !looks.canZoomIn)
        for _ in 0..<20 { looks.zoomOut() }
        #expect(looks.zoom == 0.5 && !looks.canZoomOut)
        looks.code = .large
        looks.zoom = 1
        #expect(looks.scale(.code) == 1.15 && looks.scale(.content) == 1)
    }

    @Test func anOddValueDoesNotResetTheRest() throws {
        let looks = try JSONDecoder().decode(Appearance.self, from: Data(#"{"scheme":"dark","accent":"beige","zoom":1.3,"opacity":0.1,"density":"compact"}"#.utf8))
        #expect(looks.scheme == .dark && looks.accent == .neutral && looks.zoom == 1.25 && looks.opacity == 0.6 && looks.density == .compact)
        let again = try JSONDecoder().decode(Appearance.self, from: JSONEncoder().encode(looks))
        #expect(again == looks)
    }

    @Test func aThemeThatIsRemovedIsNoLongerInUse() throws {
        var looks = Appearance()
        var theme = try Theme.parse(Data(ThemeTests.warp.utf8), name: "a.yml")
        looks.add([theme])
        looks.theme = theme
        theme.label = "Newer"
        looks.add([theme])
        #expect(looks.imported.count == 1 && looks.theme?.label == "Newer")
        looks.setOn(false, theme.qualified)
        #expect(looks.theme == nil && looks.imported.count == 1)
        looks.setOn(true, theme.qualified)
        looks.theme = theme
        looks.remove(theme.qualified)
        #expect(looks.theme == nil && looks.imported.isEmpty)
    }

    @Test func takesOnlyValuesItKnows() {
        var looks = Appearance()
        let isTaken = looks.take(.object(["preference": .string("sepia")]), for: .theme)
        #expect(!isTaken && looks == Appearance())
        let isRead = looks.take(.object(["density": .string("compact"), "zoom": .number(90), "transcript": .string("spacious")]), for: .density)
        #expect(isRead)
        #expect(looks.density == .compact && looks.zoom == 1, "the web's zoom is another one")
        #expect(looks.value(of: .density) == .object(["density": .string("compact"), "zoom": .number(90), "transcript": .string("spacious")]))
    }
}
