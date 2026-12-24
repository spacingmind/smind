import Foundation
import Observation

/// What an account may still use of its plan, as its provider reports it.
public struct AccountUsage: Decodable, Equatable, Sendable {
    public struct Window: Decodable, Equatable, Sendable {
        public var id: String
        public var label: String
        public var shortLabel: String?
        public var usedPct: Double?
        public var remainingPct: Double?
        public var resetsAt: String?

        public var used: Double? { usedPct ?? remainingPct.map { 100 - $0 } }
    }
    public struct Report: Decodable, Equatable, Sendable {
        public var status: String
        public var planLabel: String?
        public var windows: [Window]?
        public var fetchedAt: String?
    }

    public var accountId: Int64
    public var provider: String
    public var displayName: String?
    public var stale: Bool?
    public var report: Report?
}

/// One line that warns before a plan runs out, or says that it has.
public struct QuotaNotice: Equatable, Sendable {
    public var key: String
    public var text: String
    public var isUsedUp: Bool
    var used: Double
    var resets: Date

    static let warnAt = 90.0
    static let staleAfter: TimeInterval = 30 * 60

    /// The most pressing notice among the accounts of one provider. A window warns only when every account is close to
    /// its end, since the daemon can move on to another account.
    static func pick(
        _ usages: [AccountUsage], accountProvider: String, label: String, dismissed: Set<String>, now: Date = .now
    ) -> QuotaNotice? {
        struct Reading { var account: AccountUsage; var window: AccountUsage.Window; var used: Double; var resets: Date }
        let accounts = usages.filter { $0.provider == accountProvider }
        var groups: [String: [Reading]] = [:]
        for account in accounts where account.stale != true {
            guard let report = account.report, report.status == "available",
                  let fetched = report.fetchedAt.flatMap(Wire.parseDate), now.timeIntervalSince(fetched) <= staleAfter else { continue }
            for window in report.windows ?? [] {
                guard let used = window.used, used.isFinite, let resets = window.resetsAt.flatMap(Wire.parseDate), resets > now else { continue }
                groups[window.id, default: []].append(Reading(account: account, window: window, used: used, resets: resets))
            }
        }
        let notices = groups.compactMap { id, readings -> QuotaNotice? in
            guard readings.allSatisfy({ $0.used >= warnAt }), let worst = readings.max(by: { $0.used < $1.used }) else { return nil }
            let isUsedUp = readings.allSatisfy { $0.used >= 100 }
            let bucket = Int((worst.resets.timeIntervalSince1970 / 300).rounded())
            let key = "\(worst.account.accountId)|\(id)|\(bucket)|\(isUsedUp ? "full" : "warn")"
            guard !dismissed.contains(key) else { return nil }
            let own = worst.window.label.isEmpty ? worst.window.shortLabel ?? id : worst.window.label
            let window = own.lowercased().contains("window") ? own : own + " window"
            let who = accounts.count > 1 ? worst.account.displayName.nonEmpty.map { "\(label) (\($0))" } ?? label : label
            let sameDay = Calendar.current.isDate(worst.resets, inSameDayAs: now)
            let when = worst.resets.formatted(sameDay ? .dateTime.hour().minute() : .dateTime.weekday().hour().minute())
            let what = isUsedUp ? "used up" : "\(Int(worst.used))% used"
            return QuotaNotice(
                key: key, text: "\(who): \(window) \(what), resets \(when)", isUsedUp: isUsedUp, used: worst.used, resets: worst.resets
            )
        }
        return notices.min { a, b in
            if a.isUsedUp != b.isUsedUp { return a.isUsedUp }
            return a.used != b.used ? a.used > b.used : a.resets < b.resets
        }
    }
}

/// Plan usage of every account. The daemon holds the numbers; it asks the providers again only when a window is active.
@MainActor
@Observable
public final class UsageModel {
    public private(set) var accounts: [AccountUsage] = []
    private var dismissed: [String]

    @ObservationIgnored private let memory: Memory
    @ObservationIgnored private var client: RPCClient?
    @ObservationIgnored private var refreshAfter: Date = .distantPast

    private static let key = "dismissedQuotaNotices"
    private struct Params: Encodable, Sendable { var mode: String? }
    private struct Reply: Decodable, Sendable { var ttlSeconds: Double?; var reports: [AccountUsage]? }

    public init(memory: Memory = Memory()) {
        self.memory = memory
        dismissed = memory.value(Self.key) ?? []
    }

    public func connected(_ client: RPCClient) {
        self.client = client
        refreshAfter = .distantPast
        load(Params())
    }

    public func disconnected() { client = nil }

    public func forgetDaemon() {
        accounts = []
        dismissed = memory.value(Self.key) ?? []
    }

    public func handle(_ n: DaemonNotification) {
        if n.meansRefetch { return load(Params()) }
        struct Payload: Decodable { var usage: AccountUsage }
        guard n.topic == "account.usage", let p = try? n.decode(Payload.self) else { return }
        accounts.removeAll { $0.accountId == p.usage.accountId }
        accounts.append(p.usage)
    }

    /// Call while the app is in front. The daemon asks the providers at most once in the time it names.
    public func refreshIfOld() {
        guard client != nil, .now >= refreshAfter else { return }
        refreshAfter = .now + 60
        load(Params(mode: "touch"))
    }

    public func notice(for provider: Provider?) -> QuotaNotice? {
        guard let provider, let account = provider.accountProvider else { return nil }
        return QuotaNotice.pick(accounts, accountProvider: account, label: provider.label, dismissed: Set(dismissed))
    }

    public func dismiss(_ notice: QuotaNotice) {
        dismissed = (dismissed + [notice.key]).suffix(200)
        memory.set(dismissed, for: Self.key)
    }

    private func load(_ params: Params) {
        guard let client else { return }
        Task { [weak self] in
            guard let reply: Reply = try? await client.call("account.usage", params), let self else { return }
            self.accounts = reply.reports ?? []
            if params.mode != nil { self.refreshAfter = .now + (reply.ttlSeconds ?? 300) }
        }
    }
}
