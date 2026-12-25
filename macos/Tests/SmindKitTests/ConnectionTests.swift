import Foundation
import Testing
@testable import SmindKit

@MainActor
struct ConnectionListTests {
    @Test func addressesAreReadAndRefused() throws {
        #expect(try Endpoint(address: " https://Box.example.com/some/page?x=1 ").address == "https://box.example.com:443")
        #expect(try Endpoint(address: "http://[fe80::1]:4648").socketURL.absoluteString == "ws://[fe80::1]:4648/ws")
        #expect(try Endpoint(address: "https://a:9").socketURL.absoluteString == "wss://a:9/ws")
        for (bad, why) in [("box:4648", "http://"), ("ftp://a", "http://"), ("http://", "http://"), ("http://me:secret@a", "Leave"), ("https://relay/p#offer=secret", "pairing link")] {
            #expect { try Endpoint(address: bad) } throws: { $0.localizedDescription.contains(why) && !$0.localizedDescription.contains("secret") }
        }
        let loopback = try ["http://127.0.0.1:1", "http://localhost:1", "http://[::1]:1", "http://127.0.0.1.evil.com:1", "http://10.0.0.1:1"].map { try Endpoint(address: $0).isLoopback }
        #expect(loopback == [true, true, true, false, false])

        let target = try SSHTarget(host: " me@box ", port: "2222")
        #expect(target.arguments(5000).suffix(6) == ["-p", "2222", "-L", "127.0.0.1:5000:127.0.0.1:4648", "--", "me@box"])
        for (host, port) in [("", ""), ("a b", ""), ("-oProxyCommand=x", ""), ("a", "0"), ("a", "x")] {
            #expect(throws: ConnectError.self) { try SSHTarget(host: host, port: port) }
        }
    }

    @Test func theListIsKeptAndTheOneInUseStays() throws {
        final class Box: @unchecked Sendable { var data: Data? }
        let box = Box()
        func open(_ port: Int = 4648) -> ConnectionList { ConnectionList(local: port, read: { box.data }, write: { box.data = $0 }) }
        var list = open(5000)
        #expect(list.all.map(\.id) == ["127.0.0.1:5000"], "the port that was set before there was a list")
        let far = SavedConnection(name: "", endpoint: try Endpoint(address: "https://far"))
        list.add(far)
        list.add(SavedConnection(name: "Box", ssh: try SSHTarget(host: "box")))
        list.add(SavedConnection(name: "Far", endpoint: try Endpoint(address: "https://far/")))
        list.select(far.id)
        list = open()
        #expect(list.selected.name == "Far" && list.all.count == 3)
        list.remove(far.id)
        list.remove(list.local.id)
        #expect(list.all.count == 3)
        list.setLocal(port: 6000)
        list.select(list.local.id)
        list.remove(far.id)
        #expect(open().all.map(\.name) == ["This Mac", "Box"] && open().selected.id == "127.0.0.1:6000")
    }

    @Test func logWordsKeepAddressesAndSSHOutputOut() {
        let cases: [ConnectError] = [
            .notRunning("10.0.0.5:4648"),
            .notReachable("box.example.com:4648"),
            .tokenRefused,
            .passwordNeeded("Wrong password."),
            .daemonTooOld,
            .approvalNeeded("dev-secret-id"),
            .unexpected("ssh: Permission denied (publickey) on homelab"),
        ]
        for error in cases {
            let word = error.logWord
            #expect(!word.isEmpty)
            for forbidden in ["10.0.0.5", "box.example.com", "4648", "dev-secret-id", "ssh", "Permission denied", "homelab"] {
                #expect(!word.contains(forbidden))
            }
        }
    }

    @Test func aRemoteURLDaemonWithoutAPasswordSaysSoInsteadOfAskingForOne() async throws {
        let remote = SavedConnection(name: "Far", endpoint: try Endpoint(address: "http://192.0.2.1:4648"))
        let open = DaemonLink(
            remote,
            helper: nil,
            tokens: TokenSource(),
            sshProgram: "/usr/bin/ssh",
            probe: { _ in DaemonProbe(isDaemon: true, version: "1.0.0", needsPassword: false) },
            socket: { _, _, _ in FakeTransport() }
        )
        await #expect(throws: ConnectError.unexpected(DaemonProbe.noPasswordMessage)) { _ = try await open.connect() }

        let locked = DaemonLink(
            remote,
            helper: nil,
            tokens: TokenSource(),
            sshProgram: "/usr/bin/ssh",
            probe: { _ in DaemonProbe(isDaemon: true, version: "1.0.0", needsPassword: true) },
            socket: { _, _, _ in FakeTransport() }
        )
        await #expect(throws: ConnectError.passwordNeeded(nil)) { _ = try await locked.connect() }
    }
}

