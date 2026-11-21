package uvc

import (
	"errors"
	"fmt"
	"image"
	"image/color/palette"
	"image/draw"
	"image/gif"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	DefaultRecordFPS      = 10
	DefaultRecordDuration = 30 * time.Second
	DefaultRecordWidth    = 320
	DefaultRecordHeight   = 240
)

var (
	ErrRecordStopped = errors.New("录制已结束")
	ErrRecordLimit   = errors.New("录制已达到帧数或时长上限")
	ErrNoFrames      = errors.New("没有录制到任何帧")
)

// RecordConfig 控制录制帧率、时长与内存帧上限，零值使用默认值。
type RecordConfig struct {
	FPS         int
	MaxDuration time.Duration
	MaxFrames   int
	Width       int
	Height      int
}

func (cfg RecordConfig) normalized() RecordConfig {
	if cfg.FPS <= 0 {
		cfg.FPS = DefaultRecordFPS
	}
	cfg.FPS = min(max(cfg.FPS, 1), 60)
	if cfg.MaxDuration <= 0 {
		cfg.MaxDuration = DefaultRecordDuration
	}
	if cfg.Width <= 0 {
		cfg.Width = DefaultRecordWidth
	}
	if cfg.Height <= 0 {
		cfg.Height = DefaultRecordHeight
	}
	if cfg.Width%2 != 0 {
		cfg.Width++
	}
	if cfg.Height%2 != 0 {
		cfg.Height++
	}
	if cfg.MaxFrames <= 0 {
		frames := int(cfg.MaxDuration / (time.Second / time.Duration(cfg.FPS)))
		if frames < 1 {
			frames = 1
		}
		cfg.MaxFrames = frames
	}
	return cfg
}

// Recorder 是相机页使用的录制器，Write 按帧率节流并执行上限检查。
type Recorder interface {
	Write(img image.Image) error
	Stop() error
	Path() string
	Format() string
	Frames() int
	Elapsed() time.Duration
	LimitReached() bool
}

type recordBase struct {
	path   string
	cfg    RecordConfig
	now    func() time.Time
	start  time.Time
	last   time.Time
	end    time.Time
	count  int
	limit  bool
	closed bool
	stopOK error
	mu     sync.Mutex
}

func newRecordBase(path string, cfg RecordConfig) recordBase {
	return recordBase{path: path, cfg: cfg, now: time.Now, start: time.Now()}
}

func (b *recordBase) Path() string { return b.path }

func (b *recordBase) Frames() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.count
}

func (b *recordBase) Elapsed() time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return b.end.Sub(b.start)
	}
	return b.now().Sub(b.start)
}

func (b *recordBase) LimitReached() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.limit
}

func (b *recordBase) ready(img image.Image) (time.Time, bool, error) {
	if b.closed {
		return time.Time{}, false, ErrRecordStopped
	}
	if b.limit {
		return time.Time{}, false, ErrRecordLimit
	}
	if img == nil || img.Bounds().Empty() {
		return time.Time{}, false, errors.New("录制帧为空")
	}
	now := b.now()
	if elapsed := now.Sub(b.start); elapsed >= b.cfg.MaxDuration {
		b.limit = true
		return time.Time{}, false, ErrRecordLimit
	}
	if !b.last.IsZero() && now.Sub(b.last) < time.Second/time.Duration(b.cfg.FPS) {
		return time.Time{}, false, nil
	}
	return now, true, nil
}

func (b *recordBase) accepted(now time.Time) {
	b.last = now
	b.count++
	if b.count >= b.cfg.MaxFrames {
		b.limit = true
	}
}

// GIFRecorder 在内存中缓存调色板帧，Stop 时写出 GIF 动画。
type GIFRecorder struct {
	recordBase
	frames []*image.Paletted
}

func NewGIFRecorder(path string, cfg RecordConfig) (*GIFRecorder, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("录制输出路径为空")
	}
	return &GIFRecorder{recordBase: newRecordBase(path, cfg.normalized())}, nil
}

func (r *GIFRecorder) Format() string { return "GIF" }

func (r *GIFRecorder) Write(img image.Image) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	now, ok, err := r.ready(img)
	if err != nil || !ok {
		return err
	}
	scaled := ScaleRGBA(img, r.cfg.Width, r.cfg.Height, Nearest)
	frame := image.NewPaletted(scaled.Bounds(), palette.Plan9)
	draw.Draw(frame, frame.Bounds(), scaled, image.Point{}, draw.Src)
	r.frames = append(r.frames, frame)
	r.accepted(now)
	return nil
}

func (r *GIFRecorder) Stop() error {
	r.mu.Lock()
	if r.closed {
		err := r.stopOK
		r.mu.Unlock()
		return err
	}
	r.closed = true
	r.end = r.now()
	frames := r.frames
	r.frames = nil
	delay := max(1, 100/r.cfg.FPS)
	path := r.path
	r.mu.Unlock()

	var err error
	switch {
	case len(frames) == 0:
		err = ErrNoFrames
	default:
		err = writeGIF(path, frames, delay)
	}
	r.mu.Lock()
	r.stopOK = err
	r.mu.Unlock()
	return err
}

