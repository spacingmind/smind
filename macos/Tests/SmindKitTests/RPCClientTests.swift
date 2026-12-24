import Foundation
import Testing
@testable import SmindKit

@Suite(.timeLimit(.minutes(1)))
struct RPCClientTests {
    private func makeClient() async -> (RPCClient, FakeTransport) {
        let transport = FakeTransport()
        let client = RPCClient(transport: transport)
        await client.start()
        return (client, transport)
    }

    @Test func answersArriveInAnyOrder() async throws {
        let (client, transport) = await makeClient()
        async let first: String = client.call("a", NoParams())
        let a = await transport.next()
        async let second: String = client.call("b", NoParams())
        let b = await transport.next()
        transport.push(#"{"id":"\#(b.id!)","result":"for b"}"#)
        #expect(try await second == "for b")
        transport.push(#"{"id":"\#(a.id!)","result":"for a"}"#)
        #expect(try await first == "for a")
    }

    @Test func errorKeepsItsCodeAndData() async throws {
        let (client, transport) = await makeClient()
        let reply = Task { let _: String = try await client.call("a", NoParams()) }
        let sent = await transport.next()
        transport.push(#"{"id":"\#(sent.id!)","error":{"message":"no","code":"conflict","data":{"x":1}}}"#)
        await #expect(throws: RPCError(message: "no", code: "conflict", data: .object(["x": .number(1)]))) { try await reply.value }
    }

    @Test func nullListIsEmpty() async throws {
        let (client, transport) = await makeClient()
        async let rows = client.list("task.list", NoParams(), of: TaskItem.self)
        let sent = await transport.next()
        transport.push(#"{"id":"\#(sent.id!)","result":null}"#)
        #expect(try await rows.isEmpty)
    }

    @Test func streamYieldsEventsThenEnds() async throws {
        let (client, transport) = await makeClient()
        let events = await client.stream("run.attach", NoParams())
        let id = await transport.next().id!
        transport.push(#"{"id":"\#(id)","event":"chunk","params":{"text":"a"}}"#)
        transport.push(#"{"id":"\#(id)","event":"chunk","params":{"text":"b"}}"#)
        transport.push(#"{"id":"\#(id)","result":{"runId":"r"}}"#)
        var texts: [String] = []
        for try await event in events {
            #expect(event.name == "chunk")
            texts.append(try event.decode(RunEvent.self).text ?? "")
        }
        #expect(texts == ["a", "b"])
    }

    @Test func droppingAStreamCancelsOnlyThatRequest() async throws {
        let (client, transport) = await makeClient()
        let reader = Task {
            for try await _ in await client.stream("terminal.attach", NoParams()) {}
        }
        let id = await transport.next().id!
        reader.cancel()
        let cancel = await transport.next()
        #expect(cancel.method == "task.cancel")
        #expect(cancel.id == nil)
        #expect(cancel.params?["id"]?.stringValue == id)
        async let after: String = client.call("a", NoParams())
        let next = await transport.next()
        transport.push(#"{"id":"\#(next.id!)","result":"still open"}"#)
        #expect(try await after == "still open")
    }

    @Test func cancellingACallTellsTheDaemon() async throws {
        let (client, transport) = await makeClient()
        let call = Task { let _: String = try await client.call("slow", NoParams()) }
        let id = await transport.next().id!
        call.cancel()
        await #expect(throws: CancellationError.self) { try await call.value }
        #expect(await transport.next().params?["id"]?.stringValue == id)
        // The late answer finds nobody waiting.
        transport.push(#"{"id":"\#(id)","result":"late"}"#)
    }

    @Test func lostConnectionFailsEverythingInFlight() async throws {
        let (client, transport) = await makeClient()
        let call = Task { let _: String = try await client.call("a", NoParams()) }
        _ = await transport.next()
        let events = await client.stream("b", NoParams())
        _ = await transport.next()
        transport.drop()
        await #expect(throws: ConnectionClosedError.self) { try await call.value }
        await #expect(throws: ConnectionClosedError.self) { for try await _ in events {} }
        for await _ in client.notifications {}
        await #expect(throws: ConnectionClosedError.self) { let _: String = try await client.call("c", NoParams()) }
    }

    @Test func notificationIsToldApartFromAStreamEvent() async throws {
        let (client, transport) = await makeClient()
        transport.push("not json")
        transport.push(#"{"id":"99","result":{}}"#)
        transport.push(#"{"event":{"topic":"run.status","seq":4,"payload":{"runId":"r","taskId":7,"chatId":2,"status":"done"}}}"#)
        for await n in client.notifications {
            #expect(n.topic == "run.status")
            #expect(n.seq == 4)
            let payload: RunStatusPayload = try n.decode()
            #expect(payload.taskId == 7)
            #expect(payload.status == .done)
            break
        }
    }

    @Test func messagesLeaveInCallOrder() async throws {
        let (client, transport) = await makeClient()
        for _ in 0..<50 { _ = await client.stream("x", NoParams()) }
        var ids: [Int] = []
        while ids.count < 50 {
            let sent = await transport.next()
            if sent.method == "x" { ids.append(Int(sent.id!)!) }
        }
        #expect(ids == ids.sorted())
    }
}
