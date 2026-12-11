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

// StateColor returns the warm espresso/crema RGBA color corresponding to an engine state.
func StateColor(state caffeine.State, offline bool) color.RGBA {
	if offline {
		return color.RGBA{R: 0x6e, G: 0x59, B: 0x4d, A: 0xff} // Muted Espresso #6e594d
	}

	switch state {
	case caffeine.StateActive:
		return color.RGBA{R: 0xc9, G: 0x8a, B: 0x4c, A: 0xff} // Warm Crema Gold #c98a4c
	case caffeine.StateCooldown:
		return color.RGBA{R: 0xad, G: 0x6a, B: 0x3b, A: 0xff} // Roasted Caramel #ad6a3b
	case caffeine.StateOverride:
		return color.RGBA{R: 0xb5, G: 0x76, B: 0x42, A: 0xff} // Amber Roast #b57642
	case caffeine.StateWaitingApproval:
		return color.RGBA{R: 0xbd, G: 0x62, B: 0x38, A: 0xff} // Burnt Sienna #bd6238
	case caffeine.StateIdle:
		return color.RGBA{R: 0x9e, G: 0x8b, B: 0x7d, A: 0xff} // Warm Taupe #9e8b7d
	default:
		return color.RGBA{R: 0x9e, G: 0x8b, B: 0x7d, A: 0xff}
	}
}

// IconForStatus renders and caches a 64x64 frameless RGBA PNG coffee-cup silhouette for the given status.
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

	cupColor := StateColor(state, offline)
	if warning {
		cupColor = color.RGBA{R: 0x9e, G: 0x8b, B: 0x7d, A: 0xff} // Muted #9e8b7d when safety-disabled
	}

	// 1. Frameless coffee cup body on transparent canvas (x:[10..44], y:[24..50], rounded bottom)
	drawRoundedRect(img, 10, 24, 44, 50, 7.0, cupColor)
	// Crisp flat top rim
	drawRect(img, 10, 24, 44, 34, cupColor)

	// 2. Bold cup handle on the right side (x:[43..55], y:[28..45])
	hx, hy := 44.5, 36.5
	for y := 27; y <= 46; y++ {
		for x := 43; x <= 55; x++ {
			dx := float64(x) - hx
			dy := float64(y) - hy
			if dx < -1.0 {
				continue
			}
			dist := math.Hypot(dx, dy)
			if dist >= 4.4 && dist <= 9.2 {
				alpha := clamp01(math.Min(dist-4.4+0.5, 9.2-dist+0.5))
				c := cupColor
				c.A = uint8(math.Round(float64(c.A) * alpha))
				blendPixel(img, x, y, c)
			}
		}
	}

	// 3. Crisp saucer base beneath the cup (y:[53..57])
	drawRoundedRect(img, 6, 53, 48, 57, 2.0, cupColor)

	// 4. Manual Force Awake indicator dot centered on the cup body
	if !offline && !warning && state == caffeine.StateOverride {
		dotColor := color.RGBA{R: 0xf4, G: 0xee, B: 0xe6, A: 0xff}
		dotR := 3.5
		for y := 33; y <= 41; y++ {
			for x := 23; x <= 31; x++ {
				dist := math.Hypot(float64(x)-27.0, float64(y)-37.0)
				if dist <= dotR+0.5 {
					c := dotColor
					c.A = uint8(math.Round(255.0 * clamp01(dotR+0.5-dist)))
					blendPixel(img, x, y, c)
				}
			}
		}
	}

	// 5. Rising steam waves when active/cooldown/override/waiting (omitted when idle, offline, or warning)
	if !offline && !warning && state != caffeine.StateIdle {
		steamColor := color.RGBA{R: 0xf4, G: 0xee, B: 0xe6, A: 0xff}
		if state == caffeine.StateCooldown {
			steamColor = color.RGBA{R: 0xe8, G: 0xd5, B: 0xc0, A: 0xff}
		}
		steamOffsets := []float64{18.0, 27.0, 36.0}
		for idx, sx := range steamOffsets {
			phase := float64(idx) * 0.9
			for y := 7; y <= 20; y++ {
				waveX := sx + math.Sin(float64(y)*0.45+phase)*1.6
				for x := int(math.Floor(waveX - 2.5)); x <= int(math.Ceil(waveX+2.5)); x++ {
					dist := math.Abs(float64(x) - waveX)
					if dist <= 1.75 {
						alpha := clamp01(1.75 - dist)
						c := steamColor
						c.A = uint8(math.Round(240.0 * alpha))
						blendPixel(img, x, y, c)
					}
				}
			}
		}
	}

	// 6. Circuit-breaker warning badge dot (#c4554d with #f4eee6 border) in top-right corner
	if warning {
		wx, wy := 51.0, 13.0
		borderR := 9.5
		dotR := 7.0
		borderColor := color.RGBA{R: 0xf4, G: 0xee, B: 0xe6, A: 0xff}
		dotColor := color.RGBA{R: 0xc4, G: 0x55, B: 0x4d, A: 0xff}
		for y := 2; y <= 24; y++ {
			for x := 40; x <= 62; x++ {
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
