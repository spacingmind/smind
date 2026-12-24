import Foundation
import Testing
@testable import SmindKit

@MainActor
struct SidebarGroupTests {
    private func task(_ id: Int64, in workspace: Int64 = 1, parent: Int64? = nil, automation: Int64? = nil) -> TaskItem {
        var task = TaskItem(id: id, workspaceID: workspace, parentID: parent, title: "t\(id)", status: "created")
        task.automationId = automation
        task.updatedAt = Date(timeIntervalSince1970: Double(id))
        return task
    }

    private func section(_ id: Int64, _ tasks: [TaskItem], by client: String? = nil) -> SidebarModel.Section {
        var workspace = Workspace(id: id, title: "w\(id)", path: "/w\(id)")
        workspace.createdByClient = client
        return .init(workspace: workspace, nodes: SidebarTree.build(spaces: [], tasks: tasks))
    }

    private func ended(_ task: Int64, _ status: String) -> DaemonNotification {
        DaemonNotification(topic: "run.status", seq: 1, raw: Data(#"{"event":{"payload":{"runId":"r\#(task)","taskId":\#(task),"chatId":\#(task),"status":"\#(status)"}}}"#.utf8))
    }

    @Test func groupsByWhatEachTaskAsksOfTheUser() throws {
        let tasks = (1...6).map { task($0) }
        let sidebar = SidebarModel()
        func run(_ id: Int64, asks: Bool) -> RunSummary {
            RunSummary(id: "r\(id)", taskID: id, chatID: id, provider: "x", prompt: "", status: .running, startedAt: .now, pendingPermission: asks)
        }
        sidebar.apply(.init(sections: [section(1, tasks)], tasks: tasks, running: [run(1, asks: true), run(2, asks: false), run(3, asks: false), run(4, asks: false), run(5, asks: false)]))
        sidebar.watched = [5]
        sidebar.handle(ended(3, "done"))
        sidebar.handle(ended(4, "error"))
        sidebar.handle(ended(5, "done"))
        #expect(sidebar.groups(matching: "", git: [:]).isEmpty, "by project, there are none")

        sidebar.filter.grouping = .status
        let groups = sidebar.groups(matching: "", git: [:])
        #expect(groups.map(\.name) == ["Needs you", "Failed", "Ready to review", "Running", "Done", "Idle"])
        #expect(groups.map { $0.tasks.map(\.id) } == [[1], [4], [3], [2], [5], [6]])
        #expect(sidebar.visible(git: [:]).map(\.id) == [1, 4, 3, 2, 5, 6])

        sidebar.filter.grouping = .stage
        let git = try JSONDecoder().decode([TaskGit].self, from: Data(#"[{"taskId":3,"worktree":{"dirty":true,"staged":0,"unstaged":1,"untracked":0}},{"taskId":4,"merged":{"state":"merged"},"commits":{"aheadOfBase":2}},{"taskId":5,"commits":{"aheadOfBase":1}}]"#.utf8))
        let stages = sidebar.groups(matching: "", git: Dictionary(uniqueKeysWithValues: git.map { ($0.taskId, $0) }))
        #expect(stages.map(\.name) == ["Working", "Ready to review", "Done", "Idle"])
        #expect(stages.map { $0.tasks.map(\.id) } == [[2, 1], [5, 3], [4], [6]])
        #expect(sidebar.groups(matching: "t6", git: [:]).flatMap(\.tasks).map(\.id) == [6])
    }

    @Test func filtersKeepWhatTheyShouldAndAreRemembered() {
        let memory = Memory()
        let sidebar = SidebarModel(memory: memory)
        let mine = [task(1), task(2, parent: 1, automation: 7), task(3)], others = [task(9, in: 2)]
        sidebar.apply(.init(sections: [section(1, mine, by: "local:me"), section(2, others, by: "local:you"), section(3, [])], tasks: mine + others, running: []))
        #expect(!sidebar.hasOtherClients, "who this app is, is not known yet")
        sidebar.principal = "local:me"
        #expect(sidebar.hasOtherClients)
        sidebar.filter.hidesOtherClients = true
        #expect(sidebar.shown(matching: "").map(\.id) == [1, 3], "a project without a mark may be the user's own")
        sidebar.filter.automations = true
        #expect(sidebar.shown(matching: "").flatMap(\.nodes).map(\.id) == ["task-1"])
        #expect(sidebar.shown(matching: "").first?.nodes.first?.children?.map(\.id) == ["task-2"], "with the row it stands under")

        sidebar.setOpen(false, "task-1")
        let next = SidebarModel(memory: memory)
        #expect(next.filter == sidebar.filter && !next.isOpen("task-1") && next.isOpen("task-3"))
        memory.daemon = "other"
        next.forgetDaemon()
        #expect(next.filter == SidebarFilter() && next.isOpen("task-1"), "another daemon has other rows")
    }

    @Test func aClosedRowStillTellsWhatWaitsBelow() {
        let tasks = [task(1), task(2, parent: 1), task(3, parent: 2)]
        let sidebar = SidebarModel()
        let run = RunSummary(id: "r", taskID: 3, chatID: 3, provider: "x", prompt: "", status: .running, startedAt: .now, pendingPermission: true)
        sidebar.apply(.init(sections: [section(1, tasks)], tasks: tasks, running: [run]))
        #expect(sidebar.activity(below: sidebar.sections[0].nodes) == .needsYou)
        #expect(sidebar.activity(below: []) == .idle)
    }
}
