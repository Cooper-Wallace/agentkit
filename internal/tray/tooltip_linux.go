//go:build linux

package tray

import (
	"fmt"
	"os"
	"sync"
	"time"

	"fyne.io/systray"
	"github.com/godbus/dbus/v5"
)

const (
	sniObjectPath       = dbus.ObjectPath("/StatusNotifierItem")
	sniInterface        = "org.kde.StatusNotifierItem"
	dbusPropertiesSet   = "org.freedesktop.DBus.Properties.Set"
	tooltipRetryMax     = 8
	tooltipRetrySpacing = 40 * time.Millisecond
)

type richTooltipState struct {
	tooltipMu  sync.Mutex
	tooltipSeq uint64
	dbusConn   *dbus.Conn

	// Optional test hooks; nil in production.
	setSNIFn   func(title, subtitle string) error
	fallbackFn func(title string)
	retryDelay time.Duration
}

type sniToolTip struct {
	V0 string       // icon name
	V1 []systray.PX // icon pixmap
	V2 string       // title (bold heading in KDE Plasma 6)
	V3 string       // description (muted subheading in KDE Plasma 6)
}

// SetRichTooltip sets the tray tooltip heading and subheading using the native Linux SNI D-Bus ToolTip property.
func (b *SystrayBackend) SetRichTooltip(title, subtitle string) {
	b.tooltipMu.Lock()
	b.tooltipSeq++
	seq := b.tooltipSeq
	err := b.applySNIToolTipLocked(title, subtitle)
	fallback := b.fallbackFn
	b.tooltipMu.Unlock()

	if err == nil {
		return
	}

	// Fallback when fyne.io/systray has not yet finished RequestName/prop.Export,
	// then retry in a bounded background goroutine until it succeeds or is superseded.
	if fallback != nil {
		fallback(title)
	} else {
		systray.SetTooltip(title)
	}

	go b.retryRichTooltip(seq, title, subtitle)
}

func (b *SystrayBackend) retryRichTooltip(seq uint64, title, subtitle string) {
	delay := b.retryDelay
	if delay <= 0 {
		delay = tooltipRetrySpacing
	}

	for attempt := 0; attempt < tooltipRetryMax; attempt++ {
		time.Sleep(delay)

		b.tooltipMu.Lock()
		if b.tooltipSeq != seq {
			b.tooltipMu.Unlock()
			return
		}
		err := b.applySNIToolTipLocked(title, subtitle)
		b.tooltipMu.Unlock()

		if err == nil {
			return
		}
	}
}

func (b *SystrayBackend) applySNIToolTipLocked(title, subtitle string) error {
	if b.setSNIFn != nil {
		return b.setSNIFn(title, subtitle)
	}
	conn, err := b.ensureDBusConnLocked()
	if err != nil {
		return err
	}
	return setSNIToolTip(conn, title, subtitle)
}

func (b *SystrayBackend) ensureDBusConnLocked() (*dbus.Conn, error) {
	if b.dbusConn != nil && !b.dbusConn.Connected() {
		b.dbusConn = nil
	}
	if b.dbusConn == nil {
		conn, err := dbus.SessionBus()
		if err != nil {
			return nil, err
		}
		b.dbusConn = conn
	}
	return b.dbusConn, nil
}

func setSNIToolTip(conn *dbus.Conn, title, subtitle string) error {
	if conn == nil {
		return fmt.Errorf("dbus session connection unavailable")
	}
	name := fmt.Sprintf("org.kde.StatusNotifierItem-%d-1", os.Getpid())
	obj := conn.Object(name, sniObjectPath)
	return obj.Call(
		dbusPropertiesSet,
		0,
		sniInterface,
		"ToolTip",
		dbus.MakeVariant(sniToolTip{V2: title, V3: subtitle}),
	).Err
}
