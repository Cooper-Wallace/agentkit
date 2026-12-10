package tray

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Cooper-Wallace/agentkit/internal/caffeine"
	"github.com/Cooper-Wallace/agentkit/internal/server"
)

const (
	defaultHost             = "127.0.0.1"
	defaultPort             = 18820
	defaultReconnectMs      = 1000
	maxReconnectBackoff     = 15 * time.Second
	maxSSEScannerBufferSize = 1024 * 1024
	maxLeaseMenuSlots       = 5
)

// EmbeddedServer abstracts a locally started caffeine HTTP/SSE daemon.
type EmbeddedServer interface {
	Engine() *caffeine.Engine
	Addr() string
	Stop(ctx context.Context) error
}

// Config configures a tray Controller and allows injecting dependencies for testing.
type Config struct {
	Host                string
	Port                int
	Backend             Backend
	HTTPClient          *http.Client
	SSEClient           *http.Client
	CheckDesktop        func() error
	StartEmbeddedDaemon func(host string, port int) (EmbeddedServer, error)
	LogWriter           io.Writer
	InitialReconnectMs  int
}

// Controller orchestrates the system tray lifecycle, daemon attachment/ownership, and status updates.
type Controller struct {
	cfg Config

	mu         sync.RWMutex
	ownsDaemon bool
	addr       string
	srv        EmbeddedServer
	lastStatus caffeine.EngineStatus
	offline    bool
}

// NewController creates a Controller with sensible production defaults for omitted fields.
func NewController(cfg Config) *Controller {
	if strings.TrimSpace(cfg.Host) == "" {
		cfg.Host = defaultHost
	}
	if cfg.Port <= 0 {
		cfg.Port = defaultPort
	}
	if cfg.Backend == nil {
		cfg.Backend = NewSystrayBackend()
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 3 * time.Second}
	}
	if cfg.SSEClient == nil {
		cfg.SSEClient = &http.Client{Timeout: 0}
	}
	if cfg.CheckDesktop == nil {
		cfg.CheckDesktop = CheckDesktopSession
	}
	if cfg.StartEmbeddedDaemon == nil {
		cfg.StartEmbeddedDaemon = defaultStartEmbeddedDaemon
	}
	if cfg.LogWriter == nil {
		cfg.LogWriter = io.Discard
	}
	if cfg.InitialReconnectMs <= 0 {
		cfg.InitialReconnectMs = defaultReconnectMs
	}

	return &Controller{
		cfg:  cfg,
		addr: net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port)),
	}
}

func defaultStartEmbeddedDaemon(host string, port int) (EmbeddedServer, error) {
	srv := server.NewServer(server.ServerConfig{
		Host: host,
		Port: port,
	}, nil)
	if err := srv.Start(); err != nil {
		if eng := srv.Engine(); eng != nil {
			_ = eng.Close()
		}
		return nil, err
	}
	return srv, nil
}

// OwnsDaemon reports whether this controller started and owns an embedded daemon.
func (c *Controller) OwnsDaemon() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.ownsDaemon
}

// baseURL returns the HTTP base URL for the active daemon's API endpoints.
func (c *Controller) baseURL() string {
	c.mu.RLock()
	addr := c.addr
	c.mu.RUnlock()
	return "http://" + addr
}

