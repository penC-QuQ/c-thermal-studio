package protocol

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"math"
	"strings"
	"testing"
	"time"
)

func thermalACK(status byte, flags ThermalFlags, seq uint32, taRaw, taUsed, min, max, center int16) []byte {
	resp := make([]byte, ThermalACKBytes)
	resp[0] = FrameMagic0
	resp[1] = FrameMagic1
	resp[2] = CmdThermalRead
	resp[3] = status
	binary.LittleEndian.PutUint16(resp[4:6], ThermalRows)
	binary.LittleEndian.PutUint16(resp[6:8], ThermalCols)
	resp[8] = ThermalFormatInt16
	resp[9] = byte(flags)
	binary.LittleEndian.PutUint16(resp[10:12], 1)
	binary.LittleEndian.PutUint32(resp[12:16], seq)
	binary.LittleEndian.PutUint16(resp[16:18], uint16(taRaw))
	binary.LittleEndian.PutUint16(resp[18:20], uint16(taUsed))
	binary.LittleEndian.PutUint16(resp[20:22], uint16(min))
	binary.LittleEndian.PutUint16(resp[22:24], uint16(max))
	binary.LittleEndian.PutUint16(resp[24:26], uint16(center))
	return resp
}

func thermalData() []byte {
	raw := make([]byte, ThermalDataBytes)
	for i := 0; i < ThermalPixelCount; i++ {
		binary.LittleEndian.PutUint16(raw[i*2:], uint16(int16(i)))
	}
	nan := int16(thermalNaNRaw)
	binary.LittleEndian.PutUint16(raw[5*2:], uint16(nan))
	return raw
}

func TestGetThermalFrame(t *testing.T) {
	m := &mockTransport{readFn: scriptedReads(t,
		readStep{ep: EpCtrlIn, data: thermalACK(0, ThermalFlagStale|ThermalFlagXFlipped, 42, 2534, -100, 2000, 3000, 2500)},
		readStep{ep: EpDataIn, data: thermalData()},
	)}
	frame, err := NewClient(m).GetThermalFrame(context.Background())
	if err != nil {
		t.Fatalf("GetThermalFrame 返回错误: %v", err)
	}

	want := []byte{0xAA, 0x55, CmdThermalRead, 0x00}
	if len(m.writes) != 1 || m.writes[0].ep != EpCtrlOut || !bytes.Equal(m.writes[0].data, want) {
		t.Fatalf("THERMAL_READ 请求编码错误: %+v", m.writes)
	}
	if len(m.flushes) != 0 {
		t.Fatalf("正常读取不应调用 FlushPipes, 实际 %d 次", len(m.flushes))
	}

	if frame.Seq != 42 {
		t.Fatalf("seq 解析错误: %d", frame.Seq)
	}
	if math.Abs(float64(frame.TaRaw-25.34)) > 1e-4 ||
		math.Abs(float64(frame.TaUsed+1.0)) > 1e-4 ||
		math.Abs(float64(frame.Min-20.0)) > 1e-4 ||
		math.Abs(float64(frame.Max-30.0)) > 1e-4 ||
		math.Abs(float64(frame.Center-25.0)) > 1e-4 {
		t.Fatalf("温度统计解析错误: ta_raw=%v ta_used=%v min=%v max=%v center=%v",
			frame.TaRaw, frame.TaUsed, frame.Min, frame.Max, frame.Center)
	}
	if !frame.Stale || !frame.XFlipped {
		t.Fatalf("标志位解析错误: stale=%v xflipped=%v", frame.Stale, frame.XFlipped)
	}
	if frame.At.IsZero() {
		t.Fatal("帧时间未填充")
	}
	if math.Abs(float64(frame.Temps[0])) > 1e-4 || math.Abs(float64(frame.Temps[1]-0.01)) > 1e-4 {
		t.Fatalf("温度矩阵解析错误: [0]=%v [1]=%v", frame.Temps[0], frame.Temps[1])
	}
	if !math.IsNaN(float64(frame.Temps[5])) {
		t.Fatalf("0x8000 应解码为 NaN, 实际 %v", frame.Temps[5])
	}
	if math.Abs(float64(frame.Temps[ThermalPixelCount-1]-7.67)) > 1e-4 {
		t.Fatalf("末元素解析错误: %v", frame.Temps[ThermalPixelCount-1])
	}
}

