package flashjob

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"c-thermal-studio/internal/protocol"
	"c-thermal-studio/internal/uf2"
)

const (
	maxLogLines   = 400
	logTimeLayout = "15:04:05"
)

// State 表示升级作业的状态。
type State int

const (
	Idle State = iota
	Converting
	Flashing
	Done
	Failed
	Canceled
)

// Snapshot 是升级作业当前状态的副本。
type Snapshot struct {
	State        State
	File         string
	Log          []string
	Error        string
	Version      string
	Seq          uint64
	BytesWritten int64
	Total        int64
	Stopping     bool
}

type flashFunc func(context.Context, string, uf2.FlashOptions) (protocol.DeviceInfo, error)

type run struct {
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
	file   string
	bin    bool
	flash  flashFunc

	canceled    bool
	tempDir     string
	cleanupOnce sync.Once
}

// Job 是可后台执行并轮询进度的 UF2 升级作业。
type Job struct {
	mu           sync.Mutex
	state        State
	file         string
	logs         []string
	errMsg       string
	version      string
	seq          uint64
	bytesWritten int64
	total        int64
	active       *run
	flash        flashFunc
}

// New 创建处于 Idle 状态的升级作业。
func New() *Job {
	return &Job{flash: uf2.FlashUF2File}
}

// Start 校验固件文件并启动后台升级。
func (j *Job) Start(path string) error {
	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".uf2" && ext != ".bin" {
		return fmt.Errorf("仅支持 .uf2 或 .bin 固件文件: %s", path)
	}

	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("固件文件不存在: %s", path)
		}
		return fmt.Errorf("检查固件文件失败: %w", err)
	}
	if info.IsDir() {
		return fmt.Errorf("固件路径不是文件: %s", path)
	}

	ctx, cancel := context.WithCancel(context.Background())
	r := &run{
		ctx:    ctx,
		cancel: cancel,
		done:   make(chan struct{}),
		file:   filepath.Clean(path),
		bin:    ext == ".bin",
		flash:  j.flash,
	}

	j.mu.Lock()
	if j.active != nil {
		stopping := j.active.canceled
		j.mu.Unlock()
		cancel()
		if stopping {
			return fmt.Errorf("升级正在停止，请稍候再试")
		}
		return fmt.Errorf("升级正在进行中，请等待完成或取消后再试")
	}
	j.active = r
	j.file = r.file
	j.logs = nil
	j.errMsg = ""
	j.version = ""
	j.bytesWritten = 0
	j.total = 0
	j.state = Converting
	if !r.bin {
		j.state = Flashing
	}
	j.seq++
	j.mu.Unlock()

	go j.run(r)
	return nil
}

// Cancel 取消正在进行的升级，并等待写协程真正退出。
func (j *Job) Cancel() {
	j.mu.Lock()
	r := j.active
	if r == nil {
		j.mu.Unlock()
		return
	}
	r.canceled = true
	done := r.done
	j.mu.Unlock()

	r.cancel()
	<-done
}

// Snapshot 返回当前状态、进度与日志副本。
func (j *Job) Snapshot() Snapshot {
	j.mu.Lock()
	defer j.mu.Unlock()
	logs := make([]string, len(j.logs))
	copy(logs, j.logs)
	return Snapshot{
		State:        j.state,
		File:         j.file,
		Log:          logs,
		Error:        j.errMsg,
		Version:      j.version,
		Seq:          j.seq,
		BytesWritten: j.bytesWritten,
		Total:        j.total,
		Stopping:     j.active != nil && j.active.canceled,
	}
}

