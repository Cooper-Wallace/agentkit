package tray

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Cooper-Wallace/agentkit/internal/caffeine"
	"github.com/Cooper-Wallace/agentkit/internal/server"
)

// mockMenuItem implements MenuItemHandle in a thread-safe manner for testing.
type mockMenuItem struct {
	mu       sync.RWMutex
	title    string
	tooltip  string
	disabled bool
	clicked  chan struct{}
	children []*mockMenuItem
}

func newMockMenuItem(title, tooltip string) *mockMenuItem {
	return &mockMenuItem{
		title:   title,
		tooltip: tooltip,
		clicked: make(chan struct{}, 16),
	}
}

func (m *mockMenuItem) Clicked() <-chan struct{} {
	return m.clicked
}

func (m *mockMenuItem) Click() {
	m.clicked <- struct{}{}
}

func (m *mockMenuItem) AddSubMenuItem(title, tooltip string) MenuItemHandle {
	child := newMockMenuItem(title, tooltip)
	m.mu.Lock()
	m.children = append(m.children, child)
	m.mu.Unlock()
	return child
}

func (m *mockMenuItem) SetTitle(title string) {
	m.mu.Lock()
	m.title = title
	m.mu.Unlock()
}

func (m *mockMenuItem) Title() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.title
}

func (m *mockMenuItem) Enable() {
	m.mu.Lock()
	m.disabled = false
	m.mu.Unlock()
}

func (m *mockMenuItem) Disable() {
	m.mu.Lock()
	m.disabled = true
	m.mu.Unlock()
}

func (m *mockMenuItem) Disabled() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.disabled
}

func (m *mockMenuItem) FindChild(title string) *mockMenuItem {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, c := range m.children {
		if c.Title() == title {
			return c
		}
	}
	return nil
}

// mockBackend implements Backend in a thread-safe manner for testing.
type mockBackend struct {
	mu       sync.RWMutex
	icon     []byte
	title    string
	tooltip  string
	onTapped func()
	items    []*mockMenuItem
	seps     int
	readyCh  chan struct{}
	quitCh   chan struct{}
	quitOnce sync.Once
	runCount atomic.Int32
}

func newMockBackend() *mockBackend {
	return &mockBackend{
		readyCh: make(chan struct{}),
		quitCh:  make(chan struct{}),
	}
}

func (b *mockBackend) Run(onReady func(), onExit func()) {
	b.runCount.Add(1)
	if onReady != nil {
		onReady()
	}
	close(b.readyCh)
	<-b.quitCh
	if onExit != nil {
		onExit()
	}
}

func (b *mockBackend) Quit() {
	b.quitOnce.Do(func() {
		close(b.quitCh)
	})
}

func (b *mockBackend) SetIcon(iconBytes []byte) {
	cp := make([]byte, len(iconBytes))
	copy(cp, iconBytes)
	b.mu.Lock()
	b.icon = cp
	b.mu.Unlock()
}

func (b *mockBackend) Icon() []byte {
	b.mu.RLock()
	defer b.mu.RUnlock()
	cp := make([]byte, len(b.icon))
	copy(cp, b.icon)
	return cp
}

func (b *mockBackend) SetTitle(title string) {
	b.mu.Lock()
	b.title = title
	b.mu.Unlock()
}

func (b *mockBackend) SetTooltip(tooltip string) {
	b.mu.Lock()
	b.tooltip = tooltip
	b.mu.Unlock()
}

func (b *mockBackend) Tooltip() string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.tooltip
}

func (b *mockBackend) SetOnTapped(fn func()) {
	b.mu.Lock()
	b.onTapped = fn
	b.mu.Unlock()
}

func (b *mockBackend) Tap() {
	b.mu.RLock()
	fn := b.onTapped
	b.mu.RUnlock()
	if fn != nil {
		fn()
	}
}

func (b *mockBackend) AddMenuItem(title, tooltip string) MenuItemHandle {
	item := newMockMenuItem(title, tooltip)
	b.mu.Lock()
	b.items = append(b.items, item)
	b.mu.Unlock()
	return item
}

func (b *mockBackend) AddSeparator() {
	b.mu.Lock()
	b.seps++
	b.mu.Unlock()
}

func (b *mockBackend) ItemByIndex(idx int) *mockMenuItem {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if idx < 0 || idx >= len(b.items) {
		return nil
	}
	return b.items[idx]
}

