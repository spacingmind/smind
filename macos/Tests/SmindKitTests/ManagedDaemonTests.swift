import Foundation
import Testing
@testable import SmindKit

struct DaemonVersionTests {
    @Test func onlyReleasesAreCompared() {
        func older(_ a: String, _ b: String) -> Bool { DaemonVersion(a).isOlder(than: DaemonVersion(b)) }
        #expect(older("0.29.2", "v0.30.0") && older("0.9.0", "0.10.0"))
        #expect(!older("0.30.0", "0.30.0") && !older("1.0.0", "0.9.9"))
        #expect(!older("0.1.0-dev+abc", "9.9.9") && !older("0.1.0", "dev") && !older("1.0", "2.0.0"))
    }

    @Test func whatThisAppCannotUseIsKnownByItsVersion() {
        #expect(["0.18.0", "v0.24.9", "0.24.0-dev+abc", "0.9.0"].allSatisfy { DaemonVersion($0).isTooOld })
        #expect(["0.25.0", "v0.29.5", "0.29.5-dev+abc", "1.0.0", "dev", ""].allSatisfy { !DaemonVersion($0).isTooOld })
    }

    @Test func onlyTheLastRunSaysThatTheDatabaseIsTooNew() {
        let mark = ManagedDaemon.startMark, no = "smind: schema too new: 90 > 80"
        #expect(ManagedDaemon.saysTooNew("\(mark)\nok\n\(mark)\n\(no)\n"))
        #expect(!ManagedDaemon.saysTooNew("\(mark)\n\(no)\n\(mark)\nlistening\n"))
        #expect(!ManagedDaemon.saysTooNew(""))
    }

    @Test func thePathComesFromTheLoginShell() async throws {
        let folder = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: folder.appendingPathComponent(".local/bin"), withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: folder) }
        func shell(_ body: String) throws -> String {
            let url = folder.appendingPathComponent("sh-\(UUID().uuidString)")
            try makeProgram(url, "#!/bin/sh\n\(body)\n")
            return url.path
        }
        let own = LoginPath.merged("/usr/bin", folder.path + "/.local/bin")
        let noisy = try shell("echo 'Last login: x'; PATH=/mine:/usr/bin; export PATH; eval \"$2\"; echo bye; exit 3")
        let found = await LoginPath.resolve(["SHELL": noisy, "PATH": "/usr/bin:/bin", "HOME": folder.path])
        #expect(found.path == "/mine:/usr/bin:/bin" && found.source.contains("login shell"))
        let stuck = try shell("exec sleep 60")
        let started = ContinuousClock.now
        let fallback = await LoginPath.resolve(["SHELL": stuck, "PATH": "/usr/bin", "HOME": folder.path], limit: .milliseconds(200))
        #expect(fallback.path.hasPrefix(own) && ContinuousClock.now - started < .seconds(30))
        #expect(await LoginPath.resolve(["PATH": "/usr/bin", "HOME": folder.path]).path.hasPrefix(own))
    }

    @Test func configuredPortMatchesDaemonConfig() throws {
        #expect(ManagedDaemon.configuredPort(yaml: "") == Endpoint.default.port)
        #expect(ManagedDaemon.configuredPort(yaml: "server:\n  port: 5000\n") == 5000)
        #expect(ManagedDaemon.configuredPort(yaml: "server:\n  port: 4648\n  listen: 0.0.0.0:5001\n") == 5001)
        #expect(ManagedDaemon.configuredPort(yaml: "server:\n  listen: \"[::1]:5002\" # ipv6\n") == 5002)
        #expect(ManagedDaemon.configuredPort(yaml: "server:\n  tailscale:\n    port: 9999\n  port: 5003\nother:\n  port: 8888\n") == 5003)
        #expect(ManagedDaemon.configuredPort(yaml: "server:\n  port: 5000\n", environment: ["SMIND_LISTEN": "127.0.0.1:6000"]) == 6000)

        let home = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: home, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: home) }
        try "server:\n  listen: ':5123'\n".write(to: home.appendingPathComponent("config.yaml"), atomically: true, encoding: .utf8)
        #expect(ManagedDaemon.configuredPort(environment: ["SMIND_HOME": home.path]) == 5123)
    }
}

