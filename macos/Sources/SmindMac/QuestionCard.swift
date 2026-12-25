import SmindKit
import SwiftUI

struct QuestionCard: View {
    @Environment(AppModel.self) private var app
    let run: RunEntry
    let pending: PendingQuestion
    @State private var form: QuestionForm
    @State private var note = ""
    @State private var answering = Answering()

    init(run: RunEntry, pending: PendingQuestion) {
        self.run = run
        self.pending = pending
        _form = State(initialValue: QuestionForm(pending.request))
    }

    var body: some View {
        AskCard(title: "The agent has a question", symbol: "questionmark.bubble.fill") {
            if pending.request.truncated == true {
                Text("Some of this text was shortened.").font(.ui(.callout)).foregroundStyle(.secondary)
            }
            if form.questions.isEmpty {
                Text("This app can't show this question. Decline it, or answer it in the sMind app.")
            }
            VStack(alignment: .leading, spacing: 14) {
                ForEach(form.questions) { question in field(question) }
            }
            .disabled(answering.isBusy)
            AnswerError(text: answering.error)
            HStack {
                Button("Submit") {
                    guard let answers = form.answers else { return }
                    answering.run(explain: QuestionForm.explain) { try await app.chat.answer(pending, with: answers, in: run) }
                }
                .buttonStyle(.borderedProminent)
                .disabled(form.answers == nil)
                .help(form.answers == nil ? "Answer every question to submit" : "")
                Button("Decline") {
                    answering.run(explain: QuestionForm.explain) { try await app.chat.decline(pending, note: note, in: run) }
                }
                TextField("Note for the agent, sent only if you decline (optional)", text: $note)
                    .onChange(of: note) { note = note.clamped(to: QuestionForm.maxNote) }
            }
            .disabled(answering.isBusy)
        }
    }

    private func field(_ question: QuestionRequest.Question) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            if let header = question.header { Text(header).font(.ui(.caption)).foregroundStyle(.secondary) }
            Text(verbatim: question.text).textSelection(.enabled)
            ForEach(question.options ?? []) { option in choice(option, in: question) }
            if question.allowsText {
                let text = Binding(get: { form.text(in: question.id) }, set: { form.setText($0, in: question) })
                TextField(question.kind == "text" ? "Your answer" : "Another answer", text: text, axis: .vertical)
                    .lineLimit((question.kind == "text" ? 2 : 1)...6)
            }
        }
    }

    private func choice(_ option: QuestionRequest.Option, in question: QuestionRequest.Question) -> some View {
        let isChosen = form.isChosen(option.id, in: question.id)
        let symbol = question.kind == "multi"
            ? (isChosen ? "checkmark.square.fill" : "square")
            : (isChosen ? "largecircle.fill.circle" : "circle")
        return Button { form.toggle(option.id, in: question) } label: {
            HStack(alignment: .firstTextBaseline, spacing: 7) {
                Image(systemName: symbol).accessibilityHidden(true).foregroundStyle(isChosen ? AnyShapeStyle(.tint) : AnyShapeStyle(.secondary))
                VStack(alignment: .leading, spacing: 1) {
                    Text(verbatim: option.label)
                    if let description = option.description {
                        Text(verbatim: description).font(.ui(.callout)).foregroundStyle(.secondary)
                    }
                }
            }
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(isChosen ? .isSelected : [])
    }
}
