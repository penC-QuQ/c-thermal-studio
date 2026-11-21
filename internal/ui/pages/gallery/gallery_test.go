package gallery

import (
	"image"
	"image/color"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"c-thermal-studio/internal/app"
	gal "c-thermal-studio/internal/gallery"
)

func TestPageBuildsBatchControls(t *testing.T) {
	a := app.New()
	p := New(a)
	p.inited = true
	p.root = t.TempDir()
	p.sideMode = 1
	p.items = []gal.Item{{
		Name: "IMG_0001.bmp",
		Path: filepath.Join(p.root, "IMG_0001.bmp"),
		Size: 1,
	}}

	tt := ui.NewTester(p.View, 1280, 900)
	for _, want := range []string{
		"批量导出与原图归档",
		"全选",
		"清除选择",
		"导出选中 (0)",
		"导出全部 (1)",
		"归档选中 (0)",
		"归档全部 (1)",
		"覆盖同名文件",
	} {
		if !tt.HasText(want) {
			t.Fatalf("缺少文本 %q，当前文本: %q", want, tt.Texts())
		}
	}

	p.selection.Add(p.items[0].Path)
	tt.Frame()
	if !tt.HasText("已选择 1 / 1 张") {
		t.Fatalf("选择计数未更新: %q", tt.Texts())
	}
	if !tt.HasText("导出选中 (1)") || !tt.HasText("归档选中 (1)") {
		t.Fatalf("批量按钮计数未更新: %q", tt.Texts())
	}

	p.sideMode = 0
	p.chosen = 0
	tt.Frame()
	for _, want := range []string{"热图详情", "查看 8×", "导出 PNG…", "滚轮缩放 · 拖动平移"} {
		if !tt.HasText(want) {
			t.Fatalf("详情面板缺少文本 %q，当前文本: %q", want, tt.Texts())
		}
	}
}

func TestSelectionHelpers(t *testing.T) {
	dir := t.TempDir()
	p := New(app.New())
	p.items = []gal.Item{
		{Name: "IMG_0001.bmp", Path: filepath.Join(dir, "IMG_0001.bmp")},
		{Name: "IMG_0002.bmp", Path: filepath.Join(dir, "IMG_0002.bmp")},
	}

	p.selectAll()
	if got := len(p.selectedItems()); got != 2 {
		t.Fatalf("全选后选中 %d 张，期望 2", got)
	}
	p.selection.Remove(p.items[0].Path)
	if got := len(p.selectedItems()); got != 1 || p.selectedItems()[0].Name != "IMG_0002.bmp" {
		t.Fatalf("清除单项后选中 %+v", p.selectedItems())
	}
	p.selection.Clear()
	if got := len(p.selectedItems()); got != 0 {
		t.Fatalf("清除后仍选中 %d 张", got)
	}

	p.selection.Add(p.items[0].Path)
	p.items = p.items[1:]
	p.pruneSelection()
	if p.selection.Has(filepath.Join(dir, "IMG_0001.bmp")) {
		t.Fatal("失效条目未被清理")
	}
}

func TestZoomAtKeepsPointerAnchor(t *testing.T) {
	p := &Page{
		viewSrcW: defaultSourceW,
		viewSrcH: defaultSourceH,
		viewW:    defaultViewW,
		viewH:    defaultViewH,
		viewZoom: 8,
	}
	x, y := float32(100), float32(80)
	beforeX := (x - p.originX(float32(defaultSourceW)*p.viewZoom)) / p.viewZoom
	beforeY := (y - p.originY(float32(defaultSourceH)*p.viewZoom)) / p.viewZoom

	p.zoomAt(x, y, 16)
	if p.viewZoom != 16 {
		t.Fatalf("缩放 = %v，期望 16", p.viewZoom)
	}
	afterX := (x - p.originX(float32(defaultSourceW)*p.viewZoom)) / p.viewZoom
	afterY := (y - p.originY(float32(defaultSourceH)*p.viewZoom)) / p.viewZoom
	if diff(beforeX, afterX) > 0.001 || diff(beforeY, afterY) > 0.001 {
		t.Fatalf("缩放锚点漂移: (%v,%v) -> (%v,%v)", beforeX, beforeY, afterX, afterY)
	}

	p.zoomAt(x, y, 100)
	if p.viewZoom != maxViewZoom {
		t.Fatalf("缩放上限 = %v，期望 %d", p.viewZoom, maxViewZoom)
	}
	p.zoomAt(x, y, -5)
	if p.viewZoom != minViewZoom {
		t.Fatalf("缩放下限 = %v，期望 %d", p.viewZoom, minViewZoom)
	}
}

