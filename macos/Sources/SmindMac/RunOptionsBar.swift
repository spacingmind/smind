import SmindKit
import SwiftUI

/// What the next prompt runs with: model, thinking, permission mode.
struct RunOptionsBar: View {
    let chat: ChatModel
    /// In a narrow pane the menus show their symbol alone, which is all that fits.
    var compact = false
    @State private var picksModel = false

    var body: some View {
        let options = chat.options
        if let config = options.config {
            HStack(spacing: 6) {
                Button { picksModel.toggle() } label: {
                    Label(title(config), systemImage: options.switchesProvider ? "arrow.triangle.swap" : "cpu")
                        .lineLimit(1)
                }
                .keyboardShortcut("m", modifiers: [.control, .option])
                .help("Choose the agent, model or profile (⌃⌥M)")
                .popover(isPresented: $picksModel, arrowEdge: .top) {
                    ModelPicker(options: options) { picksModel = false }
                }
                if options.switchesProvider {
                    Button("Undo") { options.undoSwitch() }
                        .buttonStyle(.link)
                        .help("This chat moves to \(options.provider?.label ?? config.provider) with the next turn")
                }
                thinking(config)
                mode(config)
            }
            .buttonStyle(.bordered)
            .menuStyle(.button)
            .controlSize(.small)
            .fixedSize(horizontal: false, vertical: true)
        } else if options.isSettled {
            Text("No agent can run now. Set one up in the sMind app.").font(.ui(.callout)).foregroundStyle(.secondary)
        }
    }

    @ViewBuilder private func chipLabel(_ text: String, systemImage: String) -> some View {
        if compact { Image(systemName: systemImage).accessibilityLabel(text) } else { Label(text, systemImage: systemImage) }
    }

    private func title(_ config: RunConfig) -> String {
        let options = chat.options
        let provider = options.provider?.label ?? config.provider
        let model = config.model.isEmpty ? provider : "\(provider) · \(options.provider?.modelName(config.model) ?? config.model)"
        guard let profile = options.profile else { return model }
        return options.isCustom ? "\(profile.name) (changed) · \(model)" : "\(profile.name) · \(model)"
    }

    @ViewBuilder private func thinking(_ config: RunConfig) -> some View {
        let options = chat.options
        let choices = options.provider?.thinkingChoices(model: config.model) ?? []
        if !choices.isEmpty {
            Menu {
                ForEach(choices) { choice in
                    Toggle(isOn: Binding(get: { choice.id == config.thinkingLevel }, set: { _ in options.choose(thinking: choice.id) })) {
                        Text(choice.label)
                        if !choice.help.isEmpty { Text(choice.help) }
                    }
                }
            } label: {
                chipLabel(choices.first { $0.id == config.thinkingLevel }?.label ?? config.thinkingLevel, systemImage: "brain")
            }
            .fixedSize()
            .help("How much the model thinks (⌃⌥E for the next choice)")
            // A menu's own shortcut would open it. This one moves on without looking.
            .background {
                Button("Next Thinking Level") { options.nextThinking() }
                    .keyboardShortcut("e", modifiers: [.control, .option])
                    .opacity(0)
                    .accessibilityHidden(true)
            }
        }
    }

    @ViewBuilder private func mode(_ config: RunConfig) -> some View {
        if let provider = chat.options.provider, let modes = provider.modes, !modes.isEmpty {
            let current = provider.mode(config.permissionMode)
            let isLoose = current?.autoApproves == true || config.autoAccept
            Menu {
                ForEach(modes) { mode in
                    Toggle(isOn: Binding(get: { mode.id == current?.id }, set: { _ in Task { await chat.choose(mode: mode.id) } })) {
                        Text(mode.label)
                        if let text = mode.disabled == true ? mode.disabledReason : mode.description { Text(text) }
                    }
                    .disabled(mode.disabled == true)
                }
                if provider.supportsAutoAccept == true {
                    Divider()
                    Toggle(isOn: Binding(get: { config.autoAccept }, set: { on in Task { await chat.choose(autoAccept: on) } })) {
                        Text("Auto-accept")
                        Text("Approves every permission request of this agent.")
                    }
                }
            } label: {
                chipLabel(
                    (current?.label ?? config.permissionMode) + (config.autoAccept ? " · Auto-accept" : ""),
                    systemImage: isLoose ? "exclamationmark.shield" : "checkmark.shield"
                )
            }
            .tint(isLoose ? .orange : nil)
            .fixedSize()
            .help(isLoose ? "This agent acts without asking" : "What the agent may do without asking")
        }
    }
}

/// Profiles and providers on the left, the models of one on the right, or what a search finds in all of them.
private struct ModelPicker: View {
    @Environment(AppModel.self) private var app
    let options: RunOptions
    let close: () -> Void
    @State private var query = ""
    @State private var shown: String?
    @FocusState private var isSearching: Bool

    private struct Row: Identifiable {
        var provider: Provider
        var model: String
        var name: String
        var note: String?
        var id: String { "\(provider.id):\(model)" }
    }

    var body: some View {
        VStack(spacing: 0) {
            TextField("Search models", text: $query)
                .textFieldStyle(.roundedBorder)
                .focused($isSearching)
                .onSubmit { if let first = matches.first(where: isUsable) { pick(first) } }
                .padding(10)
            Divider()
            if query.trimmingCharacters(in: .whitespaces).isEmpty { browser } else { results }
        }
        .frame(width: 560, height: 400)
        .onAppear {
            shown = options.config?.provider
            isSearching = true
        }
        .onExitCommand(perform: close)
    }