// Run verifies desktop availability, attaches to or starts the daemon, and runs the tray event loop.
func (c *Controller) Run(ctx context.Context) error {
	if err := c.cfg.CheckDesktop(); err != nil {
		return err
	}

	initialStatus, attached, err := c.probeDaemon(ctx)
	if err == nil && attached {
		c.mu.Lock()
		c.ownsDaemon = false
		c.lastStatus = initialStatus
		c.offline = false
		c.mu.Unlock()
	} else {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		srv, startErr := c.cfg.StartEmbeddedDaemon(c.cfg.Host, c.cfg.Port)
		if startErr != nil {
			return fmt.Errorf("failed to start embedded caffeine daemon: %w", startErr)
		}
		var st caffeine.EngineStatus
		if eng := srv.Engine(); eng != nil {
			st = eng.GetStatus()
		}
		c.mu.Lock()
		c.ownsDaemon = true
		c.srv = srv
		if srvAddr := strings.TrimSpace(srv.Addr()); srvAddr != "" {
			c.addr = srvAddr
		}
		c.lastStatus = st
		c.offline = false
		c.mu.Unlock()
	}

	runCtx, cancelRun := context.WithCancel(ctx)
	defer cancelRun()

	var (
		wg       sync.WaitGroup
		quitOnce sync.Once
		uiMu     sync.Mutex
	)

	requestQuit := func() {
		quitOnce.Do(func() {
			c.cfg.Backend.Quit()
		})
	}

	onReady := func() {
		c.mu.RLock()
		initStatus := c.lastStatus
		initOffline := c.offline
		owns := c.ownsDaemon
		srv := c.srv
		c.mu.RUnlock()

		c.cfg.Backend.SetIcon(IconForStatus(initStatus, initOffline))
		c.cfg.Backend.SetTooltip(FormatTooltip(initStatus, initOffline))

		statusItem := c.cfg.Backend.AddMenuItem(FormatStatusMenuTitle(initStatus, initOffline), "Current caffeine engine status")
		statusItem.Disable()

		breakerItem := c.cfg.Backend.AddMenuItem("Warning:", "Hardware safety breaker warning")
		breakerItem.Disable()
		breakerItem.Hide()

		leasesHeaderItem := c.cfg.Backend.AddMenuItem("Active Leases: None", "Active agent wake leases")
		leasesHeaderItem.Disable()

		var leaseSlots [maxLeaseMenuSlots]MenuItemHandle
		for i := 0; i < maxLeaseMenuSlots; i++ {
			slot := c.cfg.Backend.AddMenuItem("", "Active wake lease")
			slot.Disable()
			slot.Hide()
			leaseSlots[i] = slot
		}

		hardwareItem := c.cfg.Backend.AddMenuItem("", "Hardware telemetry")
		hardwareItem.Disable()
		hardwareItem.Hide()

		c.cfg.Backend.AddSeparator()

		forceAwakeItem := c.cfg.Backend.AddMenuItem("Force Awake", "Manually hold wake lock")
		override30m := forceAwakeItem.AddSubMenuItem("30 Minutes", "Force awake for 30 minutes")
		override1h := forceAwakeItem.AddSubMenuItem("1 Hour", "Force awake for 1 hour")
		override2h := forceAwakeItem.AddSubMenuItem("2 Hours", "Force awake for 2 hours")
		overrideIndef := forceAwakeItem.AddSubMenuItem("Indefinite", "Force awake indefinitely")

		releaseItem := c.cfg.Backend.AddMenuItem("Release Lock", "Cancel active override or cooldown")
		c.cfg.Backend.AddSeparator()

		quitTitle := "Quit"
		if !owns {
			quitTitle = "Quit Tray"
		}
		quitItem := c.cfg.Backend.AddMenuItem(quitTitle, "Exit system tray")

		applyStatus := func(st caffeine.EngineStatus, offline bool) {
			uiMu.Lock()
			defer uiMu.Unlock()

			c.mu.Lock()
			c.lastStatus = st
			c.offline = offline
			c.mu.Unlock()

			c.cfg.Backend.SetIcon(IconForStatus(st, offline))
			c.cfg.Backend.SetTooltip(FormatTooltip(st, offline))
			statusItem.SetTitle(FormatStatusMenuTitle(st, offline))

			if !offline && st.CircuitBreakers.Tripped {
				breakerItem.SetTitle(fmt.Sprintf("Warning: %s", breakerReason(st.CircuitBreakers)))
				breakerItem.Show()
			} else {
				breakerItem.Hide()
			}

			updateLeasesMenu(st, offline, leasesHeaderItem, leaseSlots[:])

			if !offline {
				if hwLine := FormatHardwareMenuLine(st.Hardware); hwLine != "" {
					hardwareItem.SetTitle(hwLine)
					hardwareItem.Show()
				} else {
					hardwareItem.Hide()
				}
			} else {
				hardwareItem.Hide()
			}

			if canReleaseLock(st, offline) {
				releaseItem.Enable()
			} else {
				releaseItem.Disable()
			}
		}

		// Initialize dynamic menu visibility and enabled/disabled state.
		applyStatus(initStatus, initOffline)

		// Menu interaction & cancellation watcher goroutine.
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-runCtx.Done():
					requestQuit()
					return
				case <-override30m.Clicked():
					c.triggerOverride(runCtx, "30m", applyStatus)
				case <-override1h.Clicked():
					c.triggerOverride(runCtx, "1h", applyStatus)
				case <-override2h.Clicked():
					c.triggerOverride(runCtx, "2h", applyStatus)
				case <-overrideIndef.Clicked():
					c.triggerOverride(runCtx, "indefinite", applyStatus)
				case <-releaseItem.Clicked():
					c.triggerCancel(runCtx, applyStatus)
				case <-quitItem.Clicked():
					requestQuit()
					return
				}
			}
		}()

		// Status update stream goroutine.
		wg.Add(1)
		go func() {
			defer wg.Done()
			if owns {
				c.runEmbeddedSubscription(runCtx, srv, applyStatus)
			} else {
				c.runSSESubscription(runCtx, applyStatus)
			}
		}()
	}

	onExit := func() {
		cancelRun()
		wg.Wait()

		c.mu.RLock()
		owns := c.ownsDaemon
		srv := c.srv
		c.mu.RUnlock()

		if owns && srv != nil {
			stopCtx, cancelStop := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancelStop()
			if err := srv.Stop(stopCtx); err != nil {
				c.logf("error stopping embedded server: %v", err)
			}
		}
	}

	c.cfg.Backend.Run(onReady, onExit)
	return nil
}

