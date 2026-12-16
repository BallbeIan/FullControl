import CryptoKit
import Foundation
import Security

/// Why talking to an agent failed.
enum AgentError: Error, LocalizedError, Equatable {
    case unreachable
    case unauthorized
    case certMismatch
    case streamUnsupported
    case other(String)

    var errorDescription: String? {
        switch self {
        case .unreachable: return "Can't reach the PC."
        case .unauthorized: return "The token was rejected."
        case .certMismatch: return "The PC's certificate has changed."
        case .streamUnsupported: return "This PC's agent has no live stream."
        case .other(let message): return message
        }
    }
}

struct AgentInfo: Equatable {
    var name: String
    var os: String
    var arch: String
    var agentVersion: String
    var uptimeSeconds: Int64
    var capabilities: Set<String>
    /// The PC's addresses as it sees them now (agent 1.15 and newer).
    var addresses: [String] = []
    /// Hardware addresses of the PC's network cards, for Wake-on-LAN (agent 1.17 and newer).
    var macs: [String] = []
}

func sha256Hex(_ data: Data) -> String { SHA256.hash(data: data).map { String(format: "%02x", $0) }.joined() }

/// Trusts exactly one certificate: the one whose SHA-256 fingerprint was stored with the PC (the agent's certificate is
/// self-signed, so the system's trust store is no use). With no expected fingerprint it accepts any certificate and only
/// records what it was, which is how a new PC's fingerprint is read before the user confirms it.
final class PinningDelegate: NSObject, URLSessionDelegate, URLSessionTaskDelegate {
    let expected: String?
    private let lock = NSLock()
    private var _seen: String?
    private var _mismatch = false

    init(expected: String?) { self.expected = expected?.lowercased() }

    var seen: String? { lock.lock(); defer { lock.unlock() }; return _seen }
    var mismatch: Bool { lock.lock(); defer { lock.unlock() }; return _mismatch }

    static func fingerprint(of trust: SecTrust) -> String? {
        guard let chain = SecTrustCopyCertificateChain(trust) as? [SecCertificate], let leaf = chain.first else { return nil }
        return sha256Hex(SecCertificateCopyData(leaf) as Data)
    }

    func evaluate(_ challenge: URLAuthenticationChallenge) -> (URLSession.AuthChallengeDisposition, URLCredential?) {
        guard challenge.protectionSpace.authenticationMethod == NSURLAuthenticationMethodServerTrust,
              let trust = challenge.protectionSpace.serverTrust,
              let fingerprint = Self.fingerprint(of: trust) else {
            return (.performDefaultHandling, nil)
        }
        lock.lock(); _seen = fingerprint; lock.unlock()
        if let expected, expected != fingerprint {
            lock.lock(); _mismatch = true; lock.unlock()
            return (.cancelAuthenticationChallenge, nil)
        }
        return (.useCredential, URLCredential(trust: trust))
    }

    func urlSession(_ session: URLSession, didReceive challenge: URLAuthenticationChallenge,
                    completionHandler: @escaping (URLSession.AuthChallengeDisposition, URLCredential?) -> Void) {
        let (disposition, credential) = evaluate(challenge)
        completionHandler(disposition, credential)
    }

    /// Never follow a redirect: the token must only ever go to the pinned PC.
    func urlSession(_ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse,
                    newRequest request: URLRequest, completionHandler: @escaping (URLRequest?) -> Void) {
        completionHandler(nil)
    }
}

/// How the acknowledgements of one stream went, for the Speed panel.
final class AckStats {
    private let lock = NSLock()
    private var _ok = 0, _failed = 0, _lastMs = 0
    private var _lastError: String?
    private var _agentStats: String?
    func record(ok: Bool, ms: Int, error: String? = nil, agentStats: String? = nil) {
        lock.lock(); defer { lock.unlock() }
        if ok { _ok += 1 } else { _failed += 1; _lastError = error }
        _lastMs = ms
        if let agentStats { _agentStats = agentStats }
    }
    var snapshot: (ok: Int, failed: Int, lastMs: Int, lastError: String?, agentStats: String?) {
        lock.lock(); defer { lock.unlock() }
        return (_ok, _failed, _lastMs, _lastError, _agentStats)
    }
}

/// What came back from a plain request.
struct Reply {
    let code: Int
    let data: Data
    let agentStats: String?
    var text: String { String(decoding: data, as: UTF8.self) }
}

