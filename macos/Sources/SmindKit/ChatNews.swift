/// How the newest turn of a chat stands, and how to say aloud what has changed.
@MainActor
public struct ChatNews: Equatable {
    enum State: Equatable { case nothing, running, asks(String), done, failed(String) }
    var chat: Int64?
    var run: String?
    var state = State.nothing

    public init(_ model: ChatModel) {
        chat = model.chatID
        guard let last = model.runs.last else { return }
        run = last.id
        state = if let question = last.pendingQuestions.first { .asks(question.request.questions.first?.text ?? "") }
            else if last.pendingPermissions.first != nil { .asks("") }
            else if last.isRunning { .running }
            else if let error = last.error { .failed(error) } else { .done }
    }

    init(chat: Int64?, run: String?, state: State) { (self.chat, self.run, self.state) = (chat, run, state) }

    /// Nil when nothing happened that the user waits for. Another chat is no news.
    public func words(after old: ChatNews) -> String? {
        guard chat != nil, chat == old.chat, self != old else { return nil }
        switch state {
        case .nothing: return nil
        case .running: return run == old.run ? nil : "The agent has started."
        case .asks(let question): return question.isEmpty ? "The agent asks for permission." : "The agent asks: \(question)"
        case .done: return old.isOpen(run) ? "The agent is done." : nil
        case .failed(let error): return old.isOpen(run) ? "The turn ended with an error. \(error)" : nil
        }
    }

    private func isOpen(_ next: String?) -> Bool {
        switch state {
        case .running, .asks: run == next
        default: false
        }
    }
}
