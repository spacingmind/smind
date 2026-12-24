import Foundation

/// Which notices the user wants. The same as the desktop app's, and a sound.
public struct NoticeSettings: Codable, Equatable, Sendable {
    /// Nil until the user has said so either way. Nothing shows before that.
    public var isOn: Bool?
    public var permissions = true
    public var questions = true
    public var failures = true
    public var sound = true

    public init() {}

    func allows(_ kind: Notice.Kind) -> Bool {
        guard isOn == true else { return false }
        return switch kind {
        case .permission: permissions
        case .question: questions
        case .failure: failures
        }
    }
}

/// Something that wants the user, as a banner of the system. The words are fixed: a lock screen shows them to anyone.
public struct Notice: Equatable, Sendable {
    public enum Kind: Sendable { case permission, question, failure }

    public var kind: Kind
    /// The turn it is about, which also tells it from others.
    public var runID: String
    public var taskID: Int64
    public var chatID: Int64?

    public var title: String {
        switch kind {
        case .permission: "sMind: permission needed"
        case .question: "sMind: a question for you"
        case .failure: "sMind: run failed"
        }
    }

    public var body: String {
        switch kind {
        case .permission: "A run needs your approval"
        case .question: "An agent has a question"
        case .failure: "Run failed"
        }
    }
}

public struct Banner: Equatable, Sendable {
    public var title: String
    public var body: String
    /// Where a click goes.
    public var notice: Notice
}

/// Decides which notices become banners and when. Nothing for what is on screen, nothing while the user types unless it
/// takes long, and one banner for several at once. A notice that is held back is not lost: it shows once the user leaves.
@MainActor
public final class Notices {
    /// Where the user is.
    public struct Focus: Equatable, Sendable {
        /// The tasks in front of the user. None while another app is in front.
        public var tasks: Set<Int64>
        public var isTyping: Bool
        public init(tasks: Set<Int64> = [], isTyping: Bool = false) { (self.tasks, self.isTyping) = (tasks, isTyping) }
    }

    /// The longest that typing holds a banner back.
    static let mostHold: Duration = .seconds(30)
    /// Notices this close together share a banner.
    static let window: Duration = .seconds(3)
    static let mostParked = 32

    private struct Parked { var notice: Notice; var since: ContinuousClock.Instant }
    private var parked: [Parked] = []
    private var queued: [Notice] = []
    private var lastBanner: ContinuousClock.Instant?
    private var watch: Task<Void, Never>?

    public var settings: () -> NoticeSettings
    public var focus: () -> Focus = { Focus() }
    /// The turn still waits for the user.
    public var isWaiting: (String) -> Bool = { _ in true }
    public var show: (Banner) -> Void = { _ in }

    public init(settings: @escaping () -> NoticeSettings) { self.settings = settings }

    public func add(_ news: SidebarModel.News) {
        switch news {
        case .waits(let run): add(Notice(kind: run.isQuestion ? .question : .permission, runID: run.id, taskID: run.taskID, chatID: run.chatID))
        case .failed(let run, let task, let chat): add(Notice(kind: .failure, runID: run, taskID: task, chatID: chat))
        }
        watchOver()
    }

    func add(_ notice: Notice, now: ContinuousClock.Instant = .now) {
        guard settings().allows(notice.kind) else { return }
        let focus = focus()
        if focus.tasks.contains(notice.taskID) {
            // A failure is seen where it happened. A request still waits when the user leaves.
            if notice.kind != .failure { park(notice, now) }
        } else if focus.isTyping {
            park(notice, now)
        } else {
            offer(notice, now)
        }
    }

    private func park(_ notice: Notice, _ now: ContinuousClock.Instant) {
        parked.removeAll { $0.notice.runID == notice.runID && $0.notice.kind == notice.kind }
        parked.append(Parked(notice: notice, since: now))
        if parked.count > Self.mostParked { offer(parked.removeFirst().notice, now) }
    }

    private func offer(_ notice: Notice, _ now: ContinuousClock.Instant) {
        if let lastBanner, now - lastBanner < Self.window {
            queued.append(notice)
        } else {
            flush(now)
            lastBanner = now
            show(Banner(title: notice.title, body: notice.body, notice: notice))
        }
    }

    private func isWanted(_ notice: Notice) -> Bool {
        settings().allows(notice.kind) && (notice.kind == .failure || isWaiting(notice.runID))
    }

    private func flush(_ now: ContinuousClock.Instant) {
        if let lastBanner, now - lastBanner < Self.window { return }
        let wanted = queued.filter(isWanted)
        queued = []
        guard let last = wanted.last else { return }
        lastBanner = now
        show(wanted.count == 1
            ? Banner(title: last.title, body: last.body, notice: last)
            : Banner(title: "sMind: \(wanted.count) things need you", body: "Open sMind to see what is waiting.", notice: last))
    }

    /// Lets go of what need not wait any longer.
    public func tick(_ now: ContinuousClock.Instant = .now) {
        let focus = focus()
        var due: [Notice] = []
        parked.removeAll { entry in
            guard isWanted(entry.notice) else { return true }
            if focus.tasks.contains(entry.notice.taskID) { return entry.notice.kind == .failure }
            if focus.isTyping, now - entry.since < Self.mostHold { return false }
            due.append(entry.notice)
            return true
        }
        for notice in due { offer(notice, now) }
        flush(now)
    }

    private func watchOver() {
        guard watch == nil, !(parked.isEmpty && queued.isEmpty) else { return }
        watch = Task { [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(1))
                guard let self else { return }
                self.tick()
                if self.parked.isEmpty, self.queued.isEmpty { break }
            }
            self?.watch = nil
        }
    }

    /// Its tasks belong to a daemon this app leaves.
    public func forgetDaemon() { (parked, queued) = ([], []) }
}