func (b *mockBackend) FindItemByPrefix(prefix string) *mockMenuItem {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, it := range b.items {
		if strings.HasPrefix(it.Title(), prefix) {
			return it
		}
	}
	return nil
}

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}

func unusedLoopbackPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen ephemeral port: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func TestIconForStatus_ValidPNGsAndWarningDiffers(t *testing.T) {
	states := []caffeine.State{
		caffeine.StateIdle,
		caffeine.StateActive,
		caffeine.StateCooldown,
		caffeine.StateOverride,
		caffeine.StateWaitingApproval,
	}

	for _, state := range states {
		normalBytes := IconForStatus(caffeine.EngineStatus{State: state}, false)
		img, err := png.Decode(bytes.NewReader(normalBytes))
		if err != nil {
			t.Fatalf("state %s normal icon invalid PNG: %v", state, err)
		}
		if img.Bounds().Dx() != 64 || img.Bounds().Dy() != 64 {
			t.Fatalf("state %s expected 64x64 image, got %dx%d", state, img.Bounds().Dx(), img.Bounds().Dy())
		}

		warnBytes := IconForStatus(caffeine.EngineStatus{
			State:           state,
			CircuitBreakers: caffeine.CircuitBreakerStatus{Tripped: true, Reason: "thermal limit"},
		}, false)
		warnImg, err := png.Decode(bytes.NewReader(warnBytes))
		if err != nil {
			t.Fatalf("state %s warning icon invalid PNG: %v", state, err)
		}
		if warnImg.Bounds().Dx() != 64 || warnImg.Bounds().Dy() != 64 {
			t.Fatalf("state %s warning expected 64x64 image, got %dx%d", state, warnImg.Bounds().Dx(), warnImg.Bounds().Dy())
		}
		if bytes.Equal(normalBytes, warnBytes) {
			t.Fatalf("state %s warning badge icon should differ from normal icon", state)
		}
	}

	offlineBytes := IconForStatus(caffeine.EngineStatus{
		State:           caffeine.StateActive,
		CircuitBreakers: caffeine.CircuitBreakerStatus{Tripped: true},
	}, true)
	offImg, err := png.Decode(bytes.NewReader(offlineBytes))
	if err != nil {
		t.Fatalf("offline icon invalid PNG: %v", err)
	}
	if offImg.Bounds().Dx() != 64 || offImg.Bounds().Dy() != 64 {
		t.Fatalf("offline expected 64x64 image, got %dx%d", offImg.Bounds().Dx(), offImg.Bounds().Dy())
	}

	// Verify StateColor hex mappings
	if got := StateColor(caffeine.StateActive, false); got.R != 0x00 || got.G != 0xe5 || got.B != 0xff {
		t.Fatalf("unexpected ACTIVE color: %+v", got)
	}
	if got := StateColor(caffeine.StateIdle, true); got.R != 0x4b || got.G != 0x55 || got.B != 0x63 {
		t.Fatalf("unexpected offline color: %+v", got)
	}
}

