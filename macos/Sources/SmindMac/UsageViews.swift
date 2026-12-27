import Charts
import SmindKit
import SwiftUI

private func number(_ value: Int?) -> String { value.map { $0.formatted() } ?? "–" }
private func number(_ sum: (value: Int, isPartial: Bool)?) -> String { sum.map { ($0.isPartial ? "≥ " : "") + $0.value.formatted() } ?? "–" }

/// What the plans have left, what was used, and how well turns go.
struct UsageWindow: View {
    static let id = "usage"
    @Environment(AppModel.self) private var app
    private enum Page: String, CaseIterable { case plans = "Plans", tokens = "Tokens", history = "History", efficiency = "Efficiency" }
    @AppStorage("usagePage") private var page = Page.plans

    var body: some View {
        VStack(spacing: 0) {
            Picker("Page", selection: $page) { ForEach(Page.allCases, id: \.self) { Text($0.rawValue) } }.pickerStyle(.segmented).labelsHidden().fixedSize().padding(10)
            Divider()
            switch page {
            case .plans: PlanUsageView()
            case .tokens: TokenUsageView()
            case .history: UsageHistoryView()
            case .efficiency: EfficiencyView()
            }
        }
        .frame(minWidth: 620, minHeight: 420)
        .id(app.connections.selectedID)
    }
}

/// How much of the pinned windows is used, at the foot of the sidebar.
struct UsageSummary: View {
    static let isShownKey = "showsUsageInSidebar"
    @Environment(AppModel.self) private var app
    @AppStorage(isShownKey) private var isShown = false
    @AppStorage(PlanUsageView.remainingKey) private var showsRemaining = false

    var body: some View {
        let usage = app.usage
        if isShown, usage.isOn, usage.hasLoaded {
            Button { app.hub.openUsage() } label: {
                HStack(spacing: 8) {
                    if usage.pinned.isEmpty { Label("Usage", systemImage: "gauge.with.dots.needle.67percent").foregroundStyle(.secondary) }
                    ForEach(usage.pinned.prefix(4)) { item in
                        let used = item.window.used ?? 0
                        HStack(spacing: 4) {
                            Gauge(value: min(used, 100), in: 0...100) { EmptyView() }.gaugeStyle(.accessoryLinearCapacity).tint(UsageColor.of(used)).frame(width: 34)
                            Text("\(Int(showsRemaining ? 100 - used : used))%").monospacedDigit()
                            Text(item.window.shortLabel.nonEmpty ?? "").foregroundStyle(.secondary)
                        }
                        .fixedSize()
                        .help("\(item.account.name): \(item.window.name)")
                    }
                }
                .font(.ui(.caption))
                .frame(maxWidth: .infinity, alignment: .leading)
                .clipped()
                .contentShape(.rect)
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Usage: " + usage.pinned.map { "\($0.account.name) \($0.window.name) \(Int($0.window.used ?? 0)) percent used" }.joined(separator: ", "))
        }
    }
}

@MainActor
private enum UsageColor {
    static func of(_ used: Double) -> Color { used >= 90 ? .trouble : used >= 75 ? .caution : Look.accent }
}

struct PlanUsageView: View {
    static let remainingKey = "showsRemainingUsage"
    @Environment(AppModel.self) private var app
    @AppStorage(remainingKey) private var showsRemaining = false
    @AppStorage(UsageSummary.isShownKey) private var isInSidebar = false

