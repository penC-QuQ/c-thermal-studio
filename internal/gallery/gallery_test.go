package gallery

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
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

func writeBMPItem(t *testing.T, dir, name string, pixels []color.RGBA) Item {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, makeBMP(t, 2, 2, false, 24, pixels), 0o644); err != nil {
		t.Fatalf("写入 %s 失败: %v", name, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("读取 %s 信息失败: %v", name, err)
	}
	return Item{Name: name, Path: path, Size: info.Size(), ModTime: info.ModTime()}
}

func exportTestPixels() []color.RGBA {
	return []color.RGBA{
		{R: 255, A: 255}, {G: 255, A: 255},
		{B: 255, A: 255}, {R: 255, G: 255, B: 255, A: 255},
	}
}

func TestExportManyPNG(t *testing.T) {
	dir := t.TempDir()
	item := writeBMPItem(t, dir, "IMG_0001.bmp", exportTestPixels())
	outDir := filepath.Join(t.TempDir(), "batch")

	var progress [][2]int
	result, err := ExportMany([]Item{item}, ExportOptions{Scale: 4, Format: "png", OutDir: outDir}, func(done, total int) {
		progress = append(progress, [2]int{done, total})
	})
	if err != nil {
		t.Fatalf("ExportMany 失败: %v", err)
	}
	if result.Total != 1 || result.Done != 1 || result.Succeeded != 1 || len(result.Failed) != 0 || result.Canceled {
		t.Fatalf("批量导出结果 = %+v", result)
	}
	if len(progress) != 1 || progress[0] != [2]int{1, 1} {
		t.Fatalf("进度回调 = %v，期望 [[1 1]]", progress)
	}

	dest := filepath.Join(outDir, "IMG_0001.png")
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
	want := exportTestPixels()
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			got := color.RGBAModel.Convert(img.At(x, y)).(color.RGBA)
			expected := want[(y/4)*2+x/4]
			if got != expected {
				t.Fatalf("导出像素 (%d,%d) = %v，期望 %v", x, y, got, expected)
			}
		}
	}
}

func TestExportManyJPGScaleAndName(t *testing.T) {
	dir := t.TempDir()
	item := writeBMPItem(t, dir, "IMG_0002.BMP", exportTestPixels())
	outDir := filepath.Join(t.TempDir(), "jpg")

	result, err := ExportMany([]Item{item}, ExportOptions{Scale: 16, Format: "JPG", OutDir: outDir}, nil)
	if err != nil {
		t.Fatalf("ExportMany 失败: %v", err)
	}
	if result.Succeeded != 1 || len(result.Failed) != 0 {
		t.Fatalf("批量导出结果 = %+v", result)
	}

	dest := filepath.Join(outDir, "IMG_0002.jpg")
	file, err := os.Open(dest)
	if err != nil {
		t.Fatalf("打开导出文件失败: %v", err)
	}
	defer file.Close()
	img, err := jpeg.Decode(file)
	if err != nil {
		t.Fatalf("解码 JPG 失败: %v", err)
	}
	if bounds := img.Bounds(); bounds.Dx() != 32 || bounds.Dy() != 32 {
		t.Fatalf("JPG 尺寸 = %v，期望 32x32", bounds)
	}
	got := color.RGBAModel.Convert(img.At(16, 16)).(color.RGBA)
	if got.R > 200 && got.G > 200 && got.B > 200 {
		return
	}
	t.Fatalf("JPG 中心像素 = %v，期望接近白色", got)
}

