import SmindKit
import SwiftUI

struct FleetPage: View {
    private struct Read { var hosts: [FleetHost]?; var saved: ConfigSwitch? }

    var body: some View {
        DaemonPage(topics: ["fleet.", "config."]) { client in
            Read(hosts: try await Fleet(client).hosts(), saved: try? await ConfigSwitch.read(client, .fleet))
        } content: { read, source in
            FleetList(hosts: read.hosts, isSaved: read.saved?.isOn, source: source)
        }
    }
}

struct FleetList: View {
    enum Sheet: Identifiable {
        case invite, add, approve(FleetHost), access(FleetHost), labels(FleetHost), letIn(FleetHost), revoke(FleetHost), remove(FleetHost)
        var id: String {
            switch self {
            case .invite: "invite"
            case .add: "add"
            case .approve(let host): "approve \(host.id)"
            case .access(let host): "access \(host.id)"
            case .labels(let host): "labels \(host.id)"
            case .letIn(let host): "let in \(host.id)"
            case .revoke(let host): "revoke \(host.id)"
            case .remove(let host): "remove \(host.id)"
            }
        }
    }

    @Environment(AppModel.self) private var app
    /// Nil while the daemon runs without fleet.
    let hosts: [FleetHost]?
    /// What the daemon's settings say. It counts from the next start on.
    let isSaved: Bool?
    let source: PageSource
    @State private var sheet: Sheet?
    @State private var doing = Doing()

    var body: some View {
        Form {
            Section {
                ConfigToggle(key: .fleet, title: "Pair with other computers", help: "Tasks can then run on their daemons, as far as each computer allows.")
                if let isSaved, isSaved != (hosts != nil) {
                    LabeledContent(isSaved ? "This starts when the daemon was restarted." : "This goes on until the daemon was restarted.") {
                        Button("Daemon Settings") { app.hub.show(.daemon) }
                    }
                }
            }
            if let hosts {
                ForEach(hosts) { section($0) }
                if hosts.isEmpty { Section { Text("No computer yet. Make an invite here, and use it on the other computer.").foregroundStyle(.secondary) } }
            }
        }
        .formStyle(.grouped)
        .toolbar {
            Menu("Add", systemImage: "plus") {
                Button("Invite a Computer…") { sheet = .invite }
                Button("Use an Invite…") { sheet = .add }
            }
            .disabled(hosts == nil)
            .help("Pair with a computer")
        }
        .sheet(item: $sheet) { FleetSheet(sheet: $0, source: source) }
    }

    @ViewBuilder private func section(_ host: FleetHost) -> some View {
        Section {
            LabeledContent {
                Pill(text: host.linkTitle, tone: host.pendingApproval ? .warning : host.isPending ? .calm : host.link == "active" ? .good : ["refused", "revoked"].contains(host.link) ? .bad : .warning)
                Menu("Actions for \(host.alias)", systemImage: "ellipsis") {
                    if host.isApproved, host.inbound.enabled { Button("What It May Do Here…") { sheet = .access(host) } }
                    if host.isApproved {
                        Button("Labels…") { sheet = .labels(host) }
                        Divider()
                        Button("Revoke…", role: .destructive) { sheet = .revoke(host) }
                    }
                    Button("Remove…", role: .destructive) { sheet = .remove(host) }
                }
                .labelStyle(.iconOnly).menuStyle(.button).buttonStyle(.borderless).menuIndicator(.hidden).fixedSize()
            } label: {
                Text(host.alias).font(.ui(.headline))
                if let label = host.label, !label.isEmpty { Text(label) }
            }
            if let trouble = host.linkTrouble { Label(trouble, systemImage: "exclamationmark.triangle").foregroundStyle(.trouble).textSelection(.enabled) }
            if host.pendingApproval { LabeledContent("Compare the code on both computers, then say yes or no.") { Button("Compare…") { sheet = .approve(host) } } } else if host.isPending, let code = host.code {
                LabeledContent {
                    Text(code).font(.code(.title3)).textSelection(.enabled)
                } label: {
                    Text("Say yes on \(host.alias)")
                    Text("It has to show this code.")
                }
            }
            LabeledContent("From here to \(host.alias)", value: host.outboundEnabled ? "On" : "Off")
            if host.isApproved {
                Toggle(isOn: Binding { host.inbound.enabled } set: { isOn in
                    if isOn { sheet = .letIn(host) } else { Task { if await doing.run(host.id, { try await Fleet(source.client).act(.shutOut, on: host.id) }) { source.reload() } } }
                }) {
                    Text("\(host.alias) may use this computer")
                    if host.inbound.enabled { Text(host.inbound.grant.summary) }
                }
                .disabled(doing.isBusy)
                ErrorText(doing.errors[host.id])
                if let labels = host.labels, !labels.isEmpty { LabeledContent("Labels", value: labels.sorted { $0.key < $1.key }.map { "\($0.key): \($0.value)" }.joined(separator: ", ")) }
            }
            if !host.isPending { FleetEvents(host: host, client: source.client) }
        }
    }
}

