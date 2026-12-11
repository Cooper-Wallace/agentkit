package tray

import (
	"fmt"
	"os"
	"runtime"
	"strings"

	"fyne.io/systray"
)

// MenuItemHandle abstracts a system tray menu item for testability.
type MenuItemHandle interface {
	Clicked() <-chan struct{}
	AddSubMenuItem(title, tooltip string) MenuItemHandle
	SetTitle(title string)
	Enable()
	Disable()
	Show()
	Hide()
}

// Backend abstracts system tray operations so controllers can be tested without a desktop session.
type Backend interface {
	Run(onReady func(), onExit func())
	Quit()
	SetIcon(iconBytes []byte)
	SetTitle(title string)
	SetTooltip(tooltip string)
	SetRichTooltip(title, subtitle string)
	SetOnTapped(fn func())
	AddMenuItem(title, tooltip string) MenuItemHandle
	AddSeparator()
}

type systrayMenuItem struct {
	item *systray.MenuItem
}

func (m *systrayMenuItem) Clicked() <-chan struct{} {
	return m.item.ClickedCh
}

func (m *systrayMenuItem) AddSubMenuItem(title, tooltip string) MenuItemHandle {
	return &systrayMenuItem{item: m.item.AddSubMenuItem(title, tooltip)}
}

func (m *systrayMenuItem) SetTitle(title string) {
	m.item.SetTitle(title)
}

func (m *systrayMenuItem) Enable() {
	m.item.Enable()
}

func (m *systrayMenuItem) Disable() {
	m.item.Disable()
}

func (m *systrayMenuItem) Show() {
	m.item.Show()
}

func (m *systrayMenuItem) Hide() {
	m.item.Hide()
}

// SystrayBackend implements Backend using fyne.io/systray.
type SystrayBackend struct {
	richTooltipState
}

// NewSystrayBackend returns a new SystrayBackend instance.
func NewSystrayBackend() *SystrayBackend {
	return &SystrayBackend{}
}

// Run initializes and runs the systray event loop until Quit is called.
func (b *SystrayBackend) Run(onReady func(), onExit func()) {
	systray.Run(onReady, onExit)
}

// Quit exits the systray event loop.
func (b *SystrayBackend) Quit() {
	systray.Quit()
}

// SetIcon sets the tray icon image bytes (PNG).
func (b *SystrayBackend) SetIcon(iconBytes []byte) {
	systray.SetIcon(iconBytes)
}

// SetTitle sets the tray title text.
func (b *SystrayBackend) SetTitle(title string) {
	systray.SetTitle(title)
}

// SetTooltip sets the tray hover tooltip.
func (b *SystrayBackend) SetTooltip(tooltip string) {
	systray.SetTooltip(tooltip)
}

// SetOnTapped registers the primary click callback on the tray icon.
func (b *SystrayBackend) SetOnTapped(fn func()) {
	systray.SetOnTapped(fn)
}

// AddMenuItem appends a top-level menu item to the tray menu.
func (b *SystrayBackend) AddMenuItem(title, tooltip string) MenuItemHandle {
	return &systrayMenuItem{item: systray.AddMenuItem(title, tooltip)}
}

// AddSeparator inserts a menu separator line.
func (b *SystrayBackend) AddSeparator() {
	systray.AddSeparator()
}

// CheckDesktopSession verifies that a desktop notification/D-Bus session is available.
func CheckDesktopSession() error {
	if runtime.GOOS != "linux" {
		return nil
	}

	if strings.TrimSpace(os.Getenv("DBUS_SESSION_BUS_ADDRESS")) != "" {
		return nil
	}

	busPath := fmt.Sprintf("/run/user/%d/bus", os.Getuid())
	if _, err := os.Stat(busPath); err == nil {
		return nil
	}

	return fmt.Errorf("no desktop D-Bus session detected (DBUS_SESSION_BUS_ADDRESS is unset and %s does not exist); run 'agentkit caffeine daemon' for headless mode", busPath)
}