struct LinkTest {
    var pingMs: Int
    var downloadKilobytes: Int
    var downloadMs: Int
    var bigKilobytes: Int
    var bigMs: Int
    private func mbit(_ kb: Int, _ ms: Int) -> Double { Double(kb) * 1024 * 8 / 1_000_000 / (Double(max(ms, 1)) / 1000) }
    var megabitsPerSecond: Double { mbit(downloadKilobytes, downloadMs) }
    var bigMegabitsPerSecond: Double { mbit(bigKilobytes, bigMs) }
}

/// Talks to the FullControl agent over HTTPS. Every request is pinned to the SHA-256 fingerprint stored with the PC.
final class AgentClient {
    private let timeout: TimeInterval
    private var sessions: [String: (URLSession, PinningDelegate)] = [:]
    private let lock = NSLock()

    init(timeout: TimeInterval = 4) { self.timeout = timeout }

    static func hostPart(_ host: String) -> String { host.contains(":") && !host.hasPrefix("[") ? "[\(host)]" : host }

    func url(_ host: String, _ port: Int, _ path: String) -> URL? { URL(string: "https://\(Self.hostPart(host)):\(port)\(path)") }

    private static func configuration() -> URLSessionConfiguration {
        let c = URLSessionConfiguration.ephemeral
        c.urlCache = nil
        c.requestCachePolicy = .reloadIgnoringLocalCacheData
        c.httpMaximumConnectionsPerHost = 4
        c.waitsForConnectivity = false
        return c
    }

    private func session(for fingerprint: String) -> (URLSession, PinningDelegate) {
        lock.lock(); defer { lock.unlock() }
        if let existing = sessions[fingerprint] { return existing }
        let delegate = PinningDelegate(expected: fingerprint)
        let made = (URLSession(configuration: Self.configuration(), delegate: delegate, delegateQueue: nil), delegate)
        sessions[fingerprint] = made
        return made
    }

    /// Maps a failed request to the right error.
    func mapped(_ error: Error, _ delegate: PinningDelegate?) -> AgentError {
        if let e = error as? AgentError { return e }
        if delegate?.mismatch == true { return .certMismatch }
        return .unreachable
    }

    /// Connects and returns the certificate's fingerprint. Sends no token (the request has no Authorization header), so nothing
    /// secret leaves the device before the user has confirmed the fingerprint.
    func fingerprintOf(host: String, port: Int) async throws -> String {
        let delegate = PinningDelegate(expected: nil)
        let session = URLSession(configuration: Self.configuration(), delegate: delegate, delegateQueue: nil)
        defer { session.invalidateAndCancel() }
        guard let url = url(host, port, "/ping") else { throw AgentError.unreachable }
        var request = URLRequest(url: url)
        request.timeoutInterval = timeout
        _ = try? await session.data(for: request) // the agent answers 401 without a token: only the handshake matters
        guard let seen = delegate.seen else { throw AgentError.unreachable }
        return seen
    }

    func call(_ pc: Pc, _ method: String, _ path: String, body: Data? = nil, timeout customTimeout: TimeInterval? = nil) async throws -> Reply {
        let (session, delegate) = session(for: pc.fingerprint)
        guard let url = url(pc.host, pc.port, path) else { throw AgentError.unreachable }
        var request = URLRequest(url: url)
        request.httpMethod = method
        request.timeoutInterval = customTimeout ?? timeout
        request.setValue("Bearer \(pc.token)", forHTTPHeaderField: "Authorization")
        if let body {
            request.httpBody = body
            request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        }
        do {
            let (data, response) = try await session.data(for: request)
            guard let http = response as? HTTPURLResponse else { throw AgentError.unreachable }
            if http.statusCode == 401 { throw AgentError.unauthorized }
            return Reply(code: http.statusCode, data: data, agentStats: http.value(forHTTPHeaderField: "X-FC-Stats"))
        } catch {
            throw mapped(error, delegate)
        }
    }

