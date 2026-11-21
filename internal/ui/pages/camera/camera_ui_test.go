package camera

import (
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"c-thermal-studio/internal/app"
	"c-thermal-studio/internal/uvc"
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
	if !tt.HasText("保存帧") || !tt.HasText("复制帧") || !tt.HasText("开始录制") {
		t.Fatalf("帧存档或录制按钮缺失，文本：%q", tt.Texts())
	}
	tt.SetSize(640, 480)
	tt.Frame()
	if !tt.HasText("最近邻") || !tt.HasText("双线性") || !tt.HasText("双三次") {
		t.Fatalf("插值分段控件缺失，文本：%q", tt.Texts())
	}
}

func TestScaleModeAt(t *testing.T) {
	if got := scaleModeAt(-1); got != uvc.Nearest {
		t.Fatalf("越界索引得到 %v", got)
	}
	if got := scaleModeAt(0); got != uvc.Nearest {
		t.Fatalf("索引 0 得到 %v", got)
	}
	if got := scaleModeAt(1); got != uvc.Bilinear {
		t.Fatalf("索引 1 得到 %v", got)
	}
	if got := scaleModeAt(2); got != uvc.Bicubic {
		t.Fatalf("索引 2 得到 %v", got)
	}
	if got := scaleModeAt(9); got != uvc.Nearest {
		t.Fatalf("越界索引得到 %v", got)
	}
}

func TestSaveFrameFile(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 8, 6))
	for y := 0; y < 6; y++ {
		for x := 0; x < 8; x++ {
			src.SetRGBA(x, y, color.RGBA{R: uint8(x * 30), G: uint8(y * 40), B: 120, A: 255})
		}
	}
	dir := t.TempDir()
	for _, name := range []string{"frame.png", "frame.jpg"} {
		path := filepath.Join(dir, name)
		if err := saveFrameFile(path, src, uvc.Bicubic); err != nil {
			t.Fatalf("%s 保存失败：%v", name, err)
		}
		file, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		var img image.Image
		if filepath.Ext(path) == ".png" {
			img, err = png.Decode(file)
		} else {
			img, err = jpeg.Decode(file)
		}
		file.Close()
		if err != nil {
			t.Fatalf("%s 解码失败：%v", name, err)
		}
		if b := img.Bounds(); b.Dx() != previewWidth || b.Dy() != previewHeight {
			t.Fatalf("%s 尺寸为 %d×%d，期望 %d×%d", name, b.Dx(), b.Dy(), previewWidth, previewHeight)
		}
	}
}

type fakeRecorder struct {
	stopped bool
	frames  int
	elapsed time.Duration
}

func (f *fakeRecorder) Write(image.Image) error { return nil }
func (f *fakeRecorder) Stop() error             { f.stopped = true; return nil }
func (f *fakeRecorder) Path() string            { return "clip.gif" }
func (f *fakeRecorder) Format() string          { return "GIF" }
func (f *fakeRecorder) Frames() int             { return f.frames }
func (f *fakeRecorder) Elapsed() time.Duration  { return f.elapsed }
func (f *fakeRecorder) LimitReached() bool      { return false }

func TestShutdownStopsRecording(t *testing.T) {
	p := New(app.New())
	p.live, p.liveApplied = false, false
	rec := &fakeRecorder{frames: 3, elapsed: 2 * time.Second}
	p.rec = rec
	p.shutdown()
	if !rec.stopped {
		t.Fatal("页面关闭时未结束录制")
	}
	if p.rec != nil {
		t.Fatal("页面关闭后仍保留录制器")
	}
}

func TestFinishRecordMessage(t *testing.T) {
	p := New(app.New())
	rec := &fakeRecorder{frames: 12, elapsed: 3 * time.Second}
	p.finishRecordMessage(rec, nil, true)
	if p.recErr != "" {
		t.Fatalf("成功收尾却记录错误：%s", p.recErr)
	}
	if p.recNote == "" || !strings.Contains(p.recNote, "clip.gif") ||
		!strings.Contains(p.recNote, "12 帧") {
		t.Fatalf("录制完成提示缺失：%q", p.recNote)
	}
}

func TestEnsureFramePath(t *testing.T) {
	cases := map[string]string{
		`C:\tmp\a.png`:  `C:\tmp\a.png`,
		`C:\tmp\a.JPG`:  `C:\tmp\a.JPG`,
		`C:\tmp\a.jpeg`: `C:\tmp\a.jpeg`,
		`C:\tmp\a`:      `C:\tmp\a.png`,
		`C:\tmp\a.bmp`:  `C:\tmp\a.png`,
	}
	for in, want := range cases {
		if got := ensureFramePath(in); got != want {
			t.Fatalf("%q 归一化为 %q，期望 %q", in, got, want)
		}
	}
}

func TestFormatElapsed(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{-time.Second, "00:00"},
		{0, "00:00"},
		{9 * time.Second, "00:09"},
		{65 * time.Second, "01:05"},
	}
	for _, tc := range cases {
		if got := formatElapsed(tc.d); got != tc.want {
			t.Fatalf("%v 格式化为 %q，期望 %q", tc.d, got, tc.want)
		}
	}
}