    var body: some View {
        let usage = app.usage
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                HStack {
                    Picker("Show", selection: $showsRemaining) {
                        Text("Used").tag(false)
                        Text("Remaining").tag(true)
                    }
                    .pickerStyle(.segmented).fixedSize()
                    Spacer()
                    Toggle("Show in the sidebar", isOn: $isInSidebar)
                }
                if let error = usage.error { ErrorText(error) }
                if !usage.isOn { note("Plan usage is turned off. Set accountUsage.enabled to true in the daemon’s config to see it.") } else if usage.hasLoaded, usage.reports.isEmpty {
                    note("No account to show. Agents that are signed in through their own programs tell their plan once they ran.")
                } else if !usage.hasLoaded, usage.error == nil { ProgressView().controlSize(.small).frame(maxWidth: .infinity) }
                ForEach(usage.reports, id: \.key) { AccountCard(account: $0, showsRemaining: showsRemaining) }
            }
            .padding(16)
        }
        .onAppear { usage.refreshIfOld() }
    }

    private func note(_ text: String) -> some View { Text(text).foregroundStyle(.secondary).cardShape() }
}

private struct AccountCard: View {
    @Environment(AppModel.self) private var app
    let account: AccountUsage
    let showsRemaining: Bool
    @State private var isBusy = false
    @State private var error: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                Text(account.name).font(.ui(.headline))
                if let plan = account.report?.planLabel.nonEmpty { Pill(text: plan) }
                Spacer()
                if account.stale == true { Pill(text: "Old numbers", tone: .warning) }
                if let read = account.report?.fetched { Text("Read \(read, format: .relative(presentation: .named))").font(.ui(.caption)).foregroundStyle(.secondary) }
                Button("Refresh", systemImage: "arrow.clockwise") { refresh() }.labelStyle(.iconOnly).buttonStyle(.borderless)
                    .disabled(isBusy || account.inFlight == true || account.refreshObstacle != nil).help(account.refreshObstacle ?? "Ask the provider now")
            }
            if let error { ErrorText(error) } else if let problem = account.problem {
                if account.hasNoLimits { Text(problem).font(.ui(.callout)).foregroundStyle(.secondary) } else { ErrorText(problem) }
            }
            if let until = account.rests() {
                Label("Over its limit until \(until.formatted(date: .omitted, time: .shortened))" + (account.cooldown?.value?.model.nonEmpty.map { " for \($0.prefix(60))" } ?? ""), systemImage: "hourglass").foregroundStyle(.caution)
            }
            ForEach(account.report?.windows ?? [], id: \.id) { window($0) }
            ForEach(Array((account.report?.balances ?? []).compactMap(\.value).enumerated()), id: \.offset) { LabeledContent($0.element.label, value: $0.element.text) }
            ForEach(Array((account.report?.details ?? []).compactMap(\.value).enumerated()), id: \.offset) { LabeledContent($0.element.label, value: $0.element.value).foregroundStyle(.secondary) }
            if error == nil, account.problem == nil, account.rests() == nil, let note = account.emptyNote {
                HStack(spacing: 6) {
                    if isBusy || account.inFlight == true { ProgressView().controlSize(.small) }
                    Text(note).font(.ui(.callout)).foregroundStyle(.secondary)
                }
            }
        }
        .cardShape()
    }

    @ViewBuilder private func window(_ window: AccountUsage.Window) -> some View {
        let isPinned = app.usage.isPinned(window, of: account)
        VStack(alignment: .leading, spacing: 3) {
            HStack {
                Text(window.name)
                Spacer()
                if let used = window.used {
                    Text("\(Int(showsRemaining ? 100 - used : used))% \(showsRemaining ? "left" : "used")").monospacedDigit()
                    Button(isPinned ? "Unpin from the Sidebar" : "Pin to the Sidebar", systemImage: isPinned ? "pin.fill" : "pin") { app.usage.togglePin(window, of: account) }
                        .labelStyle(.iconOnly).buttonStyle(.borderless)
                } else if window.status == "rejected" { Text("Limit reached").foregroundStyle(.trouble) } else { Text("Allowed").foregroundStyle(.secondary) }
            }
            if let used = window.used { ProgressView(value: min(max(showsRemaining ? 100 - used : used, 0), 100), total: 100).tint(UsageColor.of(used)) }
            HStack {
                if let resets = window.resets { Text("Resets \(resets, format: .relative(presentation: .named))").help(resets.formatted(date: .abbreviated, time: .shortened)) }
                if let pace = account.pace(of: window) {
                    Text(pace.text).foregroundStyle(pace.verdict == .onTrack ? AnyShapeStyle(.secondary) : AnyShapeStyle(.caution))
                        .help("An estimate from the numbers read \(pace.sampled.formatted(.relative(presentation: .named))): about \(Int(pace.projected))% by the reset")
                }
            }
            .font(.ui(.caption))
            .foregroundStyle(.secondary)
        }
    }

    private func refresh() {
        (isBusy, error) = (true, nil)
        Task {
            do { try await app.usage.refresh(account) } catch { self.error = error.localizedDescription }
            isBusy = false
        }
    }
}

