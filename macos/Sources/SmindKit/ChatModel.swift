import Foundation
import Observation

/// One run on screen. Each run is its own observable object, so a streaming run redraws alone.
@MainActor
@Observable
public final class RunEntry: Identifiable {
    public nonisolated let id: String
    public let provider: String
    public let prompt: String
    public let startedAt: Date
    public internal(set) var status: RunStatus
    public internal(set) var error: String?
    public internal(set) var isLoading = true
    /// The daemon left out the oldest events of a very long run.
    public internal(set) var isTruncated = false
    public internal(set) var attachments: [Attachment]
    var fallbackProfileID: Int64?
    /// How it ran, for its footer.
    public internal(set) var summary: RunSummary
    private(set) var timeline = Timeline()
    /// What it wrote has been read, and is not only empty because reading failed.
    private(set) var hasLog = false

    public var items: [TimelineItem] { timeline.items }
    public var pendingPermissions: [PendingPermission] { timeline.pendingPermissions }
    public var pendingQuestions: [PendingQuestion] { timeline.pendingQuestions }
    public var toolServers: [RunToolServer] { timeline.toolServers }
    public var optionsVersion: Int { timeline.optionsVersion }
    public var isRunning: Bool { status == .running }
    /// What the agent wrote, without its tool calls and thoughts.
    public var reply: String {
        items.compactMap { if case .assistant(let text) = $0.kind { text } else { nil } }.joined(separator: "\n\n")
    }

    init(_ run: RunSummary) {
        summary = run
        id = run.id
        provider = run.provider
        prompt = run.prompt
        startedAt = run.startedAt
        status = run.status
        attachments = run.attachments ?? []
        error = run.error.flatMap { $0.isEmpty ? nil : $0 }
    }

    /// Stands for a run of which only the requests are shown.
    convenience init(id: String) {
        self.init(RunSummary(id: id, taskID: 0, chatID: 0, provider: "", prompt: "", status: .running, startedAt: .now))
    }

    func replace(_ timeline: Timeline) { (self.timeline, hasLog) = (timeline, true) }

    func settle(_ status: RunStatus, error: String?) {
        // A list read just before the run ended must not bring it back to life.
        if status == .running, !isRunning { return }
        self.status = status
        if let error, !error.isEmpty { self.error = error }
        if status != .running { timeline.finish() }
    }
}

/// The chats of the selected task and the runs of the selected chat.
/// What the user typed and did not send, by chat.
@MainActor
@Observable
public final class Drafts {
    var texts: [ChatModel.DraftKey: String] = [:]
    var files: [ChatModel.DraftKey: [DraftAttachment]] = [:]
    /// Files picked from the "@" list.
    var mentions: [ChatModel.DraftKey: [String]] = [:]
    /// What a retried prompt named without bytes of its own: files, pull requests and issues.
    var references: [ChatModel.DraftKey: [Attachment]] = [:]
    /// New tasks by id whose first message is sent as soon as their chat knows what to run with.
    @ObservationIgnored var openings: [Int64: Opening] = [:]
    struct Opening {
        var profileID: Int64?
        /// Settings chosen before there was a task. They win over the profile.
        var config: RunConfig?
    }

    /// The unsent texts belong to the daemon they were loaded for and are written out after a short pause.
    @ObservationIgnored private var loadedDaemon: String?
    @ObservationIgnored private var isDirty = false
    @ObservationIgnored private var saving: Task<Void, Never>?
    @ObservationIgnored private let saveDelay: Duration
    @ObservationIgnored private let memory: Memory
    private static let textsKey = "draftTexts"

    public init(memory: Memory = Memory(), saveDelay: Duration = .milliseconds(500)) {
        self.memory = memory
        self.saveDelay = saveDelay
        sync()
    }

    /// Loads the stored texts for the currently selected daemon.
    private func load() {
        let stored: [String: String] = memory.value(Self.textsKey) ?? [:]
        for (name, text) in stored {
            if let key = ChatModel.DraftKey(stored: name), texts[key] == nil { texts[key] = text }
        }
        loadedDaemon = memory.daemon
        isDirty = false
    }

    /// Writes the texts of the daemon they were loaded for, then reads those of the daemon now selected.
    /// Does nothing while the daemon is the same.
    func sync() {
        guard loadedDaemon != memory.daemon else { return }
        flush()
        clear()
        load()
    }

    /// Leaves the current daemon: saves its drafts, drops in-memory attachments/references, and loads the new daemon's drafts once.
    func forgetDaemon() {
        flush()
        if loadedDaemon != memory.daemon {
            clear()
            load()
        } else {
            (files, mentions, references) = (files.filter { $0.key == .home }, [:], [:])
            openings = [:]
        }
    }

    func textChanged() {
        isDirty = true
        guard saving == nil else { return }
        saving = Task { [weak self, saveDelay] in
            try? await Task.sleep(for: saveDelay)
            guard !Task.isCancelled else { return }
            self?.flush()
        }
    }

    /// Called on quit, when a chat is left and when the daemon changes: no text waits for the pause.
    public func flush() {
        saving?.cancel()
        saving = nil
        guard isDirty, let loadedDaemon else { return }
        isDirty = false
        let stored = Dictionary(texts.map { ($0.key.stored, $0.value) }) { _, last in last }
        memory.set(stored, for: Self.textsKey, daemon: loadedDaemon)
    }

