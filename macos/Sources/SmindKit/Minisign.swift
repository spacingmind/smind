import Foundation
#if canImport(CryptoKit)
import CryptoKit
#endif

/// Checks the signatures of sMind's releases: minisign's format, with the key that the desktop app's updater trusts too.
public struct Minisign: Sendable {
    public struct Failure: LocalizedError, Equatable {
        public var errorDescription: String?
    }

    static let refused = Failure(errorDescription: "The download is not signed by sMind’s release key, so it was thrown away.")

    let keyID: Data
    let key: Data

    /// The key file's text, itself in base64 as Tauri keeps it.
    public init?(tauriKey: String) {
        guard let file = Data(base64Encoded: tauriKey).map({ String(decoding: $0, as: UTF8.self) }), let line = file.textLines.dropFirst().first,
              let bytes = Data(base64Encoded: line.trimmingCharacters(in: .whitespaces)), bytes.count == 42, bytes.prefix(2) == Data("Ed".utf8) else { return nil }
        keyID = bytes.dropFirst(2).prefix(8)
        key = Data(bytes.suffix(32))
    }

    /// Returns the signed comment, which names the file and the version. `verify` is Ed25519.
    func comment(
        of signature: String, over message: Data, verify: (_ signature: Data, _ message: Data, _ key: Data) -> Bool = Self.ed25519
    ) throws -> String {
        guard let file = Data(base64Encoded: signature.trimmingCharacters(in: .whitespacesAndNewlines)).map({ String(decoding: $0, as: UTF8.self) }) else { throw Self.refused }
        let lines = file.textLines
        let mark = "trusted comment: "
        // "ED" signs a hash of the message. The older kind signs the message itself and is not used here.
        guard lines.count >= 4, let bytes = Data(base64Encoded: String(lines[1])), bytes.count == 74, bytes.prefix(2) == Data("ED".utf8),
              bytes.dropFirst(2).prefix(8) == keyID, lines[2].hasPrefix(mark), let outer = Data(base64Encoded: String(lines[3])) else { throw Self.refused }
        let inner = Data(bytes.suffix(64)), comment = String(lines[2].dropFirst(mark.count))
        guard verify(inner, Blake2b.hash(message), key), verify(outer, inner + Data(comment.utf8), key) else { throw Self.refused }
        return comment
    }

    static func ed25519(_ signature: Data, _ message: Data, _ key: Data) -> Bool {
        #if canImport(CryptoKit)
        (try? Curve25519.Signing.PublicKey(rawRepresentation: key))?.isValidSignature(signature, for: message) ?? false
        #else
        false
        #endif
    }

    /// Checks a release file, and that it is the version it was offered as. Without that an old, signed one could be passed
    /// off as new.
    public func check(_ message: Data, signature: String, version: String) throws { try check(message, signature, version, Self.ed25519) }

    func check(_ message: Data, _ signature: String, _ version: String, _ verify: (Data, Data, Data) -> Bool) throws {
        let fields = try comment(of: signature, over: message, verify: verify).split(separator: "\t")
        guard fields.contains(where: { $0 == "version:\(version)" }) else { throw Self.refused }
    }
}

/// BLAKE2b with 64 bytes and no key (RFC 7693), which the system does not have.
enum Blake2b {
    private static let start: [UInt64] = [
        0x6a09e667f3bcc908, 0xbb67ae8584caa73b, 0x3c6ef372fe94f82b, 0xa54ff53a5f1d36f1,
        0x510e527fade682d1, 0x9b05688c2b3e6c1f, 0x1f83d9abfb41bd6b, 0x5be0cd19137e2179,
    ]
    private static let order: [[Int]] = [
        [0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15], [14, 10, 4, 8, 9, 15, 13, 6, 1, 12, 0, 2, 11, 7, 5, 3],
        [11, 8, 12, 0, 5, 2, 15, 13, 10, 14, 3, 6, 7, 1, 9, 4], [7, 9, 3, 1, 13, 12, 11, 14, 2, 6, 5, 10, 4, 0, 15, 8],
        [9, 0, 5, 7, 2, 4, 10, 15, 14, 1, 11, 12, 6, 8, 3, 13], [2, 12, 6, 10, 0, 11, 8, 3, 4, 13, 7, 5, 15, 14, 1, 9],
        [12, 5, 1, 15, 14, 13, 4, 10, 0, 7, 6, 3, 9, 2, 8, 11], [13, 11, 7, 14, 12, 1, 3, 9, 5, 0, 15, 4, 8, 6, 2, 10],
        [6, 15, 14, 9, 11, 3, 0, 8, 12, 2, 13, 7, 1, 4, 10, 5], [10, 2, 8, 4, 7, 6, 1, 5, 15, 11, 9, 14, 3, 12, 13, 0],
    ]