private struct FleetEvents: View {
    let host: FleetHost
    let client: RPCClient
    @State private var isOpen = false
    @State private var events: [FleetEvent]?
    @State private var doing = Doing()

    var body: some View {
        DisclosureGroup("Activity", isExpanded: $isOpen) {
            ForEach(events ?? []) { event in
                LabeledContent {
                    Pill(text: event.result, tone: event.decision == "ok" ? .good : event.decision == "refused" ? .warning : .bad)
                    Text(event.time, format: .relative(presentation: .named)).foregroundStyle(.secondary)
                } label: {
                    Text("\(event.isIncoming ? "From" : "To") \(host.alias): \(event.method)")
                }
            }
            if events?.isEmpty == true { Text("Nothing yet.").foregroundStyle(.secondary) }
            ErrorText(doing.errors["read"])
            Button("Refresh") { read() }.disabled(doing.isBusy)
        }
        .onChange(of: isOpen) { if isOpen { read() } }
    }

    private func read() { Task { if let now = await doing.read("read", { try await Fleet(client).events(of: host.id) }) { events = now } } }
}

struct FleetSheet: View {
    let sheet: FleetList.Sheet
    let source: PageSource

    var body: some View {
        switch sheet {
        case .invite: FleetInviteSheet(source: source)
        case .add: FleetAddSheet(source: source)
        case .approve(let host): FleetAccessSheet(host: host, isApproval: true, source: source)
        case .access(let host): FleetAccessSheet(host: host, isApproval: false, source: source)
        case .labels(let host): FleetLabelSheet(host: host, source: source)
        case .letIn(let host):
            sure("Let \(host.alias) use this computer?", "Let It In", "It may read only: it sees your projects, tasks and the state of runs. It can make, send or stop nothing until you allow more.", .letIn, host, isDestructive: false)
        case .revoke(let host): sure("Revoke \(host.alias)?", "Revoke", "Its connection ends now, and it cannot use this computer any more. You can pair it again later.", .revoke, host)
        case .remove(let host): sure("Remove \(host.alias)?", "Remove", "This computer forgets the pairing. The other one keeps its own record until you remove it there too.", .remove, host)
        }
    }

    private func sure(_ title: String, _ button: String, _ text: String, _ action: Fleet.Action, _ host: FleetHost, isDestructive: Bool = true) -> some View {
        ActionSheet(title: title, action: button, isDestructive: isDestructive) {
            try await Fleet(source.client).act(action, on: host.id)
            source.reload()
            return true
        } content: { Text(text).fixedSize(horizontal: false, vertical: true) }
    }
}

private struct FleetInviteSheet: View {
    let source: PageSource
    @State private var invite: Fleet.Invite?

    var body: some View {
        ActionSheet(title: "Invite a computer", action: invite == nil ? "Make an Invite" : "Make a New One", mustStay: true) {
            invite = try await Fleet(source.client).invite()
            source.reload()
            return false
        } content: {
            Text("Use the invite on the other computer within 10 minutes: here in its app, or with smind host add. The invite holds no password, so the other computer also asks for this daemon's.").fixedSize(horizontal: false, vertical: true)
            if let invite {
                HStack {
                    Text(invite.invite).font(.code(.callout)).lineLimit(2).truncationMode(.middle).textSelection(.enabled)
                    Button("Copy") { NSPasteboard.general.copy(invite.invite) }
                }
                Text("Good until \(invite.expiresAt.formatted(date: .omitted, time: .shortened)).").foregroundStyle(.secondary)
            }
        }
    }
}

private struct FleetAddSheet: View {
    let source: PageSource
    @State private var invite = ""
    @State private var alias = ""
    @State private var password = ""
    @State private var allowsCleartext = false
    @State private var added: FleetHost?

    var body: some View {
        let problem = Fleet.problem(alias: alias)
        ActionSheet(title: added.map { "Say yes on \($0.alias)" } ?? "Use an invite", action: "Add", isEnabled: !invite.allSatisfy(\.isWhitespace) && problem == nil, isFinished: added != nil, mustStay: true) {
            added = try await Fleet(source.client).add(invite, alias: alias, password: password, allowsCleartext: allowsCleartext)
            source.reload()
            return added == nil
        } content: {
            if let added {
                Text(added.code ?? "The code is not there yet. The list shows it.").font(added.code == nil ? .ui(.body) : .code(.largeTitle)).textSelection(.enabled)
                Text("The other computer shows a code too. Someone has to compare the two and say yes there. Until then nothing is trusted.").fixedSize(horizontal: false, vertical: true)
            } else {
                TextField("Invite", text: $invite, prompt: Text("smind-host://…"), axis: .vertical).lineLimit(2...4)
                TextField("Name, if you like", text: $alias)
                if let problem { Text(problem).foregroundStyle(.caution) }
                SecureField("Password of the other daemon", text: $password)
                Toggle(isOn: $allowsCleartext) {
                    Text("Allow a link without encryption")
                    Text("Others on that network can then read prompts and results.")
                }
            }
        }
    }
}

