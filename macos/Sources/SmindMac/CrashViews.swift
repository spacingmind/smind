import AppKit
import Observation
import SmindKit
import SwiftUI

/// The reports of this app's crashes. They stay on this Mac.
@MainActor @Observable
final class CrashKeeper {
    private(set) var count = 0
    /// The app crashed since it last started, and the user has not yet said they saw it.
    var latest: CrashReports.Report?
    @ObservationIgnored private let reports: CrashReports?

    init() {
        let library = FileManager.default.urls(for: .libraryDirectory, in: .userDomainMask)[0]
        // Tests and `swift run` have no reports of their own.
        guard Bundle.main.bundleURL.pathExtension == "app", let id = Bundle.main.bundleIdentifier else {
            reports = nil
            return
        }
        reports = CrashReports(
            folder: library.appendingPathComponent("Application Support/\(id)/crashes"), system: library.appendingPathComponent("Logs/DiagnosticReports"), bundleID: id
        )
    }

    func look() {
        let consent = CrashReports.Consent()
        guard let reports, consent.isOn else { return }
        Task {
            // The first time, what is there may be months old. The scan asks the user's answer again before it writes.
            let found = await Task.detached { reports.collect(consent: consent) }.value
            guard consent.isOn else { return recount() }
            count = reports.files.count
            latest = found.last { $0.time > .now - 7 * 86400 }
            if let latest { AppLog.write("last run crashed: \(latest.panicType)") }
        }
    }

    func recount() { count = reports?.files.count ?? 0 }

    func reveal() {
        guard let reports else { return }
        if let last = reports.files.last { NSWorkspace.shared.activateFileViewerSelecting([last]) } else { NSWorkspace.shared.open(reports.folder) }
    }

    func deleteAll() {
        reports?.deleteAll()
        latest = nil
        recount()
    }
}

struct CrashSettings: View {
    @Environment(AppModel.self) private var app
    private let consent: CrashReports.Consent
    @State private var isOn: Bool
    @State private var asks = false

    init(store: UserDefaults = .standard) {
        let consent = CrashReports.Consent(store)
        self.consent = consent
        _isOn = State(initialValue: consent.isOn)
    }

    var body: some View {
        let crashes = app.hub.crashes
        Section {
            Toggle(isOn: Binding(get: { isOn }, set: { isOn = $0; consent.isOn = $0; if $0 { crashes.look() } })) {
                Text("Keep a short report when this app crashes")
                Text("On this Mac only. Nothing is sent. It says where in the code it happened, without any text of yours.")
            }
            LabeledContent(crashes.count == 0 ? "No reports" : "^[\(crashes.count) report](inflect: true)") {
                Button("Show in Finder") { crashes.reveal() }
                Button("Delete All…") { asks = true }
            }
            .disabled(crashes.count == 0)
        } header: {
            Text("Crash Reports")
                .onAppear { crashes.recount() }
                .confirmationDialog("Delete the crash reports of this app?", isPresented: $asks) {
                    Button("Delete All", role: .destructive) { crashes.deleteAll() }
                } message: {
                    Text("The reports that macOS and the daemon keep stay.")
                }
        }
    }
}