func TestFormatHelpers_StatesOfflineAndBreakerWarnings(t *testing.T) {
	cases := []struct {
		name         string
		status       caffeine.EngineStatus
		offline      bool
		wantTitle    []string
		wantTooltip  []string
	}{
		{
			name:        "idle",
			status:      caffeine.EngineStatus{State: caffeine.StateIdle},
			wantTitle:   []string{"IDLE"},
			wantTooltip: []string{"IDLE"},
		},
		{
			name:        "active with leases",
			status:      caffeine.EngineStatus{State: caffeine.StateActive, ActiveLeases: 2},
			wantTitle:   []string{"ACTIVE", "2"},
			wantTooltip: []string{"ACTIVE", "2"},
		},
		{
			name:        "cooldown",
			status:      caffeine.EngineStatus{State: caffeine.StateCooldown, CooldownRemaining: 42},
			wantTitle:   []string{"COOLDOWN", "42s"},
			wantTooltip: []string{"COOLDOWN", "42s"},
		},
		{
			name:        "override finite",
			status:      caffeine.EngineStatus{State: caffeine.StateOverride, OverrideActive: true, OverrideRemaining: 1800},
			wantTitle:   []string{"OVERRIDE", "30m"},
			wantTooltip: []string{"OVERRIDE", "30m"},
		},
		{
			name:        "override indefinite",
			status:      caffeine.EngineStatus{State: caffeine.StateOverride, OverrideActive: true, OverrideRemaining: -1},
			wantTitle:   []string{"OVERRIDE", "Indefinite"},
			wantTooltip: []string{"OVERRIDE", "Indefinite"},
		},
		{
			name:        "waiting approval",
			status:      caffeine.EngineStatus{State: caffeine.StateWaitingApproval},
			wantTitle:   []string{"WAITING APPROVAL"},
			wantTooltip: []string{"WAITING APPROVAL"},
		},
		{
			name:        "offline",
			status:      caffeine.EngineStatus{State: caffeine.StateActive},
			offline:     true,
			wantTitle:   []string{"OFFLINE"},
			wantTooltip: []string{"OFFLINE"},
		},
		{
			name: "circuit breaker tripped",
			status: caffeine.EngineStatus{
				State: caffeine.StateIdle,
				CircuitBreakers: caffeine.CircuitBreakerStatus{
					Tripped: true,
					Reason:  "CPU temp 95C exceeded 92C",
				},
			},
			wantTitle:   []string{"IDLE", "BREAKER"},
			wantTooltip: []string{"IDLE", "Warning", "CPU temp 95C exceeded 92C"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			title := FormatStatusMenuTitle(tc.status, tc.offline)
			for _, sub := range tc.wantTitle {
				if !strings.Contains(title, sub) {
					t.Errorf("FormatStatusMenuTitle() = %q, want substring %q", title, sub)
				}
			}
			tooltip := FormatTooltip(tc.status, tc.offline)
			for _, sub := range tc.wantTooltip {
				if !strings.Contains(tooltip, sub) {
					t.Errorf("FormatTooltip() = %q, want substring %q", tooltip, sub)
				}
			}
		})
	}
}

func TestOpenURL_RejectsNonHTTP(t *testing.T) {
	badURLs := []string{
		"",
		"javascript:alert(1)",
		"file:///etc/passwd",
		"ftp://127.0.0.1:18820",
		"http://",
		"https://",
	}

	for _, u := range badURLs {
		if err := OpenURL(u); err == nil {
			t.Errorf("OpenURL(%q) expected error, got nil", u)
		}
	}
}

func TestController_Run_CheckDesktopFails_SafeDegrade(t *testing.T) {
	mb := newMockBackend()
	daemonStarted := false

	ctrl := NewController(Config{
		Host:    "127.0.0.1",
		Port:    unusedLoopbackPort(t),
		Backend: mb,
		CheckDesktop: func() error {
			return errors.New("no D-Bus session")
		},
		StartEmbeddedDaemon: func(host string, port int) (EmbeddedServer, error) {
			daemonStarted = true
			return nil, errors.New("should not start")
		},
	})

	err := ctrl.Run(context.Background())
	if err == nil {
		t.Fatal("expected CheckDesktop error, got nil")
	}
	if daemonStarted {
		t.Fatal("embedded daemon must not start when CheckDesktop fails")
	}
	if mb.runCount.Load() != 0 {
		t.Fatalf("tray Backend.Run must not run when CheckDesktop fails, got %d", mb.runCount.Load())
	}
}

type trackingEmbeddedServer struct {
	*server.Server
	stopped atomic.Bool
}

func (s *trackingEmbeddedServer) Stop(ctx context.Context) error {
	s.stopped.Store(true)
	return s.Server.Stop(ctx)
}

