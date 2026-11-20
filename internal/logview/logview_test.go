package logview

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReadLines(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  []string
	}{
		{"crlf", "alpha\r\nbeta\r\n", []string{"alpha", "beta"}},
		{"lf", "alpha\nbeta\n", []string{"alpha", "beta"}},
		{"residual", "alpha\nbeta", []string{"alpha", "beta"}},
		{"blank", "alpha\n\nbeta\n", []string{"alpha", "", "beta"}},
		{"empty", "", nil},
		{"inner-cr", "a\rb\r\n", []string{"a\rb"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []Line
			err := readLines(context.Background(), strings.NewReader(tt.input), func(line Line) {
				got = append(got, line)
			})
			if err != nil {
				t.Fatalf("readLines: %v", err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("lines = %d, want %d: %+v", len(got), len(tt.want), got)
			}
			for i, want := range tt.want {
				if got[i].Text != want {
					t.Errorf("line %d = %q, want %q", i, got[i].Text, want)
				}
				if got[i].At.IsZero() {
					t.Errorf("line %d has zero timestamp", i)
				}
			}
		})
	}
}

func TestReadLinesTruncatesLongLine(t *testing.T) {
	long := strings.Repeat("x", maxLineBytes+32)
	var got []Line
	err := readLines(context.Background(), strings.NewReader(long+"\ntail\n"), func(line Line) {
		got = append(got, line)
	})
	if err != nil {
		t.Fatalf("readLines: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("lines = %d, want 2", len(got))
	}
	if len(got[0].Text) != maxLineBytes {
		t.Fatalf("long line length = %d, want %d", len(got[0].Text), maxLineBytes)
	}
	if got[1].Text != "tail" {
		t.Fatalf("following line = %q, want tail", got[1].Text)
	}
}

func TestReadLinesCancel(t *testing.T) {
	pr, pw := io.Pipe()
	defer pw.Close()

	ctx, cancel := context.WithCancel(context.Background())
	lines := make(chan Line, 4)
	result := make(chan error, 1)
	go func() {
		result <- readLines(ctx, pr, func(line Line) { lines <- line })
	}()

	if _, err := pw.Write([]byte("before\n")); err != nil {
		t.Fatalf("write pipe: %v", err)
	}
	select {
	case line := <-lines:
		if line.Text != "before" {
			t.Fatalf("line = %q, want before", line.Text)
		}
	case <-time.After(time.Second):
		t.Fatal("readLines did not deliver line")
	}

	cancel()
	_ = pr.Close()

	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("readLines after cancel = %v, want nil", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("readLines did not return after cancel")
	}
}

func TestSessionPauseClearAndTotal(t *testing.T) {
	s := New()
	feed := func(text string) {
		if err := readLines(context.Background(), strings.NewReader(text), s.record); err != nil {
			t.Fatalf("feed: %v", err)
		}
	}

	feed("one\ntwo\n")
	info := s.Info()
	if info.Lines != 2 || info.Total != 2 || info.Paused || info.Running {
		t.Fatalf("initial info = %+v", info)
	}

	baseSeq := info.Seq
	s.SetPaused(true)
	feed("paused-1\npaused-2\n")
	info = s.Info()
	if !info.Paused {
		t.Fatal("session should be paused")
	}
	if info.Lines != 2 {
		t.Fatalf("paused buffer lines = %d, want 2", info.Lines)
	}
	if info.Total != 4 {
		t.Fatalf("paused total = %d, want 4", info.Total)
	}
	if info.Seq <= baseSeq {
		t.Fatalf("seq did not advance: %d <= %d", info.Seq, baseSeq)
	}
	if got := texts(s.Lines()); len(got) != 2 || got[0] != "one" || got[1] != "two" {
		t.Fatalf("paused lines = %v", got)
	}

	s.SetPaused(false)
	feed("three\n")
	if got := texts(s.Lines()); len(got) != 3 || got[2] != "three" {
		t.Fatalf("resumed lines = %v", got)
	}

	s.Clear()
	info = s.Info()
	if info.Lines != 0 || len(s.Lines()) != 0 {
		t.Fatalf("after clear info = %+v, lines = %v", info, s.Lines())
	}
	if info.Total != 5 {
		t.Fatalf("clear reset total = %d, want 5", info.Total)
	}

	feed("four\n")
	if got := texts(s.Lines()); len(got) != 1 || got[0] != "four" {
		t.Fatalf("after clear lines = %v", got)
	}
	if info = s.Info(); info.Total != 6 {
		t.Fatalf("total after clear = %d, want 6", info.Total)
	}
}

func TestSessionRingLimit(t *testing.T) {
	s := New()
	for i := 0; i < maxBuffered+5; i++ {
		s.record(Line{At: time.Now(), Text: fmt.Sprintf("line-%d", i+1)})
	}

	lines := s.Lines()
	if len(lines) != maxBuffered {
		t.Fatalf("buffer lines = %d, want %d", len(lines), maxBuffered)
	}
	if lines[0].Text != "line-6" {
		t.Fatalf("oldest line = %q, want line-6", lines[0].Text)
	}
	last := fmt.Sprintf("line-%d", maxBuffered+5)
	if lines[len(lines)-1].Text != last {
		t.Fatalf("newest line = %q, want %s", lines[len(lines)-1].Text, last)
	}

	info := s.Info()
	if info.Lines != maxBuffered || info.Total != maxBuffered+5 {
		t.Fatalf("info = %+v", info)
	}

	lines[0].Text = "mutated"
	if s.Lines()[0].Text != "line-6" {
		t.Fatal("Lines 返回的切片不是副本")
	}
}

func TestSessionExport(t *testing.T) {
	s := New()
	at1 := time.Date(2026, 11, 21, 8, 5, 3, 123_000_000, time.Local)
	at2 := time.Date(2026, 11, 21, 8, 5, 4, 0, time.Local)
	s.record(Line{At: at1, Text: "first"})
	s.record(Line{At: at2, Text: "第二行"})

	path := filepath.Join(t.TempDir(), "nested", "logs", "session.txt")
	if err := s.Export(path); err != nil {
		t.Fatalf("Export: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	want := "[2026-11-21 08:05:03.123] first\n[2026-11-21 08:05:04.000] 第二行\n"
	if string(data) != want {
		t.Fatalf("export content = %q, want %q", string(data), want)
	}
}

func TestSessionExportEmptyPath(t *testing.T) {
	if err := New().Export("  "); err == nil {
		t.Fatal("Export with blank path should fail")
	}
}

func TestStartAlreadyRunning(t *testing.T) {
	s := New()
	s.mu.Lock()
	s.running = true
	s.mu.Unlock()
	t.Cleanup(func() {
		s.mu.Lock()
		s.running = false
		s.mu.Unlock()
	})

	err := s.Start("COM99")
	if err == nil || !strings.Contains(err.Error(), "已在运行") {
		t.Fatalf("Start while running = %v", err)
	}
}

func TestLiveSession(t *testing.T) {
	if os.Getenv("CTHERMAL_LIVE_TEST") == "" {
		t.Skip("设置 CTHERMAL_LIVE_TEST=1 后运行真机串口日志测试")
	}

	s := New()
	if err := s.Start(""); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}
	time.Sleep(1500 * time.Millisecond)

	info := s.Info()
	if !info.Running {
		t.Fatalf("会话提前退出: %s", info.Error)
	}
	t.Logf("串口=%s 当前行数=%d 累计行数=%d", info.Port, info.Lines, info.Total)

	s.Stop()
	if info = s.Info(); info.Running {
		t.Fatal("Stop 后会话仍在运行")
	}
	if info.Error != "" {
		t.Fatalf("正常停止不应写错误: %s", info.Error)
	}
	t.Logf("停止后错误=%q 累计行数=%d", info.Error, info.Total)
}

func texts(lines []Line) []string {
	out := make([]string, len(lines))
	for i, line := range lines {
		out[i] = line.Text
	}
	return out
}