func TestGetThermalFrameFlipSemantics(t *testing.T) {
	t.Run("flags xflipped 已是显示方向", func(t *testing.T) {
		m := &mockTransport{readFn: scriptedReads(t,
			readStep{ep: EpCtrlIn, data: thermalACK(0, ThermalFlagXFlipped, 1, 0, 0, 0, 0, 0)},
			readStep{ep: EpDataIn, data: thermalData()},
		)}
		frame, err := NewClient(m).GetThermalFrame(context.Background())
		if err != nil {
			t.Fatalf("GetThermalFrame 返回错误: %v", err)
		}
		if !frame.XFlipped {
			t.Fatal("xflipped 标志未解析")
		}
		if math.Abs(float64(frame.Temps[0])) > 1e-4 ||
			math.Abs(float64(frame.Temps[ThermalCols-1]-0.31)) > 1e-4 {
			t.Fatalf("XFlipped=true 不应翻转: [0]=%v [%d]=%v",
				frame.Temps[0], ThermalCols-1, frame.Temps[ThermalCols-1])
		}
		if math.Abs(float64(frame.Temps[ThermalCols]-0.32)) > 1e-4 ||
			math.Abs(float64(frame.Temps[2*ThermalCols-1]-0.63)) > 1e-4 {
			t.Fatalf("XFlipped=true 第二行不应翻转: [%d]=%v [%d]=%v",
				ThermalCols, frame.Temps[ThermalCols], 2*ThermalCols-1, frame.Temps[2*ThermalCols-1])
		}
	})

	t.Run("flags 未置位需要翻转", func(t *testing.T) {
		m := &mockTransport{readFn: scriptedReads(t,
			readStep{ep: EpCtrlIn, data: thermalACK(0, 0, 1, 0, 0, 0, 0, 0)},
			readStep{ep: EpDataIn, data: thermalData()},
		)}
		frame, err := NewClient(m).GetThermalFrame(context.Background())
		if err != nil {
			t.Fatalf("GetThermalFrame 返回错误: %v", err)
		}
		if frame.XFlipped {
			t.Fatal("xflipped 标志不应置位")
		}
		if math.Abs(float64(frame.Temps[0]-0.31)) > 1e-4 ||
			math.Abs(float64(frame.Temps[ThermalCols-1])) > 1e-4 {
			t.Fatalf("XFlipped=false 应翻转到显示方向: [0]=%v [%d]=%v",
				frame.Temps[0], ThermalCols-1, frame.Temps[ThermalCols-1])
		}
		if math.Abs(float64(frame.Temps[ThermalCols]-0.63)) > 1e-4 ||
			math.Abs(float64(frame.Temps[2*ThermalCols-1]-0.32)) > 1e-4 {
			t.Fatalf("XFlipped=false 第二行翻转错误: [%d]=%v [%d]=%v",
				ThermalCols, frame.Temps[ThermalCols], 2*ThermalCols-1, frame.Temps[2*ThermalCols-1])
		}
	})
}

func TestGetThermalFrameBusyRetry(t *testing.T) {
	m := &mockTransport{readFn: scriptedReads(t,
		readStep{ep: EpCtrlIn, data: thermalACK(1, 0, 0, 0, 0, 0, 0, 0)},
		readStep{ep: EpCtrlIn, data: thermalACK(1, 0, 0, 0, 0, 0, 0, 0)},
		readStep{ep: EpCtrlIn, data: thermalACK(0, 0, 7, 0, 0, 0, 0, 0)},
		readStep{ep: EpDataIn, data: thermalData()},
	)}
	start := time.Now()
	frame, err := NewClient(m).GetThermalFrame(context.Background())
	if err != nil {
		t.Fatalf("忙重试后应成功: %v", err)
	}
	if frame.Seq != 7 {
		t.Fatalf("seq 错误: %d", frame.Seq)
	}
	if len(m.writes) != 3 {
		t.Fatalf("期望 3 次请求, 实际 %d", len(m.writes))
	}
	if elapsed := time.Since(start); elapsed < 20*time.Millisecond {
		t.Fatalf("忙重试间隔不足: %v", elapsed)
	}
}