func TestPanClampAndDoubleClickReset(t *testing.T) {
	p := &Page{
		viewSrcW: defaultSourceW,
		viewSrcH: defaultSourceH,
		viewW:    defaultViewW,
		viewH:    defaultViewH,
		viewZoom: 16,
	}
	p.panBy(-1000, 0)
	if want := p.viewW - float32(defaultSourceW)*p.viewZoom; p.viewPanX != want {
		t.Fatalf("左移边界 = %v，期望 %v", p.viewPanX, want)
	}
	p.panBy(-1000, 0)
	if want := p.viewW - float32(defaultSourceW)*p.viewZoom; p.viewPanX != want {
		t.Fatalf("重复拖动越界 = %v，期望 %v", p.viewPanX, want)
	}
	p.panBy(1000, 1000)
	if p.viewPanX != 0 || p.viewPanY != 0 {
		t.Fatalf("右/下移动边界 = (%v,%v)，期望 (0,0)", p.viewPanX, p.viewPanY)
	}

	p.viewZoom = 3
	p.viewPanX = -40
	if !p.zoomInput(ui.InputEvent{Kind: ui.InputPointerDown, Clicks: 2}) {
		t.Fatal("双击应被处理")
	}
	if p.viewZoom != defaultViewZoom || p.viewPanX != 0 {
		t.Fatalf("双击复位后 = zoom %v pan %v", p.viewZoom, p.viewPanX)
	}
}

func TestZoomInputWheelAndDrag(t *testing.T) {
	p := &Page{
		viewSrcW: defaultSourceW,
		viewSrcH: defaultSourceH,
		viewW:    64,
		viewH:    48,
		viewZoom: 8,
	}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Size(64, 48).HandleInput(func(ev ui.InputEvent) bool {
			return p.zoomInput(ev)
		})
	}, 64, 48)
	tt.Frame()

	tt.Wheel(32, 24, 0, -40)
	if p.viewZoom != 9 {
		t.Fatalf("滚轮放大后 = %v，期望 9", p.viewZoom)
	}
	tt.Wheel(32, 24, 0, 40)
	if p.viewZoom != 8 {
		t.Fatalf("滚轮缩小后 = %v，期望 8", p.viewZoom)
	}

	p.viewZoom = 16
	p.viewPanX, p.viewPanY = 0, 0
	tt.Frame()
	tt.Press(50, 40)
	tt.Move(10, 10)
	tt.Release(10, 10)
	if p.viewPanX != -40 || p.viewPanY != -30 {
		t.Fatalf("拖动后平移 = (%v,%v)，期望 (-40,-30)", p.viewPanX, p.viewPanY)
	}
	if p.viewDrag {
		t.Fatal("释放后仍处于拖动状态")
	}
}

func TestDrawZoomNearestNeighbor(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.SetRGBA(0, 0, color.RGBA{R: 255, A: 255})
	img.SetRGBA(1, 0, color.RGBA{G: 255, A: 255})
	img.SetRGBA(0, 1, color.RGBA{B: 255, A: 255})
	img.SetRGBA(1, 1, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	bmp := ui.NewBitmap(img).Pixelated()

	p := &Page{viewZoom: 8}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Size(64, 64).Draw(func(pr *ui.Painter, r ui.Rect) {
			p.drawZoom(pr, r, bmp)
		})
	}, 64, 64)
	out := tt.Image()

	cases := []struct {
		x, y int
		want color.RGBA
	}{
		{25, 25, color.RGBA{R: 255, A: 255}},
		{35, 25, color.RGBA{G: 255, A: 255}},
		{25, 35, color.RGBA{B: 255, A: 255}},
		{35, 35, color.RGBA{R: 255, G: 255, B: 255, A: 255}},
	}
	for _, tc := range cases {
		got := out.RGBAAt(tc.x, tc.y)
		if got != tc.want {
			t.Fatalf("像素 (%d,%d) = %v，期望 %v", tc.x, tc.y, got, tc.want)
		}
	}
}

func diff(a, b float32) float32 {
	if a > b {
		return a - b
	}
	return b - a
}
