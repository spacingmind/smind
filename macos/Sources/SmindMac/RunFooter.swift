import SmindKit
import SwiftUI

/// How a turn ended, what it took, and what can be done with it.
struct RunFooter: View {
    @Environment(AppModel.self) private var app
    let run: RunEntry
    let isVisible: Bool

    var body: some View {
        let chat = app.chat
        let summary = run.summary
        let outcome = RunOutcome(summary)
        let isLast = chat.runs.last?.id == run.id
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 10) {
                if let sentence = outcome.sentence {
                    Label(sentence, systemImage: outcome.tone == .neutral ? "stop.circle" : "exclamationmark.triangle")
                        .foregroundStyle(outcome.tone == .danger ? AnyShapeStyle(.trouble) : outcome.tone == .warning ? AnyShapeStyle(.caution) : AnyShapeStyle(.secondary))
                }
                if isLast, let way = outcome.way {
                    Button(way == .goOn ? "Continue" : "Retry") {
                        app.perform { if way == .goOn { try await chat.goOn(from: run) } else { try await chat.again(run) } }
                    }
                    .controlSize(.small)
                }
                TurnActions(run: run, isVisible: isVisible)
                Text(facts(summary))
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                    .help(details(summary))
                    .opacity(isVisible || outcome.sentence != nil ? 1 : Look.settings.transcript == .compact ? 0 : 0.5)
            }
            if summary.hitLimit { failover(isLast) }
        }
        .disabled(chat.isSending)
        .font(.content(.callout))
    }

    @ViewBuilder private func failover(_ isLast: Bool) -> some View {
        let chat = app.chat
        if let next = chat.successors[run.id] {
            HStack {
                Text("Went on with \(chat.options.provider(next.provider)?.label ?? next.provider)").foregroundStyle(.secondary)
                if chat.chats.contains(where: { $0.id == next.chatID }) {
                    Button("Show Chat") { chat.open(chatID: next.chatID) }.buttonStyle(.link)
                }
            }
        } else if isLast {
            HStack {
                if let profile = chat.fallback(for: run) {
                    Button("Retry with \(profile.name)") { app.perform { try await chat.retry(run, on: profile) } }
                }
                if chat.isWaiting(for: run) {
                    Text("Queued until the limit resets").foregroundStyle(.secondary)
                } else if let wait = run.summary.waitText() {
                    Button(wait) { app.perform { try await chat.wait(for: run) } }.help("Send this again just after the limit resets")
                }
                if chat.isCoolingDown(run) {
                    Button("My Limit Is Reset") { app.perform { try await chat.endCooldown(of: run) } }
                        .help("Lets this agent start again before the time the provider gave")
                }
            }
            .controlSize(.small)
        }
    }

    private func facts(_ run: RunSummary) -> String {
        let provider = app.chat.options.provider(run.provider)
        let id = run.model.nonEmpty ?? run.usage?.model.nonEmpty
        let tokens = [run.usage?.inputTokens, run.usage?.cachedInputTokens, run.usage?.cacheWriteTokens, run.usage?.outputTokens].compactMap { $0 }
        return [
            id.map { provider?.modelName($0) ?? $0 } ?? provider?.label ?? run.provider,
            tokens.isEmpty ? nil : "\(RunOutcome.count(tokens.reduce(0, +))) tokens",
            run.usage?.costUsd.map { $0 > 0 && $0 < 0.01 ? "<$0.01" : Budget.dollars($0) },
            run.duration.map(RunOutcome.text),
            run.finishedAt.map { $0.formatted(.relative(presentation: .numeric, unitsStyle: .abbreviated)) },
        ].compactMap { $0 }.joined(separator: " · ")
    }

    private func details(_ run: RunSummary) -> String {
        let usage = run.usage
        let counts: [(String, Int64?)] = [
            ("Input", usage?.inputTokens), ("From cache", usage?.cachedInputTokens), ("Into cache", usage?.cacheWriteTokens),
            ("Output", usage?.outputTokens), ("Reasoning", usage?.reasoningTokens), ("Context", usage?.contextUsed), ("Context window", usage?.contextSize),
        ]
        return (counts.compactMap { name, value in value.map { "\(name): \($0.formatted())" } }
            + [run.finishedAt.map { "Finished: " + $0.formatted(date: .abbreviated, time: .shortened) }, run.traceId.nonEmpty.map { "Trace: \($0)" }].compactMap { $0 })
            .joined(separator: "\n")
    }
}

/// Why a turn failed: what it means first, the raw error on request.
struct FailureBox: View {
    let run: RunEntry
    @State private var isOpen = false

    var body: some View {
        let known = run.summary.failureText
        let raw = run.error ?? ""
        VStack(alignment: .leading, spacing: 6) {
            Text(known?.message ?? raw).foregroundStyle(.trouble).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
            if let hint = known?.hint { Text(hint).foregroundStyle(.secondary) }
            if known != nil, !raw.isEmpty {
                DisclosureGroup("Details", isExpanded: $isOpen) { CodeBlock(text: raw).padding(.top, 4) }.foregroundStyle(.secondary)
            }
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(.red.opacity(0.07), in: .rect(cornerRadius: 10))
    }
}

/// How well a turn used its time and tokens, read when it is opened.
struct EfficiencyButton: View {
    @Environment(AppModel.self) private var app
    let run: RunEntry
    @State private var isOpen = false
    @State private var found: RunEfficiency?
    @State private var error: String?

