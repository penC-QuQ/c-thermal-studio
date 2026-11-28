//go:build windows

package protocol_test

import (
	"context"
	"os"
	"testing"
	"time"

	"c-thermal-studio/internal/protocol"
	"c-thermal-studio/internal/transport"
)

var _ protocol.Transport = (*transport.WinUSBTransport)(nil)

func TestLiveSDK(t *testing.T) {
	if os.Getenv("CTHERMAL_LIVE_TEST") == "" {
		t.Skip("设置 CTHERMAL_LIVE_TEST=1 后运行真机 SDK 测试")
	}

	client := protocol.NewClient(transport.NewWinUSB(transport.Options{}))
	if err := client.Open(); err != nil {
		t.Fatalf("Open 失败: %v", err)
	}
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Errorf("Close 失败: %v", err)
		}
	})

	info, err := client.Ping()
	if err != nil {
		t.Fatalf("Ping 失败: %v", err)
	}
	if info.Width != 320 || info.Height != 240 {
		t.Fatalf("分辨率异常: %dx%d", info.Width, info.Height)
	}
	if info.Version() == "0.0" {
		t.Fatalf("固件版本异常: %s", info.Version())
	}
	t.Logf("Ping: %dx%d, 像素格式=%d, 版本=%s", info.Width, info.Height, info.PixelFormat, info.Version())

	settings, err := client.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings 失败: %v", err)
	}
	if settings.Emissivity < 0.1 || settings.Emissivity > 1.0 {
		t.Fatalf("发射率超出范围: %v", settings.Emissivity)
	}
	if settings.Backlight > 1000 {
		t.Fatalf("背光超出范围: %d", settings.Backlight)
	}
	if settings.HasScaleAlgorithm && settings.ScaleAlgorithm > protocol.ScaleBilinearFast {
		t.Fatalf("插值方式超出范围: %d", settings.ScaleAlgorithm)
	}
	t.Logf("Settings: 伪彩=%s, FPS=%.1f Hz, 发射率=%.3f, 背光=%d, 语言=%s, 插值=%s（支持=%v）",
		settings.Style.String(), settings.FPS.Hz(), settings.Emissivity, settings.Backlight,
		settings.Language.String(), settings.ScaleAlgorithm.String(), settings.HasScaleAlgorithm)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	img, err := client.GetScreenImage(ctx)
	if err != nil {
		t.Fatalf("GetScreenImage 失败: %v", err)
	}
	bounds := img.Bounds()
	if bounds.Dx() != 320 || bounds.Dy() != 240 {
		t.Fatalf("屏幕图像尺寸异常: %dx%d", bounds.Dx(), bounds.Dy())
	}
	nonZero := false
	for i := 0; i < len(img.Pix); i += 4 {
		if img.Pix[i] != 0 || img.Pix[i+1] != 0 || img.Pix[i+2] != 0 {
			nonZero = true
			break
		}
	}
	if !nonZero {
		t.Fatal("屏幕图像全为 0")
	}
	t.Logf("Screen: %dx%d, 首像素 RGBA=(%d,%d,%d,%d)",
		bounds.Dx(), bounds.Dy(), img.Pix[0], img.Pix[1], img.Pix[2], img.Pix[3])

	if err := client.Close(); err != nil {
		t.Fatalf("Close 失败: %v", err)
	}
}
