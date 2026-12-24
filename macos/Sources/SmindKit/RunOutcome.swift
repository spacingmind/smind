import Foundation

/// How a finished turn ended, in the words of its footer.
public struct RunOutcome: Equatable, Sendable {
    public enum Tone: Sendable { case neutral, warning, danger }
    public enum Way: Sendable { case goOn, retry }

    /// Nil for a turn that simply finished.
    public var sentence: String?
    public var tone = Tone.neutral
    /// The step that is offered on the chat's last turn.
    public var way: Way?

    public init(_ run: RunSummary, now: Date = .now) {
        let resumes = run.disposition == "needs-continue"
        let restarted = "Interrupted when the daemon restarted"
        let mayHaveActed = restarted + ". It may have changed things, so check before you go on."
        if run.hitLimit {
            let window = run.failureWindow.nonEmpty.map { " (\($0) window)" } ?? ""
            self.init("Rate limited\(window) · \(run.resetText(now))", .warning, resumes ? .goOn : .retry)
        } else if run.status == .error {
            switch run.failureKind {
            case "transient_429":
                if let action = run.failureAction?.value, action.kind == "auto_retry" {
                    let count = action.attempt.flatMap { attempt in action.max.map { " (\(attempt) of \($0))" } } ?? ""
                    self.init("Provider busy · retrying" + count, .warning, nil)
                } else {
                    self.init("Provider busy for a moment", .warning, .retry)
                }
            case let kind? where Self.needsThePerson[kind] != nil: self.init(Self.needsThePerson[kind], .danger, nil)
            default:
                self.init("Failed" + (run.duration.map { " after " + Self.text($0) } ?? ""), .danger, resumes ? .goOn : .retry)
            }
        } else if resumes {
            if run.stopReason == "daemon_restart", run.sideEffects == "some" {
                self.init(mayHaveActed, .warning, .goOn)
            } else {
                let cap = ["max_tokens": "Stopped at the output limit", "max_turn_requests": "Hit the tool-turn limit",
                           "budget_exceeded": "Stopped at the budget limit", "daemon_restart": restarted]
                self.init((cap[run.stopReason ?? ""] ?? "Stopped at a limit") + " · not finished", .warning, .goOn)
            }
        } else {
            switch run.stopReason ?? "" {
            case "cancelled": self.init("Stopped by you", .neutral, nil)
            case "max_tokens": self.init("Stopped at the output limit", .warning, .goOn)
            case "max_turn_requests": self.init("Hit the tool-turn limit", .warning, .goOn)
            case "refusal": self.init("The agent declined to go on", .warning, nil)
            case "daemon_restart_fresh": self.init(run.sideEffects == "some" ? mayHaveActed : restarted, .warning, nil)
            case "end_turn": self.init(nil, .neutral, nil)
            case let reason:
                if run.status == .stopped {
                    self.init("Stopped", .neutral, nil)
                } else if run.status == .interrupted {
                    self.init(restarted, .warning, nil)
                } else {
                    self.init(reason.isEmpty ? nil : "Ended: \(reason)", .neutral, nil)
                }
            }
        }
    }

    private init(_ sentence: String?, _ tone: Tone, _ way: Way?) {
        self.sentence = sentence
        self.tone = tone
        self.way = way
    }

    private static let needsThePerson = [
        "auth_expired": "Signed out",
        "model_not_in_plan": "Model not in your plan",
        "context_window_exceeded": "Context window full",
        "session_budget_exceeded": "Session budget used up",
        "too_many_denials": "Stopped after too many denials",
        "account_blocked": "Account blocked by the provider",
        "gateway_auto_unavailable": "Gateway safety check unavailable",
        "memory_limit": "Stopped at its memory limit",
    ]

    /// "42s", "3m 5s", "1h 2m".
    public static func text(_ duration: TimeInterval) -> String {
        let seconds = Int(duration)
        guard seconds > 0 else { return "<1s" }
        let (hours, minutes) = (seconds / 3600, seconds / 60 % 60)
        if hours > 0 { return minutes == 0 ? "\(hours)h" : "\(hours)h \(minutes)m" }
        if minutes > 0 { return seconds % 60 == 0 ? "\(minutes)m" : "\(minutes)m \(seconds % 60)s" }
        return "\(seconds)s"
    }

