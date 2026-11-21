package thermal

import (
	"image/color"
	"math"
)

type Palette int

const (
	PaletteIron Palette = iota
	PaletteRainbow
	PaletteWhiteHot
	PaletteBlackHot
)

// String 返回调色板中文名。
func (p Palette) String() string {
	switch p {
	case PaletteRainbow:
		return "彩虹"
	case PaletteWhiteHot:
		return "白热"
	case PaletteBlackHot:
		return "黑热"
	default:
		return "铁红"
	}
}

type colorStop struct {
	pos float32
	c   color.RGBA
}

var ironStops = [...]colorStop{
	{0.00, color.RGBA{R: 0x00, G: 0x00, B: 0x00, A: 0xFF}},
	{0.15, color.RGBA{R: 0x1E, G: 0x00, B: 0x3C, A: 0xFF}},
	{0.30, color.RGBA{R: 0x6E, G: 0x00, B: 0x78, A: 0xFF}},
	{0.45, color.RGBA{R: 0xC8, G: 0x14, B: 0x3C, A: 0xFF}},
	{0.60, color.RGBA{R: 0xF0, G: 0x50, B: 0x00, A: 0xFF}},
	{0.75, color.RGBA{R: 0xFF, G: 0xAA, B: 0x00, A: 0xFF}},
	{0.88, color.RGBA{R: 0xFF, G: 0xF0, B: 0x50, A: 0xFF}},
	{1.00, color.RGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}},
}

var rainbowStops = [...]colorStop{
	{0.00, color.RGBA{R: 0x00, G: 0x00, B: 0xFF, A: 0xFF}},
	{0.25, color.RGBA{R: 0x00, G: 0xFF, B: 0xFF, A: 0xFF}},
	{0.50, color.RGBA{R: 0x00, G: 0xFF, B: 0x00, A: 0xFF}},
	{0.75, color.RGBA{R: 0xFF, G: 0xFF, B: 0x00, A: 0xFF}},
	{1.00, color.RGBA{R: 0xFF, G: 0x00, B: 0x00, A: 0xFF}},
}

// Color 将 0..1 的归一化温度映射为不透明颜色。
func (p Palette) Color(t float32) color.RGBA {
	if math.IsNaN(float64(t)) {
		t = 0
	}
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}

	switch p {
	case PaletteRainbow:
		return sampleStops(rainbowStops[:], t)
	case PaletteWhiteHot:
		g := grayLevel(t)
		return color.RGBA{R: g, G: g, B: g, A: 0xFF}
	case PaletteBlackHot:
		g := 0xFF - grayLevel(t)
		return color.RGBA{R: g, G: g, B: g, A: 0xFF}
	default:
		return sampleStops(ironStops[:], t)
	}
}

func sampleStops(stops []colorStop, t float32) color.RGBA {
	if t <= stops[0].pos {
		return stops[0].c
	}
	for i := 1; i < len(stops); i++ {
		if t <= stops[i].pos {
			span := stops[i].pos - stops[i-1].pos
			if span <= 0 {
				return stops[i].c
			}
			f := (t - stops[i-1].pos) / span
			return color.RGBA{
				R: mix8(stops[i-1].c.R, stops[i].c.R, f),
				G: mix8(stops[i-1].c.G, stops[i].c.G, f),
				B: mix8(stops[i-1].c.B, stops[i].c.B, f),
				A: 0xFF,
			}
		}
	}
	return stops[len(stops)-1].c
}

func mix8(a, b uint8, t float32) uint8 {
	return uint8(float32(a) + (float32(b)-float32(a))*t + 0.5)
}

func grayLevel(t float32) uint8 {
	return uint8(math.Round(float64(t) * 255))
}
