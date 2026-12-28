# ADR 0014: Rich Pure-Go Native System Tray Caffeine Architecture

## Status
Superseded by [ADR 0015](0015-os-native-caffeine-applets.md) (Initially accepted, superseding ADR 0013's presentation layer; pure-Go `cli/internal/tray` / `agentkit caffeine tray` has been retired and removed in favor of OS-native applets backed by `agentkit caffeine daemon`)

## Date
2026-12-10

---

## Context

In [ADR 0013](0013-dock-based-caffeine-hud-and-visual-design.md), `agentkit caffeine` proposed a floating glassmorphic HUD dock rendered via Webview or Shadow DOM alongside a background Go daemon on `127.0.0.1:18820`. While the core lease arbitration, grace timer, cooldown, and hardware safety model proved effective, implementing and running a floating always-on-top dock—as well as an earlier iteration that launched a browser-based detail view via `xdg-open`—across modern Linux desktop environments, specifically **KDE Plasma 6 on Wayland**, revealed significant architectural friction:

1. **Wayland Overlay & Compositor Friction**: Wayland restricts arbitrary client-side window positioning, always-on-top pinning, and click-through regions without compositor-specific layer-shell protocols (`wlr-layer-shell` or KWin scripting). Relying on a persistent floating overlay introduces fragility across KDE Plasma 6 updates, multi-monitor scaling, and fullscreen workflows.
2. **Heavy GUI & Webview Runtime Dependencies**: Shipping a desktop Webview or Electron shell reintroduces heavy runtime dependencies (WebKitGTK, GTK/Qt bindings, or Chromium runtimes), undermining `agentkit`'s goal of distributing a single, zero-dependency static Go binary.
3. **Why the Legacy `ui/` Web Frontend Was Abandoned and Removed**: An intermediate design embedded a TypeScript + Vite dashboard (`ui/dist` via `embed.FS`) served by the loopback daemon and invoked `xdg-open` when clicking the tray icon. On multi-desktop KDE Plasma 6 Wayland workstations, invoking `xdg-open` steals window focus and jumps the user to whichever virtual desktop currently hosts an existing browser window, breaking the local, non-disruptive tray workflow. It also re-introduced a Node/npm build step into an otherwise pure-Go binary distribution. Consequently, the legacy `ui/` Vite/TypeScript web frontend has been permanently abandoned and removed from the repository.
4. **Native Panel-Anchored Interaction**: Ambient awareness of sleep inhibition state (`ACTIVE`, `COOLDOWN`, `APPROVAL`, `OVERRIDE`, `IDLE`), aggregate active thread count and enable source (`active thread` vs `manual override`, without exposing thread IDs), circuit-breaker faults, and manual override actions belong directly inside the desktop panel's native StatusNotifierItem / DBusMenu popup at the cursor on the current virtual desktop, paired with `agentkit caffeine status|log|watch` for deeper CLI inspection.

---

## Decision

We re-architect `agentkit caffeine` around a **Streamlined Pure-Go Native System Tray Architecture** compiled into the single `agentkit` binary (`internal/tray`) with zero Node/npm build steps and zero browser/Webview dependencies, retiring and removing the legacy `ui/` Vite/TypeScript web frontend.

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
        Tray["Streamlined Pure-Go SNI + DBusMenu System Tray\n(fyne.io/systray + ItemIsMenu, Frameless Coffee-Cup Icons)"]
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

### 1. Streamlined Pure-Go D-Bus System Tray (`agentkit caffeine tray`)
- Implemented in `internal/tray` using `fyne.io/systray` speaking native D-Bus **StatusNotifierItem (SNI)** and **DBusMenu** directly to KDE Plasma 6 (and XDG tray hosts) with zero GTK, Qt, Electron, or CGo Webview runtime dependencies.
- Sets the SNI `ItemIsMenu` property so both left-click and right-click open the native Plasma menu directly at the cursor on the user's current virtual desktop—eliminating cross-desktop focus stealing and `xdg-open` browser jumps.
- Renders **programmatic 64x64 RGBA PNG state icons** directly in Go as a **consistent frameless warm-cream coffee-cup silhouette (`#f4eee6` online, muted taupe `#9e8b7d` offline) on a transparent canvas** (matching KDE Plasma 6 panel aesthetics without opaque badges or heavy borders): **blank** when `IDLE`, offline, or safety-disabled, and when active (`ACTIVE`, `COOLDOWN`, `APPROVAL`, `OVERRIDE`) featuring a **larger state-colored power symbol (`⏻`) directly on the mug face** (no dark recess circle) with **matching state-colored rising steam waves**, paired with a **bottom-right amber manual override notifier dot (`#d99044` with `#16110e` cutout border)** when `OVERRIDE` is active and a **top-right red hardware safety warning dot (`#c4554d` with `#f4eee6` border)** when a circuit breaker triggers.
- Surfaces a **minimal, uncluttered tooltip and native DBusMenu** designed for rapid glanceability:
  - **Live Status Header**: Current arbiter state, aggregate active thread count (`1 thread` / `N threads`), and countdown timer context.
  - **Compact Enable Source Indicator (Hidden When Idle, Cooldown, Offline, or Safety-Disabled)**: Concise enable-source row (`Enabled by active thread` / `Enabled by N active threads`, `Enabled by manual override`, or awaiting approval) with zero individual thread or session IDs exposed in the tray UI; hidden when idle, in cooldown, offline, or safety-disabled so the menu and tooltip stay compact.
  - **Circuit-Breaker-Only Safety Surfacing**: Routine OS telemetry (battery percentage, CPU temperature, and lid state) is intentionally omitted from both the tray tooltip and DBusMenu. Hardware safety status is surfaced only when a circuit breaker actively disables caffeine (e.g., low-battery threshold `<= 10%`, thermal ceiling, lid closure, or runaway ceiling).
  - **`Force Awake` Duration Presets**: Submenu with manual override presets (`30 Minutes`, `1 Hour`, `2 Hours`, `Indefinite`).
  - **`Release Lock`**: Cancels active manual overrides or cooldown holds (enabled only when releasable).
  - **`Quit` / `Quit Tray`**: Cleanly shuts down the embedded daemon when owned (`Quit`) or detaches the tray without stopping an external daemon (`Quit Tray`).
- Paired with `agentkit caffeine status`, `agentkit caffeine log`, and `agentkit caffeine watch` for deeper terminal inspection, full hardware telemetry, and streaming diagnostics.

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
- **Pure-Go Single Static Binary**: Retires and removes the abandoned `ui/` Vite/TypeScript web frontend (`ui/dist` / `embed.FS`), Node/npm build step from `install.sh`, and all Webview/GTK/Qt/Electron runtime dependencies.
- **Streamlined In-Menu Status & Control**: A consistent frameless warm-cream coffee-cup silhouette (blank when idle, offline, or safety-disabled, or with a larger state-colored power symbol directly on the mug face—no dark recess circle—and matching colored steam when active) with corner notifier dots (bottom-right override, top-right safety warning) fits KDE Plasma 6 panel aesthetics, while the minimal tooltip and compact DBusMenu report only aggregate active thread count and enable source (`active thread` vs `manual override` without exposing thread IDs), hide the source row when idle/cooldown/offline/safety-disabled, and omit routine OS telemetry—surfacing hardware safety only when a circuit breaker disables caffeine (such as the `<= 10%` low-battery threshold), leaving deep inspection to `agentkit caffeine status|log|watch`.
- **Flexible Deployment**: Supports both single-process tray-hosted execution and detached daemon + attached tray topologies (`--daemon-only` for headless setups).

### Trade-offs
- **DBusMenu Layout Constraints**: Native DBusMenu items are text-and-icon menu rows rather than arbitrary HTML charts or tables; deep historical or multi-column diagnostics intentionally live in `agentkit caffeine status|log|watch` and the JSON REST/SSE endpoints.
- **Tray Host Requirement**: Graphical presentation requires an XDG StatusNotifierItem / DBusMenu tray host (supported natively by KDE Plasma 6); headless environments continue using `caffeine daemon` (`--daemon-only`) and CLI commands.