func writeGIF(path string, frames []*image.Paletted, delay int) error {
	delays := make([]int, len(frames))
	for i := range delays {
		delays[i] = delay
	}
	file, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("创建 GIF 文件失败：%w", err)
	}
	anim := &gif.GIF{Image: frames, Delay: delays, LoopCount: 0}
	encodeErr := gif.EncodeAll(file, anim)
	closeErr := file.Close()
	if encodeErr != nil {
		return fmt.Errorf("写入 GIF 失败：%w", encodeErr)
	}
	if closeErr != nil {
		return fmt.Errorf("关闭 GIF 文件失败：%w", closeErr)
	}
	return nil
}

// FFmpegRecorder 通过 ffmpeg 把 rawvideo RGBA 帧编码为 H.264 MP4。
type FFmpegRecorder struct {
	recordBase
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stderr *tailBuffer
}

func NewFFmpegRecorder(path string, cfg RecordConfig) (*FFmpegRecorder, error) {
	cfg = cfg.normalized()
	binary, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, fmt.Errorf("未找到 ffmpeg：%w", err)
	}
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("录制输出路径为空")
	}
	args := []string{
		"-hide_banner", "-loglevel", "error", "-y",
		"-f", "rawvideo", "-pix_fmt", "rgba",
		"-s", strconv.Itoa(cfg.Width) + "x" + strconv.Itoa(cfg.Height),
		"-r", strconv.Itoa(cfg.FPS),
		"-i", "pipe:0",
		"-vf", fmt.Sprintf("scale=%d:%d:flags=neighbor", cfg.Width, cfg.Height),
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "23",
		"-pix_fmt", "yuv420p", "-movflags", "+faststart", "-an",
		path,
	}
	cmd := exec.Command(binary, args...)
	hideCommandWindow(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("创建 ffmpeg 输入管道失败：%w", err)
	}
	stderr := &tailBuffer{max: 8 << 10}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("启动 ffmpeg 失败：%w", err)
	}
	return &FFmpegRecorder{
		recordBase: newRecordBase(path, cfg),
		cmd:        cmd,
		stdin:      stdin,
		stderr:     stderr,
	}, nil
}

func (r *FFmpegRecorder) Format() string { return "MP4" }

func (r *FFmpegRecorder) Write(img image.Image) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	now, ok, err := r.ready(img)
	if err != nil || !ok {
		return err
	}
	scaled := ScaleRGBA(img, r.cfg.Width, r.cfg.Height, Nearest)
	if _, err := r.stdin.Write(scaled.Pix); err != nil {
		return r.writeError(err)
	}
	r.accepted(now)
	return nil
}

func (r *FFmpegRecorder) writeError(err error) error {
	if tail := r.stderr.String(); tail != "" {
		return fmt.Errorf("写入 ffmpeg 失败：%w：%s", err, tail)
	}
	return fmt.Errorf("写入 ffmpeg 失败：%w", err)
}

func (r *FFmpegRecorder) Stop() error {
	r.mu.Lock()
	if r.closed {
		err := r.stopOK
		r.mu.Unlock()
		return err
	}
	r.closed = true
	r.end = r.now()
	count := r.count
	stdin := r.stdin
	cmd := r.cmd
	r.mu.Unlock()

	closeErr := stdin.Close()
	waitErr := cmd.Wait()

	var err error
	switch {
	case count == 0:
		err = ErrNoFrames
	case waitErr != nil:
		msg := "ffmpeg 录制失败"
		if tail := r.stderr.String(); tail != "" {
			msg += "：" + tail
		}
		err = fmt.Errorf("%s：%w", msg, waitErr)
	case closeErr != nil:
		err = fmt.Errorf("关闭 ffmpeg 输入管道失败：%w", closeErr)
	}
	r.mu.Lock()
	r.stopOK = err
	r.mu.Unlock()
	return err
}

// FFmpegAvailable 报告 PATH 中是否有 ffmpeg。
func FFmpegAvailable() bool {
	_, err := exec.LookPath("ffmpeg")
	return err == nil
}

// OpenRecorder 打开录制器：目标为 .mp4 且 ffmpeg 可用时用 MP4，否则回退为 GIF。
func OpenRecorder(target string, cfg RecordConfig) (Recorder, error) {
	if strings.TrimSpace(target) == "" {
		return nil, errors.New("录制输出路径为空")
	}
	ext := strings.ToLower(filepath.Ext(target))
	if ext == ".mp4" && FFmpegAvailable() {
		return NewFFmpegRecorder(target, cfg)
	}
	return NewGIFRecorder(gifFallbackPath(target), cfg)
}

func gifFallbackPath(target string) string {
	ext := filepath.Ext(target)
	if strings.EqualFold(ext, ".gif") {
		return target
	}
	return strings.TrimSuffix(target, ext) + ".gif"
}

type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
	max int
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	if len(b.buf) > b.max {
		b.buf = b.buf[len(b.buf)-b.max:]
	}
	return len(p), nil
}

func (b *tailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.TrimSpace(string(b.buf))
}
