import Foundation

/// High-level activity and sleep inhibition state matching the Go caffeine engine.
public enum CaffeineState: String, Codable, Sendable, Equatable {
    case idle = "IDLE"
    case active = "ACTIVE"
    case cooldown = "COOLDOWN"
    case override = "OVERRIDE"
    case waitingApproval = "WAITING_APPROVAL"
}

/// Serializable snapshot of an active or approval-pending agent lease.
public struct LeaseInfo: Codable, Sendable, Equatable {
    public let sessionID: String
    public let state: CaffeineState

    public init(sessionID: String, state: CaffeineState) {
        self.sessionID = sessionID
        self.state = state
    }

    enum CodingKeys: String, CodingKey {
        case sessionID = "session_id"
        case state
    }
}

/// Hardware safety circuit breaker status matching the Go daemon schema.
public struct CircuitBreakerStatus: Codable, Sendable, Equatable {
    public let tripped: Bool
    public let reason: String
    public let batteryTripped: Bool
    public let thermalTripped: Bool
    public let lidTripped: Bool
    public let ceilingTripped: Bool

    public init(
        tripped: Bool = false,
        reason: String = "",
        batteryTripped: Bool = false,
        thermalTripped: Bool = false,
        lidTripped: Bool = false,
        ceilingTripped: Bool = false
    ) {
        self.tripped = tripped
        self.reason = reason
        self.batteryTripped = batteryTripped
        self.thermalTripped = thermalTripped
        self.lidTripped = lidTripped
        self.ceilingTripped = ceilingTripped
    }

    enum CodingKeys: String, CodingKey {
        case tripped
        case reason
        case batteryTripped = "battery_tripped"
        case thermalTripped = "thermal_tripped"
        case lidTripped = "lid_tripped"
        case ceilingTripped = "ceiling_tripped"
    }

    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        tripped = try container.decodeIfPresent(Bool.self, forKey: .tripped) ?? false
        reason = try container.decodeIfPresent(String.self, forKey: .reason) ?? ""
        batteryTripped = try container.decodeIfPresent(Bool.self, forKey: .batteryTripped) ?? false
        thermalTripped = try container.decodeIfPresent(Bool.self, forKey: .thermalTripped) ?? false
        lidTripped = try container.decodeIfPresent(Bool.self, forKey: .lidTripped) ?? false
        ceilingTripped = try container.decodeIfPresent(Bool.self, forKey: .ceilingTripped) ?? false
    }

    /// Concise human-readable reason when a safety circuit breaker is tripped.
    public var breakerWarning: String {
        guard tripped else { return "" }
        if batteryTripped {
            return "Low battery threshold reached"
        }
        if thermalTripped {
            return "Thermal safety limit exceeded"
        }
        if lidTripped {
            return "Laptop lid closed"
        }
        if ceilingTripped {
            return "4h safety limit reached"
        }
        let trimmed = reason.trimmingCharacters(in: .whitespacesAndNewlines)
        if !trimmed.isEmpty {
            return trimmed
        }
        return "Hardware safety breaker tripped"
    }
}

/// Comprehensive snapshot of the caffeine daemon engine returned by `/status` and `/events`.
public struct EngineStatus: Codable, Sendable, Equatable {
    public let state: CaffeineState
    public let inhibited: Bool
    public let activeLeases: Int
    public let leases: [LeaseInfo]
    public let cooldownRemaining: Double
    public let overrideRemaining: Double
    public let overrideActive: Bool
    public let circuitBreakers: CircuitBreakerStatus

    public static let idle = EngineStatus()

    public init(
        state: CaffeineState = .idle,
        inhibited: Bool = false,
        activeLeases: Int = 0,
        leases: [LeaseInfo] = [],
        cooldownRemaining: Double = 0,
        overrideRemaining: Double = 0,
        overrideActive: Bool = false,
        circuitBreakers: CircuitBreakerStatus = CircuitBreakerStatus()
    ) {
        self.state = state
        self.inhibited = inhibited
        self.activeLeases = activeLeases
        self.leases = leases
        self.cooldownRemaining = cooldownRemaining
        self.overrideRemaining = overrideRemaining
        self.overrideActive = overrideActive
        self.circuitBreakers = circuitBreakers
    }

