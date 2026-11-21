package thermal

import (
	"math"
	"testing"

	"c-thermal-studio/internal/protocol"
)

func TestAutoSpan(t *testing.T) {
	frame := &protocol.ThermalFrame{}
	for i := range frame.Temps {
		frame.Temps[i] = float32(math.NaN())
	}
	frame.Temps[10] = 12.5
	frame.Temps[20] = -3.25
	frame.Temps[30] = 40

	span := AutoSpan(frame)
	if !span.Auto {
		t.Fatal("AutoSpan 应标记 Auto")
	}
	if span.Min != -3.25 || span.Max != 40 {
		t.Fatalf("AutoSpan = %+v，期望 Min=-3.25 Max=40", span)
	}

	constant := &protocol.ThermalFrame{}
	span = AutoSpan(constant)
	if span.Min != -0.5 || span.Max != 0.5 {
		t.Fatalf("常量帧 AutoSpan = %+v，期望 ±0.5", span)
	}

	allNaN := &protocol.ThermalFrame{}
	for i := range allNaN.Temps {
		allNaN.Temps[i] = float32(math.NaN())
	}
	span = AutoSpan(allNaN)
	if span.Min != -0.5 || span.Max != 0.5 {
		t.Fatalf("全 NaN 帧 AutoSpan = %+v，期望 ±0.5", span)
	}

	span = AutoSpan(nil)
	if span.Min != -0.5 || span.Max != 0.5 {
		t.Fatalf("nil 帧 AutoSpan = %+v，期望 ±0.5", span)
	}
}

func TestSpanNormalize(t *testing.T) {
	span := Span{Min: 0, Max: 100}
	cases := []struct {
		value float32
		want  float32
		ok    bool
	}{
		{0, 0, true},
		{50, 0.5, true},
		{100, 1, true},
		{-20, 0, true},
		{120, 1, true},
		{float32(math.NaN()), 0, false},
		{float32(math.Inf(1)), 0, false},
	}
	for _, c := range cases {
		got, ok := span.Normalize(c.value)
		if ok != c.ok || (ok && got != c.want) {
			t.Fatalf("Normalize(%v) = (%v, %v)，期望 (%v, %v)", c.value, got, ok, c.want, c.ok)
		}
	}

	reversed := Span{Min: 100, Max: 0}
	if got, ok := reversed.Normalize(50); !ok || got != 0.5 {
		t.Fatalf("反向 Span 归一化 = (%v, %v)，期望 (0.5, true)", got, ok)
	}

	degenerate := Span{Min: 5, Max: 5}
	if got, ok := degenerate.Normalize(5); !ok || got != 0.5 {
		t.Fatalf("零跨度 Span 归一化 = (%v, %v)，期望 (0.5, true)", got, ok)
	}

	invalid := Span{Min: float32(math.NaN()), Max: 100}
	if got, ok := invalid.Normalize(50); ok {
		t.Fatalf("非法 Span 归一化 = (%v, %v)，期望无效", got, ok)
	}
}
