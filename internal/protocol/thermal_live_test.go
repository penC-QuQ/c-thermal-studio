//go:build windows

package protocol_test

import (
	"context"
	"errors"
	"math"
	"os"
	"testing"
	"time"

	"c-thermal-studio/internal/protocol"
	"c-thermal-studio/internal/transport"
)

func TestLiveThermalFrame(t *testing.T) {
	if os.Getenv("CTHERMAL_LIVE_TEST") == "" {
		t.Skip("设置 CTHERMAL_LIVE_TEST=1 后运行真机热成像测试")
	}

	client := protocol.NewClient(transport.NewWinUSB(transport.Options{}))
	if err := client.Open(); err != nil {
		t.Fatalf("打开设备失败: %v", err)
	}
	defer func() {
		if err := client.Close(); err != nil {
			t.Errorf("关闭设备失败: %v", err)
		}
	}()

	info, err := client.Ping()
	if err != nil {
		t.Fatalf("Ping 失败: %v", err)
	}
	t.Logf("固件版本=%s Caps=0x%02X thermal=%v", info.Version(), byte(info.Caps), info.Caps.HasThermal())
	if !info.Caps.HasThermal() {
		t.Fatal("固件未报告 thermal 能力，无法测试热成像")
	}

	first := thermalLiveRead(t, client)
	second := thermalLiveRead(t, client)
	for second.Seq <= first.Seq && time.Now().Before(first.At.Add(6*time.Second)) {
		time.Sleep(100 * time.Millisecond)
		second = thermalLiveRead(t, client)
	}
	if second.Seq <= first.Seq {
		t.Fatalf("连续两帧 seq 未严格递增: 第一帧=%d 第二帧=%d", first.Seq, second.Seq)
	}

	if len(first.Temps) != protocol.ThermalRows*protocol.ThermalCols {
		t.Fatalf("温度矩阵大小错误: %d，期望 %d×%d", len(first.Temps), protocol.ThermalRows, protocol.ThermalCols)
	}

	t.Logf("第一帧: seq=%d ta_raw=%.2f ta_used=%.2f min=%.2f max=%.2f center=%.2f",
		first.Seq, first.TaRaw, first.TaUsed, first.Min, first.Max, first.Center)
	t.Logf("第一帧前 8 个温度(°C): %.2f %.2f %.2f %.2f %.2f %.2f %.2f %.2f",
		first.Temps[0], first.Temps[1], first.Temps[2], first.Temps[3],
		first.Temps[4], first.Temps[5], first.Temps[6], first.Temps[7])
	t.Logf("第二帧: seq=%d stale=%v xflipped=%v", second.Seq, second.Stale, second.XFlipped)

	thermalLiveCheckFrame(t, "第一帧", first)
	thermalLiveCheckFrame(t, "第二帧", second)
}

func thermalLiveRead(t *testing.T, client *protocol.Client) *protocol.ThermalFrame {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		frame, err := client.GetThermalFrame(ctx)
		cancel()
		if err == nil {
			return frame
		}
		if errors.Is(err, protocol.ErrThermalStale) && time.Now().Before(deadline) {
			time.Sleep(50 * time.Millisecond)
			continue
		}
		t.Fatalf("GetThermalFrame 失败: %v", err)
	}
}

func thermalLiveCheckFrame(t *testing.T, label string, frame *protocol.ThermalFrame) {
	t.Helper()
	if frame.Stale {
		t.Fatalf("%s 被标记为 stale", label)
	}
	inRange := func(name string, value float32) {
		t.Helper()
		if math.IsNaN(float64(value)) || value < -40 || value > 300 {
			t.Fatalf("%s 的 %s 超出合理范围: %v", label, name, value)
		}
	}
	inRange("ta_used", frame.TaUsed)
	inRange("min", frame.Min)
	inRange("max", frame.Max)
	inRange("center", frame.Center)

	valid := 0
	for i, value := range frame.Temps {
		if math.IsNaN(float64(value)) {
			continue
		}
		valid++
		if value < -40 || value > 300 {
			t.Fatalf("%s 的 Temps[%d] 超出合理范围: %v", label, i, value)
		}
	}
	if valid*100 <= len(frame.Temps)*95 {
		t.Fatalf("%s 有效温度占比不足: %d/%d", label, valid, len(frame.Temps))
	}
}
