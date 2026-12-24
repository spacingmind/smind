import Foundation
import Testing
@testable import SmindKit

@MainActor
@Suite(.timeLimit(.minutes(1)))
struct RunOptionsTests {
    private nonisolated static let providers = #"""
    {"providers":[
      {"id":"slow","label":"Slow","runner":"acp","gate":{"reason":"cooling_down","until":"2999-01-01T00:00:00Z"}},
      {"id":"claude-native","label":"Claude","runner":"claude-native","defaultMode":"acceptEdits",
       "modes":[{"id":"acceptEdits","label":"Edits"},{"id":"auto","label":"Auto","disabled":true},{"id":"plan","label":"Plan"}],
       "models":[{"id":"big","label":"Big","default":true,"efforts":[{"id":"xhigh"}]},{"id":"small","label":"Small"}],
       "modelGates":{"small":{"reason":"model_not_in_plan"}}},
      {"id":"codex-native","label":"Codex","runner":"codex-native",
       "models":[{"id":"c","label":"C","default":true,"defaultEffort":"medium","efforts":[{"id":"medium"},{"id":"high"}]}],
       "gate":{"reason":"out_of_plan","until":"2001-01-01T00:00:00Z"}}
    ]}
    """#

    private func options(memory: Memory = Memory(), policy: String = "{}") async throws -> (RunOptions, Task<Void, Never>) {
        let transport = FakeTransport()
        let client = RPCClient(transport: transport)
        await client.start()
        let server = Task {
            await transport.serve { sent in
                switch sent.method {
                case "provider.list": Self.providers.replacingOccurrences(of: "\n", with: "")
                case "profile.list": #"[{"ID":7,"Name":"Planner","Provider":"claude-native","PermissionMode":"plan","AutoAccept":false,"ThinkingLevel":"extended","Model":"big"}]"#
                case "workspace.policy.get": policy
                default: nil
                }
            }
        }
        let options = RunOptions(memory: memory)
        options.connected(client)
        options.open(chatID: 1, provider: nil, workspaceID: 5)
        for _ in 0..<500 where !options.hasLoaded { try await Task.sleep(for: .milliseconds(5)) }
        try #require(options.hasLoaded)
        return (options, server)
    }

    @Test func aNewChatStartsWithSomethingThatCanRun() async throws {
        let (options, server) = try await options()
        defer { server.cancel() }
        #expect(options.config == RunConfig(provider: "claude-native"))
        #expect(options.obstacle(provider: "slow", model: "") != nil)
        #expect(options.obstacle(provider: "claude-native", model: "small") == "Not in your plan")
        #expect(options.obstacle(provider: "codex-native", model: "c") == nil, "that block is over")
        #expect(options.provider?.mode("")?.label == "Edits")
        #expect(options.provider?.mode(after: "")?.id == "plan", "a disabled mode is skipped")
        #expect(options.provider?.thinkingChoices(model: "").map(\.id) == ["off", "", "extended", "xhigh"])
    }

    @Test func theWorkspacesDefaultWins() async throws {
        let (options, server) = try await options(policy: #"{"defaultProfileId":7,"denyProviders":["codex-native"]}"#)
        defer { server.cancel() }
        #expect(options.profile?.name == "Planner")
        #expect(options.config?.permissionMode == "plan" && options.config?.thinkingLevel == "extended")
        #expect(options.obstacle(provider: "codex-native", model: "") == "Not allowed in this workspace")
        #expect(!options.isCustom)
        options.choose(mode: "")
        #expect(options.isCustom && options.profile != nil, "changed by hand, and still from that profile")
        options.choose(profile: options.profile)
        #expect(!options.isCustom)
    }

    @Test func aFirstTurnFromElsewhereDecidesTheAgent() async throws {
        let (options, server) = try await options()
        defer { server.cancel() }
        #expect(options.config?.provider == "claude-native", "filled in by the app")
        options.open(chatID: 1, provider: "codex-native", workspaceID: 5)
        #expect(options.config?.provider == "codex-native" && !options.switchesProvider)

        // Once more, after the user picked an agent and before it ran.
        options.open(chatID: 2, provider: nil, workspaceID: 5)
        options.choose(provider: "claude-native", model: "big")
        options.open(chatID: 2, provider: "codex-native", workspaceID: 5)
        #expect(options.config?.provider == "claude-native" && options.switchesProvider)
        // It ran, so the pick is done. The next turn from elsewhere decides again.
        options.used(try #require(options.config), in: 2)
        options.open(chatID: 2, provider: "claude-native", workspaceID: 5)
        #expect(options.config?.model == "big" && !options.switchesProvider)
        options.open(chatID: 2, provider: "codex-native", workspaceID: 5)
        #expect(options.config?.provider == "codex-native")
    }

    @Test func choicesStayWithTheirChatAndSeedTheNext() async throws {
        let memory = Memory()
        let (options, server) = try await options(memory: memory)
        defer { server.cancel() }
        options.choose(provider: "claude-native", model: "big")
        options.choose(thinking: "xhigh")
        options.choose(mode: "plan")
        options.choose(provider: "codex-native", model: "c")
        #expect(options.config?.thinkingLevel == "" && options.config?.permissionMode == "", "they belonged to the other provider")
        options.nextThinking()
        #expect(options.config?.thinkingLevel == "medium")

        options.open(chatID: 2, provider: nil, workspaceID: 5)
        #expect(options.config?.provider == "codex-native", "a new chat starts like the last one")
        options.choose(provider: "claude-native", model: "")
        options.open(chatID: 1, provider: nil, workspaceID: 5)
        #expect(options.config?.model == "c")

        options.togglePin("small", of: "claude-native")
        #expect(RunOptions(memory: memory).memory.value("pinnedModels") == ["claude-native": ["small"]])
        memory.daemon = "other"
        #expect(memory.value("pinnedModels", as: [String: [String]].self) == nil, "ids of one daemon mean nothing to another")
    }

    @Test func aChatCanMoveToAnotherProvider() async throws {
        let (options, server) = try await options()
        defer { server.cancel() }
        options.open(chatID: 3, provider: "claude-native", workspaceID: 5)
        #expect(!options.switchesProvider)
        options.choose(provider: "codex-native", model: "c")
        #expect(options.switchesProvider)
        options.undoSwitch()
        #expect(options.config == RunConfig(provider: "claude-native") && !options.switchesProvider)
        options.choose(provider: "codex-native", model: "c")
        options.open(chatID: 3, provider: "codex-native", workspaceID: 5)
        #expect(options.config?.model == "c" && !options.switchesProvider, "the turn ran, so the move is done")
    }
}