    /// Drops every unsent piece of a chat or task that is gone.
    func drop(_ key: ChatModel.DraftKey) {
        files[key] = nil
        mentions[key] = nil
        references[key] = nil
        if texts.removeValue(forKey: key) != nil { textChanged() }
    }

    /// Only the text of a task that does not exist yet belongs to no daemon.
    func clear() {
        (texts, files, mentions, references) = (texts.filter { $0.key == .home }, files.filter { $0.key == .home }, [:], [:])
        openings = [:]
    }
}

@MainActor
@Observable
public final class ChatModel {
    /// How many finished runs load at once, newest first; older ones load on request.
    static let pageSize = 20
    /// Streamed text reaches the screen at most this often. A redraw per token would keep the app busy for nothing.
    static let flushInterval: Duration = .milliseconds(33)

    public private(set) var taskID: Int64?
    public private(set) var chats: [Chat] = []
    public private(set) var chatID: Int64? {
        didSet { if let taskID, let chatID, chatID != oldValue { onOpen(taskID, chatID, isRestoring) } }
    }
    /// Oldest first.
    public private(set) var runs: [RunEntry] = []
    public private(set) var hasEarlierRuns = false
    public private(set) var isLoading = false
    /// In the order they will start.
    public private(set) var queued: [QueueItem] = []
    /// Queued prompts the daemon gave up on while this chat was open.
    public private(set) var unsent: [QueueItem] = []
    /// What the next prompt starts with.
    public let options: RunOptions
    /// Newest first.
    public internal(set) var compactions: [Compaction] = []
    public internal(set) var boundaries: [ChatBoundary] = []
    /// Failed turns of this task that went on elsewhere, by id.
    public internal(set) var successors: [String: RunSummary] = [:]
    /// Where the transcript should scroll next.
    public private(set) var target: Target?
    public struct Target: Equatable, Sendable {
        public var runID: String
        public var itemID: Int?
        /// Tells a second jump to the same place from the first.
        var serial: Int
    }
    public private(set) var error: String?
    public internal(set) var isSending = false
    /// What the find bar last searched, so that a redraw does not search again.
    @ObservationIgnored private var found: (query: String, stamp: Int, hits: [ChatFind.Hit])?
    @ObservationIgnored private(set) var findScans = 0
    static let sendingNow = "Another message is still being sent. Try again when it has gone."

    /// What the composer writes to. Each chat keeps its own unsent text, so it never ends up in front of another agent.
    public enum DraftKey: Hashable, Sendable {
        case chat(Int64)
        /// The task's chat list has not loaded yet: the text moves to the chat that opens.
        case task(Int64)
        /// The first message of a task that the user describes on the home page.
        case home

        var stored: String {
            switch self {
            case .chat(let id): "chat:\(id)"
            case .task(let id): "task:\(id)"
            case .home: "home"
            }
        }

        init?(stored: String) {
            let parts = stored.split(separator: ":")
            switch (parts.first, parts.dropFirst().first.flatMap { Int64($0) }) {
            case ("chat", let id?): self = .chat(id)
            case ("task", let id?): self = .task(id)
            case ("home", nil): self = .home
            default: return nil
            }
        }
    }
    /// Shared by the app's windows, so that a task that moves to another one brings what was typed.
    private let memory: Memory
    private let drafts: Drafts
    public let completer = Completer()
    /// Nil when the daemon takes no attachments.
    public private(set) var attachmentLimits: AttachmentLimits?

    /// The chat to open first in a task. Nil for its newest one.
    @ObservationIgnored var preferredChat: (Int64) -> Int64? = { _ in nil }
    /// The last argument is true when the user did not ask for this chat, but came to its task.
    @ObservationIgnored var onOpen: (_ taskID: Int64, _ chatID: Int64, _ isRestoring: Bool) -> Void = { _, _, _ in }
    @ObservationIgnored private var isRestoring = false
    /// The task's list of chats was read or has changed.
    @ObservationIgnored var onChats: (_ taskID: Int64, _ chatIDs: Set<Int64>) -> Void = { _, _ in }
    @ObservationIgnored private var client: RPCClient?
    /// Every turn of the open chat, oldest first, also those not on screen.
    var history: [RunSummary] = []
    @ObservationIgnored private var workspaceID: Int64?
    /// What the next turn goes on from. Nil until the chat's turns have been read.
    @ObservationIgnored private var basis: RunOptions.Basis?
    @ObservationIgnored private var visibleRuns = ChatModel.pageSize
    @ObservationIgnored private var loadTask: Task<Void, Never>?
    @ObservationIgnored private var streams: [String: Task<Void, Never>] = [:]

    public init(memory: Memory = Memory(), drafts: Drafts? = nil) {
        self.memory = memory
        self.drafts = drafts ?? Drafts(memory: memory)
        self.drafts.sync()
        options = RunOptions(memory: memory)
    }

    public var chat: Chat? { chats.first { $0.id == chatID } }
    public var liveRun: RunEntry? { runs.last { $0.isRunning } }

    // MARK: - Drafts

    public var draftKey: DraftKey? { chatID.map(DraftKey.chat) ?? taskID.map(DraftKey.task) ?? (homeWorkspace == nil ? nil : .home) }

    public func draft(_ key: DraftKey?) -> String { key.flatMap { drafts.texts[$0] } ?? "" }

