import AppKit
import SwiftUI
import Testing
@testable import SmindKit
@testable import SmindMac

/// What a daemon says to each page of the settings, so that every part of a page is drawn.
private let answers: [String: String] = [
    "provider.list": """
    {"providers":[
     {"id":"claude-native","label":"Claude Code","credentialKind":"cli","accountProvider":"anthropic","models":[{"id":"m","label":"M"}],"defaultModel":"gone",
      "envEffective":{"CLAUDE_CONFIG_DIR":{"path":"/x","source":"default","exists":false}}},
     {"id":"glm","label":"GLM","credentialKind":"api-key","accountProvider":"zai"},
     {"id":"work","label":"Work","custom":true,"extends":"claude-native","harness":"claude-code","recipe":"r","endpointKind":"gateway","unverified":true,"notes":["note"],
      "secrets":[{"name":"api-key","env":"KEY","set":true,"fingerprint":"wxyz"}],"instance":{"additionalModels":[{"id":"a"}],"disallowedTools":["B"],"allowGatewayAuto":true}},
     {"id":"p","label":"P","plugin":"tool","inactive":true,"pluginState":"global_off","secretSlots":[{"name":"K","required":true}]}]}
    """,
    "account.list": #"[{"id":1,"provider":"zai","label":"one","credentialType":"api-key"},{"id":2,"provider":"old","label":"two","credentialType":"oauth"}]"#,
    "profile.list": """
    [{"ID":1,"Name":"Lead","Provider":"claude-native","Skills":["s"],"ChildPolicy":"profiles","ChildProfileIDs":[2],"OnRateLimit":"fallback","FallbackProfileID":2,"limitsNotEnforced":["max_turns"]},
     {"ID":2,"Name":"Other","Provider":"glm","Notes":"n"},{"ID":3,"Name":"Theirs","Provider":"glm","owner":"tool","readOnly":true}]
    """,
    "mcp.list": #"[{"id":1,"name":"web","transport":"http","url":"https://x","headers":{"A":"[redacted]"},"enabled":true},{"id":2,"name":"p","transport":"stdio","command":"c","enabled":false,"owner":"tool"}]"#,
    "forge.status": #"{"status":{"provider":"github","canSetToken":false,"cli":{"installed":true,"version":"2"},"hosts":[{"host":"github.com","authenticated":true,"login":"me","source":"env"}]}}"#,
    "workspace.permissions.get": """
    {"workspaceId":1,"mode":"steward","preset":"managed","configured":true,"rules":"r","ruleCount":1,
     "presets":[{"name":"managed","title":"Managed","description":"d","mode":"steward","mergeRule":"rule","supervisor":true,"sentinel":true}],
     "scopes":[{"id":"read","title":"Read","covers":"c","values":["allow","ask"],"defaults":{"steward":"allow","supervised":"ask"},"value":"allow","stored":true}],
     "floors":[{"id":"no-merge","covers":"c","level":"human-only"}]}
    """,
    "workspace.mode.get": #"{"decisions":[{"requestId":"r","taskId":1,"at":"2026-01-01T00:00:00Z","decision":"allow","tool":"t","target":"x","reason":"y","overridden":false}]}"#,
    "workspace.policy.get": #"{"dataClass":"odd","allowProfiles":[9],"denyProviders":["glm"],"allowModels":["m"],"defaultProfileId":8,"defaultModel":"m"}"#,
    "permission.grants.list": #"{"grants":[{"id":1,"workspaceId":1,"command":"make","folder":"/one","class":"runner","runnerOptIn":true,"createdAt":"2026-01-01T00:00:00Z","expiresAt":"2030-01-01T00:00:00Z","useCount":2,"status":"active"}]}"#,
    "policy.get": #"{"enabled":false,"valid":false,"exists":true,"error":"e","path":"/p","rules":[{"id":"a","action":"deny","why":"w","seats":["x"]}]}"#,
    "policy.audit": #"{"rows":[{"id":1,"createdAt":"2026-01-01T00:00:00Z","decision":"steward_allow","tool":"t","target":"x","ruleId":"","seat":"s"}]}"#,
    "browser.settings.get": """
    {"workspaceId":1,"enabled":true,"allowHosts":["a.b"],"profileMode":"persistent","killSwitch":true,"available":false,"chromeInstalled":false,"installStep":"i","note":"n",
     "providers":[{"id":"a","label":"A","reach":"yes","images":"yes"},{"id":"b","label":"B","reach":"no","why":"w","images":"no"}],"sessionLive":true,"taskId":4,"currentURL":"http://a.b/"}
    """,
    "daemon.tailscale.get": #"{"enabled":true,"state":"on","address":"100.1.2.3:1","installed":true,"hasPassword":false,"connections":0,"locked":null,"canSet":true}"#,
    "relay.device.list": """
    {"devices":[{"device_id":"0123456789","label":"Web · X on Y","state":"pending","last_seen":"2026-01-01T00:00:00Z","connected":false,"push":false},{"device_id":"1","label":"","state":"approved","connected":true}],
     "window":{"expires_at":"2030-01-01T00:00:00Z","remaining":1}}
    """,
    "relay.offer.create": #"{"url":"https://x.y/#z","expires_at":"2030-01-01T00:00:00Z","remaining":1,"warning":"w"}"#,
    "automation.list": """
    {"enabled":true,"paused":false,"automations":[{"id":1,"name":"a","enabled":true,"workspaceId":1,"signal":{"kind":"cron","cron":"0 3 * * *"},"template":{"profileId":9,"model":"m","mode":"x","titleTemplate":"t","promptTemplate":"p","budgetUsd":1,"maxRunMinutes":1},
      "rails":{"maxRunsPerHour":1,"pauseAfterFailures":1,"memoryEnabled":true,"memoryMaxBytes":1},"status":"paused","pausedReason":"","budgetBlocked":true,"memoryEnabled":true}]}
    """,
    "automation.audit": #"{"rows":[{"id":1,"decision":"capped","reason":"r","manual":true,"catchup":true,"taskId":null,"outcome":"o","note":"n","createdAt":"2026-01-01T00:00:00Z"}]}"#,
    "automation.memory.get": #"{"memory":"m"}"#,
    "workflow.runs": #"{"runs":[{"id":1,"workspaceId":1,"name":"w","status":"failed","taskId":3,"origin":"agent","error":"e","startedAt":"2026-01-01T00:00:00Z"}]}"#,
    "config.get": #"{"keys":[{"key":"k","value":"true","default":"false","source":"env","env":"E","restart":true,"writable":false}]}"#,
    "plugin.list": #"{"globalEnabled":true,"plugins":[{"id":"a","name":"A","version":"1","sourceKind":"link","enabled":true,"active":true,"consent":{"id":"a","name":"A","version":"1","description":"d","source":"/a","sourceKind":"link","hash":"h","dataOnly":false,"process":["x"],"capabilities":["c"],"skills":["s"],"profiles":[{"name":"p","provider":"q","escalations":["e"]}],"linkWarning":"files are read live","fingerprint":"f"},"pending":{"consent":{"id":"a","name":"A","version":"2","description":"d","source":"/a","sourceKind":"link","hash":"h","dataOnly":false,"process":["y"],"capabilities":["c"],"skills":["s"],"profiles":[{"name":"p","provider":"q","escalations":["e"]}],"linkWarning":"files are read live","fingerprint":"f"}},"lastError":"e","conflicts":[{"plugin":"a","kind":"skill","name":"s","reason":"r"}],"installedAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-01T00:00:00Z"}]}"#,
    "plugin.builtins": #"{"builtins":[{"id":"engineering","name":"E","version":"1","description":"d","skills":1,"commands":2,"profiles":3}]}"#,
    "plugin.panels": #"{"panels":[{"plugin":"a","id":"p","title":"P","icon":"Bug","where":"task","ui":1}],"sidebar":[{"plugin":"a","id":"s","title":"S","opens":"p"}]}"#,
    "plugin.view": #"{"view":{"ui":1,"root":{"type":"stack","children":[{"type":"heading","text":"h","level":1},{"type":"markdown","text":"[a](https://example.com)"},{"type":"row","wrap":true,"children":[{"type":"badge","text":"b","icon":"Zap","tone":"success"},{"type":"button","label":"b","icon":{"svg":"<svg viewBox=\"0 0 24 24\"><path d=\"M13 2 3 14h7l-1 8 10-12h-7l1-8z\"/></svg>"},"action":{"kind":"prompt","text":"t"}}]},{"type":"list","items":[{"title":"t","subtitle":"s","badge":"b","icon":"Bug","action":{"kind":"prompt","text":"t"}},{"title":"u"}]},{"type":"keyValue","items":[{"key":"k","value":"v","tone":"warning"}]},{"type":"table","columns":[{"key":"n","label":"N","align":"end"}],"rows":[{"n":1}]},{"type":"code","text":"c"},{"type":"diff","text":"+a"},{"type":"progress","value":0.5,"label":"p"},{"type":"form","id":"f","fields":[{"name":"t","type":"text","label":"T"},{"name":"p","type":"secret","label":"P"},{"name":"o","type":"toggle","label":"O"},{"name":"s","type":"select","label":"S","options":[{"value":"a","label":"A"}]}],"submit":{"label":"Go","action":{"kind":"rpc","rpc":"r"}}},{"type":"empty","title":"e"},{"type":"error","title":"e","text":"t"},{"type":"video"}]}}}"#,
    "fleet.host.list": #"{"hosts":[{"hostId":"h1","alias":"mac1","label":"l","state":"approved","labels":{"os":"linux"},"pendingApproval":false,"link":"refused","linkGuidance":"g","outboundEnabled":true,"inbound":{"enabled":true,"grant":{"ops":["read","create","project"],"workspacesRead":{"all":true},"workspacesWrite":[1],"providers":[],"maxLiveAgents":1,"maxWallSeconds":60,"maxCostUsd":1,"projectRoots":["/a"]}},"sas":"123456","createdAt":"2026-01-01T00:00:00Z"},{"hostId":"h2","alias":"mac2","label":"l","state":"pending","labels":{"os":"linux"},"pendingApproval":true,"link":"disabled","linkGuidance":"g","outboundEnabled":true,"inbound":{"enabled":true,"grant":{"ops":["read","create","project"],"workspacesRead":{"all":true},"workspacesWrite":[1],"providers":[],"maxLiveAgents":1,"maxWallSeconds":60,"maxCostUsd":1,"projectRoots":["/a"]}},"sas":"123456","createdAt":"2026-01-01T00:00:00Z"},{"hostId":"h3","alias":"mac3","label":"l","state":"pending","labels":{"os":"linux"},"pendingApproval":false,"link":"disabled","linkGuidance":"g","outboundEnabled":true,"inbound":{"enabled":true,"grant":{"ops":["read","create","project"],"workspacesRead":{"all":true},"workspacesWrite":[1],"providers":[],"maxLiveAgents":1,"maxWallSeconds":60,"maxCostUsd":1,"projectRoots":["/a"]}},"sas":"123456","createdAt":"2026-01-01T00:00:00Z"}]}"#,
    "fleet.host.audit": #"{"rows":[{"id":1,"time":"2026-01-01T00:00:00Z","direction":"in","hostId":"h1","peer":"p","method":"m","decision":"refused","code":"c","summary":"s","latencyMs":1}]}"#,
    "learning.status": #"{"enabled":true,"workspaces":[{"id":1,"title":"one","learningMode":"propose","pendingProposals":1,"activeSkills":1,"disabledSkills":0,"budget":{"windowHours":24,"usedUsd":1,"usedTokens":5,"capUsd":1,"capTokens":10,"unreportedRuns":2}}]}"#,
    "learning.proposals.list": #"[{"id":1,"workspaceId":1,"kind":"create","source":"reflector","name":"p","status":"pending","note":"n","possibleDuplicateOf":"s","similarity":0.8,"createdAt":"2026-01-01T00:00:00Z","items":[{"action":"create","name":"p","category":"","description":"d","body":"b","oldString":"","newString":"","absorbedInto":"","reason":"r"},{"action":"patch","name":"s","category":"","description":"","body":"","oldString":"b","newString":"c","absorbedInto":"","reason":"","targetSkillId":1,"baseVersion":2},{"action":"delete","name":"x","category":"","description":"","body":"","oldString":"","newString":"","absorbedInto":"s","reason":"r"}],"evidence":[{"kind":"user_message","runId":"r","seq":1,"quote":"q"}]}]"#,
    "learning.skills.list": #"[{"id":1,"workspaceId":1,"name":"s","category":"c","description":"d","body":"b","status":"active","pinned":true,"source":"reflector","createdByRun":"r","version":2,"offeredRuns":2,"loadedRuns":1,"loads":1,"loadsViaSkill":1,"loadsViaRead":0,"patched":1,"reusedAfterPatch":0,"measured":true,"probation":true,"loadRate":0.5,"lastOfferedAt":"2026-01-01T00:00:00Z","createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-01T00:00:00Z"}]"#,
    "learning.proposals.get": #"{"proposal":{"id":1,"workspaceId":1,"kind":"create","source":"reflector","name":"p","status":"pending","note":"n","possibleDuplicateOf":"s","similarity":0.8,"createdAt":"2026-01-01T00:00:00Z","items":[{"action":"create","name":"p","category":"","description":"d","body":"b","oldString":"","newString":"","absorbedInto":"","reason":"r"},{"action":"patch","name":"s","category":"","description":"","body":"","oldString":"b","newString":"c","absorbedInto":"","reason":"","targetSkillId":1,"baseVersion":2},{"action":"delete","name":"x","category":"","description":"","body":"","oldString":"","newString":"","absorbedInto":"s","reason":"r"}],"evidence":[{"kind":"user_message","runId":"r","seq":1,"quote":"q"}]},"merge":{"target":{"id":1,"workspaceId":1,"name":"s","category":"c","description":"d","body":"b","status":"active","pinned":true,"source":"reflector","createdByRun":"r","version":2,"offeredRuns":2,"loadedRuns":1,"loads":1,"loadsViaSkill":1,"loadsViaRead":0,"patched":1,"reusedAfterPatch":0,"measured":true,"probation":true,"loadRate":0.5,"lastOfferedAt":"2026-01-01T00:00:00Z","createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-01T00:00:00Z"},"similarity":0.8}}"#,
    "learning.skills.get": """
    {"skill":{"id":1,"workspaceId":1,"name":"s","category":"c","description":"d","body":"b","status":"active","pinned":true,"source":"reflector","createdByRun":"r","version":2,"offeredRuns":2,"loadedRuns":1,"loads":1,"loadsViaSkill":1,"loadsViaRead":0,"patched":1,"reusedAfterPatch":0,"measured":true,"probation":true,"loadRate":0.5,"lastOfferedAt":"2026-01-01T00:00:00Z","createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-01T00:00:00Z"},"versions":[{"version":1,"description":"d","body":"a","actor":"human","createdAt":"2026-01-01T00:00:00Z"},{"version":2,"description":"d","body":"b","actor":"human","createdAt":"2026-01-01T00:00:00Z"}],
     "ledger":[{"id":1,"workspaceId":1,"skillName":"s","action":"approve","reason":"r","evidence":[],"absorbedInto":"","runId":"r","actor":"human","createdAt":"2026-01-01T00:00:00Z"}],"evidence":[]}
    """,
    "learning.proposals.prevalence": #"{"windowDays":30,"signatures":[{"kind":"k","tool":"t","label":"l","runs":2,"chats":1,"truncated":true}]}"#,
    "learning.probe.estimate": #"{"eligible":true,"reasons":[],"quick":false,"arms":3,"estUSD":0.3,"estArmUSD":0.1,"expectedMinutes":4,"perProbeCapUSD":1,"dailyCapUSD":3,"spentTodayUSD":0,"quotaPercent":null}"#,
    "learning.probe.get": """
    {"id":1,"proposalId":1,"workspaceId":1,"quick":false,"status":"done","verdict":"hurt","verdictReason":"r","estUSD":0.3,"costUSD":0.4,"startedAt":"2026-01-01T00:00:00Z","elapsedMs":72000,
     "arms":[{"role":"B","status":"done","elapsedMs":10,"costUSD":0.1,"failureRecurred":true,"diff":"+a"}],"contrast":{"loaded":true,"noiseFloor":true,"metrics":[{"key":"turns","a":3,"a2":3,"b":4,"deltaAB":1,"noise":0,"worse":true}]}}
    """,
    "goal.list": #"{"goals":[{"id":1,"title":"g","state":"active"}],"summaries":[{"goalId":1,"spendUsd":2,"usedPct":20,"level":"under","openDecisions":2,"criteria":{"state":"pass","value":2,"ranAt":"2026-01-01T00:00:00Z"}}]}"#,
    "goal.get": """
    {"goal":{"id":1,"title":"g","state":"active","autonomy":"L2","connections":["mail=send_private"],"budgetUsd":10,"deadline":"2027-01-01T00:00:00Z"},"children":[{"id":2,"title":"c","state":"draft"}],
     "autonomyChanges":[{"id":1,"from":"L0","to":"L2","changedAt":"2026-01-01T00:00:00Z"}],"decisions":[{"id":1,"kind":"budget","question":"q","state":"open","budgetUsd":3,"createdAt":"2026-01-01T00:00:00Z"},{"id":2,"kind":"x","question":"q","state":"answered","answer":"yes","createdAt":"2026-01-01T00:00:00Z"}],
     "links":[{"taskId":5,"taskTitle":"t","linkedAt":"2026-01-01T00:00:00Z"}],"planItems":[{"planId":1,"itemIndex":0,"issueNumber":3,"issueUrl":"https://github.com/a/b/issues/3","linked":true}],
     "passes":[{"id":1,"trigger":"tick","outcome":"idle","reason":"r","next":"n","at":"2026-01-01T00:00:00Z"}],"outbound":[{"id":1,"tool":"t","class":"money","outcome":"refused","at":"2026-01-01T00:00:00Z"}],
     "drafts":[{"id":1,"channel":"changelog","target":"t","subject":"s","body":"b","state":"waiting","createdAt":"2026-01-01T00:00:00Z"}],
     "evidence":{"reviewedTasks":2,"firstPassTasks":1,"firstPassPct":50,"draftsApproved":1,"draftsRejected":0,"revertsMeasured":true}}
    """,
    "workspace.list": #"[{"ID":1,"Title":"One","Path":"/one"}]"#,
    "memory.list": #"{"entries":[{"id":1,"workspaceId":1,"scope":"task","taskId":4,"kind":"odd","body":"b","status":"pending","version":2,"author":"agent:task:4","updatedAt":"2026-01-01T00:00:00Z"}]}"#,
    "workspace.agentContext.get": #"{"workspaceId":1,"context":{"snapshot":true,"git":true,"tree":true,"commands":true,"byteCap":2048,"notes":"n"},"preview":"p","snapshot":"s","maxNotesBytes":4096,"minByteCap":256,"maxByteCap":8192,"previewDir":"/one"}"#,
    "company.profile.get": #"{"profile":{"product":"p","customers":"","voice":"","neverDo":"","links":""},"preview":"x","maxFieldBytes":4096,"maxBytes":8192,"promptCapBytes":3072}"#,
    "skill.list": #"[{"name":"s"},{"name":"tool:t","description":"d","owner":"tool"}]"#,
    "profile.rolePack.check": """
    {"packVersion":3,"seatsWithUpdates":1,"seats":[{"name":"Lead","status":"ok","untouched":false,"fields":[
     {"name":"instructions","kind":"prompt","state":"stale","diff":"+a\\n-b\\n c"},{"name":"childPolicy","kind":"capability","state":"customised","diff":"","stored":"none","want":"leaf"}]}]}
    """,
    "provider.recipes": #"{"recipes":[{"id":"r","label":"R","description":"d","endpointKind":"gateway","needsKey":true,"unverified":true}]}"#,
    "provider.dirSuggestions": #"{"suggestions":[{"name":".claude-b","dir":"/b","extends":"claude-native","suggestedId":"b","suggestedLabel":"B"}]}"#,
]

