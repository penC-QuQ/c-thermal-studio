package serial

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

// MonitorOptions 控制串口监听行为。
type MonitorOptions struct {
	Port     string
	VCP      bool
	Baud     int
	Duration time.Duration
	Until    string
	FailOn   []string
	ResetDTR bool
	Out      io.Writer
}

// MonitorResult 汇总一次串口监听的结果。
type MonitorResult struct {
	Lines    int
	Elapsed  time.Duration
	Status   string
	ExitCode int
}

// CheckLineConditions 判断单行文本是否命中 fail-on 或 until 条件。
func CheckLineConditions(text, until string, failOn []string) (kind, token string, matched bool) {
	for _, pattern := range failOn {
		if pattern != "" && strings.Contains(text, pattern) {
			return "fail", pattern, true
		}
	}
	if until != "" && strings.Contains(text, until) {
		return "until", until, true
	}
	return "", "", false
}

// MonitorReader 从任意 Reader 按行监听并输出带时间戳的日志。
func MonitorReader(ctx context.Context, r io.Reader, opts MonitorOptions) MonitorResult {
	start := time.Now()
	out := opts.Out
	if out == nil {
		out = io.Discard
	}

	result := MonitorResult{}
	if ctx.Err() != nil {
		result.Status = "用户中断 (Ctrl+C)"
		result.ExitCode = 130
		return result
	}

	lines := 0
	buffer := make([]byte, 0, 4096)

	writeLine := func(raw []byte) (string, string) {
		text := strings.TrimRight(string(raw), "\r")
		fmt.Fprintf(out, "[+%.2fs] %s\n", time.Since(start).Seconds(), text)
		lines++
		kind, token, ok := CheckLineConditions(text, opts.Until, opts.FailOn)
		if !ok {
			return "", ""
		}
		return kind, token
	}

	finish := func(kind, token string) MonitorResult {
		result.Lines = lines
		result.Elapsed = time.Since(start)
		switch kind {
		case "fail":
			result.Status = fmt.Sprintf("命中失败关键字 %q", token)
			result.ExitCode = 1
		case "until":
			result.Status = fmt.Sprintf("命中目标关键字 %q 提前结束", token)
			result.ExitCode = 0
		default:
			result.Status = "监听超时结束"
			result.ExitCode = 0
			if opts.Until != "" {
				result.Status = fmt.Sprintf("监听超时（未匹配到 %q）", opts.Until)
				result.ExitCode = 1
			}
		}
		return result
	}

	type readChunk struct {
		data []byte
		err  error
	}

	chunks := make(chan readChunk)
	done := make(chan struct{})
	defer close(done)

	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := r.Read(buf)
			if n > 0 {
				data := make([]byte, n)
				copy(data, buf[:n])
				select {
				case chunks <- readChunk{data: data}:
				case <-done:
					return
				}
			}
			if err != nil {
				select {
				case chunks <- readChunk{err: err}:
				case <-done:
				}
				return
			}
		}
	}()

	timer := time.NewTimer(opts.Duration)
	defer timer.Stop()

	var readErr error

readLoop:
	for {
		select {
		case <-ctx.Done():
			result.Lines = lines
			result.Elapsed = time.Since(start)
			result.Status = "用户中断 (Ctrl+C)"
			result.ExitCode = 130
			return result
		case <-timer.C:
			break readLoop
		case chunk := <-chunks:
			if len(chunk.data) > 0 {
				buffer = append(buffer, chunk.data...)
				for {
					idx := bytes.IndexByte(buffer, '\n')
					if idx < 0 {
						break
					}
					line := buffer[:idx]
					buffer = buffer[idx+1:]
					kind, token := writeLine(line)
					if kind != "" {
						return finish(kind, token)
					}
				}
			}
			if chunk.err != nil {
				readErr = chunk.err
				break readLoop
			}
		}
	}

	if len(buffer) > 0 {
		kind, token := writeLine(buffer)
		if kind != "" {
			return finish(kind, token)
		}
	}

	if readErr != nil && !errors.Is(readErr, io.EOF) {
		result.Lines = lines
		result.Elapsed = time.Since(start)
		result.Status = fmt.Sprintf("读取串口失败: %v", readErr)
		result.ExitCode = 1
		return result
	}
	return finish("", "")
}

// Monitor 解析端口、打开串口并按配置监听。
func Monitor(ctx context.Context, opts MonitorOptions) (MonitorResult, error) {
	if opts.Duration <= 0 {
		return MonitorResult{}, fmt.Errorf("监听时长必须大于 0，当前值: %s", opts.Duration)
	}
	if opts.Baud <= 0 {
		opts.Baud = defaultBaud
	}

	out := opts.Out
	if out == nil {
		out = os.Stdout
	}
	opts.Out = out

	ports, err := ListPorts()
	if err != nil {
		return MonitorResult{}, fmt.Errorf("枚举串口失败: %w", err)
	}
	device, hint, err := ResolvePort(ports, opts.Port, opts.VCP)
	if err != nil {
		return MonitorResult{}, err
	}
	if hint != "" {
		fmt.Fprintln(out, hint)
	}

	filter := ""
	if opts.Until != "" {
		filter += fmt.Sprintf(", until=%q", opts.Until)
	}
	if len(opts.FailOn) > 0 {
		filter += fmt.Sprintf(", fail_on=%v", opts.FailOn)
	}
	fmt.Fprintf(out, "[monitor] 打开 %s @ %d bps, 监听 %.1fs%s\n", device, opts.Baud, opts.Duration.Seconds(), filter)

	port, err := Open(device, opts.Baud)
	if err != nil {
		return MonitorResult{}, fmt.Errorf("无法打开串口 %s: %w", device, err)
	}

	if opts.ResetDTR {
		if err := port.PulseDTR(50 * time.Millisecond); err != nil {
			fmt.Fprintf(out, "[警告] DTR 复位不受当前驱动支持: %v\n", err)
		} else {
			fmt.Fprintln(out, "[monitor] 已触发 DTR 复位脉冲。")
		}
	}

	result := MonitorReader(ctx, port, opts)
	closeErr := port.Close()
	fmt.Fprintf(out, "[monitor] 汇总: 共捕获 %d 行, 耗时 %.2fs, 状态: %s\n",
		result.Lines, result.Elapsed.Seconds(), result.Status)

	if closeErr != nil {
		return result, fmt.Errorf("关闭串口 %s 失败: %w", device, closeErr)
	}
	return result, nil
}
