//go:build windows

package uvc_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"c-thermal-studio/internal/uvc"
)

func TestLiveEnumerateAndFrame(t *testing.T) {
	if os.Getenv("CTHERMAL_UVC_TEST") != "1" {
		t.Skip("设置 CTHERMAL_UVC_TEST=1 后运行 UVC 真机测试")
	}

	devices, err := uvc.Enumerate()
	if err != nil {
		t.Fatalf("Enumerate 失败：%v", err)
	}
	for _, d := range devices {
		t.Logf("枚举到视频设备：%q %s", d.Name, d.Path)
	}
	if len(devices) == 0 {
		t.Fatal("未枚举到任何视频采集设备")
	}
	found := false
	for _, d := range devices {
		if strings.Contains(strings.ToLower(d.Name), "c-thermal") {
			found = true
		}
	}
	if !found {
		t.Fatalf("枚举结果中没有 FriendlyName 含 C-thermal 的设备")
	}

	cam, err := uvc.OpenDefault()
	if err != nil {
		t.Fatalf("OpenDefault 失败：%v", err)
	}
	defer func() {
		if err := cam.Close(); err != nil {
			t.Logf("Close 警告：%v", err)
		}
	}()

	width, height := cam.Size()
	if width != 32 || height != 24 {
		t.Fatalf("摄像头尺寸为 %d×%d，期望 32×24", width, height)
	}

	for frame := 1; frame <= 3; frame++ {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		start := time.Now()
		img, err := cam.Frame(ctx)
		elapsed := time.Since(start)
		cancel()
		if err != nil {
			t.Fatalf("第 %d 帧读取失败：%v", frame, err)
		}
		bounds := img.Bounds()
		if bounds.Dx() != 32 || bounds.Dy() != 24 {
			t.Fatalf("第 %d 帧 RGBA 尺寸为 %d×%d，期望 32×24", frame, bounds.Dx(), bounds.Dy())
		}
		nonZero := 0
		for i := 0; i+3 < len(img.Pix); i += 4 {
			if img.Pix[i] != 0 || img.Pix[i+1] != 0 || img.Pix[i+2] != 0 {
				nonZero++
			}
		}
		t.Logf("第 %d 帧：耗时=%s 非零像素=%d/%d", frame, elapsed, nonZero, bounds.Dx()*bounds.Dy())
		if frame == 1 {
			t.Logf("设备名=%q 实际格式=%s 尺寸=%d×%d", cam.Name(), cam.Format(), bounds.Dx(), bounds.Dy())
			if nonZero == 0 {
				t.Fatal("RGBA 像素全为 0")
			}
		}
	}
}
