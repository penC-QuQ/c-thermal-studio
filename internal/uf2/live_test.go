//go:build windows

package uf2_test

import (
	"context"
	"os"
	"testing"
	"time"

	"c-thermal-studio/internal/uf2"
)

func TestLiveFlashFirmware(t *testing.T) {
	path := os.Getenv("CTHERMAL_FLASH_TEST")
	if path == "" {
		t.Skip("设置 CTHERMAL_FLASH_TEST=固件.uf2 后运行真机 UF2 升级测试")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	info, err := uf2.FlashUF2File(ctx, path, uf2.FlashOptions{
		Log: func(line string) { t.Log(line) },
	})
	if err != nil {
		t.Fatalf("UF2 升级失败: %v", err)
	}
	if info.Version() == "" || info.Version() == "0.0" {
		t.Fatalf("升级后固件版本异常: %q", info.Version())
	}
	t.Logf("升级完成，设备已恢复 App 模式，固件 %s", info.Version())
}
