import AppKit
import SmindKit
import SwiftUI
import UniformTypeIdentifiers

struct AppearanceSettings: View {
    @State private var results: [ImportResult] = []

    private struct ImportResult: Identifiable {
        let id = UUID()
        var file: String
        var theme: Theme?
        var problem: String?
    }

    private var looks: Binding<Appearance> { Binding { Look.settings } set: { Look.settings = $0 } }

    var body: some View {
        Form {
            interface
            text
            window
            accessibility
            themes
            sharing
        }
        .formStyle(.grouped)
    }

    private var interface: some View {
        Section("Interface") {
            Picker("Theme", selection: looks.scheme) {
                Text("Light").tag(Appearance.Scheme.light)
                Text("Dark").tag(Appearance.Scheme.dark)
                Text("System").tag(Appearance.Scheme.system)
            }
            .pickerStyle(.segmented)
            LabeledContent("Accent color") {
                HStack(spacing: 8) { ForEach(Appearance.Accent.allCases, id: \.self) { swatch($0) } }
            }
            Picker("Density", selection: looks.density) { densities }.pickerStyle(.segmented)
            Toggle(isOn: looks.celebrates) {
                Text("Celebrate finished work")
                Text("A check mark draws itself when the task you look at finishes or its pull request is merged. Never while motion is reduced.")
            }
        }
    }

    @ViewBuilder private var densities: some View {
        Text("Compact").tag(Appearance.Density.compact)
        Text("Comfortable").tag(Appearance.Density.comfortable)
        Text("Spacious").tag(Appearance.Density.spacious)
    }

    private func swatch(_ accent: Appearance.Accent) -> some View {
        let isChosen = Look.settings.accent == accent
        let name = accent == .neutral ? "Same as the Mac" : accent.rawValue.capitalized
        return Button { Look.settings.accent = accent } label: {
            Circle()
                .fill(accent.color(dark: false).map { Color(nsColor: NSColor(rgb: $0)) } ?? Color(nsColor: .controlAccentColor))
                .frame(width: 18, height: 18)
                .overlay { if isChosen { Image(systemName: "checkmark").font(.system(size: 9, weight: .bold)).foregroundStyle(.white) } }
        }
        .buttonStyle(.plain)
        .help(name)
        .accessibilityLabel(name)
        .accessibilityAddTraits(isChosen ? .isSelected : [])
    }

    private var text: some View {
        Section("Text") {
            LabeledContent("Zoom") {
                Button("Zoom Out", systemImage: "minus") { Look.settings.zoomOut() }.labelStyle(.iconOnly).disabled(!Look.settings.canZoomOut)
                Text(Look.settings.zoom, format: .percent).monospacedDigit().frame(minWidth: 44)
                Button("Zoom In", systemImage: "plus") { Look.settings.zoomIn() }.labelStyle(.iconOnly).disabled(!Look.settings.canZoomIn)
                Button("Reset") { Look.settings.zoom = 1 }.disabled(Look.settings.zoom == 1)
            }
            size("Interface", "Sidebar, lists and labels", looks.interface)
            size("Content", "What you and agents write", looks.content)
            size("Code", "Diffs, files and the terminal", looks.code)
            Picker(selection: looks.transcript) { densities } label: {
                Text("Chat")
                Text("Compact also shows how a turn went only while the pointer is over it.")
            }
            .pickerStyle(.segmented)
        }
    }

    private func size(_ title: String, _ detail: String, _ size: Binding<Appearance.Size>) -> some View {
        Picker(selection: size) {
            Text("Small").tag(Appearance.Size.small)
            Text("Medium").tag(Appearance.Size.medium)
            Text("Large").tag(Appearance.Size.large)
        } label: {
            Text(title)
            Text(detail)
        }
        .pickerStyle(.segmented)
    }

