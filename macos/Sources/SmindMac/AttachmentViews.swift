import AppKit
import QuickLook
import SmindKit
import SwiftUI
import UniformTypeIdentifiers

extension ChatModel {
    /// Attaches files from Finder. False when none of these is a file.
    @discardableResult
    func attach(_ urls: [URL]) -> Bool {
        let files = urls.filter(\.isFileURL)
        guard attachmentLimits != nil, !files.isEmpty else { return false }
        let key = draftKey
        Task {
            for file in files {
                let type = UTType(filenameExtension: file.pathExtension)?.preferredMIMEType
                await attach(file: file, mimeType: type ?? "application/octet-stream", to: key)
            }
        }
        return true
    }

    /// Attaches copied files or a copied picture. False when the clipboard has text or nothing of use, so that a normal
    /// paste goes on.
    func attach(pasteboard: NSPasteboard) -> Bool {
        let options: [NSPasteboard.ReadingOptionKey: Any] = [.urlReadingFileURLsOnly: true]
        if let urls = pasteboard.readObjects(forClasses: [NSURL.self], options: options) as? [URL], attach(urls) { return true }
        guard pasteboard.string(forType: .string) == nil else { return false }
        for (type, name, mime) in [(NSPasteboard.PasteboardType.png, "Pasted image.png", "image/png"),
                                   (NSPasteboard.PasteboardType("public.jpeg"), "Pasted image.jpg", "image/jpeg")] {
            if let data = pasteboard.data(forType: type) {
                attach(name: name, mimeType: mime, data: data)
                return true
            }
        }
        // Screenshots and many apps copy TIFF, which agents cannot view.
        guard let tiff = pasteboard.data(forType: .tiff),
              let png = NSBitmapImageRep(data: tiff)?.representation(using: .png, properties: [:]) else { return false }
        attach(name: "Pasted image.png", mimeType: "image/png", data: png)
        return true
    }
}

struct AttachButton: View {
    let chat: ChatModel
    @State private var isPicking = false

    var body: some View {
        Button("Attach Files", systemImage: "paperclip") { isPicking = true }
            .labelStyle(.iconOnly)
            .buttonStyle(.borderless)
            .help("Attach files or pictures. You can also drop or paste them.")
            .fileImporter(isPresented: $isPicking, allowedContentTypes: [.item], allowsMultipleSelection: true) { result in
                if case .success(let urls) = result { chat.attach(urls) }
            }
    }
}

/// What will go with the next prompt.
struct AttachmentTray: View {
    let chat: ChatModel

    var body: some View {
        let key = chat.draftKey
        let files = chat.attachments(key), references = chat.references(key)
        if !files.isEmpty || !references.isEmpty {
            ScrollView(.horizontal) {
                HStack(spacing: 8) {
                    ForEach(references) { item in
                        HStack(spacing: 6) {
                            Label(item.label, systemImage: item.number == nil ? "doc.text" : "arrow.triangle.pull").lineLimit(1).frame(maxWidth: 200)
                            Button("Remove \(item.label)", systemImage: "xmark") { chat.drop(item, from: key) }.labelStyle(.iconOnly).buttonStyle(.borderless)
                        }
                        .font(.ui(.callout))
                        .padding(6)
                        .background(.quaternary.opacity(0.5), in: .rect(cornerRadius: 8))
                    }
                    ForEach(files) { file in
                        HStack(spacing: 6) {
                            if file.isImage, let image = NSImage(data: file.data) {
                                Image(nsImage: image)
                                    .resizable()
                                    .scaledToFill()
                                    .frame(width: 34, height: 34)
                                    .clipShape(.rect(cornerRadius: 5))
                                    .accessibilityHidden(true)
                            } else {
                                Image(systemName: "doc").foregroundStyle(.secondary)
                            }
                            VStack(alignment: .leading, spacing: 0) {
                                Text(file.name).lineLimit(1).truncationMode(.middle)
                                Text(file.data.count.formatted(.byteCount(style: .file))).font(.ui(.caption)).foregroundStyle(.secondary)
                            }
                            .frame(maxWidth: 180, alignment: .leading)
                            Button("Remove \(file.name)", systemImage: "xmark") { chat.detach(file, from: key) }
                                .labelStyle(.iconOnly)
                                .buttonStyle(.borderless)
                        }
                        .font(.ui(.callout))
                        .padding(6)
                        .background(.quaternary.opacity(0.5), in: .rect(cornerRadius: 8))
                    }
                }
            }
            .scrollIndicators(.hidden)
        }
    }
}

/// Temporary files written so Quick Look can preview sent attachments.
enum AttachmentTemp {
    static let folderName = "smind-attachments"

    static func folder(in base: URL = FileManager.default.temporaryDirectory) -> URL {
        base.appendingPathComponent(folderName, isDirectory: true)
    }

    static func clean(in base: URL = FileManager.default.temporaryDirectory) {
        try? FileManager.default.removeItem(at: folder(in: base))
    }
}

/// The attachments of a sent prompt. A click opens one in Quick Look, which shows a file and never runs it.
struct SentAttachments: View {
    let chat: ChatModel
    let run: RunEntry
    @State private var preview: URL?
    @State private var error: String?

    var body: some View {
        VStack(alignment: .trailing, spacing: 6) {
            ForEach(run.attachments) { item in
                if item.isImage {
                    Button { open(item) } label: { SentImage(chat: chat, run: run, item: item) }
                        .buttonStyle(.plain)
                        .help(item.label)
                } else if item.hasBytes {
                    Button { open(item) } label: { Label(item.label, systemImage: "doc") }
                } else {
                    Label(item.label, systemImage: item.number == nil ? "doc.text" : "arrow.triangle.pull")
                        .foregroundStyle(.secondary)
                }
            }
            if let error { Text(error).font(.ui(.callout)).foregroundStyle(.trouble) }
        }
        .quickLookPreview($preview)
    }

    private func open(_ item: Attachment) {
        error = nil
        Task {
            do {
                let data = try await chat.contents(of: item, in: run)
                let folder = AttachmentTemp.folder().appendingPathComponent("\(run.id)-\(item.id)")
                try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
                // The name comes from a prompt: only its last part, so it cannot point elsewhere.
                let name = (item.label as NSString).lastPathComponent
                let file = folder.appendingPathComponent(["", ".", "..", "/"].contains(name) ? "attachment" : name)
                try data.write(to: file)
                preview = file
            } catch {
                self.error = error.localizedDescription
            }
        }
    }
}

private struct SentImage: View {
    let chat: ChatModel
    let run: RunEntry
    let item: Attachment
    @State private var image: NSImage?
    @State private var hasFailed = false

    var body: some View {
        Group {
            if let image {
                Image(nsImage: image).resizable().scaledToFill().accessibilityLabel(item.label)
            } else if hasFailed {
                Label(item.label, systemImage: "photo.badge.exclamationmark").foregroundStyle(.secondary)
            } else {
                ProgressView().controlSize(.small)
            }
        }
        .frame(width: 150, height: 150)
        .background(.background.secondary)
        .clipShape(.rect(cornerRadius: 10))
        .accessibilityLabel(item.label)
        .task {
            guard image == nil else { return }
            image = (try? await chat.contents(of: item, in: run)).flatMap(NSImage.init(data:))
            hasFailed = image == nil
        }
    }
}
