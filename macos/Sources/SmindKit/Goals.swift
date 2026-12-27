import Foundation

/// An outcome that the user wants, with how to tell, until when, and for how much.
public struct Goal: Decodable, Identifiable, Equatable, Sendable {
    public enum Autonomy: String, CaseIterable, Codable, Sendable {
        case l0 = "L0", l1 = "L1", l2 = "L2", l3 = "L3"
        public var text: String {
            switch self {
            case .l0: "You hand out the work. Agents make no plans."
            case .l1: "An agent plans, and you approve each plan before work starts."
            case .l2: "Like L1. The daemon also acts by your rules on its own, such as merging validated work."
            case .l3: "Like L2. An agent also plans anew within the budget and only reports."
            }
        }
    }

    public var id: Int64
    public var parentId: Int64?
    public var title: String
    public var pack, criteria: String?
    public var deadline: Date?
    public var budgetUsd: Double?
    public var weight: Int?
    public var autonomy: String?
    public var connections: [String]?
    public var state: String

    public var isDraft: Bool { state == "draft" }
    /// Nothing more happens to it.
    public var isOver: Bool { ["met", "missed", "stopped"].contains(state) }
    /// The states that the user can move it to, with the word for each.
    public var moves: [(state: String, title: String)] {
        switch state {
        case "draft": [("active", "Start"), ("stopped", "Discard…")]
        case "active": [("paused", "Pause"), ("stopped", "Stop…")]
        case "paused": [("active", "Resume"), ("stopped", "Stop…")]
        default: []
        }
    }

    /// What its agents may use, as `name=class`.
    public var grants: String {
        guard let connections, !connections.isEmpty else { return "None" }
        return connections.map { entry in
            let parts = entry.split(separator: "=", maxSplits: 1).map { $0.trimmingCharacters(in: .whitespaces) }
            return "\(parts.first ?? entry) (up to: \(Self.title(ofClass: parts.count > 1 ? parts[1] : "read").lowercased()))"
        }.joined(separator: ", ")
    }

    public static func title(ofClass name: String) -> String {
        switch name {
        case "send_private": "Send privately"
        default: name.prefix(1).uppercased() + name.dropFirst()
        }
    }
}

public struct GoalMeasure: Decodable, Equatable, Sendable {
    public var state: String
    public var value: Double?
    public var ranAt: Date
    public var text: String { (state == "pass" ? "Met" : state == "fail" ? "Not met" : state == "inconclusive" ? "Not clear" : state) + (value.map { ", value \($0.formatted())" } ?? "") }
}

public struct GoalSpend: Decodable, Equatable, Sendable {
    public var runs: Int
    public var reportedUsd, estimatedUsd: Double
    public var estimatedRuns, unpricedRuns: Int
    public var total: Double { reportedUsd + estimatedUsd }
}

public struct GoalSummary: Decodable, Equatable, Sendable {
    public var goalId: Int64
    public var spendUsd: Double
    public var usedPct: Double?
    public var level: String?
    public var criteria: GoalMeasure?
    public var openDecisions: Int
}

/// All that a goal's page shows. What an older daemon does not know is nil.
public struct GoalDetail: Decodable, Equatable, Sendable {
    public struct Ledger: Decodable, Equatable, Sendable {
        public struct Child: Decodable, Equatable, Sendable { public var goalId: Int64; public var total: GoalSpend }
        public var total: GoalSpend
        public var children: [Child]?
        public var usedPct: Double?

