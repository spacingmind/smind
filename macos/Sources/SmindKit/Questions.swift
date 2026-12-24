import Foundation

/// A question an agent waits on. Its text comes from the agent, so a view shows it as plain text and picks nothing in
/// advance.
public struct QuestionRequest: Decodable, Equatable, Sendable {
    public var questions: [Question]
    /// The daemon shortened some of the text.
    public var truncated: Bool?

    public struct Question: Decodable, Identifiable, Equatable, Sendable {
        public var id: String
        public var header: String?
        public var text: String
        /// "single", "multi" or "text".
        public var kind: String
        public var options: [Option]?
        public var allowOther: Bool?

        public var allowsText: Bool { kind == "text" || allowOther == true }
    }

    public struct Option: Decodable, Identifiable, Equatable, Sendable {
        public var id: String
        public var label: String
        public var description: String?
    }
}

public struct PendingQuestion: Identifiable, Equatable, Sendable {
    public var id: String
    public var request: QuestionRequest
}

/// The answers being filled in on a question card.
public struct QuestionForm: Equatable, Sendable {
    public static let maxAnswer = 2000
    public static let maxNote = 500

    public struct Answer: Encodable, Equatable, Sendable {
        public var questionId: String
        public var optionIds: [String]?
        public var text: String?
    }

    public let questions: [QuestionRequest.Question]
    private var chosen: [String: [String]] = [:]
    private var texts: [String: String] = [:]

    public init(_ request: QuestionRequest) { questions = request.questions }

    public func isChosen(_ option: String, in question: String) -> Bool { chosen[question]?.contains(option) == true }
    public func text(in question: String) -> String { texts[question] ?? "" }

    /// Picks an option. With one choice allowed it replaces the other pick, and a typed answer.
    public mutating func toggle(_ option: String, in question: QuestionRequest.Question) {
        if question.kind == "multi" {
            var options = chosen[question.id] ?? []
            if let index = options.firstIndex(of: option) { options.remove(at: index) } else { options.append(option) }
            chosen[question.id] = options
        } else {
            chosen[question.id] = [option]
            texts[question.id] = nil
        }
    }

    public mutating func setText(_ text: String, in question: QuestionRequest.Question) {
        texts[question.id] = text.clamped(to: Self.maxAnswer)
        if question.kind == "single", !text.isEmpty { chosen[question.id] = nil }
    }

    /// Nil until every question has an answer.
    public var answers: [Answer]? {
        let answers = questions.map { question in
            let text = text(in: question.id).trimmingCharacters(in: .whitespacesAndNewlines)
            let options = chosen[question.id] ?? []
            return Answer(questionId: question.id, optionIds: options.isEmpty ? nil : options, text: text.isEmpty ? nil : text)
        }
        return answers.isEmpty || answers.contains { $0.optionIds == nil && $0.text == nil } ? nil : answers
    }

    /// The daemon's refusal of an answer in words to act on.
    public static func explain(_ refusal: String) -> String {
        let known: [(String, String)] = [
            ("unknown option", "That choice is no longer offered. Pick again."),
            ("needs exactly one choice", "Choose one answer for each question."),
            ("needs at least one choice", "Choose at least one answer."),
            ("does not take free text", "That question does not take typed text."),
            ("is longer than", "That text is too long. Shorten it."),
            ("needs a whole number", "That answer is not in the format the agent asked for."),
            ("needs a number", "That answer is not in the format the agent asked for."),
            ("does not match the required format", "That answer is not in the format the agent asked for."),
            ("already resolved", "This question was already answered or has ended."),
            ("not found", "This question was already answered or has ended."),
        ]
        return known.first { refusal.localizedCaseInsensitiveContains($0.0) }?.1 ?? "Couldn't send the answer: \(refusal)"
    }
}
