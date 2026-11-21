package uvc

import (
	"errors"
	"image"
	"image/color"
	"image/color/palette"
	"image/gif"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testFrame(c color.RGBA, w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func useFakeClock(r *recordBase) func(time.Duration) {
	now := time.Unix(1_700_000_000, 0)
	r.now = func() time.Time { return now }
	r.start = now
	r.last = time.Time{}
	return func(d time.Duration) { now = now.Add(d) }
}

func TestGIFRecorderWritesAnimation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clip.gif")
	cfg := RecordConfig{FPS: 10, MaxDuration: time.Minute, MaxFrames: 10}
	r, err := NewGIFRecorder(path, cfg)
	if err != nil {
		t.Fatal(err)
	}
	advance := useFakeClock(&r.recordBase)
	fill := palette.Plan9[10].(color.RGBA)
	frame := testFrame(fill, 8, 6)

	for i := 0; i < 3; i++ {
		if err := r.Write(frame); err != nil {
			t.Fatalf("第 %d 帧写入失败：%v", i, err)
		}
		advance(100 * time.Millisecond)
	}
	if r.Frames() != 3 {
		t.Fatalf("帧数为 %d，期望 3", r.Frames())
	}
	elapsed := r.Elapsed()
	if elapsed != 300*time.Millisecond {
		t.Fatalf("已录时长为 %v，期望 300ms", elapsed)
	}
	if err := r.Stop(); err != nil {
		t.Fatalf("停止失败：%v", err)
	}

	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	anim, err := gif.DecodeAll(file)
	if err != nil {
		t.Fatalf("解码 GIF 失败：%v", err)
	}
	if len(anim.Image) != 3 {
		t.Fatalf("GIF 帧数为 %d，期望 3", len(anim.Image))
	}
	if b := anim.Image[0].Bounds(); b.Dx() != DefaultRecordWidth || b.Dy() != DefaultRecordHeight {
		t.Fatalf("GIF 尺寸为 %d×%d，期望 %d×%d", b.Dx(), b.Dy(), DefaultRecordWidth, DefaultRecordHeight)
	}
	if anim.Delay[0] != 10 {
		t.Fatalf("GIF 帧延迟为 %d，期望 10", anim.Delay[0])
	}
	if got := anim.Image[0].At(DefaultRecordWidth-1, DefaultRecordHeight-1); got != fill {
		t.Fatalf("GIF 像素为 %v，期望 %v", got, fill)
	}
}

func TestGIFRecorderFrameAndDurationLimits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clip.gif")
	frame := testFrame(color.RGBA{R: 1, G: 2, B: 3, A: 255}, 4, 3)

	t.Run("帧数上限", func(t *testing.T) {
		cfg := RecordConfig{FPS: 10, MaxDuration: time.Minute, MaxFrames: 2}
		r, err := NewGIFRecorder(path, cfg)
		if err != nil {
			t.Fatal(err)
		}
		advance := useFakeClock(&r.recordBase)
		if err := r.Write(frame); err != nil {
			t.Fatal(err)
		}
		advance(100 * time.Millisecond)
		if err := r.Write(frame); err != nil {
			t.Fatal(err)
		}
		if !r.LimitReached() {
			t.Fatal("达到帧数上限后 LimitReached 仍为 false")
		}
		advance(100 * time.Millisecond)
		if err := r.Write(frame); !errors.Is(err, ErrRecordLimit) {
			t.Fatalf("超限写入返回 %v，期望 ErrRecordLimit", err)
		}
		if err := r.Stop(); err != nil {
			t.Fatalf("停止失败：%v", err)
		}
	})

	t.Run("时长上限", func(t *testing.T) {
		cfg := RecordConfig{FPS: 10, MaxDuration: 150 * time.Millisecond, MaxFrames: 100}
		r, err := NewGIFRecorder(path, cfg)
		if err != nil {
			t.Fatal(err)
		}
		advance := useFakeClock(&r.recordBase)
		if err := r.Write(frame); err != nil {
			t.Fatal(err)
		}
		advance(100 * time.Millisecond)
		if err := r.Write(frame); err != nil {
			t.Fatal(err)
		}
		advance(100 * time.Millisecond)
		if err := r.Write(frame); !errors.Is(err, ErrRecordLimit) {
			t.Fatalf("超时写入返回 %v，期望 ErrRecordLimit", err)
		}
		if !r.LimitReached() {
			t.Fatal("达到时长上限后 LimitReached 仍为 false")
		}
		if err := r.Stop(); err != nil {
			t.Fatalf("停止失败：%v", err)
		}
	})
}

