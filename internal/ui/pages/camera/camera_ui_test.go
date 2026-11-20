package camera

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"c-thermal-studio/internal/app"
)

func TestViewBuilds(t *testing.T) {
	a := app.New()
	p := New(a)
	p.live = false
	p.liveApplied = false
	tt := ui.NewTester(p.View, 1000, 800)
	if !tt.HasText("实时热成像预览") {
		t.Fatalf("预览卡片缺失，文本：%q", tt.Texts())
	}
	if !tt.HasText("USB 复合设备通道") {
		t.Fatalf("通道卡片缺失，文本：%q", tt.Texts())
	}
	if !tt.HasText("立即抓帧") {
		t.Fatalf("抓帧按钮缺失")
	}
	tt.SetSize(640, 480)
	tt.Frame()
	if !tt.HasText("像素风") {
		t.Fatalf("像素风开关缺失")
	}
}
