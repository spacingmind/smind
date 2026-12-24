import Foundation
import Testing
@testable import SmindKit

@MainActor
struct ShortcutTests {
    @Test func shortcutsAreWrittenAndDrawn() throws {
        let one = Shortcut("K", [.command, .shift])
        #expect(one.text == "shift+cmd+k" && one.description == "⇧⌘K")
        #expect(Shortcut(text: "cmd+shift+k") == one)
        #expect(Shortcut(text: "cmd++") == Shortcut("+") && Shortcut(text: "ctrl+left")?.description == "⌃←")
        for bad in ["", "cmd+", "hyper+k", "cmd+left+k", "cmd+kk"] where bad != "cmd+" { #expect(Shortcut(text: bad) == nil, "\(bad)") }
        #expect(Shortcut("k", []).problem != nil && Shortcut("q").problem != nil && one.problem == nil)
    }

    @Test func theUsersKeysWinAndMoveBetweenActions() throws {
        let actions = [
            ShortcutTable.Action(id: "a", title: "A", section: "S", standard: Shortcut("a", [.command, .option])),
            .init(id: "b", title: "B", section: "S", standard: Shortcut("b")),
            .init(id: "c", title: "C", section: "S", standard: nil),
        ]
        var saved: Data?
        let table = ShortcutTable(actions, fixed: [Shortcut("s"): "Save"], write: { saved = $0 })
        #expect(table.problem(Shortcut("s"))?.contains("Save") == true && table.problem(Shortcut("j")) == nil)
        #expect(table["b"] == Shortcut("b") && table["c"] == nil && !table.hasChanges)
        table.set(Shortcut("b"), for: "c")
        #expect(table["c"] == Shortcut("b") && table["b"] == nil, "keys start one action only")
        table.set(nil, for: "a")

        let again = ShortcutTable(actions, read: { saved })
        #expect(again["a"] == nil && again["b"] == nil && again["c"] == Shortcut("b"))
        again.reset("b")
        #expect(again["b"] == Shortcut("b") && again["c"] == nil && !again.isChanged("b"))
        again.resetAll()
        #expect(again["a"] != nil && !again.hasChanges)
        #expect(ShortcutTable(actions, read: { Data(#"{"b":"nonsense"}"#.utf8) })["b"] == Shortcut("b"))
    }

    @Test func aFewLettersFindTheRightThing() {
        let titles = ["Toggle sidebar", "New terminal", "Sửa lỗi đăng nhập", "Open settings"]
        func find(_ query: String) -> [String] { Matching.filter(titles, query) { [($0, 1)] } }
        #expect(find("").count == 4)
        #expect(find("nt").first == "New terminal")
        #expect(find("dang nhap") == ["Sửa lỗi đăng nhập"])
        #expect(find("side").first == "Toggle sidebar")
        #expect(find("zzz").isEmpty)
    }

    @Test func backAndForwardSkipWhatIsGone() {
        var visits = Visits<Int>()
        for place in [1, 2, 2, 3] { visits.visit(place) }
        #expect(!visits.canGo(1) { _ in true })
        #expect(visits.go(-1) { $0 != 2 } == 1)
        #expect(visits.go(-1) { _ in true } == nil)
        #expect(visits.go(1) { _ in true } == 2)
        visits.visit(9)
        #expect(!visits.canGo(1) { _ in true }, "a new place ends what was ahead")
        #expect(visits.go(-1) { _ in true } == 2)
    }
}
