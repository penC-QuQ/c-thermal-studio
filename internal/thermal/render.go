package thermal

import (
	"image"
	"image/color"
	"math"

	"c-thermal-studio/internal/protocol"
)

const paletteLUTSize = 256

var invalidColor = color.RGBA{R: 0x20, G: 0x20, B: 0x20, A: 0xFF}

type RenderOptions struct {
	Palette  Palette
	Span     Span
	Width    int
	Height   int
	Smooth   bool
	Isotherm *float32
}

// Render 将 24×32 温度矩阵渲染为 RGBA 图像。
func Render(frame *protocol.ThermalFrame, opts RenderOptions) *image.RGBA {
	width, height := opts.Width, opts.Height
	if width <= 0 || height <= 0 {
		width, height = protocol.ThermalCols, protocol.ThermalRows
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	if frame == nil {
		fillColor(img, invalidColor)
		return img
	}

	lut := buildPaletteLUT(opts.Palette)
	threshold, hasIsotherm := isothermThreshold(opts.Isotherm)
	if opts.Smooth {
		renderSmooth(img, frame, opts.Span, lut, threshold, hasIsotherm)
	} else {
		renderNearest(img, frame, opts.Span, lut, threshold, hasIsotherm)
	}
	return img
}

func buildPaletteLUT(p Palette) *[paletteLUTSize]color.RGBA {
	lut := new([paletteLUTSize]color.RGBA)
	for i := 0; i < paletteLUTSize; i++ {
		t := float32(i) / float32(paletteLUTSize-1)
		lut[i] = p.Color(t)
	}
	return lut
}

func renderNearest(img *image.RGBA, frame *protocol.ThermalFrame, span Span, lut *[paletteLUTSize]color.RGBA, threshold float32, hasIsotherm bool) {
	width, height := img.Rect.Dx(), img.Rect.Dy()
	for y := 0; y < height; y++ {
		srcRow := (y * protocol.ThermalRows / height) * protocol.ThermalCols
		dst := y * img.Stride
		for x := 0; x < width; x++ {
			srcCol := x * protocol.ThermalCols / width
			c := pixelColor(frame.Temps[srcRow+srcCol], span, lut, threshold, hasIsotherm)
			putPixel(img.Pix, dst+x*4, c)
		}
	}
}

func renderSmooth(img *image.RGBA, frame *protocol.ThermalFrame, span Span, lut *[paletteLUTSize]color.RGBA, threshold float32, hasIsotherm bool) {
	width, height := img.Rect.Dx(), img.Rect.Dy()
	for y := 0; y < height; y++ {
		sy := (float32(y)+0.5)*float32(protocol.ThermalRows)/float32(height) - 0.5
		dst := y * img.Stride
		for x := 0; x < width; x++ {
			sx := (float32(x)+0.5)*float32(protocol.ThermalCols)/float32(width) - 0.5
			temp, ok := bilinearTemp(frame, sx, sy)
			var c color.RGBA
			if ok {
				c = pixelColor(temp, span, lut, threshold, hasIsotherm)
			} else {
				c = invalidColor
			}
			putPixel(img.Pix, dst+x*4, c)
		}
	}
}

func bilinearTemp(frame *protocol.ThermalFrame, sx, sy float32) (float32, bool) {
	sx = clampFloat(sx, 0, float32(protocol.ThermalCols-1))
	sy = clampFloat(sy, 0, float32(protocol.ThermalRows-1))
	x0 := int(math.Floor(float64(sx)))
	y0 := int(math.Floor(float64(sy)))
	x1 := x0 + 1
	y1 := y0 + 1
	if x1 >= protocol.ThermalCols {
		x1 = protocol.ThermalCols - 1
	}
	if y1 >= protocol.ThermalRows {
		y1 = protocol.ThermalRows - 1
	}
	fx := sx - float32(x0)
	fy := sy - float32(y0)

	sum, weight := float32(0), float32(0)
	add := func(temp, w float32) {
		if !validTemp(temp) || w <= 0 {
			return
		}
		sum += temp * w
		weight += w
	}
	add(frame.Temps[y0*protocol.ThermalCols+x0], (1-fx)*(1-fy))
	add(frame.Temps[y0*protocol.ThermalCols+x1], fx*(1-fy))
	add(frame.Temps[y1*protocol.ThermalCols+x0], (1-fx)*fy)
	add(frame.Temps[y1*protocol.ThermalCols+x1], fx*fy)
	if weight <= 0 {
		return 0, false
	}
	return sum / weight, true
}

func pixelColor(temp float32, span Span, lut *[paletteLUTSize]color.RGBA, threshold float32, hasIsotherm bool) color.RGBA {
	t, ok := span.Normalize(temp)
	if !ok {
		return invalidColor
	}
	idx := int(t*float32(paletteLUTSize-1) + 0.5)
	if idx < 0 {
		idx = 0
	} else if idx >= paletteLUTSize {
		idx = paletteLUTSize - 1
	}
	c := lut[idx]
	if hasIsotherm && temp >= threshold {
		c = highlight(c)
	}
	return c
}

func highlight(c color.RGBA) color.RGBA {
	const ratio = float32(0.6)
	return color.RGBA{
		R: uint8(float32(c.R) + (255-float32(c.R))*ratio + 0.5),
		G: uint8(float32(c.G) + (255-float32(c.G))*ratio + 0.5),
		B: uint8(float32(c.B) + (255-float32(c.B))*ratio + 0.5),
		A: 0xFF,
	}
}

func isothermThreshold(isotherm *float32) (float32, bool) {
	if isotherm == nil || !validTemp(*isotherm) {
		return 0, false
	}
	return *isotherm, true
}

func fillColor(img *image.RGBA, c color.RGBA) {
	for i := 0; i < len(img.Pix); i += 4 {
		putPixel(img.Pix, i, c)
	}
}

func putPixel(pix []byte, offset int, c color.RGBA) {
	pix[offset] = c.R
	pix[offset+1] = c.G
	pix[offset+2] = c.B
	pix[offset+3] = c.A
}

func clampFloat(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
