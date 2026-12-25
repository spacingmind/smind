import SmindKit
import SwiftUI

/// The frame both kinds of cards share: something waits for the user.
struct AskCard<Content: View>: View {
    let title: String
    let symbol: String
    @ViewBuilder let content: Content

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Label(title, systemImage: symbol)
                .font(.ui(.headline))
                .foregroundStyle(.caution)
            content
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(.orange.opacity(0.1), in: .rect(cornerRadius: 12))
        .overlay { RoundedRectangle(cornerRadius: 12).strokeBorder(.orange.opacity(0.35)) }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(title)
    }
}

/// Runs an answer once at a time and keeps why it failed. After a success it stays busy: the card is about to leave.
@MainActor
@Observable
final class Answering {
    private(set) var isBusy = false
    private(set) var error: String?

    func run(explain: @escaping (String) -> String = { "Couldn't send your answer: \($0)" }, _ send: @escaping () async throws -> Void) {
        guard !isBusy else { return }
        isBusy = true
        error = nil
        Task {
            do { try await send() } catch {
                self.error = explain(error.localizedDescription)
                isBusy = false
            }
        }
    }
}

struct AnswerError: View {
    let text: String?

    var body: some View {
        if let text {
            Text(text)
                .foregroundStyle(.trouble)
                .font(.ui(.callout))
                .textSelection(.enabled)
        }
    }
}
