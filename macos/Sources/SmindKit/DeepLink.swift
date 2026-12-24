import Foundation

/// `smind://task/<id>` or `smind://workspace/<id>/task/<id>`. A link only ever shows a task: any program or page can
/// open one.
public struct DeepLink: Equatable, Sendable {
    public static let scheme = "smind"

    public var taskID: Int64
    public var workspaceID: Int64?

    public init(taskID: Int64, workspaceID: Int64? = nil) { (self.taskID, self.workspaceID) = (taskID, workspaceID) }

    public init?(_ url: URL) {
        guard url.scheme?.lowercased() == Self.scheme, url.query == nil, url.user == nil, url.port == nil, let host = url.host else { return nil }
        let parts = [host] + url.path.split(separator: "/").map(String.init)
        func id(_ text: String) -> Int64? { Int64(text).flatMap { $0 > 0 ? $0 : nil } }
        switch parts.count {
        case 2 where parts[0] == "task":
            guard let task = id(parts[1]) else { return nil }
            self.init(taskID: task)
        case 4 where parts[0] == "workspace" && parts[2] == "task":
            guard let workspace = id(parts[1]), let task = id(parts[3]) else { return nil }
            self.init(taskID: task, workspaceID: workspace)
        default: return nil
        }
    }

    public var url: URL? { URL(string: "\(Self.scheme)://" + (workspaceID.map { "workspace/\($0)/" } ?? "") + "task/\(taskID)") }
}
