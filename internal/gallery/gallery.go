package gallery

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	bmpFileHeaderSize  = 14
	bmpInfoHeaderSize  = 40
	defaultExportScale = 8
)

// Item 描述相册中的一张图片。
type Item struct {
	Name    string
	Path    string
	Size    int64
	ModTime time.Time
}

// Library 管理一个相册根目录。
type Library struct {
	root string
}

// NewLibrary 创建指定根目录的相册库。
func NewLibrary(root string) *Library {
	return &Library{root: root}
}

// Root 返回相册根目录。
func (l *Library) Root() string {
	return l.root
}

// List 列出根目录下的 BMP 图片，按修改时间从新到旧排序。
func (l *Library) List() ([]Item, error) {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			time.Sleep(100 * time.Millisecond)
		}
		items, err := l.listOnce()
		if err == nil {
			return items, nil
		}
		lastErr = err
		if errors.Is(err, os.ErrNotExist) {
			break
		}
	}
	return nil, lastErr
}

func (l *Library) listOnce() ([]Item, error) {
	entries, err := os.ReadDir(l.root)
	if err != nil {
		return nil, fmt.Errorf("读取相册目录 %s 失败: %w", l.root, err)
	}

	items := make([]Item, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".bmp") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return nil, fmt.Errorf("读取相册文件 %s 信息失败: %w", entry.Name(), err)
		}
		items = append(items, Item{
			Name:    entry.Name(),
			Path:    filepath.Join(l.root, entry.Name()),
			Size:    info.Size(),
			ModTime: info.ModTime(),
		})
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].ModTime.Equal(items[j].ModTime) {
			return items[i].Name < items[j].Name
		}
		return items[i].ModTime.After(items[j].ModTime)
	})
	return items, nil
}

// Reload 重新扫描相册目录。
func (l *Library) Reload() ([]Item, error) {
	return l.List()
}

// CandidateRoots 返回所有可移动磁盘的根目录，如 G:\。
func CandidateRoots() []string {
	return candidateRoots()
}

// FindDeviceRoot 查找包含 IMG_*.bmp 且图片最新的可移动磁盘根目录。
func FindDeviceRoot() (string, error) {
	return findDeviceRoot(CandidateRoots())
}

func findDeviceRoot(roots []string) (string, error) {
	if len(roots) == 0 {
		return "", fmt.Errorf("未找到设备 SD 卡：未检测到可移动磁盘")
	}

	var (
		bestRoot string
		bestTime time.Time
	)
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() || !isDeviceImage(entry.Name()) {
				continue
			}
			info, err := entry.Info()
			if err != nil {
				continue
			}
			if bestRoot == "" || info.ModTime().After(bestTime) {
				bestRoot = root
				bestTime = info.ModTime()
			}
		}
	}

	if bestRoot == "" {
		return "", fmt.Errorf("未找到设备 SD 卡：可移动磁盘中没有 IMG_*.bmp 相册文件")
	}
	return bestRoot, nil
}

func isDeviceImage(name string) bool {
	if !strings.EqualFold(filepath.Ext(name), ".bmp") {
		return false
	}
	return len(name) >= 4 && strings.EqualFold(name[:4], "IMG_")
}

func readFileRetry(path string) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			time.Sleep(100 * time.Millisecond)
		}
		data, err := os.ReadFile(path)
		if err == nil {
			return data, nil
		}
		lastErr = err
		if errors.Is(err, os.ErrNotExist) {
			break
		}
	}
	return nil, lastErr
}

