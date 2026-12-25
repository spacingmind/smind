import Foundation

/// A task as one of those that belong to an issue.
public struct IssueTask: Decodable, Identifiable, Equatable, Sendable {
    public struct PR: Decodable, Equatable, Sendable {
        public var number: Int
        public var repo: String?
        public var url: String?
        public var title: String?
        public var state: String?
        /// Only a page on the web is opened, whatever a pull request says it is.
        public var page: URL? { url.flatMap(URL.init(string:)).flatMap { $0.scheme == "https" ? $0 : nil } }
        var key: String { "\((repo ?? "").lowercased())#\(number)" }
    }
    public var id: Int64
    public var title: String
    public var status: String
    public var branch: String?
    public var archivedAt: Date?
    public var relations: [Relation]?
    public var validations: [Validation]?
    public var prSummary: PR?

    enum CodingKeys: String, CodingKey {
        case id = "ID", title = "Title", status = "Status", branch = "Branch", archivedAt = "ArchivedAt", relations, validations, prSummary
    }
}

/// All of a workspace's work on one issue: its tasks, their checks, and their pull requests, each of those once.
public struct IssueWork: Equatable, Sendable {
    public struct Check: Identifiable, Equatable, Sendable {
        public var validation: Validation
        public var task: IssueTask
        public var id: Int64 { validation.id }
    }
    public var tasks: [IssueTask]
    public var checks: [Check]
    public var pullRequests: [IssueTask.PR]

    public init(_ tasks: [IssueTask]) {
        self.tasks = tasks
        checks = tasks.flatMap { task in (task.validations ?? []).map { Check(validation: $0, task: task) } }
        var found: [String: IssueTask.PR] = [:]
        for pr in tasks.compactMap(\.prSummary) where pr.number > 0 {
            guard let old = found[pr.key] else {
                found[pr.key] = pr
                continue
            }
            // One task may know what another does not.
            found[pr.key]?.title = old.title.nonEmpty ?? pr.title
            found[pr.key]?.state = old.state.nonEmpty ?? pr.state
            found[pr.key]?.url = old.url.nonEmpty ?? pr.url
        }
        pullRequests = found.values.sorted { ($0.number, $0.key) < ($1.number, $1.key) }
    }
}

extension SidebarModel {
    /// The daemon goes by titles, branches and pull requests, and takes archived tasks along.
    public func work(onIssue number: Int, in workspace: Int64) async throws -> IssueWork {
        struct Params: Encodable, Sendable { var workspaceId: Int64; var issueNumber: Int }
        return IssueWork(try await daemon().list("task.list", Params(workspaceId: workspace, issueNumber: number)))
    }
}
