package protocol

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"time"
)

var (
	ErrThermalBusy  = errors.New("固件热成像忙，稍后重试")
	ErrThermalStale = errors.New("固件没有新的热成像帧")
)

const (
	ThermalRows        = 24
	ThermalCols        = 32
	ThermalPixelCount  = ThermalRows * ThermalCols
	ThermalDataBytes   = ThermalPixelCount * 2
	ThermalACKBytes    = 28
	ThermalFormatInt16 = 1

	thermalNaNRaw = -32768
)

const (
	thermalBusyRetries = 10
	thermalBusyDelay   = 10 * time.Millisecond
)

type DeviceCaps uint8

const CapThermal DeviceCaps = 1 << 0

// HasThermal 报告固件是否支持 THERMAL_READ 命令。
func (c DeviceCaps) HasThermal() bool {
	return c&CapThermal != 0
}

type ThermalFlags uint8

const (
	ThermalFlagStale    ThermalFlags = 1 << 0
	ThermalFlagXFlipped ThermalFlags = 1 << 1
)

type ThermalFrame struct {
	Temps    [ThermalPixelCount]float32
	Seq      uint32
	TaRaw    float32
	TaUsed   float32
	Min      float32
	Max      float32
	Center   float32
	Stale    bool
	XFlipped bool
	At       time.Time
}

// GetThermalFrame 读取一帧 24×32 温度矩阵，Temps 统一为左上原点的显示方向。
// 固件在 flags bit1 置位时已按显示方向发送，未置位时由本函数翻转。
func (c *Client) GetThermalFrame(ctx context.Context) (*ThermalFrame, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := c.transport.WritePipe(EpCtrlOut, buildFrame(CmdThermalRead, nil)); err != nil {
			return nil, fmt.Errorf("发送 THERMAL_READ 请求失败: %w", err)
		}
		resp, err := c.transport.ReadPipe(EpCtrlIn, 64)
		if err != nil {
			return nil, fmt.Errorf("读取 THERMAL_READ 应答失败: %w", err)
		}
		if len(resp) < ThermalACKBytes {
			return nil, fmt.Errorf("THERMAL_READ 应答长度不足: %d < %d", len(resp), ThermalACKBytes)
		}
		if resp[0] != FrameMagic0 || resp[1] != FrameMagic1 {
			return nil, fmt.Errorf("THERMAL_READ 应答帧头异常: 0x%02X 0x%02X", resp[0], resp[1])
		}
		if resp[2] != CmdThermalRead {
			return nil, fmt.Errorf("THERMAL_READ 应答命令字不匹配: 0x%02X", resp[2])
		}

		switch resp[3] {
		case 0:
		case 1:
			if attempt >= thermalBusyRetries {
				return nil, fmt.Errorf("THERMAL_READ 连续 %d 次忙: %w", attempt+1, ErrThermalBusy)
			}
			if err := sleepContext(ctx, thermalBusyDelay); err != nil {
				return nil, err
			}
			continue
		case 2:
			return nil, fmt.Errorf("THERMAL_READ 状态 2（stale，seq=%d）: %w",
				binary.LittleEndian.Uint32(resp[12:16]), ErrThermalStale)
		default:
			return nil, fmt.Errorf("THERMAL_READ 返回错误状态: %d", resp[3])
		}

		if binary.LittleEndian.Uint16(resp[4:6]) != ThermalRows ||
			binary.LittleEndian.Uint16(resp[6:8]) != ThermalCols {
			return nil, fmt.Errorf("THERMAL_READ 分辨率不匹配: %d×%d，期望 %d×%d",
				binary.LittleEndian.Uint16(resp[4:6]), binary.LittleEndian.Uint16(resp[6:8]), ThermalRows, ThermalCols)
		}
		if resp[8] != ThermalFormatInt16 {
			return nil, fmt.Errorf("THERMAL_READ 数据格式不支持: %d，期望 %d", resp[8], ThermalFormatInt16)
		}

		raw, err := c.transport.ReadPipe(EpDataIn, ThermalDataBytes)
		if err != nil {
			return nil, fmt.Errorf("读取热成像数据失败: %w", err)
		}
		if len(raw) != ThermalDataBytes {
			return nil, fmt.Errorf("热成像数据长度不符: %d，期望 %d", len(raw), ThermalDataBytes)
		}

		flags := ThermalFlags(resp[9])
		frame := &ThermalFrame{
			Seq:      binary.LittleEndian.Uint32(resp[12:16]),
			TaRaw:    rawCelsius(int16(binary.LittleEndian.Uint16(resp[16:18]))),
			TaUsed:   rawCelsius(int16(binary.LittleEndian.Uint16(resp[18:20]))),
			Min:      rawCelsius(int16(binary.LittleEndian.Uint16(resp[20:22]))),
			Max:      rawCelsius(int16(binary.LittleEndian.Uint16(resp[22:24]))),
			Center:   rawCelsius(int16(binary.LittleEndian.Uint16(resp[24:26]))),
			Stale:    flags&ThermalFlagStale != 0,
			XFlipped: flags&ThermalFlagXFlipped != 0,
			At:       time.Now(),
		}
		decodeThermalTemps(raw, frame.XFlipped, &frame.Temps)
		return frame, nil
	}
}

func rawCelsius(value int16) float32 {
	if value == thermalNaNRaw {
		return float32(math.NaN())
	}
	return float32(value) * 0.01
}

func decodeThermalTemps(raw []byte, xFlipped bool, temps *[ThermalPixelCount]float32) {
	for row := 0; row < ThermalRows; row++ {
		for col := 0; col < ThermalCols; col++ {
			value := int16(binary.LittleEndian.Uint16(raw[(row*ThermalCols+col)*2:]))
			outCol := col
			if !xFlipped {
				outCol = ThermalCols - 1 - col
			}
			temps[row*ThermalCols+outCol] = rawCelsius(value)
		}
	}
}
