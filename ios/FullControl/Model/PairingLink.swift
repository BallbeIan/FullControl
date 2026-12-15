import Foundation

/// What the agent's QR code holds, in one line of capitals: `FC1/<token>/<certificate fingerprint>/<port>/<address>[/<address>...]`.
/// The phone or iPad reads it straight off the PC's screen, so the certificate fingerprint can be trusted without comparing it by eye.
struct PairingLink: Equatable {
    let hosts: [String]
    let port: Int
    let token: String
    let fingerprint: String

    /// Returns nil for anything that is not a valid FullControl pairing code.
    static func parse(_ text: String) -> PairingLink? {
        let parts = text.trimmingCharacters(in: .whitespacesAndNewlines)
            .split(separator: "/", omittingEmptySubsequences: false).map(String.init)
        guard parts.count >= 5, parts[0].uppercased() == "FC1" else { return nil }
        let token = parts[1]
        let fingerprint = parts[2]
        guard let port = Int(parts[3]), (1...65535).contains(port) else { return nil }
        let hosts = Array(parts.dropFirst(4))
        guard isHex64(token), isHex64(fingerprint), !hosts.isEmpty, hosts.allSatisfy(isHost) else { return nil }
        // The agent writes everything in capitals; the token and fingerprint are hex, and addresses are not case sensitive.
        return PairingLink(hosts: hosts.map { $0.lowercased() }, port: port, token: token.lowercased(), fingerprint: fingerprint.lowercased())
    }

    private static func isHex64(_ s: String) -> Bool {
        s.count == 64 && s.allSatisfy { $0.isASCII && $0.isHexDigit }
    }

    private static func isHost(_ s: String) -> Bool {
        !s.isEmpty && s.count <= 253 && s.allSatisfy { $0.isASCII && ($0.isLetter || $0.isNumber || $0 == "." || $0 == "-") }
    }
}
