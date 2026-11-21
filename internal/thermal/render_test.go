package thermal

import (
	"image/color"
	"math"
	"testing"

	"c-thermal-studio/internal/protocol"
)

func TestRenderDefaultSizeAndInvalidPixel(t *testing.T) {
	frame := &protocol.ThermalFrame{}
	for i := range frame.Temps {
		frame.Temps[i] = float32(math.NaN())
	}
	img := Render(frame, RenderOptions{Palette: PaletteIron})
	if img.Bounds().Dx() != protocol.ThermalCols || img.Bounds().Dy() != protocol.ThermalRows {
		t.Fatalf("默认尺寸 = %v，期望 32×24", img.Bounds())
	}
	want := color.RGBA{R: 0x20, G: 0x20, B: 0x20, A: 0xFF}
	if got := img.RGBAAt(0, 0); got != want {
		t.Fatalf("NaN 像素颜色 = %+v，期望 %+v", got, want)
	}
	if got := img.RGBAAt(31, 23); got != want {
		t.Fatalf("NaN 像素颜色 = %+v，期望 %+v", got, want)
	}
}

func TestRenderSizes(t *testing.T) {
	frame := &protocol.ThermalFrame{}
	img := Render(frame, RenderOptions{Width: 128, Height: 96, Smooth: true})
	if img.Bounds().Dx() != 128 || img.Bounds().Dy() != 96 {
		t.Fatalf("渲染尺寸 = %v，期望 128×96", img.Bounds())
	}
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] != 0xFF {
			t.Fatalf("像素 alpha 不透明失败: 偏移 %d = %d", i, img.Pix[i])
		}
	}
}

func TestRenderNilFrame(t *testing.T) {
	img := Render(nil, RenderOptions{Width: 64, Height: 48, Palette: PaletteRainbow})
	if img.Bounds().Dx() != 64 || img.Bounds().Dy() != 48 {
		t.Fatalf("渲染尺寸 = %v", img.Bounds())
	}
	want := color.RGBA{R: 0x20, G: 0x20, B: 0x20, A: 0xFF}
	if got := img.RGBAAt(10, 10); got != want {
		t.Fatalf("nil 帧像素 = %+v，期望 %+v", got, want)
	}
}

func TestRenderSmoothWithNaN(t *testing.T) {
	frame := &protocol.ThermalFrame{}
	for i := range frame.Temps {
		if i%3 == 0 {
			frame.Temps[i] = float32(math.NaN())
			continue
		}
		frame.Temps[i] = float32(i%40) - 10
	}
	img := Render(frame, RenderOptions{
		Palette: PaletteRainbow,
		Span:    Span{Min: -10, Max: 30},
		Width:   320,
		Height:  240,
		Smooth:  true,
	})
	if img.Bounds().Dx() != 320 || img.Bounds().Dy() != 240 {
		t.Fatalf("平滑渲染尺寸 = %v", img.Bounds())
	}
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] != 0xFF {
			t.Fatalf("平滑渲染出现半透明像素: 偏移 %d", i)
		}
	}
}

func TestRenderPaletteChangesPixels(t *testing.T) {
	frame := &protocol.ThermalFrame{}
	for i := range frame.Temps {
		frame.Temps[i] = 10
	}
	opts := RenderOptions{Span: Span{Min: 0, Max: 20}, Width: 32, Height: 24}
	white := Render(frame, RenderOptions{Palette: PaletteWhiteHot, Span: opts.Span, Width: 32, Height: 24})
	black := Render(frame, RenderOptions{Palette: PaletteBlackHot, Span: opts.Span, Width: 32, Height: 24})
	if white.RGBAAt(0, 0) == black.RGBAAt(0, 0) {
		t.Fatal("白热与黑热渲染结果应不同")
	}
}

func BenchmarkRenderNearest1280x960(b *testing.B) {
	frame := benchmarkFrame()
	opts := RenderOptions{Palette: PaletteIron, Span: Span{Min: -10, Max: 40}, Width: 1280, Height: 960}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		Render(frame, opts)
	}
}

func BenchmarkRenderSmooth1280x960(b *testing.B) {
	frame := benchmarkFrame()
	opts := RenderOptions{Palette: PaletteIron, Span: Span{Min: -10, Max: 40}, Width: 1280, Height: 960, Smooth: true}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		Render(frame, opts)
	}
}

func benchmarkFrame() *protocol.ThermalFrame {
	frame := &protocol.ThermalFrame{}
	for i := range frame.Temps {
		frame.Temps[i] = float32(i%50) - 10
	}
	return frame
}

func TestRenderIsotherm(t *testing.T) {
	frame := &protocol.ThermalFrame{}
	for i := 0; i < protocol.ThermalPixelCount; i++ {
		if i%2 == 0 {
			frame.Temps[i] = 25
		} else {
			frame.Temps[i] = 5
		}
	}
	opts := RenderOptions{
		Palette: PaletteIron,
		Span:    Span{Min: 0, Max: 30},
		Width:   32,
		Height:  24,
	}
	base := Render(frame, opts)
	threshold := float32(20)
	opts.Isotherm = &threshold
	highlighted := Render(frame, opts)

	if base.RGBAAt(0, 0) == highlighted.RGBAAt(0, 0) {
		t.Fatal("高温像素应被等温线高亮")
	}
	if base.RGBAAt(1, 0) != highlighted.RGBAAt(1, 0) {
		t.Fatal("低于阈值的像素不应被高亮")
	}

	nanThreshold := float32(math.NaN())
	opts.Isotherm = &nanThreshold
	ignored := Render(frame, opts)
	if ignored.RGBAAt(0, 0) != base.RGBAAt(0, 0) {
		t.Fatal("NaN 等温阈值应被忽略")
	}
}
