import Testing
@testable import SmindKit
import Foundation

struct SidebarTreeTests {
    private func task(_ id: Int64, space: Int64? = nil, parent: Int64? = nil, archived: Bool = false, title: String? = nil) -> TaskItem {
        TaskItem(id: id, workspaceID: 1, spaceID: space, parentID: parent, title: title ?? "t\(id)", status: "created",
                 archivedAt: archived ? Date() : nil)
    }

    /// "s1[t3[t4]] t2" style text of an outline.
    private func outline(_ nodes: [SidebarNode]) -> String {
        nodes.map { node in
            let name = node.id.replacingOccurrences(of: "space-", with: "s").replacingOccurrences(of: "task-", with: "t")
            return name + (node.children.map { "[\(outline($0))]" } ?? "")
        }.joined(separator: " ")
    }

    @Test func spacesFirstThenNewestTasks() {
        let nodes = SidebarTree.build(
            spaces: [Space(id: 1, workspaceID: 1, title: "A"), Space(id: 2, workspaceID: 1, title: "B")],
            tasks: [task(1), task(2, space: 1), task(3, space: 1), task(4, space: 1, parent: 3), task(5)]
        )
        #expect(outline(nodes) == "s1[t3[t4] t2] s2[] t5 t1")
    }

    @Test func noOpenTaskIsLost() {
        let nodes = SidebarTree.build(spaces: [], tasks: [
            task(1, archived: true), task(2, parent: 1), task(3, space: 99), task(4, parent: 5), task(5, parent: 4), task(6, parent: 5),
        ])
        #expect(outline(nodes) == "t5[t6] t4 t3 t2")
    }

    @Test func filterKeepsThePathToAMatch() {
        let nodes = SidebarTree.build(
            spaces: [Space(id: 1, workspaceID: 1, title: "Backend")],
            tasks: [task(1, space: 1, title: "Fix login"), task(2, space: 1, parent: 1, title: "Sửa lỗi"), task(3, title: "Other")]
        )
        #expect(outline(SidebarTree.filter(nodes, query: "sua")) == "s1[t1[t2]]")
        #expect(outline(SidebarTree.filter(nodes, query: "backend")) == "s1[t1[t2]]")
        #expect(outline(SidebarTree.filter(nodes, query: "  ")) == outline(nodes))
        #expect(SidebarTree.filter(nodes, query: "zzz").isEmpty)
    }
}
