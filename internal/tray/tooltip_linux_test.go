//go:build linux

package tray

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSetRichTooltip_DirectSuccessSkipsFallback(t *testing.T) {
	var (
		mu       sync.Mutex
		sniCalls [][2]string
		fbCalls  []string
	)

	b := &SystrayBackend{
		richTooltipState: richTooltipState{
			setSNIFn: func(title, subtitle string) error {
				mu.Lock()
				sniCalls = append(sniCalls, [2]string{title, subtitle})
				mu.Unlock()
				return nil
			},
			fallbackFn: func(title string) {
				mu.Lock()
				fbCalls = append(fbCalls, title)
				mu.Unlock()
			},
			retryDelay: 5 * time.Millisecond,
		},
	}

	b.SetRichTooltip("AgentKit Caffeine · Active", "2 active threads")
	time.Sleep(25 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	if len(fbCalls) != 0 {
		t.Fatalf("expected fallback not to be called when SNI Properties.Set succeeds, got %v", fbCalls)
	}
	if len(sniCalls) != 1 || sniCalls[0] != [2]string{"AgentKit Caffeine · Active", "2 active threads"} {
		t.Fatalf("unexpected SNI calls: %v", sniCalls)
	}
}

func TestSetRichTooltip_StartupRaceFallbackAndBoundedRetry(t *testing.T) {
	var (
		mu       sync.Mutex
		attempts atomic.Int32
		sniCalls [][2]string
		fbCalls  []string
	)

	b := &SystrayBackend{
		richTooltipState: richTooltipState{
			setSNIFn: func(title, subtitle string) error {
				n := attempts.Add(1)
				if n < 3 {
					return errors.New("org.freedesktop.DBus.Error.ServiceUnknown")
				}
				mu.Lock()
				sniCalls = append(sniCalls, [2]string{title, subtitle})
				mu.Unlock()
				return nil
			},
			fallbackFn: func(title string) {
				mu.Lock()
				fbCalls = append(fbCalls, title)
				mu.Unlock()
			},
			retryDelay: 5 * time.Millisecond,
		},
	}

	b.SetRichTooltip("AgentKit Caffeine · Active", "1 active thread")

	waitUntil(t, time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(sniCalls) == 1
	}, "bounded retry to apply SNI rich tooltip")

	mu.Lock()
	defer mu.Unlock()
	if len(fbCalls) != 1 || fbCalls[0] != "AgentKit Caffeine · Active" {
		t.Fatalf("expected single immediate fallback call with title, got %v", fbCalls)
	}
	if sniCalls[0] != [2]string{"AgentKit Caffeine · Active", "1 active thread"} {
		t.Fatalf("expected rich tooltip retry to set full (title, subtitle), got %v", sniCalls[0])
	}
}

func TestSetRichTooltip_SupersededRetryBailsOut(t *testing.T) {
	var (
		mu        sync.Mutex
		allowSucc atomic.Bool
		sniCalls  [][2]string
		fbCalls   []string
	)

	b := &SystrayBackend{
		richTooltipState: richTooltipState{
			setSNIFn: func(title, subtitle string) error {
				if !allowSucc.Load() {
					return errors.New("not exported yet")
				}
				mu.Lock()
				sniCalls = append(sniCalls, [2]string{title, subtitle})
				mu.Unlock()
				return nil
			},
			fallbackFn: func(title string) {
				mu.Lock()
				fbCalls = append(fbCalls, title)
				mu.Unlock()
			},
			retryDelay: 15 * time.Millisecond,
		},
	}

	// First call fails initially and enters retry loop (seq = 1).
	b.SetRichTooltip("Old Title", "Old Subtitle")
	// Immediately supersede with a newer tooltip (seq = 2) that succeeds.
	allowSucc.Store(true)
	b.SetRichTooltip("New Title", "New Subtitle")

	// Wait past retryDelay so any non-cancelled seq=1 retry would have fired.
	time.Sleep(50 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	if len(fbCalls) != 1 || fbCalls[0] != "Old Title" {
		t.Fatalf("expected only first call to trigger fallback, got %v", fbCalls)
	}
	if len(sniCalls) != 1 || sniCalls[0] != [2]string{"New Title", "New Subtitle"} {
		t.Fatalf("stale retry must bail out instead of overwriting newer tooltip; got %v", sniCalls)
	}
}

func TestSetRichTooltip_RetryExhaustionStopsCleanly(t *testing.T) {
	var attempts atomic.Int32
	b := &SystrayBackend{
		richTooltipState: richTooltipState{
			setSNIFn: func(title, subtitle string) error {
				attempts.Add(1)
				return errors.New("persistent dbus failure")
			},
			fallbackFn: func(title string) {},
			retryDelay: 2 * time.Millisecond,
		},
	}

	b.SetRichTooltip("AgentKit Caffeine · Inactive", "")
	waitUntil(t, time.Second, func() bool {
		return attempts.Load() == 1+tooltipRetryMax
	}, "bounded retry exhaustion")

	time.Sleep(20 * time.Millisecond)
	if got := attempts.Load(); got != 1+tooltipRetryMax {
		t.Fatalf("expected exactly %d total attempts (1 initial + %d retries), got %d", 1+tooltipRetryMax, tooltipRetryMax, got)
	}
}

func TestSetSNIToolTip_NilConnGuardedFailure(t *testing.T) {
	if err := setSNIToolTip(nil, "title", "subtitle"); err == nil {
		t.Fatal("expected error for nil dbus connection, got nil")
	}
}
