package uvc

import (
	"image"
	"image/draw"
	"math"
)

// ScaleMode 选择预览与保存时的放大算法。
type ScaleMode uint8

const (
	Nearest ScaleMode = iota
	Bilinear
	Bicubic
)

// ScaleRGBA 把 src 缩放到 dstW×dstH，返回可交给 MyGo Bitmap 的 RGBA 图像。
func ScaleRGBA(src image.Image, dstW, dstH int, mode ScaleMode) *image.RGBA {
	dstW, dstH = max(0, dstW), max(0, dstH)
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	if src == nil || dstW == 0 || dstH == 0 {
		return dst
	}
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	if sw <= 0 || sh <= 0 {
		return dst
	}
	if sw == dstW && sh == dstH {
		draw.Draw(dst, dst.Bounds(), src, sb.Min, draw.Src)
		return dst
	}

	s := rgbaSource(src, sw, sh)
	switch mode {
	case Bilinear:
		scaleBilinear(dst, s, dstW, dstH, sw, sh)
	case Bicubic:
		scaleBicubic(dst, s, dstW, dstH, sw, sh)
	default:
		scaleNearest(dst, s, dstW, dstH, sw, sh)
	}
	return dst
}

func rgbaSource(src image.Image, w, h int) *image.RGBA {
	if m, ok := src.(*image.RGBA); ok && m.Rect.Min == (image.Point{}) {
		return m
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(out, out.Bounds(), src, src.Bounds().Min, draw.Src)
	return out
}

func scaleNearest(dst, src *image.RGBA, dstW, dstH, sw, sh int) {
	for y := 0; y < dstH; y++ {
		sy := y * sh / dstH
		srcRow := sy * src.Stride
		dstRow := y * dst.Stride
		for x := 0; x < dstW; x++ {
			sx := x * sw / dstW
			si := srcRow + sx*4
			di := dstRow + x*4
			copy(dst.Pix[di:di+4], src.Pix[si:si+4])
		}
	}
}

type linearSpan struct {
	lo, hi int
	frac   float64
}

func scaleBilinear(dst, src *image.RGBA, dstW, dstH, sw, sh int) {
	xs := make([]linearSpan, dstW)
	for x := range xs {
		sx := clampCoord((float64(x)+0.5)*float64(sw)/float64(dstW)-0.5, sw)
		lo := int(math.Floor(sx))
		hi := min(lo+1, sw-1)
		xs[x] = linearSpan{lo: lo, hi: hi, frac: sx - float64(lo)}
	}
	ys := make([]linearSpan, dstH)
	for y := range ys {
		sy := clampCoord((float64(y)+0.5)*float64(sh)/float64(dstH)-0.5, sh)
		lo := int(math.Floor(sy))
		hi := min(lo+1, sh-1)
		ys[y] = linearSpan{lo: lo, hi: hi, frac: sy - float64(lo)}
	}

	for y := 0; y < dstH; y++ {
		spanY := ys[y]
		row0 := spanY.lo * src.Stride
		row1 := spanY.hi * src.Stride
		wy := spanY.frac
		dstRow := y * dst.Stride
		for x := 0; x < dstW; x++ {
			spanX := xs[x]
			col0 := spanX.lo * 4
			col1 := spanX.hi * 4
			wx := spanX.frac
			for c := 0; c < 4; c++ {
				top := float64(src.Pix[row0+col0+c])*(1-wx) + float64(src.Pix[row0+col1+c])*wx
				bottom := float64(src.Pix[row1+col0+c])*(1-wx) + float64(src.Pix[row1+col1+c])*wx
				dst.Pix[dstRow+x*4+c] = clampByte(top*(1-wy) + bottom*wy)
			}
		}
	}
}

type cubicTap struct {
	idx int
	w   float64
}

func scaleBicubic(dst, src *image.RGBA, dstW, dstH, sw, sh int) {
	xs := make([][4]cubicTap, dstW)
	for x := range xs {
		sx := clampCoord((float64(x)+0.5)*float64(sw)/float64(dstW)-0.5, sw)
		xs[x] = cubicTaps(sx, sw)
	}
	ys := make([][4]cubicTap, dstH)
	for y := range ys {
		sy := clampCoord((float64(y)+0.5)*float64(sh)/float64(dstH)-0.5, sh)
		ys[y] = cubicTaps(sy, sh)
	}

	for y := 0; y < dstH; y++ {
		ty := ys[y]
		dstRow := y * dst.Stride
		for x := 0; x < dstW; x++ {
			tx := xs[x]
			var sum [4]float64
			for j := 0; j < 4; j++ {
				row := ty[j].idx * src.Stride
				wy := ty[j].w
				for i := 0; i < 4; i++ {
					w := wy * tx[i].w
					si := row + tx[i].idx*4
					sum[0] += float64(src.Pix[si]) * w
					sum[1] += float64(src.Pix[si+1]) * w
					sum[2] += float64(src.Pix[si+2]) * w
					sum[3] += float64(src.Pix[si+3]) * w
				}
			}
			di := dstRow + x*4
			dst.Pix[di] = clampByte(sum[0])
			dst.Pix[di+1] = clampByte(sum[1])
			dst.Pix[di+2] = clampByte(sum[2])
			dst.Pix[di+3] = clampByte(sum[3])
		}
	}
}

func cubicTaps(s float64, size int) [4]cubicTap {
	base := int(math.Floor(s))
	f := s - float64(base)
	w0 := catmullRom(f + 1)
	w1 := catmullRom(f)
	w2 := catmullRom(1 - f)
	w3 := catmullRom(2 - f)
	idx := [4]int{base - 1, base, base + 1, base + 2}
	for i := range idx {
		idx[i] = min(max(idx[i], 0), size-1)
	}
	return [4]cubicTap{
		{idx: idx[0], w: w0},
		{idx: idx[1], w: w1},
		{idx: idx[2], w: w2},
		{idx: idx[3], w: w3},
	}
}

// catmullRom 是 a=-0.5 的 Catmull-Rom 三次卷积核。
func catmullRom(t float64) float64 {
	if t < 0 {
		t = -t
	}
	switch {
	case t < 1:
		return 1.5*t*t*t - 2.5*t*t + 1
	case t < 2:
		return -0.5*t*t*t + 2.5*t*t - 4*t + 2
	default:
		return 0
	}
}

func clampCoord(s float64, size int) float64 {
	if s < 0 {
		return 0
	}
	if max := float64(size - 1); s > max {
		return max
	}
	return s
}

func clampByte(v float64) uint8 {
	switch {
	case v <= 0:
		return 0
	case v >= 255:
		return 255
	default:
		return uint8(math.Round(v))
	}
}