    static func hash(_ message: Data) -> Data {
        var state = start
        state[0] ^= 0x0101_0040
        message.withUnsafeBytes { (bytes: UnsafeRawBufferPointer) in
            var block = [UInt64](repeating: 0, count: 16)
            var work = [UInt64](repeating: 0, count: 16)
            var at = 0
            repeat {
                let size = min(128, bytes.count - at)
                for word in 0..<16 {
                    var value: UInt64 = 0
                    let from = at + word * 8
                    if word * 8 + 8 <= size {
                        value = UInt64(littleEndian: bytes.loadUnaligned(fromByteOffset: from, as: UInt64.self))
                    } else {
                        for byte in 0..<8 where word * 8 + byte < size { value |= UInt64(bytes[from + byte]) << (8 * UInt64(byte)) }
                    }
                    block[word] = value
                }
                at += size
                compress(&state, &work, block, count: UInt64(at), isLast: at == bytes.count)
            } while at < bytes.count
        }
        return state.reduce(into: Data(capacity: 64)) { data, word in withUnsafeBytes(of: word.littleEndian) { data.append(contentsOf: $0) } }
    }

    private static func compress(_ state: inout [UInt64], _ v: inout [UInt64], _ m: [UInt64], count: UInt64, isLast: Bool) {
        state.withUnsafeMutableBufferPointer { state in
            v.withUnsafeMutableBufferPointer { v in
                m.withUnsafeBufferPointer { m in
                    for i in 0..<8 { (v[i], v[i + 8]) = (state[i], start[i]) }
                    v[12] ^= count
                    if isLast { v[14] = ~v[14] }
                    func turn(_ x: UInt64, _ n: UInt64) -> UInt64 { x >> n | x << (64 - n) }
                    func mix(_ a: Int, _ b: Int, _ c: Int, _ d: Int, _ x: UInt64, _ y: UInt64) {
                        v[a] = v[a] &+ v[b] &+ x
                        v[d] = turn(v[d] ^ v[a], 32)
                        v[c] = v[c] &+ v[d]
                        v[b] = turn(v[b] ^ v[c], 24)
                        v[a] = v[a] &+ v[b] &+ y
                        v[d] = turn(v[d] ^ v[a], 16)
                        v[c] = v[c] &+ v[d]
                        v[b] = turn(v[b] ^ v[c], 63)
                    }
                    for round in 0..<12 {
                        order[round % 10].withUnsafeBufferPointer { s in
                            mix(0, 4, 8, 12, m[s[0]], m[s[1]])
                            mix(1, 5, 9, 13, m[s[2]], m[s[3]])
                            mix(2, 6, 10, 14, m[s[4]], m[s[5]])
                            mix(3, 7, 11, 15, m[s[6]], m[s[7]])
                            mix(0, 5, 10, 15, m[s[8]], m[s[9]])
                            mix(1, 6, 11, 12, m[s[10]], m[s[11]])
                            mix(2, 7, 8, 13, m[s[12]], m[s[13]])
                            mix(3, 4, 9, 14, m[s[14]], m[s[15]])
                        }
                    }
                    for i in 0..<8 { state[i] ^= v[i] ^ v[i + 8] }
                }
            }
        }
    }
}
