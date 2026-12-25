import AppKit
import SmindKit
import SwiftUI

/// Colors for words and small signs. The system's own orange, green and red are too light for text on a white window.
extension Color {
    static let fine = words(light: (0.07, 0.45, 0.18), dark: (0.35, 0.83, 0.45))
    static let caution = words(light: (0.60, 0.33, 0), dark: (1, 0.70, 0.25))
    static let trouble = words(light: (0.76, 0.11, 0.11), dark: (1, 0.50, 0.47))

    private typealias Parts = (red: Double, green: Double, blue: Double)
    private static func words(light: Parts, dark: Parts) -> Color {
        Color(nsColor: NSColor(name: nil) { look in
            let parts = look.bestMatch(from: [.aqua, .darkAqua]) == .darkAqua ? dark : light
            return NSColor(srgbRed: parts.red, green: parts.green, blue: parts.blue, alpha: 1)
        })
    }
}

extension ShapeStyle where Self == Color {
    static var fine: Color { Color.fine }
    static var caution: Color { Color.caution }
    static var trouble: Color { Color.trouble }
}

extension View {
    /// Has VoiceOver read the text aloud whenever it is another one.
    func announces(_ text: String?) -> some View {
        onChange(of: text, initial: true) { if let text, !text.isEmpty { AccessibilityNotification.Announcement(text).post() } }
    }
}

/// Tells who cannot see the chat what became of the turn.
struct AnnouncesTurns: ViewModifier {
    let chat: ChatModel

    func body(content: Content) -> some View {
        content.onChange(of: ChatNews(chat)) { old, new in
            if let words = new.words(after: old) { AccessibilityNotification.Announcement(words).post() }
        }
    }
}