/// The helper is played by a shell script, or is the real one where it has been built.
struct RelayTests {
    private func helper(_ script: String, _ body: (RelayHelper) async throws -> Void) async throws {
        let folder = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: folder) }
        let program = folder.appendingPathComponent("link")
        // f KIND TEXT writes one frame of fewer than 256 bytes.
        try makeProgram(program, "#!/bin/sh\nf() { printf \"\\\\000\\\\000\\\\000\\\\$(printf %03o $((${#2} + 1)))%s%s\" \"$1\" \"$2\"; }\n\(script)\n")
        try await body(RelayHelper(program: program, folder: folder.appendingPathComponent("pairs")))
    }

    @Test func messagesGoThroughAndANewSessionEndsTheConnection() async throws {
        try await helper("""
        f s '{"state":"connecting","session":0}'; f s '{"state":"connected","session":1}'
        f m hello; f s '{"state":"reconnecting","session":1}'; f s '{"state":"connected","session":1}'
        dd bs=1 count=8 2>/dev/null | od -An -c | tr -d ' \\n' >&2
        f m again; f s '{"state":"connected","session":2}'; f m lost; sleep 5
        """) { helper in
            let transport = try await helper.connect("x", password: nil)
            #expect(try await transport.receive() == Data("hello".utf8), "a short loss does not show")
            try await transport.send("abc")
            #expect(try await transport.receive() == Data("again".utf8))
            await #expect { _ = try await transport.receive() } throws: { $0.localizedDescription.contains(#"\0\0\0004mabc"#) }
            transport.close()
        }
    }

    @Test func whatTheUserMustDoIsAnErrorOfItsOwn() async throws {
        for (state, expected) in [
            (#"{"state":"awaitingApproval","session":0,"device":"d1"}"#, ConnectError.approvalNeeded("d1")),
            (#"{"state":"passwordRequired","session":0}"#, .passwordNeeded(nil)),
            (#"{"state":"incorrectPassword","session":0}"#, .passwordNeeded("Wrong password.")),
        ] {
            try await helper("f s '\(state)'; sleep 5") { helper in
                await #expect(throws: expected) { _ = try await helper.connect("x", password: nil) }
            }
        }
        // The state from before the password arrived is not an answer to it.
        try await helper(#"f s '{"state":"passwordRequired","session":0}'; f s '{"state":"connected","session":1}'; sleep 5"#) { helper in
            try await helper.connect("x", password: "secret").close()
        }
        try await helper("echo 'no route' >&2; exit 1") { helper in
            await #expect { _ = try await helper.connect("x", password: nil) } throws: { $0.localizedDescription == "no route" }
            await #expect { _ = try await helper.read("https://r/#offer=x", saving: false) } throws: { $0.localizedDescription == "no route" }
        }
    }

    @Test(.enabled(if: ProcessInfo.processInfo.environment["SMIND_TEST_LINK"] != nil, "needs SMIND_TEST_LINK"))
    func theRealHelperRefusesABrokenLinkWithoutRepeatingIt() async throws {
        let folder = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: folder) }
        let helper = RelayHelper(program: URL(fileURLWithPath: ProcessInfo.processInfo.environment["SMIND_TEST_LINK"]!), folder: folder)
        for link in ["", "https://relay.example/#offer=secret"] {
            await #expect { _ = try await helper.read(link, saving: true) } throws: { !$0.localizedDescription.isEmpty && !$0.localizedDescription.contains("secret") }
        }
        await #expect { _ = try await helper.connect("relay:none", password: nil) } throws: { $0.localizedDescription.contains("not paired") }
    }
}

/// Real ways to a real daemon.
@Suite(.enabled(if: LiveDaemon.isAvailable, "needs SMIND_TEST_DAEMON and SMIND_TEST_AGENT"))
struct DaemonLinkTests {
    private struct None: Encodable, Sendable {}

    private func with(_ body: (LiveDaemon) async throws -> Void) async throws {
        let daemon = try LiveDaemon()
        defer { daemon.cleanUp() }
        try await body(daemon)
    }