    /// Takes the key rather than using the open chat: a field may write its last characters after the chat changed.
    public func setDraft(_ text: String, for key: DraftKey?) {
        guard let key else { return }
        guard drafts.texts[key] != (text.isEmpty ? nil : text) else { return }
        drafts.texts[key] = text.isEmpty ? nil : text
        drafts.textChanged()
    }

    /// Puts text from elsewhere in the app into the open chat's draft, below what is there.
    public func quote(_ text: String, language: String = "", about: String = "") {
        guard !text.isEmpty else { return }
        // A fence longer than any in the text.
        let ticks = text.split(whereSeparator: { $0 != "`" }).map(\.count).max() ?? 0
        let fence = String(repeating: "`", count: max(3, ticks + 1))
        append((about.isEmpty ? "" : about + "\n") + "\(fence)\(language)\n\(text)\n\(fence)\n", to: draftKey)
    }

    /// Puts a paragraph at the end of a draft.
    public func append(_ block: String, to key: DraftKey?) {
        guard let key, !block.isEmpty else { return }
        let old = draft(key)
        setDraft(old.isEmpty ? block : old + "\n\n" + block, for: key)
    }

    /// Names a file of the task in the open chat's draft.
    public func mention(_ path: String) {
        guard let key = draftKey else { return }
        let old = draft(key)
        drafts.mentions[key, default: []].append(path)
        setDraft(old + (old.isEmpty || old.last?.isWhitespace == true ? "" : " ") + Mention.token(path) + " ", for: key)
    }

    /// Sends the open chat's draft and clears it. It stays until the daemon has accepted it, and so does anything
    /// typed meanwhile.
    public func sendDraft(_ delivery: Delivery = .queue) async {
        let key = draftKey
        let prompt = draft(key)
        let files = attachments(key)
        guard await send(prompt, delivery, attachments: files) else { return }
        if draft(key) == prompt {
            setDraft("", for: key)
            if let key { (drafts.mentions[key], drafts.references[key]) = (nil, nil) }
        }
        for file in files { detach(file, from: key) }
    }

    /// Puts the picked row of the completion list into the open chat's draft, and says where the caret goes.
    public func complete(_ row: Completer.Row? = nil) async -> Completer.Edit? {
        let key = draftKey
        let picked = row ?? completer.rows.dropFirst(completer.active).first
        // A plugin can take a while to answer. What was typed meanwhile stays.
        let before = draft(key)
        guard let key, let picked, let edit = await completer.pick(picked), draft(key) == before else { return nil }
        if case .file(let path) = picked { drafts.mentions[key, default: []].append(path) }
        setDraft(edit.text, for: key)
        return key == draftKey ? edit : nil
    }

    /// Writes a new task's first message and sends it once its chat is open. Where no agent can run it stays a draft.
    public func start(_ prompt: String, in taskID: Int64, profileID: Int64? = nil) {
        setDraft(prompt, for: .task(taskID))
        drafts.openings[taskID] = .init(profileID: profileID)
    }

    /// The workspace that the home page would start a task in.
    public private(set) var homeWorkspace: Int64?

    /// Shows the draft of a new task, with the settings that one in this workspace would start with.
    public func compose(in workspace: Int64?) {
        guard taskID == nil else { return }
        homeWorkspace = workspace
        // What the user picks there is kept like a chat's own. No chat has an id below zero.
        options.open(chatID: workspace.map { -$0 }, workspaceID: workspace, basis: .nothing)
    }

