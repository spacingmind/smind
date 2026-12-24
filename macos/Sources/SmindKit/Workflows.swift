import Foundation

/// Steps that run one after another on one task.
public struct Workflow: Decodable, Identifiable, Equatable, Sendable {
    public var id: Int64
    public var name: String
    public var steps: Int
}

public struct WorkflowRun: Decodable, Identifiable, Equatable, Sendable {
    public struct Step: Decodable, Identifiable, Equatable, Sendable {
        public var id: Int64
        public var stepIndex: Int
        public var stepId: String
        public var attempt: Int
        public var status: String
        public var chatId: Int64?
        public var summary, note: String?
    }
    struct View: Decodable, Sendable { var run: WorkflowRun; var steps: [Step]? }

    public var id: Int64
    public var workspaceId: Int64
    public var name: String
    public var status: String
    public var taskId: Int64?
    public var origin, error: String?
    public var startedAt: Date
    public var endedAt: Date?

    public var isRunning: Bool { status == "running" }
    public var canRetry: Bool { ["failed", "stopped"].contains(status) }
    public static func title(of status: String) -> String { status.prefix(1).uppercased() + status.dropFirst() }
}

public struct Workflows: Sendable {
    private struct None: Encodable, Sendable {}
    private struct ID: Encodable, Sendable { var id: Int64; var input: String? }
    let client: RPCClient

    public init(_ client: RPCClient) { self.client = client }

    public func list(in project: Int64) async throws -> [Workflow] {
        struct Params: Encodable, Sendable { var workspaceId: Int64 }
        struct Reply: Decodable, Sendable { var workflows: [Workflow]? }
        return try await client.call("workflow.list", Params(workspaceId: project), as: Reply.self).workflows ?? []
    }

    public func runs() async throws -> [WorkflowRun] {
        struct Reply: Decodable, Sendable { var runs: [WorkflowRun]? }
        return try await client.call("workflow.runs", None(), as: Reply.self).runs ?? []
    }

    public func steps(of run: Int64) async throws -> [WorkflowRun.Step] { try await client.call("workflow.run", ID(id: run), as: WorkflowRun.View.self).steps ?? [] }
    public func start(_ id: Int64, input: String) async throws -> WorkflowRun { try await client.call("workflow.start", ID(id: id, input: input), as: WorkflowRun.View.self).run }
    /// Goes on from the step that stopped it.
    public func retry(_ run: Int64) async throws { try await client.send("workflow.retry", ID(id: run)) }
    public func stop(_ run: Int64) async throws { try await client.send("workflow.stop", ID(id: run)) }
}
