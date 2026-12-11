//go:build !linux

package tray

import "fyne.io/systray"

type richTooltipState struct{}

// SetRichTooltip sets the tray hover tooltip using a plain-text fallback on non-Linux platforms.
func (b *SystrayBackend) SetRichTooltip(title, subtitle string) {
	if subtitle != "" {
		systray.SetTooltip(title + "\n" + subtitle)
		return
	}
	systray.SetTooltip(title)
}
