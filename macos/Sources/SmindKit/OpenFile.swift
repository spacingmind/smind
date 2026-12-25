import Foundation
import Observation

public struct FileStat: Decodable, Equatable, Sendable {
    public var size: Int64
    /// As the daemon writes it: it goes back unchanged to say which version is meant.
    public var mtime: String
    /// "pdf", "text", "image", "office" or "other", from the contents.
    public var kind: String
    public var mime: String
    public var ext: String
    /// The contents are not what the name says.
    public var mismatch: Bool
    public var previewable: Bool
}

/// A file of a task, open in a tab. Edits stay here until they are saved.
@MainActor
@Observable
public final class OpenFile: Identifiable {
    public enum Phase: Equatable, Sendable {
        case loading
        case text
        /// An image or a PDF, whole.
        case preview(FileStat, Data)
        /// Nothing this app can show.
        case other(FileStat)
        case failed(String)
    }
    /// The file on disk is not the one that was read.
    public enum Conflict: Equatable, Sendable { case changed, deleted }

    public let taskID: Int64
    public let path: String
    public private(set) var phase = Phase.loading
    public var text = ""
    public private(set) var saved = ""
    public private(set) var conflict: Conflict?
    public private(set) var isSaving = false
    public private(set) var error: String?
    /// The line to go to, once the text is on screen.
    public var line: Int?

    public var isDirty: Bool { phase == .text && text != saved }
    public var name: String { (path as NSString).lastPathComponent }
    /// Images that are text as well.
    public var isMarkup: Bool { ["svg", "md", "markdown", "html", "htm"].contains((path as NSString).pathExtension.lowercased()) }

    @ObservationIgnored private var mtime = ""
    @ObservationIgnored private var opensAsText = false
    @ObservationIgnored var client: RPCClient?

    static let mostBytes: Int64 = 50 << 20
    static let chunk = 512 << 10

    private struct OfPath: Encodable, Sendable { var taskId: Int64; var path: String }
    private struct Contents: Decodable, Sendable { var content: String; var mtime: String }

    init(taskID: Int64, path: String, client: RPCClient?) {
        self.taskID = taskID
        self.path = path
        self.client = client
    }

    private func daemon() throws -> RPCClient {
        guard let client else { throw ConnectionClosedError(reason: "Not connected to the daemon.") }
        return client
    }

    /// Reads the file, dropping what was typed.
    public func load(asText: Bool = false) async {
        if asText { opensAsText = true }
        await read(asText: opensAsText, keepsEdits: false)
    }

    private func read(asText: Bool, keepsEdits: Bool) async {
        do {
            let stat: FileStat = try await daemon().call("file.stat", OfPath(taskId: taskID, path: path))
            if stat.kind == "text" || asText {
                let file: Contents = try await daemon().call("file.read", OfPath(taskId: taskID, path: path))
                // Typed while this was on its way.
                if keepsEdits, isDirty || isSaving { return conflict = isDirty ? .changed : conflict }
                (text, saved, mtime, phase) = (file.content, file.content, file.mtime, .text)
            } else if ["image", "pdf"].contains(stat.kind), stat.size <= Self.mostBytes {
                mtime = stat.mtime
                phase = .preview(stat, try await contents(stat))
            } else {
                mtime = stat.mtime
                phase = .other(stat)
            }
            (conflict, error) = (nil, nil)
        } catch {
            phase = .failed(error.localizedDescription)
        }
    }

    private func contents(_ stat: FileStat) async throws -> Data {
        struct Range: Encodable, Sendable { var taskId: Int64; var path: String; var offset: Int; var length: Int; var ifMtime: String }
        struct Piece: Decodable, Sendable { var data: Data?; var eof: Bool }
        var all = Data()
        while true {
            let piece: Piece = try await daemon().call(
                "file.readRange", Range(taskId: taskID, path: path, offset: all.count, length: Self.chunk, ifMtime: stat.mtime)
            )
            all += piece.data ?? Data()
            if piece.eof || piece.data?.isEmpty != false { return all }
        }
    }

