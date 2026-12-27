import SmindKit
import SwiftUI

struct ToolServersPage: View {
    private enum Sheet: Identifiable {
        case edit(ToolServerDraft), delete(ToolServer)
        var id: String {
            switch self {
            case .edit(let draft): "edit \(draft.id ?? 0)"
            case .delete(let server): "delete \(server.id)"
            }
        }
    }
    @State private var sheet: Sheet?
    @State private var doing = Doing()

    var body: some View {
        DaemonPage(topics: ["mcpServer.", "plugin."]) { try await ToolServers($0).list() } content: { servers, source in
            Form {
                Section {
                    ForEach(servers) { row($0, source) }
                    if servers.isEmpty { Text("None yet. A server gives agents more tools, such as a browser.").foregroundStyle(.secondary) }
                    ErrorText(doing.errors["switch"])
                } footer: {
                    Text("Agents get the servers that are on when their next run starts.").foregroundStyle(.secondary)
                }
            }
            .formStyle(.grouped)
            .toolbar { Button("New Server", systemImage: "plus") { sheet = .edit(ToolServerDraft()) }.help("New server") }
            .sheet(item: $sheet) { sheet in
                switch sheet {
                case .edit(let draft): ToolServerEditor(draft: draft, source: source)
                case .delete(let server): DeleteToolServerSheet(server: server, source: source)
                }
            }
        }
    }

    private func row(_ server: ToolServer, _ source: PageSource) -> some View {
        LabeledContent {
            Pill(text: server.transport)
            if let owner = server.owner { Pill(text: owner) }
            Toggle("\(server.name) is on", isOn: Binding { server.enabled } set: { isOn in
                Task { if await doing.run("switch", { try await ToolServers(source.client).turn(server.id, on: isOn) }) { source.reload() } }
            })
            .labelsHidden().toggleStyle(.switch).controlSize(.small)
            .disabled(server.isOwned || doing.isBusy)
            .help(server.isOwned ? "It belongs to a plugin. Turn the plugin off instead." : "")
            if !server.isOwned {
                Menu("Actions for \(server.name)", systemImage: "ellipsis") {
                    Button("Edit…") { sheet = .edit(ToolServerDraft(server)) }
                    Divider()
                    Button("Delete…", role: .destructive) { sheet = .delete(server) }
                }
                .labelStyle(.iconOnly).menuStyle(.button).buttonStyle(.borderless).menuIndicator(.hidden).fixedSize()
            }
        } label: {
            Text(server.name)
            Text(server.summary).lineLimit(2).truncationMode(.middle)
        }
    }
}

struct DeleteToolServerSheet: View {
    let server: ToolServer
    let source: PageSource

    var body: some View {
        ActionSheet(title: "Delete \(server.name)?", action: "Delete", isDestructive: true) {
            try await ToolServers(source.client).delete(server.id)
            source.reload()
            return true
        } content: {
            Text("The values stored with it are gone too.")
        }
    }
}

struct ToolServerEditor: View {
    @State var draft: ToolServerDraft
    let source: PageSource

    var body: some View {
        ActionSheet(title: draft.id == nil ? "New tool server" : "Edit \(draft.name)", action: "Save", isEnabled: draft.problem == nil, width: 560) {
            try await ToolServers(source.client).save(draft)
            source.reload()
            return true
        } content: {
            Form {
                Section {
                    TextField("Name", text: $draft.name, prompt: Text("playwright"))
                    Picker("Kind", selection: $draft.transport) {
                        Text("A program (stdio)").tag("stdio")
                        Text("An address (http)").tag("http")
                        Text("An address (sse)").tag("sse")
                    }
                    if draft.isProgram {
                        TextField(text: $draft.command, prompt: Text("npx")) {
                            Text("Command")
                            Text("Looked up where the daemon runs.")
                        }
                        TextField("Arguments, one on each line", text: $draft.arguments, axis: .vertical).lineLimit(2...8).font(.code(.callout))
                    } else {
                        TextField("Address", text: $draft.url, prompt: Text("https://example.com/mcp"))
                    }
                }
                if draft.isProgram { entries("Variables", $draft.variables) } else { entries("Headers", $draft.headers) }
                if draft.id == nil, draft.isProgram {
                    LabeledContent {
                        Button("Fill In") { draft.fillPlaywright() }
                    } label: {
                        Text("A browser without a window")
                        Text("Playwright. The first run may download a browser.")
                    }
                }
            }
            .formStyle(.grouped)
            .frame(width: 520, height: 380)
            if let problem = draft.problem, !draft.name.isEmpty { Text(problem).foregroundStyle(.caution) }
        }
    }

    private func entries(_ title: String, _ list: Binding<[ToolServerDraft.Entry]>) -> some View {
        Section(title) {
            ForEach(list) { $entry in
                HStack {
                    TextField("Name", text: $entry.name, prompt: Text("Name")).labelsHidden()
                    SecureField("Value of \(entry.name)", text: $entry.value, prompt: Text(entry.isKept ? "Stored, type to replace" : "Value")).labelsHidden()
                    Button("Remove \(entry.name)", systemImage: "minus.circle") { list.wrappedValue.removeAll { $0.id == entry.id } }
                        .labelStyle(.iconOnly).buttonStyle(.borderless)
                }
            }
            Button("Add") { list.wrappedValue.append(.init()) }
        }
    }
}
