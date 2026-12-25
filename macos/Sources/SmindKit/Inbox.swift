import Foundation
import Observation

/// One thing that waits for the user, as the daemon derives it.
public struct InboxItem: Decodable, Identifiable, Equatable, Sendable {
    public struct Links: Decodable, Equatable, Sendable {
        public var taskId: Int64?
        public var runId: String?
        public var permissionRequestId: String?
        public var questionRequestId: String?
        public var reviewId: Int64?
        public var hostId: String?
        public var prNumber: Int?
    }
    public struct Option: Decodable, Identifiable, Equatable, Sendable { public var id: String; public var label: String }
    public struct Axis: Decodable, Equatable, Sendable {
        public var axis: String
        public var verdict: String?
        public var status: String?
        public var reason: String?
        public var state: StewardReview.Axis { .init(axis: axis, status: status ?? (verdict == nil ? "pending" : "done"), seatVerdict: verdict, blockedReason: reason) }
    }

    public var key: String
    public var kind: String
    public var title: String
    public var summary: String
    public var createdAt: Date
    public var state: String
    public var attention: String?
    public var links: Links
    public var validatorProfile: String?
    public var action: Lossy<FailureAction>?
    public var axes: [Axis]?
    public var subKind: String?
    public var question: String?
    public var options: [Option]?
    public var budgetUsd: Double?
    /// Dollars the way the Goals page writes them, whatever the Mac's region.
    public var proposedBudget: String? {
        guard ["budget", "quota"].contains(subKind ?? ""), let budgetUsd else { return nil }
        return "Proposed budget: " + GoalDetail.dollars(budgetUsd)
    }
    private var taskId: Int64?

    public var id: String { key }
    public var taskID: Int64? { links.taskId ?? taskId }
    public var isNew: Bool { state == "new" }
    /// Counts on the badge. A request that was seen still holds an agent up, so it counts until it is answered, as the
    /// daemon has it.
    public var isOpen: Bool { isNew || state == "seen" && ["permission", "question"].contains(kind) }
    public var isUrgent: Bool { attention == "high" }
    /// It is answered, and putting it away would hide a question that something waits on. The daemon refuses that too.
    public var isAnswered: Bool { ["permission", "question", "goal_decision"].contains(kind) }
    /// It holds more to look at here.
    public var expands: Bool { ["permission", "question", "review"].contains(kind) }
    public var isAboutHost: Bool { kind.hasPrefix("host_") }
    public var text: String { kind == "goal_decision" ? question.nonEmpty ?? summary : summary }

    public enum Tone: Sendable { case calm, good, warning, bad }

    public var tone: Tone {
        switch kind {
        case "permission", "question", "host_pair", "goal_decision": .warning
        case "stall", "host_down", "goal_digest", "plugin_notice": .calm
        case "host_refused": .bad
        case "run_failed": isUrgent ? .bad : .warning
        // A merged pull request is urgent and nothing went wrong.
        case "pr": isUrgent ? .warning : .calm
        case "verdict": isUrgent ? .bad : .good
        default: isUrgent ? .warning : .calm
        }
    }

    /// What a decision about a goal is about.
    public static func title(ofDecision kind: String?) -> String {
        ["plan_approval": "Plan", "budget": "Budget", "stalled": "Goal stalled", "draft_approval": "Draft", "regressed": "Goal regressed",
         "priority": "Priority", "quota": "Quota", "cancel_window": "Runs soon"][kind ?? ""] ?? "Goal decision"
    }

