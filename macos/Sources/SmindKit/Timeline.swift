import Foundation

public struct PermissionOption: Decodable, Identifiable, Equatable, Sendable {
    public var id: String
    public var label: String
    public var kind: String

    public var allows: Bool { kind.hasPrefix("allow") }
}

public struct PendingPermission: Identifiable, Equatable, Sendable {
    public var id: String
    public var summary: String
    public var options: [PermissionOption]
    public var detail: PermissionDetail?

    /// A git rule is asked about each time, so it never offers a lasting choice.
    public var offered: [PermissionOption] {
        detail?.gitRule == nil ? options : options.filter { !$0.kind.hasSuffix("_always") }
    }

    /// The choice drawn as the main one. None when an agent wants the browser: that must not nudge toward yes.
    public var recommended: PermissionOption? {
        detail?.kind == "browser" ? nil : offered.first { $0.allows }
    }
}

/// One run event. `run.logs` returns them with a `type`; `run.attach` sends the same fields as the params of an event
/// whose name is the type.
struct RunEvent: Decodable, Sendable {
    var type: String?
    var text: String?
    var toolCallId: String?
    var toolName: String?
    var title: String?
    var status: String?
    var input: JSONValue?
    var result: JSONValue?
    var heredocs: Lossy<[PermissionDetail.Heredoc]>?
    var requestId: String?
    var summary: String?
    var options: [PermissionOption]?
    var detail: Lossy<PermissionDetail>?
    var optionId: String?
    /// The question of a live event is in `request`, that of a stored one in `question`.
    var request: Lossy<QuestionRequest>?
    var question: Lossy<QuestionRequest>?
    var reason: String?
    var kind: String?
    var payload: JSONValue?
    var steerState: String?
    var steerId: String?
    var mcpServers: Lossy<[RunToolServer]>?
}

public struct PlanEntry: Equatable, Sendable {
    public var text: String
    public var status: String
}

/// One row of a run. `id` never changes once assigned, so a view only redraws the row that grew.
public struct TimelineItem: Identifiable, Equatable, Sendable {
    public enum Kind: Equatable, Sendable {
        case assistant(String)
        case user(String)
        case thinking(String)
        case tool(ToolCall)
        case plan([PlanEntry])
        case note(String)
    }

    public let id: Int
    public var kind: Kind
}

/// Folds a run's events into rows. The same rules serve a live stream and a stored log, and match the web client's
/// `use-run-timeline.ts`. No event is ever fatal: a daemon newer than this app may send kinds it does not know.
struct Timeline: Equatable, Sendable {
    private(set) var items: [TimelineItem] = []
    private(set) var pendingPermissions: [PendingPermission] = []
    private(set) var pendingQuestions: [PendingQuestion] = []

    /// The run's tool servers. The newest event wins.
    private(set) var toolServers: [RunToolServer] = []
    /// Grows when the agent may have other options now.
    private(set) var optionsVersion = 0

    private var toolRow: [String: Int] = [:]
    private var steerRow: [String: Int] = [:]
    private var planRow: Int?
    private var permissionOptions: [String: [PermissionOption]] = [:]
    private var questionTexts: [String: String] = [:]

    /// Agent housekeeping, not part of the conversation.
    private static let quietRawKinds: Set<String> = [
        "available_commands_update", "session_info_update", "current_mode_update", "config_option_update", "usage_update",
    ]

    init() {}

    init(events: [RunEvent]) {
        for event in events { apply(event) }
    }

    mutating func apply(_ event: RunEvent, type name: String? = nil) {
        switch name ?? event.type ?? "" {
        case "chunk": appendText(event.text) { .assistant($0) }
        case "user_message": appendText(event.text) { .user($0) }
        case "thinking": appendText(event.text) { .thinking($0) }
        case "tool_call": mergeTool(event)
        case "raw": applyRaw(event)
        case "user_steer":
            let what = event.text.flatMap { $0.isEmpty ? nil : ": " + $0 } ?? ""
            let ending = switch event.steerState {
            case "queued": "Queued instead of steering"
            case "failed": "Steering failed"
            default: "You steered"
            }
            // The same steer is reported when it is sent and again when the agent has it.
            if let id = event.steerId, let row = steerRow[id] {
                items[row].kind = .note(ending + what)
            } else {
                if let id = event.steerId { steerRow[id] = items.count }
                append(.note(ending + what))
            }
        case "permission_request":
            guard let id = event.requestId else { return }
            let options = event.options ?? []
            permissionOptions[id] = options
            pendingPermissions.removeAll { $0.id == id }
            pendingPermissions.append(PendingPermission(
                id: id, summary: event.summary ?? "", options: options, detail: event.detail?.value
            ))
        case "permission_resolved":
            guard let id = event.requestId else { return }
            pendingPermissions.removeAll { $0.id == id }
            append(.note(resolutionText(event, options: permissionOptions[id] ?? [])))
        case "mcp_servers": toolServers = event.mcpServers?.value ?? toolServers
        case "question_request":
            guard let id = event.requestId else { return }
            // One this app cannot read still shows, without questions: the agent waits, and the user can decline.
            let request = (event.request ?? event.question)?.value ?? QuestionRequest(questions: [])
            questionTexts[id] = request.questions.first?.text
            pendingQuestions.removeAll { $0.id == id }
            pendingQuestions.append(PendingQuestion(id: id, request: request))
        case "question_resolved":
            guard let id = event.requestId else { return }
            pendingQuestions.removeAll { $0.id == id }
            append(.note("\(questionTexts[id] ?? "The agent asked a question"): \(Self.questionEnding(event.reason))"))
        default:
            // "done", "usage", and anything newer: not a row.
            return
        }
    }

