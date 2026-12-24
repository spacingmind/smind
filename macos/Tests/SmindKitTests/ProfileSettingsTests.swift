import Foundation
import Testing
@testable import SmindKit

struct ProfileSettingsTests {
    private func record(_ json: String) throws -> ProfileRecord { try Wire.decoder().decode(ProfileRecord.self, from: Data(json.utf8)) }

    @Test func aDraftSendsBackWhatItRead() throws {
        let profile = try record(#"""
        {"ID":4,"Name":"Lead","Provider":"codex-native","PermissionMode":"p","AutoAccept":true,"AgentQuestions":true,"Questions":"decline","OrchestrationTools":false,
         "Skills":null,"ChildProfileIDs":null,"OnRateLimit":"wait","FallbackProfileID":9,"UpdatedAt":"2026-01-01T00:00:00.123456789Z","codeMode":true}
        """#)
        let info = try Wire.decoder().decode(Provider.self, from: Data(#"{"id":"codex-native","label":"C","runner":"codex-native","supportsAutoAccept":true}"#.utf8))
        let params = ProfileDraft(profile).params(for: info)
        #expect(params.id == 4 && params.autoAccept && params.agentQuestions && params.codeMode && params.questions == "decline")
        #expect(params.orchestrationTools == false && params.childPolicy == "none" && params.expectedUpdatedAt == "2026-01-01T00:00:00.123456789Z")
        #expect(params.fallbackProfileId == nil && params.onRateLimit == "wait")
        #expect(ProfileDraft(profile).params(for: nil).autoAccept == false)
        #expect(ProfileDraft().params(for: nil).childPolicy == "")
    }

    @Test func anotherProviderStartsClean() throws {
        let claude = try Wire.decoder().decode(Provider.self, from: Data(#"{"id":"claude-native","label":"C","runner":"claude-native"}"#.utf8))
        var draft = ProfileDraft()
        draft.permissionMode = "plan"
        draft.thinkingLevel = "extended"
        draft.choose(provider: "claude-native", model: "m", from: claude)
        #expect(draft.permissionMode == "plan" && draft.thinkingLevel == "extended")
        draft.choose(provider: "codex-native", model: "", from: nil)
        #expect(draft.permissionMode == "" && draft.thinkingLevel == "" && draft.model == "")
        draft.children = .leaf
        draft.tools = .off
        #expect(draft.children == .none)
    }

    @Test func aDraftSaysWhatIsMissing() throws {
        let other = try record(#"{"ID":2,"Name":"O","Provider":"claude-native"}"#)
        var draft = ProfileDraft()
        #expect(draft.problem(among: []) != nil)
        draft.name = "x"
        #expect(draft.problem(among: []) == nil)
        draft.children = .profiles
        #expect(draft.problem(among: [other]) != nil)
        draft.childIDs = [2]
        draft.onLimit = .fallback
        #expect(draft.problem(among: [other]) != nil)
        draft.fallbackID = 2
        #expect(draft.problem(among: [other])?.contains("another provider") == true)
        draft.choose(provider: "glm", model: "", from: nil)
        #expect(draft.problem(among: [other]) == nil)
        draft.instructions = String(repeating: "é", count: 8193)
        #expect(draft.problem(among: [other])?.contains("16386") == true)
    }
}
