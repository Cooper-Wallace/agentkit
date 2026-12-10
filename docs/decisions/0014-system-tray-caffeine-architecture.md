# ADR 0014: Rich Pure-Go Native System Tray Caffeine Architecture

## Status
Accepted (Supersedes ADR 0013 presentation layer)

## Date
2026-12-10

---

## Context

In [ADR 0013](0013-dock-based-caffeine-hud-and-visual-design.md), `agentkit caffeine` proposed a floating glassmorphic HUD dock rendered via Webview or Shadow DOM alongside a background Go daemon on `127.0.0.1:18820`. While the core lease arbitration, grace timer, cooldown, and hardware safety model proved effective, implementing and running a floating always-on-top dock—as well as an earlier iteration that launched a browser-based detail view via `xdg-open`—across modern Linux desktop environments, specifically **KDE Plasma 6 on Wayland**, revealed significant architectural friction:

1. **Wayland Overlay & Compositor Friction**: Wayland restricts arbitrary client-side window positioning, always-on-top pinning, and click-through regions without compositor-specific layer-shell protocols (`wlr-layer-shell` or KWin scripting). Relying on a persistent floating overlay introduces fragility across KDE Plasma 6 updates, multi-monitor scaling, and fullscreen workflows.
2. **Heavy GUI & Webview Runtime Dependencies**: Shipping a desktop Webview or Electron shell reintroduces heavy runtime dependencies (WebKitGTK, GTK/Qt bindings, or Chromium runtimes), undermining `agentkit`'s goal of distributing a single, zero-dependency static Go binary.
3. **Why Launching a Browser/Web UI from the Tray Was Rejected**: An intermediate design embedded a TypeScript + Vite dashboard (`ui/dist` via `embed.FS`) served by the loopback daemon and invoked `xdg-open` when clicking the tray icon. On multi-desktop KDE Plasma 6 Wayland workstations, invoking `xdg-open` steals window focus and jumps the user to whichever virtual desktop currently hosts an existing browser window, breaking the local, non-disruptive tray workflow. It also re-introduced a Node/npm build step into an otherwise pure-Go binary distribution.
4. **Native Panel-Anchored Interaction**: Ambient awareness of sleep inhibition state (`ACTIVE`, `COOLDOWN`, `APPROVAL`, `OVERRIDE`, `IDLE`), active agent leases, hardware safety telemetry, and manual override actions belong directly inside the desktop panel's native StatusNotifierItem / DBusMenu popup at the cursor on the current virtual desktop, paired with `agentkit caffeine status|log|watch` for deeper CLI inspection.

---

## Decision

We re-architect `agentkit caffeine` around a **Rich Pure-Go Native System Tray Architecture** compiled into the single `agentkit` binary with zero Node/npm build steps and zero browser/Webview dependencies.

```mermaid
flowchart TD
    subgraph Agent Runtime
        CLI["agentkit wake / sleep / caffeine notify"]
        Hooks["Harness Lifecycle Hooks"]
    end

    subgraph Daemon Engine ["Loopback Daemon (127.0.0.1:18820)"]
        Arbiter["Multi-Agent Disjunction Arbiter\n(120s Approval Grace + 45s Cooldown)"]
        Safety["Hardware Safety Circuit Breakers\n(Battery, Thermal, Lid, 4h Ceiling)"]
        OSInhibit["OS Sleep Inhibitor\n(login1 / Win32 / IOKit)"]
        HTTP["HTTP + SSE Telemetry API\n(/status, /notify, /override, /cancel, /history, /events)"]
    end

    subgraph Presentation Layer
        Tray["Rich Pure-Go SNI + DBusMenu System Tray\n(fyne.io/systray + ItemIsMenu, 64x64 PNG Icons)"]
        InspectCLI["CLI Inspection\n(agentkit caffeine status | log | watch)"]
    end

    CLI --> Arbiter
    Hooks --> Arbiter
    Arbiter --> Safety
    Safety --> OSInhibit
    Arbiter --> HTTP

    HTTP -.->|"SSE /events\n(or embedded in-process)"| Tray
    HTTP -->|"JSON / SSE Telemetry"| InspectCLI
```