    /// "950", "12.3k", "1.2M".
    public static func count(_ tokens: Int64) -> String {
        switch tokens {
        case ..<1000: "\(tokens)"
        case ..<1_000_000: String(format: tokens < 100_000 ? "%.1fk" : "%.0fk", Double(tokens) / 1000)
        default: String(format: "%.1fM", Double(tokens) / 1_000_000)
        }
    }
}

extension RunSummary {
    /// Stopped by a limit of the user's plan, which ends by itself.
    public var hitLimit: Bool { status == .error && ["plan_window_exhausted", "rate_limited"].contains(failureKind) }

    public var duration: TimeInterval? { finishedAt.map { max(0, $0.timeIntervalSince(startedAt)) } }

    func resetText(_ now: Date) -> String {
        guard let reset = failureResetAt else { return "reset time unknown" }
        return reset <= now ? "limit has reset" : "resets \(clock(reset, now))"
    }

    private func clock(_ time: Date, _ now: Date) -> String {
        let sameDay = Calendar.current.isDate(time, inSameDayAs: now)
        return (failureResetInferred == true ? "≈" : "") + time.formatted(sameDay ? .dateTime.hour().minute() : .dateTime.weekday().hour().minute())
    }

    /// "Wait until 14:30", while that is still ahead.
    public func waitText(_ now: Date = .now) -> String? {
        guard let reset = failureResetAt, reset > now else { return nil }
        return "Wait until \(clock(reset, now))"
    }

    /// What a failure means and what helps, above the raw error.
    public var failureText: (message: String, hint: String?)? {
        guard status == .error else { return nil }
        let action = failureAction?.value
        let label = action?.label.nonEmpty
        switch failureKind {
        case "auth_expired": return ("You are signed out of this account: the provider refused the login.", label ?? "Sign in again, then retry.")
        case "model_not_in_plan":
            let models = action?.models ?? []
            return ("This model is not in your plan.", models.isEmpty ? "Pick another model and send again." : "Your plan allows \(models.joined(separator: ", ")).")
        case "transient_429": return ("The provider is busy for a moment.", "A short throttle, not a usage limit.")
        case "context_window_exceeded":
            return (action?.summary.nonEmpty ?? "The conversation no longer fits the model's context window.", "Start a new chat, or compact this one.")
        case let kind?: return (action?.summary.nonEmpty ?? Self.failureSentences[kind]).map { ($0, label) }
        case nil: return nil
        }
    }

    private static let failureSentences = [
        "session_budget_exceeded": "The provider's session budget for this run is used up.",
        "too_many_denials": "The agent kept asking for actions that were denied, so the provider stopped the run.",
        "account_blocked": "The provider rejected this account's use under its plan terms.",
        "gateway_auto_unavailable": "Actions were refused because no safety check was available.",
        "cli_exited": "The agent stopped before finishing. Its session is saved, so you can go on where it left off.",
        "memory_limit": "The run used more memory than its limit allows, so it was stopped.",
    ]

    /// The prompt that picks up a turn which did not finish.
    var goOnPrompt: String {
        guard status == .error else { return "Continue" }
        let cause: String
        switch failureKind {
        case "rate_limited": cause = "a provider rate limit, which has since reset"
        case "plan_window_exhausted": cause = "the plan's usage window, which has since reset"
        default: cause = "an unexpected error"
        }
        return "Continue from where you left off (the previous run ended unexpectedly: \(cause))."
    }
}

/// How well a turn used its time and tokens. Nil is not known.
public struct RunEfficiency: Decodable, Equatable, Sendable {
    public var turns, toolCalls, sameFileEditSplits, readOnlyShellSearches, longGaps, gapCacheMisses: Int?
    public var ttftMedianMs, ttftP90Ms, readBytes: Int64?
    public var ttftEstimated, historyPruned: Bool?
    public var toolCallsPerTurn, cacheHitRatio: Double?

