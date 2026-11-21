package flashjob

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"c-thermal-studio/internal/protocol"
	"c-thermal-studio/internal/uf2"
)

var logTimestamp = regexp.MustCompile(`^\[\d{2}:\d{2}:\d{2}\] `)

func TestStartRejectsUnsupportedExtension(t *testing.T) {
	path := writeFile(t, "firmware.txt", []byte("x"))
	j := New()

	err := j.Start(path)
	if err == nil || !strings.Contains(err.Error(), "仅支持") {
		t.Fatalf("Start 错误 = %v，期望扩展名错误", err)
	}
	if snap := j.Snapshot(); snap.State != Idle || snap.File != "" {
		t.Fatalf("无效 Start 改变了状态: %+v", snap)
	}
}

func TestStartRejectsMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.uf2")
	j := New()

	err := j.Start(path)
	if err == nil || !strings.Contains(err.Error(), "不存在") {
		t.Fatalf("Start 错误 = %v，期望文件不存在错误", err)
	}
	if snap := j.Snapshot(); snap.State != Idle {
		t.Fatalf("状态 = %d，期望 Idle", snap.State)
	}
}

func TestStartRejectsSecondRun(t *testing.T) {
	j := New()
	started := make(chan struct{})
	returned := make(chan struct{})
	j.flash = func(ctx context.Context, _ string, _ uf2.FlashOptions) (protocol.DeviceInfo, error) {
		close(started)
		<-ctx.Done()
		close(returned)
		return protocol.DeviceInfo{}, ctx.Err()
	}
	path := writeFile(t, "firmware.uf2", []byte("uf2"))
	if err := j.Start(path); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}
	waitSignal(t, started, "后台升级未启动")

	err := j.Start(path)
	if err == nil || !strings.Contains(err.Error(), "进行中") {
		t.Fatalf("重复 Start 错误 = %v，期望运行中错误", err)
	}

	j.Cancel()
	waitState(t, j, Canceled)
	waitSignal(t, returned, "后台升级未退出")
}

func TestCancelSetsCanceled(t *testing.T) {
	j := New()
	started := make(chan struct{})
	returned := make(chan struct{})
	j.flash = func(ctx context.Context, _ string, _ uf2.FlashOptions) (protocol.DeviceInfo, error) {
		close(started)
		<-ctx.Done()
		close(returned)
		return protocol.DeviceInfo{}, ctx.Err()
	}
	path := writeFile(t, "firmware.uf2", []byte("uf2"))
	if err := j.Start(path); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}
	waitSignal(t, started, "后台升级未启动")

	j.Cancel()
	waitSignal(t, returned, "后台升级未响应取消")

	snap := j.Snapshot()
	if snap.State != Canceled {
		t.Fatalf("状态 = %d，期望 Canceled", snap.State)
	}
	if snap.Version != "" || snap.Error != "" {
		t.Fatalf("取消后 Version/Error 应为空: %+v", snap)
	}
	found := false
	for _, line := range snap.Log {
		if strings.Contains(line, "升级已取消") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("日志缺少取消记录: %v", snap.Log)
	}
}

func TestStartAfterCancel(t *testing.T) {
	j := New()
	started := make(chan struct{})
	returned := make(chan struct{})
	j.flash = func(ctx context.Context, _ string, _ uf2.FlashOptions) (protocol.DeviceInfo, error) {
		close(started)
		<-ctx.Done()
		close(returned)
		return protocol.DeviceInfo{}, ctx.Err()
	}
	path := writeFile(t, "firmware.uf2", []byte("uf2"))
	if err := j.Start(path); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}
	waitSignal(t, started, "后台升级未启动")

	j.Cancel()
	waitSignal(t, returned, "后台升级未响应取消")

	j.flash = func(context.Context, string, uf2.FlashOptions) (protocol.DeviceInfo, error) {
		return protocol.DeviceInfo{VersionMajor: 2, VersionMinor: 5}, nil
	}
	if err := j.Start(path); err != nil {
		t.Fatalf("取消后再次 Start 失败: %v", err)
	}
	snap := waitState(t, j, Done)
	if snap.Version != "2.5" {
		t.Fatalf("Version = %q，期望 2.5", snap.Version)
	}
}

func TestProgressAndTotalSnapshot(t *testing.T) {
	j := New()
	j.flash = func(_ context.Context, _ string, opts uf2.FlashOptions) (protocol.DeviceInfo, error) {
		opts.Progress(256, 1024)
		return protocol.DeviceInfo{VersionMajor: 1, VersionMinor: 2}, nil
	}
	path := writeFile(t, "firmware.uf2", make([]byte, 1024))
	if err := j.Start(path); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}

	snap := waitState(t, j, Done)
	if snap.BytesWritten != 256 || snap.Total != 1024 {
		t.Fatalf("进度 = %d/%d，期望 256/1024", snap.BytesWritten, snap.Total)
	}
	if snap.Stopping {
		t.Fatal("完成状态不应标记停止中")
	}
}