/// What a computer may do here, for a new pairing after the codes were compared.
struct FleetAccessSheet: View {
    @Environment(AppModel.self) private var app
    @Environment(\.dismiss) private var dismiss
    let host: FleetHost
    let isApproval: Bool
    let source: PageSource
    @State private var code = ""
    @State private var grant: FleetHost.Grant
    @State private var roots: String
    @State private var costValid = true
    @State private var doing = Doing()

    init(host: FleetHost, isApproval: Bool, source: PageSource) {
        (self.host, self.isApproval, self.source) = (host, isApproval, source)
        _grant = State(initialValue: host.inbound.grant)
        _roots = State(initialValue: (host.inbound.grant.projectRoots ?? []).joined(separator: "\n"))
    }

    var body: some View {
        ActionSheet(title: isApproval ? "Let \(host.alias) in?" : "What \(host.alias) may do here", action: isApproval ? "Let It In" : "Save",
                    isEnabled: grant.problem == nil && costValid && (!isApproval || host.isCode(code)) && !doing.isBusy) {
            if isApproval { try await Fleet(source.client).approve(host, code: code, grant: grant) } else { try await Fleet(source.client).setGrant(grant, for: host.id) }
            source.reload()
            return true
        } content: {
            if isApproval {
                if let shown = host.code {
                    Text(shown).font(.code(.largeTitle))
                    Text("Go on only if you started this and \(host.alias) shows the same code.").fixedSize(horizontal: false, vertical: true)
                    TextField("Type the code", text: $code)
                } else { Text("There is no code. Say no and pair again.") }
                HStack {
                    Button("Say No") { Task { if await doing.run("reject", { try await Fleet(source.client).act(.reject, on: host.id) }) { source.reload(); dismiss() } } }.disabled(doing.isBusy)
                    ErrorText(doing.errors["reject"])
                }
            }
            Form {
                Section("It May") {
                    LabeledContent("Read projects, tasks and the state of runs", value: "Always")
                    ForEach(FleetHost.Grant.Op.allCases, id: \.self) { op in Toggle(op.title, isOn: Binding { grant.allows(op) } set: { grant.set(op, $0); if op == .project, $0 { grant.projectRoots = FleetHost.Grant.roots(roots) } }) }
                    if grant.allows(.project) {
                        LongField(title: "Folders for new projects", help: "Whole paths on this daemon's computer, one per line. It can make a new folder in one of them, and then work in it.", text: $roots, height: 50)
                            .onChange(of: roots) { grant.projectRoots = FleetHost.Grant.roots(roots) }
                    }
                }
                Section("It May Work In") {
                    ForEach(app.sidebar.sections) { section in Toggle(section.workspace.title, isOn: Binding { grant.mayWrite(in: section.id) } set: { grant.set(project: section.id, $0) }) }
                    if app.sidebar.sections.isEmpty { Text("There is no project yet.").foregroundStyle(.secondary) }
                }
                Section("Limits") {
                    TextField("Agents at once", value: $grant.maxLiveAgents, format: .number.grouping(.never))
                    TextField("Minutes per run", value: Binding { grant.maxWallSeconds / 60 } set: { grant.maxWallSeconds = $0 * 60 }, format: .number.grouping(.never))
                    MoneyField(
                        "Dollars in 24 hours",
                        amount: Binding { grant.maxCostUsd } set: { grant.maxCostUsd = $0 ?? 0 },
                        prompt: "0",
                        allowingZero: true,
                        allowsEmpty: false,
                        zeroNote: "blocks paid runs",
                        isValid: $costValid
                    )
                }
            }
            .formStyle(.grouped)
            .frame(height: isApproval ? 270 : 360)
            if let problem = grant.problem { Text(problem).foregroundStyle(.caution).fixedSize(horizontal: false, vertical: true) }
        }
    }
}

private struct FleetLabelSheet: View {
    let host: FleetHost
    let source: PageSource
    @State private var labels: FleetLabels

    init(host: FleetHost, source: PageSource) {
        (self.host, self.source) = (host, source)
        _labels = State(initialValue: FleetLabels(host.labels))
    }

    var body: some View {
        ActionSheet(title: "Labels of \(host.alias)", action: "Save", isEnabled: labels.isChanged && labels.problem == nil) {
            try await Fleet(source.client).setLabels(labels, for: host.id)
            source.reload()
            return true
        } content: {
            Text("Words to choose this computer by, such as os and windows. They stay on this daemon.").fixedSize(horizontal: false, vertical: true)
            ForEach($labels.rows) { $row in
                HStack {
                    TextField("Name", text: $row.key)
                    TextField("Value", text: $row.value)
                    Button("Remove \(row.key)", systemImage: "minus.circle") { labels.rows.removeAll { $0.id == row.id } }.labelStyle(.iconOnly).buttonStyle(.borderless)
                }
            }
            Button("Add a Label") { labels.rows.append(.init()) }.disabled(labels.rows.count >= FleetLabels.most)
            if let problem = labels.problem { Text(problem).foregroundStyle(.caution) }
        }
    }
}