@MainActor
@Suite(.serialized, .timeLimit(.minutes(1)))
struct SettingsTests {
    private func draw(_ name: String, _ view: some View, in app: AppModel) async throws {
        _ = NSApplication.shared
        let content = NSHostingView(rootView: view.environment(app))
        let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 820, height: 620), styleMask: [.titled], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = content
        window.orderFrontRegardless()
        try await Task.sleep(for: .milliseconds(200))
        #expect(content.fittingSize.height > 20, "\(name)")
        window.close()
    }

    /// Reading a model that is not there, or a page in a place that it cannot be in, stops the app here.
    @Test func everyPageDrawsWithoutADaemon() async throws { try await drawEveryPage(in: AppModel(), "without a daemon") }

    /// Apart from the one above: all pages twice came close to the time that one test has on the Intel runner.
    @Test func everyPageDraws() async throws {
        let app = AppModel()
        app.hub.changes.connected(await ScriptedDaemon.client { method, _ in answers[method] })
        try await drawEveryPage(in: app, "with a daemon")
    }

    private func drawEveryPage(in app: AppModel, _ how: String) async throws {
        let old = app.hub.settingsPage
        defer { app.hub.settingsPage = old }
        for page in SettingsPage.allCases {
            app.hub.settingsPage = page
            try await draw("\(page) \(how)", SettingsView(), in: app)
        }
    }

    @Test func everyProfileSheetDraws() async throws {
        let app = AppModel()
        let client = await ScriptedDaemon.client { method, _ in answers[method] }
        let settings = ProfileSettings(client), source = PageSource(client: client, reload: {})
        let state = ProfilesState(profiles: try await settings.profiles(), providers: try await settings.providers(), skills: try await settings.skills(), pack: try await settings.rolePack())
        #expect(state.summary(state.profiles[0]) == "Claude Code")
        try await draw("new", ProfileEditor(draft: ProfileDraft(), state: state, source: source), in: app)
        try await draw("edit", ProfileEditor(draft: ProfileDraft(state.profiles[0]), state: state, source: source), in: app)
        try await draw("delete", DeleteProfileSheet(profile: state.profiles[1], source: source), in: app)
        try await draw("roles", RolePackSheet(pack: try #require(state.pack), source: source), in: app)
    }

    @Test func theToolServerSheetsDraw() async throws {
        let app = AppModel()
        let client = await ScriptedDaemon.client { method, _ in answers[method] }
        let source = PageSource(client: client, reload: {}), server = try await ToolServers(client).list()[0]
        try await draw("new", ToolServerEditor(draft: ToolServerDraft(), source: source), in: app)
        try await draw("edit", ToolServerEditor(draft: ToolServerDraft(server), source: source), in: app)
        try await draw("delete", DeleteToolServerSheet(server: server, source: source), in: app)
    }

    @Test func everyRemoteSheetDraws() async throws {
        let app = AppModel()
        let client = await ScriptedDaemon.client { method, _ in answers[method] }
        let source = PageSource(client: client, reload: {}), device = try #require(try await RemoteAccess(client).devices()?.all.first)
        for sheet in [RemoteSheet.password, .pair(browser: true), .pair(browser: false), .rename(device), .relayLink, .joinRelay] {
            try await draw(sheet.id, RemoteSheetView(sheet: sheet, source: source), in: app)
        }
        #expect(PairSheet.code("https://x.y/#z") != nil)
    }

    @Test func automationsDraw() async throws {
        let app = AppModel()
        let client = await ScriptedDaemon.client { method, _ in answers[method] }
        app.hub.changes.connected(client)
        let source = PageSource(client: client, reload: {}), one = try #require(try await AutomationSettings(client).list().automations.first)
        try await draw("page", AutomationsPage(), in: app)
        try await draw("new", AutomationEditor(automation: nil, profiles: [], source: source), in: app)
        try await draw("edit", AutomationEditor(automation: one, profiles: [], source: source), in: app)
        try await draw("history", AutomationHistory(automation: one, source: source), in: app)
        try await draw("delete", DeleteAutomationSheet(automation: one, source: source), in: app)
        try await draw("follow-up", FollowUpSheet(saved: nil, draft: FollowUp.definition(for: 1, in: 1, chat: 1, pr: 1), isWatched: false, areOn: false, source: source), in: app)
    }

    /// A row with nothing to show yet has to ask, or it never has anything.
    @Test func anEmptyRowAsks() async throws {
        final class Asked: @unchecked Sendable { var list = 0 }
        let app = AppModel(), asked = Asked()
        let client = await ScriptedDaemon.client { method, _ in
            if method == "automation.list" { asked.list += 1 }
            return answers[method]
        }
        app.hub.changes.connected(client)
        let task = TaskItem(id: 1, workspaceID: 1, spaceID: nil, parentID: nil, title: "task", status: "created")
        try await draw("row", VStack { Text("Pull Request").padding(); FollowUpRow(task: task, number: 1, isWatched: true) }, in: app)
        #expect(asked.list == 1)
    }

    @Test func goalsDraw() async throws {
        let app = AppModel()
        let client = await ScriptedDaemon.client { method, _ in answers[method] }
        app.hub.changes.connected(client)
        let source = PageSource(client: client, reload: {}), detail = try await Goals(client).detail(1)
        try await draw("list", GoalsPage(), in: app)
        try await draw("goal", GoalPage(detail: detail, source: source, open: { _ in }), in: app)
        try await draw("new", GoalEditor(goal: nil, parent: nil, source: source), in: app)
        try await draw("edit", GoalEditor(goal: detail.goal, parent: nil, source: source), in: app)
    }

    @Test func pluginsDraw() async throws {
        let app = AppModel()
        let client = await ScriptedDaemon.client { method, _ in answers[method] }
        let source = PageSource(client: client, reload: {}), list = try await Plugins(client).list(), plugin = try #require(list.plugins?.first)
        let offered = await Plugins(client).builtIns().first
        try await draw("list", NavigationStack { PluginListView(list: list, offered: offered, source: source) }, in: app)
        try await draw("plugin", PluginPage(plugin: plugin, areOn: true, source: source), in: app)
        try await draw("consent", PluginConsentSheet(plugin: plugin, consent: plugin.consent, isUpdate: false, source: source), in: app)
        try await draw("update", PluginConsentSheet(plugin: plugin, consent: try #require(plugin.pending).consent, isUpdate: true, source: source), in: app)
        try await draw("install", PluginSourceSheet(plugin: nil, source: source), in: app)
        try await draw("check", PluginSourceSheet(plugin: plugin, source: source), in: app)
        try await draw("remove", PluginRemoveSheet(plugin: plugin, source: source), in: app)
        let place = PluginPanelID(plugin: "a", panel: "p"), model = PluginPanelModel(place)
        await model.load(client)
        try await draw("nodes", PluginNodeView(node: try #require(model.shown)) { _, _ in }, in: app)
        app.hub.panels.connected(client)
        try await draw("panel", PluginPanelView(place: place, taskID: nil), in: app)
    }

    /// Names of symbols are only text to the compiler.
    @Test func everySymbolIsThere() {
        for name in ["Hand", "Zap", "FlaskConical", "Database", "Download", "Upload", "GitBranch", "GitPullRequest", "Rocket", "Filter", "Lightbulb", "ExternalLink", "Bug", "Wand2", ""] {
            #expect(NSImage(systemSymbolName: PluginIcon.symbol(name), accessibilityDescription: nil) != nil, "\(name)")
        }
        for page in SettingsPage.allCases { #expect(NSImage(systemSymbolName: page.symbol, accessibilityDescription: nil) != nil, "\(page)") }
        for page in AppModel.Page.allCases { #expect(NSImage(systemSymbolName: page.symbol, accessibilityDescription: nil) != nil, "\(page)") }
        for action in AppAction.all { #expect(NSImage(systemSymbolName: action.symbol, accessibilityDescription: nil) != nil, "\(action.id)") }
    }

    @Test func pairedComputersDraw() async throws {
        let app = AppModel()
        let client = await ScriptedDaemon.client { method, _ in answers[method] }
        let source = PageSource(client: client, reload: {}), hosts = try #require(try await Fleet(client).hosts())
        #expect(hosts.count == 3 && hosts[0].linkTrouble == "g")
        try await draw("list", NavigationStack { FleetList(hosts: hosts, isSaved: false, source: source) }, in: app)
        for sheet in [FleetList.Sheet.invite, .add, .approve(hosts[1]), .access(hosts[0]), .labels(hosts[0]), .letIn(hosts[0]), .revoke(hosts[0]), .remove(hosts[0])] {
            try await draw(sheet.id, FleetSheet(sheet: sheet, source: source), in: app)
        }
    }

    @Test func learnedSkillsDraw() async throws {
        let app = AppModel()
        let client = await ScriptedDaemon.client { method, _ in answers[method] }
        let source = PageSource(client: client, reload: {}), api = LearnedSkills(client)
        let proposal = try await api.proposal(1), skill = try await api.skill(1)
        #expect(proposal.troubles.isEmpty && proposal.probe?.isHarmful == true && proposal.prevalence != nil)
        try await draw("proposal", ProposalPage(detail: proposal, source: source), in: app)
        for sheet in [ProposalPage.Sheet.edit, .merge, .reject] { try await draw("\(sheet)", ProposalSheet(sheet: sheet, detail: proposal, source: source), in: app) }
        try await draw("skill", SkillPage(detail: skill, runs: [:], source: source), in: app)
        try await draw("export", SkillExportSheet(skill: skill.skill, source: source), in: app)
    }

    @Test func everyProviderAndItsSheetsDraw() async throws {
        let app = AppModel()
        let client = await ScriptedDaemon.client { method, _ in answers[method] }
        let settings = ProviderSettings(client)
        let state = ProvidersState(providers: try await settings.providers(), accounts: try await settings.accounts())
        #expect(state.groups.map(\.title) == ["Built In", "Added", "From Plugins"] && state.strays.map(\.id) == [2])
        let source = PageSource(client: client, reload: {})
        for provider in state.providers { try await draw(provider.id, NavigationStack { ProviderPage(provider: provider, state: state, source: source) }, in: app) }
        let work = try #require(state.providers.first { $0.id == "work" }), account = state.accounts[0]
        for sheet in [ProviderSheet.recipe, .instance, .key(nil), .replaceKey(account), .rename(account), .remove(account), .secret(work, work.keys[0])] {
            try await draw(sheet.id, ProviderSheetView(sheet: sheet, state: state, source: source), in: app)
        }
    }

    @Test func crashReportsAreOffByDefault() async throws {
        let store = UserDefaults(suiteName: "crash-settings-\(UUID().uuidString)")!
        #expect(CrashReports.Consent.defaultIsOn == false)
        try await draw("crash reports", Form { CrashSettings(store: store) }, in: AppModel())
        #expect(!CrashReports.Consent(store).isOn && store.object(forKey: CrashReports.Consent.key) == nil)
    }
}
