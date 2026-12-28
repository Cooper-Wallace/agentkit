import Foundation
import XCTest
@testable import AgentKitCaffeine

final class CaffeineModelsTests: XCTestCase {
    func testDecodesGoEngineStatusPayload() throws {
        let json = """
        {
          "state": "ACTIVE",
          "inhibited": true,
          "active_leases": 2,
          "leases": [
            {
              "session_id": "sess-secret-alpha-123",
              "agent_name": "argon",
              "task": "refactor-core",
              "pid": 4242,
              "state": "ACTIVE",
              "start_time": "2026-12-11T02:00:00Z",
              "last_active_time": "2026-12-11T02:05:00Z"
            },
            {
              "session_id": "sess-secret-beta-456",
              "state": "ACTIVE"
            }
          ],
          "cooldown_remaining": 0,
          "override_remaining": 0,
          "override_active": false,
          "hardware": {
            "battery_percent": 82.5,
            "battery_charging": false,
            "has_battery": true,
            "cpu_temp_c": 61.0,
            "lid_closed": false,
            "has_lid": true
          },
          "circuit_breakers": {
            "tripped": false,
            "battery_tripped": false,
            "thermal_tripped": false,
            "lid_tripped": false,
            "ceiling_tripped": false
          }
        }
        """

        let data = try XCTUnwrap(json.data(using: .utf8))
        let status = try JSONDecoder().decode(EngineStatus.self, from: data)

        XCTAssertEqual(status.state, .active)
        XCTAssertTrue(status.inhibited)
        XCTAssertEqual(status.activeLeases, 2)
        XCTAssertEqual(status.leases.count, 2)
        XCTAssertEqual(status.leases[0].sessionID, "sess-secret-alpha-123")
        XCTAssertEqual(status.leases[1].sessionID, "sess-secret-beta-456")
        XCTAssertFalse(status.overrideActive)
        XCTAssertFalse(status.circuitBreakers.tripped)
        XCTAssertEqual(status.circuitBreakers.reason, "")
        XCTAssertTrue(status.isActiveState)

        let heading = status.statusHeading(offline: false)
        let subtitle = status.statusSubtitle(offline: false)
        XCTAssertEqual(heading, "Active")
        XCTAssertEqual(subtitle, "2 active threads")
        XCTAssertFalse(subtitle.contains("sess-secret-alpha-123"))
        XCTAssertFalse(subtitle.contains("sess-secret-beta-456"))
    }

    func testDecodesNullLeasesGracefully() throws {
        let json = """
        {
          "state": "IDLE",
          "inhibited": false,
          "active_leases": 0,
          "leases": null,
          "cooldown_remaining": 0,
          "override_remaining": 0,
          "override_active": false,
          "circuit_breakers": {
            "tripped": false,
            "battery_tripped": false,
            "thermal_tripped": false,
            "lid_tripped": false,
            "ceiling_tripped": false
          }
        }
        """

        let data = try XCTUnwrap(json.data(using: .utf8))
        let status = try JSONDecoder().decode(EngineStatus.self, from: data)

        XCTAssertEqual(status.state, .idle)
        XCTAssertTrue(status.leases.isEmpty)
        XCTAssertFalse(status.isActiveState)
        XCTAssertEqual(status.statusHeading(offline: false), "Inactive")
        XCTAssertEqual(status.statusSubtitle(offline: false), "")
    }

