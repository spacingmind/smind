import Foundation

/// How a project learns from its runs, and what it costs.
public struct LearningStatus: Decodable, Equatable, Sendable {
    public struct Budget: Decodable, Equatable, Sendable {
        public var windowHours: Int
        public var usedUsd: Double, capUsd: Double
        public var usedTokens: Int64, capTokens: Int64
        public var unreportedRuns: Int?

        private func share(_ used: Double, _ cap: Double) -> Double { cap > 0 ? min(1, max(0, used / cap)) : 0 }
        public var costShare: Double { share(usedUsd, capUsd) }
        public var tokenShare: Double { share(Double(usedTokens), Double(capTokens)) }
        /// Nothing more is learned until older work leaves the window.
        public var isUsedUp: Bool { max(costShare, tokenShare) >= 1 }
        public var isTight: Bool { max(costShare, tokenShare) >= 0.8 }
        public var cost: String { capUsd > 0 ? "\(usedUsd.dollars) of \(capUsd.dollars)" : usedUsd.dollars }
        public var tokens: String { capTokens > 0 ? "\(Self.short(usedTokens)) of \(Self.short(capTokens))" : Self.short(usedTokens) }
        private static func short(_ count: Int64) -> String { count >= 1_000_000 ? "\((Double(count) / 100_000).rounded() / 10)M" : count >= 1000 ? "\(count / 1000)K" : "\(count)" }
    }

    public struct Project: Decodable, Identifiable, Equatable, Sendable {
        public var id: Int64
        public var title: String
        public var learningMode: String?
        public var pendingProposals: Int
        public var activeSkills: Int?
        public var disabledSkills: Int?
        public var budget: Budget?
        public var learns: Bool { learningMode == "propose" }
    }

    public var enabled: Bool
    public var workspaces: [Project]?
    /// Skills that wait for the user's word, in every project.
    public var pending: Int { (workspaces ?? []).reduce(0) { $0 + $1.pendingProposals } }
}

extension Double {
    /// Cents, or more digits for less than one.
    var dollars: String { String(format: self > 0 && self < 0.01 ? "$%.4f" : "$%.2f", max(0, self)) }
}

/// Something that agents learned to do in a project.
public struct LearnedSkill: Decodable, Identifiable, Equatable, Sendable {
    public var id: Int64
    public var workspaceId: Int64
    public var name: String
    public var category: String?
    public var description: String
    public var body: String?
    /// active, disabled or archived.
    public var status: String
    public var pinned: Bool
    public var source: String
    public var createdByRun: String?
    public var version: Int
    public var offeredRuns: Int, loadedRuns: Int
    public var loads: Int, loadsViaSkill: Int, loadsViaRead: Int
    public var patched: Int, reusedAfterPatch: Int
    public var measured: Bool
    public var probation: Bool
    public var loadRate: Double
    public var lastOfferedAt: Date?
    public var lastLoadedAt: Date?
    public var createdAt: Date

    public var rate: String { measured ? "\(Int((loadRate * 100).rounded()))%" : "not measured yet" }

    public var usage: [(title: String, text: String)] {
        func ago(_ date: Date?) -> String { date.map { $0.formatted(date: .abbreviated, time: .shortened) } ?? "Never" }
        return [
            ("Offered to", "\(offeredRuns) runs"), ("Loaded in", "\(loadedRuns) runs, \(rate)"),
            ("Loads", "\(loads): \(loadsViaSkill) as a skill, \(loadsViaRead) as a file"),
            ("Last offered", ago(lastOfferedAt)), ("Last loaded", ago(lastLoadedAt)),
        ] + (patched > 0 ? [("Since it last changed", reusedAfterPatch > 0 ? "Loaded again" : "Not loaded yet")] : [])
    }
}

/// What in a run a skill was learned from.
public struct SkillEvidence: Decodable, Equatable, Sendable {
    public var kind: String
    public var runId: String
    public var seq: Int64
    public var quote: String

    public var title: String {
        switch kind {
        case "user_message": "You said"
        case "failure_recovery": "It failed, then went well"
        case "permission_denied": "Permission was denied"
        case "loaded_skill_wrong": "A skill that was loaded was wrong"
        default: kind
        }
    }
}

