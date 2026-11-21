package thermal

import (
	"math"
	"testing"

	"c-thermal-studio/internal/protocol"
)

func TestHistogram(t *testing.T) {
	frame := &protocol.ThermalFrame{}
	for i := range frame.Temps {
		frame.Temps[i] = float32(i % 31)
	}
	counts := Histogram(frame, Span{Min: 0, Max: 30}, 30)
	if len(counts) != 30 {
		t.Fatalf("直方图桶数 = %d，期望 30", len(counts))
	}
	total := 0
	for _, n := range counts {
		total += n
	}
	if total != protocol.ThermalPixelCount {
		t.Fatalf("直方图总数 = %d，期望 %d", total, protocol.ThermalPixelCount)
	}
	if counts[0] == 0 || counts[29] == 0 {
		t.Fatalf("首尾桶不应为空: %v...%v", counts[0], counts[29])
	}
}

func TestHistogramIgnoresNaN(t *testing.T) {
	frame := &protocol.ThermalFrame{}
	for i := range frame.Temps {
		frame.Temps[i] = 10
	}
	for i := 0; i < 10; i++ {
		frame.Temps[i] = float32(math.NaN())
	}
	counts := Histogram(frame, Span{Min: 0, Max: 20}, 32)
	total := 0
	for _, n := range counts {
		total += n
	}
	if total != protocol.ThermalPixelCount-10 {
		t.Fatalf("直方图有效总数 = %d，期望 %d", total, protocol.ThermalPixelCount-10)
	}
}

func TestHistogramDefaultBinsAndClamp(t *testing.T) {
	frame := &protocol.ThermalFrame{}
	counts := Histogram(frame, Span{Min: -1, Max: 1}, 0)
	if len(counts) != 32 {
		t.Fatalf("默认桶数 = %d，期望 32", len(counts))
	}

	negative := Histogram(frame, Span{Min: -1, Max: 1}, -5)
	if len(negative) != 32 {
		t.Fatalf("负数桶数默认值 = %d，期望 32", len(negative))
	}

	frame.Temps[0] = 100
	clamped := Histogram(frame, Span{Min: 0, Max: 10}, 10)
	if clamped[9] != 1 {
		t.Fatalf("越界高温应进入末桶: %v", clamped)
	}
}