    func testStatusFormattingAllStatesAndNoSessionIDs() {
        // IDLE
        let idle = EngineStatus.idle
        XCTAssertEqual(idle.statusHeading(offline: false), "Inactive")
        XCTAssertEqual(idle.statusSubtitle(offline: false), "")
        XCTAssertFalse(idle.isActiveState)
        XCTAssertFalse(idle.canReleaseLock(offline: false))

        // ACTIVE (1 thread)
        let activeOne = EngineStatus(
            state: .active,
            inhibited: true,
            activeLeases: 1,
            leases: [LeaseInfo(sessionID: "thread-uuid-1111", state: .active)]
        )
        XCTAssertEqual(activeOne.statusHeading(offline: false), "Active")
        XCTAssertEqual(activeOne.statusSubtitle(offline: false), "1 active thread")
        XCTAssertFalse(activeOne.statusSubtitle(offline: false).contains("thread-uuid-1111"))
        XCTAssertTrue(activeOne.isActiveState)

        // ACTIVE (2 threads)
        let activeTwo = EngineStatus(
            state: .active,
            inhibited: true,
            activeLeases: 2,
            leases: [
                LeaseInfo(sessionID: "thread-uuid-1111", state: .active),
                LeaseInfo(sessionID: "thread-uuid-2222", state: .active)
            ]
        )
        XCTAssertEqual(activeTwo.statusHeading(offline: false), "Active")
        XCTAssertEqual(activeTwo.statusSubtitle(offline: false), "2 active threads")

        // COOLDOWN
        let cooldown = EngineStatus(
            state: .cooldown,
            inhibited: true,
            cooldownRemaining: 31.4
        )
        XCTAssertEqual(cooldown.statusHeading(offline: false), "Active")
        XCTAssertEqual(cooldown.statusSubtitle(offline: false), "Cooldown (32s)")
        XCTAssertTrue(cooldown.canReleaseLock(offline: false))

        // OVERRIDE (timed 45m)
        let overrideTimed = EngineStatus(
            state: .override,
            inhibited: true,
            overrideRemaining: 2700,
            overrideActive: true
        )
        XCTAssertEqual(overrideTimed.statusHeading(offline: false), "Active")
        XCTAssertEqual(overrideTimed.statusSubtitle(offline: false), "Manual override (45m)")
        XCTAssertTrue(overrideTimed.canReleaseLock(offline: false))

        // OVERRIDE (indefinite)
        let overrideIndef = EngineStatus(
            state: .override,
            inhibited: true,
            overrideRemaining: -1,
            overrideActive: true
        )
        XCTAssertEqual(overrideIndef.statusHeading(offline: false), "Active")
        XCTAssertEqual(overrideIndef.statusSubtitle(offline: false), "Manual override (Indefinite)")

        // WAITING_APPROVAL
        let waiting = EngineStatus(
            state: .waitingApproval,
            inhibited: true,
            activeLeases: 0,
            leases: [LeaseInfo(sessionID: "approval-sess-999", state: .waitingApproval)]
        )
        XCTAssertEqual(waiting.statusHeading(offline: false), "Active")
        XCTAssertEqual(waiting.statusSubtitle(offline: false), "Awaiting approval (1 thread)")
        XCTAssertFalse(waiting.statusSubtitle(offline: false).contains("approval-sess-999"))

        // OFFLINE
        XCTAssertEqual(activeOne.statusHeading(offline: true), "Offline")
        XCTAssertEqual(activeOne.statusSubtitle(offline: true), "")
        XCTAssertFalse(activeOne.canReleaseLock(offline: true))
    }

    func testCircuitBreakerFormattingAndTrippedPrecedence() {
        let batteryTripped = EngineStatus(
            state: .active,
            inhibited: false,
            activeLeases: 1,
            leases: [LeaseInfo(sessionID: "sess-blocked", state: .active)],
            circuitBreakers: CircuitBreakerStatus(
                tripped: true,
                reason: "battery at 8%",
                batteryTripped: true
            )
        )

        XCTAssertFalse(batteryTripped.isActiveState)
        XCTAssertFalse(batteryTripped.canReleaseLock(offline: false))
        XCTAssertEqual(batteryTripped.breakerWarning, "Low battery threshold reached")
        XCTAssertEqual(batteryTripped.statusHeading(offline: false), "Inactive")
        XCTAssertEqual(batteryTripped.statusSubtitle(offline: false), "Disabled: Low battery threshold reached")
        XCTAssertFalse(batteryTripped.statusSubtitle(offline: false).contains("sess-blocked"))

        let thermal = CircuitBreakerStatus(tripped: true, thermalTripped: true)
        XCTAssertEqual(thermal.breakerWarning, "Thermal safety limit exceeded")

        let lid = CircuitBreakerStatus(tripped: true, lidTripped: true)
        XCTAssertEqual(lid.breakerWarning, "Laptop lid closed")

        let ceiling = CircuitBreakerStatus(tripped: true, ceilingTripped: true)
        XCTAssertEqual(ceiling.breakerWarning, "4h safety limit reached")

        let custom = CircuitBreakerStatus(tripped: true, reason: "Custom breaker trip")
        XCTAssertEqual(custom.breakerWarning, "Custom breaker trip")
    }

    @MainActor
    func testResolveBaseURLHonorsEnvironmentPort() {
        let defaultURL = CaffeineStore.resolveBaseURL(environment: [:])
        XCTAssertEqual(defaultURL.absoluteString, "http://127.0.0.1:18820")

        let customURL = CaffeineStore.resolveBaseURL(environment: ["AGENTKIT_CAFFEINE_PORT": "19999"])
        XCTAssertEqual(customURL.absoluteString, "http://127.0.0.1:19999")

        let invalidURL = CaffeineStore.resolveBaseURL(environment: ["AGENTKIT_CAFFEINE_PORT": "not-a-port"])
        XCTAssertEqual(invalidURL.absoluteString, "http://127.0.0.1:18820")
    }
}
