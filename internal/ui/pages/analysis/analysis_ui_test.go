package analysis

import (
	"image"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"c-thermal-studio/internal/app"
	"c-thermal-studio/internal/protocol"
	"c-thermal-studio/internal/thermal"
)

func testFrame(seq uint32, at time.Time) *protocol.ThermalFrame {
	frame := &protocol.ThermalFrame{
		Seq:    seq,
		TaRaw:  22.5,
		TaUsed: 23.25,
		Min:    18,
		Max:    34,
		Center: 26,
		At:     at,
	}
	for y := 0; y < protocol.ThermalRows; y++ {
		for x := 0; x < protocol.ThermalCols; x++ {
			frame.Temps[y*protocol.ThermalCols+x] = 18 + float32(x)*0.4 + float32(y)*0.2
		}
	}
	frame.Temps[0] = float32(math.NaN())
	frame.Max = 34.4
	frame.Center = frame.Temps[(protocol.ThermalRows/2)*protocol.ThermalCols+protocol.ThermalCols/2]
	return frame
}

func TestViewEmptyState(t *testing.T) {
	p := New(app.New())
	tt := ui.NewTester(p.View, 1280, 920)
	tt.Frame()
	for _, want := range []string{
		"测温分析",
		"实时温度矩阵",
		"设备未连接",
		"设备未连接，连接后可查看实时温度矩阵",
		"导出当前帧 CSV",
		"导出曲线 CSV",
		"保存分析报告",
		"温度直方图",
		"温度曲线",
	} {
		if !tt.HasText(want) {
			t.Fatalf("缺少文本 %q，当前文本：%q", want, tt.Texts())
		}
	}
}

func TestViewWithFrameAndSelections(t *testing.T) {
	p := New(app.New())
	p.applyFrame(testFrame(7, time.Now()))
	p.rectActive = true
	p.rectStart = gridPoint{X: 2, Y: 3}
	p.rectEnd = gridPoint{X: 20, Y: 18}
	p.lineActive = true
	p.lineStart = gridPoint{X: 0, Y: 0}
	p.lineEnd = gridPoint{X: 31, Y: 23}
	p.refreshSelections()

	tt := ui.NewTester(p.View, 1280, 920)
	tt.Frame()
	for _, want := range []string{
		"最高温度", "最低温度", "中心温度", "平均温度",
		"TaRaw", "TaUsed", "区域统计", "区域最高", "线段剖面", "剖面最高",
	} {
		if !tt.HasText(want) {
			t.Fatalf("含帧视图缺少文本 %q，当前文本：%q", want, tt.Texts())
		}
	}
}

func TestLiveSwitchVisualState(t *testing.T) {
	p := New(app.New())
	tt := ui.NewTester(p.View, 1280, 920)
	tt.Frame()
	info, ok := tt.AccessByRole(ui.RoleSwitch, "实时分析")
	if !ok {
		t.Fatalf("未找到实时分析开关，可访问项：%v", accessNames(tt))
	}
	centerY := int(info.Bounds.Y + info.Bounds.H/2)
	offX := int(info.Bounds.X + 15)
	onX := int(info.Bounds.X + info.Bounds.W - 15)

	if brightness(tt.Image(), onX, centerY) <= brightness(tt.Image(), offX, centerY)+30 {
		t.Fatalf("开启时旋钮不在右侧：off=(%d,%d) on=(%d,%d)", offX, centerY, onX, centerY)
	}

	p.live = false
	tt.Frame()
	if brightness(tt.Image(), offX, centerY) <= brightness(tt.Image(), onX, centerY)+30 {
		t.Fatalf("关闭时旋钮不在左侧：off=(%d,%d) on=(%d,%d)", offX, centerY, onX, centerY)
	}
}

