package protocol

import (
	"context"
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Client struct {
	transport Transport
	mu        sync.Mutex
}

// NewClient 创建协议客户端。
func NewClient(t Transport) *Client {
	return &Client{transport: t}
}

// Open 打开底层设备。
func (c *Client) Open() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.transport.Open(); err != nil {
		return fmt.Errorf("打开设备失败: %w", err)
	}
	return nil
}

// Close 关闭底层设备。
func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.transport.Close(); err != nil {
		return fmt.Errorf("关闭设备失败: %w", err)
	}
	return nil
}

type DeviceInfo struct {
	Width        uint16
	Height       uint16
	PixelFormat  uint8
	VersionMajor uint8
	VersionMinor uint8
}

func (d DeviceInfo) Version() string {
	return fmt.Sprintf("%d.%d", d.VersionMajor, d.VersionMinor)
}

func buildFrame(cmd byte, payload []byte) []byte {
	frame := make([]byte, 4+len(payload))
	frame[0] = FrameMagic0
	frame[1] = FrameMagic1
	frame[2] = cmd
	frame[3] = byte(len(payload))
	copy(frame[4:], payload)
	return frame
}

func (c *Client) request(cmd byte, payload []byte, minLen int) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.requestLocked(cmd, payload, minLen)
}

func (c *Client) requestLocked(cmd byte, payload []byte, minLen int) ([]byte, error) {
	if err := c.transport.WritePipe(EpCtrlOut, buildFrame(cmd, payload)); err != nil {
		return nil, fmt.Errorf("发送命令 0x%02X 失败: %w", cmd, err)
	}
	return c.readACKLocked(cmd, minLen)
}

func (c *Client) readACKLocked(cmd byte, minLen int) ([]byte, error) {
	resp, err := c.transport.ReadPipe(EpCtrlIn, 64)
	if err != nil {
		return nil, fmt.Errorf("读取命令 0x%02X 应答失败: %w", cmd, err)
	}
	if len(resp) < minLen {
		return nil, fmt.Errorf("命令 0x%02X 应答长度不足: %d < %d", cmd, len(resp), minLen)
	}
	if resp[0] != FrameMagic0 || resp[1] != FrameMagic1 {
		return nil, fmt.Errorf("命令 0x%02X 应答帧头异常: 0x%02X 0x%02X", cmd, resp[0], resp[1])
	}
	if resp[2] != cmd {
		return nil, fmt.Errorf("命令 0x%02X 应答命令字不匹配: 0x%02X", cmd, resp[2])
	}
	if resp[3] != 0 {
		return nil, fmt.Errorf("命令 0x%02X 返回错误状态: %d", cmd, resp[3])
	}
	return resp, nil
}

// Ping 查询设备分辨率、像素格式与固件版本。
func (c *Client) Ping() (DeviceInfo, error) {
	resp, err := c.request(CmdPing, nil, 11)
	if err != nil {
		return DeviceInfo{}, err
	}
	return DeviceInfo{
		Width:        binary.LittleEndian.Uint16(resp[4:6]),
		Height:       binary.LittleEndian.Uint16(resp[6:8]),
		PixelFormat:  resp[8],
		VersionMajor: resp[9],
		VersionMinor: resp[10],
	}, nil
}

// RebootToBootloader 让设备重启进入 UF2 Bootloader。
func (c *Client) RebootToBootloader() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.transport.WritePipe(EpCtrlOut, buildFrame(CmdRebootBootloader, nil)); err != nil {
		return fmt.Errorf("发送重启 Bootloader 命令失败: %w", err)
	}
	resp, err := c.transport.ReadPipe(EpCtrlIn, 64)
	if err != nil {
		return nil
	}
	if len(resp) >= 4 && resp[0] == FrameMagic0 && resp[1] == FrameMagic1 && resp[2] == CmdRebootBootloader {
		if resp[3] != 0 {
			return fmt.Errorf("重启进入 Bootloader 失败: status=%d", resp[3])
		}
	}
	return nil
}

// PressKey 模拟按键输入，interval 为多次按键之间的间隔。
func (c *Client) PressKey(ctx context.Context, key Key, count int, holdMS uint16, interval time.Duration) error {
	if key < KeyLeft || key > KeyPower {
		return fmt.Errorf("无效按键编号: %d", key)
	}
	if count <= 0 {
		return nil
	}
	payload := []byte{byte(key), 1, byte(holdMS), byte(holdMS >> 8)}
	for i := 0; i < count; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := c.request(CmdKeySim, payload, 4); err != nil {
			return err
		}
		if i+1 < count && interval > 0 {
			if err := sleepContext(ctx, interval); err != nil {
				return err
			}
		}
	}
	return nil
}

