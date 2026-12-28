import Combine
import Foundation

/// Observable client managing the loopback HTTP + SSE connection to the `agentkit caffeine` daemon.
@MainActor
public final class CaffeineStore: ObservableObject {
    public static let defaultPort = 18820
    private static let initialReconnectDelay: TimeInterval = 1.0
    private static let maxReconnectDelay: TimeInterval = 15.0

    public let baseURL: URL

    @Published public private(set) var status: EngineStatus = .idle
    @Published public private(set) var offline: Bool = true
    @Published public private(set) var lastError: String?

    private let session: URLSession
    private let decoder = JSONDecoder()
    private let encoder = JSONEncoder()
    private var streamTask: Task<Void, Never>?
    private var reconnectDelay: TimeInterval = CaffeineStore.initialReconnectDelay

    public init(
        baseURL: URL = CaffeineStore.resolveBaseURL(),
        session: URLSession = .shared,
        autoStart: Bool = false
    ) {
        self.baseURL = baseURL
        self.session = session
        if autoStart {
            Task { @MainActor [weak self] in
                self?.start()
            }
        }
    }

    deinit {
        streamTask?.cancel()
    }

    /// Resolves the daemon base URL, honoring `AGENTKIT_CAFFEINE_PORT` when valid.
    public static func resolveBaseURL(
        environment: [String: String] = ProcessInfo.processInfo.environment
    ) -> URL {
        let port: Int
        if let rawPort = environment["AGENTKIT_CAFFEINE_PORT"]?.trimmingCharacters(in: .whitespacesAndNewlines),
           let parsed = Int(rawPort),
           (1...65535).contains(parsed) {
            port = parsed
        } else {
            port = defaultPort
        }
        return URL(string: "http://127.0.0.1:\(port)")!
    }

    /// Starts the initial `/status` fetch and persistent `/events` SSE stream with exponential backoff.
    public func start() {
        guard streamTask == nil else { return }
        streamTask = Task { [weak self] in
            await self?.runSubscriptionLoop()
        }
    }

    /// Stops the background SSE subscription task.
    public func stop() {
        streamTask?.cancel()
        streamTask = nil
    }

    /// Enables or disables the manual sleep inhibition override (`POST /override`).
    public func setOverride(enabled: Bool, duration: String) async {
        struct OverrideRequest: Encodable {
            let enabled: Bool
            let duration: String
        }

        let payload = OverrideRequest(enabled: enabled, duration: duration)
        do {
            let body = try encoder.encode(payload)
            let updated = try await postAction(path: "override", body: body)
            status = updated
            offline = false
            lastError = nil
        } catch is CancellationError {
            return
        } catch {
            handleActionError(error)
        }
    }

    /// Cancels any active manual override or anti-flapping cooldown (`POST /cancel`).
    public func releaseLock() async {
        do {
            let updated = try await postAction(path: "cancel", body: nil)
            status = updated
            offline = false
            lastError = nil
        } catch is CancellationError {
            return
        } catch {
            handleActionError(error)
        }
    }

    private func runSubscriptionLoop() async {
        reconnectDelay = Self.initialReconnectDelay

        while !Task.isCancelled {
            if let snapshot = try? await fetchStatus() {
                status = snapshot
                offline = false
                lastError = nil
                reconnectDelay = Self.initialReconnectDelay
            }

            do {
                try await streamEvents { [weak self] incoming in
                    guard let self else { return }
                    self.status = incoming
                    self.offline = false
                    self.lastError = nil
                    self.reconnectDelay = Self.initialReconnectDelay
                }
            } catch is CancellationError {
                return
            } catch {
                if Task.isCancelled { return }
                offline = true
                lastError = error.localizedDescription
            }

            if Task.isCancelled { return }
            offline = true

            do {
                let nanoseconds = UInt64(reconnectDelay * 1_000_000_000)
                try await Task.sleep(nanoseconds: nanoseconds)
            } catch {
                return
            }

            reconnectDelay = min(reconnectDelay * 2.0, Self.maxReconnectDelay)
        }
    }