public struct LearnedSkillDetail: Decodable, Sendable {
    public struct Version: Decodable, Identifiable, Equatable, Sendable {
        public var version: Int
        public var description: String
        public var body: String
        public var actor: String
        public var createdAt: Date
        public var id: Int { version }
    }
    public struct Entry: Decodable, Identifiable, Equatable, Sendable {
        public var id: Int64
        public var action: String
        public var reason: String?
        public var absorbedInto: String?
        public var runId: String?
        public var actor: String
        public var createdAt: Date
        public var text: String {
            [reason, absorbedInto.flatMap { $0.isEmpty ? nil : "now part of \($0)" }].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: ", ")
        }
    }

    public var skill: LearnedSkill
    public var versions: [Version]?
    public var ledger: [Entry]?
    public var evidence: [SkillEvidence]?

    public var body: String { versions?.first { $0.version == skill.version }?.body ?? skill.body ?? "" }
    /// The newest first.
    public var history: [Version] { (versions ?? []).sorted { $0.version > $1.version } }

    /// What a version changed in the one before it. Nil for the first.
    public func changes(in version: Version) -> String? {
        guard let old = versions?.first(where: { $0.version == version.version - 1 }) else { return nil }
        let description = old.description == version.description ? "" : TextDiff.lines(from: old.description, to: version.description) + "\n"
        return description + (old.body == version.body ? "" : TextDiff.lines(from: old.body, to: version.body))
    }
}

/// A new skill, or a change of one, that waits for the user's word.
public struct SkillProposal: Decodable, Identifiable, Equatable, Sendable {
    public struct Item: Decodable, Equatable, Sendable {
        /// create, patch or delete.
        public var action: String
        public var name: String
        public var category: String?
        public var description: String
        public var body: String
        public var oldString: String
        public var newString: String
        public var absorbedInto: String?
        public var reason: String?
        public var targetSkillId: Int64?
        public var baseVersion: Int?

        /// The text of the skill after the change. Nil when what it replaces is not there.
        public func patched(_ body: String) -> String? {
            guard !oldString.isEmpty, let range = body.range(of: oldString) else { return nil }
            return body.replacingCharacters(in: range, with: newString)
        }

        /// Why the change does not fit the skill as it is now. `target` is nil for a skill that is gone.
        public func trouble(with target: LearnedSkillDetail?) -> String? {
            guard action == "patch", targetSkillId != nil else { return nil }
            guard let target else { return "\(name) is not there any more." }
            if let baseVersion, target.skill.version != baseVersion { return "\(name) changed since: it is at version \(target.skill.version), and this was made for version \(baseVersion)." }
            return patched(target.body) == nil ? "The text that this replaces is not in \(name) any more." : nil
        }

        public func difference(from target: LearnedSkillDetail?) -> String {
            if let target, let new = patched(target.body) { return TextDiff.lines(from: target.body, to: new) }
            return TextDiff.lines(from: oldString, to: newString)
        }
    }

    public var id: Int64
    public var workspaceId: Int64
    /// create, patch or bundle.
    public var kind: String
    public var source: String
    public var name: String
    /// pending, approved or rejected.
    public var status: String
    public var note: String?
    public var possibleDuplicateOf: String?
    public var similarity: Double
    public var createdAt: Date
    public var malformed: Bool?
    public var items: [Item]?
    public var evidence: [SkillEvidence]?

    public var isPending: Bool { status == "pending" }
    public var duplicate: String? { possibleDuplicateOf.flatMap { $0.isEmpty ? nil : "\($0), \(Int((similarity * 100).rounded()))% alike" } }
    public var title: String { ["create": "New", "patch": "Change", "bundle": "Merge"][kind] ?? kind }

    public var summary: String {
        if malformed == true { return "It cannot be read. Reject it to clear it." }
        let items = items ?? []
        if kind == "bundle" {
            let count = items.count { $0.action == "delete" }, target = items.first { $0.action != "delete" }
            return "Merge \(count == 1 ? "one skill" : "\(count) skills")" + (target.map { " into \($0.name)" } ?? "")
        }
        guard let first = items.first else { return "" }
        return kind == "patch" ? first.reason.flatMap { $0.isEmpty ? nil : $0 } ?? "Change \(first.name)" : first.description
    }
}

