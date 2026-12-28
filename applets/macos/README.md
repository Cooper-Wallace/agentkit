# AgentKitCaffeine (macOS Menu Bar Applet)

Native macOS 13+ SwiftUI menu bar applet (`MenuBarExtra`) for `agentkit caffeine`. It renders the warm espresso/crema mug icon in the macOS menu bar, streams live state updates from the Go daemon's SSE endpoint (`/events`), and exposes quick Force Awake / Release Lock controls in a Control Center-style popover.

## Prerequisites

- macOS 13 (Ventura) or later
- Swift 5.9+ (Xcode 15+ or Xcode Command Line Tools)
- `agentkit` CLI / caffeine daemon running locally (or started via `agentkit caffeine daemon`)

## Build & Test

```bash
cd applets/macos

# Run unit tests
swift test

# Build release binary
swift build -c release
```

The release binary is emitted to:

```text
applets/macos/.build/release/AgentKitCaffeine
```

## Running Alongside `agentkit caffeine daemon`

1. Start the Go caffeine daemon (binds to `127.0.0.1:18820` by default):

   ```bash
   agentkit caffeine daemon
   ```

2. Launch the macOS menu bar applet:

   ```bash
   cd applets/macos
   swift run
   ```

   Or execute the built release binary directly:

   ```bash
   ./applets/macos/.build/release/AgentKitCaffeine
   ```

### Custom Daemon Port

Set `AGENTKIT_CAFFEINE_PORT` if the daemon is listening on a non-default port:

```bash
AGENTKIT_CAFFEINE_PORT=19999 ./applets/macos/.build/release/AgentKitCaffeine
```
