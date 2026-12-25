import Foundation

/// What the daemon lets a prompt carry. Older ones say nothing: then this app offers no attachments.
public struct AttachmentLimits: Decodable, Equatable, Sendable {
    public var maxCount: Int
    public var maxImageBytes: Int
    public var maxFileBytes: Int
    public var maxTotalBytes: Int
    /// Types that agents are shown as pictures. Any other image goes as a plain file.
    public var images: [String]
    /// Older daemons do not say.
    var kinds: [String]?

    var takesFileRefs: Bool { kinds?.contains("file_ref") ?? true }
}

/// A file or picture waiting in the composer. It holds its bytes, so a later change of the file does not matter.
public struct DraftAttachment: Identifiable, Equatable, Sendable {
    public let id = UUID()
    public var name: String
    public var mimeType: String
    public var data: Data
    public var isImage: Bool
}

/// An attachment of a prompt that was sent. The bytes load on request.
public struct Attachment: Decodable, Identifiable, Equatable, Sendable {
    public var id: String
    /// "image", "file", "file_ref", "pr" or "issue".
    public var kind: String
    public var name: String?
    public var mimeType: String?
    public var size: Int64?
    public var path: String?
    public var number: Int?
    public var title: String?
    public var url: String?

    public var isImage: Bool { kind == "image" }
    public var hasBytes: Bool { kind == "image" || kind == "file" }

    public var label: String {
        if let number { return "#\(number)" + (title.map { " \($0)" } ?? "") }
        return name ?? path ?? kind
    }
}

public struct AttachmentError: Error, Equatable, LocalizedError {
    public var errorDescription: String?
}

struct AttachmentUpload: Encodable, Sendable {
    var kind: String
    var name: String?
    var mimeType: String?
    var data: Data?
    var path: String?
    /// The earlier turn whose attachment this is.
    var runId: String?
    var id: String?
    var forge: String?
    var number: Int?

    /// Nil for a kind this app does not know.
    init?(reusing old: Attachment, of runID: String) {
        kind = old.kind
        switch old.kind {
        case "image", "file":
            kind = "reuse"
            runId = runID
            id = old.id
        case "file_ref": path = old.path
        case "pr", "issue":
            forge = "github"
            number = old.number
        default: return nil
        }
    }

    init(mention path: String) {
        kind = "file_ref"
        self.path = path
    }

    init(_ draft: DraftAttachment) {
        kind = draft.isImage ? "image" : "file"
        name = draft.name
        mimeType = draft.mimeType
        data = draft.data
    }
}

extension AttachmentLimits {
    /// Checks one more attachment against the limits.
    func admit(name: String, mimeType: String, data: Data, after others: [DraftAttachment]) throws -> DraftAttachment {
        func size(_ bytes: Int) -> String { ByteCountFormatter.string(fromByteCount: Int64(bytes), countStyle: .binary) }
        guard others.count < maxCount else {
            throw AttachmentError(errorDescription: "A message takes up to \(maxCount) attachments.")
        }
        guard !data.isEmpty else { throw AttachmentError(errorDescription: "\(name) is empty.") }
        // A picture over its own limit may still fit as a file.
        let isImage = images.contains(mimeType) && data.count <= maxImageBytes
        guard data.count <= maxFileBytes else {
            throw AttachmentError(errorDescription: "\(name) is too large: a file can have up to \(size(maxFileBytes)).")
        }
        guard others.reduce(data.count, { $0 + $1.data.count }) <= maxTotalBytes else {
            throw AttachmentError(errorDescription: "\(name) does not fit: a message can carry up to \(size(maxTotalBytes)) in all.")
        }
        return DraftAttachment(name: name, mimeType: mimeType, data: data, isImage: isImage)
    }
}
