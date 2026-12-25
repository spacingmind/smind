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
        public var durationSeconds: Double?
        /// "allowed", "allowed_warning" or "rejected", as seen on the daemon's own requests.
        public var status: String?
        /// The daemon would show it first.
        public var summary: Bool?

        public var resets: Date? { resetsAt.flatMap(Wire.parseDate) }
        public var name: String { label.isEmpty ? shortLabel ?? id : label }
        public var used: Double? { usedPct ?? remainingPct.map { 100 - $0 } }
    }
    public struct Report: Decodable, Equatable, Sendable {
        public var status: String
        public var planLabel: String?
        public var windows: [Window]?
        public var fetchedAt: String?
        public var balances: [Lossy<Balance>]?
        public var details: [Lossy<Detail>]?
        public var problem: Lossy<Problem>?
        public var error: String?
        public var fetched: Date? { fetchedAt.flatMap(Wire.parseDate) }
    }
    public struct Balance: Decodable, Equatable, Sendable {
        public var label: String
        public var used: Double?
        public var remaining: Double?
        public var limit: Double?
        public var unit: String?

        /// "$3.20 of $10.00 used"
        public var text: String {
            func say(_ value: Double) -> String {
                unit == "usd" ? value.formatted(.currency(code: "USD")) : value.formatted(.number.precision(.fractionLength(0...1))) + (unit.nonEmpty.map { " \($0)" } ?? "")
            }
            if let used, let limit { return "\(say(used)) of \(say(limit)) used" }
            if let remaining { return "\(say(remaining)) left" }
            return used.map { "\(say($0)) used" } ?? limit.map { "Limit \(say($0))" } ?? "Unknown"
        }
    }
    public struct Detail: Decodable, Equatable, Sendable { public var label: String; public var value: String }
    public struct Problem: Decodable, Equatable, Sendable { public var kind: String; public var detail: String? }
    public struct Cooldown: Decodable, Equatable, Sendable {
        public var until: String
        public var model: String?
        public var end: Date? { Wire.parseDate(until) }
    }

    public var accountId: Int64
    public var provider: String
    public var displayName: String?
    public var stale: Bool?
    public var report: Report?
    /// Set for a provider's own program, which has no account here.
    public var instanceId: String?
    public var nextRefreshAt: String?
    /// Why the daemon would not ask again now: "floor", "budget", "backoff" or "rejected".
    public var refreshBlocked: String?
    public var inFlight: Bool?
    public var lastError: String?
    public var cooldown: Lossy<Cooldown>?
    public var cooldownUntil: String?

    public var key: String { instanceId.map { "instance \($0)" } ?? "account \(accountId)" }
    public var name: String { displayName.nonEmpty ?? provider }
    public func rests(at now: Date = .now) -> Date? {
        (cooldown?.value?.end ?? cooldownUntil.flatMap(Wire.parseDate)).flatMap { $0 > now ? $0 : nil }
    }
    public func pace(of window: Window, now: Date = .now) -> UsagePace? {
        rests(at: now) == nil ? UsagePace(window, fetchedAt: report?.fetchedAt, isStale: stale == true, now: now) : nil
    }

    /// Nothing is wrong with it: its plan just has no limits to show.
    public var hasNoLimits: Bool { report?.problem?.value?.kind == "no_quota" }

    /// Why there are no numbers, or nil.
    public var problem: String? {
        guard let report else { return lastError.nonEmpty.map { "Could not read its usage: \($0)" } }
        if let problem = report.problem?.value {
            switch problem.kind {
            case "expired": return "Its login has expired. Sign in again to see its usage."
            case "rejected": return "The provider refused to tell. Sign in again to see its usage."
            case "no_quota": return "It has no plan limits."
            default: return problem.detail.nonEmpty ?? "Its provider does not tell its usage."
            }
        }
        if report.status == "error" { return "Could not read its usage" + (report.error.nonEmpty.map { ": \($0)" } ?? ".") }
        return report.status == "available" ? nil : "Its provider does not tell its usage."
    }

    /// Plain explanation when a card has neither numbers nor an error, so a row never looks blank.
    public var emptyNote: String? {
        if inFlight == true { return "Checking with the provider…" }
        guard let report else {
            return refreshObstacle ?? "Not checked yet. Click Refresh to ask the provider."
        }
        let hasWindows = !(report.windows ?? []).isEmpty
        let hasBalances = (report.balances ?? []).contains { $0.value != nil }
        let hasDetails = (report.details ?? []).contains { $0.value != nil }
        guard !hasWindows && !hasBalances && !hasDetails else { return nil }
        return "No usage limits reported by this provider."
    }

    /// Why its numbers cannot be read again now, or nil.
    public var refreshObstacle: String? {
        switch refreshBlocked {
        case nil, "": nil
        case "floor": "Read just now"
        case "backoff": "Its provider asks to wait"
        case "budget": "Read too often. Try again later."
        case "rejected": "Sign in again first"
        case let other?: other
        }
    }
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
    /// Of the providers' own programs, such as a second Claude Code.
    public private(set) var instances: [AccountUsage] = []
    /// False when the daemon was told not to look.
    public private(set) var isOn = true
    public private(set) var hasLoaded = false
    public private(set) var error: String?
    /// Windows shown in the sidebar, as "provider/window". Nil until the user chose: then the daemon's own choice counts.
    public private(set) var pins: [String]?
    private var dismissed: [String]

    @ObservationIgnored private let memory: Memory
    @ObservationIgnored private var client: RPCClient?
    @ObservationIgnored private var refreshAfter: Date = .distantPast

    private static let key = "dismissedQuotaNotices"
    private static let pinKey = "usagePins"
    private struct Params: Encodable, Sendable { var mode: String?; var accountIds: [Int64]?; var instanceIds: [String]? }
    private struct Reply: Decodable, Sendable { var enabled: Bool?; var ttlSeconds: Double?; var reports: [AccountUsage]? }

    public init(memory: Memory = Memory()) {
        self.memory = memory
        dismissed = memory.value(Self.key) ?? []
        pins = memory.value(Self.pinKey)
    }

    func daemon() throws -> RPCClient {
        guard let client else { throw ConnectionClosedError(reason: "Not connected to the daemon.") }
        return client
    }

    /// Everything that has numbers or says why not.
    public var reports: [AccountUsage] { accounts.sorted { $0.accountId < $1.accountId } + instances }

    public struct Pinned: Equatable, Sendable, Identifiable {
        public var account: AccountUsage
        public var window: AccountUsage.Window
        public var id: String { "\(account.key)/\(window.id)" }
    }

    /// What the sidebar shows.
    public var pinned: [Pinned] {
        reports.flatMap { account -> [Pinned] in
            guard account.report?.status == "available" else { return [] }
            let windows = (account.report?.windows ?? []).filter { $0.used != nil }
            let marked = windows.filter { $0.summary == true }
            let shown = pins.map { pins in windows.filter { pins.contains(Self.pin(account, $0)) } } ?? (marked.isEmpty ? Array(windows.prefix(1)) : marked)
            return shown.map { Pinned(account: account, window: $0) }
        }
    }

    private static func pin(_ account: AccountUsage, _ window: AccountUsage.Window) -> String { "\(account.provider)/\(window.id)" }
    public func isPinned(_ window: AccountUsage.Window, of account: AccountUsage) -> Bool { pinned.contains { $0.account.key == account.key && $0.window.id == window.id } }

    public func togglePin(_ window: AccountUsage.Window, of account: AccountUsage) {
        // The first choice starts from what was shown.
        var all = pins ?? Array(Set(pinned.map { Self.pin($0.account, $0.window) }))
        let pin = Self.pin(account, window)
        if let index = all.firstIndex(of: pin) { all.remove(at: index) } else { all.append(pin) }
        pins = all
        memory.set(all, for: Self.pinKey)
    }

    /// Asks the provider now, where the daemon allows it.
    public func refresh(_ account: AccountUsage) async throws {
        var params = Params(mode: "refresh")
        if let id = account.instanceId { params.instanceIds = [id] } else { params.accountIds = [account.accountId] }
        let reply: Reply = try await daemon().call(account.instanceId == nil ? "account.usage" : "provider.usage", params)
        for new in reply.reports ?? [] { put(new) }
    }

    private func put(_ new: AccountUsage) {
        if new.instanceId == nil {
            if let index = accounts.firstIndex(where: { $0.accountId == new.accountId }) { accounts[index] = new } else { accounts.append(new) }
        } else if let index = instances.firstIndex(where: { $0.instanceId == new.instanceId }) { instances[index] = new } else { instances.append(new) }
    }

    public func connected(_ client: RPCClient) {
        self.client = client
        refreshAfter = .distantPast
        load(Params())
    }

    public func disconnected() { client = nil }

    public func forgetDaemon() {
        (accounts, instances, isOn, hasLoaded, error) = ([], [], true, false, nil)
        dismissed = memory.value(Self.key) ?? []
        pins = memory.value(Self.pinKey)
    }

    public func handle(_ n: DaemonNotification) {
        if n.meansRefetch { return load(Params()) }
        struct Payload: Decodable { var usage: AccountUsage }
        guard n.topic == "account.usage", let p = try? n.decode(Payload.self) else { return }
        put(p.usage)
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
            async let others: Reply? = try? client.call("provider.usage", params)
            let reply: Reply
            do { reply = try await client.call("account.usage", params) } catch {
                if client === self?.client { self?.error = error.localizedDescription }
                return
            }
            let programs = await others
            guard let self, client === self.client else { return }
            self.accounts = reply.reports ?? []
            if let programs { self.instances = programs.reports ?? [] }
            (self.isOn, self.hasLoaded, self.error) = (reply.enabled ?? true, true, nil)
            if params.mode != nil { self.refreshAfter = .now + (reply.ttlSeconds ?? 300) }
        }
    }
}