    private var browser: some View {
        HStack(spacing: 0) {
            ScrollView {
                VStack(alignment: .leading, spacing: 2) {
                    if !options.profiles.isEmpty {
                        heading("Profiles")
                        if options.config?.profileID != nil {
                            row("No profile", isChosen: false) { options.choose(profile: nil); close() }
                        }
                        ForEach(options.profiles) { profile in
                            let obstacle = profile.available == false
                                ? profile.reason ?? "Not allowed in this workspace"
                                : options.obstacle(provider: profile.provider, model: profile.model ?? "")
                            row(
                                profile.name, note: obstacle ?? options.provider(profile.provider)?.label ?? profile.provider,
                                isChosen: options.config?.profileID == profile.id && !options.isCustom
                            ) { options.choose(profile: profile); close() }
                            .disabled(obstacle != nil)
                        }
                    }
                    if let config = options.config, options.profile == nil || options.isCustom {
                        row("Save as a profile…", isChosen: false) {
                            close()
                            app.hub.write(ProfileDraft(config))
                        }
                    }
                    if !options.profiles.isEmpty {
                        heading("Agents")
                    }
                    ForEach(options.providers) { provider in
                        row(
                            provider.label, note: options.obstacle(provider: provider.id, model: ""), isChosen: shown == provider.id
                        ) { shown = provider.id }
                    }
                }
                .padding(8)
            }
            .frame(width: 210)
            Divider()
            ScrollView {
                VStack(alignment: .leading, spacing: 2) {
                    if let provider = shown.flatMap({ options.provider($0) }) {
                        let all = rows(of: provider)
                        let first = all.filter { options.isPinned($0.model, of: provider.id) }
                        if !first.isEmpty {
                            heading("Shown first")
                            ForEach(first) { modelRow($0) }
                            heading("All models")
                        }
                        ForEach(all.filter { !options.isPinned($0.model, of: provider.id) }) { modelRow($0) }
                    }
                }
                .padding(8)
            }
            .frame(maxWidth: .infinity)
        }
    }

    @ViewBuilder private var results: some View {
        let found = matches
        if found.isEmpty {
            ContentUnavailableView.search(text: query)
        } else {
            ScrollView {
                VStack(alignment: .leading, spacing: 2) { ForEach(found) { modelRow($0, showsProvider: true) } }
                    .padding(8)
            }
        }
    }

    private func rows(of provider: Provider) -> [Row] {
        var rows = [Row(provider: provider, model: "", name: "Default model", note: provider.defaultModel.map { "Now \(provider.modelName($0))" })]
        rows += (provider.models ?? []).map { Row(provider: provider, model: $0.id, name: $0.label, note: $0.description ?? $0.id) }
        // A model in use that the list does not have must not look unchosen.
        if let config = options.config, config.provider == provider.id, !rows.contains(where: { $0.model == config.model }) {
            rows.append(Row(provider: provider, model: config.model, name: config.model, note: "Chosen, but not in the list"))
        }
        return rows
    }

    private var matches: [Row] {
        let words = query.split(separator: " ")
        return options.providers.flatMap { rows(of: $0) }.filter { row in
            let text = "\(row.name) \(row.model) \(row.provider.label)"
            return words.allSatisfy { text.localizedCaseInsensitiveContains($0) }
        }
    }

    private func isUsable(_ row: Row) -> Bool { options.obstacle(provider: row.provider.id, model: row.model) == nil }

    private func pick(_ row: Row) {
        options.choose(provider: row.provider.id, model: row.model)
        close()
    }

    private func modelRow(_ item: Row, showsProvider: Bool = false) -> some View {
        let isPinned = options.isPinned(item.model, of: item.provider.id)
        let isChosen = options.config?.provider == item.provider.id && options.config?.model == item.model
        return HStack(spacing: 4) {
            row(
                item.name, note: options.obstacle(provider: item.provider.id, model: item.model) ?? (showsProvider ? item.provider.label : item.note),
                isChosen: isChosen
            ) { pick(item) }
            .disabled(!isUsable(item))
            if !item.model.isEmpty {
                Button { options.togglePin(item.model, of: item.provider.id) } label: {
                    Image(systemName: isPinned ? "pin.fill" : "pin")
                }
                .buttonStyle(.borderless)
                .foregroundStyle(.secondary)
                .help(isPinned ? "Stop showing \(item.name) first" : "Show \(item.name) first")
                .accessibilityLabel(isPinned ? "Stop showing \(item.name) first" : "Show \(item.name) first")
            }
        }
    }

    private func heading(_ text: String) -> some View {
        Text(text)
            .font(.ui(.caption).bold())
            .foregroundStyle(.secondary)
            .padding(.horizontal, 8)
            .padding(.top, 6)
            .accessibilityAddTraits(.isHeader)
    }

    private func row(_ title: String, note: String? = nil, isChosen: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            VStack(alignment: .leading, spacing: 1) {
                Text(title).lineLimit(1)
                if let note { Text(note).font(.ui(.caption)).foregroundStyle(.secondary).lineLimit(1) }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal, 8)
            .padding(.vertical, 4)
            .background(isChosen ? AnyShapeStyle(.tint.opacity(0.22)) : AnyShapeStyle(.clear), in: .rect(cornerRadius: 6))
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(isChosen ? .isSelected : [])
    }
}