    private func fetchStatus() async throws -> EngineStatus {
        let url = baseURL.appendingPathComponent("status")
        var request = URLRequest(url: url)
        request.httpMethod = "GET"
        request.timeoutInterval = 3.0

        let (data, response) = try await session.data(for: request)
        guard let httpResponse = response as? HTTPURLResponse else {
            throw CaffeineStoreError.invalidResponse
        }
        guard (200...299).contains(httpResponse.statusCode) else {
            throw CaffeineStoreError.httpError(statusCode: httpResponse.statusCode)
        }
        return try decoder.decode(EngineStatus.self, from: data)
    }

    private func streamEvents(onStatus: @escaping (EngineStatus) -> Void) async throws {
        let url = baseURL.appendingPathComponent("events")
        var request = URLRequest(url: url)
        request.httpMethod = "GET"
        request.setValue("text/event-stream", forHTTPHeaderField: "Accept")
        request.timeoutInterval = 300.0

        let (bytes, response) = try await session.bytes(for: request)
        guard let httpResponse = response as? HTTPURLResponse else {
            throw CaffeineStoreError.invalidResponse
        }
        guard (200...299).contains(httpResponse.statusCode) else {
            throw CaffeineStoreError.httpError(statusCode: httpResponse.statusCode)
        }

        // Read raw UTF-8 lines directly from bytes so empty lines (`\n\n`) that delimit SSE events are preserved.
        var lineBuffer: [UInt8] = []
        var dataLines: [String] = []

        func dispatchEvent() {
            guard !dataLines.isEmpty else { return }
            let payload = dataLines.joined(separator: "\n")
            dataLines.removeAll(keepingCapacity: true)
            if let data = payload.data(using: .utf8),
               let decoded = try? decoder.decode(EngineStatus.self, from: data) {
                onStatus(decoded)
            }
        }

        for try await byte in bytes {
            if Task.isCancelled {
                throw CancellationError()
            }

            if byte == 0x0A {
                if lineBuffer.last == 0x0D {
                    lineBuffer.removeLast()
                }
                let line = String(decoding: lineBuffer, as: UTF8.self)
                lineBuffer.removeAll(keepingCapacity: true)

                if line.isEmpty {
                    dispatchEvent()
                } else if line.hasPrefix(":") {
                    continue
                } else if line.hasPrefix("data:") {
                    var value = String(line.dropFirst(5))
                    if value.hasPrefix(" ") {
                        value.removeFirst()
                    }
                    dataLines.append(value)
                }
            } else {
                lineBuffer.append(byte)
            }
        }

        dispatchEvent()
        throw CaffeineStoreError.streamEnded
    }

    private func postAction(path: String, body: Data?) async throws -> EngineStatus {
        let url = baseURL.appendingPathComponent(path)
        var request = URLRequest(url: url)
        request.httpMethod = "POST"
        request.timeoutInterval = 3.0
        if let body {
            request.setValue("application/json", forHTTPHeaderField: "Content-Type")
            request.httpBody = body
        }

        let (data, response) = try await session.data(for: request)
        guard let httpResponse = response as? HTTPURLResponse else {
            throw CaffeineStoreError.invalidResponse
        }
        guard (200...299).contains(httpResponse.statusCode) else {
            throw CaffeineStoreError.httpError(statusCode: httpResponse.statusCode)
        }
        return try decoder.decode(EngineStatus.self, from: data)
    }

    private func handleActionError(_ error: Error) {
        lastError = error.localizedDescription
        if error is URLError {
            offline = true
        }
    }
}

private enum CaffeineStoreError: LocalizedError {
    case invalidResponse
    case httpError(statusCode: Int)
    case streamEnded

    var errorDescription: String? {
        switch self {
        case .invalidResponse:
            return "Invalid response from caffeine daemon."
        case .httpError(let statusCode):
            return "Caffeine daemon returned HTTP \(statusCode)."
        case .streamEnded:
            return "Caffeine event stream disconnected."
        }
    }
}
