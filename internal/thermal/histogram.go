package thermal

import (
	"c-thermal-studio/internal/protocol"
)

// Histogram 统计温度分布，忽略 NaN 与 Inf，越界值计入首尾桶。
func Histogram(frame *protocol.ThermalFrame, span Span, bins int) []int {
	if bins <= 0 {
		bins = 32
	}
	counts := make([]int, bins)
	if frame == nil {
		return counts
	}
	for i := 0; i < protocol.ThermalPixelCount; i++ {
		t, ok := span.Normalize(frame.Temps[i])
		if !ok {
			continue
		}
		idx := int(t * float32(bins))
		if idx < 0 {
			idx = 0
		} else if idx >= bins {
			idx = bins - 1
		}
		counts[idx]++
	}
	return counts
}
