import Foundation

/// Where a plan window is heading, at the rate it was used when its numbers were read. Nil when nothing can be said.
public struct UsagePace: Equatable, Sendable {
    public enum Verdict: Sendable { case onTrack, tight, runsOut }
    public var verdict: Verdict
    /// The share used by the time it resets, in percent.
    public var projected: Double
    public var runsOut: Date?
    public var sampled: Date

    init?(_ window: AccountUsage.Window, fetchedAt: String?, isStale: Bool, now: Date = .now) {
        guard let used = window.used, used >= 0, used < 100, window.status != "rejected", !isStale, let length = window.durationSeconds, length > 0,
              let resets = window.resetsAt.flatMap(Wire.parseDate), let sampled = fetchedAt.flatMap(Wire.parseDate), now < resets else { return nil }
        let start = resets.addingTimeInterval(-length)
        let passed = sampled.timeIntervalSince(start)
        // Too early in the window a rate is only noise, and a sample from outside of it speaks of another one.
        guard sampled < resets, passed >= length * 0.1 else { return nil }
        self.sampled = sampled
        projected = used * length / passed
        verdict = projected > 100 ? .runsOut : projected > 90 ? .tight : .onTrack
        if verdict == .runsOut {
            let end = sampled.addingTimeInterval((100 - used) * passed / used)
            guard now < end else { return nil }
            runsOut = end
        }
    }

    public var text: String {
        switch verdict {
        case .onTrack: "On track to last until the reset"
        case .tight: "Close to the limit by the reset"
        case .runsOut: "May run out around \((runsOut ?? sampled).formatted(date: .omitted, time: .shortened))"
        }
    }
}

/// What agents used, summed by the daemon over one group.
public struct UsageRow: Decodable, Equatable, Sendable, Identifiable {
    public enum Field: String, CaseIterable, Sendable { case inputTokens, cacheReadTokens, cacheWriteTokens, outputTokens, reasoningTokens }

    public var scope: String
    public var key: String
    public var count: Int
    private var inputTokens, outputTokens, cacheReadTokens, cacheWriteTokens, reasoningTokens: Int?
    public var costUsd: Double?
    /// Fields that no run of the group told. Theirs is not a zero.
    var unreported: [String]?
    public var id: String { "\(scope)/\(key)" }

    public subscript(field: Field) -> Int? {
        guard unreported?.contains(field.rawValue) != true else { return nil }
        return switch field {
        case .inputTokens: inputTokens
        case .cacheReadTokens: cacheReadTokens
        case .cacheWriteTokens: cacheWriteTokens
        case .outputTokens: outputTokens
        case .reasoningTokens: reasoningTokens
        }
    }

    /// The sum of what was told, or nil when nothing was.
    public static func sum(_ rows: [UsageRow], _ field: Field) -> (value: Int, isPartial: Bool)? {
        let known = rows.compactMap { $0[field] }
        return known.isEmpty ? nil : (known.reduce(0, +), known.count < rows.count)
    }

    /// Tasks into groups of tasks.
    static func merge(_ rows: [UsageRow], into key: (UsageRow) -> String) -> [UsageRow] {
        Dictionary(grouping: rows, by: key).map { key, rows in
            func total(_ field: Field) -> Int? { sum(rows, field)?.value }
            let costs = rows.compactMap(\.costUsd)
            return UsageRow(
                scope: "runs", key: key, count: rows.map(\.count).reduce(0, +), inputTokens: total(.inputTokens), outputTokens: total(.outputTokens),
                cacheReadTokens: total(.cacheReadTokens), cacheWriteTokens: total(.cacheWriteTokens), reasoningTokens: total(.reasoningTokens),
                costUsd: costs.isEmpty ? nil : costs.reduce(0, +)
            )
        }
        .sorted { ($0.costUsd ?? -1, $1.key) > ($1.costUsd ?? -1, $0.key) }
    }
}

public enum UsageRange: String, CaseIterable, Sendable {
    case today, week, month
    public var title: String { ["Today", "7 Days", "30 Days"][Self.allCases.firstIndex(of: self) ?? 0] }

    func start(now: Date = .now) -> Date {
        switch self {
        case .today: Calendar.current.startOfDay(for: now)
        case .week: now.addingTimeInterval(-7 * 86400)
        case .month: now.addingTimeInterval(-30 * 86400)
        }
    }
}

public enum UsageGrouping: String, CaseIterable, Sendable {
    case task, space, workspace, provider, model
    public var title: String { rawValue.capitalized }
}

/// One day of the past week.
public struct UsageDay: Identifiable, Equatable, Sendable {
    public var start: Date
    /// Nil when it could not be read. Empty when nothing ran.
    public var rows: [UsageRow]?
    public var id: Date { start }

    /// Midnights, oldest first. Counted by the calendar, since a day can have 23 hours.
    static func last(_ count: Int, now: Date = .now, _ calendar: Calendar = .current) -> [Date] {
        let today = calendar.startOfDay(for: now)
        return (0..<count).reversed().compactMap { calendar.date(byAdding: .day, value: -$0, to: today) }
    }
}

