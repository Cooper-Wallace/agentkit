# ADR 0014: System-Tray-First Caffeine Architecture

## Status
Accepted (Supersedes ADR 0013 presentation layer)

## Date
2026-12-10

---

## Context

In [ADR 0013](0013-dock-based-caffeine-hud-and-visual-design.md), `agentkit caffeine` proposed a floating glassmorphic HUD dock rendered via Webview or Shadow DOM alongside a background Go daemon on `127.0.0.1:18820`. While the core lease arbitration, grace timer, cooldown, and hardware safety model proved effective, implementing and running a floating always-on-top dock across modern Linux desktop environments—specifically **KDE Plasma 6 on Wayland**—revealed significant architectural friction:

1. **Wayland Overlay & Compositor Friction**: Wayland restricts arbitrary client-side window positioning, always-on-top pinning, and click-through regions without compositor-specific layer-shell protocols (`wlr-layer-shell` or KWin scripting). Relying on a persistent floating overlay introduces fragility across KDE Plasma 6 updates, multi-monitor scaling, and fullscreen workflows.
2. **Heavy GUI & Webview Runtime Dependencies**: Shipping a desktop Webview or Electron shell reintroduces heavy runtime dependencies (WebKitGTK, GTK/Qt bindings, or Chromium runtimes), undermining `agentkit`'s goal of distributing a single, zero-dependency static Go binary.
3. **Always-Visible vs. On-Demand Telemetry**: Ambient awareness of sleep inhibition state (`ACTIVE`, `COOLDOWN`, `APPROVAL`, `OVERRIDE`, `IDLE`, and hardware safety warnings) belongs natively in the desktop panel's system tray, while rich session diagnostics, lease lists, and manual overrides are best viewed on demand in a standard browser tab.

---

## Decision

We re-architect `agentkit caffeine` around a **System-Tray-First Go + Embedded TypeScript Architecture** compiled into the single `agentkit` binary.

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
        HTTP["HTTP + SSE Telemetry API\n& Embedded ui/dist Static Server"]
    end

    subgraph Presentation Layer
        Tray["Pure-Go SNI + DBusMenu System Tray\n(fyne.io/systray, 64x64 PNG Icons)"]
        Browser["On-Demand TypeScript + Vite Dashboard\n(Opened via xdg-open at http://127.0.0.1:18820/)"]
    end

    CLI --> Arbiter
    Hooks --> Arbiter
    Arbiter --> Safety
    Safety --> OSInhibit
    Arbiter --> HTTP

    HTTP -.->|"SSE /api/events\n(or embedded in-process)"| Tray
    Tray -->|"Left-click / Open Details\n(xdg-open)"| Browser
    HTTP -->|"Serves embed.FS + Live Telemetry"| Browser
```

### 1. Pure-Go D-Bus System Tray (`agentkit caffeine tray`)
- Implemented using `fyne.io/systray` speaking native D-Bus **StatusNotifierItem (SNI)** and **DBusMenu** directly to KDE Plasma 6 (and XDG tray hosts) with zero GTK, Qt, Electron, or CGo Webview runtime dependencies.
- Renders **programmatic 64x64 RGBA PNG state icons** directly in Go reflecting the active power state (`ACTIVE`, `COOLDOWN`, `APPROVAL`, `OVERRIDE`, `IDLE`) along with high-visibility **hardware safety warning badges** when a circuit breaker (low battery, thermal ceiling, lid close, or runaway ceiling) triggers.
- Exposes quick-action tray menu items for opening the detail dashboard, inspecting state, toggling manual awake overrides, and quitting cleanly.

### 2. Dual-Mode Process Topology & Autostart
- **`agentkit caffeine tray` Probing & Hosting**: On startup, `caffeine tray` probes `127.0.0.1:18820`.
  - If a standalone `agentkit caffeine daemon` is already running, the tray attaches as a lightweight client streaming real-time state updates over Server-Sent Events (SSE).
  - If no daemon is listening on `127.0.0.1:18820`, `caffeine tray` hosts an **embedded in-process daemon**, providing single-process convenience without requiring a separate background service unit.
- **Autostart Default (`agentkit caffeine autostart`)**: Desktop session autostart entries (`.desktop` on Linux, `.cmd` on Windows) default to launching `agentkit caffeine tray`. Users running headless or minimal sessions without a tray host can opt into headless daemon autostart via `--daemon-only` (`Exec=... caffeine daemon`).

### 3. Embedded TypeScript + Vite Detail Dashboard
- The detailed interactive dashboard is built as a lightweight TypeScript + Vite web application compiled into `ui/dist` and embedded directly into the `agentkit` Go binary via `embed.FS`.
- The daemon serves the compiled dashboard from `http://127.0.0.1:18820/`.
- Left-clicking the tray icon (or selecting **"Open Details"** in the tray menu) invokes `xdg-open` (or platform equivalent) to open the dashboard in the user's default browser on demand, consuming zero background window or GPU compositor resources when closed.

### 4. Retained Core Power & Safety Semantics (from ADR 0013)
All backend power-management and safety invariants established in ADR 0013 remain unchanged and active:
- **Multi-Agent Disjunction Arbiter ("Any Yes = YES")**: Per-session lease map (`Map[session_id]Lease`) preventing premature sleep release while any concurrent agent session remains active.
- **120-Second User Approval Grace Timer**: Maintains the sleep inhibitor while awaiting human input (`APPROVAL` state) before transitioning to cooldown.
- **45-Second Anti-Flapping Cooldown Buffer**: Smooths gaps between sequential tool calls and subagent turns (`COOLDOWN` state).
- **Hardware Safety Circuit Breakers**: Non-bypassable checks for low battery ($\le 10\%$ on battery), thermal ceiling ($> 92^\circ\text{C}$ for $\ge 30\text{s}$), laptop lid closure, and 4.0-hour continuous runaway lock ceiling.

---

## Consequences

### Positive
- **Zero Wayland Compositor Friction**: Native SNI + DBusMenu integration works cleanly on KDE Plasma 6 Wayland without fighting layer-shell rules, window placement restrictions, or always-on-top overlay bugs.
- **Single Static Binary**: Eliminates Webview, GTK, Qt, and Electron runtime dependencies while keeping all UI assets embedded via `embed.FS`.
- **Minimal Idle Resource Footprint**: Programmatic 64x64 PNG tray updates consume negligible memory and CPU; the browser dashboard loads only when explicitly requested.
- **Flexible Deployment**: Supports both single-process tray-hosted execution and detached daemon + attached tray topologies (`--daemon-only` for headless setups).

### Trade-offs
- **On-Demand Detailed Telemetry**: Rich diagnostics (full lease table, elapsed timers, historical telemetry) require opening the browser dashboard rather than hovering over an always-present screen-edge dock pill.
- **Browser Tab Lifecycle**: Opening details via `xdg-open` relies on the user's desktop browser rather than a bespoke frameless window, though it integrates naturally with existing developer browser workflows.
- **Build-Time Frontend Asset Step**: Updating the detail UI requires running the Vite build (`ui/dist`) prior to compiling the Go binary so `embed.FS` captures fresh assets.
