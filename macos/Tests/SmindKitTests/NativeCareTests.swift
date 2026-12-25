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
        #expect(Budget.amount("1000000000") == 1_000_000_000)
        #expect(Budget.amount("1000000000.01") == nil)
        #expect(Budget.amount("99999999999999999999") == nil)
        #expect(Budget.editable(0) == "0")
        #expect(Budget.editable(5) == "5")
        #expect(Budget.editable(5.5) == "5.50")
        #expect(!Budget.editable(1e25).isEmpty)
        #expect(Budget.editable(.infinity) == "")
        #expect(Budget.editable(.nan) == "")
    }

    @Test func commandDeadlineIncludesInheritedOutput() async throws {
        // The background program outlives the test's patience by far, so that a slow machine cannot blur the two.
        let started = ContinuousClock.now
        let result = try await Command.run("/bin/sh", ["-c", "sleep 60 & printf done"], limit: .seconds(5))
        #expect(ContinuousClock.now - started < .seconds(30))
        #expect(result.output == "done")
    }

    @Test func loginShellLimitHoldsWithBackgroundProgram() async throws {
        let folder = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: folder) }
        let shell = folder.appendingPathComponent("sh")
        try "#!/bin/sh\nsleep 60 &\nPATH=/mine:/usr/bin; export PATH; eval \"$2\"\nexit 0\n".write(to: shell, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: shell.path)
        let started = ContinuousClock.now
        let resolved = await LoginPath.resolve(["SHELL": shell.path, "PATH": "/usr/bin:/bin", "HOME": folder.path], limit: .seconds(5))
        #expect(ContinuousClock.now - started < .seconds(30))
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

    @Test @MainActor func truncatedDiffDropsStaleSingleFileDiffsOnRefresh() async throws {
        final class State: @unchecked Sendable {
            let lock = NSLock()
            var fileDiff = "diff --git a/z.txt b/z.txt\n--- a/z.txt\n+++ b/z.txt\n@@ -1 +1 @@\n-old\n+v1\n"
        }
        let state = State()
        let truncatedDiff = "diff --git a/a.txt b/a.txt\n--- a/a.txt\n+++ b/a.txt\n@@ -1 +1 @@\n-a\n+b\n"
        let transport = FakeTransport()
        let rpc = RPCClient(transport: transport)
        await rpc.start()
        defer { Task { await rpc.close() } }
        let server = Task {
            await transport.serve { sent in
                switch sent.method {
                case "file.list": return "[]"
                case "task.files": return #"{"files":[{"path":"a.txt","status":"modified","staged":false},{"path":"z.txt","status":"modified","staged":false}]}"#
                case "task.diff":
                    let encoded = try! String(decoding: JSONEncoder().encode(truncatedDiff), as: UTF8.self)
                    return "{\"diff\":\(encoded),\"truncated\":true}"
                case "task.fileDiff":
                    let raw = state.lock.withLock { state.fileDiff }
                    let encoded = try! String(decoding: JSONEncoder().encode(raw), as: UTF8.self)
                    return "{\"diff\":\(encoded),\"truncated\":false}"
                default: return nil
                }
            }
        }
        defer { server.cancel() }
        let worktree = Worktree()
        worktree.connected(rpc)
        worktree.open(taskID: 1)
        while worktree.version < 1 { try await Task.sleep(for: .milliseconds(10)) }

        let first = try await worktree.diff(of: "z.txt")
        #expect(first?.hunks.first?.lines.last?.text == "v1")

        // File behind the cut changes while the truncated prefix stays identical.
        state.lock.withLock { state.fileDiff = "diff --git a/z.txt b/z.txt\n--- a/z.txt\n+++ b/z.txt\n@@ -1 +1 @@\n-old\n+v2\n" }
        worktree.refresh()
        while worktree.version < 2 { try await Task.sleep(for: .milliseconds(10)) }

        let second = try await worktree.diff(of: "z.txt")
        #expect(second?.hunks.first?.lines.last?.text == "v2")
    }

    @Test @MainActor func externalTaskArchivedAndDeletedCloseDocuments() async throws {
        let transport = FakeTransport()
        let rpc = RPCClient(transport: transport)
        await rpc.start()
        defer { Task { await rpc.close() } }
        let server = Task {
            await transport.serve { sent in
                switch sent.method {
                case "file.stat": return #"{"size":1,"mtime":"1","kind":"text","mime":"text/plain","ext":"txt","mismatch":false,"previewable":false}"#
                case "file.read": return #"{"content":"a","mtime":"1"}"#
                default: return nil
                }
            }
        }
        defer { server.cancel() }
        let docs = Documents()
        docs.connected(rpc)
        let f1 = docs.document("one.txt", in: 1)
        let f2 = docs.document("two.txt", in: 2)
        let f3 = docs.document("three.txt", in: 3)
        await f1.load()
        await f2.load()
        await f3.load()
        (f1.text, f2.text, f3.text) = ("e1", "e2", "e3")
        #expect(docs.unsaved(in: [1, 2]).map(\.taskID) == [1, 2])

        docs.handle(DaemonNotification(topic: "task.archived", seq: 1, raw: Data(#"{"event":{"payload":{"task":{"ID":1}}}}"#.utf8)))
        docs.handle(DaemonNotification(topic: "task.deleted", seq: 2, raw: Data(#"{"event":{"payload":{"id":2,"workspaceId":1,"spaceId":null}}}"#.utf8)))
        #expect(docs.unsaved.map(\.taskID) == [3])
    }

    @Test @MainActor func reconnectDropsLiveSocketAndKeepsLogin() async throws {
        final class Dials: @unchecked Sendable {
            let lock = NSLock()
            var tokens: [String] = []
            var transports: [FakeTransport] = []
            var servers: [Task<Void, Never>] = []
        }
        let dials = Dials()
        let link = DaemonLink(
            SavedConnection(id: "remote", name: "Remote", kind: .url("http://192.0.2.1:4648")),
            helper: nil,
            session: "secret-session-token",
            tokens: TokenSource(),
            sshProgram: "/usr/bin/ssh",
            socket: { _, token, needsPassword in
                #expect(needsPassword)
                let t = FakeTransport()
                let server = Task { await t.serve { $0.method == "events.subscribe" ? "{}" : nil } }
                dials.lock.withLock {
                    dials.tokens.append(token)
                    dials.transports.append(t)
                    dials.servers.append(server)
                }
                return t
            }
        )
        let connection = DaemonConnection(link)
        defer {
            connection.stop()
            for s in dials.lock.withLock({ dials.servers }) { s.cancel() }
        }
        connection.start()
        while connection.phase != .connected { try await Task.sleep(for: .milliseconds(10)) }
        let firstClient = try #require(connection.client)

        connection.reconnect()
        while dials.lock.withLock({ dials.tokens.count }) < 2 || connection.phase != .connected || connection.client === firstClient {
            try await Task.sleep(for: .milliseconds(10))
        }
        #expect(dials.lock.withLock { dials.tokens } == ["secret-session-token", "secret-session-token"])
    }

    @Test @MainActor func reconnectDropsHangingConnectingSocketAndKeepsLogin() async throws {
        final class Dials: @unchecked Sendable {
            let lock = NSLock()
            var tokens: [String] = []
            var sawSubscribe = false
            var servers: [Task<Void, Never>] = []
        }
        let dials = Dials()
        let link = DaemonLink(
            SavedConnection(id: "remote", name: "Remote", kind: .url("http://192.0.2.1:4648")),
            helper: nil,
            session: "secret-session-token",
            tokens: TokenSource(),
            sshProgram: "/usr/bin/ssh",
            socket: { _, token, _ in
                let t = FakeTransport()
                let attempt = dials.lock.withLock {
                    dials.tokens.append(token)
                    return dials.tokens.count
                }
                let server = Task {
                    await t.serve { sent in
                        if sent.method == "events.subscribe" {
                            if attempt == 1 {
                                dials.lock.withLock { dials.sawSubscribe = true }
                                return FakeTransport.later
                            }
                            return "{}"
                        }
                        return nil
                    }
                }
                dials.lock.withLock { dials.servers.append(server) }
                return t
            }
        )
        let connection = DaemonConnection(link)
        defer {
            connection.stop()
            for s in dials.lock.withLock({ dials.servers }) { s.cancel() }
        }
        connection.start()
        while !dials.lock.withLock({ dials.sawSubscribe }) { try await Task.sleep(for: .milliseconds(10)) }
        #expect(connection.phase == .connecting)

        connection.reconnect()
        while connection.phase != .connected { try await Task.sleep(for: .milliseconds(10)) }
        #expect(dials.lock.withLock { dials.tokens } == ["secret-session-token", "secret-session-token"])
    }
}