    private var window: some View {
        Section("Windows") {
            Toggle(isOn: looks.hasVibrancy) {
                Text("Vibrancy")
                Text("The desktop shows through the sidebar.")
            }
            if Look.settings.hasVibrancy {
                Picker("Material", selection: looks.material) {
                    Text("Sidebar").tag(Appearance.Material.sidebar)
                    Text("Window").tag(Appearance.Material.window)
                    Text("HUD").tag(Appearance.Material.hud)
                    Text("Menu").tag(Appearance.Material.menu)
                }
            }
            LabeledContent("Opacity") {
                Slider(value: looks.opacity, in: 0.6...1, step: 0.05) { Text("Opacity") }.labelsHidden().frame(width: 180)
                Text(Look.settings.opacity, format: .percent.precision(.fractionLength(0))).monospacedDigit().frame(minWidth: 44, alignment: .trailing)
            }
            Picker("Task windows", selection: looks.taskWindows) {
                Text("Same as the App").tag(Appearance.WindowScheme.inherit)
                Text("Light").tag(Appearance.WindowScheme.light)
                Text("Dark").tag(Appearance.WindowScheme.dark)
                Text("System").tag(Appearance.WindowScheme.system)
            }
        }
    }

    private var accessibility: some View {
        Section("Accessibility") {
            Picker("Motion", selection: looks.motion) {
                Text("System").tag(Appearance.Motion.system)
                Text("Reduce").tag(Appearance.Motion.reduce)
                Text("Allow").tag(Appearance.Motion.allow)
            }
            .pickerStyle(.segmented)
            Toggle(isOn: looks.highContrast) {
                Text("High contrast")
                Text("The Mac's own setting counts too.")
            }
        }
    }

    // MARK: - Themes

    private var themes: some View {
        let looks = Look.settings, all = Look.store.themes
        return Section {
            Picker("Colors", selection: Binding { looks.theme?.qualified ?? "" } set: { id in Look.settings.theme = all.first { $0.qualified == id } }) {
                Text("Standard").tag("")
                ForEach(all, id: \.qualified) { Text("\($0.label), \($0.plugin)").tag($0.qualified) }
                // Its plugin or daemon is away.
                if let theme = looks.theme, !all.contains(where: { $0.qualified == theme.qualified }) { Text(theme.label).tag(theme.qualified) }
            }
            if let gap = looks.theme?.gap { Text(gap).foregroundStyle(.secondary) }
            ForEach(looks.imported, id: \.theme.qualified) { ImportedRow(item: $0) }
            HStack {
                Button("Import…", action: pick)
                Button("Export…", action: export).disabled(looks.theme == nil).help("Save the theme in use as a file")
            }
            ForEach(results) { result in
                VStack(alignment: .leading, spacing: 2) {
                    Label(result.file, systemImage: result.problem == nil ? "checkmark.circle" : "xmark.circle").foregroundStyle(result.problem == nil ? .fine : .trouble)
                    if let why = result.problem ?? result.theme?.gap { Text(why).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true) }
                }
            }
        } header: {
            Text("Custom Themes")
        } footer: {
            Text("Theme files of sMind (.json) or of the Warp terminal (.yaml), one by one or a folder of them. Nothing in a file runs.").foregroundStyle(.secondary)
        }
    }

    private func pick() {
        let panel = NSOpenPanel()
        (panel.allowsMultipleSelection, panel.canChooseDirectories) = (true, true)
        panel.allowedContentTypes = [.json, .yaml]
        panel.prompt = "Import"
        guard panel.runModal() == .OK else { return }
        var files: [URL] = []
        for url in panel.urls {
            if url.hasDirectoryPath {
                let inside = (try? FileManager.default.contentsOfDirectory(at: url, includingPropertiesForKeys: nil)) ?? []
                let found = inside.filter { ["json", "yaml", "yml"].contains($0.pathExtension.lowercased()) }.sorted { $0.lastPathComponent < $1.lastPathComponent }
                if found.isEmpty { results = [ImportResult(file: url.lastPathComponent, problem: "The folder has no .json, .yaml or .yml files.")] }
                files += found
            } else { files.append(url) }
        }
        guard !files.isEmpty else { return }
        results = files.prefix(Theme.mostFiles).map { url in
            do {
                let size = try url.resourceValues(forKeys: [.fileSizeKey]).fileSize ?? 0
                // A big file is not even opened.
                guard size <= Theme.mostBytes else { return ImportResult(file: url.lastPathComponent, problem: "The file is larger than \(Theme.mostBytes / 1024) KB.") }
                return ImportResult(file: url.lastPathComponent, theme: try Theme.parse(Data(contentsOf: url), name: url.lastPathComponent))
            } catch { return ImportResult(file: url.lastPathComponent, problem: error.localizedDescription) }
        }
        Look.settings.add(results.compactMap(\.theme))
    }

    private func export() {
        guard let theme = Look.settings.theme else { return }
        let panel = NSSavePanel()
        panel.nameFieldStringValue = theme.fileName
        panel.allowedContentTypes = [.json]
        guard panel.runModal() == .OK, let url = panel.url else { return }
        do { try theme.file().write(to: url, options: .atomic) } catch { results = [ImportResult(file: url.lastPathComponent, problem: error.localizedDescription)] }
    }

    // MARK: - Sharing

    private var sharing: some View {
        Section {
            shared("Theme", "Light, dark or system", .theme)
            shared("Accent color", "", .accent)
            shared("Text sizes", "Interface, content and code. The zoom stays on this Mac.", .fonts)
            shared("Density", "Lists and chat", .density)
            shared("Accessibility", "Motion and contrast", .accessibility)
        } header: {
            Text("Sync Across Devices")
        } footer: {
            Text(Look.store.canSync == false ? "The daemon is too old for this." : "The daemon keeps what you turn on here, and your other devices follow it.").foregroundStyle(.secondary)
        }
        .disabled(Look.store.canSync != true)
    }

    private func shared(_ title: String, _ detail: String, _ group: Appearance.Group) -> some View {
        Toggle(isOn: Binding { Look.settings.synced.contains(group) } set: { isOn in
            if isOn { Look.settings.synced.insert(group) } else { Look.settings.synced.remove(group) }
        }) {
            Text(title)
            if !detail.isEmpty { Text(detail) }
        }
    }
}