private struct TokenUsageView: View {
    @Environment(AppModel.self) private var app
    @AppStorage("usageGrouping") private var grouping = UsageGrouping.task
    @AppStorage("usageRange") private var range = UsageRange.week
    @AppStorage("usageIncludesProxy") private var includesProxy = false
    @State private var rows: [UsageRow]?
    @State private var error: String?
    @State private var round = 0

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                Picker("By", selection: $grouping) { ForEach(UsageGrouping.allCases, id: \.self) { Text($0.title) } }.fixedSize()
                Picker("Range", selection: $range) { ForEach(UsageRange.allCases, id: \.self) { Text($0.title) } }.labelsHidden().fixedSize()
                Toggle("Also other programs through sMind", isOn: $includesProxy).disabled(grouping == .space)
                Spacer()
                Button("Refresh", systemImage: "arrow.clockwise") { round += 1 }.labelStyle(.iconOnly).buttonStyle(.borderless)
            }
            if let error { ErrorText(error) }
            if let rows {
                Table(rows) {
                    TableColumn(grouping.title) { row in Text(name(row)).lineLimit(1).help(name(row)) }.width(min: 120, ideal: 180)
                    TableColumn("Runs") { Text($0.count.formatted()) }.width(min: 40, ideal: 48, max: 64)
                    TableColumn("Input") { Text(number($0[.inputTokens])) }.width(min: 64, ideal: 76, max: 100)
                    TableColumn("Cached") { Text(number($0[.cacheReadTokens])) }.width(min: 64, ideal: 76, max: 100)
                    TableColumn("Output") { Text(number($0[.outputTokens])) }.width(min: 64, ideal: 76, max: 100)
                    TableColumn("Reasoning") { Text(number($0[.reasoningTokens])) }.width(min: 68, ideal: 80, max: 100)
                    TableColumn("Cost") { row in Text(row.costUsd.map { $0.formatted(.currency(code: "USD")) } ?? "–") }.width(min: 60, ideal: 72, max: 96)
                }
                .monospacedDigit()
                .overlay { if rows.isEmpty { Text("Nothing was used in this time.").foregroundStyle(.secondary) } }
                HStack {
                    Text("Input \(number(UsageRow.sum(rows, .inputTokens))) · cached \(number(UsageRow.sum(rows, .cacheReadTokens))) · output \(number(UsageRow.sum(rows, .outputTokens)))")
                    Spacer()
                    Text("Costs are estimates at API prices. A subscription is not billed by the token.")
                }
                .font(.ui(.caption)).foregroundStyle(.secondary)
            } else if error == nil { ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity) }
        }
        .padding(16)
        .frame(maxHeight: .infinity, alignment: .top)
        .task(id: "\(grouping) \(range) \(includesProxy) \(round) \(app.connection.phase == .connected)") {
            rows = nil
            do {
                (rows, error) = (try await app.usage.summary(grouping, range, includingProxy: includesProxy && grouping != .space) { app.sidebar.task($0)?.spaceID }, nil)
            } catch { if !Task.isCancelled { self.error = error.localizedDescription } }
        }
    }

    private func name(_ row: UsageRow) -> String {
        let sidebar = app.sidebar
        if row.scope == "proxy" { return "Other programs" + (row.key.isEmpty ? "" : ": \(row.key)") }
        let id = Int64(row.key)
        return switch grouping {
        case .task: id.flatMap { sidebar.task($0)?.title } ?? "Task \(row.key)"
        case .workspace: id.flatMap { sidebar.workspace($0)?.title } ?? "Workspace \(row.key)"
        case .space: id.flatMap { id in sidebar.sections.flatMap(\.spaces).first { $0.id == id }?.title } ?? "No space"
        case .provider: app.chat.options.provider(row.key)?.label ?? row.key
        case .model: row.key.isEmpty ? "Unknown" : row.key
        }
    }
}

