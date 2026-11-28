package gallery

import (
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func thermalBMP(t *testing.T) []byte {
	t.Helper()
	pixels := make([]color.RGBA, PhotoThermalCols*PhotoThermalRows)
	for i := range pixels {
		pixels[i] = color.RGBA{R: uint8(i), G: uint8(i * 2), B: uint8(i * 3), A: 255}
	}
	return makeBMP(t, PhotoThermalCols, PhotoThermalRows, false, 24, pixels)
}

func appendThermalTail(bmp []byte, temps []int16, mutate func(payload, tail []byte)) []byte {
	payload := make([]byte, thermalPayloadSize)
	for i := 0; i < PhotoThermalCols*PhotoThermalRows; i++ {
		value := int16(2000 + i)
		if len(temps) == PhotoThermalCols*PhotoThermalRows {
			value = temps[i]
		}
		binary.LittleEndian.PutUint16(payload[i*2:], uint16(value))
	}

	tail := make([]byte, thermalTailSize)
	binary.LittleEndian.PutUint32(tail[0:4], thermalTailMagic)
	binary.LittleEndian.PutUint16(tail[4:6], thermalTailVersion)
	binary.LittleEndian.PutUint16(tail[6:8], thermalTailKind)
	binary.LittleEndian.PutUint16(tail[8:10], PhotoThermalCols)
	binary.LittleEndian.PutUint16(tail[10:12], PhotoThermalRows)
	binary.LittleEndian.PutUint32(tail[12:16], thermalPayloadSize)
	binary.LittleEndian.PutUint32(tail[16:20], crc32.ChecksumIEEE(payload))
	binary.LittleEndian.PutUint32(tail[20:24], 42)
	putInt16 := func(offset int, value int16) {
		binary.LittleEndian.PutUint16(tail[offset:offset+2], uint16(value))
	}
	putInt16(24, 2534)
	putInt16(26, -100)
	putInt16(28, 2000)
	putInt16(30, 3000)
	binary.LittleEndian.PutUint16(tail[32:34], 2)
	binary.LittleEndian.PutUint16(tail[34:36], PhotoThermalFlagStale|PhotoThermalFlagXFlipped|PhotoThermalFlagFrameSkew)
	binary.LittleEndian.PutUint16(tail[36:38], 950)
	if mutate != nil {
		mutate(payload, tail)
	}

	out := make([]byte, 0, len(bmp)+len(payload)+len(tail))
	out = append(out, bmp...)
	out = append(out, payload...)
	out = append(out, tail...)
	return out
}

func TestParseThermalPhoto(t *testing.T) {
	data := appendThermalTail(thermalBMP(t), nil, nil)

	photo, err := ParseThermalPhoto(data)
	if err != nil {
		t.Fatalf("ParseThermalPhoto 失败: %v", err)
	}
	if photo.Width != PhotoThermalCols || photo.Height != PhotoThermalRows {
		t.Fatalf("分辨率 = %d×%d，期望 %d×%d",
			photo.Width, photo.Height, PhotoThermalCols, PhotoThermalRows)
	}
	if photo.Seq != 42 {
		t.Fatalf("帧序号 = %d，期望 42", photo.Seq)
	}
	if math.Abs(float64(photo.TaRaw-25.34)) > 1e-4 ||
		math.Abs(float64(photo.TaUsed+1.0)) > 1e-4 ||
		math.Abs(float64(photo.ScaleMin-20.0)) > 1e-4 ||
		math.Abs(float64(photo.ScaleMax-30.0)) > 1e-4 {
		t.Fatalf("温度统计解析错误: taRaw=%v taUsed=%v scaleMin=%v scaleMax=%v",
			photo.TaRaw, photo.TaUsed, photo.ScaleMin, photo.ScaleMax)
	}
	if photo.Palette != 2 || !photo.Stale || !photo.XFlipped || !photo.FrameSkew {
		t.Fatalf("尾部元数据解析错误: palette=%d stale=%v xflipped=%v skew=%v",
			photo.Palette, photo.Stale, photo.XFlipped, photo.FrameSkew)
	}
	if math.Abs(photo.Emissivity-0.95) > 1e-9 {
		t.Fatalf("发射率 = %v，期望 0.95", photo.Emissivity)
	}

	if temp, ok := photo.At(0, 0); !ok || math.Abs(float64(temp-20.0)) > 1e-4 {
		t.Fatalf("像素(0,0) = %v, ok=%v，期望 20.00", temp, ok)
	}
	if temp, ok := photo.At(31, 23); !ok || math.Abs(float64(temp-27.67)) > 1e-4 {
		t.Fatalf("像素(31,23) = %v, ok=%v，期望 27.67", temp, ok)
	}
	if _, ok := photo.At(32, 0); ok {
		t.Fatal("越界像素应返回 false")
	}

	if photo.Valid != PhotoThermalCols*PhotoThermalRows {
		t.Fatalf("有效像素 = %d，期望 %d", photo.Valid, PhotoThermalCols*PhotoThermalRows)
	}
	if math.Abs(float64(photo.Min-20.0)) > 1e-4 || photo.MinX != 0 || photo.MinY != 0 {
		t.Fatalf("最低温度 = %v @(%d,%d)，期望 20.00 @(0,0)", photo.Min, photo.MinX, photo.MinY)
	}
	if math.Abs(float64(photo.Max-27.67)) > 1e-4 || photo.MaxX != 31 || photo.MaxY != 23 {
		t.Fatalf("最高温度 = %v @(%d,%d)，期望 27.67 @(31,23)", photo.Max, photo.MaxX, photo.MaxY)
	}
	if math.Abs(float64(photo.Center-23.68)) > 1e-4 {
		t.Fatalf("中心温度 = %v，期望 23.68", photo.Center)
	}
	if photo.Mean < 23.8 || photo.Mean > 23.9 {
		t.Fatalf("平均温度 = %v，期望约 23.835", photo.Mean)
	}
}

func TestParseThermalPhotoNaN(t *testing.T) {
	temps := make([]int16, PhotoThermalCols*PhotoThermalRows)
	for i := range temps {
		temps[i] = int16(3000 + i)
	}
	temps[368] = thermalNaNRaw
	data := appendThermalTail(thermalBMP(t), temps, nil)

	photo, err := ParseThermalPhoto(data)
	if err != nil {
		t.Fatalf("ParseThermalPhoto 失败: %v", err)
	}
	if _, ok := photo.At(16, 11); ok {
		t.Fatal("0x8000 应解析为坏点")
	}
	if photo.Valid != len(temps)-1 {
		t.Fatalf("有效像素 = %d，期望 %d", photo.Valid, len(temps)-1)
	}
	if !math.IsNaN(float64(photo.Center)) {
		t.Fatalf("中心坏点应返回 NaN，实际 %v", photo.Center)
	}
}

func TestParseThermalPhotoNoTail(t *testing.T) {
	_, err := ParseThermalPhoto(thermalBMP(t))
	if !errors.Is(err, ErrNoThermalTail) {
		t.Fatalf("无尾部图片错误 = %v，期望 ErrNoThermalTail", err)
	}

	_, err = ParseThermalPhoto([]byte("BM"))
	if !errors.Is(err, ErrNoThermalTail) {
		t.Fatalf("过短图片错误 = %v，期望 ErrNoThermalTail", err)
	}
}

func TestParseThermalPhotoCorruptTail(t *testing.T) {
	t.Run("CRC 校验失败", func(t *testing.T) {
		data := appendThermalTail(thermalBMP(t), nil, func(payload, tail []byte) {
			payload[0] ^= 0xFF
		})
		_, err := ParseThermalPhoto(data)
		if err == nil || !strings.Contains(err.Error(), "CRC32") {
			t.Fatalf("损坏尾部错误 = %v，期望 CRC32 校验失败", err)
		}
	})

	t.Run("版本不支持", func(t *testing.T) {
		data := appendThermalTail(thermalBMP(t), nil, func(_, tail []byte) {
			binary.LittleEndian.PutUint16(tail[4:6], 2)
		})
		_, err := ParseThermalPhoto(data)
		if err == nil || !strings.Contains(err.Error(), "版本") {
			t.Fatalf("版本错误 = %v，期望版本不匹配", err)
		}
	})

	t.Run("分辨率不匹配", func(t *testing.T) {
		data := appendThermalTail(thermalBMP(t), nil, func(_, tail []byte) {
			binary.LittleEndian.PutUint16(tail[8:10], 16)
		})
		_, err := ParseThermalPhoto(data)
		if err == nil || !strings.Contains(err.Error(), "分辨率") {
			t.Fatalf("分辨率错误 = %v，期望分辨率不匹配", err)
		}
	})

	t.Run("数据长度不匹配", func(t *testing.T) {
		data := appendThermalTail(thermalBMP(t), nil, func(_, tail []byte) {
			binary.LittleEndian.PutUint32(tail[12:16], 1024)
		})
		_, err := ParseThermalPhoto(data)
		if err == nil || !strings.Contains(err.Error(), "长度") {
			t.Fatalf("长度错误 = %v，期望长度不匹配", err)
		}
	})
}

func TestLoadThermalPhoto(t *testing.T) {
	path := filepath.Join(t.TempDir(), "IMG_20260101_120000.bmp")
	if err := os.WriteFile(path, appendThermalTail(thermalBMP(t), nil, nil), 0o644); err != nil {
		t.Fatalf("写入测试图片失败: %v", err)
	}

	photo, err := LoadThermalPhoto(path)
	if err != nil {
		t.Fatalf("LoadThermalPhoto 失败: %v", err)
	}
	if temp, ok := photo.At(1, 0); !ok || math.Abs(float64(temp-20.01)) > 1e-4 {
		t.Fatalf("像素(1,0) = %v, ok=%v，期望 20.01", temp, ok)
	}
}

func TestLoadImageIgnoresThermalTail(t *testing.T) {
	path := filepath.Join(t.TempDir(), "IMG_20260101_120001.bmp")
	if err := os.WriteFile(path, appendThermalTail(thermalBMP(t), nil, nil), 0o644); err != nil {
		t.Fatalf("写入测试图片失败: %v", err)
	}

	img, err := LoadImage(path)
	if err != nil {
		t.Fatalf("追加温度尾部后 LoadImage 失败: %v", err)
	}
	if img.Bounds().Dx() != PhotoThermalCols || img.Bounds().Dy() != PhotoThermalRows {
		t.Fatalf("图像尺寸 = %v，期望 32×24", img.Bounds())
	}
}
