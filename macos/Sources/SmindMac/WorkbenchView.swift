import SmindKit
import SwiftUI
import UniformTypeIdentifiers

/// The panes and tabs of the open task.
struct WorkbenchView: View {
    @Environment(AppModel.self) private var app
    let task: TaskItem

    var body: some View {
        LayoutView(node: app.workbench.layout.root, task: task)
            .onAppear { app.openWantedTerminal() }
            .onChange(of: app.connection.phase) { app.openWantedTerminal() }
            .onChange(of: task.id) { app.openWantedTerminal() }
            .onChange(of: Gone(task: task.id, panels: app.hub.panels.all), initial: true) { closeGonePanels() }
    }
}

extension WorkbenchView {
    private struct Gone: Equatable { var task: Int64; var panels: [PluginPanel]? }

    /// Tabs of a plugin that was turned off. Only when the daemon has said what there is.
    private func closeGonePanels() {
        let panels = app.hub.panels
        guard panels.all != nil, app.workbench.taskID == task.id else { return }
        func isGone(_ tab: PaneTab) -> Bool { tab.kind == .plugin && PluginPanelID(tab.value).flatMap { panels[$0] } == nil }
        if app.workbench.layout.tabs.contains(where: isGone) { app.workbench.edit { $0.close(where: isGone) } }
    }
}

private struct LayoutView: View {
    let node: LayoutNode
    let task: TaskItem

    var body: some View {
        switch node {
        case .pane(let pane): PaneView(pane: pane, task: task)
        case .split(let split): SplitView(split: split, task: task)
        }
    }
}

/// Panes in a row or stacked, with dividers to drag.
private struct SplitView: View {
    @Environment(AppModel.self) private var app
    let split: Split
    let task: TaskItem
    /// The sizes while a divider is dragged. The layout is saved once, at the end.
    @State private var dragged: [Double]?

    private static let divider: CGFloat = 1

    var body: some View {
        GeometryReader { room in
            let length = (split.isStacked ? room.size.height : room.size.width) - Self.divider * CGFloat(split.children.count - 1)
            let sizes = dragged ?? split.sizes
            let stack = split.isStacked ? AnyLayout(VStackLayout(spacing: 0)) : AnyLayout(HStackLayout(spacing: 0))
            stack {
                ForEach(Array(split.children.enumerated()), id: \.element.id) { index, child in
                    if index > 0 { divider(index, length) }
                    let size = max(0, length * (sizes.indices.contains(index) ? sizes[index] : 0))
                    LayoutView(node: child, task: task)
                        .frame(width: split.isStacked ? nil : size, height: split.isStacked ? size : nil)
                        .clipped()
                }
            }
        }
    }

    private func divider(_ index: Int, _ length: CGFloat) -> some View {
        Rectangle()
            .fill(.separator)
            .frame(width: split.isStacked ? nil : Self.divider, height: split.isStacked ? Self.divider : nil)
            // Wider than it looks, so that it can be caught.
            .overlay {
                Color.clear
                    .frame(width: split.isStacked ? nil : 9, height: split.isStacked ? 9 : nil)
                    .contentShape(.rect)
                    .onHover { inside in
                        if inside { (split.isStacked ? NSCursor.resizeUpDown : .resizeLeftRight).push() } else { NSCursor.pop() }
                    }
                    .gesture(
                        DragGesture(minimumDistance: 1, coordinateSpace: .global)
                            .onChanged { drag in
                                let moved = (split.isStacked ? drag.translation.height : drag.translation.width) / max(length, 1)
                                var sizes = split.sizes
                                let both = sizes[index - 1] + sizes[index]
                                sizes[index - 1] = min(max(sizes[index - 1] + moved, 0.1), both - 0.1)
                                sizes[index] = both - sizes[index - 1]
                                dragged = sizes
                            }
                            .onEnded { _ in
                                if let dragged { app.workbench.edit { $0.resize(split.id, to: dragged) } }
                                dragged = nil
                            }
                    )
            }
            .zIndex(1)
            .accessibilityElement()
            .accessibilityLabel("Divider")
            .accessibilityValue(split.sizes.indices.contains(index - 1) ? split.sizes[index - 1].formatted(.percent.precision(.fractionLength(0))) : "")
            .accessibilityAdjustableAction { way in
                var sizes = split.sizes
                guard sizes.indices.contains(index) else { return }
                let both = sizes[index - 1] + sizes[index]
                sizes[index - 1] = min(max(sizes[index - 1] + (way == .increment ? 0.05 : -0.05), 0.1), both - 0.1)
                sizes[index] = both - sizes[index - 1]
                app.workbench.edit { $0.resize(split.id, to: sizes) }
            }
    }
}