    /// Asks something, and closes.
    private func works(_ link: DaemonLink) async throws {
        let client = try await link.connect()
        await client.start()
        let workspaces: [Workspace] = try await client.list("workspace.list", None())
        #expect(workspaces.isEmpty)
        await client.close()
    }

    /// Many small messages, faster than anybody reads them: a helper that drops one has to drop the connection.
    private func carriesABusyTerminal(_ link: DaemonLink, _ daemon: LiveDaemon) async throws {
        struct NewWorkspace: Encodable, Sendable { var path: String; var title = "demo"; var routingPolicy = "priority" }
        struct NewTask: Encodable, Sendable { var workspaceId: Int64; var title = "t" }
        struct ByTask: Encodable, Sendable { var taskId: Int64 }
        struct ByTerminal: Encodable, Sendable { var terminalId: String }
        struct Write: Encodable, Sendable { var terminalId: String; var data: String }
        struct Created: Decodable, Sendable { var terminalId: String }
        struct Output: Decodable { var data: Data }
        let client = try await link.connect()
        await client.start()
        let known: [Workspace] = try await client.list("workspace.list", None())
        let workspace: Workspace = if let first = known.first { first } else { try await client.call("workspace.create", NewWorkspace(path: daemon.repo.path)) }
        let task: TaskItem = try await client.call("task.create", NewTask(workspaceId: workspace.id))
        let shell: Created = try await client.call("terminal.create", ByTask(taskId: task.id))
        try await client.send("terminal.write", Write(
            terminalId: shell.terminalId, data: "sleep 1; i=0; while [ $i -lt 15000 ]; do echo line $i; i=$((i+1)); done; echo all-$((40+2))\r"
        ))
        var last = ""
        attach: while true {
            for try await event in await client.stream("terminal.attach", ByTerminal(terminalId: shell.terminalId)) {
                // The daemon left some out for a slow reader, and says so. Its own copy has the end.
                if event.name == "resync" { continue attach }
                guard event.name == "data" else { continue }
                // The app draws what it gets, and that takes a while.
                usleep(500)
                last = String((last + String(decoding: try event.decode(Output.self).data, as: UTF8.self)).suffix(200))
                if last.contains("all-42") { break attach }
            }
            break
        }
        #expect(last.contains("all-42"))
        let again: [Workspace] = try await client.list("workspace.list", None())
        #expect(again.count == 1, "the same connection still answers")
        await client.close()
    }

    @Test func aPasswordOpensASession() async throws {
        try await with { daemon in
            _ = try await daemon.command("set-password", "--password-stdin", input: "correct horse battery")
            try await daemon.start()
            let probe = try await DaemonProbe.ask(daemon.endpoint)
            #expect(probe.isDaemon && probe.needsPassword && probe.version != nil)
            let link = daemon.link(SavedConnection(name: "", endpoint: daemon.endpoint))
            await #expect(throws: ConnectError.passwordNeeded(nil)) { _ = try await link.connect() }
            await #expect(throws: ConnectError.passwordNeeded("Wrong password.")) { try await link.logIn("nope") }
            try await link.logIn("correct horse battery")
            try await works(link)
            await link.forgetLogin()
            await #expect(throws: ConnectError.passwordNeeded(nil)) { _ = try await link.connect() }
            // This Mac's own user needs no password.
            try await works(daemon.link(SavedConnection(local: daemon.endpoint.port)))
        }
    }

