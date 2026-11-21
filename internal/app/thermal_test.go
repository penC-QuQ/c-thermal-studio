package app_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"c-thermal-studio/internal/app"
	"c-thermal-studio/internal/protocol"
)

func thermalWaitFor(t *testing.T, timeout time.Duration, cond func() bool, what string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("等待%s超时", what)
}

func TestThermalStateMachine(t *testing.T) {
	th := app.NewThermal()
	var grabs atomic.Int32
	var frames atomic.Int32

	th.Start(func(ctx context.Context) (*protocol.ThermalFrame, error) {
		n := grabs.Add(1)
		frame := &protocol.ThermalFrame{Seq: uint32(n), At: time.Now()}
		frame.Temps[0] = float32(n)
		return frame, nil
	}, func(*protocol.ThermalFrame) {
		frames.Add(1)
	}, func() {})
	t.Cleanup(th.Stop)

	if info := th.Info(); info.Wanted {
		t.Fatal("默认不应自动抓取热成像帧")
	}
	time.Sleep(150 * time.Millisecond)
	if grabs.Load() != 0 {
		t.Fatalf("wanted=false 时不应抓帧, 实际 %d 次", grabs.Load())
	}

	th.SetWanted(true)
	thermalWaitFor(t, 2*time.Second, func() bool { return th.Info().Seq >= 1 }, "首帧")
	thermalWaitFor(t, time.Second, func() bool { return frames.Load() >= 1 }, "帧回调")

	info := th.Info()
	if !info.Wanted || info.Interval != 500*time.Millisecond || info.Error != "" || info.At.IsZero() {
		t.Fatalf("状态信息异常: %+v", info)
	}

	th.SetInterval(10 * time.Millisecond)
	if got := th.Info().Interval; got != 100*time.Millisecond {
		t.Fatalf("间隔下限应为 100ms, 实际 %v", got)
	}
	th.SetInterval(200 * time.Millisecond)
	if got := th.Info().Interval; got != 200*time.Millisecond {
		t.Fatalf("间隔设置错误: %v", got)
	}

	th.SetWanted(false)
	time.Sleep(300 * time.Millisecond)
	seqBefore := th.Info().Seq
	time.Sleep(300 * time.Millisecond)
	if got := th.Info().Seq; got != seqBefore {
		t.Fatalf("wanted=false 后仍在抓帧: %d → %d", seqBefore, got)
	}

	th.GrabOnce()
	thermalWaitFor(t, time.Second, func() bool { return th.Info().Seq > seqBefore }, "单次抓帧")
	if th.Info().Wanted {
		t.Fatal("GrabOnce 不应改变 wanted")
	}

	last, seq, at := th.Last()
	if last == nil || seq == 0 || at.IsZero() {
		t.Fatalf("最后帧未保存: frame=%v seq=%d at=%v", last, seq, at)
	}
	if last.Temps[0] != float32(last.Seq) {
		t.Fatalf("帧内容异常: %+v", last)
	}

	th.Stop()
	th.Stop()
}

func TestThermalError(t *testing.T) {
	th := app.NewThermal()
	th.SetInterval(100 * time.Millisecond)
	boom := errors.New("读取失败")
	th.Start(func(context.Context) (*protocol.ThermalFrame, error) {
		return nil, boom
	}, nil, nil)
	t.Cleanup(th.Stop)

	th.SetWanted(true)
	thermalWaitFor(t, 2*time.Second, func() bool { return th.Info().Error != "" }, "错误状态")

	info := th.Info()
	if info.Error != boom.Error() || info.At.IsZero() {
		t.Fatalf("错误状态未记录: %+v", info)
	}
	if last, _, _ := th.Last(); last != nil {
		t.Fatalf("失败抓帧不应覆盖最后帧: %+v", last)
	}
}

func TestDeviceGrabThermalOffline(t *testing.T) {
	dev := app.NewDevice()
	if _, err := dev.GrabThermal(context.Background()); !errors.Is(err, app.ErrOffline) {
		t.Fatalf("离线时应返回 ErrOffline, 实际 %v", err)
	}
}