func TestToolbarKeysRecorded(t *testing.T) {
	p := New(app.New())
	p.spanMode = 1
	p.isotherm = true
	tt := ui.NewTester(p.View, 1280, 920)
	tt.Frame()

	required := []string{
		keyLive, keyInterval, keyPalette, keySpanMode, keySpanMin, keySpanMax,
		keyIsotherm, keyIsothermValue, keyMode, keyExportFrame, keyExportSeries,
		keyExportReport, keyViewport,
	}
	for _, key := range required {
		found := false
		for _, got := range p.keys {
			if got == key {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("工具栏未使用 key %q，记录：%v", key, p.keys)
		}
	}
}

func TestOfflineDisablesExportAndLive(t *testing.T) {
	p := New(app.New())
	p.applyFrame(testFrame(1, time.Now()))
	tt := ui.NewTester(p.View, 1280, 920)
	tt.Frame()

	for _, name := range []string{"导出当前帧 CSV", "导出曲线 CSV", "保存分析报告"} {
		info, ok := tt.AccessByRole(ui.RoleButton, name)
		if !ok {
			t.Fatalf("未找到按钮 %q，可访问项：%v", name, accessNames(tt))
		}
		if !info.Disabled {
			t.Fatalf("设备离线时按钮 %q 应禁用", name)
		}
	}
	live, ok := tt.AccessByRole(ui.RoleSwitch, "实时分析")
	if !ok {
		t.Fatalf("未找到实时分析开关，可访问项：%v", accessNames(tt))
	}
	if !live.Disabled {
		t.Fatal("设备离线时实时分析开关应禁用")
	}
}

func TestCoordinateMapping(t *testing.T) {
	if r := containRect(800, 600, 640, 480); r.X != 0 || r.Y != 0 || r.W != 800 || r.H != 600 {
		t.Fatalf("16:9 视口映射为 %+v，期望铺满", r)
	}
	if r := containRect(400, 400, 640, 480); r.X != 0 || r.Y != 50 || r.W != 400 || r.H != 300 {
		t.Fatalf("Contain 留白计算为 %+v，期望 (0,50,400,300)", r)
	}

	if pt, ok := pointToGrid(200, 200, 400, 400); !ok || pt != (gridPoint{X: 16, Y: 12}) {
		t.Fatalf("视口中心映射为 %+v/%v，期望 (16,12)", pt, ok)
	}
	if _, ok := pointToGrid(200, 20, 400, 400); ok {
		t.Fatal("上方留白不应映射到温度网格")
	}
	if pt := clampPointToGrid(-100, -100, 400, 400); pt != (gridPoint{X: 0, Y: 0}) {
		t.Fatalf("左上越界钳制为 %+v", pt)
	}
	if pt := clampPointToGrid(1000, 1000, 400, 400); pt != (gridPoint{X: 31, Y: 23}) {
		t.Fatalf("右下越界钳制为 %+v", pt)
	}
}

func TestRegionAndLineClamp(t *testing.T) {
	r := regionFromPoints(gridPoint{X: 30, Y: 20}, gridPoint{X: 40, Y: -5})
	if r != (thermal.Region{X0: 30, Y0: 0, X1: 31, Y1: 20}) {
		t.Fatalf("矩形钳制为 %+v", r)
	}
	if pt := clampGridPoint(gridPoint{X: -3, Y: 99}); pt != (gridPoint{X: 0, Y: 23}) {
		t.Fatalf("网格点钳制为 %+v", pt)
	}
}

func TestSpanPaletteAndRenderCache(t *testing.T) {
	p := New(app.New())
	frame := testFrame(3, time.Now())
	p.applyFrame(frame)

	want := thermal.AutoSpan(frame)
	got := p.currentSpan()
	if got.Min != want.Min || got.Max != want.Max {
		t.Fatalf("自动色阶 = %+v，期望 %+v", got, want)
	}

	p.spanMode = 1
	p.manualMin, p.manualMax = 10, 50
	if got := p.currentSpan(); got.Min != 10 || got.Max != 50 {
		t.Fatalf("手动色阶 = %+v", got)
	}
	p.manualMin, p.manualMax = 50, 10
	if got := p.currentSpan(); got.Min != 10 || got.Max != 50 {
		t.Fatalf("手动色阶未排序 = %+v", got)
	}

	p.ensureRender()
	first := p.renderCount
	if first != 1 {
		t.Fatalf("首次渲染计数 = %d", first)
	}
	p.ensureRender()
	if p.renderCount != first {
		t.Fatalf("相同参数重复渲染，计数 %d -> %d", first, p.renderCount)
	}
	p.palette = int(thermal.PaletteWhiteHot)
	p.ensureRender()
	if p.renderCount != first+1 {
		t.Fatalf("切换调色板未触发渲染，计数 %d", p.renderCount)
	}
	p.isotherm = true
	p.ensureRender()
	if p.renderCount != first+2 {
		t.Fatalf("切换等温线未触发渲染，计数 %d", p.renderCount)
	}
	p.palette = int(thermal.PaletteBlackHot)
	p.spanMode = 0
	p.ensureRender()
	if p.renderCount != first+3 {
		t.Fatalf("切换回自动色阶未触发渲染，计数 %d", p.renderCount)
	}
}

func TestManualSpanInheritsAuto(t *testing.T) {
	p := New(app.New())
	frame := testFrame(2, time.Now())
	p.applyFrame(frame)
	p.spanMode = 1
	p.syncSpanMode()
	auto := thermal.AutoSpan(frame)
	if p.manualMin != float64(auto.Min) || p.manualMax != float64(auto.Max) {
		t.Fatalf("手动色阶未继承自动范围：%.2f~%.2f，期望 %.2f~%.2f",
			p.manualMin, p.manualMax, auto.Min, auto.Max)
	}
	p.spanMode = 0
	p.syncSpanMode()
	p.spanMode = 1
	p.syncSpanMode()
	if p.manualMin != float64(auto.Min) || p.manualMax != float64(auto.Max) {
		t.Fatalf("再次切换手动色阶未重新继承：%.2f~%.2f", p.manualMin, p.manualMax)
	}
}

func TestRegionAndLineSelection(t *testing.T) {
	p := New(app.New())
	p.applyFrame(testFrame(5, time.Now()))

	p.rectActive = true
	p.rectStart = gridPoint{X: 0, Y: 0}
	p.rectEnd = gridPoint{X: 31, Y: 23}
	p.refreshSelections()
	if p.rectStats.Valid != 767 || p.rectStats.Total != 768 {
		t.Fatalf("区域统计有效像素 = %d/%d", p.rectStats.Valid, p.rectStats.Total)
	}
	if !(p.rectStats.Max > p.rectStats.Min) {
		t.Fatalf("区域最高/最低异常：%+v", p.rectStats)
	}

	p.lineActive = true
	p.lineStart = gridPoint{X: 0, Y: 0}
	p.lineEnd = gridPoint{X: 31, Y: 23}
	p.refreshSelections()
	if len(p.profile) != 32 {
		t.Fatalf("线段采样点 = %d，期望 32", len(p.profile))
	}
	stats, ok := profileStats(p.profile)
	if !ok || stats.Valid != len(p.profile)-1 || stats.Total != len(p.profile) {
		t.Fatalf("线段统计异常：%+v ok=%v", stats, ok)
	}
}

func TestSeriesSamplesAndWindow(t *testing.T) {
	p := New(app.New())
	base := time.Now().Add(-4 * time.Second)
	p.applyFrame(testFrame(0, base.Add(-2*time.Minute)))
	for i := uint32(1); i <= 3; i++ {
		p.applyFrame(testFrame(i, base.Add(time.Duration(i)*time.Second)))
	}
	if p.series.Len() != 4 {
		t.Fatalf("序列样本 = %d，期望 4", p.series.Len())
	}
	if samples := p.chartSamples(); len(samples) != 3 {
		t.Fatalf("过期样本未被窗口裁掉，窗口内 %d 条，期望 3", len(samples))
	}
}

func TestBuildReportHTML(t *testing.T) {
	frame := testFrame(9, time.Date(2026, 11, 21, 12, 0, 0, 0, time.Local))
	p := New(app.New())
	p.applyFrame(frame)
	region := thermal.Region{X0: 1, Y0: 2, X1: 10, Y1: 12}
	start, end := gridPoint{X: 0, Y: 0}, gridPoint{X: 5, Y: 5}
	data := reportData{
		Generated:   time.Date(2026, 11, 21, 12, 0, 1, 0, time.Local),
		DeviceState: "App 在线",
		Frame:       frame,
		Span:        thermal.Span{Min: 18, Max: 34},
		Render: thermal.RenderOptions{
			Palette: thermal.PaletteIron,
			Span:    thermal.Span{Min: 18, Max: 34},
			Width:   renderWidth, Height: renderHeight,
		},
		Full:        p.full,
		Region:      &region,
		RegionStats: p.rectStats,
		LineStart:   &start,
		LineEnd:     &end,
		Profile:     []float32{20, 21, float32(math.NaN()), 24},
	}
	pngData, err := encodePNG(thermal.Render(frame, data.Render))
	if err != nil {
		t.Fatal(err)
	}
	content := string(buildReportHTML(data, pngData))
	for _, want := range []string{
		"<!doctype html>", "C-thermal 热成像分析报告", "data:image/png;base64,",
		"全帧统计", "区域统计", "线段剖面", "TaRaw", "App 在线",
	} {
		if !strings.Contains(content, want) {
			t.Fatalf("报告缺少 %q", want)
		}
	}
}

func TestWriteReportFile(t *testing.T) {
	frame := testFrame(1, time.Now())
	data := reportData{
		Generated:   time.Now(),
		DeviceState: "App 在线",
		Frame:       frame,
		Span:        thermal.Span{Min: 18, Max: 34},
		Render: thermal.RenderOptions{
			Palette: thermal.PaletteIron,
			Span:    thermal.Span{Min: 18, Max: 34},
			Width:   renderWidth, Height: renderHeight,
		},
		Full: thermal.RegionStats(frame, thermal.Region{X0: 0, Y0: 0, X1: 31, Y1: 23}),
	}
	path := filepath.Join(t.TempDir(), "analysis.html")
	if err := writeReportFile(path, data); err != nil {
		t.Fatalf("写入报告失败：%v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) < 1024 || !strings.Contains(string(raw), "base64,") {
		t.Fatalf("报告内容异常，长度 %d", len(raw))
	}
}

func TestEnsureExtensionAndExportDisabled(t *testing.T) {
	cases := map[string]string{
		`C:\tmp\a.csv`:  `C:\tmp\a.csv`,
		`C:\tmp\a.CSV`:  `C:\tmp\a.CSV`,
		`C:\tmp\a`:      `C:\tmp\a.csv`,
		`C:\tmp\a.html`: `C:\tmp\a.csv`,
		"":              "",
	}
	for in, want := range cases {
		if got := ensureExtension(in, ".csv"); got != want {
			t.Fatalf("%q 扩展名归一化为 %q，期望 %q", in, got, want)
		}
	}

	checks := []struct {
		hasFrame, online, busy bool
		want                   bool
	}{
		{true, true, false, false},
		{false, true, false, true},
		{true, false, false, true},
		{true, true, true, true},
	}
	for _, tc := range checks {
		if got := exportDisabled(tc.hasFrame, tc.online, tc.busy); got != tc.want {
			t.Fatalf("exportDisabled(%v,%v,%v) = %v，期望 %v",
				tc.hasFrame, tc.online, tc.busy, got, tc.want)
		}
	}
}

func accessNames(tt *ui.Tester) []string {
	all := tt.AccessAll()
	names := make([]string, 0, len(all))
	for _, info := range all {
		if info.Name != "" {
			names = append(names, info.Name)
		}
	}
	return names
}

func brightness(img *image.RGBA, x, y int) int {
	if img == nil || x < 0 || y < 0 || x >= img.Bounds().Dx() || y >= img.Bounds().Dy() {
		return 0
	}
	c := img.RGBAAt(x, y)
	return int(c.R) + int(c.G) + int(c.B)
}