// DecodeBMP 解码 BI_RGB 的 24/32 位 BMP，支持正负高度与行对齐填充。
func DecodeBMP(data []byte) (*image.RGBA, error) {
	if len(data) < bmpFileHeaderSize {
		return nil, fmt.Errorf("BMP 数据过短（%d 字节），无法读取文件头", len(data))
	}
	if string(data[:2]) != "BM" {
		return nil, fmt.Errorf("不是有效的 BMP 文件：缺少 BM 魔数")
	}
	if len(data) < bmpFileHeaderSize+4 {
		return nil, fmt.Errorf("BMP 数据过短（%d 字节），无法读取信息头长度", len(data))
	}

	infoSize := int64(binary.LittleEndian.Uint32(data[14:18]))
	if infoSize < bmpInfoHeaderSize {
		return nil, fmt.Errorf("不支持的 BMP 信息头大小: %d", infoSize)
	}
	if int64(len(data)) < bmpFileHeaderSize+infoSize {
		return nil, fmt.Errorf("BMP 信息头不完整：声明 %d 字节，实际仅 %d 字节", infoSize, len(data)-bmpFileHeaderSize)
	}

	if fileSize := int64(binary.LittleEndian.Uint32(data[2:6])); fileSize > int64(len(data)) {
		return nil, fmt.Errorf("BMP 文件被截断：文件头声明 %d 字节，实际 %d 字节", fileSize, len(data))
	}

	pixelOffset := int64(binary.LittleEndian.Uint32(data[10:14]))
	if pixelOffset < bmpFileHeaderSize+infoSize {
		return nil, fmt.Errorf("BMP 像素数据偏移无效: %d", pixelOffset)
	}
	if pixelOffset > int64(len(data)) {
		return nil, fmt.Errorf("BMP 像素数据偏移 %d 超出文件长度 %d", pixelOffset, len(data))
	}

	width := int64(int32(binary.LittleEndian.Uint32(data[18:22])))
	rawHeight := int64(int32(binary.LittleEndian.Uint32(data[22:26])))
	planes := binary.LittleEndian.Uint16(data[26:28])
	bpp := binary.LittleEndian.Uint16(data[28:30])
	compression := binary.LittleEndian.Uint32(data[30:34])

	if width <= 0 {
		return nil, fmt.Errorf("BMP 宽度无效: %d", width)
	}
	if rawHeight == 0 {
		return nil, fmt.Errorf("BMP 高度无效: 0")
	}
	if planes != 1 {
		return nil, fmt.Errorf("不支持的 BMP 平面数: %d", planes)
	}
	if bpp != 24 && bpp != 32 {
		return nil, fmt.Errorf("不支持的 BMP 位深: %d（仅支持 24/32 位）", bpp)
	}
	if compression != 0 {
		return nil, fmt.Errorf("不支持的 BMP 压缩方式: %d（仅支持 BI_RGB）", compression)
	}

	topDown := rawHeight < 0
	height := rawHeight
	if topDown {
		height = -height
	}

	rowSize := ((width*int64(bpp) + 31) / 32) * 4
	available := int64(len(data)) - pixelOffset
	if rowSize <= 0 || height > available/rowSize {
		return nil, fmt.Errorf("BMP 像素数据不足：宽 %d、高 %d、每行 %d 字节，可用 %d 字节", width, height, rowSize, available)
	}

	img := image.NewRGBA(image.Rect(0, 0, int(width), int(height)))
	bytesPerPixel := int(bpp / 8)
	for y := 0; y < int(height); y++ {
		srcRow := y
		if !topDown {
			srcRow = int(height) - 1 - y
		}
		src := data[pixelOffset+int64(srcRow)*rowSize:]
		dst := img.Pix[y*img.Stride:]
		for x := 0; x < int(width); x++ {
			s := src[x*bytesPerPixel:]
			d := dst[x*4:]
			d[0] = s[2]
			d[1] = s[1]
			d[2] = s[0]
			d[3] = 255
		}
	}
	return img, nil
}

// LoadImage 读取并解码 BMP 图片。
func LoadImage(path string) (*image.RGBA, error) {
	data, err := readFileRetry(path)
	if err != nil {
		return nil, fmt.Errorf("读取图片文件 %s 失败: %w", path, err)
	}
	img, err := DecodeBMP(data)
	if err != nil {
		return nil, fmt.Errorf("解码图片文件 %s 失败: %w", path, err)
	}
	return img, nil
}

// ExportOptions 控制批量导出的格式、倍率与目标目录。
type ExportOptions struct {
	Scale     int
	Format    string
	OutDir    string
	Overwrite bool
}

