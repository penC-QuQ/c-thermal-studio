package thermal

import (
	"testing"
	"time"

	"c-thermal-studio/internal/protocol"
)

func TestSeriesRing(t *testing.T) {
	series := NewSeries(3)
	for i := 0; i < 5; i++ {
		series.Append(&protocol.ThermalFrame{
			Seq:    uint32(i),
			Min:    float32(i),
			Max:    float32(i + 10),
			Center: float32(i + 5),
			TaUsed: float32(i + 20),
		})
	}
	if series.Len() != 3 {
		t.Fatalf("Len() = %d，期望 3", series.Len())
	}
	samples := series.Samples()
	if len(samples) != 3 {
		t.Fatalf("Samples() 长度 = %d，期望 3", len(samples))
	}
	for i, want := range []uint32{2, 3, 4} {
		if samples[i].Seq != want {
			t.Fatalf("样本 %d 序号 = %d，期望 %d", i, samples[i].Seq, want)
		}
	}
	if samples[0].Min != 2 || samples[0].Max != 12 || samples[0].Center != 7 || samples[0].Ta != 22 {
		t.Fatalf("样本字段错误: %+v", samples[0])
	}

	samples[0].Seq = 99
	if again := series.Samples(); again[0].Seq != 2 {
		t.Fatalf("Samples 应返回副本，内部序号变为 %d", again[0].Seq)
	}

	series.Clear()
	if series.Len() != 0 || len(series.Samples()) != 0 {
		t.Fatalf("Clear 后 Len = %d，Samples = %d", series.Len(), len(series.Samples()))
	}
	if series.Samples() != nil {
		t.Fatal("空序列 Samples 应返回 nil")
	}
}

func TestSeriesDefaultCapacity(t *testing.T) {
	series := NewSeries(0)
	if series.capacity != defaultSeriesCapacity {
		t.Fatalf("默认容量 = %d，期望 %d", series.capacity, defaultSeriesCapacity)
	}
	for i := 0; i <= defaultSeriesCapacity; i++ {
		series.Append(&protocol.ThermalFrame{Seq: uint32(i)})
	}
	if series.Len() != defaultSeriesCapacity {
		t.Fatalf("默认容量 Len = %d，期望 %d", series.Len(), defaultSeriesCapacity)
	}
	samples := series.Samples()
	if samples[0].Seq != 1 || samples[len(samples)-1].Seq != defaultSeriesCapacity {
		t.Fatalf("默认容量环形首尾 = %d/%d", samples[0].Seq, samples[len(samples)-1].Seq)
	}
}

func TestSeriesAppendNilAndTime(t *testing.T) {
	series := NewSeries(2)
	series.Append(nil)
	if series.Len() != 0 {
		t.Fatalf("nil 帧不应写入，Len = %d", series.Len())
	}
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	series.Append(&protocol.ThermalFrame{Seq: 1, At: at})
	if got := series.Samples()[0].At; !got.Equal(at) {
		t.Fatalf("时间戳 = %v，期望 %v", got, at)
	}
}