private struct UsageHistoryView: View {
    @Environment(AppModel.self) private var app
    @State private var days: [UsageDay] = []
    @State private var recent: [RecentChat] = []
    @State private var provider = ""
    @State private var error: String?
    @State private var round = 0

    private struct Bar: Identifiable {
        var day: Date
        var kind: String
        var value: Int
        var id: String { "\(day) \(kind)" }
    }

    var body: some View {
        let providers = Set(days.flatMap { ($0.rows ?? []).filter { $0.scope == "runs" }.map(\.key) }).sorted()
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                HStack {
                    Picker("Provider", selection: $provider) {
                        Text("All").tag("")
                        ForEach(providers, id: \.self) { Text(app.chat.options.provider($0)?.label ?? $0).tag($0) }
                    }
                    .fixedSize()
                    Spacer()
                    Button("Refresh", systemImage: "arrow.clockwise") { round += 1 }.labelStyle(.iconOnly).buttonStyle(.borderless)
                }
                if let error { ErrorText(error) }
                Text("Tokens in the last 7 days").font(.ui(.headline))
                if days.isEmpty, error == nil { ProgressView().frame(maxWidth: .infinity) } else if !bars.contains(where: { $0.value > 0 }) {
                    // An empty chart above a list of runs looks like a fault.
                    Text(recent.isEmpty ? "Nothing ran in this time." : "The agents of these runs did not say how many tokens they used.").foregroundStyle(.secondary)
                } else {
                    Chart(bars) { BarMark(x: .value("Day", $0.day, unit: .day), y: .value("Tokens", $0.value)).foregroundStyle(by: .value("Kind", $0.kind)) }
                        .chartXAxis { AxisMarks(values: .stride(by: .day)) { _ in AxisGridLine(); AxisValueLabel(format: .dateTime.weekday(.abbreviated).day()) } }
                        .frame(height: 200)
                }
                if days.contains(where: { $0.rows == nil }) { Text("Some days could not be read.").font(.ui(.caption)).foregroundStyle(.caution) }
                Text("Recent chats").font(.ui(.headline))
                if recent.isEmpty { Text("None in this time.").foregroundStyle(.secondary) }
                ForEach(recent.filter { provider.isEmpty || $0.providers.contains(provider) }.prefix(10)) { chat in
                    HStack {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(app.sidebar.task(chat.taskID)?.title ?? "Task \(chat.taskID)").lineLimit(1)
                            Text([chat.runs == 1 ? "1 turn" : "\(chat.runs) turns", chat.models.joined(separator: ", ")].filter { !$0.isEmpty }.joined(separator: " · ")).font(.ui(.caption)).foregroundStyle(.secondary).lineLimit(1)
                        }
                        Spacer()
                        if let share = chat.cacheShare { Text("\(share, format: .percent.precision(.fractionLength(0))) cached").font(.ui(.caption)).foregroundStyle(.secondary) }
                        Text("\(chat.input.map(\.compact) ?? "–") in, \(chat.output.map(\.compact) ?? "–") out").monospacedDigit()
                        Text(chat.last, format: .relative(presentation: .named)).font(.ui(.caption)).foregroundStyle(.secondary).frame(width: 90, alignment: .trailing)
                        Button("Open") { app.hub.open(task: chat.taskID, chat: chat.id) }.controlSize(.small).disabled(app.sidebar.task(chat.taskID) == nil)
                    }
                }
            }
            .padding(16)
        }
        .task(id: "\(round) \(app.connection.phase == .connected)") {
            do { (days, error) = (try await app.usage.week(), nil) } catch { if !Task.isCancelled { self.error = error.localizedDescription } }
            recent = (try? await app.usage.recentChats()) ?? []
        }
    }

    private var bars: [Bar] {
        days.flatMap { day -> [Bar] in
            let rows = (day.rows ?? []).filter { $0.scope == "runs" && (provider.isEmpty || $0.key == provider) }
            return [("Input", UsageRow.Field.inputTokens), ("Cached", .cacheReadTokens), ("Output", .outputTokens)].map { kind, field in
                Bar(day: day.start, kind: kind, value: UsageRow.sum(rows, field)?.value ?? 0)
            }
        }
    }
}

