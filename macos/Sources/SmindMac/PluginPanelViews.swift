import AppKit
import SmindKit
import SwiftUI

/// A panel of a plugin, in a tab of a task or as a page of its own.
struct PluginPanelView: View {
    @Environment(AppModel.self) private var app
    @State private var model: PluginPanelModel

    init(place: PluginPanelID, taskID: Int64?) { _model = State(initialValue: PluginPanelModel(place, taskID: taskID)) }

    private struct Trigger: Equatable { var version: Int; var isConnected: Bool }

    var body: some View {
        let panels = app.hub.panels
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                if let trouble = model.trouble { ErrorText(trouble) }
                if let error = model.error {
                    HStack {
                        ErrorText(error)
                        Button("Try Again") { refresh() }
                    }
                }
                if let shown = model.shown {
                    PluginNodeView(node: shown) { action, values in
                        guard let client = panels.client else { return }
                        // The draft of now. The plugin may answer when another task is open.
                        let key = app.selectedTaskID == nil ? nil : app.chat.draftKey
                        Task { await model.run(action, values: values, client: client, write: { write($0, key) }, open: app.open(panel:), refresh: refresh) }
                    }
                } else if model.error == nil {
                    ProgressView().controlSize(.small).frame(maxWidth: .infinity)
                }
            }
            .padding(16)
            .frame(maxWidth: 760, alignment: .leading)
            .frame(maxWidth: .infinity)
        }
        .safeAreaInset(edge: .bottom, spacing: 0) {
            HStack(spacing: 6) {
                Image(systemName: "puzzlepiece.extension").accessibilityHidden(true).imageScale(.small)
                Text("From the plugin \(model.place.plugin)")
                Spacer()
                if model.isBusy { ProgressView().controlSize(.mini) }
                Button("Refresh", systemImage: "arrow.clockwise") { refresh() }.labelStyle(.iconOnly).buttonStyle(.borderless).help("Refresh")
            }
            .font(.ui(.caption)).foregroundStyle(.secondary)
            .padding(.horizontal, 12).padding(.vertical, 5)
            .background(.bar)
        }
        .task(id: Trigger(version: panels.version(of: model.place), isConnected: panels.client != nil)) {
            if let client = panels.client { await model.load(client) }
        }
        // What a plugin writes is untrusted, so the user sees where a link goes first.
        .environment(\.openURL, OpenURLAction { url in
            if let page = PluginAction.webPage(url.absoluteString) { model.askedPage = page }
            return .handled
        })
        .confirmationDialog("Open \(model.askedPage?.host ?? "")?", isPresented: Binding { model.askedPage != nil } set: { if !$0 { model.askedPage = nil } }, presenting: model.askedPage) { page in
            Button("Open in the Browser") { NSWorkspace.shared.open(page) }
        } message: { page in
            Text("The plugin \(model.place.plugin) wants to open \(page.absoluteString)")
        }
    }

    private func refresh() { app.hub.panels.refresh(model.place) }

    private func write(_ text: String, _ key: ChatModel.DraftKey?) -> Bool {
        guard let key else { return false }
        app.write(toChat: text, key)
        return true
    }
}

struct PluginNodeView: View {
    typealias Act = @MainActor (PluginAction, [String: JSONValue]?) -> Void
    let node: PluginNode
    let act: Act