private struct ImportedRow: View {
    let item: Appearance.Imported

    var body: some View {
        let theme = item.theme, isInUse = Look.settings.theme?.qualified == theme.qualified
        HStack {
            sample(theme, dark: false)
            sample(theme, dark: true)
            Text(theme.label).lineLimit(1)
            if isInUse { Text("In use").font(.ui(.caption)).foregroundStyle(.secondary) }
            Spacer()
            Button("Use") { Look.settings.theme = theme }.disabled(!item.isOn || isInUse)
            Toggle("Offer \(theme.label)", isOn: Binding { item.isOn } set: { Look.settings.setOn($0, theme.qualified) }).labelsHidden()
            Button("Remove \(theme.label)", systemImage: "trash") { Look.settings.remove(theme.qualified) }.labelStyle(.iconOnly).buttonStyle(.borderless).help("Remove from the list. The file stays.")
        }
        .help(theme.gap ?? theme.label)
    }

    @ViewBuilder private func sample(_ theme: Theme, dark: Bool) -> some View {
        if theme.has(dark: dark) {
            let color = { (token: String) in Color(nsColor: theme.color(token, dark: dark).map { NSColor($0) } ?? .clear) }
            VStack(alignment: .leading, spacing: 3) {
                Capsule().fill(color("foreground")).frame(width: 18, height: 3)
                HStack(spacing: 2) { ForEach(["primary", "ring", "card"], id: \.self) { Circle().fill(color($0)).frame(width: 5, height: 5) } }
            }
            .padding(4)
            .background(color("background"), in: .rect(cornerRadius: 4))
            .overlay { RoundedRectangle(cornerRadius: 4).strokeBorder(color("border")) }
            .accessibilityHidden(true)
        }
    }
}
