import AppKit
import SmindKit
import SwiftUI

extension AppUpdater {
    /// The same key and place as the desktop app's own updates. The feed is made by `scripts/package.sh`.
    static func forThisApp() -> AppUpdater {
        AppUpdater(
            current: Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "0.0.0",
            place: Bundle.main.bundleURL,
            feed: URL(string: "https://github.com/spacingmind/smind/releases/latest/download/native-macos.json")!,
            key: "dW50cnVzdGVkIGNvbW1lbnQ6IG1pbmlzaWduIHB1YmxpYyBrZXk6IEUwRjgxQzdFOThCNUJGRjQKUldUMHY3V1lmaHo0NEFPTDAxTkdrTjlZbUV6cjFaVDJTRHpmb3ZVTURrakJmdmgyTEZKQmkreDEK",
            tools: Tools(fetch: { try await fetch($0) }, download: { try await download($0, $1) }, unpack: { try await unpack($0, into: $1) }, inspect: { try await inspect($0) })
        )
    }

    /// Set only by a release build. One from a branch has a number that says nothing about what is in it.
    static var isRelease: Bool { Bundle.main.object(forInfoDictionaryKey: "SmindRelease") as? Bool == true }

    private struct Problem: LocalizedError { var errorDescription: String? }

    private nonisolated static func fetch(_ url: URL) async throws -> Data {
        let (data, response) = try await URLSession.shared.data(for: URLRequest(url: url, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: 20))
        switch (response as? HTTPURLResponse)?.statusCode {
        case 200: return data
        case 404: throw Problem(errorDescription: "No release has a version of this app yet.")
        case let code: throw Problem(errorDescription: "GitHub answered with \(code ?? 0). Try again later.")
        }
    }

    /// Tells how far a download is. The task itself is the only one that knows.
    private final class Watcher: NSObject, URLSessionTaskDelegate, @unchecked Sendable {
        private let tell: @Sendable (Double) -> Void
        private var observation: NSKeyValueObservation?
        init(_ tell: @escaping @Sendable (Double) -> Void) { self.tell = tell }

        func urlSession(_ session: URLSession, didCreateTask task: URLSessionTask) {
            let tell = tell
            observation = task.progress.observe(\.fractionCompleted) { progress, _ in tell(progress.fractionCompleted) }
        }
    }

    private nonisolated static func download(_ url: URL, _ tell: @escaping @Sendable (Double) -> Void) async throws -> URL {
        let (file, response) = try await URLSession.shared.download(from: url, delegate: Watcher(tell))
        guard (response as? HTTPURLResponse)?.statusCode == 200 else {
            try? FileManager.default.removeItem(at: file)
            throw Problem(errorDescription: "The download failed. Try again later.")
        }
        // The system deletes its own file soon.
        let kept = FileManager.default.temporaryDirectory.appendingPathComponent("smind-update-\(UUID().uuidString).zip")
        try FileManager.default.moveItem(at: file, to: kept)
        return kept
    }

    /// Opens the app again once this process is gone. The user may still say no, for the sake of an unsaved file.
    func restart() {
        let process = Process()
        process.executableURL = URL(fileURLWithPath: "/bin/sh")
        // Gives up after a minute, when the user stayed.
        process.arguments = ["-c", "for i in $(seq 300); do kill -0 \"$1\" 2>/dev/null || exec /usr/bin/open \"$2\"; sleep 0.2; done", "sh", "\(ProcessInfo.processInfo.processIdentifier)", Bundle.main.bundlePath]
        guard (try? process.run()) != nil else { return }
        NSApp.terminate(nil)
    }
}

/// Stays at the foot of the sidebar while there is something to do about an update.
struct UpdateButton: View {
    @Environment(AppModel.self) private var app

    var body: some View {
        let title: String? = switch app.hub.updater.state {
        case .available(let release): "Update to \(release.version)"
        case .downloading, .installing: "Updating"
        case .installed: "Restart to Update"
        case .failed(_, .some): "Update Failed"
        default: nil
        }
        if let title { Button(title) { app.sheet = .appUpdate }.controlSize(.small).buttonStyle(.borderedProminent) }
    }
}

struct AppUpdateSheet: View {
    @Environment(AppModel.self) private var app
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        let updater = app.hub.updater
        VStack(alignment: .leading, spacing: 14) {
            Text(title).font(.ui(.title2).bold())
            content
            HStack {
                Spacer()
                buttons
            }
        }
        .padding(24)
        .frame(width: 460)
        .onDisappear { updater.dismiss() }
    }

    private var title: String {
        switch app.hub.updater.state {
        case .idle, .checking: "Looking for an update"
        case .upToDate: "sMind Native is up to date"
        case .available: "An update is available"
        case .downloading, .installing: "Updating sMind Native"
        case .installed: "The update is installed"
        case .failed(_, let release): release == nil ? "Could not look for an update" : "The update did not work"
        }
    }

    @ViewBuilder private var content: some View {
        let updater = app.hub.updater
        switch updater.state {
        case .idle, .checking: ProgressView().controlSize(.small)
        case .upToDate: Text("You have version \(updater.current).")
        case .available(let release):
            Text("Version \(release.version) is out. You have \(updater.current).")
            if let notes = release.notes {
                ScrollView { MarkdownView(source: notes).frame(maxWidth: .infinity, alignment: .leading) }.frame(maxHeight: 240)
            } else {
                Text("It comes without release notes.").foregroundStyle(.secondary)
            }
        case .downloading(_, let part):
            if let part { ProgressView(value: part) { Text("Downloading") } } else { ProgressView().controlSize(.small) }
        case .installing: ProgressView { Text("Checking its signature and putting it in place") }.controlSize(.small)
        case .installed(let release):
            Text("Version \(release.version) starts the next time the app opens. Agents go on meanwhile: they belong to the daemon, which this does not touch.")
                .fixedSize(horizontal: false, vertical: true)
        case .failed(let why, _): ErrorText(why)
        }
        if !AppUpdater.isRelease, case .available = updater.state {
            Label("This build is from a branch. The release may lack what is in it.", systemImage: "exclamationmark.triangle").foregroundStyle(.caution)
        }
    }

    @ViewBuilder private var buttons: some View {
        let updater = app.hub.updater
        switch updater.state {
        case .available(let release):
            Button("Later") { dismiss() }.keyboardShortcut(.cancelAction)
            Button("Install") { updater.install(release) }.keyboardShortcut(.defaultAction)
        case .downloading:
            Button("Hide") { dismiss() }
            Button("Cancel") { updater.cancel() }.keyboardShortcut(.cancelAction)
        case .installing: Button("Hide") { dismiss() }
        case .installed:
            Button("Later") { dismiss() }.keyboardShortcut(.cancelAction)
            Button("Restart Now") {
                dismiss()
                updater.restart()
            }
            .keyboardShortcut(.defaultAction)
        case .failed(_, let release):
            Button("Close") { dismiss() }.keyboardShortcut(.cancelAction)
            Button("Try Again") { if let release { updater.install(release) } else { Task { await updater.check(isManual: true) } } }.keyboardShortcut(.defaultAction)
        case .idle, .checking, .upToDate: Button("Close") { dismiss() }.keyboardShortcut(.defaultAction)
        }
    }
}