func TestCancelWaitsForWorkerExit(t *testing.T) {
	j := New()
	started := make(chan struct{})
	release := make(chan struct{})
	j.flash = func(context.Context, string, uf2.FlashOptions) (protocol.DeviceInfo, error) {
		close(started)
		<-release
		return protocol.DeviceInfo{}, nil
	}
	path := writeFile(t, "firmware.uf2", []byte("uf2"))
	if err := j.Start(path); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}
	waitSignal(t, started, "后台升级未启动")

	canceled := make(chan struct{})
	go func() {
		j.Cancel()
		close(canceled)
	}()

	select {
	case <-canceled:
		t.Fatal("写协程未退出时 Cancel 不应返回")
	case <-time.After(50 * time.Millisecond):
	}

	close(release)
	waitSignal(t, canceled, "Cancel 未等待写协程退出")

	snap := j.Snapshot()
	if snap.State != Canceled || snap.Stopping {
		t.Fatalf("取消后快照 = %+v，期望 Canceled 且不在停止中", snap)
	}
}

func TestStartRejectedWhileStopping(t *testing.T) {
	j := New()
	started := make(chan struct{})
	release := make(chan struct{})
	j.flash = func(context.Context, string, uf2.FlashOptions) (protocol.DeviceInfo, error) {
		close(started)
		<-release
		return protocol.DeviceInfo{}, nil
	}
	path := writeFile(t, "firmware.uf2", []byte("uf2"))
	if err := j.Start(path); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}
	waitSignal(t, started, "后台升级未启动")

	canceled := make(chan struct{})
	go func() {
		j.Cancel()
		close(canceled)
	}()

	deadline := time.Now().Add(2 * time.Second)
	for !j.Snapshot().Stopping {
		if time.Now().After(deadline) {
			t.Fatal("快照未进入停止中状态")
		}
		time.Sleep(time.Millisecond)
	}

	err := j.Start(path)
	if err == nil || !strings.Contains(err.Error(), "正在停止") {
		t.Fatalf("停止中 Start 错误 = %v，期望正在停止", err)
	}

	close(release)
	waitSignal(t, canceled, "Cancel 未完成")
}

func TestSuccessSnapshotIsCopy(t *testing.T) {
	j := New()
	j.flash = func(_ context.Context, _ string, opts uf2.FlashOptions) (protocol.DeviceInfo, error) {
		opts.Log("第一条")
		opts.Log("第二条")
		return protocol.DeviceInfo{VersionMajor: 1, VersionMinor: 4}, nil
	}
	path := writeFile(t, "firmware.uf2", []byte("uf2"))
	if err := j.Start(path); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}

	snap := waitState(t, j, Done)
	if snap.Version != "1.4" {
		t.Fatalf("Version = %q，期望 1.4", snap.Version)
	}
	if snap.Error != "" {
		t.Fatalf("成功时 Error 应为空: %q", snap.Error)
	}
	if snap.File != filepath.Clean(path) {
		t.Fatalf("File = %q，期望 %q", snap.File, filepath.Clean(path))
	}
	if len(snap.Log) != 4 {
		t.Fatalf("日志行数 = %d，期望 4: %v", len(snap.Log), snap.Log)
	}
	if !logTimestamp.MatchString(snap.Log[0]) {
		t.Fatalf("日志缺少时间戳: %q", snap.Log[0])
	}
	if !strings.Contains(snap.Log[len(snap.Log)-1], "升级完成，固件 1.4") {
		t.Fatalf("日志缺少完成记录: %q", snap.Log[len(snap.Log)-1])
	}

	original := snap.Log[0]
	snap.Log[0] = "被外部修改"
	if again := j.Snapshot(); again.Log[0] != original {
		t.Fatalf("Snapshot.Log 未返回副本: %q", again.Log[0])
	}
}

func TestFlashFailureKeepsOriginalError(t *testing.T) {
	j := New()
	j.flash = func(context.Context, string, uf2.FlashOptions) (protocol.DeviceInfo, error) {
		return protocol.DeviceInfo{}, fmt.Errorf("设备无响应")
	}
	path := writeFile(t, "firmware.uf2", []byte("uf2"))
	if err := j.Start(path); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}

	snap := waitState(t, j, Failed)
	if !strings.Contains(snap.Error, "升级失败") || !strings.Contains(snap.Error, "设备无响应") {
		t.Fatalf("Error = %q，期望中文包装并保留原始错误", snap.Error)
	}
	if snap.Version != "" {
		t.Fatalf("失败时 Version 应为空: %q", snap.Version)
	}
}