func TestExportManyDefaultScale(t *testing.T) {
	dir := t.TempDir()
	item := writeBMPItem(t, dir, "IMG_0003.bmp", exportTestPixels())
	outDir := t.TempDir()

	result, err := ExportMany([]Item{item}, ExportOptions{Format: "png", OutDir: outDir}, nil)
	if err != nil {
		t.Fatalf("ExportMany 失败: %v", err)
	}
	if result.Succeeded != 1 {
		t.Fatalf("批量导出结果 = %+v", result)
	}
	file, err := os.Open(filepath.Join(outDir, "IMG_0003.png"))
	if err != nil {
		t.Fatalf("打开导出文件失败: %v", err)
	}
	defer file.Close()
	img, err := png.Decode(file)
	if err != nil {
		t.Fatalf("解码 PNG 失败: %v", err)
	}
	if bounds := img.Bounds(); bounds.Dx() != 16 || bounds.Dy() != 16 {
		t.Fatalf("默认倍率导出尺寸 = %v，期望 16x16", bounds)
	}
}

func TestExportManyOverwrite(t *testing.T) {
	dir := t.TempDir()
	item := writeBMPItem(t, dir, "IMG_0004.bmp", exportTestPixels())
	outDir := t.TempDir()
	dest := filepath.Join(outDir, "IMG_0004.png")
	sentinel := []byte("existing")
	if err := os.WriteFile(dest, sentinel, 0o644); err != nil {
		t.Fatalf("写入已存在文件失败: %v", err)
	}

	result, err := ExportMany([]Item{item}, ExportOptions{Format: "png", OutDir: outDir}, nil)
	if err != nil {
		t.Fatalf("ExportMany 失败: %v", err)
	}
	if result.Succeeded != 0 || len(result.Failed) != 1 || result.FirstError() == nil {
		t.Fatalf("不覆盖时应失败，结果 = %+v", result)
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("读取目标文件失败: %v", err)
	}
	if !bytes.Equal(got, sentinel) {
		t.Fatalf("不覆盖时目标文件被改写: %q", got)
	}

	result, err = ExportMany([]Item{item}, ExportOptions{Format: "png", OutDir: outDir, Overwrite: true}, nil)
	if err != nil {
		t.Fatalf("覆盖导出失败: %v", err)
	}
	if result.Succeeded != 1 || len(result.Failed) != 0 {
		t.Fatalf("覆盖导出结果 = %+v", result)
	}
	file, err := os.Open(dest)
	if err != nil {
		t.Fatalf("打开目标文件失败: %v", err)
	}
	defer file.Close()
	img, err := png.Decode(file)
	if err != nil {
		t.Fatalf("覆盖后解码 PNG 失败: %v", err)
	}
	if bounds := img.Bounds(); bounds.Dx() != 16 || bounds.Dy() != 16 {
		t.Fatalf("覆盖后尺寸 = %v，期望 16x16", bounds)
	}
}

func TestExportManyPartialFailure(t *testing.T) {
	dir := t.TempDir()
	item := writeBMPItem(t, dir, "IMG_0009.bmp", exportTestPixels())
	missing := Item{Name: "IMG_9999.bmp", Path: filepath.Join(dir, "IMG_9999.bmp")}
	outDir := t.TempDir()

	var lastDone, lastTotal int
	result, err := ExportMany([]Item{missing, item}, ExportOptions{Format: "png", OutDir: outDir}, func(done, total int) {
		lastDone, lastTotal = done, total
	})
	if err != nil {
		t.Fatalf("ExportMany 失败: %v", err)
	}
	if result.Succeeded != 1 || len(result.Failed) != 1 || result.Failed[0].Item.Name != missing.Name {
		t.Fatalf("部分失败结果 = %+v", result)
	}
	if lastDone != 2 || lastTotal != 2 {
		t.Fatalf("最终进度 = %d/%d，期望 2/2", lastDone, lastTotal)
	}
	if _, err := os.Stat(filepath.Join(outDir, item.Name)); err == nil {
		t.Fatalf("成功项应以 png 导出，实际存在 %s", item.Name)
	}
	if _, err := os.Stat(filepath.Join(outDir, "IMG_0009.png")); err != nil {
		t.Fatalf("成功项未导出: %v", err)
	}
}

