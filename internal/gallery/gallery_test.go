package gallery

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func makeBMP(t *testing.T, width, height int, topDown bool, bpp int, pixels []color.RGBA) []byte {
	t.Helper()
	if len(pixels) != width*height {
		t.Fatalf("像素数量 %d 与尺寸 %dx%d 不匹配", len(pixels), width, height)
	}

	const pixelOffset = 54
	rowSize := (width*bpp + 31) / 32 * 4
	data := make([]byte, pixelOffset+rowSize*height)
	copy(data, "BM")
	binary.LittleEndian.PutUint32(data[2:6], uint32(len(data)))
	binary.LittleEndian.PutUint32(data[10:14], pixelOffset)
	binary.LittleEndian.PutUint32(data[14:18], 40)
	binary.LittleEndian.PutUint32(data[18:22], uint32(int32(width)))
	rawHeight := int32(height)
	if topDown {
		rawHeight = -rawHeight
	}
	binary.LittleEndian.PutUint32(data[22:26], uint32(rawHeight))
	binary.LittleEndian.PutUint16(data[26:28], 1)
	binary.LittleEndian.PutUint16(data[28:30], uint16(bpp))
	binary.LittleEndian.PutUint32(data[34:38], uint32(rowSize*height))

	bytesPerPixel := bpp / 8
	for y := 0; y < height; y++ {
		storedRow := y
		if !topDown {
			storedRow = height - 1 - y
		}
		start := pixelOffset + storedRow*rowSize
		row := data[start : start+rowSize]
		for i := width * bytesPerPixel; i < rowSize; i++ {
			row[i] = 0xAA
		}
		for x := 0; x < width; x++ {
			p := pixels[y*width+x]
			off := x * bytesPerPixel
			row[off] = p.B
			row[off+1] = p.G
			row[off+2] = p.R
			if bytesPerPixel == 4 {
				row[off+3] = p.A
			}
		}
	}
	return data
}

func checkPixel(t *testing.T, img *image.RGBA, x, y int, want color.RGBA) {
	t.Helper()
	got := img.RGBAAt(x, y)
	if got != want {
		t.Fatalf("像素 (%d,%d) = %v，期望 %v", x, y, got, want)
	}
}

func TestDecodeBMP24BottomUpPadding(t *testing.T) {
	pixels := []color.RGBA{
		{R: 255, A: 255}, {G: 255, A: 255}, {B: 255, A: 255},
		{R: 255, G: 255, B: 255, A: 255}, {A: 255}, {R: 10, G: 20, B: 30, A: 255},
	}
	data := makeBMP(t, 3, 2, false, 24, pixels)

	img, err := DecodeBMP(data)
	if err != nil {
		t.Fatalf("DecodeBMP 失败: %v", err)
	}
	if bounds := img.Bounds(); bounds.Dx() != 3 || bounds.Dy() != 2 {
		t.Fatalf("图像尺寸 = %v，期望 3x2", bounds)
	}
	for i, want := range pixels {
		checkPixel(t, img, i%3, i/3, want)
	}
}

func TestDecodeBMP24TopDown(t *testing.T) {
	pixels := []color.RGBA{
		{R: 1, G: 2, B: 3, A: 255}, {R: 4, G: 5, B: 6, A: 255},
		{R: 7, G: 8, B: 9, A: 255}, {R: 10, G: 11, B: 12, A: 255},
	}
	data := makeBMP(t, 2, 2, true, 24, pixels)

	img, err := DecodeBMP(data)
	if err != nil {
		t.Fatalf("DecodeBMP 失败: %v", err)
	}
	for i, want := range pixels {
		checkPixel(t, img, i%2, i/2, want)
	}
}

func TestDecodeBMP32BottomUp(t *testing.T) {
	pixels := []color.RGBA{
		{R: 10, G: 20, B: 30, A: 255}, {R: 40, G: 50, B: 60, A: 255},
		{R: 70, G: 80, B: 90, A: 255}, {R: 100, G: 110, B: 120, A: 255},
	}
	data := makeBMP(t, 2, 2, false, 32, pixels)
	// BI_RGB 的 32 位 BMP 保留字节不是有效 alpha，解码后应视为不透明。
	data[54+3] = 0
	data[54+7] = 7

	img, err := DecodeBMP(data)
	if err != nil {
		t.Fatalf("DecodeBMP 失败: %v", err)
	}
	for i, want := range pixels {
		checkPixel(t, img, i%2, i/2, want)
	}
}

