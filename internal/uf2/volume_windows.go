//go:build windows

package uf2

import (
	"context"
	"fmt"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

const (
	volumePollInterval     = 500 * time.Millisecond
	volumeGonePollInterval = 300 * time.Millisecond
	volumeLabelBufferSize  = 256
)

// FindVolumeByLabel 按卷标查找挂载点，返回形如 G:\ 的根路径。
func FindVolumeByLabel(label string) (string, error) {
	want := strings.TrimSpace(label)
	if want == "" {
		return "", fmt.Errorf("卷标不能为空")
	}

	drives, err := windows.GetLogicalDrives()
	if err != nil {
		return "", fmt.Errorf("枚举逻辑驱动器失败: %w", err)
	}

	for i := 0; i < 26; i++ {
		if drives&(1<<i) == 0 {
			continue
		}
		root := string(rune('A'+i)) + ":\\"
		name, ok := readVolumeLabel(root)
		if !ok {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(name), want) {
			return root, nil
		}
	}
	return "", fmt.Errorf("未找到卷标为 %s 的磁盘", want)
}

func readVolumeLabel(root string) (string, bool) {
	rootPtr, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return "", false
	}

	var (
		serial          uint32
		maxComponentLen uint32
		flags           uint32
	)
	name := make([]uint16, volumeLabelBufferSize)
	fsName := make([]uint16, volumeLabelBufferSize)
	err = windows.GetVolumeInformation(
		rootPtr,
		&name[0],
		uint32(len(name)),
		&serial,
		&maxComponentLen,
		&flags,
		&fsName[0],
		uint32(len(fsName)),
	)
	if err != nil {
		return "", false
	}
	return windows.UTF16ToString(name), true
}

// WaitForVolume 轮询等待指定卷标的磁盘出现，支持 context 取消。
func WaitForVolume(ctx context.Context, label string, timeout time.Duration) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	deadline := time.Now().Add(timeout)
	for {
		if root, err := FindVolumeByLabel(label); err == nil {
			return root, nil
		}
		if !time.Now().Before(deadline) {
			return "", fmt.Errorf("等待 %s 盘出现超时（%s）", label, timeout)
		}

		timer := time.NewTimer(volumePollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return "", fmt.Errorf("等待 %s 盘出现已取消: %w", label, ctx.Err())
		case <-timer.C:
		}
	}
}

// WaitForVolumeGone 轮询等待指定卷标的磁盘消失。
func WaitForVolumeGone(ctx context.Context, label string, timeout time.Duration) bool {
	if ctx == nil {
		ctx = context.Background()
	}

	deadline := time.Now().Add(timeout)
	for {
		if _, err := FindVolumeByLabel(label); err != nil {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}

		timer := time.NewTimer(volumeGonePollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return false
		case <-timer.C:
		}
	}
}