func TestController_Run_EmbeddedDaemonLifecycle(t *testing.T) {
	mb := newMockBackend()
	port := unusedLoopbackPort(t)

	var (
		openedMu   sync.Mutex
		openedURLs []string
		srvRef     *trackingEmbeddedServer
	)

	ctrl := NewController(Config{
		Host:         "127.0.0.1",
		Port:         port,
		Backend:      mb,
		CheckDesktop: func() error { return nil },
		URLOpener: func(u string) error {
			openedMu.Lock()
			openedURLs = append(openedURLs, u)
			openedMu.Unlock()
			return nil
		},
		StartEmbeddedDaemon: func(host string, p int) (EmbeddedServer, error) {
			engCfg := caffeine.DefaultEngineConfig()
			engCfg.CooldownDuration = 5 * time.Second
			eng := caffeine.NewEngine(engCfg, caffeine.NewMockInhibitor(), caffeine.NewMockHardwareReader())
			s := server.NewServer(server.ServerConfig{Host: host, Port: p}, eng)
			if err := s.Start(); err != nil {
				_ = eng.Close()
				return nil, err
			}
			srvRef = &trackingEmbeddedServer{Server: s}
			return srvRef, nil
		},
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- ctrl.Run(ctx)
	}()

	<-mb.readyCh

	if !ctrl.OwnsDaemon() {
		t.Fatal("expected OwnsDaemon() == true for embedded daemon")
	}
	expectedURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	if ctrl.DashboardURL() != expectedURL {
		t.Fatalf("expected DashboardURL %q, got %q", expectedURL, ctrl.DashboardURL())
	}

	statusItem := mb.ItemByIndex(0)
	forceAwake := mb.ItemByIndex(1)
	releaseItem := mb.ItemByIndex(2)
	openDetails := mb.ItemByIndex(3)
	quitItem := mb.ItemByIndex(4)

	if statusItem == nil || !statusItem.Disabled() {
		t.Fatalf("expected disabled status header item, got %+v", statusItem)
	}
	if quitItem == nil || quitItem.Title() != "Quit" {
		t.Fatalf("expected Quit item for owned daemon, got %+v", quitItem)
	}
	if !releaseItem.Disabled() {
		t.Fatal("expected Release Lock disabled in initial IDLE state")
	}

	// Engine state change -> ACTIVE
	if _, err := srvRef.Engine().Notify("sess-1", "active", "agent", "work", 123); err != nil {
		t.Fatalf("notify active: %v", err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		return strings.Contains(statusItem.Title(), "ACTIVE") && !releaseItem.Disabled()
	}, "tray update to ACTIVE and Release Lock enabled")

	// Trigger Force Awake -> 1 Hour
	sub1h := forceAwake.FindChild("1 Hour")
	if sub1h == nil {
		t.Fatal("missing '1 Hour' submenu item")
	}
	sub1h.Click()
	waitUntil(t, 2*time.Second, func() bool {
		return strings.Contains(statusItem.Title(), "OVERRIDE") &&
			strings.Contains(mb.Tooltip(), "OVERRIDE")
	}, "override state after clicking 1 Hour")

	// Clear active session so Release Lock returns engine cleanly to IDLE
	if _, err := srvRef.Engine().Notify("sess-1", "idle", "", "", 0); err != nil {
		t.Fatalf("notify idle: %v", err)
	}

	// Trigger Release Lock
	releaseItem.Click()
	waitUntil(t, 2*time.Second, func() bool {
		return strings.Contains(statusItem.Title(), "IDLE") && releaseItem.Disabled()
	}, "IDLE state after clicking Release Lock")

	// Test left-click + Open Details menu item
	mb.Tap()
	openDetails.Click()
	waitUntil(t, 2*time.Second, func() bool {
		openedMu.Lock()
		defer openedMu.Unlock()
		return len(openedURLs) == 2
	}, "URLOpener called twice")

	// Quit via menu item
	quitItem.Click()

	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("Controller.Run returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Controller.Run did not exit after Quit")
	}

	// Close underlying engine created for embedded server test
	_ = srvRef.Engine().Close()

	if !srvRef.stopped.Load() {
		t.Fatal("expected embedded server Stop to be called on exit")
	}
}