private struct PaneView: View {
    @Environment(AppModel.self) private var app
    let pane: Pane
    let task: TaskItem
    @State private var isTargeted = false

    var body: some View {
        VStack(spacing: 0) {
            TabStrip(pane: pane, task: task)
            Divider()
            GeometryReader { room in
                content
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .overlay { if isTargeted { dropMark } }
                    // A tab dropped near an edge gets a pane of its own there.
                    .dropDestination(for: DraggedTab.self) { items, place in
                        guard let item = items.first, item.belongs(to: app.workbench.taskID) else { return false }
                        return drop(item.id, at: edge(of: place, in: room.size))
                    } isTargeted: { isTargeted = $0 }
            }
        }
        .simultaneousGesture(TapGesture().onEnded { app.clicked(pane: pane.id) })
    }

    @ViewBuilder private var content: some View {
        if let tab = pane.activeTab {
            // Its own view for each tab, so that nothing of one shows in the next. Two tasks can have the same file open.
            Group {
                switch tab.kind {
                case .chat: ChatView()
                case .terminal: TerminalPane(shell: app.shells.shell(tab.value, in: task.id), task: task, pane: pane.id)
                case .file: FileTabHost(path: tab.value, task: task)
                case .diff: DiffTab(path: tab.value, task: task)
                case .plugin: if let place = PluginPanelID(tab.value) { PluginPanelView(place: place, taskID: task.id) }
                }
            }
            .id(tab.kind == .chat ? "chat" : "\(task.id) \(tab.id)")
        } else if pane.id == TaskLayout.mainPane {
            EmptyPane()
        }
    }

    private func edge(of place: CGPoint, in size: CGSize) -> TaskLayout.Edge? {
        let (x, y) = (place.x / max(size.width, 1), place.y / max(size.height, 1))
        let nearest = [(x, TaskLayout.Edge.left), (1 - x, .right), (y, .top), (1 - y, .bottom)].min { $0.0 < $1.0 }
        return nearest.flatMap { $0.0 < 0.25 ? $0.1 : nil }
    }

    private func drop(_ id: String, at edge: TaskLayout.Edge?) -> Bool {
        guard let tab = app.workbench.layout.tabs.first(where: { $0.id == id }) else { return false }
        app.workbench.edit { layout in
            if let edge { layout.open(tab, beside: pane.id, at: edge) } else { layout.move(id, to: pane.id) }
        }
        return true
    }

    private var dropMark: some View {
        RoundedRectangle(cornerRadius: 8)
            .strokeBorder(.tint, style: StrokeStyle(lineWidth: 2, dash: [6]))
            .background(.tint.opacity(0.08), in: .rect(cornerRadius: 8))
            .padding(4)
            .allowsHitTesting(false)
    }
}

/// Opens the document of a file tab once the tab is on screen: building a view must not change what the views read.
private struct FileTabHost: View {
    @Environment(AppModel.self) private var app
    let path: String
    let task: TaskItem

    var body: some View {
        if let file = app.documents.opened(path, in: task.id) {
            FileTab(file: file, task: task)
        } else {
            ProgressView()
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .task { _ = app.documents.document(path, in: task.id) }
        }
    }
}

/// The main pane without a tab: every chat of the task is still there to open.
private struct EmptyPane: View {
    @Environment(AppModel.self) private var app

    var body: some View {
        let chats = app.chat.chats
        ContentUnavailableView {
            Label(chats.isEmpty ? "No Chat" : "Nothing Open", systemImage: "bubble.left.and.text.bubble.right")
        } actions: {
            ForEach(chats.suffix(5)) { chat in
                Button(chat.name) { app.workbench.show(chat: chat.id) }.buttonStyle(.link)
            }
            Button("New Chat") { Task { await app.chat.newChat() } }
        }
    }
}