func TestExportManyValidationAndCancel(t *testing.T) {
	dir := t.TempDir()
	item := writeBMPItem(t, dir, "IMG_0005.bmp", exportTestPixels())

	if _, err := ExportMany([]Item{item}, ExportOptions{Format: "gif", OutDir: t.TempDir()}, nil); err == nil {
		t.Fatal("不支持的格式应返回错误")
	}
	if _, err := ExportMany([]Item{item}, ExportOptions{Format: "png", OutDir: "  "}, nil); err == nil {
		t.Fatal("空导出目录应返回错误")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	outDir := t.TempDir()
	result, err := ExportManyContext(ctx, []Item{item}, ExportOptions{Format: "png", OutDir: outDir}, nil)
	if err != nil {
		t.Fatalf("取消的导出不应返回错误: %v", err)
	}
	if !result.Canceled || result.Succeeded != 0 || result.Done != 0 {
		t.Fatalf("取消结果 = %+v", result)
	}
	entries, err := os.ReadDir(outDir)
	if err != nil {
		t.Fatalf("读取导出目录失败: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("取消后不应产生文件: %v", entries)
	}
}

func TestArchiveMany(t *testing.T) {
	dir := t.TempDir()
	itemA := writeBMPItem(t, dir, "IMG_0006.bmp", exportTestPixels())
	itemB := writeBMPItem(t, dir, "IMG_0007.bmp", []color.RGBA{
		{R: 1, G: 2, B: 3, A: 255}, {R: 4, G: 5, B: 6, A: 255},
		{R: 7, G: 8, B: 9, A: 255}, {R: 10, G: 11, B: 12, A: 255},
	})
	archiveDir := filepath.Join(t.TempDir(), "archive", "20261121-130507")

	var progress [][2]int
	result, err := ArchiveMany([]Item{itemA, itemB}, archiveDir, func(done, total int) {
		progress = append(progress, [2]int{done, total})
	})
	if err != nil {
		t.Fatalf("ArchiveMany 失败: %v", err)
	}
	if result.Succeeded != 2 || result.Done != 2 || len(result.Failed) != 0 {
		t.Fatalf("归档结果 = %+v", result)
	}
	if len(progress) != 2 || progress[1] != [2]int{2, 2} {
		t.Fatalf("归档进度 = %v", progress)
	}

	for _, item := range []Item{itemA, itemB} {
		want, err := os.ReadFile(item.Path)
		if err != nil {
			t.Fatalf("读取源文件失败: %v", err)
		}
		got, err := os.ReadFile(filepath.Join(archiveDir, item.Name))
		if err != nil {
			t.Fatalf("读取归档文件 %s 失败: %v", item.Name, err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("归档文件 %s 内容不一致", item.Name)
		}
	}
}

func TestArchiveManyPartialFailure(t *testing.T) {
	dir := t.TempDir()
	item := writeBMPItem(t, dir, "IMG_0008.bmp", exportTestPixels())
	missing := Item{Name: "IMG_9999.bmp", Path: filepath.Join(dir, "IMG_9999.bmp")}
	archiveDir := t.TempDir()

	result, err := ArchiveMany([]Item{missing, item}, archiveDir, nil)
	if err != nil {
		t.Fatalf("ArchiveMany 失败: %v", err)
	}
	if result.Succeeded != 1 || len(result.Failed) != 1 || result.Failed[0].Item.Name != missing.Name {
		t.Fatalf("部分失败结果 = %+v", result)
	}
	if _, err := os.Stat(filepath.Join(archiveDir, item.Name)); err != nil {
		t.Fatalf("成功项未归档: %v", err)
	}
}

func TestDefaultArchiveDir(t *testing.T) {
	dir, err := DefaultArchiveDir(time.Date(2026, 11, 21, 13, 5, 7, 0, time.Local))
	if err != nil {
		t.Fatalf("DefaultArchiveDir 失败: %v", err)
	}
	want := filepath.Join("Pictures", "C-thermal", "archive", "20261121-130507")
	if !strings.HasSuffix(dir, want) {
		t.Fatalf("归档目录 = %q，期望以 %q 结尾", dir, want)
	}
}
