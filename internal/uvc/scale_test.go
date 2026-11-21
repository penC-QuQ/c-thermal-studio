package uvc

import (
	"image"
	"image/color"
	"testing"
)

func TestScaleRGBASize(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 3, 2))
	for _, mode := range []ScaleMode{Nearest, Bilinear, Bicubic} {
		out := ScaleRGBA(src, 7, 5, mode)
		if b := out.Bounds(); b.Dx() != 7 || b.Dy() != 5 {
			t.Fatalf("mode %d：尺寸为 %d×%d，期望 7×5", mode, b.Dx(), b.Dy())
		}
	}
	for _, size := range [][2]int{{0, 5}, {5, 0}, {-2, 3}} {
		out := ScaleRGBA(src, size[0], size[1], Bilinear)
		if !out.Bounds().Empty() {
			t.Fatalf("尺寸 %d×%d 应返回空图，得到 %v", size[0], size[1], out.Bounds())
		}
	}
}

func TestScaleRGBACorners(t *testing.T) {
	red := color.RGBA{R: 255, A: 255}
	green := color.RGBA{G: 255, A: 255}
	blue := color.RGBA{B: 255, A: 255}
	white := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	src := image.NewRGBA(image.Rect(0, 0, 2, 2))
	src.SetRGBA(0, 0, red)
	src.SetRGBA(1, 0, green)
	src.SetRGBA(0, 1, blue)
	src.SetRGBA(1, 1, white)

	corners := []struct {
		x, y int
		want color.RGBA
	}{
		{0, 0, red},
		{8, 0, green},
		{0, 6, blue},
		{8, 6, white},
	}
	for _, mode := range []ScaleMode{Nearest, Bilinear, Bicubic} {
		out := ScaleRGBA(src, 9, 7, mode)
		for _, c := range corners {
			if got := out.RGBAAt(c.x, c.y); got != c.want {
				t.Fatalf("mode %d 角点 (%d,%d)＝%v，期望 %v", mode, c.x, c.y, got, c.want)
			}
		}
	}
}

func TestScaleRGBABilinearMidpoint(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 2, 1))
	src.SetRGBA(0, 0, color.RGBA{A: 255})
	src.SetRGBA(1, 0, color.RGBA{R: 255, A: 255})
	out := ScaleRGBA(src, 4, 1, Bilinear)
	want := []uint8{0, 64, 191, 255}
	for x, w := range want {
		if got := out.RGBAAt(x, 0).R; got != w {
			t.Fatalf("x=%d 的双线性值为 %d，期望 %d", x, got, w)
		}
	}
}

func TestScaleRGBAConstant(t *testing.T) {
	fill := color.RGBA{R: 17, G: 34, B: 51, A: 200}
	src := image.NewRGBA(image.Rect(0, 0, 5, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 5; x++ {
			src.SetRGBA(x, y, fill)
		}
	}
	for _, mode := range []ScaleMode{Nearest, Bilinear, Bicubic} {
		out := ScaleRGBA(src, 13, 11, mode)
		for y := 0; y < 11; y++ {
			for x := 0; x < 13; x++ {
				if got := out.RGBAAt(x, y); got != fill {
					t.Fatalf("mode %d 常量图在 (%d,%d) 变为 %v", mode, x, y, got)
				}
			}
		}
	}
}

func TestScaleRGBAOffsetSource(t *testing.T) {
	src := image.NewRGBA(image.Rect(10, 20, 12, 22))
	src.SetRGBA(10, 20, color.RGBA{R: 255, A: 255})
	src.SetRGBA(11, 21, color.RGBA{B: 255, A: 255})
	out := ScaleRGBA(src, 6, 6, Bilinear)
	if got := out.RGBAAt(0, 0); got != (color.RGBA{R: 255, A: 255}) {
		t.Fatalf("非零原点源图左上角为 %v", got)
	}
	if got := out.RGBAAt(5, 5); got != (color.RGBA{B: 255, A: 255}) {
		t.Fatalf("非零原点源图右下角为 %v", got)
	}
}