func (j *Job) run(r *run) {
	defer func() {
		j.cleanup(r)
		r.cancel()

		j.mu.Lock()
		if j.active == r {
			j.state = Canceled
			j.errMsg = ""
			j.version = ""
			j.appendLocked("升级已取消")
			j.seq++
			j.active = nil
		}
		j.mu.Unlock()
		close(r.done)
	}()

	if r.ctx.Err() != nil {
		return
	}

	uf2Path := r.file
	if r.bin {
		if !j.appendLog(r, fmt.Sprintf("开始转换固件 %s", filepath.Base(r.file))) {
			return
		}
		dir, err := os.MkdirTemp("", "c-thermal-flashjob-*")
		if err != nil {
			msg := fmt.Sprintf("创建临时目录失败: %v", err)
			j.conclude(r, Failed, msg, "", msg)
			return
		}
		r.tempDir = dir
		uf2Path = filepath.Join(dir, "firmware.uf2")

		blocks, err := uf2.BinFileToUF2File(r.file, uf2Path, uf2.AppStart)
		if err != nil {
			if r.ctx.Err() != nil {
				j.conclude(r, Canceled, "", "", "升级已取消")
				return
			}
			msg := fmt.Sprintf("固件转换失败: %v", err)
			j.conclude(r, Failed, msg, "", msg)
			return
		}
		if !j.appendLog(r, fmt.Sprintf("固件转换完成，共 %d 块", blocks)) {
			return
		}
	}

	if r.ctx.Err() != nil {
		j.conclude(r, Canceled, "", "", "升级已取消")
		return
	}
	total := int64(0)
	if info, err := os.Stat(uf2Path); err == nil {
		total = info.Size()
	}
	if !j.markFlashing(r, total) {
		return
	}

	info, err := r.flash(r.ctx, uf2Path, uf2.FlashOptions{
		Log: func(line string) {
			j.appendLog(r, line)
		},
		Progress: func(written, total int64) {
			j.setProgress(r, written, total)
		},
	})
	if err != nil {
		if errors.Is(err, context.Canceled) {
			j.conclude(r, Canceled, "", "", "升级已取消")
			return
		}
		msg := fmt.Sprintf("升级失败: %v", err)
		j.conclude(r, Failed, msg, "", msg)
		return
	}

	version := info.Version()
	j.conclude(r, Done, "", version, fmt.Sprintf("升级完成，固件 %s", version))
}

func (j *Job) markFlashing(r *run, total int64) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.active != r {
		return false
	}
	j.state = Flashing
	j.total = total
	j.appendLocked("开始写入 UF2...")
	return true
}

func (j *Job) setProgress(r *run, written, total int64) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.active != r {
		return
	}
	if total > 0 {
		j.total = total
	}
	if written < 0 {
		written = 0
	}
	if j.total > 0 && written > j.total {
		written = j.total
	}
	j.bytesWritten = written
	j.seq++
}

func (j *Job) conclude(r *run, state State, errMsg, version, message string) {
	j.cleanup(r)

	j.mu.Lock()
	if j.active != r {
		j.mu.Unlock()
		return
	}
	if r.canceled {
		state = Canceled
		errMsg = ""
		version = ""
		message = "升级已取消"
	}
	j.state = state
	j.errMsg = errMsg
	j.version = version
	if message != "" {
		j.appendLocked(message)
	}
	j.seq++
	j.active = nil
	j.mu.Unlock()
	r.cancel()
}

func (j *Job) cleanup(r *run) {
	r.cleanupOnce.Do(func() {
		if r.tempDir == "" {
			return
		}
		if err := os.RemoveAll(r.tempDir); err != nil {
			j.appendLog(r, fmt.Sprintf("清理临时目录失败: %v", err))
		}
	})
}

func (j *Job) appendLog(r *run, line string) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.active != r {
		return false
	}
	j.appendLocked(line)
	return true
}

func (j *Job) appendLocked(line string) {
	for _, part := range strings.Split(line, "\n") {
		part = strings.TrimRight(part, "\r")
		if part == "" {
			continue
		}
		j.logs = append(j.logs, "["+time.Now().Format(logTimeLayout)+"] "+part)
		if len(j.logs) > maxLogLines {
			j.logs = append([]string(nil), j.logs[len(j.logs)-maxLogLines:]...)
		}
		j.seq++
	}
}