func TestFlashContextCanceledBecomesCanceled(t *testing.T) {
	j := New()
	j.flash = func(context.Context, string, uf2.FlashOptions) (protocol.DeviceInfo, error) {
		return protocol.DeviceInfo{}, context.Canceled
	}
	path := writeFile(t, "firmware.uf2", []byte("uf2"))
	if err := j.Start(path); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}

	snap := waitState(t, j, Canceled)
	if snap.Error != "" {
		t.Fatalf("取消时 Error 应为空: %q", snap.Error)
	}
}

func TestLogKeepsLatestLines(t *testing.T) {
	j := New()
	j.flash = func(_ context.Context, _ string, opts uf2.FlashOptions) (protocol.DeviceInfo, error) {
		for i := 0; i < 450; i++ {
			opts.Log(fmt.Sprintf("第 %d 行", i))
		}
		return protocol.DeviceInfo{}, nil
	}
	path := writeFile(t, "firmware.uf2", []byte("uf2"))
	if err := j.Start(path); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}

	snap := waitState(t, j, Done)
	if len(snap.Log) != maxLogLines {
		t.Fatalf("日志行数 = %d，期望 %d", len(snap.Log), maxLogLines)
	}
	if !strings.Contains(snap.Log[0], "第 51 行") {
		t.Fatalf("首行 = %q，期望保留最新的第 51 行", snap.Log[0])
	}
	if !strings.Contains(snap.Log[len(snap.Log)-1], "升级完成") {
		t.Fatalf("末行 = %q，期望升级完成", snap.Log[len(snap.Log)-1])
	}
	for _, line := range snap.Log {
		if !logTimestamp.MatchString(line) {
			t.Fatalf("日志缺少时间戳: %q", line)
		}
	}
}

func TestBinConversionAndTempCleanup(t *testing.T) {
	bin := make([]byte, 256)
	binary.LittleEndian.PutUint32(bin[0:4], 0x20001000)
	binary.LittleEndian.PutUint32(bin[4:8], uf2.AppStart+1)
	binPath := writeFile(t, "firmware.bin", bin)

	j := New()
	var uf2Path string
	j.flash = func(_ context.Context, path string, _ uf2.FlashOptions) (protocol.DeviceInfo, error) {
		uf2Path = path
		if _, err := os.Stat(path); err != nil {
			return protocol.DeviceInfo{}, fmt.Errorf("临时 UF2 不存在: %w", err)
		}
		return protocol.DeviceInfo{VersionMajor: 1, VersionMinor: 0}, nil
	}
	if err := j.Start(binPath); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}

	snap := waitState(t, j, Done)
	if snap.Version != "1.0" {
		t.Fatalf("Version = %q，期望 1.0", snap.Version)
	}
	if _, err := os.Stat(binPath); err != nil {
		t.Fatalf("原始固件被删除: %v", err)
	}
	if uf2Path == "" {
		t.Fatal("升级函数未被调用")
	}
	if _, err := os.Stat(uf2Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("临时 UF2 未清理: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(uf2Path)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("临时目录未清理: %v", err)
	}
}

func TestBinConversionFailure(t *testing.T) {
	j := New()
	j.flash = func(context.Context, string, uf2.FlashOptions) (protocol.DeviceInfo, error) {
		return protocol.DeviceInfo{}, fmt.Errorf("不应调用升级函数")
	}
	path := writeFile(t, "broken.bin", []byte{1, 2, 3})
	if err := j.Start(path); err != nil {
		t.Fatalf("Start 失败: %v", err)
	}

	snap := waitState(t, j, Failed)
	if !strings.Contains(snap.Error, "固件转换失败") {
		t.Fatalf("Error = %q，期望固件转换失败", snap.Error)
	}
	if snap.Version != "" {
		t.Fatalf("失败时 Version 应为空: %q", snap.Version)
	}
}

func writeFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("写入测试文件失败: %v", err)
	}
	return path
}

func waitState(t *testing.T, j *Job, want State) Snapshot {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		snap := j.Snapshot()
		if snap.State == want {
			return snap
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("等待状态 %d 超时，当前状态 %d", want, j.Snapshot().State)
	return Snapshot{}
}

func waitSignal(t *testing.T, ch <-chan struct{}, message string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(3 * time.Second):
		t.Fatal(message)
	}
}
