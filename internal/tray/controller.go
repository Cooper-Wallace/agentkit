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
	URLOpener           func(string) error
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
	if cfg.URLOpener == nil {
		cfg.URLOpener = OpenURL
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

// DashboardURL returns the HTTP base URL for the active daemon's status/dashboard endpoint.
func (c *Controller) DashboardURL() string {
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
		c.cfg.Backend.SetOnTapped(func() {
			if err := c.cfg.URLOpener(c.DashboardURL()); err != nil {
				c.logf("failed to open dashboard URL: %v", err)
			}
		})

		statusItem := c.cfg.Backend.AddMenuItem(FormatStatusMenuTitle(initStatus, initOffline), "Current caffeine engine status")
		statusItem.Disable()

		c.cfg.Backend.AddSeparator()

		forceAwakeItem := c.cfg.Backend.AddMenuItem("Force Awake", "Manually hold wake lock")
		override30m := forceAwakeItem.AddSubMenuItem("30 Minutes", "Force awake for 30 minutes")
		override1h := forceAwakeItem.AddSubMenuItem("1 Hour", "Force awake for 1 hour")
		override2h := forceAwakeItem.AddSubMenuItem("2 Hours", "Force awake for 2 hours")
		overrideIndef := forceAwakeItem.AddSubMenuItem("Indefinite", "Force awake indefinitely")

		releaseItem := c.cfg.Backend.AddMenuItem("Release Lock", "Cancel active override or cooldown")
		c.cfg.Backend.AddSeparator()
		openDetailsItem := c.cfg.Backend.AddMenuItem("Open Details", "Open caffeine dashboard in browser")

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

			if canReleaseLock(st, offline) {
				releaseItem.Enable()
			} else {
				releaseItem.Disable()
			}
		}

		// Set initial releaseItem enabled/disabled state.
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
				case <-openDetailsItem.Clicked():
					if err := c.cfg.URLOpener(c.DashboardURL()); err != nil {
						c.logf("failed to open details URL: %v", err)
					}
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
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.DashboardURL()+"/status", nil)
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
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.DashboardURL()+"/events", nil)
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

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.DashboardURL()+path, reader)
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

// FormatStatusMenuTitle formats the disabled status header menu item text.
func FormatStatusMenuTitle(st caffeine.EngineStatus, offline bool) string {
	if offline {
		return "Status: OFFLINE"
	}

	var base string
	switch st.State {
	case caffeine.StateActive:
		if st.ActiveLeases > 0 {
			base = fmt.Sprintf("Status: ACTIVE (%d active)", st.ActiveLeases)
		} else {
			base = "Status: ACTIVE"
		}
	case caffeine.StateCooldown:
		if st.CooldownRemaining > 0 {
			base = fmt.Sprintf("Status: COOLDOWN (%s)", formatRemainingSeconds(st.CooldownRemaining))
		} else {
			base = "Status: COOLDOWN"
		}
	case caffeine.StateOverride:
		if st.OverrideRemaining < 0 {
			base = "Status: OVERRIDE (Indefinite)"
		} else if st.OverrideRemaining > 0 {
			base = fmt.Sprintf("Status: OVERRIDE (%s)", formatRemainingSeconds(st.OverrideRemaining))
		} else {
			base = "Status: OVERRIDE"
		}
	case caffeine.StateWaitingApproval:
		base = "Status: WAITING APPROVAL"
	case caffeine.StateIdle:
		base = "Status: IDLE"
	default:
		if st.State != "" {
			base = fmt.Sprintf("Status: %s", st.State)
		} else {
			base = "Status: IDLE"
		}
	}

	if st.CircuitBreakers.Tripped {
		base += " [SAFETY BREAKER TRIPPED]"
	}
	return base
}

// FormatTooltip formats the hover tooltip for the tray icon, including safety breaker warnings when tripped.
func FormatTooltip(st caffeine.EngineStatus, offline bool) string {
	if offline {
		return "AgentKit Caffeine: OFFLINE (Daemon unreachable)"
	}

	var line string
	switch st.State {
	case caffeine.StateActive:
		if st.ActiveLeases > 0 {
			line = fmt.Sprintf("AgentKit Caffeine: ACTIVE (%d active lease(s))", st.ActiveLeases)
		} else {
			line = "AgentKit Caffeine: ACTIVE"
		}
	case caffeine.StateCooldown:
		if st.CooldownRemaining > 0 {
			line = fmt.Sprintf("AgentKit Caffeine: COOLDOWN (%s remaining)", formatRemainingSeconds(st.CooldownRemaining))
		} else {
			line = "AgentKit Caffeine: COOLDOWN"
		}
	case caffeine.StateOverride:
		if st.OverrideRemaining < 0 {
			line = "AgentKit Caffeine: OVERRIDE (Indefinite)"
		} else if st.OverrideRemaining > 0 {
			line = fmt.Sprintf("AgentKit Caffeine: OVERRIDE (%s remaining)", formatRemainingSeconds(st.OverrideRemaining))
		} else {
			line = "AgentKit Caffeine: OVERRIDE"
		}
	case caffeine.StateWaitingApproval:
		line = "AgentKit Caffeine: WAITING APPROVAL"
	case caffeine.StateIdle:
		line = "AgentKit Caffeine: IDLE"
	default:
		if st.State != "" {
			line = fmt.Sprintf("AgentKit Caffeine: %s", st.State)
		} else {
			line = "AgentKit Caffeine: IDLE"
		}
	}

	if st.CircuitBreakers.Tripped {
		reason := strings.TrimSpace(st.CircuitBreakers.Reason)
		if reason == "" {
			reason = "hardware safety limit exceeded"
		}
		line += fmt.Sprintf("\nWarning: Hardware safety breaker tripped (%s)", reason)
	}

	return line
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
