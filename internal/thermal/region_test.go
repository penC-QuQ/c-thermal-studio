package thermal

import (
	"math"
	"testing"

	"c-thermal-studio/internal/protocol"
)

func fillRegionFrame() *protocol.ThermalFrame {
	frame := &protocol.ThermalFrame{}
	value := float32(1)
	for y := 1; y <= 3; y++ {
		for x := 1; x <= 3; x++ {
			frame.Temps[y*protocol.ThermalCols+x] = value
			value++
		}
	}
	return frame
}

func TestRegionStats(t *testing.T) {
	frame := fillRegionFrame()
	stats := RegionStats(frame, Region{X0: 1, Y0: 1, X1: 3, Y1: 3})
	if stats.Total != 9 || stats.Valid != 9 {
		t.Fatalf("统计数量 = %d/%d，期望 9/9", stats.Valid, stats.Total)
	}
	if stats.Min != 1 || stats.Max != 9 || stats.Mean != 5 || stats.Center != 5 {
		t.Fatalf("统计结果 = %+v，期望 Min=1 Max=9 Mean=5 Center=5", stats)
	}
}

func TestRegionStatsCenterFallback(t *testing.T) {
	frame := fillRegionFrame()
	frame.Temps[2*protocol.ThermalCols+2] = float32(math.NaN())
	stats := RegionStats(frame, Region{X0: 1, Y0: 1, X1: 3, Y1: 3})
	if stats.Valid != 8 {
		t.Fatalf("有效像素 = %d，期望 8", stats.Valid)
	}
	if stats.Center != 2 {
		t.Fatalf("中心回退 = %v，期望最近的 2", stats.Center)
	}
}

func TestRegionStatsClip(t *testing.T) {
	frame := &protocol.ThermalFrame{}
	stats := RegionStats(frame, Region{X0: 30, Y0: 22, X1: 40, Y1: 30})
	if stats.Total != 4 || stats.Valid != 4 {
		t.Fatalf("裁剪后数量 = %d/%d，期望 4/4", stats.Valid, stats.Total)
	}

	empty := RegionStats(frame, Region{X0: 100, Y0: 100, X1: 120, Y1: 120})
	if empty.Total != 0 || empty.Valid != 0 {
		t.Fatalf("越界区域数量 = %d/%d，期望 0/0", empty.Valid, empty.Total)
	}
	if !math.IsNaN(float64(empty.Min)) || !math.IsNaN(float64(empty.Center)) {
		t.Fatalf("空区域统计应为 NaN: %+v", empty)
	}

	reversed := RegionStats(frame, Region{X0: 3, Y0: 3, X1: 1, Y1: 1})
	if reversed.Total != 9 {
		t.Fatalf("反向区域总数 = %d，期望 9", reversed.Total)
	}
}

func TestRegionStatsAllNaN(t *testing.T) {
	frame := &protocol.ThermalFrame{}
	for i := range frame.Temps {
		frame.Temps[i] = float32(math.NaN())
	}
	stats := RegionStats(frame, Region{X0: 0, Y0: 0, X1: 31, Y1: 23})
	if stats.Valid != 0 || stats.Total != protocol.ThermalPixelCount {
		t.Fatalf("全 NaN 统计数量 = %d/%d", stats.Valid, stats.Total)
	}
	for _, v := range []float32{stats.Min, stats.Max, stats.Mean, stats.Center} {
		if !math.IsNaN(float64(v)) {
			t.Fatalf("全 NaN 区域统计应为 NaN: %+v", stats)
		}
	}
}

func TestLineProfile(t *testing.T) {
	frame := &protocol.ThermalFrame{}
	for i := range frame.Temps {
		frame.Temps[i] = float32(i)
	}

	horizontal := LineProfile(frame, 0, 1, 31, 1)
	if len(horizontal) != 32 {
		t.Fatalf("水平剖面长度 = %d，期望 32", len(horizontal))
	}
	if horizontal[0] != 32 || horizontal[31] != 63 {
		t.Fatalf("水平剖面端点 = %v/%v，期望 32/63", horizontal[0], horizontal[31])
	}

	diagonal := LineProfile(frame, 0, 0, 31, 23)
	if len(diagonal) != 32 {
		t.Fatalf("对角剖面长度 = %d，期望 32", len(diagonal))
	}
	if diagonal[0] != 0 || diagonal[len(diagonal)-1] != 767 {
		t.Fatalf("对角剖面端点 = %v/%v，期望 0/767", diagonal[0], diagonal[len(diagonal)-1])
	}

	vertical := LineProfile(frame, 0, 0, 0, 23)
	if len(vertical) != 24 {
		t.Fatalf("垂直剖面长度 = %d，期望 24", len(vertical))
	}
	if vertical[0] != 0 || vertical[23] != 23*32 {
		t.Fatalf("垂直剖面端点 = %v/%v", vertical[0], vertical[23])
	}

	single := LineProfile(frame, 5, 5, 5, 5)
	if len(single) != 1 || single[0] != 5*32+5 {
		t.Fatalf("单点剖面 = %v", single)
	}
}

func TestLineProfileNaN(t *testing.T) {
	frame := &protocol.ThermalFrame{}
	frame.Temps[5] = float32(math.NaN())
	profile := LineProfile(frame, 0, 0, 31, 0)
	if !math.IsNaN(float64(profile[5])) {
		t.Fatalf("剖面第 5 点 = %v，期望 NaN", profile[5])
	}

	outside := LineProfile(frame, -2, 10, -2, 15)
	if len(outside) != 6 {
		t.Fatalf("越界剖面长度 = %d，期望 6", len(outside))
	}
	if !math.IsNaN(float64(outside[0])) || !math.IsNaN(float64(outside[len(outside)-1])) {
		t.Fatalf("越界剖面应保留 NaN: %v", outside)
	}
}
