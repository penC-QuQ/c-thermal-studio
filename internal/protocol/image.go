package protocol

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"os"
)

// DecodeRGB565BEToRGBA 把大端 RGB565 帧缓冲转换为 320×240 RGBA 图像。
func DecodeRGB565BEToRGBA(raw []byte) (*image.RGBA, error) {
	if len(raw) < ScreenRawBytes {
		return nil, fmt.Errorf("屏幕数据长度不足: %d < %d", len(raw), ScreenRawBytes)
	}

	img := image.NewRGBA(image.Rect(0, 0, ScreenWidth, ScreenHeight))
	for i := 0; i < ScreenWidth*ScreenHeight; i++ {
		value := binary.BigEndian.Uint16(raw[i*2 : i*2+2])
		offset := i * 4
		img.Pix[offset] = uint8((uint32(value>>11&0x1F) * 255) / 31)
		img.Pix[offset+1] = uint8((uint32(value>>5&0x3F) * 255) / 63)
		img.Pix[offset+2] = uint8((uint32(value&0x1F) * 255) / 31)
		img.Pix[offset+3] = 255
	}
	return img, nil
}

// GetScreenImage 抓取设备屏幕并转换为 RGBA 图像。
func (c *Client) GetScreenImage(ctx context.Context) (*image.RGBA, error) {
	raw, err := c.GetScreenRaw(ctx, 3)
	if err != nil {
		return nil, err
	}
	return DecodeRGB565BEToRGBA(raw)
}

// SaveScreenshotPNG 抓取设备屏幕并保存为 PNG 文件。
func (c *Client) SaveScreenshotPNG(ctx context.Context, path string) error {
	img, err := c.GetScreenImage(ctx)
	if err != nil {
		return err
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return fmt.Errorf("编码 PNG 失败: %w", err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		return fmt.Errorf("保存截图失败: %w", err)
	}
	return nil
}
