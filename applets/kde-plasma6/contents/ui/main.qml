import QtQuick

import org.kde.plasma.core as PlasmaCore
import org.kde.plasma.plasmoid

PlasmoidItem {
    id: root

    property string engineState: "IDLE"
    property bool inhibited: false
    property int activeLeases: 0
    property int totalLeases: 0
    property real cooldownRemaining: 0
    property real overrideRemaining: 0
    property bool overrideActive: false
    property bool breakerTripped: false
    property string breakerReason: ""
    property bool offline: true
    property bool _pollInFlight: false

    readonly property string daemonHost: {
        const h = Plasmoid.configuration.daemonHost;
        return (h && String(h).trim() !== "") ? String(h).trim() : "127.0.0.1";
    }
    readonly property int daemonPort: {
        const p = Plasmoid.configuration.daemonPort;
        return (p && p > 0) ? p : 18820;
    }
    readonly property string baseUrl: "http://" + daemonHost + ":" + daemonPort

    readonly property bool isActiveState: {
        return !offline && !breakerTripped && (
            engineState === "ACTIVE" ||
            engineState === "COOLDOWN" ||
            engineState === "OVERRIDE" ||
            engineState === "WAITING_APPROVAL"
        );
    }

    readonly property bool canRelease: {
        return !offline && !breakerTripped && (
            overrideActive ||
            engineState === "COOLDOWN" ||
            inhibited
        );
    }

    readonly property string enableSource: computeEnableSource()

    readonly property string statusSubtitle: {
        if (offline) {
            return i18n("Offline");
        }
        if (breakerTripped) {
            return i18n("Disabled");
        }
        if (isActiveState) {
            return enableSource !== "" ? i18n("Active · %1", enableSource) : i18n("Active");
        }
        return i18n("Inactive");
    }

    readonly property string tooltipMain: {
        if (offline) {
            return i18n("AgentKit Caffeine · Offline");
        }
        if (isActiveState) {
            return i18n("AgentKit Caffeine · Active");
        }
        return i18n("AgentKit Caffeine · Inactive");
    }

    readonly property string tooltipSub: {
        if (offline) {
            return "";
        }
        if (breakerTripped) {
            return i18n("Disabled: %1", breakerReason);
        }
        if (isActiveState) {
            return enableSource;
        }
        return "";
    }

    Plasmoid.status: (isActiveState || breakerTripped) ? PlasmaCore.Types.ActiveStatus : PlasmaCore.Types.PassiveStatus
    toolTipMainText: tooltipMain
    toolTipSubText: tooltipSub

    compactRepresentation: CompactRepresentation {}
    fullRepresentation: FullRepresentation {}

    onDaemonHostChanged: pollStatus()
    onDaemonPortChanged: pollStatus()
    onExpandedChanged: {
        if (expanded) {
            pollStatus();
        }
    }

    function formatRemainingSeconds(sec) {
        const total = Math.ceil(sec);
        if (total < 0) {
            return "0s";
        }
        if (total < 60) {
            return total + "s";
        }
        const minutes = Math.floor(total / 60);
        const remSec = total % 60;
        if (minutes < 60) {
            return remSec === 0 ? (minutes + "m") : (minutes + "m" + remSec + "s");
        }
        const hours = Math.floor(minutes / 60);
        const remMin = minutes % 60;
        return remMin === 0 ? (hours + "h") : (hours + "h" + remMin + "m");
    }

    function formatThreadCount(n) {
        return n === 1 ? "1 thread" : (n + " threads");
    }

    function computeEnableSource() {
        if (offline || breakerTripped) {
            return "";
        }
        const n = activeLeases > 0 ? activeLeases : totalLeases;
        switch (engineState) {
        case "ACTIVE":
            return n <= 1 ? "1 active thread" : (n + " active threads");
        case "COOLDOWN":
            return cooldownRemaining > 0
                ? ("Cooldown (" + formatRemainingSeconds(cooldownRemaining) + ")")
                : "Cooldown";
        case "OVERRIDE": {
            const durPart = overrideRemaining >= 0
                ? formatRemainingSeconds(overrideRemaining)
                : "Indefinite";
            if (n > 0) {
                return "Manual override (" + durPart + " · " + formatThreadCount(n) + ")";
            }
            return "Manual override (" + durPart + ")";
        }
        case "WAITING_APPROVAL":
            return "Awaiting approval (" + formatThreadCount(n) + ")";
        case "IDLE":
        default:
            return "";
        }
    }

    function formatBreakerWarning(cb) {
        if (!cb || !cb.tripped) {
            return "";
        }
        if (cb.battery_tripped) {
            return "Low battery threshold reached";
        }
        if (cb.thermal_tripped) {
            return "Thermal safety limit exceeded";
        }
        if (cb.lid_tripped) {
            return "Laptop lid closed";
        }
        if (cb.ceiling_tripped) {
            return "4h safety limit reached";
        }
        if (cb.reason && String(cb.reason).trim() !== "") {
            return String(cb.reason).trim();
        }
        return "Hardware safety breaker tripped";
    }

    function applyStatus(data) {
        if (!data || typeof data !== "object") {
            return;
        }
        offline = false;
        engineState = data.state || "IDLE";
        inhibited = Boolean(data.inhibited);
        activeLeases = Number(data.active_leases || 0);
        totalLeases = Array.isArray(data.leases) ? data.leases.length : 0;
        cooldownRemaining = Number(data.cooldown_remaining || 0);
        overrideRemaining = Number(data.override_remaining || 0);
        overrideActive = Boolean(data.override_active);

        const cb = data.circuit_breakers || {};
        breakerTripped = Boolean(cb.tripped);
        breakerReason = formatBreakerWarning(cb);
    }

    function pollStatus() {
        if (_pollInFlight) {
            return;
        }
        _pollInFlight = true;

        const xhr = new XMLHttpRequest();
        xhr.open("GET", baseUrl + "/status");
        xhr.onreadystatechange = function() {
            if (xhr.readyState !== XMLHttpRequest.DONE) {
                return;
            }
            _pollInFlight = false;
            if (xhr.status === 200) {
                try {
                    const parsed = JSON.parse(xhr.responseText);
                    applyStatus(parsed);
                } catch (err) {
                    offline = true;
                }
            } else {
                offline = true;
            }
        };
        xhr.send();
    }

    function setOverride(enabled, duration) {
        const xhr = new XMLHttpRequest();
        xhr.open("POST", baseUrl + "/override");
        xhr.setRequestHeader("Content-Type", "application/json");
        xhr.onreadystatechange = function() {
            if (xhr.readyState !== XMLHttpRequest.DONE) {
                return;
            }
            if (xhr.status === 200) {
                try {
                    applyStatus(JSON.parse(xhr.responseText));
                    return;
                } catch (err) {
                    // Fall through to pollStatus
                }
            }
            pollStatus();
        };
        xhr.send(JSON.stringify({
            enabled: Boolean(enabled),
            duration: duration || "indefinite"
        }));
    }

    function releaseLock() {
        const xhr = new XMLHttpRequest();
        xhr.open("POST", baseUrl + "/cancel");
        xhr.onreadystatechange = function() {
            if (xhr.readyState !== XMLHttpRequest.DONE) {
                return;
            }
            if (xhr.status === 200) {
                try {
                    applyStatus(JSON.parse(xhr.responseText));
                    return;
                } catch (err) {
                    // Fall through to pollStatus
                }
            }
            pollStatus();
        };
        xhr.send();
    }

    Timer {
        id: pollTimer
        interval: root.expanded ? 1000 : 3000
        running: true
        repeat: true
        triggeredOnStart: true
        onTriggered: root.pollStatus()
    }
}