    /// `GET /info`.
    func info(_ pc: Pc) async throws -> AgentInfo {
        let reply = try await call(pc, "GET", "/info")
        guard reply.code == 200 else { throw AgentError.other("The PC answered with error \(reply.code)") }
        guard let json = try? JSONSerialization.jsonObject(with: reply.data) as? [String: Any] else {
            throw AgentError.other("The PC sent an unexpected reply")
        }
        return AgentInfo(
            name: json["name"] as? String ?? pc.host,
            os: json["os"] as? String ?? "",
            arch: json["arch"] as? String ?? "",
            agentVersion: json["agentVersion"] as? String ?? "",
            uptimeSeconds: (json["uptimeSeconds"] as? NSNumber)?.int64Value ?? -1,
            capabilities: Set((json["capabilities"] as? [String]) ?? []),
            addresses: (json["addresses"] as? [String]) ?? [],
            macs: (json["macs"] as? [String]) ?? []
        )
    }

    /// `POST /power/<action>`: lock, sleep, restart, shutdown. The agent answers first and acts a moment later.
    func power(_ pc: Pc, _ action: String) async throws {
        let reply = try await call(pc, "POST", "/power/\(action)")
        switch reply.code {
        case 200: return
        case 404: throw AgentError.other("This PC's agent doesn't know that action. Update the agent on the PC.")
        case 501: throw AgentError.other("This PC can't do that.")
        default: throw AgentError.other("The PC answered with error \(reply.code)")
        }
    }

    struct RunReply: Equatable {
        var output: String
        var exitCode: Int
        var timedOut: Bool
        var truncated: Bool
    }

    /// `POST /run`: runs a command on the PC with cmd.exe and returns what it printed.
    func run(_ pc: Pc, command: String, timeoutSeconds: Int = 30) async throws -> RunReply {
        let body = try JSONSerialization.data(withJSONObject: ["command": command, "timeoutSeconds": timeoutSeconds])
        let reply = try await call(pc, "POST", "/run", body: body, timeout: TimeInterval(timeoutSeconds + 5))
        switch reply.code {
        case 200: break
        case 400:
            let text = reply.text.trimmingCharacters(in: .whitespacesAndNewlines)
            throw AgentError.other(text.isEmpty ? "The PC didn't understand that command." : text)
        case 404: throw AgentError.other("This PC's agent doesn't know that. Update the agent on the PC.")
        case 501: throw AgentError.other("This PC can't run commands.")
        default: throw AgentError.other("The PC answered with error \(reply.code)")
        }
        guard let json = try? JSONSerialization.jsonObject(with: reply.data) as? [String: Any] else {
            throw AgentError.other("The PC sent an unexpected reply")
        }
        return RunReply(
            output: json["output"] as? String ?? "", exitCode: (json["exitCode"] as? NSNumber)?.intValue ?? 0,
            timedOut: json["timedOut"] as? Bool ?? false, truncated: json["truncated"] as? Bool ?? false
        )
    }

    /// `POST /input`: one click, scroll, key or text.
    func input(_ pc: Pc, _ event: [String: Any]) async throws {
        let body = try JSONSerialization.data(withJSONObject: event)
        let reply = try await call(pc, "POST", "/input", body: body)
        switch reply.code {
        case 200, 204: return
        case 404: throw AgentError.other("This PC's agent doesn't know that. Update the agent on the PC.")
        case 501: throw AgentError.other("This PC can't take input.")
        default: throw AgentError.other("The PC answered with error \(reply.code)")
        }
    }

    /// `GET /screen`: one JPEG picture (used when the agent is too old for the live stream).
    func screen(_ pc: Pc, width: Int, quality: Int = 70) async throws -> [UInt8] {
        let reply = try await call(pc, "GET", "/screen?width=\(width)&quality=\(quality)", timeout: 10)
        switch reply.code {
        case 200: return [UInt8](reply.data)
        case 404: throw AgentError.other("This PC's agent doesn't know that. Update the agent on the PC.")
        case 501: throw AgentError.other("This PC can't show its screen.")
        case 503:
            let text = reply.text.trimmingCharacters(in: .whitespacesAndNewlines)
            throw AgentError.other(text.isEmpty ? "The PC's screen isn't available right now." : text)
        default: throw AgentError.other("The PC answered with error \(reply.code)")
        }
    }