public struct SkillProposalDetail: Sendable {
    public struct Merge: Decodable, Sendable {
        public var target: LearnedSkill
        public var similarity: Double
    }

    public var proposal: SkillProposal
    /// The skill that it could become a part of.
    public var merge: Merge?
    /// The skills that it changes, as they are now.
    public var targets: [Int64: LearnedSkillDetail]
    public var prevalence: SkillPrevalence?
    public var probe: SkillProbe?
    public var runs: [String: RunSummary]

    public init(proposal: SkillProposal, merge: Merge? = nil, targets: [Int64: LearnedSkillDetail] = [:], prevalence: SkillPrevalence? = nil, probe: SkillProbe? = nil, runs: [String: RunSummary] = [:]) {
        (self.proposal, self.merge, self.targets, self.prevalence, self.probe, self.runs) = (proposal, merge, targets, prevalence, probe, runs)
    }

    /// Why it cannot be approved any more.
    public var troubles: [String] { (proposal.items ?? []).compactMap { item in item.trouble(with: item.targetSkillId.flatMap { targets[$0] }) } }
}

/// How often what a skill is about was seen.
public struct SkillPrevalence: Decodable, Sendable {
    public struct Signature: Decodable, Equatable, Sendable {
        public var label: String
        public var runs: Int
        public var chats: Int
        public var truncated: Bool
    }
    public var windowDays: Int
    public var signatures: [Signature]?

    public func text(_ one: Signature) -> String {
        if one.runs == 0 { return "\(one.label): not seen in the last \(windowDays) days" }
        return "\(one.label): seen in \(one.truncated ? "at least " : "")\(one.runs) \(one.runs == 1 ? "run" : "runs") of \(one.chats) \(one.chats == 1 ? "chat" : "chats") in the last \(windowDays) days"
    }
}

/// What the user may write in a skill. The daemon has the same limits.
public enum SkillText {
    public static let mostLines = 25, mostLetters = 160

    public static func lines(_ body: String) -> Int { body.split(whereSeparator: \.isNewline).count { !$0.allSatisfy(\.isWhitespace) } }

    public static func problem(description: String?, body: String) -> String? {
        if let text = description?.trimmingCharacters(in: .whitespacesAndNewlines) {
            if text.isEmpty { return "Say in one line when to use it." }
            if text.contains(where: \.isNewline) { return "Keep the description to one line." }
            // The daemon and the browser count UTF-16 or runes; nothing longer than this passes either.
            if text.utf16.count > mostLetters { return "Keep the description to \(mostLetters) letters. It has \(text.utf16.count)." }
        }
        let count = lines(body)
        return count == 0 ? "The instructions are empty." : count > mostLines ? "Keep the instructions to \(mostLines) lines. They have \(count)." : nil
    }
}

public struct SkillExport: Decodable, Equatable, Sendable {
    public enum Target: String, CaseIterable, Encodable, Sendable {
        case repo, claude, agents, codex
        public var title: String { self == .repo ? "This project, in its skills folder" : "~/.\(rawValue)/skills" }
    }
    public var dir: String
    public var files: [String]?
    public var status: String
    public var skipped: [String]?
    /// Another file was there and was left alone.
    public var isRefused: Bool { status == "modified" }
}

/// A try of a skill before it is approved: the run it was learned from once more, with and without it.
public struct SkillProbe: Decodable, Identifiable, Equatable, Sendable {
    public struct Arm: Decodable, Equatable, Identifiable, Sendable {
        public var role: String
        public var status: String
        public var runId: String?
        public var elapsedMs: Double
        public var costUSD: Double
        public var failureRecurred: Bool?
        public var diff: String?
        public var id: String { role }

        public var title: String { ["A": "Without it", "A2": "Without it, again", "B": "With it"][role] ?? role }
        public var state: String {
            ["pending": "Waits", "running": "Runs", "done": "Done", "capped": "Stopped at its cost limit", "timeout": "Ran out of time", "turns": "Stopped at its turn limit",
             "output": "Stopped at its output limit", "killed": "Stopped", "error": "Went wrong"][status] ?? status
        }
        public var hasStarted: Bool { status != "pending" }
    }
    public struct Metric: Decodable, Equatable, Identifiable, Sendable {
        public var key: String
        public var a: Double, b: Double, deltaAB: Double
        public var a2: Double?, noise: Double?
        public var worse: Bool
        public var id: String { key }

