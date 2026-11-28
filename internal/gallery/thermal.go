package gallery

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"math"
)

const (
	PhotoThermalCols = 32
	PhotoThermalRows = 24

	thermalTailMagic          = 0x31485443
	thermalTailVersion        = 1
	thermalTailKind           = 1
	thermalTailSize           = 40
	thermalPayloadSize        = PhotoThermalCols * PhotoThermalRows * 2
	thermalNaNRaw             = -32768
	PhotoThermalFlagStale     = 1 << 0
	PhotoThermalFlagXFlipped  = 1 << 1
	PhotoThermalFlagFrameSkew = 1 << 2
)

// ErrNoThermalTail 表示照片没有附带温度尾部，通常是旧固件保存或拍照时没有有效帧。
var ErrNoThermalTail = errors.New("照片不包含热成像温度数据")

// PhotoThermal 是一张设备热图的逐像素温度与拍摄元数据。
type PhotoThermal struct {
	Width  int
	Height int
	Temps  []float32

	Seq        uint32
	TaRaw      float32
	TaUsed     float32
	ScaleMin   float32
	ScaleMax   float32
	Palette    uint16
	Flags      uint16
	Emissivity float64
	Stale      bool
	XFlipped   bool
	FrameSkew  bool

	Min    float32
	Max    float32
	Mean   float32
	Center float32
	MinX   int
	MinY   int
	MaxX   int
	MaxY   int
	Valid  int
	Total  int
}

// At 返回指定列、行像素的温度，坏点返回 false。
func (t *PhotoThermal) At(x, y int) (float32, bool) {
	if t == nil || x < 0 || x >= t.Width || y < 0 || y >= t.Height {
		return float32(math.NaN()), false
	}
	temp := t.Temps[y*t.Width+x]
	if math.IsNaN(float64(temp)) {
		return temp, false
	}
	return temp, true
}

// ParseThermalPhoto 从设备 BMP 图片中解析追加的 24×32 温度矩阵与尾部元数据。
// 尾部布局以固件 library/image/image.c 的 image_write_tail 为准，像素数据已按显示方向翻转。
func ParseThermalPhoto(data []byte) (*PhotoThermal, error) {
	if len(data) < 2 || data[0] != 'B' || data[1] != 'M' {
		return nil, fmt.Errorf("不是有效的 BMP 文件：缺少 BM 魔数")
	}
	if len(data) < thermalTailSize+thermalPayloadSize {
		return nil, fmt.Errorf("%w：文件仅 %d 字节，温度尾部至少需要 %d 字节",
			ErrNoThermalTail, len(data), thermalTailSize+thermalPayloadSize)
	}

	tail := data[len(data)-thermalTailSize:]
	if binary.LittleEndian.Uint32(tail[0:4]) != thermalTailMagic {
		return nil, ErrNoThermalTail
	}
	if version := binary.LittleEndian.Uint16(tail[4:6]); version != thermalTailVersion {
		return nil, fmt.Errorf("不支持的温度尾部版本: %d（期望 %d）", version, thermalTailVersion)
	}
	if kind := binary.LittleEndian.Uint16(tail[6:8]); kind != thermalTailKind {
		return nil, fmt.Errorf("不支持的温度尾部类型: %d（期望 %d）", kind, thermalTailKind)
	}
	width := int(binary.LittleEndian.Uint16(tail[8:10]))
	height := int(binary.LittleEndian.Uint16(tail[10:12]))
	if width != PhotoThermalCols || height != PhotoThermalRows {
		return nil, fmt.Errorf("温度矩阵分辨率不匹配: %d×%d（期望 %d×%d）",
			width, height, PhotoThermalCols, PhotoThermalRows)
	}
	payloadSize := binary.LittleEndian.Uint32(tail[12:16])
	if payloadSize != thermalPayloadSize {
		return nil, fmt.Errorf("温度矩阵数据长度不匹配: %d（期望 %d）", payloadSize, thermalPayloadSize)
	}

	payloadStart := len(data) - thermalTailSize - thermalPayloadSize
	payload := data[payloadStart : len(data)-thermalTailSize]
	if got, want := crc32.ChecksumIEEE(payload), binary.LittleEndian.Uint32(tail[16:20]); got != want {
		return nil, fmt.Errorf("温度数据校验失败: CRC32 0x%08X（期望 0x%08X）", got, want)
	}

	photo := &PhotoThermal{
		Width:      width,
		Height:     height,
		Temps:      make([]float32, width*height),
		Seq:        binary.LittleEndian.Uint32(tail[20:24]),
		TaRaw:      tailCenti(tail[24:26]),
		TaUsed:     tailCenti(tail[26:28]),
		ScaleMin:   tailCenti(tail[28:30]),
		ScaleMax:   tailCenti(tail[30:32]),
		Palette:    binary.LittleEndian.Uint16(tail[32:34]),
		Flags:      binary.LittleEndian.Uint16(tail[34:36]),
		Emissivity: float64(binary.LittleEndian.Uint16(tail[36:38])) / 1000,
		Total:      width * height,
	}
	photo.Stale = photo.Flags&PhotoThermalFlagStale != 0
	photo.XFlipped = photo.Flags&PhotoThermalFlagXFlipped != 0
	photo.FrameSkew = photo.Flags&PhotoThermalFlagFrameSkew != 0

	for i := range photo.Temps {
		photo.Temps[i] = rawCenti(binary.LittleEndian.Uint16(payload[i*2:]))
	}
	photo.computeStats()
	return photo, nil
}

// LoadThermalPhoto 读取并解析设备热图文件中的逐像素温度。
func LoadThermalPhoto(path string) (*PhotoThermal, error) {
	data, err := readFileRetry(path)
	if err != nil {
		return nil, fmt.Errorf("读取图片文件 %s 失败: %w", path, err)
	}
	photo, err := ParseThermalPhoto(data)
	if err != nil {
		return nil, fmt.Errorf("解析 %s 温度数据失败: %w", path, err)
	}
	return photo, nil
}

func (t *PhotoThermal) computeStats() {
	nan := float32(math.NaN())
	t.Min, t.Max, t.Mean, t.Center = nan, nan, nan, nan
	t.MinX, t.MinY, t.MaxX, t.MaxY = 0, 0, 0, 0
	t.Valid = 0

	min, max := float32(math.Inf(1)), float32(math.Inf(-1))
	sum := float32(0)
	for i, temp := range t.Temps {
		if math.IsNaN(float64(temp)) {
			continue
		}
		x, y := i%t.Width, i/t.Width
		if temp < min {
			min, t.MinX, t.MinY = temp, x, y
		}
		if temp > max {
			max, t.MaxX, t.MaxY = temp, x, y
		}
		sum += temp
		t.Valid++
	}
	if t.Valid > 0 {
		t.Min, t.Max = min, max
		t.Mean = sum / float32(t.Valid)
	}
	if len(t.Temps) > 0 {
		index := ((t.Height-1)/2)*t.Width + (t.Width-1)/2
		// 固件 tcenter 取原始矩阵第 15 列，X 翻转后的 payload 需右移一列才能对上。
		if t.XFlipped && index%t.Width+1 < t.Width {
			index++
		}
		t.Center = t.Temps[index]
	}
}

func rawCenti(value uint16) float32 {
	raw := int16(value)
	if raw == thermalNaNRaw {
		return float32(math.NaN())
	}
	return float32(raw) / 100
}

func tailCenti(raw []byte) float32 {
	return rawCenti(binary.LittleEndian.Uint16(raw))
}