    /// Makes a task from the home page's draft. Its message is sent once the task is open here. Nil when that failed: then
    /// the draft is as it was.
    public func startFromHome(_ create: (NewTask) async throws -> TaskItem) async -> TaskItem? {
        let prompt = draft(.home), files = attachments(.home)
        guard taskID == nil, let workspace = homeWorkspace, let config = options.config,
              !prompt.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return nil }
        guard !isSending else {
            error = Self.sendingNow
            return nil
        }
        isSending = true
        defer { isSending = false }
        do {
            let task = try await create(NewTask(workspaceID: workspace, title: NewTask.title(from: prompt)))
            error = nil
            setDraft(prompt, for: .task(task.id))
            if !files.isEmpty { drafts.files[.task(task.id)] = files }
            drafts.openings[task.id] = .init(config: config)
            // What was typed meanwhile is for another one.
            if draft(.home) == prompt { setDraft("", for: .home) }
            for file in files { detach(file, from: .home) }
            options.used(config, in: -workspace)
            return task
        } catch {
            self.error = error.localizedDescription
            return nil
        }
    }

    private func sendOpening() {
        guard let taskID, let opening = drafts.openings[taskID], let chatID, options.hasLoaded, basis != nil else { return }
        drafts.openings[taskID] = nil
        if let config = opening.config { options.choose(config) } else if let id = opening.profileID, let profile = options.profiles.first(where: { $0.id == id }) { options.choose(profile: profile) }
        guard options.config != nil, !draft(.chat(chatID)).isEmpty else { return }
        Task { await sendDraft() }
    }

    public func attachments(_ key: DraftKey?) -> [DraftAttachment] { key.flatMap { drafts.files[$0] } ?? [] }

    /// Adds a file to the open chat's draft, or says why it cannot.
    public func attach(name: String, mimeType: String, data: Data) { attach(name, mimeType, data, to: draftKey) }

    /// The key says for which draft: the user may be at another by the time a file is read.
    public func attach(file: URL, mimeType: String, to key: DraftKey?) async {
        guard let limit = attachmentLimits?.maxFileBytes else { return }
        do {
            // Off the main thread, and without reading what is too large anyway.
            let data = try await Task.detached {
                let info = try file.resourceValues(forKeys: [.fileSizeKey, .isDirectoryKey])
                if info.isDirectory == true {
                    throw AttachmentError(errorDescription: "\(file.lastPathComponent) is a folder. Attach the files in it.")
                }
                let handle = try FileHandle(forReadingFrom: file)
                defer { try? handle.close() }
                return try handle.read(upToCount: limit + 1) ?? Data()
            }.value
            attach(file.lastPathComponent, mimeType, data, to: key)
        } catch {
            self.error = error.localizedDescription
        }
    }

    func attach(_ name: String, _ mimeType: String, _ data: Data, to key: DraftKey?) {
        guard let key, let attachmentLimits else { return }
        do {
            let new = try attachmentLimits.admit(name: name, mimeType: mimeType, data: data, after: attachments(key))
            drafts.files[key, default: []].append(new)
        } catch {
            self.error = error.localizedDescription
        }
    }

    public func detach(_ attachment: DraftAttachment, from key: DraftKey?) {
        guard let key else { return }
        drafts.files[key]?.removeAll { $0.id == attachment.id }
    }

    public func references(_ key: DraftKey?) -> [Attachment] { key.flatMap { drafts.references[$0] } ?? [] }

    public func drop(_ reference: Attachment, from key: DraftKey?) {
        guard let key else { return }
        drafts.references[key]?.removeAll { $0.id == reference.id }
    }

    /// Puts what an earlier prompt named, beside its files, with the draft that repeats it.
    func name(_ attachments: [Attachment], with prompt: String, in key: DraftKey) {
        let paths = attachments.compactMap { $0.kind == "file_ref" ? $0.path : nil }
        let inText = Mention.paths(in: prompt, picked: paths)
        drafts.mentions[key, default: []] += inText
        drafts.references[key] = attachments.filter { !$0.hasBytes && !($0.path.map(inText.contains) ?? false) }
    }

    /// The bytes of an attachment of an earlier prompt.
    public func contents(of attachment: Attachment, in run: RunEntry) async throws -> Data {
        struct Params: Encodable, Sendable { var runId, id: String }
        struct Reply: Decodable, Sendable { var data: Data }
        let reply: Reply = try await connected().call("run.attachment", Params(runId: run.id, id: attachment.id))
        return reply.data
    }

    /// Forgets what is tied to ids of the daemon this app leaves for another one.
    public func forgetDaemon() {
        drafts.forgetDaemon()
        completer.disconnected()
        attachmentLimits = nil
        homeWorkspace = nil
        options.forgetDaemon()
    }

    // MARK: - Selection

    public func open(taskID: Int64?) {
        guard taskID != self.taskID else { return }
        drafts.flush()
        self.taskID = taskID
        homeWorkspace = nil
        completer.open(taskID: taskID)
        chats = []
        chatID = nil
        workspaceID = nil
        options.open(chatID: nil, workspaceID: nil, basis: nil)
        resetRuns()
        load()
    }

    public func open(chatID: Int64) {
        guard chatID != self.chatID else { return }
        drafts.flush()
        self.chatID = chatID
        options.open(chatID: chatID, workspaceID: workspaceID, basis: nil)
        resetRuns()
        load()
    }

    public func connected(_ client: RPCClient) {
        self.client = client
        options.onLoad = { [weak self] in self?.sendOpening() }
        options.connected(client)
        completer.connected(client)
        load()
        Task { [weak self] in
            struct Info: Decodable, Sendable { var attachments: AttachmentLimits? }
            guard let info: Info = try? await client.call("daemon.info", NoParams()) else { return }
            guard self?.client === client else { return }
            self?.attachmentLimits = info.attachments
        }
    }

    public func disconnected() {
        client = nil
        options.disconnected()
        completer.disconnected()
        loadTask?.cancel()
        loadTask = nil
        isLoading = false
        cancelStreams()
    }

    public func loadEarlierRuns() {
        visibleRuns += Self.pageSize
        load()
    }

    /// Every prompt of the chat, oldest first, also of turns that are not loaded.
    public var outline: [(id: String, prompt: String)] { history.map { ($0.id, $0.prompt) } }

    /// Scrolls to a turn, and loads the turns down from it where needed.
    public func reveal(_ runID: String, item: Int? = nil) {
        guard let index = history.firstIndex(where: { $0.id == runID }) else { return }
        target = Target(runID: runID, itemID: item, serial: (target?.serial ?? 0) + 1)
        if history.count - index > visibleRuns {
            visibleRuns = history.count - index
            load()
        }
    }

    public func dismissError() { error = nil }

    /// Where the query is in the loaded turns. The text is searched once for each change of the query or of what is
    /// written; asking again for the same gives the same answer.
    public func hits(for query: String) -> [ChatFind.Hit] {
        var hasher = Hasher()
        hasher.combine(runs.count)
        for run in runs {
            hasher.combine(run.id)
            hasher.combine(run.prompt.utf8.count)
            hasher.combine(run.items.count)
            for item in run.items { hasher.combine(item.kind.searchable?.utf8.count) }
        }
        let stamp = hasher.finalize()
        if let found, found.query == query, found.stamp == stamp { return found.hits }
        findScans += 1
        let hits = ChatFind(query, in: runs).hits
        found = (query, stamp, hits)
        return hits
    }

    // MARK: - Actions

    /// What happens to a prompt while a turn is running.
    public enum Delivery: String, Encodable, Sendable {
        case queue
        /// Stops the turn and starts this one.
        case interrupt
        /// Goes into the running turn, where the agent can take it.
        case steer
    }

    public var canSteer: Bool {
        guard let liveRun else { return false }
        return options.provider(liveRun.provider)?.supportsSteer == true
    }

    /// Returns false when the prompt was not accepted, so the composer can keep the text.
    public func send(
        _ prompt: String, _ delivery: Delivery = .queue, attachments: [DraftAttachment] = []
    ) async -> Bool {
        let text = prompt.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty else { return false }
        guard !isSending else {
            error = Self.sendingNow
            return false
        }
        guard client != nil, let chatID else {
            error = "Not connected to the daemon."
            return false
        }
        guard let config = options.config else {
            error = "Choose an agent for this chat first."
            return false
        }
        // The text already names these files: they only help the agent, and never push a real attachment out.
        let picked = draftKey.flatMap { drafts.mentions[$0] } ?? []
        let refs = attachmentLimits?.takesFileRefs == true ? Mention.paths(in: text, picked: picked) : []
        let named = prompt == draft(draftKey) ? references(draftKey).compactMap { AttachmentUpload(reusing: $0, of: "") } : []
        let room = max(0, (attachmentLimits?.maxCount ?? 0) - attachments.count)
        let wanted = named + refs.map(AttachmentUpload.init(mention:))
        let uploads = attachments.map(AttachmentUpload.init) + wanted.prefix(room)
        let dropped = wanted.count - min(room, wanted.count)
        isSending = true
        defer { isSending = false }
        do {
            try await start(
                config, prompt: text, chatID: chatID, delivery, switches: options.switchesProvider, isCustom: options.isCustom, uploads: uploads
            )
            error = nil
            // The prompt went; the files it named beyond the limit did not, and the user should know.
            if dropped > 0 {
                error = "\(dropped) of the referenced files, pull requests or issues were not attached: a message takes up to \(attachmentLimits?.maxCount ?? 0) attachments."
            }
            options.used(config, in: chatID)
            if self.chatID == chatID { load() }
            return true
        } catch {
            self.error = error.localizedDescription
            return false
        }
    }

    /// Hands a prompt to the daemon, which starts, steers or queues it.
    func start(
        _ config: RunConfig, prompt: String, chatID: Int64, _ delivery: Delivery = .queue, switches: Bool = false, isCustom: Bool = false,
        uploads: [AttachmentUpload] = [], notBefore: Date? = nil
    ) async throws {
        struct Params: Encodable, Sendable {
            var taskId: Int64
            var chatId: Int64
            var provider: String
            var prompt: String
            var whenBusy: Delivery
            var permissionMode: String?
            var autoAccept: Bool?
            var thinkingLevel: String?
            var model: String?
            var profileId: Int64?
            var switchProvider: Bool?
            var attachments: [AttachmentUpload]?
            var notBefore: String?
        }
        guard let taskID else { return }
        func unlessEmpty(_ text: String) -> String? { text.isEmpty ? nil : text }
        let _: RunStart = try await connected().call("run.start", Params(
            taskId: taskID, chatId: chatID, provider: config.provider, prompt: prompt, whenBusy: delivery,
            permissionMode: unlessEmpty(config.permissionMode), autoAccept: config.autoAccept ? true : nil,
            thinkingLevel: unlessEmpty(config.thinkingLevel), model: unlessEmpty(config.model),
            // Without an id the daemon keeps the chat's earlier profile, which is right for one changed by hand. 0 says
            // there is none.
            profileId: switches || isCustom ? nil : config.profileID ?? 0,
            switchProvider: switches ? true : nil, attachments: uploads.isEmpty ? nil : uploads,
            notBefore: notBefore.map { $0.formatted(.iso8601) }
        ))
    }

    /// Takes a prompt out of the queue. False when it was too late, since it just started.
    @discardableResult
    public func cancel(_ item: QueueItem) async -> Bool {
        struct Params: Encodable, Sendable { var itemId: Int64 }
        guard let client else {
            error = "Not connected to the daemon."
            return false
        }
        do {
            try await client.send("chat.queueCancel", Params(itemId: item.id))
            queued.removeAll { $0.id == item.id }
            return true
        } catch {
            self.error = "The queued message could not be taken back: \(error.localizedDescription) It may have started already."
            load()
            return false
        }
    }

    /// Whether a queued prompt can come back into the composer: its pictures and files are with the daemon and cannot.
    public func canEdit(_ item: QueueItem) -> Bool {
        !item.isChildUpdate && item.attachments?.contains(where: \.hasBytes) != true
    }

    /// Puts a queued prompt back into the composer, after anything already there, with the files and pull requests it named.
    public func edit(_ item: QueueItem) async {
        let key = draftKey
        if item.status == "cancelled" {
            dismiss(item)
            if !canEdit(item) { error = "The text is back in the composer. Its pictures and files could not come back." }
        } else {
            // Taking it out of the queue would lose them.
            guard canEdit(item) else {
                error = "This message carries pictures or files that cannot come back into the composer."
                return
            }
            guard await cancel(item) else { return }
        }
        let old = draft(key)
        setDraft(old.isEmpty ? item.prompt : old + "\n" + item.prompt, for: key)
        if let key, let named = item.attachments?.filter({ !$0.hasBytes }), !named.isEmpty {
            let before = references(key)
            name(named, with: item.prompt, in: key)
            drafts.references[key] = before + references(key).filter { new in !before.contains { $0.id == new.id } }
        }
    }

    private var dismissedKey: String { "dismissedQueue:\(chatID ?? 0)" }

    public func dismiss(_ item: QueueItem) {
        var ids: Set<Int64> = memory.value(dismissedKey) ?? []
        ids.insert(item.id)
        memory.set(ids, for: dismissedKey)
        unsent.removeAll { $0.id == item.id }
    }

    public func stop(_ run: RunEntry) async {
        struct Params: Encodable, Sendable { var runId: String }
        await perform("run.stop", Params(runId: run.id))
    }

    // An answer throws when it did not reach the agent, so that its card can say so. When it did, the card leaves
    // with the event that closes the request.

    /// A reason goes only with a denial.
    public func answer(
        _ permission: PendingPermission, with option: PermissionOption, reason: String = "", in run: RunEntry
    ) async throws {
        struct Params: Encodable, Sendable {
            var runId: String
            var requestId: String
            var optionId: String
            var reason: String?
        }
        let reason = reason.trimmingCharacters(in: .whitespacesAndNewlines).clamped(to: DenyReason.maxLength)
        try await connected().send("run.respondPermission", Params(
            runId: run.id, requestId: permission.id, optionId: option.id,
            reason: option.allows || reason.isEmpty ? nil : reason
        ))
    }

    /// Allows this command and saves it as always allowed in its project, within the scope the daemon offered.
    public func alwaysAllow(
        _ permission: PendingPermission, with option: PermissionOption, projectCode: Bool, in run: RunEntry
    ) async throws {
        struct Params: Encodable, Sendable {
            var runId: String
            var requestId: String
            var optionId: String
            var scope = "project"
            var allowProjectCode: Bool?
        }
        try await connected().send("run.answerPermission", Params(
            runId: run.id, requestId: permission.id, optionId: option.id, allowProjectCode: projectCode ? true : nil
        ))
    }

    /// The body of a heredoc that the shown command leaves out.
    public func reveal(_ heredoc: PermissionDetail.Heredoc, of permission: PendingPermission) async throws -> HeredocBody {
        struct Params: Encodable, Sendable {
            var permissionId: String
            var index: Int
        }
        return try await connected().call(
            "permission.revealHeredoc", Params(permissionId: permission.id, index: heredoc.index)
        )
    }

    /// The body of a heredoc that a tool call's command leaves out.
    public func reveal(_ heredoc: PermissionDetail.Heredoc, of call: ToolCall, in run: RunEntry) async throws -> HeredocBody {
        struct Params: Encodable, Sendable {
            var runId, toolCallId: String
            var index: Int
        }
        return try await connected().call(
            "run.revealToolHeredoc", Params(runId: run.id, toolCallId: call.callID, index: heredoc.index)
        )
    }

    public func answer(_ question: PendingQuestion, with answers: [QuestionForm.Answer], in run: RunEntry) async throws {
        try await connected().send("run.answerQuestion", QuestionReply(
            runId: run.id, requestId: question.id, action: "answer", answers: answers
        ))
    }

    /// The note tells the agent why.
    public func decline(_ question: PendingQuestion, note: String, in run: RunEntry) async throws {
        let note = note.trimmingCharacters(in: .whitespacesAndNewlines).clamped(to: QuestionForm.maxNote)
        try await connected().send("run.answerQuestion", QuestionReply(
            runId: run.id, requestId: question.id, action: "decline", note: note.isEmpty ? nil : note
        ))
    }

    /// Changes the permission mode of the next turns, and of the running one where its agent can switch.
    public func choose(mode: String? = nil, autoAccept: Bool? = nil) async {
        struct Params: Encodable, Sendable {
            var runId: String
            var modeId: String?
            var autoAccept: Bool?
        }
        if let mode { options.choose(mode: mode) }
        if let autoAccept { options.choose(autoAccept: autoAccept) }
        guard let run = liveRun, run.provider == options.config?.provider, options.provider?.liveModeSwitch == true else { return }
        await perform("run.setPermissionMode", Params(runId: run.id, modeId: mode, autoAccept: autoAccept))
    }

    private struct QuestionReply: Encodable, Sendable {
        var runId: String
        var requestId: String
        var action: String
        var answers: [QuestionForm.Answer]?
        var note: String?
    }

    func connected() throws -> RPCClient {
        guard let client else { throw ConnectionClosedError(reason: "Not connected to the daemon.") }
        return client
    }

    public func newChat() async {
        struct Params: Encodable, Sendable { var taskId: Int64 }
        guard let client, let taskID else { return }
        do {
            let chat: Chat = try await client.call("chat.create", Params(taskId: taskID))
            show(new: chat)
        } catch {
            self.error = error.localizedDescription
        }
    }

    /// Opens a chat this app just made, unless the user has moved on to another task.
    func show(new chat: Chat) {
        guard chat.taskID == taskID else { return }
        if !chats.contains(where: { $0.id == chat.id }) { chats.append(chat) }
        open(chatID: chat.id)
    }

    /// Shows a chat's new state before its event arrives.
    func update(_ chat: Chat) {
        if let index = chats.firstIndex(where: { $0.id == chat.id }) { chats[index] = chat }
    }

    private func perform<P: Encodable & Sendable>(_ method: String, _ params: P) async {
        guard let client else {
            error = "Not connected to the daemon."
            return
        }
        do { try await client.send(method, params) } catch { self.error = error.localizedDescription }
    }

    // MARK: - Live updates

    public func handle(_ n: DaemonNotification) {
        options.handle(n)
        completer.handle(n)
        if n.meansRefetch {
            load()
            return
        }
        switch n.topic {
        case "run.status":
            guard let p = try? n.decode(RunStatusPayload.self), p.chatId == chatID else { return }
            if let run = runs.first(where: { $0.id == p.runId }) {
                run.settle(p.status, error: p.err)
                // The list says how it ended: what it used, why it failed.
                if p.status != .running { load() }
            } else {
                load()
            }
        case "chat.queueUpdated":
            guard let p = try? n.decode(QueuePayload.self), p.chatId == chatID else { return }
            show(queue: p.items ?? [])
        case "task.deleted":
            struct Deleted: Decodable, Sendable { var id: Int64 }
            guard let p = try? n.decode(Deleted.self) else { return }
            drafts.drop(.task(p.id))
            if p.id == taskID {
                for chat in chats { drafts.drop(.chat(chat.id)) }
            }
        case "chat.created", "chat.updated", "chat.archived":
            guard let p = try? n.decode(ChatPayload.self) else { return }
            if p.chat.archivedAt != nil { drafts.drop(.chat(p.chat.id)) }
            guard p.chat.taskID == taskID else { return }
            if p.chat.archivedAt != nil {
                chats.removeAll { $0.id == p.chat.id }
                onChats(p.chat.taskID, Set(chats.map(\.id)))
                if chatID == p.chat.id {
                    chatID = nil
                    resetRuns()
                    load()
                }
            } else if let index = chats.firstIndex(where: { $0.id == p.chat.id }) {
                chats[index] = p.chat
                if p.chat.id == chatID { refreshOptions() }
            } else {
                chats.append(p.chat)
            }
        default: return
        }
    }

    // MARK: - Loading

    /// The chat's last turn. A fork without a turn of its own goes on with what the turn it was forked at ran with.
    private func basis(_ client: RPCClient) async -> RunOptions.Basis {
        struct OfChat: Encodable, Sendable { var chatId: Int64 }
        if let last = history.last { return .init(runID: last.id, config: RunConfig(last)) }
        if let fork = chat?.fork,
           let rows = try? await client.list("run.list", OfChat(chatId: fork.parentChatId), of: RunSummary.self),
           let origin = rows.first(where: { $0.id == fork.forkedAtRunId }) {
            return .init(config: RunConfig(origin))
        }
        return .init(config: chat?.provider.nonEmpty.map(RunConfig.init(provider:)))
    }

    private func refreshOptions() {
        options.open(chatID: chatID, workspaceID: workspaceID, basis: basis)
    }

    private func resetRuns() {
        basis = nil
        cancelStreams()
        runs = []
        history = []
        compactions = []
        boundaries = []
        successors = [:]
        target = nil
        queued = []
        unsent = []
        hasEarlierRuns = false
        visibleRuns = Self.pageSize
        error = nil
    }

    private func cancelStreams() {
        for stream in streams.values { stream.cancel() }
        streams = [:]
    }

    func reload() { load() }

    /// Reads the chat list and the selected chat's runs. Entries already on screen keep their identity and their rows;
    /// only new or unfinished ones fetch events. A newer call replaces one under way.
    private func load() {
        struct OfTask: Encodable, Sendable { var taskId: Int64 }
        struct OfChat: Encodable, Sendable { var chatId: Int64 }
        struct ByID: Encodable, Sendable { var id: Int64 }
        loadTask?.cancel()
        guard let client, let taskID else {
            isLoading = false
            return
        }
        isLoading = true
        loadTask = Task { [weak self] in
            do {
                let chats = try await client.list("chat.list", OfTask(taskId: taskID), of: Chat.self)
                    .filter { $0.archivedAt == nil }
                guard let self, !Task.isCancelled else { return }
                self.chats = chats
                self.onChats(taskID, Set(chats.map(\.id)))
                if self.workspaceID == nil {
                    let task: TaskItem = try await client.call("task.get", ByID(id: taskID))
                    guard !Task.isCancelled else { return }
                    self.workspaceID = task.workspaceID
                }
                if self.chatID == nil || !chats.contains(where: { $0.id == self.chatID }) {
                    let preferred = self.preferredChat(taskID)
                    self.isRestoring = true
                    self.chatID = chats.first { $0.id == preferred }?.id ?? chats.last?.id
                    self.isRestoring = false
                    let early = self.draft(.task(taskID))
                    if let chatID = self.chatID, !early.isEmpty {
                        self.setDraft(self.draft(.chat(chatID)) + early, for: .chat(chatID))
                        self.setDraft("", for: .task(taskID))
                    }
                    if let chatID = self.chatID, let early = drafts.mentions.removeValue(forKey: .task(taskID)) {
                        drafts.mentions[.chat(chatID), default: []] += early
                    }
                    if let chatID = self.chatID, let early = drafts.files.removeValue(forKey: .task(taskID)) {
                        drafts.files[.chat(chatID), default: []] += early
                    }
                }
                guard let chatID = self.chatID else {
                    self.isLoading = false
                    return
                }
                async let runRows = client.list("run.list", OfChat(chatId: chatID), of: RunSummary.self)
                async let queueRows: QueueList = client.call("chat.queueList", OfChat(chatId: chatID))
                let (rows, queue) = try await (runRows, queueRows)
                guard !Task.isCancelled else { return }
                self.show(queue: queue.items ?? [])
                self.show(rows.filter { $0.chatID == chatID }, client)
                self.basis = await self.basis(client)
                guard !Task.isCancelled else { return }
                self.refreshOptions()
                self.isLoading = false
                self.sendOpening()
                await self.loadHistory(of: chatID, client)
            } catch {
                guard let self, !Task.isCancelled else { return }
                self.isLoading = false
                self.error = error.localizedDescription
            }
        }
    }

    /// How old an auto-cancelled prompt may be and still be offered back, and how many are shown at once.
    static let unsentMaxAge: TimeInterval = 7 * 24 * 60 * 60
    static let unsentLimit = 3

    /// The daemon sends every item the chat ever queued.
    private func show(queue items: [QueueItem]) {
        let dismissed: Set<Int64> = memory.value(dismissedKey) ?? []
        let cutoff = Date().addingTimeInterval(-Self.unsentMaxAge)
        unsent = Array(
            items
                .filter { item in
                    item.status == "cancelled" && item.cancelKind == "auto" && !dismissed.contains(item.id)
                        && item.updatedAt.map { $0 >= cutoff } ?? true
                }
                .sorted { ($0.updatedAt ?? .distantPast, $0.id) > ($1.updatedAt ?? .distantPast, $1.id) }
                .prefix(Self.unsentLimit)
        )
        queued = items.filter { $0.status == "queued" }.sorted { ($1.priority ?? 0, $0.id) < ($0.priority ?? 0, $1.id) }
    }

    private func show(_ rows: [RunSummary], _ client: RPCClient) {
        let sorted = rows.sorted { ($0.startedAt, $0.id) < ($1.startedAt, $1.id) }
        history = sorted
        let shown = sorted.suffix(visibleRuns)
        hasEarlierRuns = shown.count < sorted.count
        let known = Dictionary(runs.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        runs = shown.map { row in
            guard let entry = known[row.id] else { return RunEntry(row) }
            entry.settle(row.status, error: row.error)
            if entry.summary != row { entry.summary = row }
            return entry
        }
        let ids = Set(runs.map(\.id))
        for (id, stream) in streams where !ids.contains(id) {
            stream.cancel()
            streams[id] = nil
        }
        // Newest first: that is what is on screen.
        for run in runs.reversed() where run.isLoading && streams[run.id] == nil {
            streams[run.id] = Task { [weak self] in
                if run.isRunning {
                    await Self.follow(run, client)
                } else {
                    await Self.loadLog(run, client)
                }
                guard !Task.isCancelled else { return }
                self?.streams[run.id] = nil
            }
        }
    }

    private struct ByRun: Encodable, Sendable { var runId: String }

    static func readLog(_ run: RunEntry, _ client: RPCClient) async throws {
        let logs: RunLogs = try await client.call("run.logs", ByRun(runId: run.id))
        var timeline = Timeline(events: logs.events ?? [])
        timeline.finish()
        run.replace(timeline)
        run.isTruncated = logs.truncated ?? false
        run.fallbackProfileID = logs.fallbackProfileId
        if let attachments = logs.attachments { run.attachments = attachments }
        run.isLoading = false
    }

    static func loadLog(_ run: RunEntry, _ client: RPCClient) async {
        do { try await readLog(run, client) } catch is CancellationError {
        } catch is ConnectionClosedError {
            // The reconnect loads it again.
        } catch {
            run.error = run.error ?? error.localizedDescription
            run.isLoading = false
        }
    }

    /// Follows a live run. `run.attach` sends the run's history first, then live events, so the rows are rebuilt from
    /// nothing each time. A `resync` means the daemon dropped events for a slow reader: attach again.
    private static func follow(_ run: RunEntry, _ client: RPCClient) async {
        attach: while !Task.isCancelled {
            let screen = Screen(run)
            do {
                for try await event in await client.stream("run.attach", ByRun(runId: run.id)) {
                    if event.name == "resync" { continue attach }
                    guard let params = try? event.decode(RunEvent.self) else { continue }
                    screen.add(params, name: event.name)
                }
                // A cancelled stream ends quietly. `isLoading` stays true, so the next load attaches again.
                if Task.isCancelled { return }
                screen.flush()
                run.isLoading = false
                return
            } catch let failure as RPCError {
                // The daemon answers a stopped or failed run with an error; `run.status` carries how it ended.
                screen.flush()
                run.isLoading = false
                if run.isRunning { run.error = failure.message }
                return
            } catch {
                // The connection ended: the same as above.
                return
            }
        }
    }

    /// Collects a live run's events and shows them together, at most once per `flushInterval`.
    @MainActor
    private final class Screen {
        private let run: RunEntry
        private var timeline = Timeline()
        private var scheduled: Task<Void, Never>?

        init(_ run: RunEntry) { self.run = run }

        func add(_ event: RunEvent, name: String) {
            timeline.apply(event, type: name)
            guard scheduled == nil else { return }
            scheduled = Task { [weak self] in
                try? await Task.sleep(for: ChatModel.flushInterval)
                self?.flush()
            }
        }

        func flush() {
            scheduled?.cancel()
            scheduled = nil
            if !run.isRunning { timeline.finish() }
            run.replace(timeline)
        }
    }
}
