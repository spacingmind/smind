import Foundation

/// The wsapi wire format (internal/wsapi/wsapi.go): one JSON object per WebSocket text message.
///
/// - request:      `{id, method, params}`
/// - response:     `{id, result}` or `{id, error: {message, code?}}`
/// - stream event: `{id, event: "<name>", params}`
/// - cancel:       `{method: "task.cancel", params: {id}}`
/// - notification: `{event: {topic, seq, payload}}`, no id
struct RequestEnvelope<Params: Encodable>: Encodable {
    var id: String?
    var method: String
    var params: Params
}

struct CancelParams: Encodable { var id: String }

public struct NoParams: Codable, Sendable {
    public init() {}
}

/// Decodes any object (or null) and ignores it, for calls whose result carries nothing.
public struct Ignored: Decodable, Equatable, Sendable {
    public init(from decoder: Decoder) throws {}
}

/// Only what is needed to route a message. The payload is decoded later, by the caller that knows its type.
struct EnvelopeHead: Decodable {
    enum Event: Equatable {
        case stream(String)
        case notification(topic: String, seq: Int64)
    }

    struct NotificationHead: Decodable {
        var topic: String
        var seq: Int64?
    }

    var id: String?
    var error: RPCError?
    var event: Event?

    enum CodingKeys: String, CodingKey { case id, error, event }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id)
        error = try c.decodeIfPresent(RPCError.self, forKey: .error)
        if let name = try? c.decode(String.self, forKey: .event) {
            event = .stream(name)
        } else if let head = try? c.decode(NotificationHead.self, forKey: .event) {
            event = .notification(topic: head.topic, seq: head.seq ?? 0)
        }
    }
}

struct ResultBox<R: Decodable>: Decodable { var result: R }
struct ParamsBox<P: Decodable>: Decodable { var params: P }
struct NotificationBox<P: Decodable>: Decodable {
    struct Inner: Decodable { var payload: P }
    var event: Inner
}

/// A terminal error response from the daemon, as opposed to a lost connection.
public struct RPCError: Error, Decodable, Equatable, Sendable, LocalizedError {
    public var message: String
    public var code: String?
    /// More about some codes.
    public var data: JSONValue?

    public init(message: String, code: String? = nil, data: JSONValue? = nil) {
        self.message = message
        self.code = code
        self.data = data
    }

    enum CodingKeys: String, CodingKey { case message, code, data }

    /// The daemon does not have the method that was called.
    public var isUnknownMethod: Bool { message.hasPrefix("method not found") }

    public var errorDescription: String? { isUnknownMethod ? "This daemon is too old for this. Update it first." : Self.plain(message, code: code) }

    /// "plugin.install: bad_source: text" is the daemon naming a method and a code. The user reads the text.
    static func plain(_ message: String, code: String?) -> String {
        var text = Substring(message)
        if let colon = text.range(of: ": "), text[..<colon.lowerBound].contains("."), text[..<colon.lowerBound].allSatisfy({ $0.isASCII && ($0.isLetter || $0 == "." || $0 == "_") }) {
            text = text[colon.upperBound...]
            if let colon = text.range(of: ": ") {
                let word = text[..<colon.lowerBound]
                // Only the code that the daemon names itself: another word of that shape may be what the message is about.
                if let code, String(word) == code { text = text[colon.upperBound...] }
            }
        }
        return text.isEmpty ? message : String(text)
    }
}

public struct ConnectionClosedError: Error, Equatable, Sendable, LocalizedError {
    public var reason: String
    public init(reason: String) { self.reason = reason }
    public var errorDescription: String? { reason }
}

/// One event of a streaming call, still encoded.
public struct StreamEvent: Sendable {
    public let name: String
    let raw: Data

    public func decode<P: Decodable>(_ type: P.Type = P.self) throws -> P {
        try Wire.decoder().decode(ParamsBox<P>.self, from: raw).params
    }
}

/// One server-pushed notification (ADR-0005), still encoded.
public struct DaemonNotification: Sendable {
    public let topic: String
    public let seq: Int64
    let raw: Data

    public func decode<P: Decodable>(_ type: P.Type = P.self) throws -> P {
        try Wire.decoder().decode(NotificationBox<P>.self, from: raw).event.payload
    }

    /// The daemon dropped events for this connection: state has to be read again.
    public var meansRefetch: Bool { topic == "event.dropped" || topic == "resync" }
}

enum Wire {
    static func decoder() -> JSONDecoder {
        let d = JSONDecoder()
        d.dateDecodingStrategy = .custom { decoder in
            let c = try decoder.singleValueContainer()
            let text = try c.decode(String.self)
            guard let date = parseDate(text) else {
                throw DecodingError.dataCorruptedError(in: c, debugDescription: "not an RFC 3339 date: \(text)")
            }
            return date
        }
        return d
    }

    /// Go writes RFC 3339 with up to nine fractional digits, which the ISO 8601 formatters do not all accept, so the
    /// fraction is read by hand.
    static func parseDate(_ text: String) -> Date? {
        var base = text
        var fraction = 0.0
        if let dot = text.firstIndex(of: ".") {
            let digits = text[text.index(after: dot)...].prefix(while: \.isNumber)
            guard !digits.isEmpty else { return nil }
            fraction = Double("0." + digits) ?? 0
            base = String(text[..<dot]) + String(text[digits.endIndex...])
        }
        guard let whole = try? Date(base, strategy: .iso8601) else { return nil }
        return whole.addingTimeInterval(fraction)
    }
}