/// How well turns went by, over one profile or provider. Nil is unknown.
public struct EfficiencyReport: Decodable, Equatable, Sendable {
    public struct Group: Decodable, Equatable, Sendable, Identifiable {
        public var key: String
        public var label: String
        public var runs: Int
        public var avgTurns: Double?
        public var ttftMedianMs: Double?
        public var ttftP90Ms: Double?
        public var ttftEstimated: Bool?
        public var avgToolCallsPerTurn: Double?
        public var cacheHitRatio: Double?
        public var gapCacheMisses: Int?
        public var sameFileEditSplits: Int?
        public var readOnlyShellSearches: Int?
        public var id: String { key }
    }
    public var aggregates: [Group]?
    public var truncated: Bool?
}

extension UsageModel {
    public func summary(_ grouping: UsageGrouping, _ range: UsageRange, includingProxy: Bool, spaceOf: (Int64) -> Int64?) async throws -> [UsageRow] {
        struct Params: Encodable, Sendable { var scope, groupBy, since: String }
        let rows = try await daemon().list("usage.summary", Params(
            scope: includingProxy ? "all" : "runs", groupBy: grouping == .space ? "task" : grouping.rawValue, since: range.start().formatted(.iso8601)
        ), of: UsageRow.self)
        guard grouping == .space else { return rows }
        return UsageRow.merge(rows) { row in Int64(row.key).flatMap(spaceOf).map(String.init) ?? "" }
    }

    /// Each day by provider, so that one read serves every choice of provider.
    public func week(now: Date = .now) async throws -> [UsageDay] {
        struct Params: Encodable, Sendable { var scope = "runs", groupBy = "provider"; var since, until: String }
        let client = try daemon(), days = UsageDay.last(7, now: now)
        return await withTaskGroup(of: UsageDay.self) { group in
            for (index, start) in days.enumerated() {
                let end = index + 1 < days.count ? days[index + 1] : now.addingTimeInterval(1)
                group.addTask {
                    let params = Params(since: start.formatted(.iso8601), until: end.formatted(.iso8601))
                    return UsageDay(start: start, rows: try? await client.list("usage.summary", params, of: UsageRow.self))
                }
            }
            var found: [UsageDay] = []
            for await day in group { found.append(day) }
            return found.sorted { $0.start < $1.start }
        }
    }

    public func efficiency(byProfile: Bool, _ range: UsageRange) async throws -> EfficiencyReport {
        struct Params: Encodable, Sendable { var groupBy, since: String }
        return try await daemon().call("runs.efficiency", Params(groupBy: byProfile ? "profile" : "provider", since: range.start().formatted(.iso8601)))
    }

    /// Lets a provider be tried again before the daemon would.
    public func endCooldown(of provider: String) async throws {
        struct Params: Encodable, Sendable { var provider: String }
        try await daemon().send("provider.clearCooldown", Params(provider: provider))
    }
}

/// A chat of the past week with what its turns used, as far as they told.
public struct RecentChat: Identifiable, Equatable, Sendable {
    public var id: Int64
    public var taskID: Int64
    public var last: Date
    public var runs: Int
    public var models: [String]
    public var providers: [String]
    public var input: Int?
    public var output: Int?
    /// How much of what the model read came from its cache, 0 to 1.
    public var cacheShare: Double?

    static func all(_ runs: [RunSummary], since start: Date) -> [RecentChat] {
        Dictionary(grouping: runs.filter { $0.startedAt >= start && $0.chatID > 0 }, by: \.chatID).compactMap { id, runs in
            guard let newest = runs.max(by: { $0.startedAt < $1.startedAt }) else { return nil }
            func sum(_ field: (RunUsage) -> Int64?) -> Int? {
                let known = runs.compactMap { $0.usage.flatMap(field) }
                return known.isEmpty ? nil : Int(known.reduce(0, +))
            }
            let input = sum(\.inputTokens), cached = sum(\.cachedInputTokens)
            var chat = RecentChat(
                id: id, taskID: newest.taskID, last: runs.map { $0.finishedAt ?? $0.startedAt }.max() ?? newest.startedAt, runs: runs.count,
                models: Set(runs.compactMap { $0.usage?.model.nonEmpty ?? $0.model.nonEmpty }).sorted(), providers: Set(runs.map(\.provider)).sorted(),
                input: input, output: sum(\.outputTokens)
            )
            if let input, let cached {
                let all = input + cached + (sum(\.cacheWriteTokens) ?? 0)
                chat.cacheShare = all > 0 ? Double(cached) / Double(all) : nil
            }
            return chat
        }
        .sorted { $0.last > $1.last }
    }
}

extension UsageModel {
    public func recentChats(now: Date = .now) async throws -> [RecentChat] {
        RecentChat.all(try await daemon().list("run.list", NoParams()), since: UsageDay.last(7, now: now).first ?? now)
    }
}