func TestDecodeBMPErrors(t *testing.T) {
	valid := makeBMP(t, 2, 2, false, 24, []color.RGBA{
		{R: 1, A: 255}, {R: 2, A: 255}, {R: 3, A: 255}, {R: 4, A: 255},
	})

	mutate := func(fn func([]byte)) []byte {
		out := append([]byte(nil), valid...)
		fn(out)
		return out
	}

	cases := []struct {
		name string
		data []byte
	}{
		{"空数据", nil},
		{"魔数错误", mutate(func(b []byte) { b[0] = 'X' })},
		{"文件截断", valid[:len(valid)-1]},
		{"偏移越界", mutate(func(b []byte) {
			binary.LittleEndian.PutUint32(b[10:14], uint32(len(b)+4))
		})},
		{"宽度为零", mutate(func(b []byte) {
			binary.LittleEndian.PutUint32(b[18:22], 0)
		})},
		{"高度为零", mutate(func(b []byte) {
			binary.LittleEndian.PutUint32(b[22:26], 0)
		})},
		{"位深不支持", mutate(func(b []byte) {
			binary.LittleEndian.PutUint16(b[28:30], 16)
		})},
		{"压缩方式不支持", mutate(func(b []byte) {
			binary.LittleEndian.PutUint32(b[30:34], 1)
		})},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := DecodeBMP(tc.data); err == nil {
				t.Fatal("期望返回错误，实际为 nil")
			}
		})
	}
}

func TestListFiltersAndSorts(t *testing.T) {
	dir := t.TempDir()
	base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.Local)
	write := func(name string, size int, mod time.Time) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, bytes.Repeat([]byte{1}, size), 0o644); err != nil {
			t.Fatalf("写入 %s 失败: %v", name, err)
		}
		if err := os.Chtimes(path, mod, mod); err != nil {
			t.Fatalf("设置 %s 时间失败: %v", name, err)
		}
	}

	write("IMG_0001.bmp", 10, base)
	write("img_0002.bmp", 20, base.Add(time.Hour))
	write("IMG_0003.BMP", 30, base.Add(2*time.Hour))
	write("notes.txt", 5, base.Add(3*time.Hour))
	if err := os.Mkdir(filepath.Join(dir, "IMG_0004.bmp"), 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}

	lib := NewLibrary(dir)
	if lib.Root() != dir {
		t.Fatalf("Root() = %q，期望 %q", lib.Root(), dir)
	}

	items, err := lib.List()
	if err != nil {
		t.Fatalf("List 失败: %v", err)
	}
	wantNames := []string{"IMG_0003.BMP", "img_0002.bmp", "IMG_0001.bmp"}
	wantSizes := []int64{30, 20, 10}
	wantTimes := []time.Time{base.Add(2 * time.Hour), base.Add(time.Hour), base}
	if len(items) != len(wantNames) {
		t.Fatalf("List 返回 %d 项，期望 %d 项", len(items), len(wantNames))
	}
	for i, want := range wantNames {
		if items[i].Name != want {
			t.Fatalf("第 %d 项名称 = %q，期望 %q", i, items[i].Name, want)
		}
		if items[i].Path != filepath.Join(dir, want) {
			t.Fatalf("第 %d 项路径 = %q", i, items[i].Path)
		}
		if items[i].Size != wantSizes[i] {
			t.Fatalf("第 %d 项大小 = %d，期望 %d", i, items[i].Size, wantSizes[i])
		}
		if items[i].ModTime.Unix() != wantTimes[i].Unix() {
			t.Fatalf("第 %d 项时间 = %v，期望 %v", i, items[i].ModTime, wantTimes[i])
		}
	}

	reloaded, err := lib.Reload()
	if err != nil {
		t.Fatalf("Reload 失败: %v", err)
	}
	if len(reloaded) != len(items) {
		t.Fatalf("Reload 返回 %d 项，期望 %d 项", len(reloaded), len(items))
	}
}

