import Foundation

/// Another computer with its own daemon that is paired with this one, so that tasks can run there.
public struct FleetHost: Decodable, Identifiable, Equatable, Sendable {
    /// What a paired computer may do here.
    public struct Grant: Codable, Equatable, Sendable {
        public struct Scope: Codable, Equatable, Sendable {
            public var all: Bool?
            public var ids: [Int64]?
        }
        public enum Op: String, CaseIterable, Sendable {
            case create, send, stop, project
            public var title: String {
                switch self {
                case .create: "Make tasks"
                case .send: "Send messages"
                case .stop: "Stop runs"
                case .project: "Make projects"
                }
            }
        }

        public var ops: [String]
        var workspacesRead: Scope?
        public var workspacesWrite: [Int64]?
        var providers: [String]?
        public var maxLiveAgents: Int
        public var maxWallSeconds: Int
        public var maxCostUsd: Double
        var permissionMode: String?
        public var projectRoots: [String]?

        public func allows(_ op: Op) -> Bool { ops.contains(op.rawValue) }
        public mutating func set(_ op: Op, _ isOn: Bool) {
            ops.removeAll { $0 == op.rawValue }
            if isOn { ops.append(op.rawValue) } else if op == .project { projectRoots = nil }
        }
        public func mayWrite(in project: Int64) -> Bool { workspacesWrite?.contains(project) == true }
        public mutating func set(project: Int64, _ isOn: Bool) {
            workspacesWrite = (workspacesWrite ?? []).filter { $0 != project } + (isOn ? [project] : [])
        }

        /// Why it cannot be saved like this.
        public var problem: String? {
            if [Op.create, .send, .stop].contains(where: allows), workspacesWrite?.isEmpty != false { return "Choose a project that it may work in, or turn off making tasks, messages and stopping." }
            if allows(.project) {
                guard let roots = projectRoots, !roots.isEmpty else { return "Name a folder for new projects, or turn off making projects." }
                if let odd = roots.first(where: { !$0.hasPrefix("/") && !$0.contains(":\\") }) { return "\(odd) is not a whole path." }
            }
            return maxLiveAgents < 0 || maxWallSeconds < 0 || maxCostUsd < 0 ? "A limit cannot be below zero." : nil
        }

        public var summary: String {
            let own = Op.allCases.filter(allows).map(\.title)
            if own.isEmpty { return "It may only read projects, tasks and the state of runs." }
            let limits = ["\(maxLiveAgents) \(maxLiveAgents == 1 ? "agent" : "agents") at once", "\(maxWallSeconds / 60) min per run", "\(maxCostUsd.dollars) in 24 hours"]
            return "\(own.joined(separator: ", ")). At most \(limits.joined(separator: ", "))"
        }

        /// One folder per line.
        public static func roots(_ text: String) -> [String] {
            var seen = Set<String>()
            return text.split(whereSeparator: \.isNewline).map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty && seen.insert($0).inserted }
        }
    }
    public struct Inbound: Decodable, Equatable, Sendable {
        public var enabled: Bool
        public var grant: Grant
    }

    public var hostId: String
    public var alias: String
    public var label: String?
    /// pending, approved or revoked.
    public var state: String
    public var labels: [String: String]?
    /// The user of this daemon has to say yes.
    public var pendingApproval: Bool
    public var link: String
    public var linkCode: String?
    public var linkGuidance: String?
    public var outboundEnabled: Bool
    public var inbound: Inbound
    /// Six digits that both computers show.
    public var sas: String?
    public var id: String { hostId }

    public var isApproved: Bool { state == "approved" }
    public var isPending: Bool { state == "pending" }
    public var linkTitle: String {
        if isPending { return pendingApproval ? "Waits for your yes" : "Waits for a yes on \(alias)" }
        if state == "revoked" { return "Revoked" }
        return ["active": "Connected", "connecting": "Connecting", "down": "Not reachable", "refused": "Refused", "peer_disabled": "Turned off over there", "disabled": "Off", "revoked": "Revoked"][link] ?? link
    }
    public var linkTrouble: String? { link == "refused" ? [linkGuidance, linkCode].compactMap { $0 }.first { !$0.isEmpty } ?? "The other computer refused the link." : nil }
    public var code: String? { sas.map(Self.spaced) }

    static func spaced(_ digits: String) -> String { digits.count == 6 ? "\(digits.prefix(3)) \(digits.suffix(3))" : digits }

    /// What was typed is what both computers show.
    public func isCode(_ typed: String) -> Bool { sas?.isEmpty == false && typed.filter { !$0.isWhitespace } == sas }
}

/// One exchange with a paired computer. It never holds the text of a request.
public struct FleetEvent: Decodable, Identifiable, Equatable, Sendable {
    public var id: Int64
    public var time: Date
    public var direction: String
    public var method: String
    public var decision: String
    public var code: String?
    public var summary: String?
    public var isIncoming: Bool { direction == "in" }
    public var result: String { decision + (code.flatMap { $0.isEmpty ? nil : ", \($0)" } ?? "") }
}

/// Words that the user gives a computer, to choose it by. They stay on this daemon.
public struct FleetLabels: Equatable, Sendable {
    public struct Row: Equatable, Identifiable, Sendable {
        public var id = UUID()
        public var key = "", value = ""
        public init() {}
        init(_ key: String, _ value: String) { (self.key, self.value) = (key, value) }
    }
    public static let most = 16
    public var rows: [Row]
    let saved: [String: String]