    /// Names and values, as the popover lists them.
    public var rows: [(name: String, value: String)] {
        func text<T>(_ value: T?, _ format: (T) -> String) -> String { value.map(format) ?? "Unknown" }
        func seconds(_ ms: Int64) -> String { String(format: "%.1f s", Double(ms) / 1000) }
        let first = text(ttftMedianMs) { "\(ttftEstimated == true ? "≈" : "")\(seconds($0))" } + (ttftP90Ms.map { " / " + seconds($0) } ?? "")
        return [
            ("Model turns", text(turns) { "\($0)" }),
            ("Time to first token (p50 / p90)", first),
            ("Tool calls", text(toolCalls) { "\($0)" } + (toolCallsPerTurn.map { String(format: " (%.2f per turn)", $0) } ?? "")),
            ("Split edits of one file", text(sameFileEditSplits) { "\($0)" }),
            ("Searches with the shell", text(readOnlyShellSearches) { "\($0)" }),
            ("Bytes read", text(readBytes) { ByteCountFormatter.string(fromByteCount: $0, countStyle: .binary) }),
            ("Cache hits", text(cacheHitRatio) { String(format: "%.0f%%", $0 * 100) }),
            ("Gaps over a minute", text(longGaps) { "\($0)" }),
            ("Cache misses after a gap", text(gapCacheMisses) { "\($0)" }),
        ]
    }
}

extension ChatModel {
    /// Sends the turn's prompt again in this chat, with what it ran with.
    public func again(_ run: RunEntry) async throws { try await submit(run, prompt: run.prompt) }

    /// Picks up a turn that stopped before it was finished.
    public func goOn(from run: RunEntry) async throws { try await submit(run, prompt: run.summary.goOnPrompt) }

    /// Queues the turn's prompt for just after the limit resets.
    public func wait(for run: RunEntry) async throws {
        try await submit(run, prompt: run.prompt, notBefore: run.summary.failureResetAt?.addingTimeInterval(30))
    }

    public func isWaiting(for run: RunEntry) -> Bool { queued.contains { $0.notBefore != nil && $0.prompt == run.prompt } }

    /// The profile the daemon suggests for when this one hit its limit.
    public func fallback(for run: RunEntry) -> Profile? {
        guard run.summary.hitLimit, successors[run.id] == nil else { return nil }
        return run.fallbackProfileID.flatMap { id in options.profiles.first { $0.id == id && $0.available != false } }
    }

    /// Runs the turn's prompt with the fallback profile, in a new chat: the old one keeps its agent.
    public func retry(_ run: RunEntry, on profile: Profile) async throws {
        struct Params: Encodable, Sendable { var taskId: Int64 }
        guard let taskID else { return }
        let new: Chat = try await connected().call("chat.create", Params(taskId: taskID))
        try await start(RunConfig(profile), prompt: run.prompt, chatID: new.id, uploads: reused(run))
        show(new: new)
    }

    public func isCoolingDown(_ run: RunEntry) -> Bool {
        guard run.summary.hitLimit, let gate = options.provider(run.provider)?.gate else { return false }
        return gate.reason == "cooling_down" && !gate.isOver()
    }

    /// The user says that the limit is over, for instance after buying more.
    public func endCooldown(of run: RunEntry) async throws {
        struct Params: Encodable, Sendable { var provider: String }
        try await connected().send("provider.clearCooldown", Params(provider: run.provider))
        options.refresh()
    }

    public func efficiency(of run: RunEntry) async throws -> RunEfficiency {
        struct Params: Encodable, Sendable { var runId: String }
        struct Reply: Decodable, Sendable { var run: RunEfficiency }
        let reply: Reply = try await connected().call("runs.efficiency", Params(runId: run.id))
        return reply.run
    }

    private func submit(_ run: RunEntry, prompt: String, notBefore: Date? = nil) async throws {
        guard let chatID else { return }
        var config = RunConfig(provider: run.provider)
        config.model = run.summary.model ?? ""
        config.permissionMode = run.summary.permissionMode ?? ""
        config.autoAccept = run.summary.autoAccept ?? false
        config.thinkingLevel = run.summary.thinkingLevel ?? ""
        config.profileID = run.summary.profileID.flatMap { $0 == 0 ? nil : $0 }
        // The chat may have moved on to another agent since.
        let switches = options.chatProvider != nil && options.chatProvider != run.provider
        try await start(
            config, prompt: prompt, chatID: chatID, switches: switches, uploads: prompt == run.prompt ? reused(run) : [], notBefore: notBefore
        )
        reload()
    }

    private func reused(_ run: RunEntry) -> [AttachmentUpload] { run.attachments.compactMap { AttachmentUpload(reusing: $0, of: run.id) } }
}