    public var label: String {
        switch kind {
        case "goal_decision": Self.title(ofDecision: subKind)
        case "pr": links.prNumber.map { "PR #\($0)" } ?? "Pull request"
        case "verdict": isUrgent ? "Needs a decision" : "Passed"
        default:
            ["permission": "Permission", "question": "Question", "goal_digest": "Daily digest", "plugin_notice": "Plugin", "review": "Review",
             "stall": "Stalled", "host_pair": "Pairing", "host_refused": "Refused", "host_down": "Unreachable", "run_failed": "Run failed",
             "run_interrupted": "Interrupted", "handoff_blocked": "Blocked", "steward_decision": "Steward", "merge_ready": "Ready to merge",
             "line_stop": "Work stopped", "connectivity_down": "Offline", "host_pressure": "Computer busy"][kind] ?? "Notice"
        }
    }

    /// In the order of the page. What this app does not know comes last and is never left out.
    static let groups: [(name: String, kinds: [String])] = [
        ("Needs you now", ["permission"]), ("Questions", ["question"]), ("Goal decisions", ["goal_decision"]), ("Daily digest", ["goal_digest"]),
        ("Runs that need you", ["run_failed", "run_interrupted", "line_stop"]), ("Blocked tasks", ["handoff_blocked"]), ("Steward decisions", ["steward_decision"]),
        ("Host pairing", ["host_pair"]), ("Hosts refused", ["host_refused"]), ("Hosts unreachable", ["host_down"]), ("Steward reviews", ["review"]),
        ("Validator verdicts", ["verdict"]), ("Stalled", ["stall"]), ("Pull requests", ["pr", "merge_ready"]), ("Plugin notices", ["plugin_notice"]),
    ]
}

public struct InboxGroup: Identifiable, Equatable, Sendable {
    public var name: String
    public var items: [InboxItem]
    public var id: String { name }

    static func all(_ items: [InboxItem]) -> [InboxGroup] {
        let known = Set(InboxItem.groups.flatMap(\.kinds))
        return (InboxItem.groups.map { group in InboxGroup(name: group.name, items: items.filter { group.kinds.contains($0.kind) }) }
            + [InboxGroup(name: "Other", items: items.filter { !known.contains($0.kind) })]).filter { !$0.items.isEmpty }
    }
}

public enum Snooze: Double, CaseIterable, Sendable {
    // The daemon takes less than a day.
    case hour = 3600, fourHours = 14400, tomorrow = 86340
    public var title: String {
        switch self {
        case .hour: "1 Hour"
        case .fourHours: "4 Hours"
        case .tomorrow: "Tomorrow (24 Hours)"
        }
    }
}

/// What waits for the user anywhere, and the reviews it speaks of.
@MainActor
@Observable
public final class Inbox: DaemonModel {
    public private(set) var items: [InboxItem] = []
    public private(set) var hasLoaded = false
    public private(set) var error: String?
    /// Reviews read so far, by id.
    public private(set) var reviews: [Int64: StewardReview] = [:]
    /// Goes up when the reviews that were read may have changed. They stay until read again, and so does what is typed below one.
    public private(set) var reviewRound = 0
    @ObservationIgnored private var fresh: Set<Int64> = []
    public var groups: [InboxGroup] { InboxGroup.all(items) }
    public var unseen: Int { items.count(where: \.isOpen) }

    @ObservationIgnored private var client: RPCClient?
    @ObservationIgnored private var loading: Task<Void, Never>?

    public init() {}

    public func connected(_ client: RPCClient) {
        self.client = client
        doubtReviews()
        reload()
    }

    public func disconnected() {
        client = nil
        loading?.cancel()
        loading = nil
    }

    public func forgetDaemon() {
        (items, reviews, hasLoaded, error) = ([], [:], false, nil)
        doubtReviews()
    }

    private func doubtReviews() {
        fresh = []
        reviewRound += 1
    }

    public func handle(_ n: DaemonNotification) {
        if n.topic == "steward.updated" || n.meansRefetch { doubtReviews() }
        // The daemon coalesces inbox fingerprints: a request can appear and resolve
        // between checks. Follow its lifecycle too, so a row read in that window leaves.
        switch n.topic {
        case "inbox.changed", "permission.pending", "permission.resolved", "question.pending", "question.resolved", "run.status":
            reload()
        default:
            if n.meansRefetch { reload() }
        }
    }