// FileError 记录批量操作中单个文件的失败原因。
type FileError struct {
	Item Item
	Err  error
}

func (e FileError) Error() string {
	return fmt.Sprintf("%s: %v", e.Item.Name, e.Err)
}

// BatchResult 是批量导出或归档的结果。
type BatchResult struct {
	Total     int
	Done      int
	Succeeded int
	Failed    []FileError
	Canceled  bool
}

// FirstError 返回第一个失败原因，没有失败时返回 nil。
func (r BatchResult) FirstError() error {
	if len(r.Failed) == 0 {
		return nil
	}
	return r.Failed[0].Err
}

// Export 将图片按最近邻放大后导出为 PNG。
func (l *Library) Export(item Item, dest string, scale int) error {
	if scale <= 0 {
		scale = defaultExportScale
	}

	img, err := LoadImage(item.Path)
	if err != nil {
		return err
	}
	return writeEncodedImage(dest, "png", scaleNearest(img, scale), true)
}

// ExportMany 将多张图片按最近邻放大后导出到 opts.OutDir，逐个汇报进度。
func ExportMany(items []Item, opts ExportOptions, progress func(done, total int)) (BatchResult, error) {
	return ExportManyContext(context.Background(), items, opts, progress)
}

// ExportManyContext 是带取消的 ExportMany，ctx 取消后跳过剩余图片并返回已完成的进度。
func ExportManyContext(ctx context.Context, items []Item, opts ExportOptions, progress func(done, total int)) (BatchResult, error) {
	format, err := normalizeExportFormat(opts.Format)
	if err != nil {
		return BatchResult{Total: len(items)}, err
	}
	if strings.TrimSpace(opts.OutDir) == "" {
		return BatchResult{Total: len(items)}, fmt.Errorf("未指定导出目录")
	}
	if opts.Scale <= 0 {
		opts.Scale = defaultExportScale
	}
	if err := os.MkdirAll(opts.OutDir, 0o755); err != nil {
		return BatchResult{Total: len(items)}, fmt.Errorf("创建导出目录 %s 失败: %w", opts.OutDir, err)
	}

	result := BatchResult{Total: len(items)}
	for _, item := range items {
		if ctx.Err() != nil {
			result.Canceled = true
			return result, nil
		}

		err := exportOne(item, opts.OutDir, format, opts.Scale, opts.Overwrite)
		if err != nil {
			result.Failed = append(result.Failed, FileError{Item: item, Err: err})
		} else {
			result.Succeeded++
		}
		result.Done++
		if progress != nil {
			progress(result.Done, result.Total)
		}
	}
	return result, nil
}

func exportOne(item Item, outDir, format string, scale int, overwrite bool) error {
	img, err := LoadImage(item.Path)
	if err != nil {
		return err
	}
	dest := filepath.Join(outDir, exportName(item.Name, format))
	return writeEncodedImage(dest, format, scaleNearest(img, scale), overwrite)
}

func normalizeExportFormat(format string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", "png":
		return "png", nil
	case "jpg", "jpeg":
		return "jpg", nil
	default:
		return "", fmt.Errorf("不支持的导出格式 %q（仅支持 png / jpg）", format)
	}
}

func exportName(name, format string) string {
	return strings.TrimSuffix(name, filepath.Ext(name)) + "." + format
}

func scaleNearest(img *image.RGBA, scale int) *image.RGBA {
	if scale <= 0 {
		scale = defaultExportScale
	}
	srcW, srcH := img.Bounds().Dx(), img.Bounds().Dy()
	dstW, dstH := srcW*scale, srcH*scale
	scaled := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	for y := 0; y < dstH; y++ {
		srcRow := img.Pix[(y/scale)*img.Stride:]
		dstRow := scaled.Pix[y*scaled.Stride:]
		for x := 0; x < dstW; x++ {
			s := srcRow[(x/scale)*4:]
			d := dstRow[x*4:]
			d[0], d[1], d[2], d[3] = s[0], s[1], s[2], s[3]
		}
	}
	return scaled
}