    /// Plays ssh: checks its arguments and carries bytes between the two ports.
    private static let ssh = #"""
    #!/usr/bin/env perl
    use strict; use IO::Socket::INET; use IO::Select;
    my ($map) = grep { /^127/ } @ARGV; my $host = $ARGV[-1];
    if ($host eq 'locked') { print STDERR "Permission denied (publickey).\n"; exit 255 }
    my (undef, $local, undef, $far) = split /:/, $map;
    my $listen = IO::Socket::INET->new(LocalAddr => '127.0.0.1', LocalPort => $local, Listen => 9, ReuseAddr => 1) or die;
    my $all = IO::Select->new($listen); my %peer;
    while (my @ready = $all->can_read) { for my $s (@ready) {
        if ($s == $listen) {
            my $a = $listen->accept; my $b = IO::Socket::INET->new(PeerAddr => '127.0.0.1', PeerPort => $far) or next;
            ($peer{$a}, $peer{$b}) = ($b, $a); $all->add($a, $b);
        } elsif (my $p = $peer{$s}) {
            if (sysread $s, my $bytes, 65536) { syswrite $p, $bytes } else { $all->remove($s, $p); delete @peer{$s, $p}; close $s; close $p }
        }
    } }
    """#

    @Test func sshCarriesTheConnection() async throws {
        try await with { daemon in
            let program = daemon.root.appendingPathComponent("ssh")
            try makeProgram(program, Self.ssh)
            try await daemon.start()
            let link = daemon.link(SavedConnection(name: "", ssh: try SSHTarget(host: "box", daemonPort: String(daemon.endpoint.port))), ssh: program.path)
            try await works(link)
            try await works(link)
            await link.close()
            try await works(link)
            await link.close()
            let locked = daemon.link(SavedConnection(name: "", ssh: try SSHTarget(host: "locked")), ssh: program.path)
            await #expect(throws: ConnectError.unexpected("ssh: Permission denied (publickey).")) { _ = try await locked.connect() }
        }
    }

    @Test(.enabled(if: ProcessInfo.processInfo.environment["SMIND_TEST_LINK"] != nil, "needs SMIND_TEST_LINK"))
    func aRelayCarriesTheConnection() async throws {
        try await with { daemon in
            let relay = daemon.root.appendingPathComponent("relay")
            try FileManager.default.createDirectory(at: relay, withIntermediateDirectories: true)
            let port = Int.random(in: 10000...19000)
            let made = try await daemon.command("relay", "host", "new", "h1", home: relay)
            var address = try #require(made.split(whereSeparator: \.isWhitespace).first { $0.hasPrefix("relay://") }.map(String.init))
            // It names the default port. This relay listens on one of its own.
            let host = try #require(address.range(of: #"//[^/]+/"#, options: .regularExpression))
            address.replaceSubrange(host, with: "//127.0.0.1:\(port)/")
            let log = daemon.root.appendingPathComponent("relay.log")
            try daemon.startBeside(["relay", "--listen", "127.0.0.1:\(port)", "--grpc-web-listen", "127.0.0.1:\(port + 1)"], home: relay, log: log)
            var pin: Range<String.Index>?, said = ""
            for _ in 0..<300 where pin == nil {
                try await Task.sleep(for: .milliseconds(50))
                said = (try? String(contentsOf: log, encoding: .utf8)) ?? ""
                pin = said.range(of: "[0-9a-f]{64}", options: .regularExpression)
            }
            let joined = try await daemon.command("relay", "connect", "--fingerprint", String(said[try #require(pin, Comment(rawValue: said))]), address)
            try #require(joined.contains("connected to relay"), Comment(rawValue: joined))
            _ = try await daemon.command("set-password", "--password-stdin", input: "correct horse battery")
            try await daemon.start()
            let offer = try await daemon.command("relay", "offer", "--desktop")
            let pairing = try #require(offer.split(whereSeparator: \.isWhitespace).first { RelayHelper.isPairingLink(String($0)) }.map(String.init))
            let helper = RelayHelper(program: URL(fileURLWithPath: ProcessInfo.processInfo.environment["SMIND_TEST_LINK"]!), folder: daemon.root.appendingPathComponent("pairs"))
            #expect(try await helper.read(pairing, saving: false).known == "new")
            let saved = try await helper.read(pairing, saving: true)
            #expect(saved.host == "h1" && saved.pinned)
            #expect(try await helper.read(pairing, saving: false).known == "same")

            let link = daemon.link(SavedConnection(id: saved.id, name: "Far", kind: .relay(host: saved.host)), helper: helper)
            await #expect(throws: ConnectError.passwordNeeded(nil)) { _ = try await link.connect() }
            try await link.logIn("correct horse battery")
            try await works(link)
            for attempt in 1... {
                do {
                    try await carriesABusyTerminal(link, daemon)
                    break
                } catch let error as ConnectionClosedError where error.reason.contains("frame counter") && attempt < 4 {
                    // The relay itself drops frames of a device that is slower than the daemon (200 at most wait there).
                    // On a machine this busy that can happen, and the app connects again.
                }
            }
            try await helper.forget(saved.id)
            await #expect(throws: ConnectError.self) { _ = try await link.connect() }
        }
    }
}