private struct EfficiencyView: View {
    @Environment(AppModel.self) private var app
    @AppStorage("efficiencyByProfile") private var byProfile = true
    @AppStorage("usageRange") private var range = UsageRange.week
    @State private var report: EfficiencyReport?
    @State private var error: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                Picker("By", selection: $byProfile) {
                    Text("Profile").tag(true)
                    Text("Provider").tag(false)
                }
                .fixedSize()
                Picker("Range", selection: $range) { ForEach(UsageRange.allCases, id: \.self) { Text($0.title) } }.labelsHidden().fixedSize()
            }
            if let error { ErrorText(error) }
            if let report {
                Table(report.aggregates ?? []) {
                    TableColumn(byProfile ? "Profile" : "Provider") { row in
                        let title = row.label.isEmpty ? "None" : row.label
                        Text(title).lineLimit(1).help(title)
                    }.width(min: 110, ideal: 150)
                    TableColumn("Runs") { Text($0.runs.formatted()) }.width(min: 40, ideal: 48, max: 64)
                    TableColumn("Turns/run") { Text(decimal($0.avgTurns)) }.width(min: 66, ideal: 76, max: 96)
                    TableColumn("First token") { Text(first($0)).help("First token latency (median / 90th percentile)") }.width(min: 100, ideal: 116, max: 148)
                    TableColumn("Tools/turn") { Text(decimal($0.avgToolCallsPerTurn)) }.width(min: 68, ideal: 78, max: 96)
                    TableColumn("Cache") { row in Text(row.cacheHitRatio.map { $0.formatted(.percent.precision(.fractionLength(0...1))) } ?? "–") }.width(min: 56, ideal: 68, max: 90)
                    TableColumn("Pauses") { Text(number($0.gapCacheMisses)).help("Times that the cache was gone after a long pause") }.width(min: 62, ideal: 76, max: 96)
                }
                .monospacedDigit()
                .overlay { if report.aggregates?.isEmpty != false { Text("No runs in this time.").foregroundStyle(.secondary) } }
                if report.truncated == true { Text("Only the newest runs are counted.").font(.ui(.caption)).foregroundStyle(.secondary) }
            } else if error == nil { ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity) }
        }
        .padding(16)
        .frame(maxHeight: .infinity, alignment: .top)
        .task(id: "\(byProfile) \(range) \(app.connection.phase == .connected)") {
            report = nil
            do { (report, error) = (try await app.usage.efficiency(byProfile: byProfile, range), nil) } catch { if !Task.isCancelled { self.error = error.localizedDescription } }
        }
    }

    private func decimal(_ value: Double?) -> String { value.map { $0.formatted(.number.precision(.fractionLength(1))) } ?? "–" }

    private func first(_ row: EfficiencyReport.Group) -> String {
        guard let median = row.ttftMedianMs else { return "–" }
        func say(_ ms: Double) -> String { ms < 1000 ? "\(Int(ms)) ms" : "\((ms / 1000).formatted(.number.precision(.fractionLength(1)))) s" }
        return say(median) + (row.ttftP90Ms.map { " / \(say($0))" } ?? "") + (row.ttftEstimated == true ? " est." : "")
    }
}