        public var text: String {
            var parts = [GoalDetail.spent(total.total, usedPct), total.runs == 1 ? "1 run" : "\(total.runs) runs"]
            if total.estimatedRuns > 0 { parts.append("\(GoalDetail.dollars(total.estimatedUsd)) of it estimated") }
            if total.unpricedRuns > 0 { parts.append("\(total.unpricedRuns) without a price") }
            return parts.joined(separator: ", ")
        }
    }
    public struct AutonomyChange: Decodable, Identifiable, Equatable, Sendable { public var id: Int64; public var from, to: String; public var changedAt: Date }
    public struct Decision: Decodable, Identifiable, Equatable, Sendable {
        public var id: Int64
        public var kind, question, state: String
        public var budgetUsd: Double?
        public var answer: String?
        public var answeredAt: Date?
        public var createdAt: Date
        public var isOpen: Bool { state == "open" }
        /// The same decision in the Inbox.
        public var inboxKey: String { "goal_decision:\(id)" }
    }
    public struct Link: Decodable, Identifiable, Equatable, Sendable { public var taskId: Int64; public var taskTitle: String?; public var linkedAt: Date; public var id: Int64 { taskId } }
    /// What became of one item of an approved plan.
    public struct PlanItem: Decodable, Identifiable, Equatable, Sendable {
        public var planId: Int64
        public var itemIndex: Int
        public var issueNumber: Int?
        public var issueUrl: String?
        public var taskId: Int64?
        public var linked: Bool?
        public var id: String { "\(planId) \(itemIndex)" }
        /// Only a web page: the address came from outside.
        public var page: URL? { issueUrl.flatMap { $0.hasPrefix("https://") ? URL(string: $0) : nil } }
    }
    public struct Pass: Decodable, Identifiable, Equatable, Sendable {
        public var id: Int64
        public var trigger, outcome: String
        public var reason, next: String?
        public var at: Date
        public var title: String {
            switch outcome {
            case "progress": "Progress"
            case "no_progress": "No progress"
            case "waiting": "Waits for you"
            case "idle": "No work yet"
            case "budget": "The budget is used up"
            case "deadline": "The deadline is over"
            case "stalled": "Paused: nothing moves"
            case "failures": "Paused: runs failed"
            default: outcome
            }
        }
    }
    public struct Outbound: Decodable, Identifiable, Equatable, Sendable {
        public var id: Int64
        public var seat: String?
        public var tool, `class`, outcome: String
        public var at: Date
        public var text: String {
            switch outcome {
            case "refused": "refused"
            case "drafted": "kept as a draft in the Inbox"
            case "asked": "asked"
            case "ran": "done by a standing rule, after the time to cancel"
            case "cancelled": "cancelled in time"
            default: outcome
            }
        }
    }
    public struct Draft: Decodable, Identifiable, Equatable, Sendable {
        public var id: Int64
        public var channel, target, subject, body, state: String
        public var createdAt: Date
        public var title: String {
            switch channel {
            case "github_issue": "Reply on an issue"
            case "github_discussion": "Reply in a discussion"
            case "docs_page": "Page of the docs"
            case "github_release": "Release notes"
            case "changelog": "Weekly changelog"
            case "docs_links": "Broken links in the docs"
            default: channel
            }
        }
    }
    public struct Evidence: Decodable, Equatable, Sendable {
        public var reviewedTasks, firstPassTasks: Int
        public var firstPassPct: Double?
        public var draftsApproved, draftsRejected: Int
        public var revertsMeasured: Bool
        public var mergedPrs, revertedPrs: Int?

        public var rows: [(title: String, text: String)] {
            let merged = mergedPrs ?? 0
            return [
                ("Right the first time", firstPassPct.map { "\(Int($0.rounded()))%, \(firstPassTasks) of \(reviewedTasks) reviewed tasks" } ?? "Nothing was reviewed yet"),
                ("Drafts", draftsApproved + draftsRejected == 0 ? "None answered yet" : "\(draftsApproved) approved as written, \(draftsRejected) rejected"),
                ("Taken back", !revertsMeasured ? "Not measured yet" : merged == 0 ? "No pull request was merged yet" : "\(revertedPrs ?? 0) of \(merged) merged pull requests"),
            ]
        }
    }

    public var goal: Goal
    public var children: [Goal]?
    public var autonomyChanges: [AutonomyChange]?
    public var decisions: [Decision]?
    public var spend: Ledger?
    public var links: [Link]?
    public var planItems: [PlanItem]?
    public var latestCriteria: GoalMeasure?
    public var passes: [Pass]?
    public var outbound: [Outbound]?
    public var drafts: [Draft]?
    public var evidence: Evidence?

    /// Items of a plan that the linked tasks do not show already.
    public var openItems: [PlanItem] {
        let known = Set((links ?? []).map(\.taskId))
        return (planItems ?? []).filter { $0.page != nil || $0.taskId.map { !known.contains($0) } == true }
    }

    public static func dollars(_ amount: Double) -> String { amount.formatted(.currency(code: "USD").locale(Locale(identifier: "en_US"))) }
    public static func spent(_ amount: Double, _ percent: Double?) -> String { dollars(amount) + " spent" + (percent.map { ", \(Int($0.rounded()))% of the budget" } ?? "") }
    public static func budget(_ amount: Double?) -> String { amount.map { "Budget \(dollars($0))" } ?? "No budget" }
}

/// A goal while it is being written, new or changed.
public struct GoalDraft: Equatable, Sendable {
    public var title = ""
    public var criteria = ""
    /// The whole day counts.
    public var deadline: Date?
    public var budget: Double?
    public var weight: Int?
    public var autonomy = Goal.Autonomy.l0

    /// What the draft was made from. A change is what differs from this, not from the goal as it is when the user
    /// saves: the goal may have been reloaded with other values by then, and those were never looked at.
    struct Origin: Equatable, Sendable {
        var title, criteria: String
        var deadline: Date?
        var budget: Double?
        var weight: Int?
        var autonomy: Goal.Autonomy
    }
    private(set) var origin: Origin?

