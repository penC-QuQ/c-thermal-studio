package logview

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"c-thermal-studio/internal/serial"
)

const (
	baudRate     = 115200
	vcpVID       = 0xFFE7
	vcpPID       = 0x0721
	maxLineBytes = 8 * 1024
	maxBuffered  = 5000
	timeLayout   = "2006-01-02 15:04:05.000"
)

// Line 是一行带接收时间的串口日志。
type Line struct {
	At   time.Time
	Text string
}

// Info 是供 UI 轮询的日志会话状态快照。
type Info struct {
	Running bool
	Port    string
	Error   string
	Lines   int    // 当前缓冲区行数
	Total   int    // 本次会话累计接收行数
	Seq     uint64 // 每次内容或状态变化自增
	Paused  bool
}

// Session 管理一个 C-thermal 虚拟串口日志会话。
type Session struct {
	mu      sync.Mutex
	buffer  lineBuffer
	port    *serial.Port
	cancel  context.CancelFunc
	done    chan struct{}
	running bool
	paused  bool
	device  string
	errText string
	total   int
	seq     uint64
}

type lineBuffer struct {
	items []Line
	head  int
	size  int
}

// New 创建一个空的日志会话。
func New() *Session {
	s := &Session{}
	s.buffer.items = make([]Line, maxBuffered)
	return s
}

// Start 打开串口并开始后台读取，port 为空时自动定位 C-thermal 虚拟串口。
func (s *Session) Start(port string) error {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return errors.New("日志会话已在运行，请先停止")
	}
	s.mu.Unlock()

	device, err := resolvePort(port)
	if err != nil {
		return err
	}

	p, err := serial.Open(device, baudRate)
	if err != nil {
		return fmt.Errorf("打开串口 %s 失败: %w", device, err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		cancel()
		_ = p.Close()
		return errors.New("日志会话已在运行，请先停止")
	}
	s.port = p
	s.cancel = cancel
	s.done = done
	s.running = true
	s.paused = false
	s.device = device
	s.errText = ""
	s.seq++
	s.mu.Unlock()

	go s.readLoop(ctx, p, device, done)
	return nil
}

// Stop 停止后台读取并关闭串口。
func (s *Session) Stop() {
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return
	}
	cancel := s.cancel
	port := s.port
	done := s.done
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	// 关闭句柄让阻塞中的 Read 立即返回。
	if port != nil {
		_ = port.Close()
	}
	if done != nil {
		<-done
	}
}

// Info 返回当前状态的快照。
func (s *Session) Info() Info {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Info{
		Running: s.running,
		Port:    s.device,
		Error:   s.errText,
		Lines:   s.buffer.size,
		Total:   s.total,
		Seq:     s.seq,
		Paused:  s.paused,
	}
}

// Lines 按时间顺序返回缓冲区副本。
func (s *Session) Lines() []Line {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buffer.snapshot()
}

// Clear 清空当前缓冲区，不清零累计行数。
func (s *Session) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.buffer.clear()
	s.seq++
}

// SetPaused 设置是否暂停入缓冲，暂停期间仍继续读取串口。
func (s *Session) SetPaused(paused bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.paused == paused {
		return
	}
	s.paused = paused
	s.seq++
}

// Export 将当前缓冲区导出为 UTF-8 文本文件，并自动创建父目录。
func (s *Session) Export(path string) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("导出路径不能为空")
	}
	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("创建日志目录失败: %w", err)
		}
	}

	lines := s.Lines()
	file, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("创建日志文件失败: %w", err)
	}

	writer := bufio.NewWriter(file)
	for _, line := range lines {
		if _, err := writer.WriteString(formatLine(line)); err != nil {
			_ = file.Close()
			return fmt.Errorf("写入日志文件失败: %w", err)
		}
	}
	if err := writer.Flush(); err != nil {
		_ = file.Close()
		return fmt.Errorf("写入日志文件失败: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("关闭日志文件失败: %w", err)
	}
	return nil
}

func resolvePort(port string) (string, error) {
	port = strings.TrimSpace(port)
	if port != "" {
		return port, nil
	}

	ports, err := serial.ListPorts()
	if err != nil {
		return "", fmt.Errorf("枚举串口失败: %w", err)
	}
	found, ok := serial.FindVCPPort(ports, vcpVID, vcpPID)
	if !ok {
		return "", errors.New("未找到 C-thermal USB 虚拟串口（VID 0xFFE7 / PID 0x0721），请检查 CDC 驱动是否安装、设备是否已连接")
	}
	return found.Device, nil
}

func (s *Session) readLoop(ctx context.Context, p *serial.Port, device string, done chan struct{}) {
	defer close(done)

	errText := ""
	if err := readLines(ctx, p, s.record); err != nil && ctx.Err() == nil {
		errText = fmt.Sprintf("读取串口 %s 失败: %v", device, err)
	}
	_ = p.Close()

	s.mu.Lock()
	if s.port == p {
		s.running = false
		s.port = nil
		s.cancel = nil
		if errText != "" {
			s.errText = errText
		}
		s.seq++
	}
	s.mu.Unlock()
}

func (s *Session) record(line Line) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.total++
	s.seq++
	if s.paused {
		return
	}
	s.buffer.push(line)
}

func readLines(ctx context.Context, r io.Reader, sink func(Line)) error {
	reader := bufio.NewReader(r)
	for {
		if ctx.Err() != nil {
			return nil
		}

		raw, err := reader.ReadString('\n')
		if raw != "" {
			sink(Line{At: time.Now(), Text: cleanLine(raw)})
		}
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}

func cleanLine(raw string) string {
	raw = strings.TrimSuffix(raw, "\n")
	raw = strings.TrimSuffix(raw, "\r")
	if len(raw) > maxLineBytes {
		raw = raw[:maxLineBytes]
	}
	return raw
}

func formatLine(line Line) string {
	return "[" + line.At.Format(timeLayout) + "] " + line.Text + "\n"
}

func (b *lineBuffer) push(line Line) {
	if len(b.items) == 0 {
		b.items = make([]Line, maxBuffered)
	}
	if b.size < len(b.items) {
		b.items[(b.head+b.size)%len(b.items)] = line
		b.size++
		return
	}
	b.items[b.head] = line
	b.head = (b.head + 1) % len(b.items)
}

func (b *lineBuffer) snapshot() []Line {
	out := make([]Line, b.size)
	for i := range out {
		out[i] = b.items[(b.head+i)%len(b.items)]
	}
	return out
}

func (b *lineBuffer) clear() {
	for i := range b.items {
		b.items[i] = Line{}
	}
	b.head = 0
	b.size = 0
}