    /// Times a few tiny requests and two plain downloads over the same path the picture stream uses.
    func linkTest(_ pc: Pc) async throws -> LinkTest {
        var pings: [Int] = []
        for _ in 0..<5 {
            let started = Date()
            _ = try await call(pc, "GET", "/ping")
            pings.append(Int(Date().timeIntervalSince(started) * 1000))
        }
        func download(_ kb: Int) async throws -> (Int, Int) {
            let started = Date()
            let reply = try await call(pc, "GET", "/speedtest?kb=\(kb)", timeout: 60)
            if reply.code == 404 { throw AgentError.other("This PC's agent is too old for the speed test. Update it.") }
            guard reply.code == 200 else { throw AgentError.other("The speed test answered with error \(reply.code)") }
            return (reply.data.count / 1024, Int(Date().timeIntervalSince(started) * 1000))
        }
        let small = try await download(256)
        let big = (try? await download(3072)) ?? (0, 1)
        return LinkTest(pingMs: pings.sorted()[pings.count / 2], downloadKilobytes: small.0, downloadMs: small.1, bigKilobytes: big.0, bigMs: big.1)
    }

    /// Opens the live screen stream (agent 1.1 and newer).
    func openScreenStream(_ pc: Pc, width: Int, quality: Int = 92) async throws -> ScreenStream {
        let stream = ScreenStream(client: self, pc: pc)
        try await stream.open(width: width, quality: quality)
        return stream
    }
}

/// The live screen stream: length-prefixed messages (see FrameProtocol), acknowledged to the PC as they arrive so that it
/// never has more than a little in flight. Messages wait in a ScreenQueue, in which a whole picture replaces older messages.
final class ScreenStream: NSObject, URLSessionDataDelegate {
    private let client: AgentClient
    private let pc: Pc
    private var session: URLSession?
    private var task: URLSessionDataTask?
    private let pinning: PinningDelegate
    private let queue = ScreenQueue()
    private var buffer = Data()
    private var openContinuation: CheckedContinuation<Void, Error>?
    private let stateLock = NSLock()
    private var finished = false
    private var failure: Error?
    private(set) var streamId: String?
    private var received: Int64 = 0
    let acks = AckStats()
    private let signalStream: AsyncStream<Void>
    private let signal: AsyncStream<Void>.Continuation
    private var signalIterator: AsyncStream<Void>.Iterator

    // acknowledgements, coalesced: only the newest count is worth sending
    private var ackLatest: Int64 = 0
    private var ackSent: Int64 = 0
    private var ackBusy = false

    private static let maxMessage = 16 * 1024 * 1024

    /// Does the agent take acknowledgements (agent 1.2 and newer)?
    var acknowledged: Bool { streamId != nil }

    init(client: AgentClient, pc: Pc) {
        self.client = client
        self.pc = pc
        self.pinning = PinningDelegate(expected: pc.fingerprint)
        var continuation: AsyncStream<Void>.Continuation!
        self.signalStream = AsyncStream<Void>(bufferingPolicy: .bufferingNewest(1)) { continuation = $0 }
        self.signal = continuation
        self.signalIterator = signalStream.makeAsyncIterator()
        super.init()
    }