func TestGetThermalFrameBusyExhausted(t *testing.T) {
	steps := make([]readStep, thermalBusyRetries+1)
	for i := range steps {
		steps[i] = readStep{ep: EpCtrlIn, data: thermalACK(1, 0, 0, 0, 0, 0, 0, 0)}
	}
	m := &mockTransport{readFn: scriptedReads(t, steps...)}
	_, err := NewClient(m).GetThermalFrame(context.Background())
	if !errors.Is(err, ErrThermalBusy) {
		t.Fatalf("期望 ErrThermalBusy, 实际 %v", err)
	}
	if len(m.writes) != thermalBusyRetries+1 {
		t.Fatalf("期望 %d 次请求, 实际 %d", thermalBusyRetries+1, len(m.writes))
	}
}

func TestGetThermalFrameCancelDuringBusy(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m := &mockTransport{readFn: func(ep byte, maxLen int) ([]byte, error) {
		cancel()
		return thermalACK(1, 0, 0, 0, 0, 0, 0, 0), nil
	}}
	if _, err := NewClient(m).GetThermalFrame(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("忙等待期间取消应返回 context.Canceled, 实际 %v", err)
	}
}

func TestGetThermalFrameStale(t *testing.T) {
	m := &mockTransport{readFn: scriptedReads(t,
		readStep{ep: EpCtrlIn, data: thermalACK(2, ThermalFlagStale, 9, 0, 0, 0, 0, 0)},
	)}
	_, err := NewClient(m).GetThermalFrame(context.Background())
	if !errors.Is(err, ErrThermalStale) {
		t.Fatalf("期望 ErrThermalStale, 实际 %v", err)
	}
	if !strings.Contains(err.Error(), "seq=9") {
		t.Fatalf("stale 的 seq 偏移解析错误: %v", err)
	}
	if len(m.writes) != 1 {
		t.Fatalf("stale 不应重试, 实际 %d 次请求", len(m.writes))
	}
}

func TestGetThermalFrameErrors(t *testing.T) {
	okACK := thermalACK(0, 0, 1, 0, 0, 0, 0, 0)
	badMagic := thermalACK(0, 0, 1, 0, 0, 0, 0, 0)
	badMagic[0] = 0x00
	badCmd := thermalACK(0, 0, 1, 0, 0, 0, 0, 0)
	badCmd[2] = CmdPing
	badRows := thermalACK(0, 0, 1, 0, 0, 0, 0, 0)
	badRows[4] = 23
	badCols := thermalACK(0, 0, 1, 0, 0, 0, 0, 0)
	badCols[6] = 31
	badFormat := thermalACK(0, 0, 1, 0, 0, 0, 0, 0)
	badFormat[8] = 2

	tests := []struct {
		name string
		read func(t *testing.T) func(byte, int) ([]byte, error)
		want string
	}{
		{
			name: "应答过短",
			read: func(t *testing.T) func(byte, int) ([]byte, error) {
				return scriptedReads(t, readStep{ep: EpCtrlIn, data: okACK[:8]})
			},
			want: "长度不足",
		},
		{
			name: "帧头错误",
			read: func(t *testing.T) func(byte, int) ([]byte, error) {
				return scriptedReads(t, readStep{ep: EpCtrlIn, data: badMagic})
			},
			want: "帧头异常",
		},
		{
			name: "命令字错误",
			read: func(t *testing.T) func(byte, int) ([]byte, error) {
				return scriptedReads(t, readStep{ep: EpCtrlIn, data: badCmd})
			},
			want: "命令字不匹配",
		},
		{
			name: "行数错误",
			read: func(t *testing.T) func(byte, int) ([]byte, error) {
				return scriptedReads(t, readStep{ep: EpCtrlIn, data: badRows})
			},
			want: "分辨率不匹配",
		},
		{
			name: "列数错误",
			read: func(t *testing.T) func(byte, int) ([]byte, error) {
				return scriptedReads(t, readStep{ep: EpCtrlIn, data: badCols})
			},
			want: "分辨率不匹配",
		},
		{
			name: "数据格式错误",
			read: func(t *testing.T) func(byte, int) ([]byte, error) {
				return scriptedReads(t, readStep{ep: EpCtrlIn, data: badFormat})
			},
			want: "数据格式不支持",
		},
		{
			name: "状态错误",
			read: func(t *testing.T) func(byte, int) ([]byte, error) {
				return scriptedReads(t, readStep{ep: EpCtrlIn, data: thermalACK(3, 0, 0, 0, 0, 0, 0, 0)})
			},
			want: "错误状态",
		},
		{
			name: "数据长度不符",
			read: func(t *testing.T) func(byte, int) ([]byte, error) {
				return scriptedReads(t,
					readStep{ep: EpCtrlIn, data: okACK},
					readStep{ep: EpDataIn, data: thermalData()[:ThermalDataBytes-1]},
				)
			},
			want: "长度不符",
		},
		{
			name: "读取数据失败",
			read: func(t *testing.T) func(byte, int) ([]byte, error) {
				return scriptedReads(t,
					readStep{ep: EpCtrlIn, data: okACK},
					readStep{ep: EpDataIn, err: errors.New("device gone")},
				)
			},
			want: "读取热成像数据失败",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := &mockTransport{readFn: tt.read(t)}
			_, err := NewClient(m).GetThermalFrame(context.Background())
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("期望错误包含 %q, 实际 %v", tt.want, err)
			}
		})
	}
}