### 1. Rich Pure-Go D-Bus System Tray (`agentkit caffeine tray`)
- Implemented using `fyne.io/systray` speaking native D-Bus **StatusNotifierItem (SNI)** and **DBusMenu** directly to KDE Plasma 6 (and XDG tray hosts) with zero GTK, Qt, Electron, or CGo Webview runtime dependencies.
- Sets the SNI `ItemIsMenu` property so both left-click and right-click open the native Plasma menu directly at the cursor on the user's current virtual desktop—eliminating cross-desktop focus stealing and `xdg-open` browser jumps.
- Renders **programmatic 64x64 RGBA PNG state icons** directly in Go reflecting the active power state (`ACTIVE`, `COOLDOWN`, `APPROVAL`, `OVERRIDE`, `IDLE`) along with high-visibility **hardware safety warning badges** when a circuit breaker (low battery, thermal ceiling, lid close, or runaway ceiling) triggers.
- Surfaces rich live telemetry and controls directly inside the native DBusMenu:
  - **Live Status Header**: Current arbiter state, inhibition status, and countdown/elapsed timer context.
  - **Dynamic Active Lease Rows**: Individual active agent session leases (session/agent identity and task state) updated dynamically from engine snapshots.
  - **Hardware Telemetry Row**: Live battery percentage/AC status, CPU temperature, and laptop lid state.
  - **Circuit-Breaker Warning Row**: Highlighted status row displayed when any hardware or runaway safety breaker trips.
  - **`Force Awake` Duration Presets**: Submenu with manual override presets (`30 Minutes`, `1 Hour`, `2 Hours`, `Indefinite`).
  - **`Release Lock`**: Cancels active manual overrides or cooldown holds (enabled only when releasable).
  - **`Quit` / `Quit Tray`**: Cleanly shuts down the embedded daemon when owned (`Quit`) or detaches the tray without stopping an external daemon (`Quit Tray`).
- Paired with `agentkit caffeine status`, `agentkit caffeine log`, and `agentkit caffeine watch` for deeper terminal inspection and streaming diagnostics.

### 2. Dual-Mode Process Topology & Autostart
- **`agentkit caffeine tray` Probing & Hosting**: On startup, `caffeine tray` probes `127.0.0.1:18820`.
  - If a standalone `agentkit caffeine daemon` is already running, the tray attaches as a lightweight client streaming real-time state updates over Server-Sent Events (`/events`) and posting actions to `/override` and `/cancel`.
  - If no daemon is listening on `127.0.0.1:18820`, `caffeine tray` hosts an **embedded in-process daemon**, providing single-process convenience without requiring a separate background service unit.
- **Autostart Default (`agentkit caffeine autostart`)**: Desktop session autostart entries (`.desktop` on Linux, `.cmd` on Windows) default to launching `agentkit caffeine tray`. Users running headless or minimal sessions without a tray host can opt into headless daemon autostart via `--daemon-only` (`Exec=... caffeine daemon`).

### 3. Retained Core Power & Safety Semantics (from ADR 0013)
All backend power-management and safety invariants established in ADR 0013 remain unchanged and active:
- **Multi-Agent Disjunction Arbiter ("Any Yes = YES")**: Per-session lease map (`Map[session_id]Lease`) preventing premature sleep release while any concurrent agent session remains active.
- **120-Second User Approval Grace Timer**: Maintains the sleep inhibitor while awaiting human input (`APPROVAL` state) before transitioning to cooldown.
- **45-Second Anti-Flapping Cooldown Buffer**: Smooths gaps between sequential tool calls and subagent turns (`COOLDOWN` state).
- **Hardware Safety Circuit Breakers**: Non-bypassable checks for low battery ($\le 10\%$ on battery), thermal ceiling ($> 92^\circ\text{C}$ for $\ge 30\text{s}$), laptop lid closure, and 4.0-hour continuous runaway lock ceiling.

---

## Consequences

### Positive
- **Zero Wayland & Multi-Desktop Focus Friction**: Native SNI (`ItemIsMenu`) + DBusMenu integration opens cleanly on the active virtual desktop under KDE Plasma 6 Wayland without stealing focus via `xdg-open` or fighting layer-shell overlay rules.
- **Pure-Go Single Static Binary**: Removes the embedded frontend bundle (`ui/dist` / `embed.FS`), Node/npm build step from `install.sh`, and all Webview/GTK/Qt/Electron runtime dependencies.
- **Rich In-Menu Telemetry & Control**: Live status, dynamic active lease rows, hardware telemetry, circuit-breaker warnings, `Force Awake` presets, and `Release Lock` are immediately accessible from the tray without leaving the current desktop, while `agentkit caffeine status|log|watch` covers deeper inspection.
- **Flexible Deployment**: Supports both single-process tray-hosted execution and detached daemon + attached tray topologies (`--daemon-only` for headless setups).

### Trade-offs
- **DBusMenu Layout Constraints**: Native DBusMenu items are text-and-icon menu rows rather than arbitrary HTML charts or tables; deep historical or multi-column diagnostics intentionally live in `agentkit caffeine status|log|watch` and the JSON REST/SSE endpoints.
- **Tray Host Requirement**: Graphical presentation requires an XDG StatusNotifierItem / DBusMenu tray host (supported natively by KDE Plasma 6); headless environments continue using `caffeine daemon` (`--daemon-only`) and CLI commands.
