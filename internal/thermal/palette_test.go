package thermal

import (
	"image/color"
	"math"
	"testing"
)

func TestPaletteString(t *testing.T) {
	cases := []struct {
		palette Palette
		want    string
	}{
		{PaletteIron, "铁红"},
		{PaletteRainbow, "彩虹"},
		{PaletteWhiteHot, "白热"},
		{PaletteBlackHot, "黑热"},
	}
	for _, c := range cases {
		if got := c.palette.String(); got != c.want {
			t.Fatalf("Palette(%d).String() = %q，期望 %q", c.palette, got, c.want)
		}
	}
}

func TestPaletteEndpoints(t *testing.T) {
	cases := []struct {
		name    string
		palette Palette
		t       float32
		want    color.RGBA
	}{
		{"铁红低端", PaletteIron, 0, color.RGBA{R: 0x00, G: 0x00, B: 0x00, A: 0xFF}},
		{"铁红高端", PaletteIron, 1, color.RGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}},
		{"彩虹低端", PaletteRainbow, 0, color.RGBA{R: 0x00, G: 0x00, B: 0xFF, A: 0xFF}},
		{"彩虹青", PaletteRainbow, 0.25, color.RGBA{R: 0x00, G: 0xFF, B: 0xFF, A: 0xFF}},
		{"彩虹绿", PaletteRainbow, 0.5, color.RGBA{R: 0x00, G: 0xFF, B: 0x00, A: 0xFF}},
		{"彩虹黄", PaletteRainbow, 0.75, color.RGBA{R: 0xFF, G: 0xFF, B: 0x00, A: 0xFF}},
		{"彩虹高端", PaletteRainbow, 1, color.RGBA{R: 0xFF, G: 0x00, B: 0x00, A: 0xFF}},
		{"白热低端", PaletteWhiteHot, 0, color.RGBA{R: 0x00, G: 0x00, B: 0x00, A: 0xFF}},
		{"白热高端", PaletteWhiteHot, 1, color.RGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}},
		{"黑热低端", PaletteBlackHot, 0, color.RGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}},
		{"黑热高端", PaletteBlackHot, 1, color.RGBA{R: 0x00, G: 0x00, B: 0x00, A: 0xFF}},
	}
	for _, c := range cases {
		if got := c.palette.Color(c.t); got != c.want {
			t.Fatalf("%s: Color(%v) = %+v，期望 %+v", c.name, c.t, got, c.want)
		}
	}
}

func TestPaletteClampAndNaN(t *testing.T) {
	for _, p := range []Palette{PaletteIron, PaletteRainbow, PaletteWhiteHot, PaletteBlackHot} {
		if got, want := p.Color(-1), p.Color(0); got != want {
			t.Fatalf("%v Color(-1) = %+v，期望与 0 相同 %+v", p, got, want)
		}
		if got, want := p.Color(2), p.Color(1); got != want {
			t.Fatalf("%v Color(2) = %+v，期望与 1 相同 %+v", p, got, want)
		}
		if got, want := p.Color(float32(math.NaN())), p.Color(0); got != want {
			t.Fatalf("%v Color(NaN) = %+v，期望与 0 相同 %+v", p, got, want)
		}
	}
}

func TestIronLuminanceMonotonic(t *testing.T) {
	prev := -1.0
	for i := 0; i <= 100; i++ {
		c := PaletteIron.Color(float32(i) / 100)
		lum := 0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)
		if lum < prev-1e-9 {
			t.Fatalf("铁红亮度在 t=%.2f 处下降: %.3f < %.3f", float32(i)/100, lum, prev)
		}
		prev = lum
	}
}
