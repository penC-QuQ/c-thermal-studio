package uf2

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"c-thermal-studio/internal/protocol"
	"c-thermal-studio/internal/transport"
)

const (
	defaultMountTimeout   = 20 * time.Second
	defaultReturnTimeout  = 30 * time.Second
	defaultUnmountTimeout = 20 * time.Second
	appPollInterval       = 500 * time.Millisecond
)

// FlashOptions 配置 UF2 升级的卷标、超时与日志输出。
type FlashOptions struct {
	VolumeLabel   string
	MountTimeout  time.Duration
	ReturnTimeout time.Duration
	Log           func(string)
}

// FlashUF2File 通过 C-THERMAL 大容量盘写入 UF2，并等待 App 恢复后返回设备信息。
func FlashUF2File(ctx context.Context, uf2Path string, opts FlashOptions) (protocol.DeviceInfo, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return protocol.DeviceInfo{}, err
	}

	opts = opts.normalized()
	logf := opts.logFunc()

	payload, err := os.ReadFile(uf2Path)
	if err != nil {
		return protocol.DeviceInfo{}, fmt.Errorf("读取 UF2 文件失败: %w", err)
	}
	if len(payload) == 0 {
		return protocol.DeviceInfo{}, fmt.Errorf("UF2 文件为空: %s", uf2Path)
	}

	root, err := FindVolumeByLabel(opts.VolumeLabel)
	if err != nil {
		logf(fmt.Sprintf("未找到 %s 盘，尝试让 App 重启进入 Bootloader", opts.VolumeLabel))
		if rebootErr := rebootAppToBootloader(); rebootErr != nil {
			logf(fmt.Sprintf("触发重启失败（设备可能已不在 App 中）: %v", rebootErr))
		}
		root, err = WaitForVolume(ctx, opts.VolumeLabel, opts.MountTimeout)
		if err != nil {
			return protocol.DeviceInfo{}, fmt.Errorf("等待 UF2 盘失败: %w", err)
		}
	}

	logf(fmt.Sprintf("找到 UF2 盘: %s", root))
	dest := filepath.Join(root, filepath.Base(uf2Path))
	logf(fmt.Sprintf("拷贝 %s（%d 字节）-> %s", filepath.Base(uf2Path), len(payload), dest))

	copyErr := writeUF2(dest, payload, logf)
	if copyErr != nil {
		logf(fmt.Sprintf("拷贝过程设备已复位（可忽略）: %v", copyErr))
	}

	if !WaitForVolumeGone(ctx, opts.VolumeLabel, defaultUnmountTimeout) {
		logf(fmt.Sprintf("%s 盘未在预期时间内消失，继续等待 App", opts.VolumeLabel))
	}

	logf("等待 App 启动并响应 PING...")
	info, err := waitForApp(ctx, opts.ReturnTimeout)
	if err != nil {
		if copyErr != nil {
			return protocol.DeviceInfo{}, fmt.Errorf("%w（最后一次拷贝错误: %v）", err, copyErr)
		}
		return protocol.DeviceInfo{}, err
	}
	return info, nil
}

func (o FlashOptions) normalized() FlashOptions {
	if o.VolumeLabel == "" {
		o.VolumeLabel = DefaultVolumeLabel
	}
	if o.MountTimeout <= 0 {
		o.MountTimeout = defaultMountTimeout
	}
	if o.ReturnTimeout <= 0 {
		o.ReturnTimeout = defaultReturnTimeout
	}
	return o
}

func (o FlashOptions) logFunc() func(string) {
	if o.Log == nil {
		return func(string) {}
	}
	return o.Log
}

func writeUF2(dest string, payload []byte, logf func(string)) error {
	file, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("打开目标文件 %s 失败: %w", dest, err)
	}

	written, err := file.Write(payload)
	if err == nil && written != len(payload) {
		err = fmt.Errorf("写入不完整: 期望 %d 字节, 实际 %d 字节", len(payload), written)
	}
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil && closeErr != nil {
		err = closeErr
	}
	if err != nil && written > 0 {
		logf(fmt.Sprintf("已写入 %d/%d 字节", written, len(payload)))
	}
	return err
}

func rebootAppToBootloader() error {
	attach := false
	client := protocol.NewClient(transport.NewWinUSB(transport.Options{AttachSession: &attach}))
	if err := client.Open(); err != nil {
		return err
	}
	defer client.Close()
	return client.RebootToBootloader()
}

func waitForApp(ctx context.Context, timeout time.Duration) (protocol.DeviceInfo, error) {
	deadline := time.Now().Add(timeout)
	var lastErr error

	for {
		if err := ctx.Err(); err != nil {
			return protocol.DeviceInfo{}, err
		}

		info, err := pingDevice()
		if err == nil {
			return info, nil
		}
		lastErr = err
		if !time.Now().Before(deadline) {
			return protocol.DeviceInfo{}, fmt.Errorf("App 未在 %s 内恢复: %w", timeout, lastErr)
		}

		timer := time.NewTimer(appPollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return protocol.DeviceInfo{}, ctx.Err()
		case <-timer.C:
		}
	}
}

func pingDevice() (protocol.DeviceInfo, error) {
	attach := false
	client := protocol.NewClient(transport.NewWinUSB(transport.Options{AttachSession: &attach}))
	if err := client.Open(); err != nil {
		return protocol.DeviceInfo{}, err
	}
	defer client.Close()
	return client.Ping()
}