        public var title: String {
            ["toolCalls": "Tool calls", "failedToolCalls": "Failed tool calls", "permissionDenials": "Denied permissions", "turns": "Turns", "costUSD": "Cost", "durationMs": "Time",
             "diffBytes": "Size of the changes"][key] ?? key
        }
        public func text(_ value: Double) -> String {
            switch key {
            case "costUSD": value.dollars
            case "durationMs": SkillProbe.time(value)
            case "diffBytes": value < 1024 ? "\(Int(value)) B" : String(format: "%.1f KB", value / 1024)
            default: "\(Int(value.rounded()))"
            }
        }
        public var change: String { deltaAB == 0 ? "the same" : (deltaAB < 0 ? "−" : "+") + text(abs(deltaAB)) }
    }
    public struct Contrast: Decodable, Equatable, Sendable {
        public var loaded: Bool
        public var noiseFloor: Bool
        public var metrics: [Metric]?
    }

    public var id: Int64
    public var proposalId: Int64
    public var quick: Bool
    public var status: String
    public var verdict: String?
    public var verdictReason: String?
    public var estUSD: Double
    public var costUSD: Double
    public var elapsedMs: Double
    public var arms: [Arm]?
    public var contrast: Contrast?

    public var isRunning: Bool { status == "queued" || status == "running" }
    public var isHarmful: Bool { verdict == "hurt" || verdict == "unsafe" }
    public var result: String? {
        if isRunning { return "Runs" }
        if status == "cancelled" { return "Cancelled" }
        return ["helped": "It helped", "no_effect": "No effect seen", "never_loaded": "It was never loaded", "hurt": "It made things worse", "inconclusive": "Nothing can be said",
                "unsafe": "It did something unsafe"][verdict ?? ""] ?? "The try went wrong"
    }
    public static func time(_ ms: Double) -> String {
        let seconds = Int((ms / 1000).rounded())
        return seconds >= 3600 ? "\(seconds / 3600) h \(seconds % 3600 / 60) min" : seconds >= 60 ? "\(seconds / 60) min \(seconds % 60) s" : "\(seconds) s"
    }
    public var spent: String { costUSD > estUSD && estUSD > 0 ? "\(costUSD.dollars), more than the \(estUSD.dollars) that was guessed" : "\(costUSD.dollars) of about \(estUSD.dollars)" }

    public struct Estimate: Decodable, Equatable, Sendable {
        public struct Reason: Decodable, Equatable, Sendable { public var code: String; public var message: String }
        public var eligible: Bool
        public var reasons: [Reason]?
        public var estUSD: Double
        public var expectedMinutes: Double
        public var price: String { "about \(estUSD.dollars), about \(Int(expectedMinutes.rounded(.up))) min" }
        /// It never works where the daemon runs.
        public var isImpossible: Bool { reasons?.contains { $0.code == "platform_unsupported" || $0.code == "windows" } == true }
    }
}

/// Learned skills on the daemon.
@MainActor
public struct LearnedSkills {
    let client: RPCClient
    public init(_ client: RPCClient) { self.client = client }

    private struct ByID: Encodable, Sendable { var id: Int64 }
    private struct Of: Encodable, Sendable { var workspaceId: Int64; var status: String? }

    public enum Action: String, Sendable { case pin, unpin, disable, enable, archive, restore, delete }

    public func status() async throws -> LearningStatus { try await client.call("learning.status", NoParams()) }

    public func setLearning(_ isOn: Bool, in project: Int64) async throws {
        struct Mode: Encodable, Sendable { var workspaceId: Int64; var mode: String }
        try await client.send("learning.setMode", Mode(workspaceId: project, mode: isOn ? "propose" : "off"))
    }

    public func proposals(in project: Int64) async throws -> [SkillProposal] { try await client.list("learning.proposals.list", Of(workspaceId: project, status: "pending")) }
    public func skills(in project: Int64) async throws -> [LearnedSkill] { try await client.list("learning.skills.list", Of(workspaceId: project)) }

    public func skill(_ id: Int64) async throws -> LearnedSkillDetail { try await client.call("learning.skills.get", ByID(id: id)) }