    var body: some View {
        Button("Efficiency", systemImage: "gauge.with.dots.needle.33percent") { isOpen.toggle() }
            .help("How well this turn used its time and tokens")
            .popover(isPresented: $isOpen, arrowEdge: .bottom) {
                Group {
                    if let found {
                        Grid(alignment: .leading, horizontalSpacing: 20, verticalSpacing: 5) {
                            ForEach(found.rows, id: \.name) { row in
                                GridRow {
                                    Text(row.name).foregroundStyle(.secondary)
                                    Text(row.value).monospacedDigit().textSelection(.enabled)
                                }
                            }
                            if found.historyPruned == true { Text("Parts of this turn's record were removed.").foregroundStyle(.secondary) }
                        }
                    } else if let error { Text(error).foregroundStyle(.trouble) } else { ProgressView().controlSize(.small) }
                }
                .font(.content(.callout))
                .padding()
                .task {
                    do { found = try await app.chat.efficiency(of: run) } catch { if !Task.isCancelled, !(error is CancellationError) { self.error = error.localizedDescription } }
                }
            }
    }
}

/// The prompts of the chat. A click goes to that turn.
struct OutlineButton: View {
    @Environment(AppModel.self) private var app
    @State private var isOpen = false

    var body: some View {
        let outline = app.chat.outline
        Button("Prompts", systemImage: "list.bullet.indent") { isOpen.toggle() }
            .labelStyle(.iconOnly)
            .buttonStyle(.borderless)
            .disabled(outline.count < 2)
            .help("Go to one of your prompts")
            .popover(isPresented: $isOpen, arrowEdge: .bottom) {
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 0) {
                        ForEach(Array(outline.enumerated()), id: \.element.id) { index, turn in
                            Button {
                                isOpen = false
                                app.chat.reveal(turn.id)
                            } label: {
                                HStack(alignment: .firstTextBaseline) {
                                    Text("\(index + 1)").foregroundStyle(.secondary).monospacedDigit().frame(minWidth: 22, alignment: .trailing)
                                    Text(turn.prompt.split(whereSeparator: \.isNewline).first.map(String.init) ?? "(no text)").lineLimit(1)
                                    Spacer(minLength: 0)
                                }
                                .padding(.vertical, 5)
                                .contentShape(.rect)
                            }
                            .buttonStyle(.plain)
                        }
                    }
                    .padding(10)
                }
                .defaultScrollAnchor(.bottom)
                .frame(width: 380, height: min(CGFloat(outline.count) * 26 + 24, 420))
            }
    }
}

struct FindBar: View {
    @Environment(AppModel.self) private var app
    @Binding var query: String
    @State private var current = 0
    @FocusState private var isFocused: Bool

    var body: some View {
        let chat = app.chat
        let hits = ChatFind(query, in: chat.runs).hits
        HStack(spacing: 8) {
            TextField("Find in chat", text: $query)
                .textFieldStyle(.roundedBorder)
                .focused($isFocused)
                .onSubmit { step(1, hits) }
            Text(query.isEmpty ? "" : hits.isEmpty ? "Not found" : "\(min(current, hits.count - 1) + 1) of \(hits.count)")
                .foregroundStyle(.secondary).monospacedDigit().fixedSize()
            Button("Previous", systemImage: "chevron.up") { step(-1, hits) }.keyboardShortcut("g", modifiers: [.command, .shift]).disabled(hits.isEmpty)
            Button("Next", systemImage: "chevron.down") { step(1, hits) }.keyboardShortcut("g").disabled(hits.isEmpty)
            if chat.hasEarlierRuns {
                Button("Load Earlier Turns") { chat.loadEarlierRuns() }.labelStyle(.titleOnly).help("Only loaded turns are searched")
            }
            Button("Close", systemImage: "xmark") { app.findsInChat = false }.keyboardShortcut(.cancelAction)
        }
        .labelStyle(.iconOnly)
        .buttonStyle(.borderless)
        .font(.content(.callout))
        .padding(.horizontal, 14)
        .padding(.vertical, 6)
        .background(.bar)
        .overlay(alignment: .bottom) { Divider() }
        .onAppear { isFocused = true }
        .onChange(of: query) {
            // The newest hit is nearest to what is on screen.
            let hits = ChatFind(query, in: chat.runs).hits
            current = max(0, hits.count - 1)
            show(hits)
        }
    }

    private func step(_ by: Int, _ hits: [ChatFind.Hit]) {
        guard !hits.isEmpty else { return }
        current = (min(current, hits.count - 1) + by + hits.count) % hits.count
        show(hits)
    }

    private func show(_ hits: [ChatFind.Hit]) {
        guard hits.indices.contains(current) else { return }
        app.chat.reveal(hits[current].runID, item: hits[current].itemID)
    }
}