/// Each test has its own folder, port and database.
@Suite(.enabled(if: LiveDaemon.isAvailable, "needs SMIND_TEST_DAEMON and SMIND_TEST_AGENT"))
struct ManagedDaemonTests {
    private func with(_ body: (LiveDaemon, ManagedDaemon) async throws -> Void) async throws {
        let live = try LiveDaemon()
        var environment = ProcessInfo.processInfo.environment
        environment["SMIND_HOME"] = live.home.path
        environment["SHELL"] = "/bin/sh"
        // Resolved, as `ps` reports it.
        let folder = live.root.resolvingSymlinksInPath().appendingPathComponent("managed")
        let managed = ManagedDaemon(
            layout: DaemonLayout(folder: folder), bundled: URL(fileURLWithPath: LiveDaemon.daemonPath!), port: live.endpoint.port, environment: environment
        )
        do { try await body(live, managed) } catch { Issue.record("\(error)") }
        if let pid = await managed.status().pid { kill(pid, SIGKILL) }
        live.cleanUp()
    }

    @Test func itIsInstalledRestartedAndKnownAgain() async throws {
        try await with { live, managed in
            var status = await managed.status()
            #expect(status.owner == .none && !status.isInstalled && !status.isReachable)
            await #expect(throws: DaemonError.self) { try await managed.start() }
            try await managed.install()
            status = await managed.status()
            #expect(status.owner == .ours && status.isInstalled && status.isReachable && status.version != nil)
            #expect(await managed.version(of: managed.layout.binary) == status.version)
            let first = try #require(status.pid)
            #expect(getpgid(first) == first, "in a group of its own, so that quitting the app does not reach it")
            await #expect(throws: DaemonError.self) { try await managed.start() }

            // The app after a restart knows it as its own, from the record.
            let again = ManagedDaemon(layout: managed.layout, bundled: nil, port: live.endpoint.port, environment: ["SMIND_HOME": live.home.path, "PATH": "/usr/bin:/bin"])
            #expect(await again.status().owner == .ours)
            await #expect(throws: DaemonError.self, "this build has none inside") { try await again.install() }
            try await again.restart()
            status = await again.status()
            #expect(status.owner == .ours && status.pid != first && kill(first, 0) != 0)
            try await managed.install()
            #expect(await managed.status().owner == .ours, "an update over a running one")
        }
    }

    /// It would open a database that a newer one has changed, and it does not know the events this app needs.
    @Test func anOldInstalledDaemonIsNeverStarted() async throws {
        try await with { live, managed in
            try FileManager.default.createDirectory(at: managed.layout.binary.deletingLastPathComponent(), withIntermediateDirectories: true)
            let ran = live.root.appendingPathComponent("ran")
            func program(_ version: String) throws {
                try makeProgram(managed.layout.binary, "#!/bin/sh\n[ \"$1\" = version ] && { echo 'smind \(version)'; exit 0; }\ntouch '\(ran.path)'\nexit 1\n")
            }
            try program("0.18.0")
            let local = await LocalDaemon(managed)
            #expect(await !local.startIfNeeded())
            let status = try #require(await local.status)
            #expect(status.isInstalled && !status.canStart && status.installed?.text == "0.18.0")
            #expect(status.obstacle?.contains("0.18.0") == true)
            await #expect(throws: DaemonError.tooOldForApp(DaemonVersion("0.18.0"))) { try await managed.start() }
            await #expect(throws: DaemonError.tooOldForApp(DaemonVersion("0.18.0"))) { try await managed.restart() }
            #expect(!FileManager.default.fileExists(atPath: ran.path))

            // An update takes its place, and then it starts.
            try await managed.install()
            let now = await managed.status()
            #expect(now.canStart && now.obstacle == nil && now.isReachable)
        }
    }

    @Test func aDaemonOfTheUserIsOnlyTakenOverOnRequest() async throws {
        try await with { live, managed in
            try await live.start()
            #expect(await managed.status().owner == .someoneElses)
            await #expect(throws: DaemonError.self) { try await managed.install() }
            await #expect(throws: DaemonError.self) { try await managed.restart() }
            let pid = await managed.status().pid
            try await managed.takeOver()
            let status = await managed.status()
            #expect(status.owner == .ours && status.pid == pid, "it keeps running")
            #expect(!status.isInstalled)
        }
    }

    @Test func aDaemonThatDiesSaysWhy() async throws {
        try await with { live, managed in
            try FileManager.default.createDirectory(at: managed.layout.binary.deletingLastPathComponent(), withIntermediateDirectories: true)
            func program(_ body: String) throws {
                try makeProgram(managed.layout.binary, "#!/bin/sh\n\(body)\n")
            }
            try program("echo 'no such thing' >&2; exit 1")
            await #expect { try await managed.start() } throws: { $0.localizedDescription.contains("no such thing") }
            try program("echo 'smind: schema too new: 9 > 8' >&2; exit 78")
            await #expect(throws: DaemonError.tooOldForDatabase) { try await managed.start() }
            #expect(await managed.status().isTooOldForDatabase)
        }
    }
}