    /// Looks whether the file changed on disk. An unedited one is read again, an edited one asks.
    public func check() async {
        guard phase != .loading, client != nil, !isSaving else { return }
        do {
            let stat: FileStat = try await daemon().call("file.stat", OfPath(taskId: taskID, path: path))
            guard stat.mtime != mtime, !isSaving else { return }
            if isDirty { conflict = .changed } else { await read(asText: phase == .text || opensAsText, keepsEdits: true) }
        } catch let error as RPCError {
            guard !isSaving else { return }
            if isDirty { conflict = .deleted } else { phase = .failed(error.message) }
        } catch {}
    }

    /// Writes the text, unless the file changed since it was read. `overwriting` writes in any case.
    @discardableResult
    public func save(overwriting: Bool = false) async -> Bool {
        struct Params: Encodable, Sendable { var taskId: Int64; var path, content: String; var expectedMtime: String? }
        struct Written: Decodable, Sendable { var mtime: String }
        guard phase == .text, !isSaving else { return false }
        isSaving = true
        defer { isSaving = false }
        let content = text
        do {
            let file: Written = try await daemon().call(
                "file.write", Params(taskId: taskID, path: path, content: content, expectedMtime: overwriting ? nil : mtime)
            )
            (saved, mtime, conflict, error) = (content, file.mtime, nil, nil)
            return true
        } catch let error as RPCError where error.code == "conflict" || error.code == "conflict_deleted" {
            conflict = error.code == "conflict" ? .changed : .deleted
        } catch {
            self.error = error.localizedDescription
        }
        return false
    }

    public func dismissError() { error = nil }
}

/// Every file that is open in a tab, so that one keeps its edits while another is on screen.
@MainActor
@Observable
public final class Documents: DaemonModel {
    private struct Key: Hashable { var task: Int64; var path: String }
    private var files: [Key: OpenFile] = [:]
    @ObservationIgnored private var client: RPCClient?

    public init() {}

    public func document(_ path: String, in task: Int64) -> OpenFile {
        if let file = files[Key(task: task, path: path)] { return file }
        let file = OpenFile(taskID: task, path: path, client: client)
        files[Key(task: task, path: path)] = file
        if client != nil { Task { await file.load() } }
        return file
    }

    /// The document if it is open, without opening it.
    public func opened(_ path: String, in task: Int64) -> OpenFile? { files[Key(task: task, path: path)] }

    public var unsaved: [OpenFile] { files.values.filter(\.isDirty).sorted { $0.path < $1.path } }

    public func unsaved(in tasks: Set<Int64>) -> [OpenFile] {
        files.values.filter { tasks.contains($0.taskID) && $0.isDirty }.sorted { $0.path < $1.path }
    }

    public func close(_ path: String, in task: Int64) { files[Key(task: task, path: path)] = nil }

    public func close(task: Int64) { files = files.filter { $0.key.task != task } }

    public func handle(_ n: DaemonNotification) {
        struct Archived: Decodable {
            struct Task: Decodable { var id: Int64; enum CodingKeys: String, CodingKey { case id = "ID" } }
            var task: Task
        }
        struct Deleted: Decodable { var id: Int64 }
        switch n.topic {
        case "task.archived":
            if let id = try? n.decode(Archived.self).task.id { close(task: id) }
        case "task.deleted":
            if let id = try? n.decode(Deleted.self).id { close(task: id) }
        default: break
        }
    }

    /// Files of the task may have changed on disk.
    public func check(task: Int64) async {
        for (key, file) in files where key.task == task { await file.check() }
    }

    public func connected(_ client: RPCClient) {
        self.client = client
        for file in files.values {
            file.client = client
            Task { if file.phase == .text { await file.check() } else { await file.load() } }
        }
    }

    public func disconnected() {
        client = nil
        for file in files.values { file.client = nil }
    }

    public func forgetDaemon() { files = [:] }
}