// writeEncodedImage 先写临时文件再提交，覆盖时先移除目标以兼容 Windows 的 os.Rename。
func writeEncodedImage(dest, format string, img image.Image, overwrite bool) error {
	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建导出目录 %s 失败: %w", dir, err)
	}
	if !overwrite {
		if _, err := os.Stat(dest); err == nil {
			return fmt.Errorf("目标文件已存在: %s", dest)
		} else if !os.IsNotExist(err) {
			return fmt.Errorf("检查目标文件 %s 失败: %w", dest, err)
		}
	}

	tmp, err := os.CreateTemp(dir, ".gallery-*.tmp")
	if err != nil {
		return fmt.Errorf("创建导出临时文件失败: %w", err)
	}
	tmpName := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			tmp.Close()
			os.Remove(tmpName)
		}
	}()

	switch format {
	case "png":
		encoder := png.Encoder{CompressionLevel: png.BestSpeed}
		err = encoder.Encode(tmp, img)
	case "jpg":
		err = jpeg.Encode(tmp, img, &jpeg.Options{Quality: 95})
	default:
		err = fmt.Errorf("不支持的导出格式 %q", format)
	}
	if err != nil {
		return fmt.Errorf("编码 %s 失败: %w", strings.ToUpper(format), err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("写入导出文件失败: %w", err)
	}

	if overwrite {
		if err := os.Remove(dest); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("覆盖目标文件 %s 失败: %w", dest, err)
		}
	}
	if err := os.Rename(tmpName, dest); err != nil {
		return fmt.Errorf("保存导出文件 %s 失败: %w", dest, err)
	}
	committed = true
	return nil
}

// DefaultArchiveDir 返回 图片\C-thermal\archive\<yyyyMMdd-HHmmss> 归档目录。
func DefaultArchiveDir(t time.Time) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("获取用户目录失败: %w", err)
	}
	if home == "" {
		return "", fmt.Errorf("获取用户目录失败: 用户目录为空")
	}
	return filepath.Join(home, "Pictures", "C-thermal", "archive", t.Format("20060102-150405")), nil
}

// ArchiveMany 将原始 BMP 文件复制到 outDir，保留文件名并逐张汇报进度。
func ArchiveMany(items []Item, outDir string, progress func(done, total int)) (BatchResult, error) {
	return ArchiveManyContext(context.Background(), items, outDir, progress)
}

// ArchiveManyContext 是带取消的 ArchiveMany。
func ArchiveManyContext(ctx context.Context, items []Item, outDir string, progress func(done, total int)) (BatchResult, error) {
	if strings.TrimSpace(outDir) == "" {
		return BatchResult{Total: len(items)}, fmt.Errorf("未指定归档目录")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return BatchResult{Total: len(items)}, fmt.Errorf("创建归档目录 %s 失败: %w", outDir, err)
	}

	result := BatchResult{Total: len(items)}
	for _, item := range items {
		if ctx.Err() != nil {
			result.Canceled = true
			return result, nil
		}

		err := copyFile(item.Path, filepath.Join(outDir, item.Name))
		if err != nil {
			result.Failed = append(result.Failed, FileError{Item: item, Err: err})
		} else {
			result.Succeeded++
		}
		result.Done++
		if progress != nil {
			progress(result.Done, result.Total)
		}
	}
	return result, nil
}

func copyFile(src, dst string) error {
	if strings.EqualFold(filepath.Clean(src), filepath.Clean(dst)) {
		return fmt.Errorf("源文件与归档目标相同: %s", src)
	}
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("读取源文件 %s 失败: %w", src, err)
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("创建归档文件 %s 失败: %w", dst, err)
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(dst)
		return fmt.Errorf("复制 %s 到 %s 失败: %w", src, dst, err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("写入归档文件 %s 失败: %w", dst, err)
	}
	return nil
}

// Delete 删除相册中的指定文件。
func (l *Library) Delete(item Item) error {
	if err := os.Remove(item.Path); err != nil {
		return fmt.Errorf("删除相册文件 %s 失败: %w", item.Name, err)
	}
	return nil
}