// GetScreenRaw 分块读取完整 320×240 大端 RGB565 帧缓冲。
func (c *Client) GetScreenRaw(ctx context.Context, chunkRetries int) ([]byte, error) {
	if chunkRetries < 1 {
		chunkRetries = 1
	}
	raw := make([]byte, 0, ScreenRawBytes)
	for offset := 0; offset < ScreenRawBytes; offset += ScreenChunkBytes {
		length := ScreenChunkBytes
		if remaining := ScreenRawBytes - offset; remaining < length {
			length = remaining
		}
		chunk, err := c.readScreenChunk(ctx, offset, length, chunkRetries)
		if err != nil {
			return nil, err
		}
		raw = append(raw, chunk...)
	}
	return raw, nil
}

func (c *Client) readScreenChunk(ctx context.Context, offset, length, retries int) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	var lastErr error
	for attempt := 0; attempt < retries; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		payload := make([]byte, 8)
		binary.LittleEndian.PutUint32(payload[0:4], uint32(offset))
		binary.LittleEndian.PutUint32(payload[4:8], uint32(length))

		if err := c.transport.WritePipe(EpCtrlOut, buildFrame(CmdScreenReadChunk, payload)); err != nil {
			lastErr = fmt.Errorf("发送 SCREEN_READ 请求失败 (offset=%d): %w", offset, err)
		} else {
			resp, err := c.transport.ReadPipe(EpCtrlIn, 64)
			switch {
			case err != nil:
				lastErr = fmt.Errorf("读取 SCREEN_READ 应答失败 (offset=%d): %w", offset, err)
			case len(resp) < 8:
				lastErr = fmt.Errorf("SCREEN_READ 应答长度不足 (offset=%d): %d < 8", offset, len(resp))
			case resp[0] != FrameMagic0 || resp[1] != FrameMagic1:
				lastErr = fmt.Errorf("SCREEN_READ 应答帧头异常 (offset=%d): 0x%02X 0x%02X", offset, resp[0], resp[1])
			case resp[2] != CmdScreenReadChunk:
				lastErr = fmt.Errorf("SCREEN_READ 应答命令字不匹配 (offset=%d): 0x%02X", offset, resp[2])
			case resp[3] != 0:
				lastErr = fmt.Errorf("SCREEN_READ 返回状态 %d (offset=%d)", resp[3], offset)
				if resp[3] == 1 {
					lastErr = fmt.Errorf("SCREEN_READ 返回状态 1 (offset=%d): 固件截屏忙或上一次传输未完成，必要时重新插拔设备", offset)
				}
			default:
				actualLen := int(binary.LittleEndian.Uint32(resp[4:8]))
				if actualLen != length {
					lastErr = fmt.Errorf("SCREEN_READ 长度不匹配 (offset=%d): 期望 %d, 实际 %d", offset, length, actualLen)
				} else {
					data, err := c.transport.ReadPipe(EpDataIn, actualLen)
					switch {
					case err != nil:
						lastErr = fmt.Errorf("读取屏幕数据分块失败 (offset=%d): %w", offset, err)
					case len(data) != actualLen:
						lastErr = fmt.Errorf("读取屏幕数据分块不完整 (offset=%d): 期望 %d, 实际 %d", offset, actualLen, len(data))
					default:
						return data, nil
					}
				}
			}
		}

		if attempt+1 < retries {
			_ = c.transport.FlushPipes(EpCtrlIn, EpDataIn)
			if err := sleepContext(ctx, 20*time.Millisecond); err != nil {
				return nil, err
			}
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("未知错误")
	}
	return nil, fmt.Errorf("读取屏幕分块失败 (offset=%d, length=%d): %w", offset, length, lastErr)
}

// RunSequence 执行逗号分隔的自动化动作序列。
func (c *Client) RunSequence(ctx context.Context, seq string) error {
	for _, part := range strings.Split(seq, ",") {
		token := strings.TrimSpace(part)
		if token == "" {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}

		switch {
		case strings.HasPrefix(token, "wait:"):
			value := strings.TrimSpace(strings.TrimPrefix(token, "wait:"))
			ms, err := strconv.Atoi(value)
			if err != nil || ms < 0 {
				return fmt.Errorf("自动化序列等待时长无效: %q", token)
			}
			if err := sleepContext(ctx, time.Duration(ms)*time.Millisecond); err != nil {
				return err
			}
		case strings.HasPrefix(token, "shot:"):
			if err := c.SaveScreenshotPNG(ctx, strings.TrimPrefix(token, "shot:")); err != nil {
				return err
			}
		case strings.HasPrefix(token, "screenshot:"):
			if err := c.SaveScreenshotPNG(ctx, strings.TrimPrefix(token, "screenshot:")); err != nil {
				return err
			}
		default:
			key, err := ParseKey(token)
			if err != nil {
				return fmt.Errorf("自动化序列中出现未知指令: %q", token)
			}
			if err := c.PressKey(ctx, key, 1, 60, 100*time.Millisecond); err != nil {
				return err
			}
		}
	}
	return nil
}

func sleepContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