extension UTType {
    static let smindTab = UTType(exportedAs: "dev.spacingmind.native.tab")
}

struct DraggedTab: Codable, Transferable {
    var id: String
    var taskID: Int64?
    static var transferRepresentation: some TransferRepresentation {
        CodableRepresentation(contentType: .smindTab)
    }

    func belongs(to task: Int64?) -> Bool { task != nil && taskID == task }
}

private struct TabStrip: View {
    @Environment(AppModel.self) private var app
    let pane: Pane
    let task: TaskItem

    /// Names give way before tabs leave the strip: the first one, the chat, was the first to go.
    static func widestName(of count: Int, in room: CGFloat) -> CGFloat {
        min(180, max(48, room / CGFloat(max(count, 1)) - 64))
    }

    var body: some View {
        HStack(spacing: 4) {
            GeometryReader { room in
                ScrollViewReader { reader in
                    ScrollView(.horizontal) {
                        HStack(spacing: 2) {
                            ForEach(pane.tabs) { tab in
                                TabButton(tab: tab, pane: pane, widest: Self.widestName(of: pane.tabs.count, in: room.size.width)).id(tab.id)
                            }
                        }
                        .padding(.horizontal, 6)
                        .frame(height: room.size.height)
                    }
                    .scrollIndicators(.never)
                    .onChange(of: pane.active) { if let id = pane.active { withAnimation(Look.isStill ? nil : .default) { reader.scrollTo(id) } } }
                }
            }
            // Behind the last tab counts as the end of the strip.
            .dropDestination(for: DraggedTab.self) { items, _ in
                guard let item = items.first, item.belongs(to: app.workbench.taskID) else { return false }
                app.workbench.edit { $0.move(item.id, to: pane.id) }
                return true
            }
            Menu {
                NewTabItems(pane: pane)
            } label: {
                Image(systemName: "plus")
            }
            .menuStyle(.button)
            .buttonStyle(.borderless)
            .menuIndicator(.hidden)
            .fixedSize()
            .padding(.trailing, 8)
            .accessibilityLabel("New tab")
        }
        .frame(height: 32)
        .background(.bar)
    }
}

private struct NewTabItems: View {
    @Environment(AppModel.self) private var app
    let pane: Pane

    var body: some View {
        let shown = Set(app.workbench.layout.tabs.compactMap(\.chatID))
        let hidden = app.chat.chats.filter { !shown.contains($0.id) }
        Button("New Chat") { Task { await app.chat.newChat() } }
        Button("New Terminal") { app.newTerminal(in: pane.id) }
        Button("New Terminal to the Right") { app.newTerminal(in: pane.id, at: .right) }
        Button("New Terminal Below") { app.newTerminal(in: pane.id, at: .bottom) }
        let panels = app.hub.panels.forTasks
        if !panels.isEmpty {
            Divider()
            ForEach(panels, id: \.place) { panel in Button(panel.title) { app.open(panel: panel.place) } }
        }
        if !hidden.isEmpty {
            Divider()
            Menu("Open Chat") {
                ForEach(hidden.reversed()) { chat in Button(chat.name) { app.workbench.show(chat: chat.id) } }
            }
        }
    }
}

private struct TabButton: View {
    @Environment(AppModel.self) private var app
    let tab: PaneTab
    let pane: Pane
    let widest: CGFloat
    @State private var isHovered = false
    @Environment(\.colorSchemeContrast) private var contrast
    @State private var renames = false
    @State private var newName = ""

