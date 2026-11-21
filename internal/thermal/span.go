package thermal

import (
	"math"

	"c-thermal-studio/internal/protocol"
)

type Span struct {
	Min, Max float32
	Auto     bool
}

// AutoSpan 根据有效像素计算色阶范围，忽略 NaN 与 Inf。
func AutoSpan(frame *protocol.ThermalFrame) Span {
	span := Span{Min: -0.5, Max: 0.5, Auto: true}
	if frame == nil {
		return span
	}

	min, max := float32(math.Inf(1)), float32(math.Inf(-1))
	for _, temp := range frame.Temps {
		if !validTemp(temp) {
			continue
		}
		if temp < min {
			min = temp
		}
		if temp > max {
			max = temp
		}
	}
	if math.IsInf(float64(min), 1) || math.IsInf(float64(max), -1) {
		return span
	}
	if max-min <= 0 {
		return Span{Min: min - 0.5, Max: min + 0.5, Auto: true}
	}
	return Span{Min: min, Max: max, Auto: true}
}

// Normalize 将温度映射到 0..1，越界值会被钳制；NaN 与 Inf 返回无效。
func (s Span) Normalize(v float32) (float32, bool) {
	if !validTemp(v) {
		return 0, false
	}
	lo, hi := s.Min, s.Max
	if !validTemp(lo) || !validTemp(hi) {
		return 0, false
	}
	if hi < lo {
		lo, hi = hi, lo
	}
	if hi <= lo {
		return 0.5, true
	}
	t := (v - lo) / (hi - lo)
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return t, true
}

func validTemp(v float32) bool {
	return !math.IsNaN(float64(v)) && !math.IsInf(float64(v), 0)
}