func TestGetThermalFrameTransportErrors(t *testing.T) {
	t.Run("写入失败", func(t *testing.T) {
		m := &mockTransport{writeErr: errors.New("pipe broken")}
		_, err := NewClient(m).GetThermalFrame(context.Background())
		if err == nil || !strings.Contains(err.Error(), "发送 THERMAL_READ 请求失败") {
			t.Fatalf("写入失败未被正确包装: %v", err)
		}
	})

	t.Run("读取应答失败", func(t *testing.T) {
		m := &mockTransport{readFn: func(byte, int) ([]byte, error) { return nil, errors.New("device gone") }}
		_, err := NewClient(m).GetThermalFrame(context.Background())
		if err == nil || !strings.Contains(err.Error(), "读取 THERMAL_READ 应答失败") {
			t.Fatalf("读取失败未被正确包装: %v", err)
		}
	})
}

func TestGetThermalFrameCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	m := &mockTransport{}
	if _, err := NewClient(m).GetThermalFrame(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("取消上下文错误: %v", err)
	}
	if len(m.writes) != 0 {
		t.Fatal("取消后不应发送请求")
	}
}

func TestPingCaps(t *testing.T) {
	t.Run("旧版 11 字节无 caps", func(t *testing.T) {
		m := &mockTransport{readFn: scriptedReads(t, readStep{ep: EpCtrlIn, data: pingResponse()})}
		info, err := NewClient(m).Ping()
		if err != nil {
			t.Fatalf("Ping 返回错误: %v", err)
		}
		if info.Caps != 0 || info.Caps.HasThermal() {
			t.Fatalf("11 字节应答不应带能力位: 0x%02X", byte(info.Caps))
		}
		if info.Version() != "1.0" {
			t.Fatalf("版本字符串错误: %s", info.Version())
		}
	})

	t.Run("新版 12 字节带 thermal", func(t *testing.T) {
		resp := pingResponse()
		resp[9] = 1
		resp[10] = 1
		resp = append(resp, byte(CapThermal))
		m := &mockTransport{readFn: scriptedReads(t, readStep{ep: EpCtrlIn, data: resp})}
		info, err := NewClient(m).Ping()
		if err != nil {
			t.Fatalf("Ping 返回错误: %v", err)
		}
		if !info.Caps.HasThermal() {
			t.Fatalf("thermal 能力位未解析: 0x%02X", byte(info.Caps))
		}
		if info.Version() != "1.1" {
			t.Fatalf("版本字符串错误: %s", info.Version())
		}
	})

	t.Run("12 字节无能力位", func(t *testing.T) {
		resp := append(pingResponse(), 0xFE)
		m := &mockTransport{readFn: scriptedReads(t, readStep{ep: EpCtrlIn, data: resp})}
		info, err := NewClient(m).Ping()
		if err != nil {
			t.Fatalf("Ping 返回错误: %v", err)
		}
		if info.Caps.HasThermal() {
			t.Fatal("未置位的 thermal 能力不应报告为支持")
		}
	})
}
