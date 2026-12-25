import SmindKit
import SwiftUI

extension AppModel.Page {
    var title: String {
        switch self {
        case .home: "Home"
        case .inbox: "Inbox"
        case .goals: "Goals"
        case .automations: "Automations"
        }
    }

    var symbol: String {
        switch self {
        case .home: "house"
        case .inbox: "tray"
        case .goals: "target"
        case .automations: "clock.arrow.2.circlepath"
        }
    }
}

/// How much of the developer side the app shows, as in the desktop app.
enum InterfaceMode: String, CaseIterable {
    case coding, office
    static let key = "interfaceMode"
}

/// Shown while no task is open: describe one, and it starts.
struct HomeView: View {
    @Environment(AppModel.self) private var app
    @AppStorage("homeProject") private var storedProject = 0
    @AppStorage("getStartedDismissed") private var isDismissed = false
    @AppStorage(InterfaceMode.key) private var mode = InterfaceMode.coding
    @State private var greeting = ""

    private var project: Workspace? {
        let all = app.sidebar.sections
        return (all.first { $0.id == Int64(storedProject) } ?? all.first)?.workspace
    }

    var body: some View {
        let chat = app.chat, options = chat.options, health = app.hub.agents
        let readiness = health.readiness(of: options.providers)
        let isConnected = app.connection.phase == .connected
        ScrollView {
            VStack(spacing: 20) {
                Image(systemName: "macwindow.and.cursorarrow").font(.system(size: 44, weight: .thin)).foregroundStyle(.tertiary).accessibilityHidden(true)
                Text(greeting).font(.ui(.title2).weight(.semibold)).multilineTextAlignment(.center)
                VStack(alignment: .leading, spacing: 12) {
                    if app.sidebar.hasLoaded, app.sidebar.sections.isEmpty {
                        firstSteps(readiness)
                    } else {
                        if isConnected, !isDismissed, readiness != .ready, !options.providers.isEmpty { getStarted }
                        if let error = chat.error {
                            HStack(alignment: .firstTextBaseline) {
                                ErrorText(error)
                                Spacer()
                                Button("Dismiss") { chat.dismissError() }.buttonStyle(.link)
                            }
                        }
                        composer(isReady: readiness != .none, isConnected)
                        if mode == .office { suggestions }
                    }
                }
                .frame(maxWidth: 680)
            }
            .padding(32)
            .frame(maxWidth: .infinity)
            .containerRelativeFrame(.vertical, alignment: .center) { length, _ in length }
        }
        .onAppear { greeting = Greeting.pick(mode) }
        .onChange(of: mode) { greeting = Greeting.pick(mode) }
        // Again after another daemon: its projects are others, whatever their ids.
        .onChange(of: [project?.id, chat.homeWorkspace, chat.taskID], initial: true) {
            if chat.taskID == nil, chat.homeWorkspace != project?.id { chat.compose(in: project?.id) }
        }
        .onChange(of: "\(isConnected) \(options.providers.map(\.id))", initial: true) { if isConnected { health.ensure(options) } }
        .onChange(of: health.checks, initial: true) { options.updateHealth(health.checks) }
    }

    // MARK: - Composer

    private var projectMenu: some View {
        Menu {
            Picker("Project", selection: Binding(get: { project?.id ?? 0 }, set: { storedProject = Int($0) })) {
                ForEach(app.sidebar.sections) { section in
                    Text(section.workspace.title).tag(section.id)
                }
            }
            .pickerStyle(.inline)
            .labelsHidden()
            Divider()
            Button("Add Project…") { app.sheet = .addProject }
        } label: {
            Label(project?.title ?? "No project", systemImage: "folder")
        }
        .menuStyle(.button)
        .buttonStyle(.borderless)
        .fixedSize()
        .help(project?.path ?? "")
    }

    private func composer(isReady: Bool, _ isConnected: Bool) -> some View {
        let chat = app.chat
        return VStack(alignment: .leading, spacing: 8) {
            projectMenu.disabled(chat.isSending)
            VStack(alignment: .leading, spacing: 10) {
                AttachmentTray(chat: chat)
                PromptField(
                    controller: app.promptField, chat: chat, key: .home, text: chat.draft(.home),
                    placeholder: !isConnected ? "Not connected" : isReady ? "Describe a task for the agent" : "Sign in to an agent to start a task", submit: start
                )
                .frame(minHeight: 54, alignment: .top)
                HStack(spacing: 8) {
                    if chat.attachmentLimits != nil { AttachButton(chat: chat) }
                    RunOptionsBar(chat: chat)
                    Spacer(minLength: 0)
                    if chat.isSending { ProgressView().controlSize(.small) }
                    Button(action: start) { Image(systemName: "arrow.up.circle.fill").imageScale(.large).accessibilityLabel("Start the task") }
                        .buttonStyle(.plain)
                        .foregroundStyle(canStart ? AnyShapeStyle(.tint) : AnyShapeStyle(.tertiary))
                        .disabled(!canStart)
                        .help("Start the task")
                        .accessibilityLabel("Start Task")
                }
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 9)
            .background(.background.secondary, in: .rect(cornerRadius: 12))
            .overlay { RoundedRectangle(cornerRadius: 12).strokeBorder(.separator) }
        }
    }