    func open(width: Int, quality: Int) async throws {
        guard let url = client.url(pc.host, pc.port, "/screen/stream?width=\(width)&quality=\(quality)&fps=30&ack=1&tiles=1&stamp=1") else {
            throw AgentError.unreachable
        }
        var request = URLRequest(url: url)
        request.timeoutInterval = 8 // an unchanged screen is sent again every 2 seconds, so 8 quiet seconds means the connection is dead
        request.setValue("Bearer \(pc.token)", forHTTPHeaderField: "Authorization")
        let configuration = URLSessionConfiguration.ephemeral
        configuration.urlCache = nil
        let session = URLSession(configuration: configuration, delegate: self, delegateQueue: nil)
        self.session = session
        try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<Void, Error>) in
            stateLock.lock(); openContinuation = continuation; stateLock.unlock()
            let task = session.dataTask(with: request)
            self.task = task
            task.resume()
        }
    }

    func close() {
        task?.cancel()
        session?.invalidateAndCancel()
        session = nil
        finish(nil)
    }

    private func finish(_ error: Error?) {
        stateLock.lock()
        if finished { stateLock.unlock(); return }
        finished = true
        failure = error
        let pending = openContinuation
        openContinuation = nil
        stateLock.unlock()
        pending?.resume(throwing: error ?? AgentError.unreachable)
        signal.yield(())
    }

    /// The next message, or nil if the PC ended the stream. Throws if the connection failed.
    func next() async throws -> [UInt8]? {
        while true {
            if let message = queue.pop() { return message }
            stateLock.lock(); let done = finished; let error = failure; stateLock.unlock()
            if done {
                if let error { throw (error as? AgentError) ?? AgentError.unreachable }
                return nil
            }
            _ = await signalIterator.next()
        }
    }

    // MARK: URLSessionDataDelegate

    func urlSession(_ session: URLSession, didReceive challenge: URLAuthenticationChallenge,
                    completionHandler: @escaping (URLSession.AuthChallengeDisposition, URLCredential?) -> Void) {
        let (disposition, credential) = pinning.evaluate(challenge)
        completionHandler(disposition, credential)
    }

    func urlSession(_ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse,
                    newRequest request: URLRequest, completionHandler: @escaping (URLRequest?) -> Void) {
        completionHandler(nil) // never follow a redirect: the token must only ever go to the pinned PC
    }

    func urlSession(_ session: URLSession, dataTask: URLSessionDataTask, didReceive response: URLResponse,
                    completionHandler: @escaping (URLSession.ResponseDisposition) -> Void) {
        let code = (response as? HTTPURLResponse)?.statusCode ?? 0
        guard code == 200 else {
            completionHandler(.cancel)
            switch code {
            case 401: finish(AgentError.unauthorized)
            case 404: finish(AgentError.streamUnsupported)
            case 501: finish(AgentError.other("This PC can't show its screen."))
            case 503: finish(AgentError.other("The PC's screen isn't available right now."))
            default: finish(AgentError.other("The PC answered with error \(code)"))
            }
            return
        }
        streamId = (response as? HTTPURLResponse)?.value(forHTTPHeaderField: "X-Stream-Id")
        stateLock.lock(); let pending = openContinuation; openContinuation = nil; stateLock.unlock()
        pending?.resume()
        completionHandler(.allow)
    }

    func urlSession(_ session: URLSession, dataTask: URLSessionDataTask, didReceive data: Data) {
        buffer.append(data)
        var pushed = false
        while buffer.count >= 4 {
            let start = buffer.startIndex
            let length = (Int(buffer[start]) << 24) | (Int(buffer[start + 1]) << 16) | (Int(buffer[start + 2]) << 8) | Int(buffer[start + 3])
            if length < 1 || length > Self.maxMessage {
                finish(AgentError.other("The PC sent a broken picture"))
                task?.cancel()
                return
            }
            if buffer.count < 4 + length { break }
            let message = [UInt8](buffer[(start + 4)..<(start + 4 + length)])
            buffer.removeSubrange(start..<(start + 4 + length))
            queue.push(message)
            received += 1
            acknowledge(received)
            pushed = true
        }
        if pushed { signal.yield(()) }
    }

    func urlSession(_ session: URLSession, task: URLSessionTask, didCompleteWithError error: Error?) {
        if let error {
            finish(pinning.mismatch ? AgentError.certMismatch : (error as? AgentError) ?? AgentError.unreachable)
        } else {
            finish(nil)
        }
    }

    // MARK: acknowledgements

    private func acknowledge(_ n: Int64) {
        guard streamId != nil else { return }
        stateLock.lock()
        ackLatest = n
        let start = !ackBusy
        if start { ackBusy = true }
        stateLock.unlock()
        if start { Task { await self.pumpAcks() } }
    }

    private func pumpAcks() async {
        guard let id = streamId else { return }
        while true {
            stateLock.lock()
            let n = ackLatest
            let done = n <= ackSent
            if done { ackBusy = false }
            stateLock.unlock()
            if done { return }
            let started = Date()
            do {
                let reply = try await client.call(pc, "POST", "/screen/ack?id=\(id.addingPercentEncoding(withAllowedCharacters: .urlQueryAllowed) ?? "")&n=\(n)")
                let ms = Int(Date().timeIntervalSince(started) * 1000)
                acks.record(ok: reply.code == 204, ms: ms, error: reply.code == 204 ? nil : "answer \(reply.code)", agentStats: reply.agentStats)
            } catch {
                acks.record(ok: false, ms: Int(Date().timeIntervalSince(started) * 1000), error: error.localizedDescription)
            }
            stateLock.lock(); ackSent = n; stateLock.unlock()
        }
    }
}
