import AppKit
import SmindKit
import SwiftUI
import UserNotifications

/// Banners of the system for what wants the user.
@MainActor
@Observable
final class NoticeCenter: NSObject {
    var settings: NoticeSettings {
        didSet { if let data = try? JSONEncoder().encode(settings) { UserDefaults.standard.set(data, forKey: Self.key) } }
    }
    /// What the system says. Nil until it has been asked.
    private(set) var status: UNAuthorizationStatus?
    var error: String?

    @ObservationIgnored private lazy var notices = Notices { [weak self] in self?.settings ?? NoticeSettings() }
    @ObservationIgnored private weak var hub: Hub?
    /// Banners about requests, by the id they were sent with.
    @ObservationIgnored private var sent: [String: String] = [:]
    @ObservationIgnored private var lastTest = Date.distantPast
    private static let key = "notices"

    /// The system has notifications only for an app with a bundle: not for `swift run`, and not in tests.
    private let center = Bundle.main.bundleURL.pathExtension == "app" ? UNUserNotificationCenter.current() : nil
    var isAvailable: Bool { center != nil }

    override init() {
        settings = UserDefaults.standard.data(forKey: Self.key).flatMap { try? JSONDecoder().decode(NoticeSettings.self, from: $0) } ?? NoticeSettings()
        super.init()
    }

    func attach(_ hub: Hub) {
        self.hub = hub
        notices.focus = { [weak hub] in hub?.focus ?? .init() }
        notices.isWaiting = { [weak hub] run in hub?.sidebar.waiting.contains { $0.id == run } ?? false }
        notices.show = { [weak self] in self?.show($0) }
        hub.sidebar.onNews = { [weak self] in self?.notices.add($0) }
    }

    func start() {
        center?.delegate = self
        refresh()
        guard let hub else { return }
        follow { hub.sidebar.waiting.map(\.id) } then: { [weak self] in self?.withdraw(allBut: Set($0)) }
    }

    func tick() { notices.tick() }

    func forgetDaemon() {
        notices.forgetDaemon()
        withdraw(allBut: [])
    }

    // With completion handlers, since the objects of this framework may not cross to its async calls.
    func refresh() {
        center?.getNotificationSettings { @Sendable [weak self] found in
            let status = found.authorizationStatus
            Task { @MainActor in self?.status = status }
        }
    }

    private func show(_ banner: Banner) {
        let id = UUID().uuidString
        if banner.notice.kind != .failure { sent[id] = banner.notice.runID }
        var info: [String: Any] = ["task": banner.notice.taskID, "daemon": hub?.connections.selectedID ?? ""]
        info["chat"] = banner.notice.chatID
        send(id, banner.title, banner.body, info)
    }

    private func send(_ id: String, _ title: String, _ body: String, _ info: [String: Any]) {
        guard let center else { return }
        let content = UNMutableNotificationContent()
        (content.title, content.body, content.userInfo) = (title, body, info)
        if settings.sound { content.sound = .default }
        let request = UNNotificationRequest(identifier: id, content: content, trigger: nil)
        center.add(request) { @Sendable [weak self] failure in
            guard let text = failure?.localizedDescription else { return }
            Task { @MainActor in self?.error = text }
        }
    }

    /// A banner about something that was answered elsewhere only gets in the way.
    private func withdraw(allBut waiting: Set<String>) {
        let old = sent.filter { !waiting.contains($0.value) }.map(\.key)
        guard !old.isEmpty else { return }
        for id in old { sent[id] = nil }
        center?.removeDeliveredNotifications(withIdentifiers: old)
    }

    // MARK: - Settings

    /// Turning them on is when the system asks the user.
    func turnOn() {
        error = nil
        settings.isOn = true
        center?.requestAuthorization(options: [.alert, .sound, .badge]) { @Sendable [weak self] isAllowed, failure in
            let text = failure?.localizedDescription
            Task { @MainActor in
                self?.error = text
                self?.refresh()
                if isAllowed { self?.sendTest() }
            }
        }
    }

    func sendTest() {
        guard -lastTest.timeIntervalSinceNow > 5 else {
            error = "A test notification was just sent. Wait a few seconds and try again."
            return
        }
        (lastTest, error) = (.now, nil)
        send(UUID().uuidString, "sMind: notifications are on", "You will see a banner like this when an agent needs you.", [:])
    }
}

extension NoticeCenter: UNUserNotificationCenterDelegate {
    /// What is on screen was left out before, so whatever comes here shows.
    nonisolated func userNotificationCenter(
        _ center: UNUserNotificationCenter, willPresent notification: UNNotification,
        withCompletionHandler done: @escaping (UNNotificationPresentationOptions) -> Void
    ) {
        done([.banner, .list, .sound])
    }

    nonisolated func userNotificationCenter(
        _ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse, withCompletionHandler done: @escaping () -> Void
    ) {
        let info = response.notification.request.content.userInfo
        let (task, chat, daemon) = (info["task"] as? Int64, info["chat"] as? Int64, info["daemon"] as? String)
        Task { @MainActor in
            guard let hub = self.hub else { return }
            // Another daemon's task 7 is not this one's.
            if let task, daemon == hub.connections.selectedID { hub.open(task: task, chat: chat) } else { hub.bringForward() }
        }
        done()
    }
}

struct NoticePreferences: View {
    @Environment(AppModel.self) private var app

    var body: some View {
        @Bindable var center = app.hub.notices
        let isOn = center.settings.isOn == true
        Form {
            Section("Notifications") {
                LabeledContent {
                    if isOn {
                        Button("Send a Test") { center.sendTest() }
                        Button("Turn Off") { center.settings.isOn = false }
                    } else {
                        Button("Turn On…") { center.turnOn() }
                    }
                } label: {
                    Text(isOn ? "Notifications are on" : "Notifications are off")
                    Text(isOn ? "Nothing shows for a task you are looking at." : "macOS asks for your permission when you turn them on.")
                }
                .disabled(!center.isAvailable)
                if isOn, center.status == .denied {
                    LabeledContent {
                        Button("Open System Settings") {
                            if let url = URL(string: "x-apple.systempreferences:com.apple.Notifications-Settings.extension") { NSWorkspace.shared.open(url) }
                        }
                    } label: {
                        Label("macOS blocks notifications from sMind Native.", systemImage: "exclamationmark.triangle")
                    }
                }
                Group {
                    Toggle(isOn: $center.settings.permissions) { Text("Permission requests"); Text("A run needs your approval.") }
                    Toggle(isOn: $center.settings.questions) { Text("Questions from agents"); Text("An agent asked you something.") }
                    Toggle(isOn: $center.settings.failures) { Text("Failed runs"); Text("A run ended with an error.") }
                    Toggle("Play a sound", isOn: $center.settings.sound)
                }
                .disabled(!isOn)
                if let error = center.error { Label(error, systemImage: "exclamationmark.triangle").foregroundStyle(.trouble) }
            }
            PushSettings()
            Text("Banners never show what an agent wrote or a task’s name, since a locked screen shows them too.").font(.ui(.callout)).foregroundStyle(.secondary)
        }
        .formStyle(.grouped)
        .onAppear { center.refresh() }
    }
}