    /// One read answers all the news that came while it waited.
    private func reload() {
        guard loading == nil else { return }
        loading = Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(100))
            guard !Task.isCancelled, let self else { return }
            self.loading = nil
            await self.load()
        }
    }

    public func load() async {
        struct Reply: Decodable, Sendable { var items: [InboxItem]? }
        guard let client else { return }
        do {
            let reply: Reply = try await client.call("inbox.list", NoParams())
            guard client === self.client else { return }
            (items, hasLoaded, error) = (reply.items ?? [], true, nil)
        } catch {
            guard client === self.client else { return }
            self.error = error.localizedDescription
        }
    }

    private struct Keys: Encodable, Sendable { var keys: [String]; var until: String? }

    public func markSeen(_ item: InboxItem) async throws {
        guard item.isNew else { return }
        try await act("inbox.seen", Keys(keys: [item.key]))
    }

    public func snooze(_ item: InboxItem, _ time: Snooze) async throws {
        guard !item.isAnswered else { return }
        try await act("inbox.snooze", Keys(keys: [item.key], until: Date.now.addingTimeInterval(time.rawValue).formatted(.iso8601)))
    }

    public func resolve(_ item: InboxItem) async throws {
        guard !item.isAnswered else { return }
        try await act("inbox.resolve", Keys(keys: [item.key]))
    }

    /// Answers a decision about a goal. The daemon then does what the option says.
    public func answer(_ item: InboxItem, with option: InboxItem.Option) async throws {
        struct Params: Encodable, Sendable { var key, option: String }
        try await act("inbox.act", Params(key: item.key, option: option.id))
    }

    private func act(_ method: String, _ params: some Encodable & Sendable) async throws {
        // Also after a refusal: the item may be gone.
        defer { reload() }
        try await daemon().send(method, params)
    }

    private func daemon() throws -> RPCClient {
        guard let client else { throw ConnectionClosedError(reason: "Not connected to the daemon.") }
        return client
    }

    /// The run behind a request, with all that it still asks. Its cards leave it out once it is answered.
    public func run(of item: InboxItem) async throws -> RunEntry? {
        struct Params: Encodable, Sendable { var runId: String }
        guard let id = item.links.runId else { return nil }
        let logs: RunLogs = try await daemon().call("run.logs", Params(runId: id))
        let run = RunEntry(id: id)
        run.replace(Timeline(events: logs.events ?? []))
        return run
    }

    @discardableResult
    public func review(_ id: Int64) async throws -> StewardReview {
        struct Params: Encodable, Sendable { var reviewId: Int64 }
        if fresh.contains(id), let known = reviews[id] { return known }
        let round = reviewRound
        let review: StewardReview = try await daemon().call("steward.get", Params(reviewId: id))
        reviews[id] = review
        if round == reviewRound { fresh.insert(id) }
        return review
    }

    /// Keeps what the user thinks of a verdict. It changes nothing else.
    public func label(_ review: StewardReview, agrees: Bool, reason: String) async throws {
        struct Params: Encodable, Sendable { var reviewId: Int64; var label, reason: String }
        let new: StewardReview = try await daemon().call("steward.label", Params(reviewId: review.id, label: agrees ? "agree" : "disagree", reason: reason))
        reviews[review.id] = new
    }

    /// A picture the review looked at.
    public func frame(_ name: String, of review: StewardReview) async throws -> Data {
        struct Params: Encodable, Sendable { var reviewId: Int64; var name: String }
        struct Reply: Decodable, Sendable { var contentType: String; var data: Data }
        let reply: Reply = try await daemon().call("steward.frame", Params(reviewId: review.id, name: name))
        guard reply.contentType == "image/png" else { throw ConnectError.unexpected("That is not a picture.") }
        return reply.data
    }
}
