package tray

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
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
	hidden   bool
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

func (m *mockMenuItem) Show() {
	m.mu.Lock()
	m.hidden = false
	m.mu.Unlock()
}

func (m *mockMenuItem) Hide() {
	m.mu.Lock()
	m.hidden = true
	m.mu.Unlock()
}

func (m *mockMenuItem) IsHidden() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.hidden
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
	mu                  sync.RWMutex
	icon                []byte
	title               string
	tooltip             string
	lastTooltipTitle    string
	lastTooltipSubtitle string
	onTapped            func()
	onTappedSet         bool
	items               []*mockMenuItem
	seps                int
	readyCh             chan struct{}
	quitCh              chan struct{}
	quitOnce            sync.Once
	runCount            atomic.Int32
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
	b.lastTooltipTitle = tooltip
	b.lastTooltipSubtitle = ""
	b.mu.Unlock()
}

func (b *mockBackend) SetRichTooltip(title, subtitle string) {
	b.mu.Lock()
	b.lastTooltipTitle = title
	b.lastTooltipSubtitle = subtitle
	if subtitle != "" {
		b.tooltip = title + "\n" + subtitle
	} else {
		b.tooltip = title
	}
	b.mu.Unlock()
}

func (b *mockBackend) Tooltip() string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.tooltip
}

func (b *mockBackend) TooltipTitle() string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.lastTooltipTitle
}

func (b *mockBackend) TooltipSubtitle() string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.lastTooltipSubtitle
}

func (b *mockBackend) SetOnTapped(fn func()) {
	b.mu.Lock()
	b.onTapped = fn
	b.onTappedSet = true
	b.mu.Unlock()
}

func (b *mockBackend) OnTappedSet() bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.onTappedSet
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

func (b *mockBackend) AllItemTitles() []string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	titles := make([]string, 0, len(b.items))
	for _, it := range b.items {
		titles = append(titles, it.Title())
	}
	return titles
}

