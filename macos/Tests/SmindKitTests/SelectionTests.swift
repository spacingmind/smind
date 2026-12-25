import Foundation
import Testing
@testable import SmindKit

/// What must not follow the user from one task or chat to another.
@MainActor
@Suite(.timeLimit(.minutes(1)))
struct SelectionTests {
    private func connect() async -> (RPCClient, FakeTransport) {
        let transport = FakeTransport()
        let client = RPCClient(transport: transport)
        await client.start()
        return (client, transport)
    }

    private func eventually(_ what: Comment, _ condition: () -> Bool) async throws {
        for _ in 0..<500 {
            if condition() { return }
            try await Task.sleep(for: .milliseconds(10))
        }
        Issue.record(what)
        throw CancellationError()
    }

    @Test func eachChatKeepsItsOwnDraft() async throws {
        let (client, transport) = await connect()
        let server = Task {
            await transport.serve { sent in
                switch sent.method {
                // Task 1 has chats 10 and 11, task 2 has chat 20.
                case "chat.list" where sent.params == .object(["taskId": .number(1)]):
                    #"[{"ID":10,"TaskID":1,"Title":"a"},{"ID":11,"TaskID":1,"Title":""}]"#
                case "chat.list": #"[{"ID":20,"TaskID":2,"Title":"b"}]"#
                case "task.get": #"{"ID":1,"WorkspaceID":1,"Title":"t","Status":"idle"}"#
                case "run.list": "null"
                case "chat.queueList": #"{"items":null}"#
                default: nil
                }
            }
        }
        defer { server.cancel() }
        let memory = Memory()
        let chat = ChatModel(memory: memory)

        // Typed before the daemon answered: it goes to the chat that opens.
        chat.open(taskID: 1)
        chat.setDraft("one", for: chat.draftKey)
        chat.connected(client)
        try await eventually("the task's last chat opens") { chat.chatID == 11 }
        #expect(chat.draft(chat.draftKey) == "one")
        #expect(chat.chat?.name == "New chat")

        let field = chat.draftKey
        chat.open(chatID: 10)
        #expect(chat.draft(chat.draftKey) == "")
        chat.setDraft("one more", for: field)
        #expect(chat.draft(chat.draftKey) == "", "a late write of the old field stays with the old chat")

        chat.open(taskID: 2)
        #expect(chat.draft(chat.draftKey) == "")
        try await eventually("the other task's chat opens") { chat.chatID == 20 }
        #expect(chat.draft(chat.draftKey) == "")

        chat.open(taskID: 1)
        try await eventually("back to the first task") { chat.chatID == 11 }
        #expect(chat.draft(chat.draftKey) == "one more")

        // Not accepted, since no agent is chosen: the text stays.
        await chat.sendDraft()
        #expect(chat.draft(chat.draftKey) == "one more")

        // Another daemon's ids mean other chats: its draft is its own, the first one's is kept.
        memory.daemon = "other"
        chat.forgetDaemon()
        #expect(chat.draft(chat.draftKey) == "")
        memory.daemon = ""
        chat.forgetDaemon()
        #expect(chat.draft(chat.draftKey) == "one more")
    }

    @Test func aHiddenShellNoLongerWrites() async throws {
        let (client, transport) = await connect()
        let screen = LiveDaemonTests.RecordingScreen()
        let shells = Shells()
        shells.connected(client)
        let shell = shells.shell("one", in: 1)
        #expect(shell.phase == .idle, "nothing shows it yet")
        shell.screen = screen
        var sent = await transport.next()
        #expect(sent.method == "terminal.list")
        transport.push(#"{"id":"\#(sent.id!)","result":[{"ID":"one","Status":"running"}]}"#)
        sent = await transport.next()
        #expect(sent.method == "terminal.attach")
        let attach = sent.id!
        let data = Data("one$ ".utf8).base64EncodedString()
        transport.push(#"{"id":"\#(attach)","event":"data","params":{"data":"\#(data)"}}"#)
        try await eventually("the shell shows") { screen.text == "one$ " }

        shell.screen = nil
        transport.push(#"{"id":"\#(attach)","event":"data","params":{"data":"\#(data)"}}"#)
        try await Task.sleep(for: .milliseconds(50))
        #expect(screen.text == "one$ ", "late output is dropped")
        #expect(shells.shell("one", in: 1) === shell)
    }
}
