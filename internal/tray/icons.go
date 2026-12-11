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
	img := image.NewNRGBA(image.Rect(0, 0, iconSize, iconSize))

	// Consistent mug silhouette color: warm cream when online (even under warning), muted taupe when offline.
	mugColor := color.RGBA{R: 0xf4, G: 0xee, B: 0xe6, A: 0xff}
	if offline {
		mugColor = color.RGBA{R: 0x9e, G: 0x8b, B: 0x7d, A: 0xff}
	}

	// 1. Frameless coffee cup body on transparent canvas (x:[10..44], y:[24..50], rounded bottom)
	drawRoundedRect(img, 10, 24, 44, 50, 7.0, mugColor)
	// Crisp flat top rim
	drawRect(img, 10, 24, 44, 34, mugColor)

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
				c := mugColor
				c.A = uint8(math.Round(float64(c.A) * alpha))
				blendPixel(img, x, y, c)
			}
		}
	}

	// 3. Crisp saucer base beneath the cup (y:[53..57])
	drawRoundedRect(img, 6, 53, 48, 57, 2.0, mugColor)

	// 4. Recessed power symbol (⏻) centered on the mug body (27.0, 37.5)
	lit := !offline && !warning && state != caffeine.StateIdle
	symbolColor := color.RGBA{R: 0x6e, G: 0x59, B: 0x4d, A: 0xff}
	if lit {
		symbolColor = StateColor(state, false)
	}
	drawPowerEmblem(img, 27.0, 37.5, symbolColor)

	// 5. Colored rising steam waves above the mug (y:[10..21]) when lit
	if lit {
		steamColor := StateColor(state, false)
		steamOffsets := []float64{18.0, 27.0, 36.0}
		for idx, sx := range steamOffsets {
			phase := float64(idx) * 0.9
			for y := 10; y <= 21; y++ {
				waveX := sx + math.Sin(float64(y)*0.45+phase)*1.6
				for x := int(math.Floor(waveX - 2.5)); x <= int(math.Ceil(waveX+2.5)); x++ {
					dist := math.Abs(float64(x) - waveX)
					if dist <= 1.75 {
						alpha := clamp01(1.75 - dist)
						c := steamColor
						c.A = uint8(math.Round(255.0 * alpha))
						blendPixel(img, x, y, c)
					}
				}
			}
		}
	}

	// 6. Corner notifier badges (KDE Plasma update-notifier dot aesthetic)
	if lit && state == caffeine.StateOverride {
		// Manual Override dot (bottom-right): #d99044 fill with #16110e cutout border
		drawNotifierDot(
			img,
			51.0, 51.0,
			6.5, 9.0,
			color.RGBA{R: 0xd9, G: 0x90, B: 0x44, A: 0xff},
			color.RGBA{R: 0x16, G: 0x11, B: 0x0e, A: 0xff},
		)
	}
	if warning {
		// Safety Breaker Warning dot (top-right): #c4554d fill with #f4eee6 border
		drawNotifierDot(
			img,
			51.0, 13.0,
			6.8, 9.0,
			color.RGBA{R: 0xc4, G: 0x55, B: 0x4d, A: 0xff},
			color.RGBA{R: 0xf4, G: 0xee, B: 0xe6, A: 0xff},
		)
	}

	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func drawPowerEmblem(img *image.NRGBA, cx, cy float64, symbolColor color.RGBA) {
	// Dark espresso circular recess (#16110e, radius 9.5) for crisp panel contrast.
	recessColor := color.RGBA{R: 0x16, G: 0x11, B: 0x0e, A: 0xff}
	recessR := 9.5
	for y := int(math.Floor(cy - recessR - 1)); y <= int(math.Ceil(cy + recessR + 1)); y++ {
		for x := int(math.Floor(cx - recessR - 1)); x <= int(math.Ceil(cx + recessR + 1)); x++ {
			dist := math.Hypot(float64(x)-cx, float64(y)-cy)
			if dist <= recessR+0.5 {
				c := recessColor
				c.A = uint8(math.Round(255.0 * clamp01(recessR+0.5-dist)))
				blendPixel(img, x, y, c)
			}
		}
	}

	// Open circular arc (radius 5.6, thickness 2.2) with [-38°, +38°] top gap around 12 o'clock.
	arcR := 5.6
	halfThick := 1.1
	const topGapDeg = 38.0
	for y := int(math.Floor(cy - arcR - halfThick - 1)); y <= int(math.Ceil(cy + arcR + halfThick + 1)); y++ {
		for x := int(math.Floor(cx - arcR - halfThick - 1)); x <= int(math.Ceil(cx + arcR + halfThick + 1)); x++ {
			dx := float64(x) - cx
			dy := float64(y) - cy
			dist := math.Hypot(dx, dy)
			radialDist := math.Abs(dist - arcR)
			if radialDist > halfThick+0.5 {
				continue
			}
			angDeg := math.Abs(math.Atan2(dx, -dy)) * 180.0 / math.Pi
			angDistPx := (angDeg - topGapDeg) * (math.Pi / 180.0) * dist
			alpha := clamp01(halfThick+0.5-radialDist) * clamp01(angDistPx+0.5)
			if alpha > 0 {
				c := symbolColor
				c.A = uint8(math.Round(255.0 * alpha))
				blendPixel(img, x, y, c)
			}
		}
	}

	// Crisp vertical power stem at 12 o'clock (x: 26..28, y: 31..37).
	drawRect(img, 26, 31, 28, 37, symbolColor)
}

func drawNotifierDot(img *image.NRGBA, cx, cy, dotR, borderR float64, dotColor, borderColor color.RGBA) {
	minX := int(math.Floor(cx - borderR - 1))
	maxX := int(math.Ceil(cx + borderR + 1))
	minY := int(math.Floor(cy - borderR - 1))
	maxY := int(math.Ceil(cy + borderR + 1))
	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			dist := math.Hypot(float64(x)-cx, float64(y)-cy)
			if dist > borderR+0.5 {
				continue
			}
			outerAlpha := clamp01(borderR + 0.5 - dist)
			c := borderColor
			if dist <= dotR {
				c = lerpColor(borderColor, dotColor, clamp01(dotR-dist+0.5))
			}
			c.A = uint8(math.Round(255.0 * outerAlpha))
			blendPixel(img, x, y, c)
		}
	}
}

func drawRect(img *image.NRGBA, x0, y0, x1, y1 int, c color.RGBA) {
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			blendPixel(img, x, y, c)
		}
	}
}

func drawRoundedRect(img *image.NRGBA, x0, y0, x1, y1 int, r float64, c color.RGBA) {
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

func blendPixel(img *image.NRGBA, x, y int, src color.RGBA) {
	if !image.Pt(x, y).In(img.Bounds()) || src.A == 0 {
		return
	}
	if src.A == 255 {
		img.SetNRGBA(x, y, color.NRGBA{R: src.R, G: src.G, B: src.B, A: src.A})
		return
	}
	dst := img.NRGBAAt(x, y)
	sa := float64(src.A) / 255.0
	da := float64(dst.A) / 255.0
	outA := sa + da*(1.0-sa)
	if outA == 0 {
		return
	}
	r := (float64(src.R)*sa + float64(dst.R)*da*(1.0-sa)) / outA
	g := (float64(src.G)*sa + float64(dst.G)*da*(1.0-sa)) / outA
	b := (float64(src.B)*sa + float64(dst.B)*da*(1.0-sa)) / outA
	img.SetNRGBA(x, y, color.NRGBA{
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
