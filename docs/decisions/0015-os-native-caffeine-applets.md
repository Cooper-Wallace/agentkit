# ADR 0015: OS-Native Caffeine Presentation Applets

## Status
Accepted (Supersedes ADR 0014; retires and removes `agentkit caffeine tray` / `cli/internal/tray`)

## Date
2026-12-11

---

## Context

In [ADR 0014](0014-system-tray-caffeine-architecture.md), `agentkit caffeine` standardized on a pure-Go **StatusNotifierItem (SNI) + DBusMenu** system tray (`agentkit caffeine tray` via `internal/tray`) as a zero-dependency cross-desktop presentation layer. While SNI/DBusMenu solved Wayland focus stealing and eliminated browser/Webview runtimes, native desktop panels—such as **KDE Plasma 6** system tray applets (Battery, Audio, Clipboard), **macOS Control Center / Menu Bar** popovers, and **Windows 11 Quick Settings** flyouts—provide interactive dropdown surfaces (inline toggles, segmented duration presets, Breeze/Vibrancy/Acrylic materials, and crisp vector/native iconography) that DBusMenu's text-and-icon menu rows cannot express.

Because `agentkit` cleanly decouples the shared Go loopback engine (`agentkit caffeine daemon` on `127.0.0.1:18820`, exposing `/status`, `/notify`, `/override`, `/cancel`, `/history`, and `/events` SSE) from presentation, OS-native applets can sit as thin UI shells over that exact same Go engine. None of the native applets duplicate multi-agent lease arbitration, cooldown/approval timers, OS sleep inhibitor calls, or hardware safety circuit breakers.

---

## Decision

We supersede ADR 0014 with an **OS-Native Caffeine Presentation Applet Architecture** rooted under `applets/` backed directly by `agentkit caffeine daemon`, while retiring and removing `agentkit caffeine tray` (`cli/internal/tray`)—eliminating `fyne.io/systray` and `godbus/dbus` dependencies to keep `agentkit` a pure Go stdlib binary.

```mermaid
flowchart TD
    subgraph Engine ["Shared Go Loopback Engine (127.0.0.1:18820)"]
        Arbiter["Multi-Agent Disjunction Arbiter\n(120s Approval Grace + 45s Cooldown)"]
        Safety["Hardware Safety Circuit Breakers\n(Battery, Thermal, Lid, 4h Ceiling)"]
        OSInhibit["OS Sleep Inhibitor\n(login1 / Win32 / IOKit)"]
        HTTP["HTTP + SSE API\n(/status, /override, /cancel, /events)"]
    end

    subgraph Phase1 ["Phase 1 Native Applets (Implemented Now)"]
        Plasma["KDE Plasma 6 Plasmoid\n(applets/kde-plasma6/, org.agentkit.caffeine)"]
        MacOS["macOS 13+ MenuBarExtra Popover\n(applets/macos/, Swift + SwiftUI)"]
    end

    subgraph Roadmap ["Recorded Future Implementations"]
        Win11["Windows 11 Flyout\n(applets/windows/, C# + WinUI 3)"]
        GNOME["GNOME Quick Settings Extension\n(applets/gnome/, GJS / St)"]
        Hyprland["Hyprland Waybar / Layer-Shell\n(applets/hyprland/)"]
    end

    Arbiter --> Safety --> OSInhibit
    Arbiter --> HTTP

    HTTP -.->|"HTTP + SSE"| Plasma
    HTTP -.->|"URLSession + SSE"| MacOS
    HTTP -.->|"HTTP + SSE (Future)"| Win11
    HTTP -.->|"HTTP + SSE (Future)"| GNOME
    HTTP -.->|"HTTP / JSON (Future)"| Hyprland
```

### 1. Phase 1 Native Applets (Implemented Now)

1. **Kubuntu / KDE Plasma 6 (`applets/kde-plasma6/`)**:
   - Implemented as a native Plasma 6 **QML + Kirigami / PlasmaComponents3 Plasmoid** (`org.agentkit.caffeine`), matching first-party Plasma 6 system tray popovers (Battery, Audio, Clipboard) with native Breeze theming and panel integration.
   - Embedded directly into the compiled Go binary via `applets/embed.go` (`embed.FS`) and installed idempotently via `agentkit caffeine applet install` into `~/.local/share/plasma/plasmoids/org.agentkit.caffeine/`.
   - Streams real-time state from `127.0.0.1:18820` (`/status` and `/events` SSE) and posts manual override/cancel actions to `/override` and `/cancel`.

2. **macOS 13+ (`applets/macos/`)**:
   - Implemented as a native **Swift + SwiftUI `MenuBarExtra(.window)`** popover application with native macOS Vibrancy/Material styling.
   - Communicates directly with the shared Go loopback engine on `127.0.0.1:18820` using `URLSession` and native Server-Sent Events (`/events`) streaming, invoking `/override` and `/cancel` for interactive controls.

### 2. Retirement of Pure-Go System Tray & Direct Daemon Autostart

