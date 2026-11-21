//go:build windows

package app_test

import (
	"c-thermal-studio/internal/protocol"
	"c-thermal-studio/internal/transport"
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"c-thermal-studio/internal/app"
	"c-thermal-studio/internal/uf2"
)

func TestLiveDeviceManager(t *testing.T) {
	if os.Getenv("CTHERMAL_LIVE_TEST") == "" {
		t.Skip("设置 CTHERMAL_LIVE_TEST=1 后运行真机应用层测试")
	}
	if _, err := uf2.FindVolumeByLabel(uf2.DefaultVolumeLabel); err == nil {
		t.Skip("设备处于 Bootloader 模式，跳过 App 在线测试")
	}

	dev := app.NewDevice()
	dev.Start(func() {})
	t.Cleanup(dev.Stop)

	deadline := time.Now().Add(15 * time.Second)
	for dev.Status().State != app.StateOnline {
		if time.Now().After(deadline) {
			t.Fatalf("设备未在超时内上线，最后状态: %+v", dev.Status())
		}
		time.Sleep(100 * time.Millisecond)
	}

	st := dev.Status()
	if st.Version == "" || st.Version == "0.0" {
		t.Fatalf("固件版本异常: %q", st.Version)
	}
	if st.Width != 320 || st.Height != 240 {
		t.Fatalf("分辨率异常: %dx%d", st.Width, st.Height)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	img, err := dev.GrabScreen(ctx)
	if err != nil {
		t.Fatalf("GrabScreen 失败: %v", err)
	}
	if img.Bounds().Dx() != 320 || img.Bounds().Dy() != 240 {
		t.Fatalf("截屏尺寸异常: %v", img.Bounds())
	}

	before := dev.SettingsSnapshot().Seq
	dev.RefreshSettings()
	deadline = time.Now().Add(5 * time.Second)
	for {
		snap := dev.SettingsSnapshot()
		if snap.Seq != before && snap.Loaded {
			if snap.Settings.Emissivity < 0.1 || snap.Settings.Emissivity > 1.0 {
				t.Fatalf("发射率异常: %v", snap.Settings.Emissivity)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("参数未在超时内加载: %+v", snap)
		}
		time.Sleep(50 * time.Millisecond)
	}

	t.Logf("设备 %s，固件 %s，参数与截屏正常", st.State, st.Version)
}

func TestLivePrepareFlashAndUpgrade(t *testing.T) {
	path := os.Getenv("CTHERMAL_FLASH_TEST")
	if path == "" {
		t.Skip("设置 CTHERMAL_FLASH_TEST=固件.uf2 后运行真机 UF2 刷写测试")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("UF2 文件不可用: %v", err)
	}

	dev := app.NewDevice()
	dev.Start(func() {})
	t.Cleanup(dev.Stop)

	waitOnline(t, dev, "刷写前设备上线")
	t.Logf("刷写前设备在线，固件 %s", dev.Status().Version)

	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()

	if err := dev.PrepareFlash(ctx); err != nil {
		dev.Resume()
		t.Fatalf("PrepareFlash 失败: %v", err)
	}

	root, err := uf2.FindVolumeByLabel(uf2.DefaultVolumeLabel)
	if err != nil {
		dev.Resume()
		t.Fatalf("进入 Bootloader 后未找到 %s 卷: %v", uf2.DefaultVolumeLabel, err)
	}
	t.Logf("已进入 Bootloader，%s 卷挂载于 %s", uf2.DefaultVolumeLabel, root)

	info, err := uf2.FlashUF2File(ctx, path, uf2.FlashOptions{
		Log: func(line string) { t.Log(line) },
	})
	if err != nil {
		dev.Resume()
		t.Fatalf("UF2 刷写失败: %v", err)
	}
	t.Logf("UF2 刷写完成，等待 App 恢复，FlashUF2File 返回固件 %s", info.Version())

	dev.Resume()
	waitOnline(t, dev, "刷写后设备恢复上线")

	st := dev.Status()
	if !firmwareVersionAtLeast(st.Version, 1, 0) {
		t.Fatalf("刷写后固件版本异常: %q，期望 >= 1.0", st.Version)
	}
	if st.Width != 320 || st.Height != 240 {
		t.Fatalf("刷写后分辨率异常: %dx%d", st.Width, st.Height)
	}
	t.Logf("设备已恢复 App 模式，固件 %s，分辨率 %dx%d", st.Version, st.Width, st.Height)
}

func TestLiveHandleRelease(t *testing.T) {
	if os.Getenv("CTHERMAL_LIVE_TEST") == "" {
		t.Skip("设置 CTHERMAL_LIVE_TEST=1 后运行真机句柄释放测试")
	}
	dev := app.NewDevice()
	dev.Start(func() {})
	waitOnline(t, dev, "设备首次上线")

	dev.Stop()

	attach := false
	client := protocol.NewClient(transport.NewWinUSB(transport.Options{AttachSession: &attach}))
	if err := client.Open(); err != nil {
		t.Fatalf("停止管理后仍无法打开设备: %v", err)
	}
	if _, err := client.Ping(); err != nil {
		_ = client.Close()
		t.Fatalf("停止管理后 PING 失败: %v", err)
	}
	if err := client.Close(); err != nil {
		t.Fatalf("关闭测试客户端失败: %v", err)
	}

	dev.Resume()
	t.Cleanup(dev.Stop)
	waitOnline(t, dev, "恢复管理后重新上线")
}

func firmwareVersionAtLeast(version string, major, minor int) bool {
	var gotMajor, gotMinor int
	if _, err := fmt.Sscanf(version, "%d.%d", &gotMajor, &gotMinor); err != nil {
		return false
	}
	if gotMajor != major {
		return gotMajor > major
	}
	return gotMinor >= minor
}

func waitOnline(t *testing.T, dev *app.Device, what string) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for dev.Status().State != app.StateOnline {
		if time.Now().After(deadline) {
			t.Fatalf("%s 超时，最后状态: %+v", what, dev.Status())
		}
		time.Sleep(100 * time.Millisecond)
	}
}