func assertNoForbiddenStrings(t *testing.T, mb *mockBackend, forbidden ...string) {
	t.Helper()
	tooltip := mb.Tooltip()
	titles := mb.AllItemTitles()
	for _, f := range forbidden {
		if strings.Contains(tooltip, f) {
			t.Fatalf("tooltip %q must not contain %q", tooltip, f)
		}
		for _, title := range titles {
			if strings.Contains(title, f) {
				t.Fatalf("menu item title %q must not contain %q", title, f)
			}
		}
	}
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

	// Verify warm espresso/crema StateColor hex mappings
	if got := StateColor(caffeine.StateActive, false); got.R != 0xc9 || got.G != 0x8a || got.B != 0x4c || got.A != 0xff {
		t.Fatalf("unexpected ACTIVE color: %+v", got)
	}
	if got := StateColor(caffeine.StateCooldown, false); got.R != 0xad || got.G != 0x6a || got.B != 0x3b || got.A != 0xff {
		t.Fatalf("unexpected COOLDOWN color: %+v", got)
	}
	if got := StateColor(caffeine.StateOverride, false); got.R != 0xb5 || got.G != 0x76 || got.B != 0x42 || got.A != 0xff {
		t.Fatalf("unexpected OVERRIDE color: %+v", got)
	}
	if got := StateColor(caffeine.StateWaitingApproval, false); got.R != 0xbd || got.G != 0x62 || got.B != 0x38 || got.A != 0xff {
		t.Fatalf("unexpected WAITING_APPROVAL color: %+v", got)
	}
	if got := StateColor(caffeine.StateIdle, false); got.R != 0x9e || got.G != 0x8b || got.B != 0x7d || got.A != 0xff {
		t.Fatalf("unexpected IDLE color: %+v", got)
	}
	if got := StateColor(caffeine.StateIdle, true); got.R != 0x6e || got.G != 0x59 || got.B != 0x4d || got.A != 0xff {
		t.Fatalf("unexpected offline color: %+v", got)
	}

	assertPixelRGBA := func(label string, pngBytes []byte, x, y int, want color.RGBA) {
		t.Helper()
		decoded, err := png.Decode(bytes.NewReader(pngBytes))
		if err != nil {
			t.Fatalf("%s decode: %v", label, err)
		}
		got := color.RGBAModel.Convert(decoded.At(x, y)).(color.RGBA)
		if got != want {
			t.Fatalf("%s pixel (%d,%d) = %+v, want %+v", label, x, y, got, want)
		}
	}

	hasSteamPixels := func(label string, pngBytes []byte) (bool, []color.RGBA) {
		t.Helper()
		decoded, err := png.Decode(bytes.NewReader(pngBytes))
		if err != nil {
			t.Fatalf("%s decode: %v", label, err)
		}
		var opaqueColors []color.RGBA
		for y := 10; y <= 21; y++ {
			for x := 14; x <= 40; x++ {
				c := color.RGBAModel.Convert(decoded.At(x, y)).(color.RGBA)
				if c.A > 0 {
					if c.A == 0xff {
						opaqueColors = append(opaqueColors, c)
					}
				}
			}
		}
		// Check whether any pixel in the steam region has non-zero alpha.
		for y := 10; y <= 21; y++ {
			for x := 14; x <= 40; x++ {
				if color.RGBAModel.Convert(decoded.At(x, y)).(color.RGBA).A > 0 {
					return true, opaqueColors
				}
			}
		}
		return false, opaqueColors
	}

	assertSteamColored := func(label string, pngBytes []byte, want color.RGBA) {
		t.Helper()
		has, opaqueColors := hasSteamPixels(label, pngBytes)
		if !has {
			t.Fatalf("expected steam pixels on %s icon", label)
		}
		if len(opaqueColors) == 0 {
			t.Fatalf("expected opaque centerline steam pixels on %s icon", label)
		}
		for _, c := range opaqueColors {
			if c != want {
				t.Fatalf("%s steam pixel = %+v, want %+v", label, c, want)
			}
		}
	}

	consistentCream := color.RGBA{R: 0xf4, G: 0xee, B: 0xe6, A: 0xff}
	mutedTaupe := color.RGBA{R: 0x9e, G: 0x8b, B: 0x7d, A: 0xff}
	recessDark := color.RGBA{R: 0x16, G: 0x11, B: 0x0e, A: 0xff}
	overrideDot := color.RGBA{R: 0xd9, G: 0x90, B: 0x44, A: 0xff}
	transparent := color.RGBA{R: 0, G: 0, B: 0, A: 0}

	activeBytes := IconForStatus(caffeine.EngineStatus{State: caffeine.StateActive}, false)
	assertPixelRGBA("active transparent corner", activeBytes, 0, 0, transparent)
	assertPixelRGBA("active mug body", activeBytes, 14, 36, consistentCream)
	assertPixelRGBA("active power stem", activeBytes, 27, 34, StateColor(caffeine.StateActive, false))
	assertPixelRGBA("active power bottom arc", activeBytes, 27, 45, StateColor(caffeine.StateActive, false))
	assertPixelRGBA("active no override dot", activeBytes, 51, 51, transparent)
	assertSteamColored("active", activeBytes, StateColor(caffeine.StateActive, false))

	cooldownBytes := IconForStatus(caffeine.EngineStatus{State: caffeine.StateCooldown}, false)
	assertPixelRGBA("cooldown transparent corner", cooldownBytes, 0, 0, transparent)
	assertPixelRGBA("cooldown mug body", cooldownBytes, 14, 36, consistentCream)
	assertPixelRGBA("cooldown power stem", cooldownBytes, 27, 34, StateColor(caffeine.StateCooldown, false))
	assertPixelRGBA("cooldown power bottom arc", cooldownBytes, 27, 45, StateColor(caffeine.StateCooldown, false))
	assertPixelRGBA("cooldown no override dot", cooldownBytes, 51, 51, transparent)
	assertSteamColored("cooldown", cooldownBytes, StateColor(caffeine.StateCooldown, false))

	overrideBytes := IconForStatus(caffeine.EngineStatus{State: caffeine.StateOverride}, false)
	assertPixelRGBA("override transparent corner", overrideBytes, 0, 0, transparent)
	assertPixelRGBA("override mug body", overrideBytes, 14, 36, consistentCream)
	assertPixelRGBA("override power stem", overrideBytes, 27, 34, StateColor(caffeine.StateOverride, false))
	assertPixelRGBA("override power bottom arc", overrideBytes, 27, 45, StateColor(caffeine.StateOverride, false))
	assertPixelRGBA("override bottom-right dot", overrideBytes, 51, 51, overrideDot)
	assertPixelRGBA("override bottom-right dot cutout border", overrideBytes, 51, 43, recessDark)
	assertSteamColored("override", overrideBytes, StateColor(caffeine.StateOverride, false))

	waitingBytes := IconForStatus(caffeine.EngineStatus{State: caffeine.StateWaitingApproval}, false)
	assertPixelRGBA("waiting mug body", waitingBytes, 14, 36, consistentCream)
	assertPixelRGBA("waiting power stem", waitingBytes, 27, 34, StateColor(caffeine.StateWaitingApproval, false))
	assertPixelRGBA("waiting power bottom arc", waitingBytes, 27, 45, StateColor(caffeine.StateWaitingApproval, false))
	assertPixelRGBA("waiting no override dot", waitingBytes, 51, 51, transparent)
	assertSteamColored("waiting", waitingBytes, StateColor(caffeine.StateWaitingApproval, false))

	idleBytes := IconForStatus(caffeine.EngineStatus{State: caffeine.StateIdle}, false)
	assertPixelRGBA("idle transparent corner", idleBytes, 0, 0, transparent)
	assertPixelRGBA("idle mug body", idleBytes, 14, 36, consistentCream)
	assertPixelRGBA("idle blank mug center top", idleBytes, 27, 34, consistentCream)
	assertPixelRGBA("idle blank mug center bottom", idleBytes, 27, 45, consistentCream)
	assertPixelRGBA("idle no override dot", idleBytes, 51, 51, transparent)
	if has, _ := hasSteamPixels("idle", idleBytes); has {
		t.Fatal("expected no steam pixels on idle icon")
	}

	assertPixelRGBA("offline transparent corner", offlineBytes, 0, 0, transparent)
	assertPixelRGBA("offline mug body", offlineBytes, 14, 36, mutedTaupe)
	assertPixelRGBA("offline blank mug center", offlineBytes, 27, 34, mutedTaupe)
	assertPixelRGBA("offline no override dot", offlineBytes, 51, 51, transparent)
	if has, _ := hasSteamPixels("offline", offlineBytes); has {
		t.Fatal("expected no steam pixels on offline icon")
	}

	warnActiveBytes := IconForStatus(caffeine.EngineStatus{
		State:           caffeine.StateActive,
		CircuitBreakers: caffeine.CircuitBreakerStatus{Tripped: true, ThermalTripped: true, Reason: "thermal limit"},
	}, false)
	assertPixelRGBA("warning transparent corner", warnActiveBytes, 0, 0, transparent)
	assertPixelRGBA("warning consistent mug body", warnActiveBytes, 14, 36, consistentCream)
	assertPixelRGBA("warning blank mug center top", warnActiveBytes, 27, 34, consistentCream)
	assertPixelRGBA("warning blank mug center bottom", warnActiveBytes, 27, 45, consistentCream)
	assertPixelRGBA("warning no override dot", warnActiveBytes, 51, 51, transparent)
	if has, _ := hasSteamPixels("warning", warnActiveBytes); has {
		t.Fatal("expected no steam pixels on warning icon")
	}
	assertPixelRGBA("warning dot fill", warnActiveBytes, 51, 13, color.RGBA{R: 0xc4, G: 0x55, B: 0x4d, A: 0xff})
	assertPixelRGBA("warning dot border", warnActiveBytes, 51, 5, consistentCream)
}