    enum CodingKeys: String, CodingKey {
        case state
        case inhibited
        case activeLeases = "active_leases"
        case leases
        case cooldownRemaining = "cooldown_remaining"
        case overrideRemaining = "override_remaining"
        case overrideActive = "override_active"
        case circuitBreakers = "circuit_breakers"
    }

    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        state = try container.decodeIfPresent(CaffeineState.self, forKey: .state) ?? .idle
        inhibited = try container.decodeIfPresent(Bool.self, forKey: .inhibited) ?? false
        activeLeases = try container.decodeIfPresent(Int.self, forKey: .activeLeases) ?? 0
        leases = try container.decodeIfPresent([LeaseInfo].self, forKey: .leases) ?? []
        cooldownRemaining = try container.decodeIfPresent(Double.self, forKey: .cooldownRemaining) ?? 0
        overrideRemaining = try container.decodeIfPresent(Double.self, forKey: .overrideRemaining) ?? 0
        overrideActive = try container.decodeIfPresent(Bool.self, forKey: .overrideActive) ?? false
        circuitBreakers = try container.decodeIfPresent(CircuitBreakerStatus.self, forKey: .circuitBreakers) ?? CircuitBreakerStatus()
    }

    /// True when sleep inhibition is active and no safety breaker is tripped.
    public var isActiveState: Bool {
        !circuitBreakers.tripped && state != .idle
    }

    /// Concise human-readable reason when a safety circuit breaker is tripped.
    public var breakerWarning: String {
        circuitBreakers.breakerWarning
    }

    /// Whether a manual override or cooldown lock can currently be released.
    public func canReleaseLock(offline: Bool) -> Bool {
        !offline && !circuitBreakers.tripped && (overrideActive || state == .cooldown || inhibited)
    }

    /// Primary status heading (`"Active"`, `"Inactive"`, or `"Offline"`).
    public func statusHeading(offline: Bool) -> String {
        if offline {
            return "Offline"
        }
        return isActiveState ? "Active" : "Inactive"
    }

    /// Concise status subtitle without exposing thread/session IDs or routine telemetry.
    public func statusSubtitle(offline: Bool) -> String {
        if offline {
            return ""
        }
        if circuitBreakers.tripped {
            return "Disabled: \(circuitBreakers.breakerWarning)"
        }

        switch state {
        case .active:
            let count = activeThreadCount
            if count <= 1 {
                return "1 active thread"
            }
            return "\(count) active threads"

        case .cooldown:
            if cooldownRemaining > 0 {
                return "Cooldown (\(Self.formatRemainingSeconds(cooldownRemaining)))"
            }
            return "Cooldown"

        case .override:
            let durationPart = overrideRemaining >= 0
                ? Self.formatRemainingSeconds(overrideRemaining)
                : "Indefinite"
            let count = activeThreadCount
            if count > 0 {
                return "Manual override (\(durationPart) · \(Self.formatThreadCount(count)))"
            }
            return "Manual override (\(durationPart))"

        case .waitingApproval:
            return "Awaiting approval (\(Self.formatThreadCount(activeThreadCount)))"

        case .idle:
            return ""
        }
    }

    private var activeThreadCount: Int {
        activeLeases > 0 ? activeLeases : leases.count
    }

    private static func formatThreadCount(_ count: Int) -> String {
        count == 1 ? "1 thread" : "\(count) threads"
    }

    static func formatRemainingSeconds(_ seconds: Double) -> String {
        let total = Int(ceil(seconds))
        if total < 0 {
            return "0s"
        }
        if total < 60 {
            return "\(total)s"
        }
        let minutes = total / 60
        let remainingSeconds = total % 60
        if minutes < 60 {
            if remainingSeconds == 0 {
                return "\(minutes)m"
            }
            return "\(minutes)m\(remainingSeconds)s"
        }
        let hours = minutes / 60
        let remainingMinutes = minutes % 60
        if remainingMinutes == 0 {
            return "\(hours)h"
        }
        return "\(hours)h\(remainingMinutes)m"
    }
}
