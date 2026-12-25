import Foundation

/// Starts a task, or sends a prompt to a chat, when something happens.
public struct Automation: Decodable, Identifiable, Equatable, Sendable {
    /// All that a client writes. Fields that no form shows are sent back as they came.
    public struct Definition: Codable, Equatable, Sendable {
        public struct Signal: Codable, Equatable, Sendable {
            public var kind = "cron"
            public var cron, workflow, branch: String?
            public var conclusions, eventKinds, prEvents: [String]?
        }
        public struct Template: Codable, Equatable, Sendable {
            public var profileId: Int64 = 0
            public var model = ""
            public var mode = "default"
            public var autoAccept: Bool?
            public var titleTemplate = ""
            public var promptTemplate = ""
            /// Zero stands for the daemon's own value, here and below.
            public var budgetUsd = 0.0
            public var maxRunMinutes = 0
            public var baseRef, worktree: String?
            public var workflowId: Int64?
        }
        public struct Rails: Codable, Equatable, Sendable {
            public var maxRunsPerHour = 0
            public var dedupeWindowMinutes: Int?
            public var pauseAfterFailures = 0
            public var memoryEnabled = true
            public var memoryMaxBytes = 0
            public var pollMinutes: Int?
            public var archiveWhenDone: Bool? = true
        }
        public struct Target: Codable, Equatable, Sendable { public var taskId, chatId: Int64 }

        public var name = ""
        public var workspaceId: Int64 = 0
        public var signal = Signal()
        public var template = Template()
        public var rails = Rails()
        /// The chat that gets the prompt. Without one a new task starts.
        public var target: Target?

        public init() {}
    }

    public enum State: Sendable { case active, paused, off }

    public static let conclusions = ["failure", "cancelled", "timed_out"]
    public static let placeholders = ["repo", "workflow", "branch", "headSha", "runId", "runUrl", "conclusion", "event", "scheduledAt", "firedAt", "catchup"]

    public var id: Int64
    public var definition: Definition
    public var enabled: Bool
    public var status: String
    public var pausedReason: String?
    public var budgetBlocked: Bool
    public var lastFiredAt, nextRunAt: Date?
    public var memoryEnabled: Bool

    enum CodingKeys: String, CodingKey { case id, enabled, status, pausedReason, budgetBlocked, lastFiredAt, nextRunAt, memoryEnabled }

    public init(from decoder: any Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        definition = try Definition(from: decoder)
        id = try c.decode(Int64.self, forKey: .id)
        enabled = try c.decode(Bool.self, forKey: .enabled)
        status = try c.decodeIfPresent(String.self, forKey: .status) ?? ""
        pausedReason = try c.decodeIfPresent(String.self, forKey: .pausedReason)
        budgetBlocked = try c.decodeIfPresent(Bool.self, forKey: .budgetBlocked) ?? false
        lastFiredAt = try c.decodeIfPresent(Date.self, forKey: .lastFiredAt)
        nextRunAt = try c.decodeIfPresent(Date.self, forKey: .nextRunAt)
        memoryEnabled = try c.decodeIfPresent(Bool.self, forKey: .memoryEnabled) ?? false
    }

    /// Paused counts also for one that is off: turning it on alone does not start it again.
    public var state: State { status == "paused" ? .paused : enabled ? .active : .off }
    public var isFollowUp: Bool { definition.signal.kind == "github.pr" }

    public var trigger: String {
        let signal = definition.signal
        return switch signal.kind {
        case "cron": "On the schedule \(signal.cron ?? ""), UTC"
        case "github.workflow_run": "When \(signal.workflow ?? "a workflow") ends badly on \(signal.branch ?? "develop")"
        case "github.pr": "When a watched pull request changes"
        case "smind.event": "On \((signal.eventKinds ?? []).joined(separator: ", "))"
        default: signal.kind
        }
    }
}

extension Automation.Definition {
    /// Why it cannot be saved, or nil.
    public var problem: String? {
        if !name.contains(where: { !$0.isWhitespace }) { return "It needs a name." }
        if workspaceId == 0 { return "Choose a project." }
        if signal.kind == "cron" {
            do { if try Cron(signal.cron ?? "").next(1).isEmpty { return "This schedule never comes." } } catch { return error.localizedDescription }
        }
        if signal.kind == "github.workflow_run" {
            if (signal.workflow ?? "").allSatisfy(\.isWhitespace) { return "Name the workflow." }
            if (signal.branch ?? "").allSatisfy(\.isWhitespace) { return "Name the branch." }
            if signal.conclusions?.isEmpty != false { return "Choose which results start it." }
        }
        if signal.kind == "github.pr", signal.prEvents?.isEmpty == true { return "Choose what starts it." }
        // A follow-up runs with the settings of its chat, a workflow with those of its steps.
        if target == nil, template.workflowId == nil {
            if template.profileId == 0 { return "Choose a profile." }
            if template.model.allSatisfy(\.isWhitespace) { return "Name the model. Automations do not take a provider's default." }
        }
        if template.titleTemplate.allSatisfy(\.isWhitespace) { return "It needs a title for its tasks." }
        if template.promptTemplate.allSatisfy(\.isWhitespace), template.workflowId == nil { return "It needs a prompt." }
        return nil
    }

