import Foundation
import os

/// What the app noticed, for a person who looks into a problem. No text of chats, prompts or files goes in.
enum AppLog {
    static let folder: URL = {
        let library = FileManager.default.urls(for: .libraryDirectory, in: .userDomainMask)[0]
        return library.appendingPathComponent("Logs/dev.spacingmind.native")
    }()
    static let file = folder.appendingPathComponent("app.log")
    private static let mostBytes = 1_000_000
    private static let queue = DispatchQueue(label: "dev.spacingmind.native.log")
    /// Tests and `swift run` leave no file behind.
    private static let isOn = Bundle.main.bundleURL.pathExtension == "app"

    static func write(_ line: String) {
        guard isOn else { return }
        queue.async {
            try? FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
            let size = (try? file.resourceValues(forKeys: [.fileSizeKey]).fileSize) ?? 0
            if size > mostBytes {
                let old = folder.appendingPathComponent("app.old.log")
                try? FileManager.default.removeItem(at: old)
                try? FileManager.default.moveItem(at: file, to: old)
            }
            if !FileManager.default.fileExists(atPath: file.path) { FileManager.default.createFile(atPath: file.path, contents: nil, attributes: [.posixPermissions: 0o600]) }
            guard let handle = try? FileHandle(forWritingTo: file) else { return }
            defer { try? handle.close() }
            _ = try? handle.seekToEnd()
            try? handle.write(contentsOf: Data("\(Date.now.ISO8601Format()) \(line)\n".utf8))
        }
    }
}
