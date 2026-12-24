import Foundation

/// Which files of a worktree another app may open. An agent can write any file there, so the check is strict: a script
/// or a launcher never runs from a click in this app.
public enum OpenWith {
    /// Documents and pictures. Not html or svg, which a browser would open with access to other files.
    static let documents: Set<String> = [
        "pdf", "docx", "doc", "xlsx", "xls", "pptx", "ppt", "odt", "ods", "odp", "rtf", "csv", "txt", "md", "png", "jpg", "jpeg", "gif", "webp",
    ]

    public enum Refusal: Error, Equatable, Sendable, LocalizedError {
        case outside, notAFile, kind

        public var errorDescription: String? {
            switch self {
            case .outside: "That file is outside of the task's folder."
            case .notAFile: "That file no longer exists."
            case .kind: "Only documents and pictures open in their own app. Use an editor for this file."
            }
        }
    }

    public static func isDocument(_ path: String) -> Bool { documents.contains((path as NSString).pathExtension.lowercased()) }

    /// The real place of a file or folder of the worktree, links followed. An editor may open any of them.
    public static func url(_ path: String, in worktree: String) throws -> URL {
        let root = URL(fileURLWithPath: worktree, isDirectory: true).resolvingSymlinksInPath()
        guard !path.isEmpty else { return root }
        let url = root.appendingPathComponent(path).resolvingSymlinksInPath()
        guard url.path.hasPrefix(root.path + "/") else { throw Refusal.outside }
        guard FileManager.default.fileExists(atPath: url.path) else { throw Refusal.notAFile }
        return url
    }

    /// A file for the app that the user has set for its kind.
    public static func document(_ path: String, in worktree: String) throws -> URL {
        let url = try url(path, in: worktree)
        var isFolder: ObjCBool = false
        guard FileManager.default.fileExists(atPath: url.path, isDirectory: &isFolder), !isFolder.boolValue else { throw Refusal.notAFile }
        guard isDocument(url.path) else { throw Refusal.kind }
        return url
    }
}
