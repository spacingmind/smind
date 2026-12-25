import SmindKit
import SwiftUI

/// A dollar field built on `Budget.amount` so "." and "," both work in every locale.
struct MoneyField: View {
    let title: String
    @Binding var amount: Double?
    var prompt = ""
    var allowingZero = false
    var allowsEmpty = true
    var zeroNote: String? = nil
    @Binding var isValid: Bool
    @State private var text: String

    init(
        _ title: String,
        amount: Binding<Double?>,
        prompt: String = "",
        allowingZero: Bool = false,
        allowsEmpty: Bool = true,
        zeroNote: String? = nil,
        isValid: Binding<Bool> = .constant(true)
    ) {
        self.title = title
        _amount = amount
        self.prompt = prompt
        self.allowingZero = allowingZero
        self.allowsEmpty = allowsEmpty
        self.zeroNote = zeroNote
        _isValid = isValid
        _text = State(initialValue: amount.wrappedValue.map(Budget.editable) ?? "")
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 8) {
                TextField(title, text: $text, prompt: prompt.isEmpty ? nil : Text(prompt))
                if let shown = parsedLabel {
                    Text(shown)
                        .font(.ui(.caption))
                        .foregroundStyle(.secondary)
                        .monospacedDigit()
                }
            }
            if !isValid {
                Text(allowingZero ? "Enter dollars with at most two decimals (0 or more)." : "Enter dollars above zero with at most two decimals.")
                    .font(.ui(.caption))
                    .foregroundStyle(.caution)
            }
        }
        .onChange(of: text) { _, next in apply(next) }
        .onChange(of: amount) { _, next in
            let current = next.map(Budget.editable) ?? ""
            if parsed(text) != next {
                text = current
                apply(current)
            }
        }
    }

    private var parsedLabel: String? {
        let trimmed = text.trimmingCharacters(in: .whitespaces)
        guard !trimmed.isEmpty, let value = Budget.amount(trimmed, allowingZero: allowingZero) else { return nil }
        if value == 0, let zeroNote { return "\(Budget.dollars(0)) (\(zeroNote))" }
        return Budget.dollars(value)
    }

    private func parsed(_ raw: String) -> Double? {
        let trimmed = raw.trimmingCharacters(in: .whitespaces)
        if trimmed.isEmpty { return nil }
        return Budget.amount(trimmed, allowingZero: allowingZero)
    }

    private func apply(_ raw: String) {
        let trimmed = raw.trimmingCharacters(in: .whitespaces)
        if trimmed.isEmpty {
            isValid = allowsEmpty
            if allowsEmpty { amount = nil }
            return
        }
        if let value = Budget.amount(trimmed, allowingZero: allowingZero) {
            amount = value
            isValid = true
        } else {
            isValid = false
        }
    }
}
