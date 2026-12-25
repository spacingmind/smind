import Foundation
import Testing
@testable import SmindKit

/// Live proofs for the review of SmindKit. Run like LiveDaemonTests.
@MainActor
@Suite(.serialized, .enabled(if: LiveDaemon.isAvailable), .timeLimit(.minutes(2)))
struct FooterSubmissionTests {
    private func eventually(
        _ what: Comment, within limit: Duration = .seconds(20), sourceLocation: SourceLocation = #_sourceLocation, _ condition: () -> Bool
    ) async throws {
        let end = ContinuousClock.now + limit
        while !condition() {
            if ContinuousClock.now > end {
                Issue.record(what, sourceLocation: sourceLocation)
                throw CancellationError()
            }
            try await Task.sleep(for: .milliseconds(10))
        }
    }

    private func withApp(_ body: (LiveDaemonTests.App, TaskItem) async throws -> Void) async throws {
        struct NewWorkspace: Encodable, Sendable { var path: String; var title = "demo"; var routingPolicy = "priority" }
        struct NewTask: Encodable, Sendable { var workspaceId: Int64; var title: String }
        let daemon = try LiveDaemon()
        defer { daemon.cleanUp() }
        try await daemon.start()
        let app = LiveDaemonTests.App(daemon)
        app.connection.start()
        defer { app.connection.stop() }
        try await eventually("connects") { app.connection.phase == .connected }
        let workspace: Workspace = try await app.call("workspace.create", NewWorkspace(path: daemon.repo.path))
        let task: TaskItem = try await app.call("task.create", NewTask(workspaceId: workspace.id, title: "First"))
        try await eventually("the new task reaches the sidebar") { app.sidebar.task(task.id) != nil }
        try await body(app, try #require(app.sidebar.task(task.id)))
    }

    /// F-K10: "Retry" and "Continue" start a turn without the guard that Send has, so a double click sends it twice.
    @Test func retryTwiceStartsOneTurn() async throws {
        try await withApp { app, task in
            app.chat.open(taskID: task.id)
            try await eventually("the chat opens") { app.chat.chatID != nil && app.chat.options.hasLoaded }
            app.chat.options.choose(provider: "fake", model: "")
            try app.script("plain-error", for: task)
            #expect(await app.chat.send("one"))
            try await eventually("it fails") { app.chat.runs.first?.status == .error && app.chat.runs.first?.isLoading == false }
            let failed = try #require(app.chat.runs.first)
            try app.script("hold", for: task)
            // What two quick clicks on the footer's button do: app.perform starts one Task for each.
            let chat = app.chat
            let first = Task { try await chat.again(failed) }
            let second = Task { try await chat.again(failed) }
            _ = try await (first.value, second.value)
            try await eventually("the new turn shows") { chat.runs.count + chat.queued.count >= 2 }
            // Time for a second one to show, if there is one.
            try await Task.sleep(for: .milliseconds(800))
            print("PROOF-K10 runs=\(chat.runs.map { "\($0.prompt):\($0.status.rawValue)" }) queued=\(chat.queued.map(\.prompt))")
            #expect(chat.runs.count + chat.queued.count == 2, "the failed turn plus ONE new turn; got \(chat.runs.count) runs and \(chat.queued.count) queued")
            let release = URL(fileURLWithPath: try #require(task.worktreePath)).appendingPathComponent("release")
            try "".write(to: release, atomically: true, encoding: .utf8)
        }
    }
}