func TestGIFRecorderThrottlesFrames(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clip.gif")
	r, err := NewGIFRecorder(path, RecordConfig{FPS: 10, MaxDuration: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	advance := useFakeClock(&r.recordBase)
	frame := testFrame(color.RGBA{A: 255}, 4, 3)
	if err := r.Write(frame); err != nil {
		t.Fatal(err)
	}
	advance(20 * time.Millisecond)
	if err := r.Write(frame); err != nil {
		t.Fatal(err)
	}
	if r.Frames() != 1 {
		t.Fatalf("节流后帧数为 %d，期望 1", r.Frames())
	}
	if err := r.Stop(); err != nil {
		t.Fatalf("停止失败：%v", err)
	}
}

func TestGIFRecorderNoFrames(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.gif")
	r, err := NewGIFRecorder(path, RecordConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Stop(); !errors.Is(err, ErrNoFrames) {
		t.Fatalf("空录制返回 %v，期望 ErrNoFrames", err)
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Fatalf("空录制不应生成文件，stat 错误为 %v", statErr)
	}
}

func TestFFmpegRecorder(t *testing.T) {
	if !FFmpegAvailable() {
		t.Skip("ffmpeg 不可用")
	}
	path := filepath.Join(t.TempDir(), "clip.mp4")
	r, err := NewFFmpegRecorder(path, RecordConfig{FPS: 10, MaxDuration: time.Minute, MaxFrames: 20})
	if err != nil {
		t.Fatalf("打开 ffmpeg 录制器失败：%v", err)
	}
	advance := useFakeClock(&r.recordBase)
	frame := testFrame(color.RGBA{R: 30, G: 60, B: 90, A: 255}, 8, 6)
	for i := 0; i < 5; i++ {
		if err := r.Write(frame); err != nil {
			t.Fatalf("第 %d 帧写入失败：%v", i, err)
		}
		advance(100 * time.Millisecond)
	}
	if r.Frames() != 5 {
		t.Fatalf("帧数为 %d，期望 5", r.Frames())
	}
	if err := r.Stop(); err != nil {
		t.Fatalf("停止 ffmpeg 录制失败：%v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() == 0 {
		t.Fatal("MP4 文件为空")
	}
}

func TestOpenRecorderFallback(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "clip.mp4")

	t.Setenv("PATH", filepath.Join(dir, "empty-path"))
	r, err := OpenRecorder(target, RecordConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if r.Format() != "GIF" {
		t.Fatalf("无 ffmpeg 时格式为 %q，期望 GIF", r.Format())
	}
	if want := filepath.Join(dir, "clip.gif"); r.Path() != want {
		t.Fatalf("回退路径为 %q，期望 %q", r.Path(), want)
	}
	if err := r.Stop(); !errors.Is(err, ErrNoFrames) {
		t.Fatalf("空录制返回 %v，期望 ErrNoFrames", err)
	}

	gifTarget := filepath.Join(dir, "clip.GIF")
	r, err = OpenRecorder(gifTarget, RecordConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if r.Format() != "GIF" || r.Path() != gifTarget {
		t.Fatalf("GIF 目标得到 %s %q", r.Format(), r.Path())
	}
	if err := r.Stop(); !errors.Is(err, ErrNoFrames) {
		t.Fatalf("空录制返回 %v，期望 ErrNoFrames", err)
	}
}

func TestOpenRecorderMP4(t *testing.T) {
	if !FFmpegAvailable() {
		t.Skip("ffmpeg 不可用")
	}
	path := filepath.Join(t.TempDir(), "clip.mp4")
	r, err := OpenRecorder(path, RecordConfig{})
	if err != nil {
		t.Fatalf("打开 MP4 录制器失败：%v", err)
	}
	if r.Format() != "MP4" || r.Path() != path {
		t.Fatalf("MP4 目标得到 %s %q", r.Format(), r.Path())
	}
	if err := r.Stop(); !errors.Is(err, ErrNoFrames) {
		t.Fatalf("空录制返回 %v，期望 ErrNoFrames", err)
	}
}
