import Foundation
import Observation

/// The temporary files that agents wrote for tasks, outside of their worktrees.
public struct ScratchUsage: Decodable, Equatable, Sendable {
    public var totalBytes: Int64
    public var totalFiles: Int
    /// Folders, one for each task.
    public var dirs: Int
    /// Those of closed or unknown tasks.
    public var reclaimableDirs: Int
    public var reclaimableBytes: Int64
}

/// What the daemon can still read of the sessions that agents keep for its runs.
public struct SessionCheck: Decodable, Equatable, Sendable {
    public var runs, withRef, readable, tooLarge, gone, checked: Int

    public var rows: [(name: String, count: Int)] {
        [("Finished runs", runs), ("With an agent's session", withRef), ("Checked", checked), ("Readable", readable), ("Too large to read", tooLarge), ("No longer on disk", gone)]
    }
}

public struct DaemonInfo: Decodable, Equatable, Sendable {
    public var version: String
    public var commit: String?
    public var platform: String?
    public var startedAt: Date?

    /// Set when the app and the daemon are of different releases.
    public func difference(from app: String) -> String? {
        let own = DaemonVersion(app), daemon = DaemonVersion(version)
        if daemon.isOlder(than: own) { return "The daemon is older than this app (\(own.text))." }
        if own.isOlder(than: daemon) { return "The daemon is newer than this app (\(own.text))." }
        return nil
    }
}

/// A test notification to one paired phone.
public struct PhonePush: Decodable, Equatable, Identifiable, Sendable {
    public var deviceId: String
    public var sent: Bool
    public var error: String?
    public var id: String { deviceId }

    public var text: String {
        switch error ?? "" {
        case _ where sent: "Sent"
        case "": "Not sent"
        case "not_registered": "This phone is not registered for notifications any more."
        case "not_approved": "This phone is not approved."
        case "seal_failed": "The notification could not be encrypted for this phone."
        case "send_failed": "The push service did not accept the notification."
        case "DeviceNotRegistered": "The push service no longer knows this phone."
        case let code: "The push service refused it (\(code))."
        }
    }
}

/// A phone or browser that reaches the daemon through a relay.
public struct PairedDevice: Decodable, Equatable, Identifiable, Sendable {
    public var id: String
    public var label: String
    public var state: String
    public var push: Bool?
    public var connected: Bool?
    public var lastSeen: Date?
    /// The web app says so in its name.
    public var isBrowser: Bool { label.trimmingCharacters(in: .whitespaces).hasPrefix("Web · ") }
    public var name: String {
        let name = label.trimmingCharacters(in: .whitespaces)
        return name.isEmpty ? "Unnamed device" : name
    }

    enum CodingKeys: String, CodingKey { case id = "device_id", label, state, push, connected, lastSeen = "last_seen" }
}

/// Small jobs around the daemon that the settings show: its scratch files, its sessions, a test of push notifications.
@MainActor
@Observable
public final class DaemonCare: DaemonModel {
    public private(set) var info: DaemonInfo?
    public private(set) var scratch: ScratchUsage?
    /// What the last clean-up freed.
    public private(set) var freed: String?
    public private(set) var sessions: SessionCheck?
    public private(set) var devices: [PairedDevice]?
    public private(set) var pushes: [PhonePush]?

    public enum Job: Hashable, Sendable { case scratch, clean, sessions, push }
    public private(set) var busy: Set<Job> = []
    public private(set) var errors: [Job: String] = [:]

    @ObservationIgnored private var client: RPCClient?

    public init() {}

    public func connected(_ client: RPCClient) {
        self.client = client
        busy = []
        Task {
            let info: DaemonInfo? = try? await client.call("daemon.info", NoParams())
            if client === self.client { self.info = info }
        }
    }

    public func disconnected() {
        client = nil
        busy = []
    }

    public func forgetDaemon() {
        (info, scratch, freed, sessions, devices, pushes, errors) = (nil, nil, nil, nil, nil, nil, [:])
    }

    /// One job of a kind at a time. An answer of a daemon that this app has left is dropped.
    /// Runs in its own task so cancelling a view's `.task` does not abort the RPC or leave the page empty.
    private func run(_ job: Job, _ work: @escaping @MainActor (RPCClient) async throws -> Void) async {
        guard let client, busy.insert(job).inserted else { return }
        errors[job] = nil
        let task = Task { @MainActor in
            do { try await work(client) } catch is CancellationError {
            } catch {
                if client === self.client, !Task.isCancelled {
                    errors[job] = (error as? RPCError)?.code == "forbidden" ? "Only the daemon's own machine can do this." : error.localizedDescription
                }
            }
            if client === self.client { busy.remove(job) }
        }
        await task.value
    }

    private func read(_ client: RPCClient) async throws {
        let usage: ScratchUsage = try await client.call("scratch.usage", NoParams())
        if client === self.client { scratch = usage }
    }

    public func readScratch() async { await run(.scratch) { try await self.read($0) } }

    /// Deletes the scratch folders of closed tasks. The daemon passes over one that a run still uses, without a word.
    public func cleanScratch() async {
        struct Reply: Decodable, Sendable { var files: Int; var bytes: Int64 }
        freed = nil
        await run(.clean) { client in
            let reply: Reply = try await client.call("scratch.clean", NoParams())
            try await self.read(client)
            guard client === self.client else { return }
            let kept = self.scratch?.reclaimableDirs ?? 0
            self.freed = (reply.files == 0 && reply.bytes == 0 ? "Nothing to clean up." : "Freed \(Self.size(reply.bytes)).")
                + (kept == 0 ? "" : kept == 1 ? " One folder stays while a run uses it." : " \(kept) folders stay while runs use them.")
        }
    }

    public func checkSessions() async {
        await run(.sessions) { client in
            let found: SessionCheck = try await client.call("doctor.sessions", NoParams())
            if client === self.client { self.sessions = found }
        }
    }

    /// Phones that get notifications. Unknown on a daemon without a relay, and to one who reaches it through a relay.
    public func readDevices() async {
        struct Reply: Decodable, Sendable { var devices: [PairedDevice]? }
        guard let client else { return }
        let reply: Reply? = try? await client.call("relay.device.list", NoParams())
        if client === self.client { devices = reply.map { $0.devices ?? [] } }
    }

    public func testPush() async {
        struct Reply: Decodable, Sendable { var results: [PhonePush]? }
        pushes = nil
        await run(.push) { client in
            let reply: Reply = try await client.call("push.test", NoParams())
            if client === self.client { self.pushes = reply.results ?? [] }
        }
    }

    public nonisolated static func size(_ bytes: Int64) -> String {
        bytes <= 0 ? "0 KB" : ByteCountFormatter.string(fromByteCount: bytes, countStyle: .file)
    }
}