    private var canStart: Bool {
        let chat = app.chat
        return !chat.draft(.home).trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && !chat.isSending && chat.homeWorkspace != nil
            && app.connection.phase == .connected && chat.options.config != nil && app.hub.agents.readiness(of: chat.options.providers) != .none
    }

    private func start() {
        guard canStart else { return }
        Task {
            guard let task = await app.chat.startFromHome({ try await app.sidebar.create($0) }) else { return }
            // Someone who went elsewhere meanwhile stays there. The message goes out when they open the task.
            if app.selectedTaskID == nil { app.select(task.id) }
        }
    }

    private var suggestions: some View {
        VStack(alignment: .leading, spacing: 6) {
            ForEach(Greeting.suggestions, id: \.self) { text in
                // It fills the field and never sends.
                Button(text) {
                    app.chat.setDraft(text, for: .home)
                    app.promptField.focus()
                }
            }
        }
        .controlSize(.small)
    }

    // MARK: - Getting started

    private var getStarted: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                Text("Get started").font(.ui(.headline))
                Spacer()
                Button("Dismiss") { isDismissed = true }.buttonStyle(.link)
            }
            step("Sign in to an agent", app.hub.agents.summary(of: app.chat.options.providers), isDone: false) {
                Button("Show Agents…") { app.sheet = .agents }
            }
            step("Add a project", project?.title ?? "", isDone: true) {}
        }
        .cardShape()
    }

    private func step(_ title: String, _ status: String, isDone: Bool, @ViewBuilder _ action: () -> some View) -> some View {
        HStack(alignment: .firstTextBaseline) {
            Image(systemName: isDone ? "checkmark.circle.fill" : "circle").foregroundStyle(isDone ? AnyShapeStyle(.fine) : AnyShapeStyle(.secondary))
                .accessibilityLabel(isDone ? "Done" : "To do")
            VStack(alignment: .leading, spacing: 2) {
                Text(title)
                Text(status).font(.ui(.callout)).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            }
            Spacer()
            action()
        }
    }

    /// Without a project the composer cannot work, so what unblocks it is the page.
    private func firstSteps(_ readiness: AgentHealth.Readiness) -> some View {
        let providers = app.chat.options.providers, ready = app.hub.agents.ready(of: providers)
        return VStack(spacing: 12) {
            VStack(alignment: .leading, spacing: 8) {
                Label("Add a project", systemImage: "folder").font(.ui(.headline))
                Text("Choose a folder with your code. Each task works in its own copy of it.").foregroundStyle(.secondary)
                Button("Add Project…") { app.sheet = .addProject }.keyboardShortcut(.defaultAction)
            }
            .cardShape()
            VStack(alignment: .leading, spacing: 8) {
                Label("Agents", systemImage: "cpu").font(.ui(.headline))
                Text(readiness == .ready ? "Ready: " + ready.map(\.label).joined(separator: ", ") : app.hub.agents.summary(of: providers))
                    .foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
                Button("Show Agents…") { app.sheet = .agents }
            }
            .cardShape()
        }
    }
}

extension View {
    func cardShape() -> some View {
        frame(maxWidth: .infinity, alignment: .leading).padding(14).background(.background.secondary, in: .rect(cornerRadius: 10))
            .overlay { RoundedRectangle(cornerRadius: 10).strokeBorder(.separator) }
    }
}

struct AgentsSheet: View {
    @Environment(AppModel.self) private var app
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("Your agents").font(.ui(.headline))
            AgentChecklist()
            HStack {
                Spacer()
                Button("Done") { dismiss() }.keyboardShortcut(.defaultAction)
            }
        }
        .padding(20)
        .frame(width: 500)
        // Someone may have signed in meanwhile.
        .onDisappear {
            app.hub.agents.reset()
            app.hub.agents.ensure(app.chat.options)
        }
    }
}

/// The desktop app's words.
enum Greeting {
    static let suggestions = [
        "Summarize the main points of a document", "Draft a short report from my notes",
        "Turn these bullet points into a polished email", "Review a document and list what to fix",
    ]

    static func pick(_ mode: InterfaceMode, hour: Int = Calendar.current.component(.hour, from: .now)) -> String {
        let part = hour < 5 ? 0 : hour < 12 ? 1 : hour < 18 ? 2 : 3
        return (mode == .office ? office : coding)[part].randomElement() ?? ""
    }

    private static let coding = [
        ["It’s late. What’s worth doing tonight?", "Burning the midnight oil? Take care of yourself", "Quiet hours. Keep it gentle and get some rest"],
        ["Good morning. What are we building today?", "Fresh start. What’s first on your list?", "Morning. What would you like to work on?"],
        ["Good afternoon. What shall we pick up next?", "Afternoon. What’s on your mind?", "Welcome back. What are we working on?"],
        ["Good evening. What’s left to wrap up?", "Evening. What would you like to tackle?", "Winding down. What’s worth finishing tonight?"],
    ]
    private static let office = [
        ["Working late. What needs writing tonight?", "Quiet hours. What would you like to get done?", "Still at it? Let’s finish one thing and call it a night"],
        ["Good morning. What are we writing today?", "Fresh start. Which task comes first?", "Morning. What should we get done today?"],
        ["Good afternoon. Which document shall we pick up?", "Afternoon. What needs a closer look?", "Welcome back. What are we finishing today?"],
        ["Good evening. What is still open on your desk?", "Evening. Which task can we close out?", "Winding down. Which document needs a last pass?"],
    ]
}