- **`agentkit caffeine tray` Retired & Removed**: The legacy pure-Go SNI/DBusMenu system tray (`cli/internal/tray`) has been retired and removed from the repository, eliminating third-party `fyne.io/systray` and `godbus/dbus` dependencies so `agentkit` builds as a pure Go stdlib binary.
- **Direct Daemon Autostart (`agentkit caffeine autostart --enable`)**: Desktop session autostart entries now launch the loopback daemon directly rather than hosting an embedded tray process—configuring `agentkit caffeine daemon --foreground` in the XDG autostart `.desktop` entry on Linux and `caffeine daemon` in the startup `.cmd` script on Windows.
- **Headless & Unsupported DE CLI Coverage**: Environments without a native applet continue to inspect and control sleep inhibition directly via `agentkit caffeine status|log|watch`, `agentkit wake`, and `agentkit sleep`.

### 3. Recorded Future Implementations (Roadmap)

Future platform-native applets will follow the same thin-shell HTTP+SSE contract against `127.0.0.1:18820`:

1. **Windows 11 (`applets/windows/`)**: C# (.NET 8/9) + WinUI 3 Acrylic/Mica Flyout paired with `Shell_NotifyIcon` tray anchoring.
2. **GNOME (`applets/gnome/`)**: GNOME Shell Extension (GJS / St) integrating directly into the GNOME Quick Settings toggle and dropdown menu.
3. **Hyprland (`applets/hyprland/`)**: Waybar custom JSON module or GTK4 Layer-Shell (`gtk4-layer-shell`) popover tailored for wlroots/Hyprland panels.

### 4. Shared Visual & Copy Contract

All native applets (Phase 1 and Roadmap) MUST adhere to a unified visual, iconography, and copy specification matching ADR 0014:

- **Consistent Warm-Cream Mug Icon**:
  - Uses a consistent warm-cream coffee-cup silhouette (`#f4eee6` online; muted taupe `#9e8b7d` offline).
  - **Blank mug face** when `IDLE`, offline, or safety-disabled.
  - **Lit state-colored power symbol (`⏻`)** directly on the mug face plus **matching state-colored rising steam waves** when active (`ACTIVE`, `COOLDOWN`, `APPROVAL`, `OVERRIDE`).
  - **Bottom-right amber manual override dot (`#d99044`)** when manual override (`OVERRIDE`) is active.
  - **Top-right red hardware safety warning dot (`#c4554d`)** when a hardware safety circuit breaker has triggered.
- **Strict Popover & Label Copy**:
  - **Top line**: Strictly `Active`, `Inactive`, or `Offline`.
  - **Sub-line**: Concise active-type label (e.g., active thread vs. manual override vs. awaiting approval / cooldown context).
  - **Zero Thread/Session IDs**: Never expose raw thread IDs, session UUIDs, or process identifiers in the applet UI.
  - **No Routine Hardware Clutter**: Routine battery percentage, CPU temperature, and lid state telemetry are omitted from routine applet views; safety state is surfaced only when a circuit breaker actively disables caffeine (deferring detailed telemetry to `agentkit caffeine status|log|watch`).

---

## Consequences

### Positive
- **First-Party Desktop Integration**: KDE Plasma 6 and macOS 13+ users receive native Breeze/Kirigami and SwiftUI `MenuBarExtra` popovers with inline duration controls and smooth panel anchoring, overcoming DBusMenu's text-row limitations.
- **Single Source of Truth in Go**: Lease arbitration, grace/cooldown timers, OS sleep inhibition, and hardware circuit breakers remain centralized in `agentkit caffeine daemon` (`127.0.0.1:18820`); applets remain stateless presentation shells.
- **Pure Go Stdlib Binary**: Retiring and removing `cli/internal/tray` eliminates external `fyne.io/systray` and `godbus/dbus` dependencies, keeping `agentkit` free of third-party GUI/D-Bus library overhead while headless and unsupported desktop environments remain fully served by `agentkit caffeine daemon` and `agentkit caffeine status|log|watch`.
- **Consistent Cross-OS UX**: Enforcing the shared mug iconography and minimal `Active`/`Inactive`/`Offline` copy contract prevents visual or informational drift across Plasma 6, macOS, and future Windows/GNOME/Hyprland shells.

### Trade-offs
- **Per-Platform Build & Packaging Surface**: Native applets introduce platform-specific sources (`QML` assets embedded via `applets/embed.go`, Swift package sources for macOS, and future `.NET`/GJS/GTK4 artifacts) that must stay synchronized with the loopback HTTP/SSE schema.
- **Lifecycle Coordination**: Native applets assume `agentkit caffeine daemon` is running in the background, which `agentkit caffeine autostart --enable` now configures directly (`agentkit caffeine daemon --foreground` on Linux, `caffeine daemon` on Windows); environments without a native applet rely on the CLI (`agentkit caffeine status|log|watch`, `agentkit wake`, `agentkit sleep`) rather than a fallback tray icon.
