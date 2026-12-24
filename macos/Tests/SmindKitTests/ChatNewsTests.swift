import Testing
@testable import SmindKit

@MainActor
struct ChatNewsTests {
    private func words(_ old: ChatNews.State, _ new: ChatNews.State, runs: (String?, String?) = ("1", "1"), chats: (Int64?, Int64?) = (1, 1)) -> String? {
        ChatNews(chat: chats.1, run: runs.1, state: new).words(after: ChatNews(chat: chats.0, run: runs.0, state: old))
    }

    @Test func itSaysWhatTheUserWaitsFor() {
        #expect(words(.done, .running, runs: ("1", "2")) == "The agent has started.")
        #expect(words(.running, .asks("")) == "The agent asks for permission.")
        #expect(words(.running, .asks("Which one?")) == "The agent asks: Which one?")
        #expect(words(.asks(""), .done) == "The agent is done.")
        #expect(words(.running, .failed("No key.")) == "The turn ended with an error. No key.")
    }

    @Test func itIsSilentAboutTheRest() {
        // Read from the daemon just now, answered, another chat, the same again.
        #expect(words(.nothing, .done, runs: (nil, "1")) == nil)
        #expect(words(.asks(""), .running) == nil)
        #expect(words(.running, .done, chats: (1, 2)) == nil)
        #expect(words(.running, .running) == nil)
        #expect(words(.done, .done, runs: ("1", "2")) == nil)
    }
}
