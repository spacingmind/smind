import AppKit
import SmindKit
import SwiftUI

/// Every shortcut, to read or to change.
struct ShortcutList: View {
    @Environment(AppModel.self) private var app
    var isEditable = false
    @State private var query = ""
    @State private var recorded: Recording?
    @State private var problem: String?
    @State private var question: Question?

    private struct Recording: Equatable {
        var id: String
        var mode: ShortcutCapture.Mode
    }

    private struct Question: Identifiable {
        var id: String
        var chord: Chord
        var other: String
    }

    var body: some View {
        let table = app.hub.shortcuts
        VStack(spacing: 0) {
            HStack {
                TextField("Find a shortcut", text: $query).textFieldStyle(.roundedBorder)
                if isEditable { Button("Reset All") { table.resetAll() }.disabled(!table.hasChanges) }
            }
            .padding(.bottom, 8)
            if let problem { Label(problem, systemImage: "exclamationmark.triangle").foregroundStyle(.trouble).font(.ui(.callout)).padding(.bottom, 6) }
            List {
                ForEach(AppAction.Section.allCases, id: \.self) { section in
                    let actions = Matching.filter(table.actions.filter { $0.section == section.rawValue && AppAction.named($0.id).isVisible(in: app.hub) }, query) { [($0.title, 1), (table[$0.id]?.description ?? "", 1)] }
                    if !actions.isEmpty { Section(section.rawValue) { ForEach(actions) { row($0, table) } } }
                }
                if query.isEmpty {
                    Section("Always") {
                        fixed("Tab by number", "⌘1 to ⌘9")
                        fixed("Task by number", "⌃1 to ⌃9")
                        fixed("Save the file", "⌘S")
                        fixed("Send now, ending the running turn", "⌘↩")
                        fixed("Stop the running turn, from the message field", "⎋")
                        fixed("New line in a message", "⌥↩")
                    }
                }
            }
        }
        .alert("Use \(question?.chord.description ?? "") here?", isPresented: Binding(get: { question != nil }, set: { if !$0 { question = nil } }), presenting: question) { asked in
            Button("Use Here") { table.set(asked.chord, for: asked.id) }
            Button("Cancel", role: .cancel) {}
        } message: { asked in
            Text("It starts “\(asked.other)” now, which then has no shortcut.")
        }
    }

    private func fixed(_ title: String, _ keys: String) -> some View {
        LabeledContent(title) { Text(keys) }
    }

    @ViewBuilder private func row(_ action: ShortcutTable.Action, _ table: ShortcutTable) -> some View {
        LabeledContent(action.title.replacingOccurrences(of: "…", with: "")) {
            if isEditable {
                if table.isChanged(action.id) {
                    Button("Reset", systemImage: "arrow.uturn.backward") { table.reset(action.id) }.labelStyle(.iconOnly).buttonStyle(.borderless)
                        .help("Back to \(action.standard?.description ?? "no shortcut")")
                }
                ShortcutRecorder(
                    chord: table[action.id], fixed: action.fixedKeys, table: table,
                    mode: Binding(get: { recorded?.id == action.id ? recorded?.mode : nil }, set: { recorded = $0.map { Recording(id: action.id, mode: $0) } })
                ) { new in
                    problem = new.flatMap(table.problem)
                    guard problem == nil else { return }
                    if let new, let other = table.others(with: new, than: action.id).first {
                        question = Question(id: action.id, chord: new, other: other.title)
                    } else {
                        table.set(new, for: action.id)
                    }
                }
                .accessibilityLabel("Shortcut for \(action.title)")
            } else {
                let keys = table[action.id]?.description ?? action.fixedKeys
                Text(keys ?? "None").foregroundStyle(keys == nil ? .tertiary : .primary)
            }
        }
    }
}

private extension ShortcutTable.Action {
    /// macOS itself opens the settings with these keys.
    var fixedKeys: String? { id == "settings.open" ? "⌘," : nil }
}

/// Buttons that take the next keys pressed.
private struct ShortcutRecorder: View {
    let chord: Chord?
    /// What starts it while it has no other keys.
    let fixed: String?
    let table: ShortcutTable
    @Binding var mode: ShortcutCapture.Mode?
    let record: @MainActor (Chord?) -> Void
    @State private var capture: ShortcutCapture?
    @State private var monitor: Any?

    var body: some View {
        HStack(spacing: 6) {
            Button(capture?.prompt ?? chord?.description ?? fixed ?? "None") { mode = mode == nil ? .single : nil }
                .frame(minWidth: 90, alignment: .trailing)
            if mode == nil {
                Button("Record Chord…", systemImage: "ellipsis.rectangle") { mode = .chord }
                    .labelStyle(.iconOnly).buttonStyle(.borderless).help("Record keys in a row, such as ⌘K then S")
            }
        }
        .onChange(of: mode) { if let mode { listen(mode) } else { stop() } }
        .onDisappear {
            // A row that is not recording owns nothing: it must not end another row's recording.
            guard monitor != nil else { return }
            // Not left to onChange, which a view that is gone need not run: the monitor would go on taking every key.
            stop()
            mode = nil
        }
    }

    /// Before the menus see the keys, which would start what they start now.
    private func listen(_ mode: ShortcutCapture.Mode) {
        stop()
        capture = ShortcutCapture(mode)
        table.isRecording = true
        monitor = NSEvent.addLocalMonitorForEvents(matching: .keyDown) { event in
            guard !event.isARepeat else { return nil }
            switch capture?.take(event) {
            case .finished(let new):
                self.mode = nil
                record(new)
            case .cancelled: self.mode = nil
            case .going, nil: break
            }
            return nil
        }
    }

    private func stop() {
        if let monitor { NSEvent.removeMonitor(monitor) }
        monitor = nil
        capture = nil
        table.isRecording = false
    }
}

extension Shortcut {
    init?(_ event: NSEvent) {
        let special: [UInt16: String] = [123: "left", 124: "right", 125: "down", 126: "up", 36: "return", 53: "escape", 48: "tab", 49: "space", 51: "delete"]
        // The key without Shift: "/" and not "?".
        guard let key = special[event.keyCode] ?? event.characters(byApplyingModifiers: [])?.lowercased(), key.count == 1 || special[event.keyCode] != nil else { return nil }
        var modifiers: Set<Modifier> = []
        if event.modifierFlags.contains(.command) { modifiers.insert(.command) }
        if event.modifierFlags.contains(.option) { modifiers.insert(.option) }
        if event.modifierFlags.contains(.control) { modifiers.insert(.control) }
        if event.modifierFlags.contains(.shift) { modifiers.insert(.shift) }
        self.init(key, modifiers)
    }
}

struct ShortcutSheet: View {
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("Keyboard Shortcuts").font(.ui(.title2).bold())
            ShortcutList()
            HStack {
                Text("Change them in Settings > Shortcuts.").foregroundStyle(.secondary)
                Spacer()
                Button("Done") { dismiss() }.keyboardShortcut(.defaultAction)
            }
        }
        .padding(20)
        .frame(width: 520, height: 560)
    }
}
