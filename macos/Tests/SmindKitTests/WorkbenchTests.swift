import Foundation
import Testing
@testable import SmindKit

@MainActor
struct WorkbenchTests {
    /// "[a* b] | ([c*] / [d*])": tabs by value, the active one starred, "|" beside and "/" below.
    private func text(_ node: LayoutNode) -> String {
        switch node {
        case .pane(let pane): "[" + pane.tabs.map { $0.value + ($0.id == pane.active ? "*" : "") }.joined(separator: " ") + "]"
        case .split(let split): "(" + split.children.map(text).joined(separator: split.isStacked ? " / " : " | ") + ")"
        }
    }

    @Test func theFocusMovesToThePaneOnThatSide() {
        // main | (a / b)
        var layout = TaskLayout()
        layout.open(.chat(1))
        layout.open(PaneTab(.file, "a"), beside: 0, at: .right)
        let upper = layout.focused
        layout.open(PaneTab(.file, "b"), beside: upper, at: .bottom)
        let lower = layout.focused
        #expect(layout.pane(toward: .top) == upper && layout.pane(toward: .left) == 0)
        #expect(layout.pane(toward: .bottom) == nil && layout.pane(toward: .right) == nil)
        layout.focus(0)
        #expect(layout.pane(toward: .right) == upper)
        layout.focus(upper)
        #expect(layout.pane(toward: .bottom) == lower)
    }

    @Test func tabsOpenSplitMoveAndClose() {
        var layout = TaskLayout()
        #expect(text(layout.root) == "[]")
        layout.open(.chat(1))
        layout.open(PaneTab(.file, "a"))
        layout.activate("chat:1")
        layout.open(PaneTab(.file, "b"))
        #expect(text(layout.root) == "[1 b* a]", "beside the tab it was opened from")
        let ok1 = layout.open(PaneTab(.terminal, "t"), beside: 0, at: .bottom)
        #expect(ok1)
        #expect(text(layout.root) == "([1 b* a] / [t*])" && layout.focused != 0)
        layout.open(PaneTab(.file, "c"))
        #expect(text(layout.root) == "([1 b* a] / [t c*])", "in the focused pane")
        layout.open(.chat(2))
        #expect(text(layout.root) == "([1 b 2* a] / [t c*])", "chats stay together")
        layout.open(PaneTab(.file, "b"), quietly: true)
        #expect(layout.main.active == "chat:2")

        let lower = layout.panes[1].id
        let ok2 = layout.open(PaneTab(.file, "a"), beside: lower, at: .right)
        #expect(ok2)
        #expect(text(layout.root) == "([1 b 2*] / ([t c*] | [a*]))")
        let ok3 = layout.open(.chat(1), beside: lower, at: .left)
        #expect(!ok3, "a chat does not leave the main pane")
        let ok4 = layout.open(PaneTab(.file, "a"), beside: layout.focused, at: .left)
        #expect(!ok4, "nothing to split it from")
        let ok5 = layout.open(PaneTab(.file, "d"), beside: lower, at: .right)
        #expect(ok5)
        #expect(text(layout.root) == "([1 b 2*] / ([t c*] | [d*] | [a*]))", "joins the row")

        layout.move("file:c", to: 0, before: "file:b")
        #expect(text(layout.root) == "([1 c* b 2] / ([t*] | [d*] | [a*]))")
        layout.move("file:b", to: 0)
        #expect(text(layout.root) == "([1 c 2 b*] / ([t*] | [d*] | [a*]))")
        layout.move("chat:1", to: lower)
        #expect(layout.main.tabs.contains { $0.id == "chat:1" })
        layout.move("terminal:t", to: 0)
        #expect(text(layout.root) == "([1 c 2 b t*] / ([d*] | [a*]))", "an empty pane leaves")
        layout.close("file:d")
        layout.close("file:a")
        #expect(text(layout.root) == "[1 c 2 b t*]" && layout.focused == 0)
        #expect(layout.neighbour(1)?.value == "1" && layout.neighbour(-1)?.value == "b")
        layout.close { $0.kind != .chat }
        #expect(text(layout.root) == "[1 2*]")
        layout.replace("chat:2", with: .chat(3))
        #expect(layout.main.active == "chat:3")
        layout.close("chat:1")
        layout.close("chat:3")
        #expect(text(layout.root) == "[]")
    }

    @Test func sizesStaySane() throws {
        var layout = TaskLayout()
        layout.open(PaneTab(.file, "a"), beside: 0, at: .right)
        guard case .split(let split) = layout.root else { Issue.record("no split"); return }
        layout.resize(split.id, to: [0.99, 0.01])
        guard case .split(let resized) = layout.root else { return }
        #expect(resized.sizes[1] > 0.08 && abs(resized.sizes.reduce(0, +) - 1) < 1e-9)
        layout.resize(split.id, to: [1])
        #expect(try JSONDecoder().decode(TaskLayout.self, from: JSONEncoder().encode(layout)) == layout)
        for n in 0..<20 { layout.open(PaneTab(.file, "\(n)"), beside: layout.focused, at: n % 2 == 0 ? .bottom : .right) }
        #expect(layout.root.depth <= TaskLayout.mostSplits)
    }

    @Test func splittingBesideAPaneIgnoresEmptyChildSplits() throws {
        struct CorruptLayout: Encodable {
            var root: LayoutNode
            var focused = 0
            var nextID = 3
        }
        let empty = LayoutNode.split(Split(id: 2, isStacked: true, children: [], sizes: []))
        let root = LayoutNode.split(Split(id: 1, isStacked: false, children: [empty, .pane(Pane(id: 0))], sizes: [0.5, 0.5]))
        var layout = try JSONDecoder().decode(TaskLayout.self, from: JSONEncoder().encode(CorruptLayout(root: root)))
        let isOpen = layout.open(PaneTab(.file, "a"), beside: 0, at: .right)
        #expect(isOpen)
        #expect(layout.panes.count == 2)
    }

    @Test func placesInFilesAreRead() {
        func place(_ text: String) -> String? { FilePlace(text, in: "/w/t").map { "\($0.path)@\($0.line ?? 0)" } }
        #expect(["src/a.go:12:3", "./b.swift", "/w/t/c.ts:4", "(d.py:7):", "file:///w/t/e.md"].map(place) == ["src/a.go@12", "b.swift@0", "c.ts@4", "d.py@7", "e.md@0"])
        #expect(["/etc/passwd", "../x", "a/../../x", "~/x", "", "/w/tt/x"].allSatisfy { place($0) == nil })
    }
}
