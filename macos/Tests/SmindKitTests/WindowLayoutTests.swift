import Testing
@testable import SmindKit

struct WindowLayoutTests {
    /// The end of the chat is where the user looks, and where a lazy list's estimate showed an empty area.
    @Test func theNewestTurnsAreNeverLeftToTheLazyList() {
        for count in 1...12 {
            let first = ChatLayout.firstEager(of: count)
            #expect(first < count, "the last of \(count) turns is laid out in full")
            #expect(count - first == min(count, ChatLayout.eagerTurns), "\(count) turns")
        }
        #expect(ChatLayout.firstEager(of: 0) == 0)
        #expect(ChatLayout.firstEager(of: 1) == 0, "one very long turn is laid out in full")
        #expect(ChatLayout.firstEager(of: 20) == 17, "a page of turns leaves most of them to the lazy list")
    }

    @Test func aTaskWindowIsNamedAfterItsTask() {
        #expect(WindowTitle.text(task: "rich", page: nil) == "rich")
        #expect(WindowTitle.text(task: "rich", page: "Home") == "rich", "the task wins over the page")
        #expect(WindowTitle.text(task: nil, page: "Home") == "Home")
        #expect(WindowTitle.text(task: "  ", page: "Inbox") == "Inbox", "a blank name is no name")
        #expect(WindowTitle.text(task: nil, page: nil) == "sMind")
    }

    @Test func theWholeWindowMayComeDownToItsMinimum() {
        // A window of 760 x 532 was the smallest, since SwiftUI's minimum leaves out the title bar and the toolbar.
        #expect(WindowLimits.contentHeight + WindowLimits.chromeHeight == WindowLimits.height)
        #expect(WindowLimits.contentHeight < WindowLimits.height)
    }
}
