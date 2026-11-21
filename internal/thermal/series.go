package thermal

import (
	"sync"
	"time"

	"c-thermal-studio/internal/protocol"
)

const defaultSeriesCapacity = 600

type Sample struct {
	At     time.Time
	Seq    uint32
	Min    float32
	Max    float32
	Center float32
	Ta     float32
}

type Series struct {
	mu       sync.Mutex
	capacity int
	buf      []Sample
	next     int
	count    int
}

// NewSeries 创建固定容量的温度时间序列。
func NewSeries(capacity int) *Series {
	if capacity <= 0 {
		capacity = defaultSeriesCapacity
	}
	return &Series{
		capacity: capacity,
		buf:      make([]Sample, capacity),
	}
}

// Append 追加一帧采样，容量满时覆盖最旧样本。
func (s *Series) Append(frame *protocol.ThermalFrame) {
	if frame == nil {
		return
	}
	sample := Sample{
		At:     frame.At,
		Seq:    frame.Seq,
		Min:    frame.Min,
		Max:    frame.Max,
		Center: frame.Center,
		Ta:     frame.TaUsed,
	}
	s.mu.Lock()
	s.buf[s.next] = sample
	s.next = (s.next + 1) % s.capacity
	if s.count < s.capacity {
		s.count++
	}
	s.mu.Unlock()
}

// Samples 返回按时间顺序排列的样本副本。
func (s *Series) Samples() []Sample {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.count == 0 {
		return nil
	}
	out := make([]Sample, s.count)
	start := (s.next - s.count + s.capacity) % s.capacity
	for i := 0; i < s.count; i++ {
		out[i] = s.buf[(start+i)%s.capacity]
	}
	return out
}

// Clear 清空所有样本。
func (s *Series) Clear() {
	s.mu.Lock()
	for i := range s.buf {
		s.buf[i] = Sample{}
	}
	s.next = 0
	s.count = 0
	s.mu.Unlock()
}

// Len 返回当前样本数。
func (s *Series) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.count
}
