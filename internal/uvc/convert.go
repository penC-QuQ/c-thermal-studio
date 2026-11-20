//go:build windows

package uvc

import (
	"fmt"
	"image"
)

func convertFrame(pixFmt pixelFormat, data []byte, width, height int) (*image.RGBA, error) {
	if width <= 0 || height <= 0 {
		return nil, fmt.Errorf("UVC 帧尺寸无效：%d × %d", width, height)
	}
	switch pixFmt {
	case pixelYUY2:
		return convertYUY2(data, width, height)
	case pixelNV12:
		return convertNV12(data, width, height)
	case pixelRGB32:
		return convertRGB32(data, width, height)
	default:
		return nil, fmt.Errorf("不支持的 UVC 像素格式：%d", pixFmt)
	}
}

func convertYUY2(data []byte, width, height int) (*image.RGBA, error) {
	rowBytes := width * 2
	if len(data) < rowBytes*height {
		return nil, fmt.Errorf("YUY2 帧数据不足：需要 %d 字节，实际 %d 字节", rowBytes*height, len(data))
	}
	stride := rowBytes
	if len(data)%height == 0 {
		if s := len(data) / height; s >= rowBytes {
			stride = s
		}
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		row := data[y*stride:]
		dst := img.Pix[y*img.Stride:]
		for x := 0; x+1 < width; x += 2 {
			i := x * 2
			if i+3 >= len(row) {
				break
			}
			y0 := int(row[i])
			u := int(row[i+1])
			y1 := int(row[i+2])
			v := int(row[i+3])
			r, g, b := yuvToRGB(y0, u, v)
			p := x * 4
			dst[p], dst[p+1], dst[p+2], dst[p+3] = r, g, b, 255
			r, g, b = yuvToRGB(y1, u, v)
			p += 4
			dst[p], dst[p+1], dst[p+2], dst[p+3] = r, g, b, 255
		}
	}
	return img, nil
}

func convertNV12(data []byte, width, height int) (*image.RGBA, error) {
	uvHeight := (height + 1) / 2
	rows := height + uvHeight
	stride := width
	if len(data)%rows == 0 {
		if s := len(data) / rows; s >= width {
			stride = s
		}
	}
	if len(data) < stride*rows {
		return nil, fmt.Errorf("NV12 帧数据不足：需要 %d 字节，实际 %d 字节", stride*rows, len(data))
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		yRow := data[y*stride:]
		uvRow := data[(height+y/2)*stride:]
		dst := img.Pix[y*img.Stride:]
		for x := 0; x < width; x++ {
			uv := (x / 2) * 2
			if x >= len(yRow) || uv+1 >= len(uvRow) {
				break
			}
			r, g, b := yuvToRGB(int(yRow[x]), int(uvRow[uv]), int(uvRow[uv+1]))
			p := x * 4
			dst[p], dst[p+1], dst[p+2], dst[p+3] = r, g, b, 255
		}
	}
	return img, nil
}

func convertRGB32(data []byte, width, height int) (*image.RGBA, error) {
	rowBytes := width * 4
	if len(data) < rowBytes*height {
		return nil, fmt.Errorf("RGB32 帧数据不足：需要 %d 字节，实际 %d 字节", rowBytes*height, len(data))
	}
	stride := rowBytes
	if len(data)%height == 0 {
		if s := len(data) / height; s >= rowBytes {
			stride = s
		}
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		row := data[y*stride:]
		dst := img.Pix[y*img.Stride:]
		for x := 0; x < width; x++ {
			i := x * 4
			if i+3 >= len(row) {
				break
			}
			b := row[i]
			g := row[i+1]
			r := row[i+2]
			p := x * 4
			dst[p], dst[p+1], dst[p+2], dst[p+3] = r, g, b, 255
		}
	}
	return img, nil
}

func yuvToRGB(y, u, v int) (uint8, uint8, uint8) {
	c := y - 16
	d := u - 128
	e := v - 128
	r := (298*c + 409*e + 128) >> 8
	g := (298*c - 100*d - 208*e + 128) >> 8
	b := (298*c + 516*d + 128) >> 8
	return clamp8(r), clamp8(g), clamp8(b)
}

func clamp8(v int) uint8 {
	switch {
	case v < 0:
		return 0
	case v > 255:
		return 255
	default:
		return uint8(v)
	}
}
