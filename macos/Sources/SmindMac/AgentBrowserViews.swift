import SmindKit
import SwiftUI

struct AgentBrowserPage: View {
    var body: some View {
        ProjectPage(topics: ["workspace.", "provider."]) { try await AgentBrowser.read($0, project: $1) } content: { AgentBrowserForm(browser: $0, project: $1, source: $2) }
    }
}

struct AgentBrowserForm: View {
    let browser: AgentBrowser
    let project: Int64
    let source: PageSource
    @State private var doing = Doing()
    @State private var host = ""
    @State private var isClearing = false

    private func act(_ name: String, _ work: @escaping @MainActor () async throws -> Void) {
        Task { if await doing.run(name, work) { source.reload() } }
    }
    private func change(_ name: String, _ change: AgentBrowser.Change) { act(name) { try await AgentBrowser.change(source.client, project: project, change) } }

    var body: some View {
        Form {
            Section {
                if browser.killSwitch { problem("The daemon's configuration turns the browser off everywhere (browser.disabled). The switch does nothing until that changes.") }
                if !browser.available { problem("This daemon keeps the setting but gives agents no browser yet.") }
                if !browser.chromeInstalled { problem("There is no browser on the daemon's computer, and sMind downloads none. \(browser.installStep ?? "")") }
                Toggle(isOn: Binding { browser.enabled } set: { change("switch", .enabled($0)) }) {
                    Text("Agents may use a browser here")
                    Text("They open and read pages on the daemon's computer. Each use asks you, unless you allowed it for that turn.")
                }
                .disabled(browser.killSwitch || doing.isBusy)
                ErrorText(doing.errors["switch"])
                if browser.sessionLive {
                    LabeledContent {
                        Button("Stop") { act("stop") { try await AgentBrowser.stop(source.client, project: project) } }.disabled(doing.isBusy).help("Interrupts the agent")
                    } label: {
                        Text("An agent uses it now")
                        if let page = browser.currentURL, !page.isEmpty { Text(page).lineLimit(1).truncationMode(.middle) }
                    }
                    ErrorText(doing.errors["stop"])
                }
            } footer: {
                Text("The requests guard against the model, not against an agent that attacks the daemon from a shell. Let no agent run commands that you do not trust.").foregroundStyle(.secondary)
            }
            Section {
                ForEach(browser.hosts, id: \.self) { name in
                    HStack {
                        Text(name).font(.code(.callout)).textSelection(.enabled)
                        Spacer()
                        Button("Remove \(name)", systemImage: "minus.circle") { change("hosts", .remove(name)) }.labelStyle(.iconOnly).buttonStyle(.borderless)
                    }
                }
                if browser.hosts.isEmpty { Text("Only localhost.").foregroundStyle(.secondary) }
                HStack {
                    TextField("Host", text: $host, prompt: Text("docs.example.com or 192.0.2.10")).labelsHidden().onSubmit(add)
                    Button("Add", action: add).disabled(host.allSatisfy(\.isWhitespace) || browser.hosts.count >= AgentBrowser.mostHosts)
                }
                ErrorText(doing.errors["hosts"])
            } header: {
                Text("Sites They May Reach")
            } footer: {
                Text("\(browser.note.map { $0 + " " } ?? "")Any change ends the session that runs. \(browser.hosts.count) of \(AgentBrowser.mostHosts).").foregroundStyle(.secondary)
            }
            .disabled(doing.busy.contains("hosts"))
            Section {
                Toggle(isOn: Binding { browser.keepsLogins } set: { change("profile", .keepsLogins($0)) }) {
                    Text("Keep cookies and logins")
                    Text(browser.keepsLogins ? "Later agents here can use what you are signed in to." : "Every session starts empty.")
                }
                LabeledContent("Cookies, logins and cache") { Button("Clear…") { isClearing = true } }
                ErrorText(doing.errors["profile"] ?? doing.errors["clear"])
            }
            .disabled(doing.isBusy)
            ForEach([("yes", "Agents That Get It"), ("conditional", "May Get It"), ("no", "Agents Without It")], id: \.0) { reach, title in
                let agents = (browser.providers ?? []).filter { $0.reach == reach }
                if !agents.isEmpty {
                    Section(title) {
                        ForEach(agents) { agent in
                            LabeledContent {
                                if reach != "no" { Text(agent.images == "yes" ? "With pictures" : "Text only").foregroundStyle(.secondary) }
                            } label: {
                                Text(agent.label)
                                if let why = agent.why, !why.isEmpty { Text(why) }
                            }
                        }
                    }
                }
            }
        }
        .formStyle(.grouped)
        .confirmationDialog("Clear what the browser of this project keeps?", isPresented: $isClearing) {
            Button("Clear", role: .destructive) { act("clear") { try await AgentBrowser.clear(source.client, project: project) } }
        } message: {
            Text("Its cookies, logins and cache are deleted, and a session that runs ends now. The switch and the sites stay.")
        }
        // The daemon does not say when a session starts or ends.
        .task {
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(5))
                if !Task.isCancelled { source.reload() }
            }
        }
    }

    private func problem(_ text: String) -> some View {
        Label(text, systemImage: "exclamationmark.triangle").foregroundStyle(.caution).textSelection(.enabled)
    }

    private func add() {
        let name = host.trimmingCharacters(in: .whitespaces)
        guard !name.isEmpty, browser.hosts.count < AgentBrowser.mostHosts else { return }
        Task {
            if await doing.run("hosts", { try await AgentBrowser.change(source.client, project: project, .allow(name)) }) {
                if host.trimmingCharacters(in: .whitespaces) == name { host = "" }
                source.reload()
            }
        }
    }
}