func TestFormatHelpers_StatesOfflineAndBreakerWarnings(t *testing.T) {
	cases := []struct {
		name          string
		status        caffeine.EngineStatus
		offline       bool
		wantTitle     []string
		wantTooltip   []string
		forbidTooltip []string
	}{
		{
			name:          "idle",
			status:        caffeine.EngineStatus{State: caffeine.StateIdle},
			wantTitle:     []string{"Caffeine · Inactive"},
			wantTooltip:   []string{"AgentKit Caffeine · Inactive"},
			forbidTooltip: []string{"\n", "Battery", "CPU", "Lid", "Enabled by", "running", "active thread"},
		},
		{
			name: "active with 1 thread hides thread IDs",
			status: caffeine.EngineStatus{
				State:        caffeine.StateActive,
				ActiveLeases: 1,
				Leases: []caffeine.LeaseInfo{
					{SessionID: "subagent-42", AgentName: "agent-alpha", State: caffeine.StateActive, Task: "tests"},
				},
			},
			wantTitle:     []string{"Caffeine · Active"},
			wantTooltip:   []string{"AgentKit Caffeine · Active\n1 active thread"},
			forbidTooltip: []string{"Enabled by", "subagent-42", "agent-alpha", "tests", "Battery", "CPU", "Lid"},
		},
		{
			name: "active with leases and healthy hardware omits telemetry and thread IDs",
			status: caffeine.EngineStatus{
				State:        caffeine.StateActive,
				ActiveLeases: 2,
				Leases: []caffeine.LeaseInfo{
					{SessionID: "subagent-42", AgentName: "agent-alpha", State: caffeine.StateActive, Task: "tests"},
					{SessionID: "subagent-43", AgentName: "agent-beta", State: caffeine.StateActive, Task: "lint"},
				},
				Hardware: caffeine.HardwareMetrics{
					HasBattery:      true,
					BatteryPercent:  92,
					BatteryCharging: false,
					CPUTempC:        41,
					HasLid:          true,
					LidClosed:       false,
				},
			},
			wantTitle:     []string{"Caffeine · Active"},
			wantTooltip:   []string{"AgentKit Caffeine · Active\n2 active threads"},
			forbidTooltip: []string{"Enabled by", "subagent-42", "subagent-43", "agent-alpha", "agent-beta", "tests", "lint", "Battery", "CPU", "Lid"},
		},
		{
			name: "active with 4 leases reports aggregate count only",
			status: caffeine.EngineStatus{
				State:        caffeine.StateActive,
				ActiveLeases: 4,
				Leases: []caffeine.LeaseInfo{
					{SessionID: "subagent-1", State: caffeine.StateActive},
					{SessionID: "subagent-2", State: caffeine.StateActive},
					{SessionID: "subagent-3", State: caffeine.StateActive},
					{SessionID: "subagent-4", State: caffeine.StateActive},
				},
			},
			wantTitle:     []string{"Caffeine · Active"},
			wantTooltip:   []string{"AgentKit Caffeine · Active\n4 active threads"},
			forbidTooltip: []string{"Enabled by", "subagent-1", "subagent-2", "subagent-3", "subagent-4", "Battery", "CPU"},
		},
		{
			name:          "cooldown",
			status:        caffeine.EngineStatus{State: caffeine.StateCooldown, CooldownRemaining: 32},
			wantTitle:     []string{"Caffeine · Active"},
			wantTooltip:   []string{"AgentKit Caffeine · Active\nCooldown (32s)"},
			forbidTooltip: []string{"Enabled by", "Battery", "CPU"},
		},
		{
			name:          "cooldown zero remaining",
			status:        caffeine.EngineStatus{State: caffeine.StateCooldown},
			wantTitle:     []string{"Caffeine · Active"},
			wantTooltip:   []string{"AgentKit Caffeine · Active\nCooldown"},
			forbidTooltip: []string{"Enabled by", "Battery", "CPU"},
		},
		{
			name:          "override finite",
			status:        caffeine.EngineStatus{State: caffeine.StateOverride, OverrideActive: true, OverrideRemaining: 2700},
			wantTitle:     []string{"Caffeine · Active"},
			wantTooltip:   []string{"AgentKit Caffeine · Active\nManual override (45m)"},
			forbidTooltip: []string{"Enabled by", "running", "Battery", "CPU", "thread"},
		},
		{
			name: "override finite with active threads",
			status: caffeine.EngineStatus{
				State:             caffeine.StateOverride,
				OverrideActive:    true,
				OverrideRemaining: 2700,
				ActiveLeases:      2,
				Leases: []caffeine.LeaseInfo{
					{SessionID: "subagent-42", State: caffeine.StateActive},
					{SessionID: "subagent-43", State: caffeine.StateActive},
				},
			},
			wantTitle:     []string{"Caffeine · Active"},
			wantTooltip:   []string{"AgentKit Caffeine · Active\nManual override (45m · 2 threads)"},
			forbidTooltip: []string{"Enabled by", "subagent-42", "subagent-43", "Battery", "CPU"},
		},
		{
			name:          "override indefinite",
			status:        caffeine.EngineStatus{State: caffeine.StateOverride, OverrideActive: true, OverrideRemaining: -1},
			wantTitle:     []string{"Caffeine · Active"},
			wantTooltip:   []string{"AgentKit Caffeine · Active\nManual override (Indefinite)"},
			forbidTooltip: []string{"Enabled by", "running", "Battery", "CPU", "thread"},
		},
		{
			name: "override indefinite with 1 active thread",
			status: caffeine.EngineStatus{
				State:             caffeine.StateOverride,
				OverrideActive:    true,
				OverrideRemaining: -1,
				ActiveLeases:      1,
				Leases:            []caffeine.LeaseInfo{{SessionID: "subagent-42", State: caffeine.StateActive}},
			},
			wantTitle:     []string{"Caffeine · Active"},
			wantTooltip:   []string{"AgentKit Caffeine · Active\nManual override (Indefinite · 1 thread)"},
			forbidTooltip: []string{"Enabled by", "subagent-42", "Battery", "CPU"},
		},
		{
			name: "waiting approval with 1 thread",
			status: caffeine.EngineStatus{
				State:        caffeine.StateWaitingApproval,
				ActiveLeases: 1,
				Leases:       []caffeine.LeaseInfo{{SessionID: "sess-1", State: caffeine.StateWaitingApproval}},
			},
			wantTitle:     []string{"Caffeine · Active"},
			wantTooltip:   []string{"AgentKit Caffeine · Active\nAwaiting approval (1 thread)"},
			forbidTooltip: []string{"Enabled by", "sess-1", "Battery", "CPU"},
		},
		{
			name: "waiting approval with multiple threads",
			status: caffeine.EngineStatus{
				State:        caffeine.StateWaitingApproval,
				ActiveLeases: 3,
				Leases: []caffeine.LeaseInfo{
					{SessionID: "sess-1", State: caffeine.StateWaitingApproval},
					{SessionID: "sess-2", State: caffeine.StateWaitingApproval},
					{SessionID: "sess-3", State: caffeine.StateWaitingApproval},
				},
			},
			wantTitle:     []string{"Caffeine · Active"},
			wantTooltip:   []string{"AgentKit Caffeine · Active\nAwaiting approval (3 threads)"},
			forbidTooltip: []string{"Enabled by", "sess-1", "sess-2", "sess-3", "Battery", "CPU"},
		},
		{
			name: "offline suppresses source and breaker",
			status: caffeine.EngineStatus{
				State:  caffeine.StateActive,
				Leases: []caffeine.LeaseInfo{{SessionID: "subagent-42", State: caffeine.StateActive}},
				Hardware: caffeine.HardwareMetrics{
					HasBattery:     true,
					BatteryPercent: 80,
				},
				CircuitBreakers: caffeine.CircuitBreakerStatus{
					Tripped:        true,
					ThermalTripped: true,
					Reason:         "thermal limit",
				},
			},
			offline:       true,
			wantTitle:     []string{"Caffeine · Offline"},
			wantTooltip:   []string{"AgentKit Caffeine · Offline"},
			forbidTooltip: []string{"\n", "subagent-42", "Enabled by", "Active", "Inactive", "Battery", "CPU", "Disabled"},
		},
		{
			name: "battery circuit breaker tripped",
			status: caffeine.EngineStatus{
				State:        caffeine.StateIdle,
				ActiveLeases: 1,
				Leases:       []caffeine.LeaseInfo{{SessionID: "subagent-42", State: caffeine.StateActive}},
				CircuitBreakers: caffeine.CircuitBreakerStatus{
					Tripped:        true,
					BatteryTripped: true,
					Reason:         "Battery critical: 8.0% and discharging (<= 10.0% threshold)",
				},
			},
			wantTitle:     []string{"Caffeine · Inactive"},
			wantTooltip:   []string{"AgentKit Caffeine · Inactive\nDisabled: Low battery threshold reached"},
			forbidTooltip: []string{"subagent-42", "Enabled by"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			title := FormatStatusMenuTitle(tc.status, tc.offline)
			for _, sub := range tc.wantTitle {
				if title != sub {
					t.Errorf("FormatStatusMenuTitle() = %q, want %q", title, sub)
				}
			}
			tooltip := FormatTooltip(tc.status, tc.offline)
			tipTitle, tipSubtitle := FormatTooltipParts(tc.status, tc.offline)
			expectedJoined := tipTitle
			if tipSubtitle != "" {
				expectedJoined = tipTitle + "\n" + tipSubtitle
			}
			if tooltip != expectedJoined {
				t.Errorf("FormatTooltip() = %q, FormatTooltipParts() joined = %q", tooltip, expectedJoined)
			}
			for _, sub := range tc.wantTooltip {
				if !strings.Contains(tooltip, sub) {
					t.Errorf("FormatTooltip() = %q, want substring %q", tooltip, sub)
				}
			}
			for _, forbid := range tc.forbidTooltip {
				if strings.Contains(tooltip, forbid) {
					t.Errorf("FormatTooltip() = %q, must not contain %q", tooltip, forbid)
				}
			}
		})
	}
}

