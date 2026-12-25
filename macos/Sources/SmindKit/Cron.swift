import Foundation

/// A schedule of five fields, in UTC, as the daemon reads it. For the preview while one is written; the daemon decides.
public struct Cron: Equatable, Sendable {
    public struct Mistake: LocalizedError, Equatable { public var errorDescription: String? }
    /// The daemon takes nothing more often than this.
    static let shortest: TimeInterval = 5 * 60

    private var minutes, hours, days, months, weekdays: Set<Int>
    private var anyDay, anyWeekday: Bool

    private static let macros = ["@hourly": "0 * * * *", "@daily": "0 0 * * *", "@weekly": "0 0 * * 0"]
    private static let monthNames = names(["jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"], from: 1)
    private static let dayNames = names(["sun", "mon", "tue", "wed", "thu", "fri", "sat"], from: 0)
    private static func names(_ list: [String], from first: Int) -> [String: Int] { Dictionary(uniqueKeysWithValues: list.enumerated().map { ($1, $0 + first) }) }
    static let utc: Calendar = {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(secondsFromGMT: 0)!
        return calendar
    }()

    public init(_ text: String) throws {
        let text = text.trimmingCharacters(in: .whitespacesAndNewlines)
        let fields = (Self.macros[text] ?? text).split(whereSeparator: \.isWhitespace).map(String.init)
        guard fields.count == 5 else { throw Mistake(errorDescription: "It needs five fields: minute, hour, day of the month, month, day of the week.") }
        minutes = try Self.field(fields[0], 0...59, "minute")
        hours = try Self.field(fields[1], 0...23, "hour")
        days = try Self.field(fields[2], 1...31, "day of the month")
        months = try Self.field(fields[3], 1...12, "month", Self.monthNames)
        weekdays = try Self.field(fields[4], 0...7, "day of the week", Self.dayNames)
        if weekdays.remove(7) != nil { weekdays.insert(0) }
        (anyDay, anyWeekday) = (fields[2] == "*", fields[4] == "*")
        if isTooOften { throw Mistake(errorDescription: "It may not run more often than every 5 minutes.") }
    }

    private static func field(_ text: String, _ range: ClosedRange<Int>, _ what: String, _ names: [String: Int] = [:]) throws -> Set<Int> {
        let mistake = Mistake(errorDescription: "The \(what) “\(text)” is not right. It goes from \(range.lowerBound) to \(range.upperBound).")
        func number(_ text: Substring) throws -> Int {
            if let named = names[text.lowercased()] { return named }
            guard !text.isEmpty, text.allSatisfy({ $0.isASCII && $0.isNumber }), let value = Int(text) else { throw mistake }
            return value
        }
        var result: Set<Int> = []
        for part in text.split(separator: ",", omittingEmptySubsequences: false) {
            let halves = part.split(separator: "/", maxSplits: 1, omittingEmptySubsequences: false)
            let step = halves.count == 2 ? try number(halves[1]) : 1
            var (from, to) = (range.lowerBound, range.upperBound)
            if halves[0] != "*" {
                let ends = halves[0].split(separator: "-", maxSplits: 1, omittingEmptySubsequences: false)
                from = try number(ends[0])
                // "5/15" goes on to the end of the range.
                to = ends.count == 2 ? try number(ends[1]) : halves.count == 2 ? to : from
            }
            guard step >= 1, from >= range.lowerBound, to <= range.upperBound, from <= to else { throw mistake }
            result.formUnion(stride(from: from, through: to, by: step))
        }
        return result
    }

    /// Two starts of one day are closer than allowed, midnight included.
    private var isTooOften: Bool {
        let times = hours.flatMap { hour in minutes.map { hour * 60 + $0 } }.sorted()
        let shortest = Int(Self.shortest) / 60
        if zip(times, times.dropFirst()).contains(where: { $1 - $0 < shortest }) { return true }
        guard let first = times.first, let last = times.last, first + 24 * 60 - last < shortest else { return false }
        // Only if there are two such days in a row.
        var day = Self.utc.date(from: DateComponents(year: 2024))!, wasOn = false
        for _ in 0..<731 {
            let isOn = runs(on: day)
            if isOn, wasOn { return true }
            wasOn = isOn
            day = Self.utc.date(byAdding: .day, value: 1, to: day)!
        }
        return false
    }

    private func runs(on day: Date) -> Bool {
        let parts = Self.utc.dateComponents([.day, .month, .weekday], from: day)
        guard months.contains(parts.month!) else { return false }
        let byDay = days.contains(parts.day!), byWeekday = weekdays.contains(parts.weekday! - 1)
        // Limited both ways, either is enough. That is how cron has always read it.
        return anyDay ? byWeekday : anyWeekday ? byDay : byDay || byWeekday
    }

    /// The next starts after this moment. Fewer, or none, when it never comes: the 30th of February.
    public func next(_ count: Int, after moment: Date = .now) -> [Date] {
        var found: [Date] = []
        var day = Self.utc.startOfDay(for: moment)
        // A leap day is up to eight years away.
        for _ in 0..<(366 * 8) where found.count < count {
            if runs(on: day) {
                for hour in hours.sorted() {
                    for minute in minutes.sorted() {
                        let time = day.addingTimeInterval(TimeInterval(hour * 3600 + minute * 60))
                        if time > moment, found.count < count { found.append(time) }
                    }
                }
            }
            day = Self.utc.date(byAdding: .day, value: 1, to: day)!
        }
        return found
    }
}