/// Says that an agent drives a browser, with the way to stop it. The main window also tells of other projects.
struct BrowserIndicator: View {
    @Environment(AppModel.self) private var app
    let task: TaskItem
    @State private var found: (project: Int64, browser: AgentBrowser)?
    @State private var doing = Doing()

    /// The space between the parts of the message field, which nothing should not take.
    private static let gap: CGFloat = 8

    private struct Watch: Equatable { var projects: [Int64]; var connection: Int }

    var body: some View {
        let busy = app.sidebar.busyWorkspaces
        // The open task's own first.
        let projects = (busy.contains(task.workspaceID) ? [task.workspaceID] : []) + (app.isMain ? busy.subtracting([task.workspaceID]).sorted() : [])
        // Not a group: with nothing in it there would be no view to ask, and so never an answer.
        VStack(spacing: 0) {
            if let (project, live) = found, projects.contains(project) {
                HStack(spacing: 8) {
                    Image(systemName: "globe").accessibilityHidden(true).foregroundStyle(.caution)
                    Text(live.taskId == task.id || live.taskId == nil && project == task.workspaceID ? "An agent uses the browser" : "An agent of “\(live.taskId.flatMap { app.sidebar.task($0)?.title } ?? app.sidebar.workspace(project)?.title ?? "another project")” uses the browser")
                    if let page = live.currentURL, !page.isEmpty { Text(page).foregroundStyle(.secondary).lineLimit(1).truncationMode(.middle).help(page) }
                    Spacer(minLength: 0)
                    ErrorText(doing.errors["stop"])
                    Button("Stop") {
                        Task {
                            guard let client = app.hub.changes.client else { return }
                            if await doing.run("stop", { try await AgentBrowser.stop(client, project: project) }), found?.project == project { found = nil }
                        }
                    }
                    .disabled(doing.isBusy)
                    .help("Ends the browser session. The agent is told.")
                }
                .font(.ui(.callout))
                .controlSize(.small)
                .accessibilityElement(children: .contain)
            }
        }
        .padding(.top, found.map { projects.contains($0.project) } == true ? 0 : -Self.gap)
        // Asked for only while something runs in the project: the daemon has no event for it.
        .task(id: Watch(projects: projects, connection: app.hub.changes.count([]))) {
            found = nil
            // Off, it cannot come on by itself. It is looked at again with the next turn.
            var left = projects
            while !Task.isCancelled, !left.isEmpty, let client = app.hub.changes.client {
                var live: (Int64, AgentBrowser)?
                for project in left {
                    let read = try? await AgentBrowser.read(client, project: project)
                    guard !Task.isCancelled else { return }
                    if let read, !read.enabled || !read.isInEffect { left.removeAll { $0 == project } } else if let read, read.sessionLive, live == nil { live = (project, read) }
                }
                found = live
                try? await Task.sleep(for: .seconds(3))
            }
        }
    }
}