    /// Only what belongs to the chosen signal goes along.
    public mutating func choose(signal kind: String) {
        guard kind != signal.kind else { return }
        signal = .init(kind: kind)
        if kind == "github.workflow_run" { (signal.branch, signal.conclusions) = ("develop", ["failure"]) }
    }
}

/// What becomes of a pull request that is watched.
public enum FollowUp {
    public static let events = [
        ("check_failed", "Checks failed"), ("check_passed", "Checks passed"), ("review", "Review"), ("comment", "Comment"),
        ("conflict", "Merge conflict"), ("merged", "Merged"), ("closed", "Closed"),
    ]
    public static let usual = ["check_failed", "review", "comment", "conflict"]
    public static let placeholders = ["prNumber", "prUrl", "event", "checks", "reviewState", "repo", "headSha"]
    /// The daemon takes no more in an hour.
    public static let mostRuns = 4
    static let prompt = """
    Pull request #{{signal.prNumber}} ({{signal.prUrl}}) changed: {{signal.event}}.
    Checks: {{signal.checks}}. Review: {{signal.reviewState}}.
    Look at what changed and fix what is yours to fix; push to the PR's branch.
    """

    public static func definition(for task: Int64, in workspace: Int64, chat: Int64, pr: Int) -> Automation.Definition {
        var one = Automation.Definition()
        (one.name, one.workspaceId, one.target) = ("PR \(pr) follow-up", workspace, .init(taskId: task, chatId: chat))
        one.signal = .init(kind: "github.pr")
        one.template.mode = ""
        (one.template.titleTemplate, one.template.promptTemplate) = ("PR #\(pr) follow-up", prompt)
        (one.rails.memoryEnabled, one.rails.archiveWhenDone) = (false, nil)
        return one
    }
}

/// What became of one signal.
public struct AutomationEvent: Decodable, Identifiable, Equatable, Sendable {
    public static let decisions = ["fire", "deduped", "capped", "paused", "missed", "failed"]

    public var id: Int64
    public var decision: String
    public var reason, runId, outcome, note: String?
    public var manual, catchup: Bool?
    public var taskId: Int64?
    public var createdAt: Date

    public static func title(of decision: String) -> String {
        switch decision {
        case "fire": "Started"
        case "deduped": "Same as before"
        case "capped": "Over the limit"
        case "paused": "Paused"
        case "missed": "Missed"
        case "failed": "Failed"
        default: decision
        }
    }

    /// The answer to one that was started by hand. Anything but a start is a refusal.
    public var answer: String {
        decision == "fire" ? "Started a task." : "Not started: \(Self.title(of: decision).lowercased())\(reason.flatMap { $0.isEmpty ? nil : " (\($0))" } ?? "")."
    }
}

public struct AutomationList: Decodable, Equatable, Sendable {
    /// The daemon runs none while this is off.
    public var enabled: Bool
    public var paused: Bool
    public var automations: [Automation]
}

public struct AutomationSettings: Sendable {
    static let page = 25
    private struct None: Encodable, Sendable {}
    private struct ID: Encodable, Sendable { var id: Int64 }
    let client: RPCClient

    public init(_ client: RPCClient) { self.client = client }

    public func list() async throws -> AutomationList { try await client.call("automation.list", None()) }

    /// A new one is off until it is turned on.
    @discardableResult
    public func save(_ definition: Automation.Definition, as id: Int64?) async throws -> Automation {
        struct Update: Encodable, Sendable {
            var id: Int64
            var definition: Automation.Definition
            enum CodingKeys: CodingKey { case id }
            func encode(to encoder: any Encoder) throws {
                try definition.encode(to: encoder)
                var c = encoder.container(keyedBy: CodingKeys.self)
                try c.encode(id, forKey: .id)
            }
        }
        var definition = definition
        definition.name = definition.name.trimmingCharacters(in: .whitespaces)
        definition.template.model = definition.template.model.trimmingCharacters(in: .whitespaces)
        if let id { return try await client.call("automation.update", Update(id: id, definition: definition)) }
        return try await client.call("automation.create", definition)
    }

    public func turn(_ id: Int64, on: Bool) async throws { try await client.send(on ? "automation.enable" : "automation.disable", ID(id: id)) }
    public func resume(_ id: Int64) async throws { try await client.send("automation.resume", ID(id: id)) }
    public func delete(_ id: Int64) async throws { try await client.send("automation.delete", ID(id: id)) }
    public func fire(_ id: Int64) async throws -> AutomationEvent { try await client.call("automation.fire", ID(id: id)) }

    /// The newest first, or those before one that is known. A short answer is the last.
    public func history(of id: Int64, before: Int64? = nil) async throws -> (events: [AutomationEvent], isEnd: Bool) {
        struct Params: Encodable, Sendable { var id: Int64; var limit: Int; var before: Int64? }
        struct Reply: Decodable, Sendable { var rows: [AutomationEvent]? }
        let rows = try await client.call("automation.audit", Params(id: id, limit: Self.page, before: before), as: Reply.self).rows ?? []
        return (rows, rows.count < Self.page)
    }

    /// What its agent noted for the next time.
    public func memory(of id: Int64) async throws -> String {
        struct Reply: Decodable, Sendable { var memory: String? }
        return try await client.call("automation.memory.get", ID(id: id), as: Reply.self).memory ?? ""
    }
    public func clearMemory(of id: Int64) async throws { try await client.send("automation.memory.clear", ID(id: id)) }
}
