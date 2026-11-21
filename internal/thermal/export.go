package thermal

import (
	"errors"
	"io"
	"math"
	"strconv"
	"time"

	"c-thermal-studio/internal/protocol"
)

var errNilFrame = errors.New("热成像帧为空")

// WriteFrameCSV 导出单帧 CSV：首行元数据注释，随后 24 行 × 32 列温度。
func WriteFrameCSV(w io.Writer, frame *protocol.ThermalFrame) error {
	if frame == nil {
		return errNilFrame
	}
	buf := make([]byte, 0, 64+protocol.ThermalPixelCount*8)
	buf = append(buf, "# seq="...)
	buf = strconv.AppendUint(buf, uint64(frame.Seq), 10)
	buf = append(buf, ",ta_raw="...)
	buf = appendTemp(buf, frame.TaRaw)
	buf = append(buf, ",ta_used="...)
	buf = appendTemp(buf, frame.TaUsed)
	buf = append(buf, ",min="...)
	buf = appendTemp(buf, frame.Min)
	buf = append(buf, ",max="...)
	buf = appendTemp(buf, frame.Max)
	buf = append(buf, ",center="...)
	buf = appendTemp(buf, frame.Center)
	buf = append(buf, ",timestamp="...)
	buf = append(buf, frame.At.Format(time.RFC3339Nano)...)
	buf = append(buf, '\n')

	for row := 0; row < protocol.ThermalRows; row++ {
		for col := 0; col < protocol.ThermalCols; col++ {
			if col > 0 {
				buf = append(buf, ',')
			}
			buf = appendTemp(buf, frame.Temps[row*protocol.ThermalCols+col])
		}
		buf = append(buf, '\n')
	}
	_, err := w.Write(buf)
	return err
}

// WriteSeriesCSV 导出时间序列 CSV，NaN 与 Inf 输出为空字段。
func WriteSeriesCSV(w io.Writer, samples []Sample) error {
	buf := make([]byte, 0, 48+len(samples)*64)
	buf = append(buf, "timestamp,seq,min,max,center,ta\n"...)
	for _, sample := range samples {
		buf = append(buf, sample.At.Format(time.RFC3339Nano)...)
		buf = append(buf, ',')
		buf = strconv.AppendUint(buf, uint64(sample.Seq), 10)
		buf = append(buf, ',')
		buf = appendTemp(buf, sample.Min)
		buf = append(buf, ',')
		buf = appendTemp(buf, sample.Max)
		buf = append(buf, ',')
		buf = appendTemp(buf, sample.Center)
		buf = append(buf, ',')
		buf = appendTemp(buf, sample.Ta)
		buf = append(buf, '\n')
	}
	_, err := w.Write(buf)
	return err
}

func appendTemp(dst []byte, v float32) []byte {
	if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
		return dst
	}
	return strconv.AppendFloat(dst, float64(v), 'f', 2, 32)
}