    var body: some View {
        let isActive = pane.active == tab.id
        let isFocused = app.workbench.layout.focused == pane.id
        HStack(spacing: 5) {
            Image(systemName: symbol).imageScale(.small).foregroundStyle(.secondary)
            if tab.kind == .file, app.documents.opened(tab.value, in: app.workbench.taskID ?? 0)?.isDirty == true {
                Circle().fill(.secondary).frame(width: 6, height: 6).accessibilityLabel("Edited")
            }
            Text(app.name(of: tab)).lineLimit(1).frame(maxWidth: widest, alignment: .leading).fixedSize()
            Button("Close \(app.name(of: tab))", systemImage: "xmark") { app.closeTab(tab) }
                .labelStyle(.iconOnly)
                .buttonStyle(.borderless)
                .imageScale(.small)
                .opacity(isHovered || isActive || contrast == .increased ? 1 : 0.35)
        }
        .font(.ui(.callout))
        .padding(.horizontal, 9)
        .frame(height: 24)
        .background(isActive ? AnyShapeStyle(isFocused ? AnyShapeStyle(.tint.opacity(0.18)) : AnyShapeStyle(.quaternary)) : AnyShapeStyle(.clear), in: .rect(cornerRadius: 6))
        .contentShape(.rect)
        .onTapGesture { app.activate(tab) }
        // With Full Keyboard Access, tabs are stops like buttons.
        .focusable(interactions: .activate)
        .onKeyPress(keys: [.return, .space]) { _ in
            app.activate(tab)
            return .handled
        }
        .onHover { isHovered = $0 }
        .help(tab.kind == .file || tab.kind == .diff ? tab.value : app.name(of: tab))
        .accessibilityElement(children: .contain)
        .accessibilityAddTraits(isActive ? [.isButton, .isSelected] : .isButton)
        .accessibilityAction { app.activate(tab) }
        .draggable(DraggedTab(id: tab.id, taskID: app.workbench.taskID))
        .dropDestination(for: DraggedTab.self) { items, _ in
            guard let item = items.first, item.belongs(to: app.workbench.taskID) else { return false }
            app.workbench.edit { $0.move(item.id, to: pane.id, before: tab.id) }
            return true
        }
        .contextMenu { menu }
        .alert("Name this terminal", isPresented: $renames) {
            TextField("Name", text: $newName)
            Button("Save") { app.shells.names.set(newName, for: tab.value) }
            Button("Cancel", role: .cancel) {}
        }
    }

    private var symbol: String {
        switch tab.kind {
        case .chat: "bubble.left"
        case .terminal: "terminal"
        case .file: "doc.text"
        case .diff: "plus.forwardslash.minus"
        case .plugin: PluginIcon.symbol(PluginPanelID(tab.value).flatMap { app.hub.panels[$0]?.icon } ?? "")
        }
    }

    @ViewBuilder private var menu: some View {
        Button("Close") { app.closeTab(tab) }
        Button("Close Others") { app.closeTabs(pane.tabs.filter { $0.id != tab.id }) }
            .disabled(pane.tabs.count < 2)
        let index = pane.tabs.firstIndex(of: tab) ?? 0
        Button("Close to the Left") { app.closeTabs(Array(pane.tabs.prefix(index))) }.disabled(index == 0)
        Button("Close to the Right") { app.closeTabs(Array(pane.tabs.dropFirst(index + 1))) }.disabled(index == pane.tabs.count - 1)
        if let chat = app.chat.chats.first(where: { $0.id == tab.chatID }) {
            Divider()
            Button("Rename…") { app.chatSheet = .rename(chat) }
            Button("Archive…") { app.chatSheet = .archive(chat) }.disabled(app.sidebar.runningChats(of: chat.taskID).contains(chat.id))
        }
        if tab.kind != .chat {
            Divider()
            Button("Move to the Left") { app.workbench.edit { $0.open(tab, beside: pane.id, at: .left) } }
            Button("Move to the Right") { app.workbench.edit { $0.open(tab, beside: pane.id, at: .right) } }
            Button("Move Above") { app.workbench.edit { $0.open(tab, beside: pane.id, at: .top) } }
            Button("Move Below") { app.workbench.edit { $0.open(tab, beside: pane.id, at: .bottom) } }
            if pane.id != TaskLayout.mainPane { Button("Move to the Main Pane") { app.workbench.edit { $0.move(tab.id, to: TaskLayout.mainPane) } } }
        }
        if tab.kind == .file, let task = app.selectedTask {
            Divider()
            FileActions(path: tab.value, task: task)
        }
        if tab.kind == .terminal {
            Divider()
            Button("Rename…") {
                newName = app.shells.names[tab.value] ?? ""
                renames = true
            }
            Button("End Shell", role: .destructive) { app.endShell(tab.value) }
        }
    }
}