    public init(_ labels: [String: String]?) {
        saved = labels ?? [:]
        rows = saved.sorted { $0.key < $1.key }.map { Row($0.key, $0.value) }
    }

    /// The daemon's rules.
    public var problem: String? {
        var seen = Set<String>()
        for row in rows {
            if row.key.wholeMatch(of: /[a-z][a-z0-9._-]{0,31}/) == nil { return row.key.isEmpty ? "A label needs a name." : "“\(row.key)” can have small letters, digits, dots, dashes and underscores, and starts with a letter." }
            if ["secret", "token", "passw", "apikey", "credential"].contains(where: row.key.contains) { return "“\(row.key)” sounds like a secret. Labels are for choosing a computer." }
            if row.value.wholeMatch(of: /[a-z0-9][a-z0-9._+-]{0,31}/) == nil { return row.value.isEmpty ? "“\(row.key)” needs a value." : "“\(row.value)” can have small letters, digits, dots, dashes, underscores and plus signs." }
            if !seen.insert(row.key).inserted { return "“\(row.key)” is there twice." }
        }
        return rows.count > Self.most ? "At most \(Self.most) labels." : nil
    }

    public var change: (set: [String: String], remove: [String]) {
        let now = Dictionary(rows.map { ($0.key, $0.value) }) { $1 }
        return (now.filter { saved[$0.key] != $0.value }, saved.keys.filter { now[$0] == nil }.sorted())
    }
    public var isChanged: Bool { !change.set.isEmpty || !change.remove.isEmpty }
}

/// Paired computers on the daemon.
@MainActor
public struct Fleet {
    let client: RPCClient
    public init(_ client: RPCClient) { self.client = client }

    private struct Ref: Encodable, Sendable { var hostId: String }
    private struct Answer: Decodable, Sendable { var host: FleetHost? }

    public struct Invite: Decodable, Equatable, Sendable {
        public var invite: String
        public var expiresAt: Date
    }
    static let minutes = 10

    /// Nil while the daemon runs without fleet. Its methods are not there then.
    public func hosts() async throws -> [FleetHost]? {
        struct List: Decodable, Sendable { var hosts: [FleetHost]? }
        do { return try await client.call("fleet.host.list", NoParams(), as: List.self).hosts ?? [] } catch let error as RPCError where error.isUnknownMethod { return nil }
    }

    public func invite(addresses: [String]? = nil) async throws -> Invite {
        struct Window: Encodable, Sendable { var window: String; var addresses: [String]? }
        return try await client.call("fleet.host.invite", Window(window: "\(Self.minutes)m", addresses: addresses))
    }

    /// Nil when the name is fine or empty.
    public nonisolated static func problem(alias: String) -> String? {
        alias.isEmpty || alias.wholeMatch(of: /[a-z][a-z0-9-]{0,31}/) != nil ? nil : "Use small letters, digits and dashes, and start with a letter."
    }

    /// With the password of the daemon that made the invite, which every daemon that others can reach has.
    public func add(_ invite: String, alias: String, password: String, allowsCleartext: Bool) async throws -> FleetHost? {
        struct Addition: Encodable, Sendable { var invite: String; var alias, password: String?; var allowCleartext: Bool? }
        let answer: Answer = try await client.call("fleet.host.add", Addition(invite: invite.trimmingCharacters(in: .whitespacesAndNewlines), alias: alias.isEmpty ? nil : alias, password: password.isEmpty ? nil : password, allowCleartext: allowsCleartext ? true : nil))
        return answer.host
    }

    public func approve(_ host: FleetHost, code: String, grant: FleetHost.Grant) async throws {
        struct Approval: Encodable, Sendable { var hostId, sas: String; var grant: FleetHost.Grant }
        try await client.send("fleet.host.approve", Approval(hostId: host.id, sas: code.filter { !$0.isWhitespace }, grant: grant))
    }

    public func setGrant(_ grant: FleetHost.Grant, for host: String) async throws {
        struct Change: Encodable, Sendable { var hostId: String; var grant: FleetHost.Grant }
        try await client.send("fleet.host.grant", Change(hostId: host, grant: grant))
    }

    public func setLabels(_ labels: FleetLabels, for host: String) async throws {
        struct Change: Encodable, Sendable { var hostId: String; var set: [String: String]; var remove: [String] }
        let change = labels.change
        try await client.send("fleet.host.labels", Change(hostId: host, set: change.set, remove: change.remove))
    }

    public enum Action: String, Sendable { case reject, revoke, remove = "rm", letIn = "enable_reverse", shutOut = "disable_reverse" }
    public func act(_ action: Action, on host: String) async throws { try await client.send("fleet.host.\(action.rawValue)", Ref(hostId: host)) }

    public nonisolated static let shownEvents = 20
    public func events(of host: String) async throws -> [FleetEvent] {
        struct Of: Encodable, Sendable { var hostId: String; var limit = Fleet.shownEvents }
        struct Rows: Decodable, Sendable { var rows: [FleetEvent]? }
        return try await client.call("fleet.host.audit", Of(hostId: host), as: Rows.self).rows ?? []
    }
}

private extension Double {
    /// Cents, or more digits for less than one.
    var dollars: String { String(format: self > 0 && self < 0.01 ? "$%.4f" : "$%.2f", max(0, self)) }
}
