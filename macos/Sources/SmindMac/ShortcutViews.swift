import AppKit
import SmindKit
import SwiftUI

/// Every shortcut, to read or to change.
struct ShortcutList: View {
    @Environment(AppModel.self) private var app
    var isEditable = false
    @State private var query = ""
    @State private var recorded: String?
    @State private var problem: String?
    @State private var question: Question?

    private struct Question: Identifiable {
        var id: String
        var shortcut: Shortcut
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
                    let actions = Matching.filter(table.actions.filter { $0.section == section.rawValue }, query) { [($0.title, 1), (table[$0.id]?.description ?? "", 1)] }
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
        .alert("Use \(question?.shortcut.description ?? "") here?", isPresented: Binding(get: { question != nil }, set: { if !$0 { question = nil } }), presenting: question) { asked in
            Button("Use Here") { table.set(asked.shortcut, for: asked.id) }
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
                ShortcutRecorder(shortcut: table[action.id], isRecording: Binding(get: { recorded == action.id }, set: { recorded = $0 ? action.id : nil })) { new in
                    problem = new.flatMap(table.problem)
                    guard problem == nil else { return }
                    if let new, let other = table.others(with: new, than: action.id).first {
                        question = Question(id: action.id, shortcut: new, other: other.title)
                    } else {
                        table.set(new, for: action.id)
                    }
                }
                .accessibilityLabel("Shortcut for \(action.title)")
            } else {
                Text(table[action.id]?.description ?? "None").foregroundStyle(table[action.id] == nil ? .tertiary : .primary)
            }
        }
    }
}

/// A button that takes the next keys pressed. Escape leaves things as they are, Delete takes the shortcut away.
private struct ShortcutRecorder: View {
    let shortcut: Shortcut?
    @Binding var isRecording: Bool
    let record: @MainActor (Shortcut?) -> Void
    @State private var monitor: Any?

    var body: some View {
        Button(isRecording ? "Press keys" : shortcut?.description ?? "None") { isRecording.toggle() }
            .frame(minWidth: 90, alignment: .trailing)
            .onChange(of: isRecording) { if isRecording { listen() } else { stop() } }
            .onDisappear(perform: stop)
    }

    /// Before the menus see the keys, which would start what they start now.
    private func listen() {
        monitor = NSEvent.addLocalMonitorForEvents(matching: .keyDown) { event in
            isRecording = false
            let isBare = event.modifierFlags.isDisjoint(with: [.command, .control, .option])
            if isBare, event.keyCode == 51 || event.keyCode == 117 {
                record(nil)
            } else if !isBare || event.keyCode != 53, let new = Shortcut(event) {
                record(new)
            }
            return nil
        }
    }

    private func stop() {
        if let monitor { NSEvent.removeMonitor(monitor) }
        monitor = nil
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