func TestFormatBreakerWarningAndEnableSource(t *testing.T) {
	if got := FormatBreakerWarning(caffeine.CircuitBreakerStatus{}); got != "" {
		t.Errorf("FormatBreakerWarning(not tripped) = %q, want empty", got)
	}
	if got := FormatBreakerWarning(caffeine.CircuitBreakerStatus{Tripped: true, BatteryTripped: true}); got != "Low battery threshold reached" {
		t.Errorf("BatteryTripped warning = %q", got)
	}
	if got := FormatBreakerWarning(caffeine.CircuitBreakerStatus{Tripped: true, ThermalTripped: true}); got != "Thermal safety limit exceeded" {
		t.Errorf("ThermalTripped warning = %q", got)
	}
	if got := FormatBreakerWarning(caffeine.CircuitBreakerStatus{Tripped: true, LidTripped: true}); got != "Laptop lid closed" {
		t.Errorf("LidTripped warning = %q", got)
	}
	if got := FormatBreakerWarning(caffeine.CircuitBreakerStatus{Tripped: true, CeilingTripped: true}); got != "4h safety limit reached" {
		t.Errorf("CeilingTripped warning = %q", got)
	}
	if got := FormatBreakerWarning(caffeine.CircuitBreakerStatus{Tripped: true, Reason: "custom safety reason"}); got != "custom safety reason" {
		t.Errorf("Custom reason fallback = %q", got)
	}
	if got := FormatBreakerWarning(caffeine.CircuitBreakerStatus{Tripped: true}); got != "Hardware safety breaker tripped" {
		t.Errorf("Default fallback = %q", got)
	}

	if got := FormatEnableSource(caffeine.EngineStatus{State: caffeine.StateIdle}); got != "" {
		t.Errorf("FormatEnableSource(idle) = %q, want empty", got)
	}
	if got := FormatEnableSource(caffeine.EngineStatus{
		State:           caffeine.StateActive,
		ActiveLeases:    2,
		CircuitBreakers: caffeine.CircuitBreakerStatus{Tripped: true, ThermalTripped: true},
	}); got != "" {
		t.Errorf("FormatEnableSource(tripped) = %q, want empty", got)
	}
	if got := FormatEnableSource(caffeine.EngineStatus{
		State:  caffeine.StateActive,
		Leases: []caffeine.LeaseInfo{{SessionID: "sess-1", AgentName: "worker", Task: "tests"}},
	}); got != "1 active thread" {
		t.Errorf("FormatEnableSource(active 1) = %q, want %q", got, "1 active thread")
	}
	if got := FormatEnableSource(caffeine.EngineStatus{
		State:        caffeine.StateActive,
		ActiveLeases: 3,
	}); got != "3 active threads" {
		t.Errorf("FormatEnableSource(active 3) = %q, want %q", got, "3 active threads")
	}
	if got := FormatEnableSource(caffeine.EngineStatus{
		State:        caffeine.StateWaitingApproval,
		ActiveLeases: 2,
	}); got != "Awaiting approval (2 threads)" {
		t.Errorf("FormatEnableSource(waiting 2) = %q, want %q", got, "Awaiting approval (2 threads)")
	}
	if got := FormatEnableSource(caffeine.EngineStatus{State: caffeine.StateCooldown}); got != "Cooldown" {
		t.Errorf("FormatEnableSource(cooldown) = %q, want %q", got, "Cooldown")
	}
	if got := FormatEnableSource(caffeine.EngineStatus{State: caffeine.StateCooldown, CooldownRemaining: 32}); got != "Cooldown (32s)" {
		t.Errorf("FormatEnableSource(cooldown 32s) = %q, want %q", got, "Cooldown (32s)")
	}
	if got := FormatEnableSource(caffeine.EngineStatus{State: caffeine.StateOverride, OverrideRemaining: 2700}); got != "Manual override (45m)" {
		t.Errorf("FormatEnableSource(override 45m) = %q, want %q", got, "Manual override (45m)")
	}
	if got := FormatEnableSource(caffeine.EngineStatus{State: caffeine.StateOverride, OverrideRemaining: -1}); got != "Manual override (Indefinite)" {
		t.Errorf("FormatEnableSource(override indefinite) = %q, want %q", got, "Manual override (Indefinite)")
	}
	if got := FormatEnableSource(caffeine.EngineStatus{
		State:             caffeine.StateOverride,
		OverrideRemaining: 1800,
		ActiveLeases:      1,
	}); got != "Manual override (30m · 1 thread)" {
		t.Errorf("FormatEnableSource(override + 1 active) = %q, want %q", got, "Manual override (30m · 1 thread)")
	}
	if got := FormatEnableSource(caffeine.EngineStatus{
		State:             caffeine.StateOverride,
		OverrideRemaining: -1,
		ActiveLeases:      2,
	}); got != "Manual override (Indefinite · 2 threads)" {
		t.Errorf("FormatEnableSource(override + 2 active) = %q, want %q", got, "Manual override (Indefinite · 2 threads)")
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

	var srvRef *trackingEmbeddedServer
	hwReader := caffeine.NewMockHardwareReader()
	hwReader.SetMetrics(caffeine.HardwareMetrics{
		HasBattery:      true,
		BatteryPercent:  88,
		BatteryCharging: true,
		CPUTempC:        46,
		HasLid:          true,
		LidClosed:       false,
	})

	ctrl := NewController(Config{
		Host:         "127.0.0.1",
		Port:         port,
		Backend:      mb,
		CheckDesktop: func() error { return nil },
		StartEmbeddedDaemon: func(host string, p int) (EmbeddedServer, error) {
			engCfg := caffeine.DefaultEngineConfig()
			engCfg.CooldownDuration = 5 * time.Second
			eng := caffeine.NewEngine(engCfg, caffeine.NewMockInhibitor(), hwReader)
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
	if mb.OnTappedSet() {
		t.Fatal("SetOnTapped must NOT be called so Plasma 6 opens the native menu on left-click")
	}

	statusItem := mb.ItemByIndex(0)
	sourceItem := mb.ItemByIndex(1)
	breakerItem := mb.ItemByIndex(2)
	forceAwake := mb.ItemByIndex(3)
	releaseItem := mb.ItemByIndex(4)
	quitItem := mb.ItemByIndex(5)

	if statusItem == nil || !statusItem.Disabled() || statusItem.Title() != "Caffeine · Inactive" {
		t.Fatalf("expected disabled status header item 'Caffeine · Inactive', got %+v", statusItem)
	}
	if sourceItem == nil || !sourceItem.Disabled() || !sourceItem.IsHidden() {
		t.Fatalf("expected hidden disabled source item initially, got %+v", sourceItem)
	}
	if breakerItem == nil || !breakerItem.Disabled() || !breakerItem.IsHidden() {
		t.Fatalf("expected hidden disabled breaker item initially, got %+v", breakerItem)
	}
	if mb.FindItemByPrefix("Hardware:") != nil {
		t.Fatal("routine hardware telemetry menu item must not exist")
	}
	if mb.FindItemByPrefix("Active Leases") != nil {
		t.Fatal("individual active leases menu section must not exist")
	}
	if strings.Contains(mb.Tooltip(), "Battery") || strings.Contains(mb.Tooltip(), "CPU") {
		t.Fatalf("tooltip must not contain routine hardware telemetry, got %q", mb.Tooltip())
	}
	if mb.TooltipTitle() != "AgentKit Caffeine · Inactive" || mb.TooltipSubtitle() != "" {
		t.Fatalf("expected initial IDLE tooltip parts (%q, %q), got (%q, %q)", "AgentKit Caffeine · Inactive", "", mb.TooltipTitle(), mb.TooltipSubtitle())
	}
	if quitItem == nil || quitItem.Title() != "Quit" {
		t.Fatalf("expected Quit item for owned daemon, got %+v", quitItem)
	}
	if !releaseItem.Disabled() {
		t.Fatal("expected Release Lock disabled in initial IDLE state")
	}

	// Engine state change -> ACTIVE with lease (thread IDs/tasks must never appear; two-line tooltip, sourceItem visible)
	if _, err := srvRef.Engine().Notify("sess-1", "active", "agent-alpha", "work", 123); err != nil {
		t.Fatalf("notify active: %v", err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		return statusItem.Title() == "Caffeine · Active" &&
			!releaseItem.Disabled() &&
			!sourceItem.IsHidden() &&
			sourceItem.Disabled() &&
			sourceItem.Title() == "1 active thread" &&
			mb.Tooltip() == "AgentKit Caffeine · Active\n1 active thread" &&
			mb.TooltipTitle() == "AgentKit Caffeine · Active" &&
			mb.TooltipSubtitle() == "1 active thread" &&
			breakerItem.IsHidden()
	}, "tray update to ACTIVE with visible source item and two-line tooltip")
	assertNoForbiddenStrings(t, mb, "sess-1", "agent-alpha", "work")

	// Trigger Force Awake -> 1 Hour (while sess-1 is active -> shows Manual override with thread count)
	sub1h := forceAwake.FindChild("1 Hour")
	if sub1h == nil {
		t.Fatal("missing '1 Hour' submenu item")
	}
	sub1h.Click()
	waitUntil(t, 2*time.Second, func() bool {
		return statusItem.Title() == "Caffeine · Active" &&
			mb.TooltipTitle() == "AgentKit Caffeine · Active" &&
			strings.HasPrefix(mb.TooltipSubtitle(), "Manual override (") &&
			strings.Contains(mb.TooltipSubtitle(), " · 1 thread)") &&
			strings.HasPrefix(mb.Tooltip(), "AgentKit Caffeine · Active\nManual override (") &&
			strings.Contains(mb.Tooltip(), " · 1 thread)") &&
			!sourceItem.IsHidden() &&
			sourceItem.Disabled() &&
			strings.HasPrefix(sourceItem.Title(), "Manual override (") &&
			strings.Contains(sourceItem.Title(), " · 1 thread)")
	}, "override state with active thread after clicking 1 Hour")
	assertNoForbiddenStrings(t, mb, "sess-1", "agent-alpha", "work")

	// Clear active session so Release Lock returns engine cleanly to IDLE
	if _, err := srvRef.Engine().Notify("sess-1", "idle", "", "", 0); err != nil {
		t.Fatalf("notify idle: %v", err)
	}

	// Trigger Release Lock
	releaseItem.Click()
	waitUntil(t, 2*time.Second, func() bool {
		return statusItem.Title() == "Caffeine · Inactive" &&
			mb.TooltipTitle() == "AgentKit Caffeine · Inactive" &&
			mb.TooltipSubtitle() == "" &&
			releaseItem.Disabled() &&
			sourceItem.IsHidden()
	}, "IDLE state after clicking Release Lock")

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

	if mb.OnTappedSet() {
		t.Fatal("SetOnTapped must NOT be called when attached to external daemon")
	}

	statusItem := mb.ItemByIndex(0)
	sourceItem := mb.ItemByIndex(1)
	breakerItem := mb.ItemByIndex(2)
	forceAwake := mb.ItemByIndex(3)
	releaseItem := mb.ItemByIndex(4)
	quitItem := mb.ItemByIndex(5)

	if statusItem == nil || statusItem.Title() != "Caffeine · Inactive" {
		t.Fatalf("expected 'Caffeine · Inactive' status item initially, got %+v", statusItem)
	}
	if mb.TooltipTitle() != "AgentKit Caffeine · Inactive" || mb.TooltipSubtitle() != "" {
		t.Fatalf("expected initial IDLE tooltip parts (%q, %q), got (%q, %q)", "AgentKit Caffeine · Inactive", "", mb.TooltipTitle(), mb.TooltipSubtitle())
	}
	if quitItem == nil || quitItem.Title() != "Quit Tray" {
		t.Fatalf("expected 'Quit Tray' menu item when attached, got %+v", quitItem)
	}
	if !sourceItem.IsHidden() || !breakerItem.IsHidden() {
		t.Fatalf("expected source item and breaker item hidden in initial idle state")
	}

	// Push ACTIVE state with 6 leases and healthy hardware telemetry (must omit telemetry and thread IDs)
	broadcast(caffeine.EngineStatus{
		State:        caffeine.StateActive,
		Inhibited:    true,
		ActiveLeases: 6,
		Leases: []caffeine.LeaseInfo{
			{SessionID: "subagent-1", AgentName: "worker-1", State: caffeine.StateActive, Task: "lint"},
			{SessionID: "subagent-2", AgentName: "worker-2", State: caffeine.StateActive, Task: "tests"},
			{SessionID: "subagent-3", State: caffeine.StateActive},
			{SessionID: "subagent-4", State: caffeine.StateWaitingApproval, Task: "review"},
			{SessionID: "subagent-5", State: caffeine.StateActive},
			{SessionID: "subagent-6", State: caffeine.StateActive},
		},
		Hardware: caffeine.HardwareMetrics{
			HasBattery:      true,
			BatteryPercent:  92,
			BatteryCharging: false,
			CPUTempC:        41,
			HasLid:          true,
			LidClosed:       false,
		},
	})
	waitUntil(t, 2*time.Second, func() bool {
		return statusItem.Title() == "Caffeine · Active" &&
			!releaseItem.Disabled() &&
			breakerItem.IsHidden() &&
			!sourceItem.IsHidden() &&
			sourceItem.Title() == "6 active threads" &&
			mb.Tooltip() == "AgentKit Caffeine · Active\n6 active threads" &&
			mb.TooltipTitle() == "AgentKit Caffeine · Active" &&
			mb.TooltipSubtitle() == "6 active threads"
	}, "SSE ACTIVE update with aggregate thread count, visible sourceItem, and two-line tooltip")
	assertNoForbiddenStrings(t, mb, "subagent-1", "subagent-2", "subagent-3", "subagent-4", "subagent-5", "subagent-6", "worker-1", "worker-2", "lint", "tests", "review", "Battery", "CPU")

	// Push WAITING_APPROVAL state -> shows sourceItem and two-line tooltip
	broadcast(caffeine.EngineStatus{
		State:        caffeine.StateWaitingApproval,
		Inhibited:    true,
		ActiveLeases: 2,
		Leases: []caffeine.LeaseInfo{
			{SessionID: "sess-a", State: caffeine.StateWaitingApproval},
			{SessionID: "sess-b", State: caffeine.StateWaitingApproval},
		},
	})
	waitUntil(t, 2*time.Second, func() bool {
		return statusItem.Title() == "Caffeine · Active" &&
			!sourceItem.IsHidden() &&
			sourceItem.Title() == "Awaiting approval (2 threads)" &&
			mb.Tooltip() == "AgentKit Caffeine · Active\nAwaiting approval (2 threads)" &&
			mb.TooltipTitle() == "AgentKit Caffeine · Active" &&
			mb.TooltipSubtitle() == "Awaiting approval (2 threads)"
	}, "SSE WAITING_APPROVAL update shows sourceItem and uses two-line tooltip")
	assertNoForbiddenStrings(t, mb, "sess-a", "sess-b")

	// Verify all 4 Force Awake presets trigger expected durations (0 active threads -> shows sourceItem with Manual override)
	presets := []struct {
		label    string
		duration string
	}{
		{"30 Minutes", "30m"},
		{"1 Hour", "1h"},
		{"2 Hours", "2h"},
		{"Indefinite", "indefinite"},
	}
	for i, preset := range presets {
		sub := forceAwake.FindChild(preset.label)
		if sub == nil {
			t.Fatalf("missing %q submenu item", preset.label)
		}
		sub.Click()
		wantCount := i + 1
		waitUntil(t, 2*time.Second, func() bool {
			mu.Lock()
			defer mu.Unlock()
			return len(overrideCalls) == wantCount && overrideCalls[wantCount-1] == preset.duration &&
				statusItem.Title() == "Caffeine · Active" &&
				!sourceItem.IsHidden() &&
				strings.HasPrefix(sourceItem.Title(), "Manual override (") &&
				mb.TooltipTitle() == "AgentKit Caffeine · Active" &&
				strings.HasPrefix(mb.TooltipSubtitle(), "Manual override (") &&
				strings.HasPrefix(mb.Tooltip(), "AgentKit Caffeine · Active\nManual override (") &&
				breakerItem.IsHidden()
		}, fmt.Sprintf("POST /override %s dispatched", preset.duration))
	}

	// Push OVERRIDE with active threads -> shows Manual override with thread count in sourceItem and tooltip
	broadcast(caffeine.EngineStatus{
		State:             caffeine.StateOverride,
		Inhibited:         true,
		OverrideActive:    true,
		OverrideRemaining: 1800,
		ActiveLeases:      2,
		Leases: []caffeine.LeaseInfo{
			{SessionID: "sess-ov-1", State: caffeine.StateActive},
			{SessionID: "sess-ov-2", State: caffeine.StateActive},
		},
	})
	waitUntil(t, 2*time.Second, func() bool {
		return statusItem.Title() == "Caffeine · Active" &&
			!sourceItem.IsHidden() &&
			sourceItem.Title() == "Manual override (30m · 2 threads)" &&
			mb.Tooltip() == "AgentKit Caffeine · Active\nManual override (30m · 2 threads)" &&
			mb.TooltipTitle() == "AgentKit Caffeine · Active" &&
			mb.TooltipSubtitle() == "Manual override (30m · 2 threads)"
	}, "SSE OVERRIDE with active threads shows Manual override and thread count")
	assertNoForbiddenStrings(t, mb, "sess-ov-1", "sess-ov-2")

	// Click Release Lock -> POST /cancel
	releaseItem.Click()
	waitUntil(t, 2*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return cancelCalls == 1 &&
			statusItem.Title() == "Caffeine · Inactive" &&
			mb.TooltipTitle() == "AgentKit Caffeine · Inactive" &&
			mb.TooltipSubtitle() == "" &&
			sourceItem.IsHidden()
	}, "POST /cancel dispatched and status returned to IDLE")

	// Push COOLDOWN state -> shows sourceItem, two-line tooltip, enables Release Lock
	broadcast(caffeine.EngineStatus{
		State:             caffeine.StateCooldown,
		Inhibited:         true,
		CooldownRemaining: 42,
	})
	waitUntil(t, 2*time.Second, func() bool {
		return statusItem.Title() == "Caffeine · Active" &&
			!sourceItem.IsHidden() &&
			sourceItem.Title() == "Cooldown (42s)" &&
			!releaseItem.Disabled() &&
			mb.Tooltip() == "AgentKit Caffeine · Active\nCooldown (42s)" &&
			mb.TooltipTitle() == "AgentKit Caffeine · Active" &&
			mb.TooltipSubtitle() == "Cooldown (42s)"
	}, "SSE COOLDOWN update shows sourceItem and uses two-line tooltip")

	// Push tripped circuit breaker state -> shows breakerItem, hides sourceItem, and disables Release Lock even if Inhibited
	broadcast(caffeine.EngineStatus{
		State:        caffeine.StateActive,
		Inhibited:    true,
		ActiveLeases: 1,
		Leases:       []caffeine.LeaseInfo{{SessionID: "sess-x", State: caffeine.StateActive}},
		Hardware:     caffeine.HardwareMetrics{HasBattery: true, BatteryPercent: 8},
		CircuitBreakers: caffeine.CircuitBreakerStatus{
			Tripped:        true,
			BatteryTripped: true,
			Reason:         "Battery critical",
		},
	})
	waitUntil(t, 2*time.Second, func() bool {
		return statusItem.Title() == "Caffeine · Inactive" &&
			sourceItem.IsHidden() &&
			!breakerItem.IsHidden() &&
			breakerItem.Title() == "Disabled: Low battery threshold reached" &&
			mb.Tooltip() == "AgentKit Caffeine · Inactive\nDisabled: Low battery threshold reached" &&
			mb.TooltipTitle() == "AgentKit Caffeine · Inactive" &&
			mb.TooltipSubtitle() == "Disabled: Low battery threshold reached" &&
			releaseItem.Disabled()
	}, "breaker tripped state shows warning, hides sourceItem, and disables Release Lock")
	assertNoForbiddenStrings(t, mb, "sess-x")

	// Simulate SSE disconnect -> tray marks OFFLINE, hides sourceItem/breaker, disables Release Lock
	dropSSE.Store(true)
	mu.Lock()
	for ch := range sseClients {
		close(ch)
		delete(sseClients, ch)
	}
	mu.Unlock()

	waitUntil(t, 2*time.Second, func() bool {
		return statusItem.Title() == "Caffeine · Offline" &&
			mb.Tooltip() == "AgentKit Caffeine · Offline" &&
			mb.TooltipTitle() == "AgentKit Caffeine · Offline" &&
			mb.TooltipSubtitle() == "" &&
			sourceItem.IsHidden() &&
			breakerItem.IsHidden() &&
			releaseItem.Disabled()
	}, "OFFLINE state hides source/breaker and disables Release Lock")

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

type syncOnExitBackend struct {
	*mockBackend
	exitMu sync.Mutex
	onExit func()
}

func newSyncOnExitBackend() *syncOnExitBackend {
	return &syncOnExitBackend{
		mockBackend: newMockBackend(),
	}
}

func (b *syncOnExitBackend) Run(onReady func(), onExit func()) {
	b.runCount.Add(1)
	b.exitMu.Lock()
	b.onExit = onExit
	b.exitMu.Unlock()
	if onReady != nil {
		onReady()
	}
	close(b.readyCh)
	<-b.quitCh
}

func (b *syncOnExitBackend) Quit() {
	b.quitOnce.Do(func() {
		b.exitMu.Lock()
		onExit := b.onExit
		b.exitMu.Unlock()
		if onExit != nil {
			// Simulate Windows fyne.io/systray calling onExit synchronously on the Quit caller goroutine.
			onExit()
		}
		close(b.quitCh)
	})
}

func TestController_Run_SynchronousOnExitNoDeadlock(t *testing.T) {
	cases := []struct {
		name    string
		trigger func(mb *mockBackend, cancel context.CancelFunc)
	}{
		{
			name: "quit menu item",
			trigger: func(mb *mockBackend, _ context.CancelFunc) {
				quitItem := mb.ItemByIndex(5)
				if quitItem == nil {
					t.Fatal("missing quit menu item")
				}
				quitItem.Click()
			},
		},
		{
			name: "context cancel",
			trigger: func(_ *mockBackend, cancel context.CancelFunc) {
				cancel()
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sb := newSyncOnExitBackend()
			port := unusedLoopbackPort(t)
			var srvRef *trackingEmbeddedServer

			ctrl := NewController(Config{
				Host:         "127.0.0.1",
				Port:         port,
				Backend:      sb,
				CheckDesktop: func() error { return nil },
				StartEmbeddedDaemon: func(host string, p int) (EmbeddedServer, error) {
					eng := caffeine.NewEngine(caffeine.DefaultEngineConfig(), caffeine.NewMockInhibitor(), caffeine.NewMockHardwareReader())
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

			<-sb.readyCh
			tc.trigger(sb.mockBackend, cancel)

			select {
			case err := <-errCh:
				if err != nil {
					t.Fatalf("Controller.Run returned error: %v", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("Controller.Run deadlocked with synchronous Quit -> onExit")
			}

			if srvRef != nil {
				_ = srvRef.Engine().Close()
				if !srvRef.stopped.Load() {
					t.Fatal("expected embedded server Stop to be called on exit")
				}
			}
		})
	}
}