    public init() {}
    public init(_ goal: Goal) {
        (title, criteria, deadline, budget, weight) = (goal.title, goal.criteria ?? "", goal.deadline, goal.budgetUsd, goal.weight)
        autonomy = goal.autonomy.flatMap(Goal.Autonomy.init) ?? .l0
        origin = Origin(title: title, criteria: criteria, deadline: deadline, budget: budget, weight: weight, autonomy: autonomy)
    }

    public var problem: String? {
        if title.allSatisfy(\.isWhitespace) { return "It needs a title." }
        if let budget, !(budget >= 0) { return "The budget is an amount in dollars, not below zero." }
        if let weight, !(1...10).contains(weight) { return "The weight goes from 1 to 10." }
        return nil
    }

    struct Fields: Encodable, Equatable, Sendable {
        var title: String?
        var criteria, deadline: String?
        var clearDeadline, clearBudget, clearWeight: Bool?
        var budgetUsd: Double?
        var weight: Int?
        var autonomy: Goal.Autonomy?
    }

    /// For a new one what was filled in, for a change also what was emptied.
    func fields(changing goal: Goal?, in calendar: Calendar = .current) -> Fields {
        let criteria = criteria.trimmingCharacters(in: .whitespacesAndNewlines)
        let end = deadline.flatMap { calendar.date(bySettingHour: 23, minute: 59, second: 59, of: $0) }
        var fields = Fields(
            title: title.trimmingCharacters(in: .whitespaces), criteria: criteria.isEmpty && goal == nil ? nil : criteria,
            deadline: end.map { $0.formatted(.iso8601) }, budgetUsd: budget, weight: weight, autonomy: autonomy
        )
        if let goal {
            let original = origin ?? GoalDraft(goal).origin!
            if title == original.title { fields.title = nil }
            if self.criteria == original.criteria { fields.criteria = nil }
            if budget == original.budget { fields.budgetUsd = nil }
            if weight == original.weight { fields.weight = nil }
            if autonomy == original.autonomy { fields.autonomy = nil }
            if deadline == nil, original.deadline != nil { fields.clearDeadline = true }
            // Its hour stays when the day was not touched.
            if deadline == original.deadline { fields.deadline = nil }
            if budget == nil, original.budget != nil { fields.clearBudget = true }
            if weight == nil, original.weight != nil { fields.clearWeight = true }
        }
        return fields
    }
}

public struct Goals: Sendable {
    private struct ID: Encodable, Sendable { var id: Int64; var state: String? }
    private struct One: Decodable, Sendable { var goal: Goal; var stopped: [Goal]? }
    let client: RPCClient

    public init(_ client: RPCClient) { self.client = client }

    /// Those that belong to no other.
    public func roots() async throws -> (goals: [Goal], summaries: [Int64: GoalSummary]) {
        struct Params: Encodable, Sendable { var roots = true, summary = true }
        struct Reply: Decodable, Sendable { var goals: [Goal]?; var summaries: [GoalSummary]? }
        let reply: Reply = try await client.call("goal.list", Params())
        return (reply.goals ?? [], Dictionary((reply.summaries ?? []).map { ($0.goalId, $0) }) { _, last in last })
    }

    public func detail(_ id: Int64) async throws -> GoalDetail { try await client.call("goal.get", ID(id: id)) }

    @discardableResult
    public func create(_ draft: GoalDraft, under parent: Int64?) async throws -> Goal {
        struct Params: Encodable, Sendable { var parentId: Int64?; var goal: GoalDraft.Fields }
        return try await client.call("goal.create", Params(parentId: parent, goal: draft.fields(changing: nil)), as: One.self).goal
    }

    public func edit(_ goal: Goal, _ draft: GoalDraft) async throws {
        struct Params: Encodable, Sendable { var id: Int64; var edit: GoalDraft.Fields }
        try await client.send("goal.edit", Params(id: goal.id, edit: draft.fields(changing: goal)))
    }

    public func set(_ autonomy: Goal.Autonomy, of id: Int64) async throws {
        struct Edit: Encodable, Sendable { var autonomy: Goal.Autonomy }
        struct Params: Encodable, Sendable { var id: Int64; var edit: Edit }
        try await client.send("goal.edit", Params(id: id, edit: Edit(autonomy: autonomy)))
    }

    /// How many goals below it stopped along with it.
    public func move(_ id: Int64, to state: String) async throws -> Int {
        try await client.call("goal.setState", ID(id: id, state: state), as: One.self).stopped?.count ?? 0
    }
}
