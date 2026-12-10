package tray

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"sync"

	"github.com/Cooper-Wallace/agentkit/internal/caffeine"
)

const iconSize = 64

type iconCacheKey struct {
	state   caffeine.State
	warning bool
	offline bool
}

var (
	iconCacheMu sync.RWMutex
	iconCache   = make(map[iconCacheKey][]byte)
)

// StateColor returns the RGBA badge ring color corresponding to an engine state.
func StateColor(state caffeine.State, offline bool) color.RGBA {
	if offline {
		return color.RGBA{R: 0x4f, G: 0x42, B: 0x3b, A: 0xff} // Dim Warm Umber #4f423b
	}

	switch state {
	case caffeine.StateActive:
		return color.RGBA{R: 0xc9, G: 0x8a, B: 0x4c, A: 0xff} // Warm Crema Gold #c98a4c (--accent-active)
	case caffeine.StateCooldown:
		return color.RGBA{R: 0xad, G: 0x6a, B: 0x3b, A: 0xff} // Roasted Caramel #ad6a3b (--accent-cooldown)
	case caffeine.StateOverride:
		return color.RGBA{R: 0xb5, G: 0x76, B: 0x42, A: 0xff} // Amber Roast #b57642 (--accent-override)
	case caffeine.StateWaitingApproval:
		return color.RGBA{R: 0xbd, G: 0x62, B: 0x38, A: 0xff} // Burnt Sienna #bd6238 (--accent-approval)
	case caffeine.StateIdle:
		return color.RGBA{R: 0x6e, G: 0x59, B: 0x4d, A: 0xff} // Muted Espresso #6e594d (--accent-idle)
	default:
		return color.RGBA{R: 0x6e, G: 0x59, B: 0x4d, A: 0xff}
	}
}

// IconForStatus renders and caches a 64x64 RGBA PNG coffee-cup emblem for the given status.
func IconForStatus(st caffeine.EngineStatus, offline bool) []byte {
	warning := !offline && st.CircuitBreakers.Tripped
	key := iconCacheKey{
		state:   st.State,
		warning: warning,
		offline: offline,
	}

	iconCacheMu.RLock()
	if cached, ok := iconCache[key]; ok {
		iconCacheMu.RUnlock()
		return cached
	}
	iconCacheMu.RUnlock()

	pngBytes := renderIcon(st.State, warning, offline)

	iconCacheMu.Lock()
	iconCache[key] = pngBytes
	iconCacheMu.Unlock()

	return pngBytes
}