func TestListEmptyAndMissingRoot(t *testing.T) {
	empty := NewLibrary(t.TempDir())
	items, err := empty.List()
	if err != nil {
		t.Fatalf("空目录 List 失败: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("空目录 List 返回 %d 项，期望 0 项", len(items))
	}

	missing := NewLibrary(filepath.Join(t.TempDir(), "missing"))
	if _, err := missing.List(); err == nil {
		t.Fatal("不存在的目录应返回错误")
	}
}

func TestExport(t *testing.T) {
	t.Run("最近邻放大", func(t *testing.T) {
		dir := t.TempDir()
		pixels := []color.RGBA{
			{R: 255, A: 255}, {G: 255, A: 255},
			{B: 255, A: 255}, {R: 255, G: 255, B: 255, A: 255},
		}
		src := filepath.Join(dir, "IMG_0001.bmp")
		if err := os.WriteFile(src, makeBMP(t, 2, 2, false, 24, pixels), 0o644); err != nil {
			t.Fatalf("写入源文件失败: %v", err)
		}

		lib := NewLibrary(dir)
		items, err := lib.List()
		if err != nil || len(items) != 1 {
			t.Fatalf("List 失败或数量不对: items=%d, err=%v", len(items), err)
		}

		dest := filepath.Join(t.TempDir(), "nested", "export.png")
		if err := lib.Export(items[0], dest, 4); err != nil {
			t.Fatalf("Export 失败: %v", err)
		}

		file, err := os.Open(dest)
		if err != nil {
			t.Fatalf("打开导出文件失败: %v", err)
		}
		defer file.Close()
		img, err := png.Decode(file)
		if err != nil {
			t.Fatalf("解码 PNG 失败: %v", err)
		}
		if bounds := img.Bounds(); bounds.Dx() != 8 || bounds.Dy() != 8 {
			t.Fatalf("导出尺寸 = %v，期望 8x8", bounds)
		}
		for y := 0; y < 8; y++ {
			for x := 0; x < 8; x++ {
				want := pixels[(y/4)*2+x/4]
				got := color.RGBAModel.Convert(img.At(x, y)).(color.RGBA)
				if got != want {
					t.Fatalf("导出像素 (%d,%d) = %v，期望 %v", x, y, got, want)
				}
			}
		}

		entries, err := os.ReadDir(filepath.Dir(dest))
		if err != nil {
			t.Fatalf("读取导出目录失败: %v", err)
		}
		if len(entries) != 1 || entries[0].Name() != "export.png" {
			t.Fatalf("导出目录残留文件: %v", entries)
		}
	})

	t.Run("默认放大倍数", func(t *testing.T) {
		dir := t.TempDir()
		src := filepath.Join(dir, "IMG_0001.bmp")
		pixels := []color.RGBA{{R: 12, G: 34, B: 56, A: 255}}
		if err := os.WriteFile(src, makeBMP(t, 1, 1, false, 24, pixels), 0o644); err != nil {
			t.Fatalf("写入源文件失败: %v", err)
		}

		lib := NewLibrary(dir)
		items, err := lib.List()
		if err != nil || len(items) != 1 {
			t.Fatalf("List 失败或数量不对: items=%d, err=%v", len(items), err)
		}

		dest := filepath.Join(t.TempDir(), "export.png")
		if err := lib.Export(items[0], dest, 0); err != nil {
			t.Fatalf("Export 失败: %v", err)
		}
		file, err := os.Open(dest)
		if err != nil {
			t.Fatalf("打开导出文件失败: %v", err)
		}
		defer file.Close()
		img, err := png.Decode(file)
		if err != nil {
			t.Fatalf("解码 PNG 失败: %v", err)
		}
		if bounds := img.Bounds(); bounds.Dx() != 8 || bounds.Dy() != 8 {
			t.Fatalf("默认导出尺寸 = %v，期望 8x8", bounds)
		}
		got := color.RGBAModel.Convert(img.At(7, 7)).(color.RGBA)
		if got != pixels[0] {
			t.Fatalf("默认导出像素 = %v，期望 %v", got, pixels[0])
		}
	})
}

func TestDelete(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "IMG_0001.bmp")
	if err := os.WriteFile(path, []byte("bmp"), 0o644); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}

	lib := NewLibrary(dir)
	items, err := lib.List()
	if err != nil || len(items) != 1 {
		t.Fatalf("List 失败或数量不对: items=%d, err=%v", len(items), err)
	}
	if err := lib.Delete(items[0]); err != nil {
		t.Fatalf("Delete 失败: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("文件仍存在或 Stat 返回异常: %v", err)
	}

	if err := lib.Delete(items[0]); err == nil {
		t.Fatal("删除不存在的文件应返回错误")
	}
}

func writeImageFile(t *testing.T, dir, name string, mod time.Time) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("bmp"), 0o644); err != nil {
		t.Fatalf("写入 %s 失败: %v", name, err)
	}
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatalf("设置 %s 时间失败: %v", name, err)
	}
}

func TestFindDeviceRootEmptyDir(t *testing.T) {
	if _, err := findDeviceRoot(nil); err == nil || !strings.Contains(err.Error(), "未检测到可移动磁盘") {
		t.Fatalf("无盘符时应返回明确错误，实际: %v", err)
	}

	empty := t.TempDir()
	_, err := findDeviceRoot([]string{empty})
	if err == nil || !strings.Contains(err.Error(), "未找到设备 SD 卡") {
		t.Fatalf("空目录应返回未找到错误，实际: %v", err)
	}
}

func TestFindDeviceRootPicksNewest(t *testing.T) {
	rootA := t.TempDir()
	rootB := t.TempDir()
	base := time.Date(2026, 2, 3, 4, 5, 6, 0, time.Local)

	writeImageFile(t, rootA, "IMG_0001.bmp", base)
	writeImageFile(t, rootA, "OTHER.BMP", base.Add(2*time.Hour))
	writeImageFile(t, rootB, "img_0002.bmp", base.Add(time.Hour))

	got, err := findDeviceRoot([]string{rootA, rootB})
	if err != nil {
		t.Fatalf("findDeviceRoot 失败: %v", err)
	}
	if got != rootB {
		t.Fatalf("选中根目录 = %q，期望 %q", got, rootB)
	}
}
