import Foundation
import Testing
@testable import SmindKit

struct DeepLinkTests {
    @Test func onlyLinksToATaskCount() throws {
        func parse(_ text: String) -> DeepLink? { URL(string: text).flatMap(DeepLink.init) }
        #expect(parse("smind://task/42") == DeepLink(taskID: 42))
        #expect(parse("SMIND://workspace/3/task/42/") == DeepLink(taskID: 42, workspaceID: 3))
        #expect(DeepLink(taskID: 42, workspaceID: 3).url?.absoluteString == "smind://workspace/3/task/42")
        for bad in [
            "https://task/42", "smind://task", "smind://task/0", "smind://task/-1", "smind://task/x", "smind://task/1/2", "smind://task/1?run=rm",
            "smind://workspace/x/task/1", "smind://workspace/1", "smind://chat/1", "smind:task/1", "smind://a@task/1", "smind://task:80/1",
        ] { #expect(parse(bad) == nil, "\(bad)") }
    }
}