func (c *Controller) probeDaemon(ctx context.Context) (caffeine.EngineStatus, bool, error) {
	var st caffeine.EngineStatus
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+"/status", nil)
	if err != nil {
		return st, false, err
	}

	resp, err := c.cfg.HTTPClient.Do(req)
	if err != nil {
		return st, false, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return st, false, fmt.Errorf("unexpected status code %d", resp.StatusCode)
	}

	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		return st, false, err
	}

	return st, true, nil
}

func (c *Controller) runEmbeddedSubscription(ctx context.Context, srv EmbeddedServer, applyStatus func(caffeine.EngineStatus, bool)) {
	if srv == nil || srv.Engine() == nil {
		<-ctx.Done()
		return
	}

	eng := srv.Engine()
	ch := eng.Subscribe()
	defer eng.Unsubscribe(ch)

	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			applyStatus(ev.Status, false)
		}
	}
}

func (c *Controller) runSSESubscription(ctx context.Context, applyStatus func(caffeine.EngineStatus, bool)) {
	initialBackoff := time.Duration(c.cfg.InitialReconnectMs) * time.Millisecond
	maxBackoff := maxReconnectBackoff
	if initialBackoff > maxBackoff {
		maxBackoff = initialBackoff
	}
	backoff := initialBackoff

	for {
		if ctx.Err() != nil {
			return
		}

		err := c.streamSSEOnce(ctx, func(st caffeine.EngineStatus) {
			backoff = initialBackoff
			applyStatus(st, false)
		})
		if ctx.Err() != nil {
			return
		}

		if err != nil {
			c.logf("SSE stream disconnected: %v", err)
		}

		c.mu.RLock()
		last := c.lastStatus
		c.mu.RUnlock()
		applyStatus(last, true)

		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}

		backoff *= 2
		if backoff > maxBackoff {
			backoff = maxBackoff
		}
	}
}

func (c *Controller) streamSSEOnce(ctx context.Context, onStatus func(caffeine.EngineStatus)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+"/events", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")

	resp, err := c.cfg.SSEClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("SSE endpoint returned HTTP %d", resp.StatusCode)
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), maxSSEScannerBufferSize)

	var dataLines []string
	dispatch := func() {
		if len(dataLines) == 0 {
			return
		}
		payload := strings.Join(dataLines, "\n")
		dataLines = dataLines[:0]

		var st caffeine.EngineStatus
		if err := json.Unmarshal([]byte(payload), &st); err == nil {
			onStatus(st)
		}
	}

	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			dispatch()
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		if strings.HasPrefix(line, "data:") {
			data := strings.TrimPrefix(line, "data:")
			data = strings.TrimPrefix(data, " ")
			dataLines = append(dataLines, data)
		}
	}

	dispatch()
	if err := scanner.Err(); err != nil {
		return err
	}
	return io.EOF
}

