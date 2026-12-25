import Foundation
import Testing
@testable import SmindKit

struct NativeCareTests {
    @Test func dollarParsingWorksInAnyLocaleAndSupportsZeroForGrants() {
        #expect(Budget.amount("5.50") == 5.5)
        #expect(Budget.amount("5,50") == 5.5)
        #expect(Budget.amount("0.5") == 0.5)
        #expect(Budget.amount("0") == nil)
        #expect(Budget.amount("0", allowingZero: true) == 0)
        #expect(Budget.amount("0.00", allowingZero: true) == 0)
        #expect(Budget.amount("-1", allowingZero: true) == nil)
        #expect(Budget.amount("5.555", allowingZero: true) == nil)
        #expect(Budget.editable(0) == "0")
        #expect(Budget.editable(5) == "5")
        #expect(Budget.editable(5.5) == "5.50")
    }

    @Test func commandDeadlineIncludesInheritedOutput() async throws {
        let started = ContinuousClock.now
        let result = try await Command.run("/bin/sh", ["-c", "sleep 4 & printf done"], limit: .milliseconds(200))
        #expect(ContinuousClock.now - started < .seconds(2))
        #expect(result.output == "done")
    }

    @Test func loginShellLimitHoldsWithBackgroundProgram() async throws {
        let folder = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: folder) }
        let shell = folder.appendingPathComponent("sh")
        try "#!/bin/sh\nsleep 4 &\nPATH=/mine:/usr/bin; export PATH; eval \"$2\"\nexit 0\n".write(to: shell, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: shell.path)
        let started = ContinuousClock.now
        let resolved = await LoginPath.resolve(["SHELL": shell.path, "PATH": "/usr/bin:/bin", "HOME": folder.path], limit: .milliseconds(300))
        #expect(ContinuousClock.now - started < .seconds(2))
        #expect(resolved.path.contains("/mine"))
    }

    @Test @MainActor func closingTaskDropsItsUnsavedDocuments() async throws {
        let transport = FakeTransport()
        let rpc = RPCClient(transport: transport)
        await rpc.start()
        defer { Task { await rpc.close() } }
        let server = Task {
            await transport.serve { sent in
                switch sent.method {
                case "file.stat": #"{"size":1,"mtime":"1","kind":"text","mime":"text/plain","ext":"txt","mismatch":false,"previewable":false}"#
                case "file.read": #"{"content":"a","mtime":"1"}"#
                default: nil
                }
            }
        }
        defer { server.cancel() }
        let docs = Documents()
        docs.connected(rpc)
        let first = docs.document("one.txt", in: 1)
        let second = docs.document("two.txt", in: 2)
        await first.load()
        await second.load()
        first.text = "edited-1"
        second.text = "edited-2"
        #expect(docs.unsaved.map(\.path) == ["one.txt", "two.txt"])
        docs.close(task: 1)
        #expect(docs.opened("one.txt", in: 1) == nil)
        #expect(docs.unsaved.map(\.path) == ["two.txt"])
    }

    @Test @MainActor func textOverrideSurvivesReload() async throws {
        let transport = FakeTransport()
        let rpc = RPCClient(transport: transport)
        await rpc.start()
        defer { Task { await rpc.close() } }
        let file = OpenFile(taskID: 1, path: "a.bin", client: rpc)
        func load(_ asText: Bool?) async {
            let task = Task { if let asText { await file.load(asText: asText) } else { await file.load() } }
            let stat = await transport.next()
            transport.push("{\"id\":\"\(stat.id!)\",\"result\":{\"size\":1,\"mtime\":\"1\",\"kind\":\"other\",\"mime\":\"application/octet-stream\",\"ext\":\"bin\",\"mismatch\":false,\"previewable\":false}}")
            if asText == true {
                let read = await transport.next()
                transport.push("{\"id\":\"\(read.id!)\",\"result\":{\"content\":\"x\",\"mtime\":\"1\"}}")
            } else {
                // Supply any read without blocking if the old implementation never asks.
                Task {
                    let read = await transport.next()
                    transport.push("{\"id\":\"\(read.id!)\",\"result\":{\"content\":\"x\",\"mtime\":\"1\"}}")
                }
            }
            await task.value
        }
        await load(true)
        await load(nil)
        #expect(file.phase == .text)
    }

    @Test @MainActor func diffParsingRunsOffMainActorAndSkipsUnchangedText() async throws {
        final class State: @unchecked Sendable {
            let lock = NSLock()
            var diffText = "diff --git a/a.txt b/a.txt\n--- a/a.txt\n+++ b/a.txt\n@@ -1 +1 @@\n-old\n+new\n"
            var parses = 0
            var onMain = false
        }
        let state = State()
        let transport = FakeTransport()
        let rpc = RPCClient(transport: transport)
        await rpc.start()
        defer { Task { await rpc.close() } }
        let server = Task {
            await transport.serve { sent in
                switch sent.method {
                case "file.list": return "[]"
                case "task.files": return #"{"files":[{"path":"a.txt","status":"modified","staged":false}]}"#
                case "task.diff":
                    let raw = state.lock.withLock { state.diffText }
                    let encoded = try! String(decoding: JSONEncoder().encode(raw), as: UTF8.self)
                    return "{\"diff\":\(encoded),\"truncated\":false}"
                default: return nil
                }
            }
        }
        defer { server.cancel() }
        let worktree = Worktree()
        worktree.parseDiff = { raw in
            state.lock.withLock {
                state.parses += 1
                if Thread.isMainThread { state.onMain = true }
            }
            return FileDiff.parse(raw)
        }
        worktree.connected(rpc)
        worktree.open(taskID: 1)
        while worktree.version < 1 { try await Task.sleep(for: .milliseconds(10)) }
        #expect(worktree.diffs["a.txt"] != nil)
        #expect(state.lock.withLock { state.parses } == 1)
        #expect(state.lock.withLock { state.onMain } == false)

        // Same diff text: parse is skipped.
        worktree.refresh()
        while worktree.version < 2 { try await Task.sleep(for: .milliseconds(10)) }
        #expect(state.lock.withLock { state.parses } == 1)

        // Changed diff text: parse runs again off the main actor.
        state.lock.withLock { state.diffText = "diff --git a/a.txt b/a.txt\n--- a/a.txt\n+++ b/a.txt\n@@ -1 +1 @@\n-old\n+newer\n" }
        worktree.refresh()
        while worktree.version < 3 { try await Task.sleep(for: .milliseconds(10)) }
        #expect(state.lock.withLock { state.parses } == 2)
        #expect(state.lock.withLock { state.onMain } == false)
    }
}
