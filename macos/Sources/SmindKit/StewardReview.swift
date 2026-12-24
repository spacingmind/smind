import Foundation

/// What the steward, an agent that only reads, found in a finished change. Nothing can be merged from it.
public struct StewardReview: Decodable, Identifiable, Equatable, Sendable {
    public struct Finding: Decodable, Equatable, Sendable {
        public var file: String
        public var line: Int
        public var why: String
        public var check: String
        public var severity: String?
        public var axis: String?
        public var rule: String?
    }
    public struct Criterion: Decodable, Identifiable, Equatable, Sendable {
        public var id: String
        public var status: String
        public var evidence: String?
    }
    public struct Gate: Decodable, Identifiable, Equatable, Sendable {
        public var id: String
        public var state: String
        public var detail: String?
    }
    public struct Frame: Decodable, Identifiable, Equatable, Sendable {
        public var name: String
        public var viewport: Int
        public var theme: String
        public var id: String { name }
    }
    public struct Label: Decodable, Equatable, Sendable { public var label: String; public var reason: String? }

    /// One pass of the review.
    public struct Axis: Decodable, Equatable, Sendable {
        public var axis: String
        public var status: String
        public var seatVerdict: String?
        public var summary: String?
        public var blockedReason: String?
        public var model: String?
        public var criteria: [Criterion]?

        public var name: String { Self.name(of: axis) }
        public static func name(of axis: String) -> String { ["standards": "Standards", "spec": "Spec"][axis] ?? (axis.isEmpty ? "Axis" : axis) }
        /// Nobody asked for it, so the review as a whole can never accept.
        public var isNotRun: Bool { status == "blocked" && blockedReason == "not_run" }

        public var outcome: Outcome {
            switch status {
            case "done": seatVerdict.nonEmpty.map { Outcome(verdict: $0) } ?? Outcome("Done", .calm)
            case "running": Outcome("Running", .calm)
            case "skipped": Outcome(blockedReason == "no_spec" ? "Skipped, no spec available" : "Skipped", .calm)
            case "blocked": isNotRun ? Outcome("Not run", .calm) : Outcome("Did not complete", .bad)
            default: Outcome(status.isEmpty || status == "pending" ? "Pending" : status, .calm)
            }
        }

        /// Why it did not finish. Nil where the outcome says it all.
        public var problem: String? {
            guard status == "blocked", !isNotRun, let reason = blockedReason.nonEmpty else { return nil }
            return ["timeout": "Timed out", "budget": "Over its budget", "crashed": "Crashed", "cancelled": "Cancelled", "scope_violation": "Scope violation",
                    "base_unresolved": "Base commit not found", "no_spec": "No spec available"][reason] ?? reason
        }

        /// "3 met, 1 unmet"
        public var count: String? {
            guard let criteria, !criteria.isEmpty else { return nil }
            let met = criteria.count { $0.status == "met" }, unmet = criteria.count { $0.status == "unmet" }
            let rest = criteria.count - met - unmet
            return "\(met) met, \(unmet) unmet" + (rest > 0 ? ", \(rest) unverifiable" : "")
        }
    }

    public struct Outcome: Equatable, Sendable {
        public var text: String
        public var tone: InboxItem.Tone
        init(_ text: String, _ tone: InboxItem.Tone) { (self.text, self.tone) = (text, tone) }
        init(verdict: String?) {
            switch verdict {
            case "ACCEPTED": self.init("Accepted", .good)
            case "CHANGES": self.init("Changes requested", .warning)
            case "BLOCKED": self.init("Blocked", .bad)
            default: self.init(verdict.nonEmpty ?? "Pending", .calm)
            }
        }
    }

    public var id: Int64
    public var taskId: Int64
    public var headSha: String
    public var verdict: String?
    public var summary: String?
    public var blockedReason: String?
    public var findings: [Finding]?
    public var gates: [Gate]?
    public var frames: [Frame]?
    public var axes: [Axis]?
    public var standardsChanged: Bool?
    public var partial: Bool?
    public var prNumber: Int?
    public var stale: String?
    public var humanLabel: Label?

