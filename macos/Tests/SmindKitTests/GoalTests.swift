import Foundation
import Testing
@testable import SmindKit

struct GoalTests {
    private func goal(_ json: String) throws -> Goal { try Wire.decoder().decode(Goal.self, from: Data(json.utf8)) }

    @Test func aChangeSaysWhatWasEmptied() throws {
        let old = try goal(#"{"id":1,"title":"t","criteria":"c","deadline":"2027-03-01T10:00:00Z","budgetUsd":5,"weight":2,"autonomy":"L3","state":"active"}"#)
        var draft = GoalDraft(old)
        var fields = draft.fields(changing: old)
        #expect(fields.deadline == nil && fields.clearDeadline == nil && fields.clearBudget == nil && fields.budgetUsd == nil && fields.autonomy == nil && fields.title == nil && fields.weight == nil)
        draft.budget = 7
        #expect(draft.fields(changing: old).budgetUsd == 7 && draft.fields(changing: old).autonomy == nil)
        draft.budget = 5
        (draft.deadline, draft.budget, draft.weight, draft.criteria) = (nil, nil, nil, " ")
        fields = draft.fields(changing: old)
        #expect(fields.clearDeadline == true && fields.clearBudget == true && fields.clearWeight == true && fields.criteria == "")
        #expect(draft.fields(changing: nil).criteria == nil && draft.fields(changing: nil).clearBudget == nil)
    }

    @Test func theDeadlineIsTheEndOfTheDay() {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(secondsFromGMT: 7 * 3600)!
        var draft = GoalDraft()
        draft.deadline = Wire.parseDate("2026-12-24T03:00:00Z")
        #expect(draft.fields(changing: nil, in: calendar).deadline == "2026-12-24T16:59:59Z")
    }

    @Test func whatItSaysAboutItself() throws {
        #expect(try goal(#"{"id":1,"title":"t","state":"met","connections":["mail=send_private","web"]}"#).grants == "mail (up to: send privately), web (up to: read)")
        #expect(try goal(#"{"id":1,"title":"t","state":"stopped"}"#).moves.isEmpty)
        var draft = GoalDraft()
        #expect(draft.problem != nil)
        draft.title = "t"
        #expect(draft.problem == nil)
        draft.weight = 11
        #expect(draft.problem != nil)
        #expect(GoalDetail.spent(1234.5, 41.6) == "$1,234.50 spent, 42% of the budget")
    }
}