func renderIcon(state caffeine.State, warning bool, offline bool) []byte {
	img := image.NewRGBA(image.Rect(0, 0, iconSize, iconSize))

	ringColor := StateColor(state, offline)
	bgColor := color.RGBA{R: 0x16, G: 0x11, B: 0x0e, A: 0xff} // --bg-desktop

	cupColor := color.RGBA{R: 0xf4, G: 0xee, B: 0xe6, A: 0xff} // --text-main
	if offline {
		cupColor = color.RGBA{R: 0x9e, G: 0x8b, B: 0x7d, A: 0xff} // --text-muted
	} else if state == caffeine.StateIdle {
		cupColor = color.RGBA{R: 0xc9, G: 0xb9, B: 0xaa, A: 0xff} // Soft warm cream
	}

	// 1. Circular dark badge with colored outer ring
	cx, cy := 31.5, 31.5
	outerR := 30.0
	innerR := 25.5
	for y := 0; y < iconSize; y++ {
		for x := 0; x < iconSize; x++ {
			dx := float64(x) - cx
			dy := float64(y) - cy
			dist := math.Hypot(dx, dy)

			if dist > outerR+0.5 {
				continue
			}

			outerAlpha := clamp01(outerR + 0.5 - dist)
			if dist >= innerR {
				// Ring region with soft inner blend onto dark badge
				ringAlpha := clamp01(dist - innerR + 0.5)
				c := lerpColor(bgColor, ringColor, ringAlpha)
				c.A = uint8(math.Round(255.0 * outerAlpha))
				blendPixel(img, x, y, c)
			} else {
				c := bgColor
				c.A = uint8(math.Round(255.0 * outerAlpha))
				blendPixel(img, x, y, c)
			}
		}
	}

	// 2. Coffee cup body (x in [17, 40], y in [27, 44], tapered lower corners)
	drawRoundedRect(img, 17, 27, 40, 44, 4.5, cupColor)
	// Flatten top rim slightly so cup has a crisp open mug top
	drawRect(img, 17, 27, 40, 32, cupColor)
	// Subtle coffee surface accent strip inside top rim
	if !offline && state != caffeine.StateIdle {
		drawRect(img, 19, 28, 38, 30, ringColor)
	}

	// 3. Cup handle on the right side
	hx, hy := 40.0, 35.0
	for y := 27; y <= 43; y++ {
		for x := 39; x <= 48; x++ {
			dx := float64(x) - hx
			dy := float64(y) - hy
			if dx < 0 {
				continue
			}
			dist := math.Hypot(dx, dy)
			if dist >= 3.2 && dist <= 6.8 {
				alpha := clamp01(math.Min(dist-3.2+0.5, 6.8-dist+0.5))
				c := cupColor
				c.A = uint8(math.Round(float64(c.A) * alpha))
				blendPixel(img, x, y, c)
			}
		}
	}

	// 4. Saucer beneath the cup
	drawRoundedRect(img, 14, 46, 44, 50, 2.0, cupColor)

	// 5. Steam waves when active/cooldown/override/waiting
	if !offline && state != caffeine.StateIdle {
		steamOffsets := []float64{22.5, 28.5, 34.5}
		for idx, sx := range steamOffsets {
			phase := float64(idx) * 0.9
			for y := 13; y <= 24; y++ {
				waveX := sx + math.Sin(float64(y)*0.55+phase)*1.4
				for x := int(math.Floor(waveX - 2)); x <= int(math.Ceil(waveX+2)); x++ {
					dist := math.Abs(float64(x) - waveX)
					if dist <= 1.35 {
						alpha := clamp01(1.35 - dist)
						c := ringColor
						c.A = uint8(math.Round(235.0 * alpha))
						blendPixel(img, x, y, c)
					}
				}
			}
		}
	}

	// 6. Circuit-breaker warning badge dot (#c4554d with #f4eee6 border) in top-right corner
	if warning {
		wx, wy := 50.0, 14.0
		borderR := 9.0
		dotR := 6.8
		borderColor := color.RGBA{R: 0xf4, G: 0xee, B: 0xe6, A: 0xff} // --text-main
		dotColor := color.RGBA{R: 0xc4, G: 0x55, B: 0x4d, A: 0xff}    // --accent-danger
		for y := 3; y <= 25; y++ {
			for x := 39; x <= 61; x++ {
				dist := math.Hypot(float64(x)-wx, float64(y)-wy)
				if dist > borderR+0.5 {
					continue
				}
				outerAlpha := clamp01(borderR + 0.5 - dist)
				if dist <= dotR {
					c := lerpColor(borderColor, dotColor, clamp01(dotR-dist+0.5))
					c.A = uint8(math.Round(255.0 * outerAlpha))
					blendPixel(img, x, y, c)
				} else {
					c := borderColor
					c.A = uint8(math.Round(255.0 * outerAlpha))
					blendPixel(img, x, y, c)
				}
			}
		}
	}

	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func drawRect(img *image.RGBA, x0, y0, x1, y1 int, c color.RGBA) {
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			blendPixel(img, x, y, c)
		}
	}
}

func drawRoundedRect(img *image.RGBA, x0, y0, x1, y1 int, r float64, c color.RGBA) {
	fx0, fy0 := float64(x0), float64(y0)
	fx1, fy1 := float64(x1), float64(y1)
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			px, py := float64(x), float64(y)
			cx := math.Max(fx0+r, math.Min(px, fx1-r))
			cy := math.Max(fy0+r, math.Min(py, fy1-r))
			dist := math.Hypot(px-cx, py-cy)
			if dist <= r+0.5 {
				alpha := clamp01(r + 0.5 - dist)
				pxColor := c
				pxColor.A = uint8(math.Round(float64(c.A) * alpha))
				blendPixel(img, x, y, pxColor)
			}
		}
	}
}

func blendPixel(img *image.RGBA, x, y int, src color.RGBA) {
	if !image.Pt(x, y).In(img.Bounds()) || src.A == 0 {
		return
	}
	if src.A == 255 {
		img.SetRGBA(x, y, src)
		return
	}
	dst := img.RGBAAt(x, y)
	sa := float64(src.A) / 255.0
	da := float64(dst.A) / 255.0
	outA := sa + da*(1.0-sa)
	if outA == 0 {
		return
	}
	r := (float64(src.R)*sa + float64(dst.R)*da*(1.0-sa)) / outA
	g := (float64(src.G)*sa + float64(dst.G)*da*(1.0-sa)) / outA
	b := (float64(src.B)*sa + float64(dst.B)*da*(1.0-sa)) / outA
	img.SetRGBA(x, y, color.RGBA{
		R: uint8(math.Round(r)),
		G: uint8(math.Round(g)),
		B: uint8(math.Round(b)),
		A: uint8(math.Round(outA * 255.0)),
	})
}

func lerpColor(a, b color.RGBA, t float64) color.RGBA {
	t = clamp01(t)
	return color.RGBA{
		R: uint8(math.Round(float64(a.R)*(1-t) + float64(b.R)*t)),
		G: uint8(math.Round(float64(a.G)*(1-t) + float64(b.G)*t)),
		B: uint8(math.Round(float64(a.B)*(1-t) + float64(b.B)*t)),
		A: uint8(math.Round(float64(a.A)*(1-t) + float64(b.A)*t)),
	}
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
