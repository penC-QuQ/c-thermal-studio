package thermal

import (
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"c-thermal-studio/internal/protocol"
)

func TestWriteFrameCSV(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	frame := &protocol.ThermalFrame{
		Seq:    7,
		TaRaw:  24.5,
		TaUsed: 25,
		Min:    20,
		Max:    30,
		Center: 22,
		At:     at,
	}
	for i := range frame.Temps {
		frame.Temps[i] = 20.5
	}
	frame.Temps[0] = float32(math.NaN())

	var b strings.Builder
	if err := WriteFrameCSV(&b, frame); err != nil {
		t.Fatalf("WriteFrameCSV 失败: %v", err)
	}
	lines := strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n")
	if len(lines) != 1+protocol.ThermalRows {
		t.Fatalf("CSV 行数 = %d，期望 %d", len(lines), 1+protocol.ThermalRows)
	}
	if !strings.HasPrefix(lines[0], "# seq=7") {
		t.Fatalf("元数据行异常: %q", lines[0])
	}
	for _, key := range []string{"ta_raw=24.50", "ta_used=25.00", "min=20.00", "max=30.00", "center=22.00", "timestamp=2026-01-02T03:04:05Z"} {
		if !strings.Contains(lines[0], key) {
			t.Fatalf("元数据缺少 %q: %q", key, lines[0])
		}
	}

	for row := 1; row < len(lines); row++ {
		fields := strings.Split(lines[row], ",")
		if len(fields) != protocol.ThermalCols {
			t.Fatalf("第 %d 行列数 = %d，期望 %d", row, len(fields), protocol.ThermalCols)
		}
	}
	fields := strings.Split(lines[1], ",")
	if fields[0] != "" {
		t.Fatalf("NaN 应输出空字段，得到 %q", fields[0])
	}
	if fields[1] != "20.50" {
		t.Fatalf("温度格式 = %q，期望 20.50", fields[1])
	}
}

func TestWriteFrameCSVNil(t *testing.T) {
	var b strings.Builder
	err := WriteFrameCSV(&b, nil)
	if !errors.Is(err, errNilFrame) {
		t.Fatalf("nil 帧错误 = %v，期望 errNilFrame", err)
	}
}

func TestWriteSeriesCSV(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	samples := []Sample{
		{At: at, Seq: 1, Min: 1.5, Max: 9.5, Center: 5.5, Ta: 25},
		{At: at.Add(time.Second), Seq: 2, Min: float32(math.NaN()), Max: 2.5, Center: 4.5, Ta: 26},
	}
	var b strings.Builder
	if err := WriteSeriesCSV(&b, samples); err != nil {
		t.Fatalf("WriteSeriesCSV 失败: %v", err)
	}
	lines := strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("序列 CSV 行数 = %d，期望 3", len(lines))
	}
	if lines[0] != "timestamp,seq,min,max,center,ta" {
		t.Fatalf("表头 = %q", lines[0])
	}
	fields := strings.Split(lines[1], ",")
	if len(fields) != 6 {
		t.Fatalf("列数 = %d，期望 6", len(fields))
	}
	if fields[0] != "2026-01-02T03:04:05Z" || fields[1] != "1" || fields[2] != "1.50" || fields[5] != "25.00" {
		t.Fatalf("序列行内容异常: %v", fields)
	}
	second := strings.Split(lines[2], ",")
	if second[2] != "" {
		t.Fatalf("NaN 应输出空字段，得到 %q", second[2])
	}

	empty := NewSeries(10)
	var emptyBuf strings.Builder
	if err := WriteSeriesCSV(&emptyBuf, empty.Samples()); err != nil {
		t.Fatalf("空序列导出失败: %v", err)
	}
	if got := strings.Count(emptyBuf.String(), "\n"); got != 1 {
		t.Fatalf("空序列 CSV 行数 = %d，期望仅表头", got)
	}
}