    /// The runs of these that are still known.
    public func runs(_ ids: some Sequence<String>) async -> [String: RunSummary] {
        let wanted = Set(ids)
        guard wanted.contains(where: { !$0.isEmpty }) else { return [:] }
        let all = (try? await client.list("run.list", NoParams(), of: RunSummary.self)) ?? []
        return Dictionary(all.filter { wanted.contains($0.id) }.map { ($0.id, $0) }) { first, _ in first }
    }

    public func proposal(_ id: Int64) async throws -> SkillProposalDetail {
        struct Answer: Decodable, Sendable { var proposal: SkillProposal; var merge: SkillProposalDetail.Merge? }
        let answer: Answer = try await client.call("learning.proposals.get", ByID(id: id))
        var result = SkillProposalDetail(proposal: answer.proposal, merge: answer.merge)
        for target in Set((answer.proposal.items ?? []).compactMap(\.targetSkillId)) {
            // Gone is an answer. A lost connection is none.
            do { result.targets[target] = try await skill(target) } catch let error as RPCError where error.code == "not_found" {}
        }
        if answer.proposal.isPending {
            result.prevalence = try? await client.call("learning.proposals.prevalence", ByID(id: id))
            result.probe = try? await client.call("learning.probe.get", ByID(id: id), as: SkillProbe?.self)
        }
        result.runs = await runs((answer.proposal.evidence ?? []).map(\.runId) + (result.probe?.arms ?? []).compactMap(\.runId))
        return result
    }

    /// With the user's own words, or as a part of another skill, when given.
    public func approve(_ id: Int64, description: String? = nil, body: String? = nil, mergeInto: String? = nil) async throws {
        struct Approval: Encodable, Sendable { var id: Int64; var description, body, mergeInto: String? }
        do {
            try await client.send("learning.proposals.approve", Approval(id: id, description: description?.trimmingCharacters(in: .whitespacesAndNewlines), body: body, mergeInto: mergeInto))
        } catch let error as RPCError where error.code == "gate_rejected" {
            let findings: [JSONValue] = error.data?["findings"]?.arrayValue ?? []
            let found = findings.map { one -> String in
                let words: [String?] = [one["reason"]?.stringValue, one["detail"]?.stringValue]
                return words.compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: ": ")
            }
            throw RPCError(message: "The safety check refused it, and it still waits here. " + (found.isEmpty ? error.message : found.joined(separator: "; ")), code: error.code, data: error.data)
        }
    }

    public func reject(_ id: Int64, note: String) async throws {
        struct Rejection: Encodable, Sendable { var id: Int64; var note: String? }
        let note = note.trimmingCharacters(in: .whitespacesAndNewlines)
        try await client.send("learning.proposals.reject", Rejection(id: id, note: note.isEmpty ? nil : note))
    }

    public func act(_ action: Action, on skill: Int64) async throws { try await client.send("learning.skills.\(action.rawValue)", ByID(id: skill)) }

    /// The words of an older version, as a new one.
    public func goBack(_ skill: Int64, to version: Int) async throws {
        struct Undo: Encodable, Sendable { var id: Int64; var version: Int }
        try await client.send("learning.skills.undo", Undo(id: skill, version: version))
    }

    public func export(_ skill: Int64, to target: SkillExport.Target, replacing: Bool) async throws -> SkillExport {
        struct Export: Encodable, Sendable { var id: Int64; var target: SkillExport.Target; var force: Bool? }
        return try await client.call("learning.skills.export", Export(id: skill, target: target, force: replacing ? true : nil))
    }

    /// Everything that was learned in a project, for good.
    public func forget(_ project: Int64) async throws { try await client.send("learning.forget", Of(workspaceId: project)) }

    private struct Probe: Encodable, Sendable { var id: Int64; var quick: Bool }
    public func estimate(_ proposal: Int64, quick: Bool) async throws -> SkillProbe.Estimate { try await client.call("learning.probe.estimate", Probe(id: proposal, quick: quick)) }
    public func startProbe(_ proposal: Int64, quick: Bool) async throws { try await client.send("learning.probe.start", Probe(id: proposal, quick: quick)) }
    public func cancelProbe(_ proposal: Int64) async throws { try await client.send("learning.probe.cancel", ByID(id: proposal)) }
}
