import Foundation
import Testing
@testable import SmindKit

struct PermissionSettingsTests {
    private func permissions(configured: Bool) throws -> ProjectPermissions {
        try Wire.decoder().decode(ProjectPermissions.self, from: Data("""
        {"mode":"supervised","preset":"solo","configured":\(configured),"rules":"","floors":[],"presets":[{"name":"managed","title":"M","description":"","mode":"steward"}],
         "scopes":[{"id":"read","title":"R","covers":"","values":["allow","ask"],"defaults":{"supervised":"ask","steward":"allow"},"value":"ask","stored":false},
                   {"id":"run","title":"U","covers":"","values":["allow","ask","deny"],"defaults":{"supervised":"ask","steward":"ask"},"value":"deny","stored":true}]}
        """.utf8))
    }

    @Test func repeatedScopeIDsDoNotTrap() throws {
        var saved = try permissions(configured: false)
        saved.scopes.append(saved.scopes[0])
        #expect(PermissionAnswers(saved).toSave(over: saved).scopes == ["read": "ask", "run": "deny"])
    }

    @Test func anotherModeChangesOnlyWhatNobodyAnswered() throws {
        let saved = try permissions(configured: true)
        var answers = PermissionAnswers(saved)
        #expect(!answers.isChange(of: saved) && answers.toSave(over: saved).scopes.isEmpty)
        answers.choose(saved.presets[0])
        #expect(answers.mode == "steward" && answers.value(of: saved.scopes[0]) == "allow" && answers.value(of: saved.scopes[1]) == "deny")
        #expect(answers.toSave(over: saved).scopes == ["read": "allow"])
    }

    @Test func theFirstSaveAnswersEverything() throws {
        let saved = try permissions(configured: false)
        #expect(PermissionAnswers(saved).toSave(over: saved).scopes == ["read": "ask", "run": "deny"])
    }

    @Test func somethingIsOnOneListAtMost() {
        var allow = ["a"], deny = ["b"]
        ProjectPolicy.set(.deny, for: "a", &allow, &deny)
        #expect(allow.isEmpty && deny == ["b", "a"] && ProjectPolicy.rule("a", allow, deny) == .deny)
        ProjectPolicy.set(.none, for: "a", &allow, &deny)
        #expect(deny == ["b"] && ProjectPolicy.rule("a", allow, deny) == .none)
    }
}