func (c *Controller) triggerOverride(ctx context.Context, duration string, applyStatus func(caffeine.EngineStatus, bool)) {
	c.mu.RLock()
	owns := c.ownsDaemon
	srv := c.srv
	c.mu.RUnlock()

	if owns {
		if srv == nil || srv.Engine() == nil {
			return
		}
		st, err := srv.Engine().SetOverride(true, duration)
		if err != nil {
			c.logf("failed to set override %q: %v", duration, err)
			return
		}
		applyStatus(st, false)
		return
	}

	payload, _ := json.Marshal(map[string]any{
		"enabled":  true,
		"duration": duration,
	})
	st, err := c.postAction(ctx, "/override", payload)
	if err != nil {
		c.logf("failed to POST /override (%s): %v", duration, err)
		return
	}
	applyStatus(st, false)
}

func (c *Controller) triggerCancel(ctx context.Context, applyStatus func(caffeine.EngineStatus, bool)) {
	c.mu.RLock()
	owns := c.ownsDaemon
	srv := c.srv
	c.mu.RUnlock()

	if owns {
		if srv == nil || srv.Engine() == nil {
			return
		}
		st, err := srv.Engine().Cancel()
		if err != nil {
			c.logf("failed to cancel lock: %v", err)
			return
		}
		applyStatus(st, false)
		return
	}

	st, err := c.postAction(ctx, "/cancel", nil)
	if err != nil {
		c.logf("failed to POST /cancel: %v", err)
		return
	}
	applyStatus(st, false)
}

func (c *Controller) postAction(ctx context.Context, path string, body []byte) (caffeine.EngineStatus, error) {
	var st caffeine.EngineStatus
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL()+path, reader)
	if err != nil {
		return st, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.cfg.HTTPClient.Do(req)
	if err != nil {
		return st, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return st, fmt.Errorf("unexpected HTTP %d from %s", resp.StatusCode, path)
	}

	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		return st, err
	}
	return st, nil
}

func (c *Controller) logf(format string, args ...any) {
	_, _ = fmt.Fprintf(c.cfg.LogWriter, format+"\n", args...)
}

func canReleaseLock(st caffeine.EngineStatus, offline bool) bool {
	return !offline && (st.OverrideActive || st.State == caffeine.StateCooldown || st.Inhibited)
}

func updateLeasesMenu(st caffeine.EngineStatus, offline bool, header MenuItemHandle, slots []MenuItemHandle) {
	if offline {
		header.Hide()
		for _, slot := range slots {
			slot.Hide()
		}
		return
	}

	leaseCount := len(st.Leases)
	if leaseCount == 0 && st.ActiveLeases > 0 {
		leaseCount = st.ActiveLeases
	}
	if leaseCount == 0 {
		header.SetTitle("Active Leases: None")
	} else {
		header.SetTitle(fmt.Sprintf("Active Leases: %d", leaseCount))
	}
	header.Show()

	n := len(st.Leases)
	if n == 0 {
		for _, slot := range slots {
			slot.Hide()
		}
		return
	}

	if n <= len(slots) {
		for i := 0; i < n; i++ {
			slots[i].SetTitle(FormatLeaseMenuLine(st.Leases[i]))
			slots[i].Show()
		}
		for i := n; i < len(slots); i++ {
			slots[i].Hide()
		}
		return
	}

	visible := len(slots) - 1
	for i := 0; i < visible; i++ {
		slots[i].SetTitle(FormatLeaseMenuLine(st.Leases[i]))
		slots[i].Show()
	}
	slots[visible].SetTitle(fmt.Sprintf("  • +%d more active lease(s)", n-visible))
	slots[visible].Show()
}

func breakerReason(cb caffeine.CircuitBreakerStatus) string {
	reason := strings.TrimSpace(cb.Reason)
	if reason == "" {
		return "hardware safety limit exceeded"
	}
	return reason
}

func leaseDisplayName(lease caffeine.LeaseInfo) string {
	if sid := strings.TrimSpace(lease.SessionID); sid != "" {
		return sid
	}
	if agent := strings.TrimSpace(lease.AgentName); agent != "" {
		return agent
	}
	return "unknown"
}

// FormatLeaseMenuLine formats a single disabled lease entry row for the native tray menu.
func FormatLeaseMenuLine(lease caffeine.LeaseInfo) string {
	name := leaseDisplayName(lease)
	state := string(lease.State)
	if state == "" {
		state = string(caffeine.StateActive)
	}
	task := strings.TrimSpace(lease.Task)
	if task != "" {
		return fmt.Sprintf("  • %s (%s) — %s", name, state, task)
	}
	return fmt.Sprintf("  • %s (%s)", name, state)
}