    /// A run that ended can have nothing waiting for an answer.
    mutating func finish() {
        pendingPermissions = []
        pendingQuestions = []
    }

    // MARK: - Rows

    private mutating func append(_ kind: TimelineItem.Kind) {
        items.append(TimelineItem(id: items.count, kind: kind))
    }

    /// Text arrives in small pieces: one that continues the last row's role extends that row.
    private mutating func appendText(_ text: String?, _ make: (String) -> TimelineItem.Kind) {
        guard let text, !text.isEmpty else { return }
        if let last = items.last {
            switch (last.kind, make("")) {
            case (.assistant(let old), .assistant), (.user(let old), .user), (.thinking(let old), .thinking):
                items[items.count - 1].kind = make(old + text)
                return
            default: break
            }
        }
        append(make(text))
    }

    /// Later events of a call may carry only what changed, so a missing field keeps its old value.
    private mutating func mergeTool(_ event: RunEvent) {
        guard let id = event.toolCallId else { return }
        if let row = toolRow[id], case .tool(var call) = items[row].kind {
            call.name = event.toolName ?? call.name
            call.title = event.title ?? call.title
            call.status = event.status ?? call.status
            call.input = event.input ?? call.input
            call.result = event.result ?? call.result
            call.heredocs = event.heredocs?.value ?? call.heredocs
            items[row].kind = .tool(call)
            return
        }
        toolRow[id] = items.count
        append(.tool(ToolCall(
            callID: id, name: event.toolName, title: event.title, status: event.status ?? "running",
            input: event.input, result: event.result, heredocs: event.heredocs?.value ?? []
        )))
    }

    private mutating func applyRaw(_ event: RunEvent) {
        let kind = event.kind ?? ""
        if kind == "available_commands_update" || kind == "config_option_update" { optionsVersion += 1 }
        if Self.quietRawKinds.contains(kind) { return }
        guard kind == "plan" else {
            append(.note("Update from the agent: \(kind.isEmpty ? "unknown" : kind)"))
            return
        }
        let entries = (event.payload?["entries"]?.arrayValue ?? []).compactMap { entry -> PlanEntry? in
            guard let text = entry["content"]?.stringValue, !text.isEmpty else { return nil }
            return PlanEntry(text: text, status: entry["status"]?.stringValue ?? "pending")
        }
        guard !entries.isEmpty else { return }
        // One plan per run: an update replaces it where it first appeared.
        if let planRow {
            items[planRow].kind = .plan(entries)
        } else {
            planRow = items.count
            append(.plan(entries))
        }
    }

    private static func questionEnding(_ reason: String?) -> String {
        switch reason {
        case "human": "answered"
        case "declined": "declined"
        case "timeout": "no answer in time"
        case "refused_secret": "refused, since secrets are not collected here"
        case "repeat", "profile_decline", "no_human", "refused_unsupported": "declined automatically"
        case "daemon_restart": "cancelled by a daemon restart"
        default: "cancelled"
        }
    }

    private func resolutionText(_ event: RunEvent, options: [PermissionOption]) -> String {
        let chosen = options.first { $0.id == event.optionId }
        switch event.reason {
        case "timeout": return "Permission request timed out"
        case "provider_cancellation": return "Permission request withdrawn by the agent"
        case "policy_allow": return "Allowed by policy"
        case "policy_deny": return "Denied by policy"
        case "steward": return chosen?.allows == false ? "Denied by the Steward" : "Allowed by the Steward"
        case "agent": return chosen?.allows == false ? "Denied by another agent" : "Allowed by another agent"
        case "human":
            guard let chosen else { return "Permission request answered" }
            return chosen.allows ? "You allowed: \(chosen.label)" : "You denied: \(chosen.label)"
        default:
            guard let chosen else { return "Permission request answered" }
            return chosen.allows ? "Allowed automatically" : "Denied automatically"
        }
    }
}
