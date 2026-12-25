import Foundation
import Testing
@testable import SmindKit

/// A panel that lists the changes of a task is on screen while the user edits files in a terminal.
@MainActor
struct WorktreeFollowTests {
    /// What the "daemon" says of the task's files. Set by the test between the panel's looks.
    private final class Files: @unchecked Sendable {
        private let lock = NSLock()
        private var paths: [String] = []
        private var asked = 0
        func set(_ paths: [String]) { lock.withLock { self.paths = paths } }
        var asks: Int { lock.withLock { asked } }
        func answer() -> String {
            lock.withLock {
                asked += 1
                return "{\"files\":[" + paths.map { "{\"path\":\"\($0)\",\"status\":\"modified\",\"staged\":false}" }.joined(separator: ",") + "]}"
            }
        }
    }

    private func eventually(_ what: Comment, _ condition: () -> Bool) async throws {
        for _ in 0..<500 {
            if condition() { return }
            try await Task.sleep(for: .milliseconds(10))
        }
        Issue.record(what)
        throw CancellationError()
    }

    private func opened(_ files: Files) async -> (Worktree, Task<Void, Never>) {
        let transport = FakeTransport()
        let client = RPCClient(transport: transport)
        await client.start()
        let server = Task {
            await transport.serve { sent in
                switch sent.method {
                case "task.files": files.answer()
                case "task.diff": #"{"diff":""}"#
                case "file.list": "[]"
                default: nil
                }
            }
        }
        let tree = Worktree()
        tree.connected(client)
        tree.open(taskID: 1)
        return (tree, server)
    }

    @Test func aPanelFollowsEditsThatNoEventToldOf() async throws {
        let files = Files()
        let (tree, server) = await opened(files)
        defer { server.cancel() }
        let following = Task { await tree.follow(every: .milliseconds(20)) }
        defer { following.cancel() }
        try await eventually("the first look finds nothing") { tree.changes == .loaded && tree.changed.isEmpty }
        let before = tree.version

        // Something outside of the agent writes a file. The daemon sent nothing of it.
        files.set(["README.md"])
        try await eventually("the file shows") { tree.changed.map(\.path) == ["README.md"] }
        #expect(tree.version > before, "open files look again too")

        files.set(["README.md", "notes.txt"])
        try await eventually("the second file shows") { tree.changed.count == 2 }
    }

    @Test func aLookThatFindsTheSameChangesIsNotNews() async throws {
        let files = Files()
        files.set(["a.txt"])
        let (tree, server) = await opened(files)
        defer { server.cancel() }
        let following = Task { await tree.follow(every: .milliseconds(10)) }
        try await eventually("it looks several times") { files.asks >= 4 }
        following.cancel()
        let settled = tree.version
        #expect(tree.changed.map(\.path) == ["a.txt"])
        // The first looks may have counted; the ones after that found nothing new.
        #expect(settled <= 2)
    }

    @Test func followingStopsWhenItsTaskIsCancelled() async throws {
        let files = Files()
        let (tree, server) = await opened(files)
        defer { server.cancel() }
        let following = Task { await tree.follow(every: .milliseconds(10)) }
        try await eventually("it looks") { files.asks >= 2 }
        following.cancel()
        await following.value
        let asked = files.asks
        try await Task.sleep(for: .milliseconds(100))
        #expect(files.asks == asked)
    }
}