    public var outcome: Outcome { Outcome(verdict: verdict) }
    public var isPartial: Bool { partial == true || axes?.contains(where: \.isNotRun) == true }
    public var commit: String { String(headSha.prefix(7)) }
    /// The failing ones first.
    public var sortedGates: [Gate] { (gates ?? []).filter { $0.state == "fail" } + (gates ?? []).filter { $0.state != "fail" } }

    /// In plain words. With several passes the daemon's own summary is a machine's.
    public var sentence: String? {
        guard let axes, !axes.isEmpty else { return summary.nonEmpty }
        func names(_ list: [Axis]) -> String { list.map(\.name).joined(separator: " and ") }
        if isPartial {
            let ran = names(axes.filter { !$0.isNotRun })
            return "Partial review: only the \(ran.isEmpty ? "requested" : ran.lowercased()) axis ran, so it cannot be accepted."
        }
        if verdict.nonEmpty == nil || axes.contains(where: { ["pending", "running"].contains($0.status) }) { return "Review in progress." }
        let failed = axes.filter { $0.status == "blocked" }, done = axes.filter { $0.status == "done" }, skipped = axes.filter { $0.status == "skipped" }
        let stopped = failed.isEmpty ? nil : "\(names(failed)) did not complete."
        switch verdict {
        case "ACCEPTED":
            if let stopped { return stopped }
            if done.isEmpty { return "Review accepted." }
            return skipped.isEmpty ? "Both axes accepted the change." : "\(names(done)) accepted the change; \(names(skipped).lowercased()) had nothing to judge."
        case "CHANGES":
            let asking = done.filter { $0.seatVerdict == "CHANGES" }
            let parts = [asking.isEmpty ? nil : "Changes requested by \(names(asking)).", stopped].compactMap { $0 }
            return parts.isEmpty ? "Changes requested." : parts.joined(separator: " ")
        case "BLOCKED": return "The review was blocked."
        default: return "Review finished."
        }
    }

    public struct FileFindings: Identifiable, Equatable, Sendable {
        public var axis: String?
        public var file: String
        public var findings: [Finding]
        public var id: String { "\(axis ?? "")/\(file)" }
    }

    /// By pass, then by file, then by line.
    public var findingsByFile: [FileFindings] {
        var groups: [FileFindings] = []
        for finding in findings ?? [] {
            if let index = groups.firstIndex(where: { $0.axis == finding.axis.nonEmpty && $0.file == finding.file }) { groups[index].findings.append(finding) } else {
                groups.append(.init(axis: finding.axis.nonEmpty, file: finding.file, findings: [finding]))
            }
        }
        func rank(_ axis: String?) -> Int { axis == "standards" ? 0 : axis == "spec" ? 1 : axis == nil ? 3 : 2 }
        for index in groups.indices { groups[index].findings.sort { $0.line < $1.line } }
        return groups.enumerated().sorted { (rank($0.element.axis), $0.offset) < (rank($1.element.axis), $1.offset) }.map(\.element)
    }

    /// The findings as text for the task's agent. They reach it only when the user hands them over.
    public var prompt: String {
        let head = "Steward review \(id) of task \(taskId) at \(commit): \(outcome.text)"
        let lines = (findings ?? []).map { f in
            var line = "- \(f.file):\(f.line)"
            for tag in [f.axis, f.severity] { if let tag = tag.nonEmpty { line += " [\(tag)]" } }
            line += " \(f.why) (check: \(f.check))"
            if f.axis.nonEmpty != nil, let rule = f.rule.nonEmpty { line += " rule: \(rule)" }
            return line
        }
        return ([head] + (lines.isEmpty ? ["No findings."] : lines)).joined(separator: "\n")
    }
}