func formatHardwareParts(hw caffeine.HardwareMetrics) string {
	var parts []string
	if hw.HasBattery {
		chargeState := "Discharging"
		if hw.BatteryCharging {
			chargeState = "Charging"
		}
		parts = append(parts, fmt.Sprintf("Battery %.0f%% (%s)", hw.BatteryPercent, chargeState))
	}
	if hw.CPUTempC > 0 {
		parts = append(parts, fmt.Sprintf("CPU %.0f°C", hw.CPUTempC))
	}
	if hw.HasLid {
		lidState := "Open"
		if hw.LidClosed {
			lidState = "Closed"
		}
		parts = append(parts, fmt.Sprintf("Lid %s", lidState))
	}
	return strings.Join(parts, " · ")
}

// FormatHardwareMenuLine formats the disabled hardware telemetry menu row, or returns "" if no sensors are available.
func FormatHardwareMenuLine(hw caffeine.HardwareMetrics) string {
	summary := formatHardwareParts(hw)
	if summary == "" {
		return ""
	}
	return "Hardware: " + summary
}

func formatStateSummary(st caffeine.EngineStatus, offline bool) string {
	if offline {
		return "OFFLINE (Reconnecting...)"
	}

	switch st.State {
	case caffeine.StateActive:
		return "ACTIVE (Sleep Locked)"
	case caffeine.StateCooldown:
		if st.CooldownRemaining > 0 {
			return fmt.Sprintf("COOLDOWN (%s remaining)", formatRemainingSeconds(st.CooldownRemaining))
		}
		return "COOLDOWN"
	case caffeine.StateOverride:
		if st.OverrideRemaining < 0 {
			return "OVERRIDE (Indefinite)"
		}
		if st.OverrideRemaining > 0 {
			return fmt.Sprintf("OVERRIDE (%s remaining)", formatRemainingSeconds(st.OverrideRemaining))
		}
		return "OVERRIDE"
	case caffeine.StateWaitingApproval:
		return "WAITING APPROVAL"
	case caffeine.StateIdle, "":
		return "IDLE (Unlocked)"
	default:
		return string(st.State)
	}
}

// FormatStatusMenuTitle formats the disabled status header menu item text.
func FormatStatusMenuTitle(st caffeine.EngineStatus, offline bool) string {
	return "Status: " + formatStateSummary(st, offline)
}

// FormatTooltip formats the multi-line hover tooltip for the tray icon.
func FormatTooltip(st caffeine.EngineStatus, offline bool) string {
	lines := []string{
		"AgentKit Caffeine: " + formatStateSummary(st, offline),
	}

	if !offline && len(st.Leases) > 0 {
		limit := 3
		if len(st.Leases) < limit {
			limit = len(st.Leases)
		}
		names := make([]string, 0, limit)
		for i := 0; i < limit; i++ {
			names = append(names, leaseDisplayName(st.Leases[i]))
		}
		summary := strings.Join(names, ", ")
		if len(st.Leases) > limit {
			summary += ", ..."
		}
		lines = append(lines, fmt.Sprintf("Leases: %d active (%s)", len(st.Leases), summary))
	}

	if !offline {
		if hw := formatHardwareParts(st.Hardware); hw != "" {
			lines = append(lines, hw)
		}
	}

	if !offline && st.CircuitBreakers.Tripped {
		lines = append(lines, fmt.Sprintf("WARNING: %s", breakerReason(st.CircuitBreakers)))
	}

	return strings.Join(lines, "\n")
}

func formatRemainingSeconds(sec float64) string {
	total := int(math.Ceil(sec))
	if total < 0 {
		return "0s"
	}
	if total < 60 {
		return fmt.Sprintf("%ds", total)
	}
	minutes := total / 60
	remSec := total % 60
	if minutes < 60 {
		if remSec == 0 {
			return fmt.Sprintf("%dm", minutes)
		}
		return fmt.Sprintf("%dm%ds", minutes, remSec)
	}
	hours := minutes / 60
	remMin := minutes % 60
	if remMin == 0 {
		return fmt.Sprintf("%dh", hours)
	}
	return fmt.Sprintf("%dh%dm", hours, remMin)
}