    var body: some View {
        switch node {
        case .stack(let children, let isRow, let wraps, let gap):
            let layout = !isRow ? AnyLayout(VStackLayout(alignment: .leading, spacing: gap)) : wraps ? AnyLayout(FlowLayout(gap: gap)) : AnyLayout(HStackLayout(spacing: gap))
            layout { ForEach(Array(children.enumerated()), id: \.offset) { _, child in AnyView(PluginNodeView(node: child, act: act)) } }
        case .heading(let text, let level):
            Text(text).font(.ui(level == 1 ? .title2 : level == 2 ? .title3 : .headline)).accessibilityAddTraits(.isHeader)
        case .text(let text, let isSmall, let tone):
            Text(text).font(.ui(isSmall ? .callout : .body)).foregroundStyle(tone.style).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
        case .markdown(let text): MarkdownView(source: text)
        case .badge(let text, let icon, let tone): badge(text, icon, tone)
        case .button(let title, let icon, let isDangerous, let isDisabled, let action):
            Button { if let action { act(action, nil) } } label: {
                HStack(spacing: 4) {
                    PluginIcon(icon: icon)
                    Text(title)
                }
                .foregroundStyle(isDangerous ? AnyShapeStyle(.trouble) : AnyShapeStyle(.primary))
            }
            .disabled(isDisabled || action == nil)
        case .list(let items): VStack(alignment: .leading, spacing: 2) { ForEach(Array(items.enumerated()), id: \.offset) { _, item in row(item) } }
        case .facts(let facts):
            Grid(alignment: .topLeading, horizontalSpacing: 12, verticalSpacing: 4) {
                ForEach(Array(facts.enumerated()), id: \.offset) { _, fact in
                    GridRow {
                        Text(fact.key).foregroundStyle(.secondary)
                        Text(fact.value).foregroundStyle(fact.tone.style).textSelection(.enabled)
                    }
                    .accessibilityElement(children: .combine)
                }
            }
            .font(.ui(.callout))
        case .table(let columns, let rows): table(columns, rows)
        case .code(let text): CodeBlock(text: text)
        case .diff(let text): DiffText(text: text)
        case .progress(let value, let label, let tone):
            ProgressView(value: value) { if !label.isEmpty { Text(label).font(.ui(.callout)) } }.tint(tone.map(\.color)).accessibilityLabel(label)
        case .form(let form): PluginFormView(form: form, act: act)
        case .empty(let title, let text, let icon):
            VStack(spacing: 6) {
                PluginIcon(icon: icon ?? .name("Puzzle")).font(.title2).foregroundStyle(.secondary)
                Text(title).font(.ui(.headline))
                if !text.isEmpty { Text(text).foregroundStyle(.secondary) }
            }
            .multilineTextAlignment(.center)
            .padding(.vertical, 20)
            .frame(maxWidth: .infinity)
        case .error(let title, let text):
            VStack(alignment: .leading, spacing: 2) {
                Label(title, systemImage: "exclamationmark.triangle").font(.ui(.headline)).foregroundStyle(.trouble)
                if !text.isEmpty { Text(text).textSelection(.enabled) }
            }
        case .unknown:
            Text("This app cannot show this part yet.").font(.ui(.callout)).foregroundStyle(.secondary)
        }
    }

    private func badge(_ text: String, _ icon: PluginNode.Icon?, _ tone: PluginNode.Tone?) -> some View {
        HStack(spacing: 4) {
            PluginIcon(icon: icon)
            Text(text)
        }
        .font(.ui(.callout)).foregroundStyle(tone.style)
        .padding(.horizontal, 8).padding(.vertical, 2)
        .overlay { Capsule().strokeBorder(.separator) }
    }

    @ViewBuilder private func row(_ item: PluginNode.Item) -> some View {
        let line = HStack(spacing: 8) {
            PluginIcon(icon: item.icon).foregroundStyle(.secondary).frame(width: 18)
            Text(item.title).foregroundStyle(item.tone.style).lineLimit(1)
            Spacer(minLength: 0)
            if !item.subtitle.isEmpty { Text(item.subtitle).font(.ui(.callout)).foregroundStyle(.secondary).lineLimit(1) }
            if !item.badge.isEmpty { badge(item.badge, nil, nil) }
        }
        .padding(.vertical, 3)
        .contentShape(.rect)
        if let action = item.action { Button { act(action, nil) } label: { line }.buttonStyle(.plain) } else { line.accessibilityElement(children: .combine) }
    }

    private func table(_ columns: [PluginNode.Column], _ rows: [[String]]) -> some View {
        ScrollView(.horizontal) {
            Grid(alignment: .leading, horizontalSpacing: 16, verticalSpacing: 5) {
                GridRow {
                    ForEach(Array(columns.enumerated()), id: \.offset) { _, column in Text(column.label).bold().gridColumnAlignment(column.isAtEnd ? .trailing : .leading) }
                }
                Divider()
                ForEach(Array(rows.enumerated()), id: \.offset) { _, row in
                    GridRow { ForEach(Array(row.enumerated()), id: \.offset) { _, cell in Text(cell).textSelection(.enabled) } }
                }
            }
            .font(.ui(.callout))
            .padding(.bottom, 4)
        }
    }
}

private struct PluginFormView: View {
    let form: PluginNode.Form
    let act: PluginNodeView.Act
    @State private var values: [String: JSONValue]