func TestController_Run_AttachedExternalDaemonLifecycle(t *testing.T) {
	var (
		mu             sync.Mutex
		overrideCalls  []string
		cancelCalls    int
		sseClients     = make(map[chan caffeine.EngineStatus]struct{})
		dropSSE        atomic.Bool
		currentStatus  = caffeine.EngineStatus{State: caffeine.StateIdle}
		handlerClosed  atomic.Bool
	)

	broadcast := func(st caffeine.EngineStatus) {
		mu.Lock()
		currentStatus = st
		for ch := range sseClients {
			select {
			case ch <- st:
			default:
			}
		}
		mu.Unlock()
	}

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/status":
			mu.Lock()
			st := currentStatus
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(st)
		case "/override":
			var body struct {
				Enabled  bool   `json:"enabled"`
				Duration string `json:"duration"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			overrideCalls = append(overrideCalls, body.Duration)
			mu.Unlock()
			st := caffeine.EngineStatus{
				State:             caffeine.StateOverride,
				Inhibited:         true,
				OverrideActive:    true,
				OverrideRemaining: 1800,
			}
			broadcast(st)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(st)
		case "/cancel":
			mu.Lock()
			cancelCalls++
			mu.Unlock()
			st := caffeine.EngineStatus{State: caffeine.StateIdle}
			broadcast(st)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(st)
		case "/events":
			if dropSSE.Load() {
				http.Error(w, "unavailable", http.StatusServiceUnavailable)
				return
			}
			flusher, ok := w.(http.Flusher)
			if !ok {
				http.Error(w, "no flusher", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-cache")

			ch := make(chan caffeine.EngineStatus, 8)
			mu.Lock()
			initSt := currentStatus
			sseClients[ch] = struct{}{}
			mu.Unlock()
			defer func() {
				mu.Lock()
				delete(sseClients, ch)
				mu.Unlock()
				handlerClosed.Store(true)
			}()

			data, _ := json.Marshal(initSt)
			_, _ = fmt.Fprintf(w, "event: state_change\ndata: %s\n\n", string(data))
			flusher.Flush()

			for {
				select {
				case <-r.Context().Done():
					return
				case st, ok := <-ch:
					if !ok {
						return
					}
					b, _ := json.Marshal(st)
					_, _ = fmt.Fprintf(w, "event: state_change\ndata: %s\n\n", string(b))
					flusher.Flush()
				}
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	parsed, err := url.Parse(ts.URL)
	if err != nil {
		t.Fatalf("parse httptest URL: %v", err)
	}
	host, portStr, err := net.SplitHostPort(parsed.Host)
	if err != nil {
		t.Fatalf("split host port: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("atoi port: %v", err)
	}

	mb := newMockBackend()
	embeddedStarted := atomic.Bool{}

	ctrl := NewController(Config{
		Host:               host,
		Port:               port,
		Backend:            mb,
		InitialReconnectMs: 50,
		CheckDesktop:       func() error { return nil },
		StartEmbeddedDaemon: func(h string, p int) (EmbeddedServer, error) {
			embeddedStarted.Store(true)
			return nil, errors.New("should not start embedded daemon")
		},
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- ctrl.Run(ctx)
	}()

	<-mb.readyCh

	if ctrl.OwnsDaemon() {
		t.Fatal("expected OwnsDaemon() == false when external daemon is reachable")
	}
	if embeddedStarted.Load() {
		t.Fatal("embedded daemon should not start when external daemon is reachable")
	}

	statusItem := mb.ItemByIndex(0)
	forceAwake := mb.ItemByIndex(1)
	releaseItem := mb.ItemByIndex(2)
	quitItem := mb.ItemByIndex(4)

	if quitItem == nil || quitItem.Title() != "Quit Tray" {
		t.Fatalf("expected 'Quit Tray' menu item when attached, got %+v", quitItem)
	}

	// Push ACTIVE state over SSE
	broadcast(caffeine.EngineStatus{
		State:        caffeine.StateActive,
		Inhibited:    true,
		ActiveLeases: 1,
	})
	waitUntil(t, 2*time.Second, func() bool {
		return strings.Contains(statusItem.Title(), "ACTIVE") && !releaseItem.Disabled()
	}, "SSE ACTIVE update")

	// Click Force Awake -> 30 Minutes -> POST /override
	sub30m := forceAwake.FindChild("30 Minutes")
	if sub30m == nil {
		t.Fatal("missing '30 Minutes' submenu item")
	}
	sub30m.Click()
	waitUntil(t, 2*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(overrideCalls) == 1 && overrideCalls[0] == "30m" &&
			strings.Contains(statusItem.Title(), "OVERRIDE")
	}, "POST /override dispatched and status updated")

	// Click Release Lock -> POST /cancel
	releaseItem.Click()
	waitUntil(t, 2*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return cancelCalls == 1 && strings.Contains(statusItem.Title(), "IDLE")
	}, "POST /cancel dispatched and status returned to IDLE")

	// Simulate SSE disconnect -> tray marks OFFLINE
	dropSSE.Store(true)
	mu.Lock()
	for ch := range sseClients {
		close(ch)
		delete(sseClients, ch)
	}
	mu.Unlock()

	waitUntil(t, 2*time.Second, func() bool {
		return strings.Contains(statusItem.Title(), "OFFLINE") &&
			strings.Contains(mb.Tooltip(), "OFFLINE")
	}, "OFFLINE state when SSE disconnects")

	// Quit Tray and verify external server remains reachable (not stopped)
	quitItem.Click()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("Controller.Run returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Controller.Run did not exit after Quit Tray")
	}

	// External server must still respond to /status
	resp, err := http.Get(ts.URL + "/status")
	if err != nil {
		t.Fatalf("external server should still be running after Quit Tray: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected external server 200 OK, got %d", resp.StatusCode)
	}
	_ = handlerClosed.Load()
}
