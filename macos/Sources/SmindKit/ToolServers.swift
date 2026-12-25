import Foundation

/// A server of tools that agents get, over the Model Context Protocol.
public struct ToolServer: Decodable, Identifiable, Equatable, Sendable {
    public var id: Int64
    public var name: String
    public var transport: String
    public var command: String?
    public var args: [String]?
    /// The daemon tells the names only. In place of each value stands a mark.
    public var env: [String: String]?
    public var url: String?
    public var headers: [String: String]?
    public var enabled: Bool
    public var owner: String?
    public var readOnly: Bool?

    public var isOwned: Bool { readOnly == true || owner?.isEmpty == false }

    public var summary: String {
        var parts = [transport == "stdio" ? ([command ?? ""] + (args ?? [])).joined(separator: " ") : url ?? ""]
        if let count = env?.count, count > 0 { parts.append(count == 1 ? "1 variable" : "\(count) variables") }
        if let count = headers?.count, count > 0 { parts.append(count == 1 ? "1 header" : "\(count) headers") }
        return parts.filter { !$0.isEmpty }.joined(separator: " · ")
    }
}

/// A tool server while it is being written.
public struct ToolServerDraft: Equatable, Sendable {
    /// A variable or a header.
    public struct Entry: Identifiable, Equatable, Sendable {
        public let id = UUID()
        public var name: String
        /// What the user typed. A stored value is not known here.
        public var value: String
        /// The name that the daemon has a value for.
        var stored: String?
        /// It keeps its value: the daemon has one for this very name, and nothing else was typed.
        public var isKept: Bool { value.isEmpty && stored != nil && stored == name.trimmingCharacters(in: .whitespaces) }

        public init(name: String = "", value: String = "") { (self.name, self.value) = (name, value) }
        init(stored name: String) { (self.name, value, stored) = (name, "", name) }
    }

    static let kept = "[redacted]"
    public static let transports = ["stdio", "http", "sse"]

    public var id: Int64?
    public var name = ""
    public var transport = "stdio"
    public var command = ""
    /// One on each line.
    public var arguments = ""
    public var variables: [Entry] = []
    public var url = ""
    public var headers: [Entry] = []
    public var isProgram: Bool { transport == "stdio" }

    public init() {}

    public init(_ server: ToolServer) {
        (id, name, transport) = (server.id, server.name, server.transport)
        command = server.command ?? ""
        arguments = (server.args ?? []).joined(separator: "\n")
        url = server.url ?? ""
        variables = (server.env ?? [:]).keys.sorted().map(Entry.init(stored:))
        headers = (server.headers ?? [:]).keys.sorted().map(Entry.init(stored:))
    }

    /// A browser without a window, for agents that have to look at pages.
    public mutating func fillPlaywright() {
        if name.isEmpty { name = "playwright" }
        (transport, command, arguments) = ("stdio", "npx", "-y\n@playwright/mcp@latest\n--headless")
    }

    /// Why it cannot be saved, or nil.
    public var problem: String? {
        let name = name.trimmingCharacters(in: .whitespaces)
        if name.isEmpty { return "It needs a name." }
        if !name.unicodeScalars.allSatisfy({ $0.isASCII && ($0.properties.isAlphabetic || ("0"..."9").contains($0)) || $0 == "_" || $0 == "-" }) {
            return "A name has only letters, digits, _ and -."
        }
        if isProgram, command.allSatisfy(\.isWhitespace) { return "It needs a command." }
        if !isProgram, url.allSatisfy(\.isWhitespace) { return "It needs an address." }
        var seen: Set<String> = []
        for entry in isProgram ? variables : headers {
            let name = entry.name.trimmingCharacters(in: .whitespaces)
            if name.isEmpty {
                if entry.value.isEmpty { continue }
                return "Every value needs a name."
            }
            if entry.value.isEmpty, !entry.isKept { return "\(name) needs a value." }
            if !seen.insert(name).inserted { return "\(name) is there twice." }
        }
        return nil
    }

    struct Params: Encodable, Equatable, Sendable {
        var id: Int64?
        var name, transport, command: String
        var args: [String]
        var env: [String: String]
        var url: String
        var headers: [String: String]
    }

    var params: Params {
        func values(_ entries: [Entry]) -> [String: String] {
            Dictionary(entries.map { ($0.name.trimmingCharacters(in: .whitespaces), $0.isKept ? Self.kept : $0.value) }.filter { !$0.0.isEmpty }) { _, last in last }
        }
        return Params(
            id: id, name: name.trimmingCharacters(in: .whitespaces), transport: transport, command: isProgram ? command.trimmingCharacters(in: .whitespaces) : "",
            args: isProgram ? arguments.split(separator: "\n").map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty } : [],
            env: isProgram ? values(variables) : [:], url: isProgram ? "" : url.trimmingCharacters(in: .whitespaces), headers: isProgram ? [:] : values(headers)
        )
    }
}

public struct ToolServers: Sendable {
    struct None: Encodable, Sendable {}
    struct ID: Encodable, Sendable { var id: Int64; var enabled: Bool? }
    let client: RPCClient

    public init(_ client: RPCClient) { self.client = client }

    public func list() async throws -> [ToolServer] { try await client.list("mcp.list", None()) }
    @discardableResult
    public func save(_ draft: ToolServerDraft) async throws -> ToolServer { try await client.call(draft.id == nil ? "mcp.create" : "mcp.update", draft.params) }
    public func turn(_ id: Int64, on: Bool) async throws { try await client.send("mcp.setEnabled", ID(id: id, enabled: on)) }
    public func delete(_ id: Int64) async throws { try await client.send("mcp.delete", ID(id: id)) }
}