    init(form: PluginNode.Form, act: @escaping PluginNodeView.Act) {
        (self.form, self.act) = (form, act)
        _values = State(initialValue: form.start)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            ForEach(form.fields) { field in
                switch field.kind {
                case .toggle: Toggle(field.label, isOn: Binding { values[field.name] == .bool(true) } set: { values[field.name] = .bool($0) })
                case .select(let options):
                    Picker(title(field), selection: text(field)) { ForEach(options, id: \.self) { Text($0.label).tag($0.value) } }.fixedSize()
                case .text, .secret:
                    VStack(alignment: .leading, spacing: 3) {
                        Text(title(field)).font(.ui(.callout)).foregroundStyle(.secondary)
                        if field.kind == .secret { SecureField(field.label, text: text(field), prompt: Text(field.placeholder)) } else { TextField(field.label, text: text(field), prompt: Text(field.placeholder)) }
                    }
                    .labelsHidden().textFieldStyle(.roundedBorder)
                }
            }
            Button(form.submit) { if let action = form.action { act(action, values) } }.disabled(form.action == nil || form.isBlocked(values))
        }
        .frame(maxWidth: 460, alignment: .leading)
        // Another form in the same place starts with its own values.
        .onChange(of: form.fields) { old, new in
            values = Dictionary(new.map { field in (field.name, old.contains(field) ? values[field.name] ?? field.start : field.start) }) { first, _ in first }
        }
    }

    private func title(_ field: PluginNode.Field) -> String { field.isRequired ? "\(field.label) (required)" : field.label }
    private func text(_ field: PluginNode.Field) -> Binding<String> { Binding { values[field.name]?.stringValue ?? "" } set: { values[field.name] = .string($0) } }
}

/// An icon that a plugin names, or brings as a drawing that the daemon has cleaned.
struct PluginIcon: View {
    let icon: PluginNode.Icon?

    var body: some View {
        switch icon {
        case .name(let name): Image(systemName: Self.symbol(name)).accessibilityHidden(true)
        case .svg(let text):
            if let image = NSImage(data: Data(text.utf8)), image.isValid {
                Image(nsImage: image).renderingMode(.template).resizable().scaledToFit().frame(width: 16, height: 16).accessibilityHidden(true)
            } else { Image(systemName: Self.symbol("")).accessibilityHidden(true) }
        case nil: EmptyView()
        }
    }

    static func symbol(_ name: String) -> String {
        [
            "Hand": "hand.raised", "Info": "info.circle", "Zap": "bolt", "FlaskConical": "flask", "Wand2": "wand.and.stars", "WandSparkles": "wand.and.stars", "PlayCircle": "play.circle",
            "CirclePlay": "play.circle", "FileText": "doc.text", "Inbox": "tray", "Check": "checkmark", "X": "xmark", "Plus": "plus", "Search": "magnifyingglass", "Settings": "gearshape",
            "Star": "star", "Bell": "bell", "Bug": "ladybug", "Clock": "clock", "Code": "chevron.left.forwardslash.chevron.right", "Database": "cylinder.split.1x2", "Download": "arrow.down.circle",
            "Upload": "arrow.up.circle", "Eye": "eye", "Folder": "folder", "GitBranch": "arrow.triangle.branch", "GitPullRequest": "arrow.triangle.pull", "Globe": "globe", "Link": "link",
            "List": "list.bullet", "Lock": "lock", "Mail": "envelope", "MessageSquare": "bubble.left", "Play": "play", "RefreshCw": "arrow.clockwise", "Rocket": "paperplane", "Shield": "shield",
            "Sparkles": "sparkles", "Terminal": "terminal", "Wrench": "wrench", "TriangleAlert": "exclamationmark.triangle", "CircleAlert": "exclamationmark.circle", "CircleCheck": "checkmark.circle",
            "ExternalLink": "arrow.up.forward.square", "Calendar": "calendar", "Tag": "tag", "Flag": "flag", "Lightbulb": "lightbulb", "Users": "person.2",
            "Filter": "line.3.horizontal.decrease.circle",
        ][name] ?? "puzzlepiece.extension"
    }
}

private extension PluginNode.Tone {
    var color: Color {
        switch self {
        case .success: .fine
        case .warning: .caution
        case .danger: .trouble
        case .muted: .secondary
        }
    }
}

private extension Optional where Wrapped == PluginNode.Tone {
    var style: AnyShapeStyle { map { $0 == .muted ? AnyShapeStyle(.secondary) : AnyShapeStyle($0.color) } ?? AnyShapeStyle(.primary) }
}

/// Side by side, on as many lines as it takes.
struct FlowLayout: Layout {
    var gap: Double

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize { place(subviews, in: proposal.width ?? .infinity).size }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        for (view, spot) in zip(subviews, place(subviews, in: bounds.width).spots) { view.place(at: CGPoint(x: bounds.minX + spot.x, y: bounds.minY + spot.y), proposal: .unspecified) }
    }

    private func place(_ views: Subviews, in width: Double) -> (size: CGSize, spots: [CGPoint]) {
        var spots: [CGPoint] = [], (x, y, line, widest) = (0.0, 0.0, 0.0, 0.0)
        for view in views {
            let size = view.sizeThatFits(.unspecified)
            if x > 0, x + size.width > width { (x, y, line) = (0, y + line + gap, 0) }
            spots.append(CGPoint(x: x, y: y))
            widest = max(widest, x + size.width)
            line = max(line, size.height)
            x += size.width + gap
        }
        return (CGSize(width: widest, height: y + line), spots)
    }
}
