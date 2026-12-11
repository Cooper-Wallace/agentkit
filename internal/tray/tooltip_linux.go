//go:build linux

package tray

import (
	"fmt"
	"os"
	"sync"

	"fyne.io/systray"
	"github.com/godbus/dbus/v5"
)

type richTooltipState struct {
	tooltipMu sync.Mutex
	dbusConn  *dbus.Conn
}

type sniToolTip struct {
	V0 string       // icon name
	V1 []systray.PX // icon pixmap
	V2 string       // title (bold heading in KDE Plasma 6)
	V3 string       // description (muted subheading in KDE Plasma 6)
}

// SetRichTooltip sets the tray tooltip heading and subheading using the native Linux SNI D-Bus ToolTip property.
func (b *SystrayBackend) SetRichTooltip(title, subtitle string) {
	systray.SetTooltip(title)

	b.tooltipMu.Lock()
	defer b.tooltipMu.Unlock()

	if b.dbusConn == nil {
		conn, err := dbus.SessionBus()
		if err != nil {
			return
		}
		b.dbusConn = conn
	}

	name := fmt.Sprintf("org.kde.StatusNotifierItem-%d-1", os.Getpid())
	obj := b.dbusConn.Object(name, dbus.ObjectPath("/StatusNotifierItem"))
	_ = obj.Call(
		"org.freedesktop.DBus.Properties.Set",
		0,
		"org.kde.StatusNotifierItem",
		"ToolTip",
		dbus.MakeVariant(sniToolTip{V2: title, V3: subtitle}),
	)
}
