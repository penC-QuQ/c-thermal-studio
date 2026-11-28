package protocol

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type pipeWrite struct {
	ep   byte
	data []byte
}

type mockTransport struct {
	mu         sync.Mutex
	openCalls  int
	closeCalls int
	openErr    error
	closeErr   error
	writeErr   error
	writes     []pipeWrite
	flushes    [][]byte
	readFn     func(ep byte, maxLen int) ([]byte, error)
}

func (m *mockTransport) Open() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.openCalls++
	return m.openErr
}

func (m *mockTransport) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closeCalls++
	return m.closeErr
}

func (m *mockTransport) WritePipe(ep byte, data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.writes = append(m.writes, pipeWrite{ep: ep, data: append([]byte(nil), data...)})
	return m.writeErr
}

func (m *mockTransport) ReadPipe(ep byte, maxLen int) ([]byte, error) {
	m.mu.Lock()
	fn := m.readFn
	m.mu.Unlock()
	if fn == nil {
		return nil, errors.New("unexpected ReadPipe")
	}
	return fn(ep, maxLen)
}

func (m *mockTransport) FlushPipes(eps ...byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.flushes = append(m.flushes, append([]byte(nil), eps...))
	return nil
}

func (m *mockTransport) ControlWrite(request byte, value, index uint16) error {
	return nil
}

type readStep struct {
	ep   byte
	data []byte
	err  error
}

func scriptedReads(t *testing.T, steps ...readStep) func(byte, int) ([]byte, error) {
	t.Helper()
	index := 0
	return func(ep byte, maxLen int) ([]byte, error) {
		if index >= len(steps) {
			t.Fatalf("ReadPipe 调用次数超出预期: ep=0x%02X", ep)
			return nil, errors.New("unexpected read")
		}
		step := steps[index]
		index++
		if step.ep != 0 && step.ep != ep {
			t.Fatalf("ReadPipe 端点不匹配: 期望 0x%02X, 实际 0x%02X", step.ep, ep)
		}
		if step.data == nil {
			return nil, step.err
		}
		return append([]byte(nil), step.data...), step.err
	}
}

func ack(cmd byte, status byte, extra ...byte) []byte {
	resp := []byte{FrameMagic0, FrameMagic1, cmd, status}
	return append(resp, extra...)
}

func keyACK() []byte {
	return ack(CmdKeySim, 0, 0, 0, 0, 0)
}

func screenACK(status byte, length int) []byte {
	resp := ack(CmdScreenReadChunk, status, 0, 0, 0, 0)
	binary.LittleEndian.PutUint32(resp[4:8], uint32(length))
	return resp
}

func alwaysACK(cmd byte) func(byte, int) ([]byte, error) {
	return func(ep byte, maxLen int) ([]byte, error) {
		if ep != EpCtrlIn {
			return nil, fmt.Errorf("意外的读取端点: 0x%02X", ep)
		}
		return ack(cmd, 0, 0, 0, 0, 0), nil
	}
}

func pingResponse() []byte {
	resp := make([]byte, 11)
	resp[0] = FrameMagic0
	resp[1] = FrameMagic1
	resp[2] = CmdPing
	binary.LittleEndian.PutUint16(resp[4:6], ScreenWidth)
	binary.LittleEndian.PutUint16(resp[6:8], ScreenHeight)
	resp[8] = 1
	resp[9] = 1
	resp[10] = 0
	return resp
}

func settingsResponse(language uint32) []byte {
	resp := make([]byte, 44)
	appendSettingsBody(resp, language)
	return resp
}

func settingsResponse48(language uint32, scale uint32) []byte {
	resp := make([]byte, 48)
	appendSettingsBody(resp, language)
	binary.LittleEndian.PutUint32(resp[44:48], scale)
	return resp
}

func appendSettingsBody(resp []byte, language uint32) {
	resp[0] = FrameMagic0
	resp[1] = FrameMagic1
	resp[2] = CmdSettingsGet
	values := []uint32{1, 0, 1, 0, uint32(StyleRainbow), uint32(FPS16)}
	for i, value := range values {
		binary.LittleEndian.PutUint32(resp[4+i*4:], value)
	}
	resp[28] = 25
	resp[29] = 12
	resp[30] = 31
	resp[31] = 23
	resp[32] = 59
	resp[33] = 58
	binary.LittleEndian.PutUint16(resp[34:36], 777)
	binary.LittleEndian.PutUint32(resp[36:40], math.Float32bits(0.93))
	binary.LittleEndian.PutUint32(resp[40:44], language)
}

func testChunks() [][]byte {
	count := ScreenRawBytes / ScreenChunkBytes
	chunks := make([][]byte, count)
	for i := range chunks {
		chunks[i] = bytes.Repeat([]byte{byte(i + 1)}, ScreenChunkBytes)
	}
	return chunks
}

func testChunksRaw() []byte {
	chunks := testChunks()
	raw := make([]byte, 0, ScreenRawBytes)
	for _, chunk := range chunks {
		raw = append(raw, chunk...)
	}
	return raw
}

func chunkReadSteps(chunks [][]byte) []readStep {
	steps := make([]readStep, 0, len(chunks)*2)
	for _, chunk := range chunks {
		steps = append(steps,
			readStep{ep: EpCtrlIn, data: screenACK(0, len(chunk))},
			readStep{ep: EpDataIn, data: chunk},
		)
	}
	return steps
}

func ptr[T any](value T) *T {
	return &value
}

func TestOpenClose(t *testing.T) {
	m := &mockTransport{}
	c := NewClient(m)
	if err := c.Open(); err != nil {
		t.Fatalf("Open 返回错误: %v", err)
	}
	if err := c.Close(); err != nil {
		t.Fatalf("Close 返回错误: %v", err)
	}
	if m.openCalls != 1 || m.closeCalls != 1 {
		t.Fatalf("Open/Close 调用次数异常: open=%d close=%d", m.openCalls, m.closeCalls)
	}

	openErr := errors.New("open failed")
	closeErr := errors.New("close failed")
	m = &mockTransport{openErr: openErr, closeErr: closeErr}
	c = NewClient(m)
	if err := c.Open(); !errors.Is(err, openErr) {
		t.Fatalf("Open 错误未正确传递: %v", err)
	}
	if err := c.Close(); !errors.Is(err, closeErr) {
		t.Fatalf("Close 错误未正确传递: %v", err)
	}
}

func TestPing(t *testing.T) {
	m := &mockTransport{readFn: scriptedReads(t, readStep{ep: EpCtrlIn, data: pingResponse()})}
	c := NewClient(m)

	info, err := c.Ping()
	if err != nil {
		t.Fatalf("Ping 返回错误: %v", err)
	}
	if info.Width != ScreenWidth || info.Height != ScreenHeight {
		t.Fatalf("分辨率解析错误: %dx%d", info.Width, info.Height)
	}
	if info.PixelFormat != 1 || info.VersionMajor != 1 || info.VersionMinor != 0 {
		t.Fatalf("设备信息解析错误: %+v", info)
	}
	if info.Version() != "1.0" {
		t.Fatalf("版本字符串错误: %s", info.Version())
	}
	want := []byte{0xAA, 0x55, CmdPing, 0x00}
	if len(m.writes) != 1 || m.writes[0].ep != EpCtrlOut || !bytes.Equal(m.writes[0].data, want) {
		t.Fatalf("PING 请求编码错误: %+v", m.writes)
	}
}

func TestPingPatchVersion(t *testing.T) {
	resp := append(pingResponse(), byte(CapThermal), 4)
	m := &mockTransport{readFn: scriptedReads(t, readStep{ep: EpCtrlIn, data: resp})}
	info, err := NewClient(m).Ping()
	if err != nil {
		t.Fatalf("Ping 返回错误: %v", err)
	}
	if info.VersionPatch != 4 || !info.HasPatch {
		t.Fatalf("patch 字段 = %d（HasPatch=%v），期望 4/true", info.VersionPatch, info.HasPatch)
	}
	if info.Version() != "1.0.4" {
		t.Fatalf("版本字符串错误: %s", info.Version())
	}
	if !info.Caps.HasThermal() {
		t.Fatalf("thermal 能力位未解析: 0x%02X", byte(info.Caps))
	}
}

func TestPingSkipsStaleFrame(t *testing.T) {
	m := &mockTransport{readFn: scriptedReads(t,
		readStep{ep: EpCtrlIn, data: settingsResponse(uint32(LanguageZH))},
		readStep{ep: EpCtrlIn, data: pingResponse()},
	)}
	info, err := NewClient(m).Ping()
	if err != nil {
		t.Fatalf("跳过陈旧应答后 Ping 应成功: %v", err)
	}
	if info.Version() != "1.0" {
		t.Fatalf("版本字符串错误: %s", info.Version())
	}
}

func TestPingErrors(t *testing.T) {
	badMagic := pingResponse()
	badMagic[0] = 0x00
	badCmd := pingResponse()
	badCmd[2] = CmdSettingsGet
	badStatus := pingResponse()
	badStatus[3] = 1

	repeat := func(data []byte, n int) []readStep {
		steps := make([]readStep, n)
		for i := range steps {
			steps[i] = readStep{ep: EpCtrlIn, data: data}
		}
		return steps
	}

	tests := []struct {
		name  string
		steps []readStep
	}{
		{name: "应答过短", steps: repeat(pingResponse()[:10], 4)},
		{name: "帧头错误", steps: repeat(badMagic, 4)},
		{name: "命令字错误", steps: repeat(badCmd, 4)},
		{name: "状态错误", steps: []readStep{{ep: EpCtrlIn, data: badStatus}}},
		{name: "读取失败", steps: []readStep{{ep: EpCtrlIn, err: errors.New("device gone")}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := &mockTransport{readFn: scriptedReads(t, tt.steps...)}
			if _, err := NewClient(m).Ping(); err == nil {
				t.Fatal("期望 Ping 返回错误")
			}
		})
	}
}

func TestRebootToBootloader(t *testing.T) {
	t.Run("正常 ACK", func(t *testing.T) {
		m := &mockTransport{readFn: scriptedReads(t, readStep{ep: EpCtrlIn, data: ack(CmdRebootBootloader, 0)})}
		if err := NewClient(m).RebootToBootloader(); err != nil {
			t.Fatalf("RebootToBootloader 返回错误: %v", err)
		}
		want := []byte{0xAA, 0x55, CmdRebootBootloader, 0x00}
		if len(m.writes) != 1 || !bytes.Equal(m.writes[0].data, want) {
			t.Fatalf("重启请求编码错误: %+v", m.writes)
		}
	})

	t.Run("立即断连视为成功", func(t *testing.T) {
		m := &mockTransport{readFn: scriptedReads(t, readStep{ep: EpCtrlIn, err: errors.New("device reset")})}
		if err := NewClient(m).RebootToBootloader(); err != nil {
			t.Fatalf("断连时应按成功处理: %v", err)
		}
	})

	t.Run("短应答视为成功", func(t *testing.T) {
		m := &mockTransport{readFn: scriptedReads(t, readStep{ep: EpCtrlIn, data: []byte{0xAA}})}
		if err := NewClient(m).RebootToBootloader(); err != nil {
			t.Fatalf("无效 ACK 应按成功处理: %v", err)
		}
	})

	t.Run("ACK 状态错误", func(t *testing.T) {
		m := &mockTransport{readFn: scriptedReads(t, readStep{ep: EpCtrlIn, data: ack(CmdRebootBootloader, 1)})}
		if err := NewClient(m).RebootToBootloader(); err == nil {
			t.Fatal("期望 RebootToBootloader 返回错误")
		}
	})

	t.Run("写入失败", func(t *testing.T) {
		m := &mockTransport{writeErr: errors.New("pipe broken")}
		if err := NewClient(m).RebootToBootloader(); err == nil {
			t.Fatal("期望写入失败时返回错误")
		}
	})
}

func TestPressKey(t *testing.T) {
	m := &mockTransport{readFn: alwaysACK(CmdKeySim)}
	c := NewClient(m)
	if err := c.PressKey(context.Background(), KeyLeft, 1, 60, 0); err != nil {
		t.Fatalf("PressKey 返回错误: %v", err)
	}
	want := []byte{0xAA, 0x55, CmdKeySim, 0x04, byte(KeyLeft), 1, 60, 0}
	if len(m.writes) != 1 || !bytes.Equal(m.writes[0].data, want) {
		t.Fatalf("按键帧格式错误: %+v", m.writes)
	}

	m = &mockTransport{readFn: alwaysACK(CmdKeySim)}
	c = NewClient(m)
	if err := c.PressKey(context.Background(), KeyRight, 2, 0x1234, 0); err != nil {
		t.Fatalf("多次 PressKey 返回错误: %v", err)
	}
	if len(m.writes) != 2 {
		t.Fatalf("期望 2 帧按键请求, 实际 %d", len(m.writes))
	}
	want = []byte{0xAA, 0x55, CmdKeySim, 0x04, byte(KeyRight), 1, 0x34, 0x12}
	for _, write := range m.writes {
		if !bytes.Equal(write.data, want) {
			t.Fatalf("按键帧格式错误: % X", write.data)
		}
	}

	if err := c.PressKey(context.Background(), Key(0), 1, 0, 0); err == nil {
		t.Fatal("无效按键应返回错误")
	}

	m = &mockTransport{readFn: alwaysACK(CmdKeySim)}
	c = NewClient(m)
	if err := c.PressKey(context.Background(), KeyEnter, 0, 60, 0); err != nil {
		t.Fatalf("count=0 应直接成功: %v", err)
	}
	if len(m.writes) != 0 {
		t.Fatal("count=0 不应发送请求")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := c.PressKey(ctx, KeyEnter, 1, 60, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("取消上下文错误: %v", err)
	}
	if len(m.writes) != 0 {
		t.Fatal("取消后不应发送请求")
	}
}

func TestGetSettings(t *testing.T) {
	t.Run("44 字节含语言字段", func(t *testing.T) {
		m := &mockTransport{readFn: scriptedReads(t, readStep{ep: EpCtrlIn, data: settingsResponse(uint32(LanguageEN))})}
		settings, err := NewClient(m).GetSettings()
		if err != nil {
			t.Fatalf("GetSettings 返回错误: %v", err)
		}
		if !settings.ShowMax || settings.ShowMin || !settings.ShowCenter || settings.ShowHistogram {
			t.Fatalf("开关解析错误: %+v", settings)
		}
		if settings.Style != StyleRainbow || settings.FPS != FPS16 {
			t.Fatalf("伪彩/帧率解析错误: %+v", settings)
		}
		if settings.Year != 2025 || settings.Month != 12 || settings.Day != 31 ||
			settings.Hour != 23 || settings.Minute != 59 || settings.Second != 58 {
			t.Fatalf("RTC 解析错误: %+v", settings)
		}
		if settings.Backlight != 777 || settings.Emissivity != 0.93 {
			t.Fatalf("背光/发射率解析错误: %+v", settings)
		}
		if settings.Language != LanguageEN {
			t.Fatalf("语言解析错误: %s", settings.Language)
		}
		want := []byte{0xAA, 0x55, CmdSettingsGet, 0x00}
		if len(m.writes) != 1 || !bytes.Equal(m.writes[0].data, want) {
			t.Fatalf("SETTINGS_GET 请求编码错误: %+v", m.writes)
		}
	})

	t.Run("48 字节含插值方式", func(t *testing.T) {
		m := &mockTransport{readFn: scriptedReads(t, readStep{ep: EpCtrlIn, data: settingsResponse48(uint32(LanguageZH), uint32(ScaleBilinearFast))})}
		settings, err := NewClient(m).GetSettings()
		if err != nil {
			t.Fatalf("GetSettings 返回错误: %v", err)
		}
		if !settings.HasScaleAlgorithm || settings.ScaleAlgorithm != ScaleBilinearFast {
			t.Fatalf("插值方式解析错误: %+v", settings)
		}
	})

	t.Run("40 字节缺省语言", func(t *testing.T) {
		resp := settingsResponse(uint32(LanguageEN))[:40]
		m := &mockTransport{readFn: scriptedReads(t, readStep{ep: EpCtrlIn, data: resp})}
		settings, err := NewClient(m).GetSettings()
		if err != nil {
			t.Fatalf("GetSettings 返回错误: %v", err)
		}
		if settings.Language != LanguageZH {
			t.Fatalf("40 字节应答应默认中文, 实际 %s", settings.Language)
		}
	})

	t.Run("异常应答", func(t *testing.T) {
		badStatus := settingsResponse(uint32(LanguageEN))
		badStatus[3] = 1
		badCmd := settingsResponse(uint32(LanguageEN))
		badCmd[2] = CmdPing
		tests := []struct {
			name string
			data []byte
		}{
			{name: "长度不足", data: settingsResponse(0)[:39]},
			{name: "状态错误", data: badStatus},
			{name: "命令字错误", data: badCmd},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				data := tt.data
				m := &mockTransport{readFn: func(byte, int) ([]byte, error) { return data, nil }}
				if _, err := NewClient(m).GetSettings(); err == nil {
					t.Fatal("期望 GetSettings 返回错误")
				}
			})
		}
	})
}

func TestSetSetting(t *testing.T) {
	m := &mockTransport{readFn: alwaysACK(CmdSettingsSet)}
	if err := NewClient(m).SetSetting(ParamBacklight, 1000); err != nil {
		t.Fatalf("SetSetting 返回错误: %v", err)
	}
	want := []byte{0xAA, 0x55, CmdSettingsSet, 0x08, ParamBacklight, 0, 0, 0, 0xE8, 0x03, 0, 0}
	if len(m.writes) != 1 || !bytes.Equal(m.writes[0].data, want) {
		t.Fatalf("SETTINGS_SET 编码错误: %+v", m.writes)
	}

	m = &mockTransport{readFn: scriptedReads(t, readStep{ep: EpCtrlIn, data: ack(CmdSettingsSet, 1, 0, 0, 0, 0)})}
	if err := NewClient(m).SetSetting(ParamShowMax, 1); err == nil {
		t.Fatal("设备返回错误状态时应返回错误")
	}
}

func TestUpdateSettingsAllFields(t *testing.T) {
	m := &mockTransport{readFn: alwaysACK(CmdSettingsSet)}
	c := NewClient(m)
	patch := SettingsPatch{
		ShowMax:        ptr(true),
		ShowMin:        ptr(false),
		ShowCenter:     ptr(true),
		ShowHistogram:  ptr(false),
		Style:          ptr(StyleRainbow),
		FPS:            ptr(FPS16),
		Date:           ptr("2025-12-31"),
		Time:           ptr("23:59"),
		Backlight:      ptr(uint16(750)),
		Emissivity:     ptr(float32(0.5)),
		Reset:          ptr(true),
		Language:       ptr(LanguageZH),
		ScaleAlgorithm: ptr(ScaleNearestNeighbor),
	}
	if err := c.UpdateSettings(patch); err != nil {
		t.Fatalf("UpdateSettings 返回错误: %v", err)
	}

	want := []settingOp{
		{id: ParamShowMax, value: 1},
		{id: ParamShowMin, value: 0},
		{id: ParamShowCenter, value: 1},
		{id: ParamShowHistogram, value: 0},
		{id: ParamStyle, value: uint32(StyleRainbow)},
		{id: ParamFPS, value: uint32(FPS16)},
		{id: ParamDate, value: uint32(25)<<16 | uint32(12)<<8 | 31},
		{id: ParamTime, value: uint32(23)<<8 | 59},
		{id: ParamBacklight, value: 750},
		{id: ParamEmissivity, value: math.Float32bits(0.5)},
		{id: ParamReset, value: 1},
		{id: ParamLanguage, value: uint32(LanguageZH)},
		{id: ParamScaleAlgorithm, value: uint32(ScaleNearestNeighbor)},
	}
	if len(m.writes) != len(want) {
		t.Fatalf("SETTINGS_SET 数量错误: 期望 %d, 实际 %d", len(want), len(m.writes))
	}
	for i, op := range want {
		write := m.writes[i]
		if write.ep != EpCtrlOut {
			t.Fatalf("第 %d 帧端点错误: 0x%02X", i, write.ep)
		}
		frame := write.data
		if len(frame) != 12 {
			t.Fatalf("第 %d 帧长度错误: %d", i, len(frame))
		}
		if !bytes.Equal(frame[:4], []byte{0xAA, 0x55, CmdSettingsSet, 0x08}) {
			t.Fatalf("第 %d 帧头错误: % X", i, frame[:4])
		}
		if frame[4] != op.id || frame[5] != 0 || frame[6] != 0 || frame[7] != 0 {
			t.Fatalf("第 %d 帧参数 ID 错误: % X", i, frame[:8])
		}
		if got := binary.LittleEndian.Uint32(frame[8:12]); got != op.value {
			t.Fatalf("第 %d 帧参数值错误: 期望 0x%08X, 实际 0x%08X", i, op.value, got)
		}
	}
}

func TestUpdateSettingsFPSHz(t *testing.T) {
	m := &mockTransport{readFn: alwaysACK(CmdSettingsSet)}
	if err := NewClient(m).UpdateSettings(SettingsPatch{FPSHz: ptr(5.9)}); err != nil {
		t.Fatalf("UpdateSettings 返回错误: %v", err)
	}
	if len(m.writes) != 1 {
		t.Fatalf("期望 1 帧请求, 实际 %d", len(m.writes))
	}
	value := binary.LittleEndian.Uint32(m.writes[0].data[8:12])
	if value != uint32(FPS4) {
		t.Fatalf("5.9Hz 应映射到 4Hz 档位, 实际 %d", value)
	}
}

func TestUpdateSettingsSyncTime(t *testing.T) {
	before := time.Now()
	m := &mockTransport{readFn: alwaysACK(CmdSettingsSet)}
	if err := NewClient(m).UpdateSettings(SettingsPatch{SyncTime: ptr(true)}); err != nil {
		t.Fatalf("UpdateSettings 返回错误: %v", err)
	}
	after := time.Now()
	if len(m.writes) != 2 {
		t.Fatalf("SyncTime 应下发日期与时间两帧, 实际 %d", len(m.writes))
	}

	dateValue := binary.LittleEndian.Uint32(m.writes[0].data[8:12])
	timeValue := binary.LittleEndian.Uint32(m.writes[1].data[8:12])
	year := 2000 + int((dateValue>>16)&0xFF)
	month := int((dateValue >> 8) & 0xFF)
	day := int(dateValue & 0xFF)
	hour := int((timeValue >> 8) & 0xFF)
	minute := int(timeValue & 0xFF)

	matches := func(now time.Time) bool {
		return year == now.Year() && month == int(now.Month()) && day == now.Day() &&
			hour == now.Hour() && minute == now.Minute()
	}
	if !matches(before) && !matches(after) {
		t.Fatalf("同步时间与本地时间不符: %04d-%02d-%02d %02d:%02d", year, month, day, hour, minute)
	}
}

func TestUpdateSettingsEmissivityBoundaries(t *testing.T) {
	tests := []struct {
		name  string
		value float32
	}{
		{name: "下限", value: 0.1},
		{name: "上限", value: 1.0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := &mockTransport{readFn: alwaysACK(CmdSettingsSet)}
			if err := NewClient(m).UpdateSettings(SettingsPatch{Emissivity: ptr(tt.value)}); err != nil {
				t.Fatalf("边界发射率应被接受: %v", err)
			}
			got := binary.LittleEndian.Uint32(m.writes[0].data[8:12])
			if got != math.Float32bits(tt.value) {
				t.Fatalf("发射率位模式错误: 期望 0x%08X, 实际 0x%08X", math.Float32bits(tt.value), got)
			}
		})
	}
}

func TestUpdateSettingsValidation(t *testing.T) {
	tests := []struct {
		name  string
		patch SettingsPatch
	}{
		{name: "背光超上限", patch: SettingsPatch{Backlight: ptr(uint16(1001))}},
		{name: "发射率过低", patch: SettingsPatch{Emissivity: ptr(float32(0.05))}},
		{name: "发射率过高", patch: SettingsPatch{Emissivity: ptr(float32(1.1))}},
		{name: "发射率 NaN", patch: SettingsPatch{Emissivity: ptr(float32(math.NaN()))}},
		{name: "年份越界", patch: SettingsPatch{Date: ptr("1999-01-01")}},
		{name: "月份越界", patch: SettingsPatch{Date: ptr("2025-13-01")}},
		{name: "日期格式错误", patch: SettingsPatch{Date: ptr("2025/1")}},
		{name: "小时越界", patch: SettingsPatch{Time: ptr("24:00")}},
		{name: "分钟越界", patch: SettingsPatch{Time: ptr("12:60")}},
		{name: "时间格式错误", patch: SettingsPatch{Time: ptr("12-30")}},
		{name: "语言越界", patch: SettingsPatch{Language: ptr(Language(2))}},
		{name: "伪彩越界", patch: SettingsPatch{Style: ptr(GradientStyle(4))}},
		{name: "帧率档位越界", patch: SettingsPatch{FPS: ptr(FPSLevel(8))}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := &mockTransport{}
			err := NewClient(m).UpdateSettings(tt.patch)
			if err == nil {
				t.Fatal("期望 UpdateSettings 返回校验错误")
			}
			if len(m.writes) != 0 {
				t.Fatalf("校验失败时不应下发任何请求, 实际 %d", len(m.writes))
			}
		})
	}
}

func TestGetScreenRaw(t *testing.T) {
	chunks := testChunks()
	m := &mockTransport{readFn: scriptedReads(t, chunkReadSteps(chunks)...)}
	raw, err := NewClient(m).GetScreenRaw(context.Background(), 3)
	if err != nil {
		t.Fatalf("GetScreenRaw 返回错误: %v", err)
	}

	var want []byte
	for _, chunk := range chunks {
		want = append(want, chunk...)
	}
	if len(raw) != ScreenRawBytes || !bytes.Equal(raw, want) {
		t.Fatalf("屏幕数据重组错误: len=%d", len(raw))
	}
	if len(m.writes) != 5 {
		t.Fatalf("期望 5 次分块请求, 实际 %d", len(m.writes))
	}
	for i, write := range m.writes {
		frame := write.data
		if write.ep != EpCtrlOut || len(frame) != 12 {
			t.Fatalf("第 %d 帧格式错误: ep=0x%02X len=%d", i, write.ep, len(frame))
		}
		if !bytes.Equal(frame[:4], []byte{0xAA, 0x55, CmdScreenReadChunk, 0x08}) {
			t.Fatalf("第 %d 帧头错误: % X", i, frame[:4])
		}
		offset := binary.LittleEndian.Uint32(frame[4:8])
		length := binary.LittleEndian.Uint32(frame[8:12])
		if offset != uint32(i*ScreenChunkBytes) || length != ScreenChunkBytes {
			t.Fatalf("第 %d 帧参数错误: offset=%d length=%d", i, offset, length)
		}
	}
}

func TestGetScreenRawRecoverAfterStatusBusy(t *testing.T) {
	chunks := testChunks()
	steps := []readStep{
		{ep: EpCtrlIn, data: screenACK(1, 0)},
		{ep: EpCtrlIn, data: screenACK(1, 0)},
	}
	steps = append(steps, chunkReadSteps(chunks[1:])...)
	steps = append(steps, chunkReadSteps(chunks)...)

	m := &mockTransport{readFn: scriptedReads(t, steps...)}
	raw, err := NewClient(m).GetScreenRaw(context.Background(), 1)
	if err != nil {
		t.Fatalf("自动恢复后应成功: %v", err)
	}
	if len(raw) != ScreenRawBytes || !bytes.Equal(raw, testChunksRaw()) {
		t.Fatalf("屏幕数据重组错误: len=%d", len(raw))
	}
	if len(m.flushes) != 1 {
		t.Fatalf("恢复失败候选后应 FlushPipes 一次, 实际 %d", len(m.flushes))
	}
}

func TestGetScreenRawRetryAfterLengthMismatch(t *testing.T) {
	chunks := testChunks()
	steps := []readStep{
		{ep: EpCtrlIn, data: screenACK(0, 1024)},
		{ep: EpCtrlIn, data: screenACK(0, ScreenChunkBytes)},
		{ep: EpDataIn, data: chunks[0]},
	}
	steps = append(steps, chunkReadSteps(chunks[1:])...)

	m := &mockTransport{readFn: scriptedReads(t, steps...)}
	if _, err := NewClient(m).GetScreenRaw(context.Background(), 2); err != nil {
		t.Fatalf("长度不匹配重试后应成功: %v", err)
	}
	if len(m.flushes) != 1 {
		t.Fatalf("长度不匹配后应 FlushPipes 一次, 实际 %d", len(m.flushes))
	}
}

func TestGetScreenRawStatusBusyDiagnostic(t *testing.T) {
	steps := make([]readStep, 0, 6)
	for range 6 {
		steps = append(steps, readStep{ep: EpCtrlIn, data: screenACK(1, 0)})
	}
	m := &mockTransport{readFn: scriptedReads(t, steps...)}
	_, err := NewClient(m).GetScreenRaw(context.Background(), 1)
	if err == nil {
		t.Fatal("status=1 应返回错误")
	}
	for _, text := range []string{"固件截屏忙", "上一次传输未完成", "重新插拔设备"} {
		if !strings.Contains(err.Error(), text) {
			t.Fatalf("诊断信息缺少 %q: %v", text, err)
		}
	}
}

func TestGetScreenRawCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	m := &mockTransport{}
	if _, err := NewClient(m).GetScreenRaw(ctx, 3); !errors.Is(err, context.Canceled) {
		t.Fatalf("取消上下文错误: %v", err)
	}
	if len(m.writes) != 0 {
		t.Fatal("取消后不应发送请求")
	}
}

func TestDecodeRGB565BEToRGBA(t *testing.T) {
	raw := make([]byte, ScreenRawBytes)
	tests := []struct {
		index int
		value uint16
		r     uint8
		g     uint8
		b     uint8
	}{
		{index: 0, value: 0xF800, r: 255, g: 0, b: 0},
		{index: 1, value: 0x07E0, r: 0, g: 255, b: 0},
		{index: 2, value: 0x001F, r: 0, g: 0, b: 255},
		{index: 3, value: 0xFFFF, r: 255, g: 255, b: 255},
		{index: 4, value: 0x0000, r: 0, g: 0, b: 0},
		{index: ScreenWidth*ScreenHeight - 1, value: 0x8410, r: 131, g: 129, b: 131},
	}
	for _, tt := range tests {
		binary.BigEndian.PutUint16(raw[tt.index*2:], tt.value)
	}

	img, err := DecodeRGB565BEToRGBA(raw)
	if err != nil {
		t.Fatalf("DecodeRGB565BEToRGBA 返回错误: %v", err)
	}
	if img.Bounds().Dx() != ScreenWidth || img.Bounds().Dy() != ScreenHeight {
		t.Fatalf("图像尺寸错误: %v", img.Bounds())
	}
	for _, tt := range tests {
		pixel := img.RGBAAt(tt.index%ScreenWidth, tt.index/ScreenWidth)
		if pixel.R != tt.r || pixel.G != tt.g || pixel.B != tt.b || pixel.A != 255 {
			t.Fatalf("像素 %d 解码错误: 期望 (%d,%d,%d,255), 实际 (%d,%d,%d,%d)",
				tt.index, tt.r, tt.g, tt.b, pixel.R, pixel.G, pixel.B, pixel.A)
		}
	}

	if _, err := DecodeRGB565BEToRGBA(raw[:len(raw)-1]); err == nil {
		t.Fatal("数据长度不足应返回错误")
	}
}

func TestSaveScreenshotPNG(t *testing.T) {
	chunks := testChunks()
	chunks[0] = make([]byte, ScreenChunkBytes)
	binary.BigEndian.PutUint16(chunks[0][0:2], 0xF800)

	m := &mockTransport{readFn: scriptedReads(t, chunkReadSteps(chunks)...)}
	path := filepath.Join(t.TempDir(), "screen.png")
	if err := NewClient(m).SaveScreenshotPNG(context.Background(), path); err != nil {
		t.Fatalf("SaveScreenshotPNG 返回错误: %v", err)
	}

	file, err := os.Open(path)
	if err != nil {
		t.Fatalf("打开截图失败: %v", err)
	}
	defer file.Close()

	img, err := png.Decode(file)
	if err != nil {
		t.Fatalf("解码截图失败: %v", err)
	}
	if img.Bounds().Dx() != ScreenWidth || img.Bounds().Dy() != ScreenHeight {
		t.Fatalf("截图尺寸错误: %v", img.Bounds())
	}
	r, g, b, a := img.At(0, 0).RGBA()
	if r != 0xFFFF || g != 0 || b != 0 || a != 0xFFFF {
		t.Fatalf("截图像素颜色错误: (%d,%d,%d,%d)", r, g, b, a)
	}
	r, g, b, a = img.At(1, 0).RGBA()
	if r != 0 || g != 0 || b != 0 || a != 0xFFFF {
		t.Fatalf("截图像素颜色错误: (%d,%d,%d,%d)", r, g, b, a)
	}
}

func TestRunSequence(t *testing.T) {
	chunks := testChunks()
	steps := []readStep{
		{ep: EpCtrlIn, data: keyACK()},
		{ep: EpCtrlIn, data: keyACK()},
	}
	steps = append(steps, chunkReadSteps(chunks)...)

	m := &mockTransport{readFn: scriptedReads(t, steps...)}
	path := filepath.Join(t.TempDir(), "sequence.png")
	seq := fmt.Sprintf("left, wait:1, up, screenshot:%s", path)
	if err := NewClient(m).RunSequence(context.Background(), seq); err != nil {
		t.Fatalf("RunSequence 返回错误: %v", err)
	}

	if len(m.writes) != 7 {
		t.Fatalf("期望 2 次按键与 5 次分块请求, 实际 %d", len(m.writes))
	}
	wantLeft := []byte{0xAA, 0x55, CmdKeySim, 0x04, byte(KeyLeft), 1, 60, 0}
	wantEnter := []byte{0xAA, 0x55, CmdKeySim, 0x04, byte(KeyEnter), 1, 60, 0}
	if !bytes.Equal(m.writes[0].data, wantLeft) {
		t.Fatalf("第一个按键帧错误: % X", m.writes[0].data)
	}
	if !bytes.Equal(m.writes[1].data, wantEnter) {
		t.Fatalf("第二个按键帧错误: % X", m.writes[1].data)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("序列截图未生成: %v", err)
	}
}

func TestRunSequenceErrors(t *testing.T) {
	t.Run("未知指令", func(t *testing.T) {
		m := &mockTransport{}
		if err := NewClient(m).RunSequence(context.Background(), "bogus"); err == nil {
			t.Fatal("未知指令应返回错误")
		}
		if len(m.writes) != 0 {
			t.Fatal("未知指令不应发送请求")
		}
	})

	t.Run("等待参数错误", func(t *testing.T) {
		m := &mockTransport{}
		if err := NewClient(m).RunSequence(context.Background(), "wait:oops"); err == nil {
			t.Fatal("非法等待时长应返回错误")
		}
	})

	t.Run("上下文取消", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		m := &mockTransport{}
		if err := NewClient(m).RunSequence(ctx, "left"); !errors.Is(err, context.Canceled) {
			t.Fatalf("取消上下文错误: %v", err)
		}
		if len(m.writes) != 0 {
			t.Fatal("取消后不应发送请求")
		}
	})
}

func TestParseKey(t *testing.T) {
	tests := []struct {
		name string
		want Key
	}{
		{name: "left", want: KeyLeft},
		{name: "RIGHT", want: KeyRight},
		{name: "enter", want: KeyEnter},
		{name: "up", want: KeyEnter},
		{name: "click", want: KeyEnter},
		{name: "power", want: KeyPower},
		{name: " Snap ", want: KeyPower},
	}
	for _, tt := range tests {
		got, err := ParseKey(tt.name)
		if err != nil {
			t.Fatalf("ParseKey(%q) 返回错误: %v", tt.name, err)
		}
		if got != tt.want {
			t.Fatalf("ParseKey(%q) = %d, 期望 %d", tt.name, got, tt.want)
		}
	}
	if _, err := ParseKey("bogus"); err == nil {
		t.Fatal("未知按键应返回错误")
	}
}

func TestGradientStyle(t *testing.T) {
	tests := []struct {
		style GradientStyle
		name  string
	}{
		{style: StyleIron, name: "iron"},
		{style: StyleRainbow, name: "rainbow"},
		{style: StyleWhiteHot, name: "white_hot"},
		{style: StyleBlackHot, name: "black_hot"},
	}
	for _, tt := range tests {
		if got := tt.style.String(); got != tt.name {
			t.Fatalf("GradientStyle(%d).String() = %q, 期望 %q", tt.style, got, tt.name)
		}
		got, err := ParseGradientStyle(tt.name)
		if err != nil || got != tt.style {
			t.Fatalf("ParseGradientStyle(%q) = %d, %v", tt.name, got, err)
		}
	}
	for name, want := range map[string]GradientStyle{
		"0": StyleIron, "1": StyleRainbow, "white": StyleWhiteHot, "black": StyleBlackHot,
	} {
		got, err := ParseGradientStyle(name)
		if err != nil || got != want {
			t.Fatalf("ParseGradientStyle(%q) = %d, %v", name, got, err)
		}
	}
	if _, err := ParseGradientStyle("plasma"); err == nil {
		t.Fatal("未知伪彩方案应返回错误")
	}
}

func TestFPSLevel(t *testing.T) {
	values := []float64{0.5, 1, 2, 4, 8, 16, 32, 64}
	for level, want := range values {
		if got := FPSLevel(level).Hz(); got != want {
			t.Fatalf("FPSLevel(%d).Hz() = %v, 期望 %v", level, got, want)
		}
	}
	if got := FPSLevel(8).Hz(); got != 0 {
		t.Fatalf("越界档位 Hz() 应为 0, 实际 %v", got)
	}

	closest := []struct {
		hz   float64
		want FPSLevel
	}{
		{hz: 0.1, want: FPS0_5},
		{hz: 0.9, want: FPS1},
		{hz: 3, want: FPS2},
		{hz: 5.9, want: FPS4},
		{hz: 30, want: FPS32},
		{hz: 100, want: FPS64},
	}
	for _, tt := range closest {
		if got := ClosestFPSLevel(tt.hz); got != tt.want {
			t.Fatalf("ClosestFPSLevel(%v) = %d, 期望 %d", tt.hz, got, tt.want)
		}
	}
}

func TestLanguage(t *testing.T) {
	if LanguageEN.String() != "en" || LanguageZH.String() != "zh" {
		t.Fatalf("语言字符串错误: %s %s", LanguageEN, LanguageZH)
	}
	names := map[string]Language{
		"en": LanguageEN, "english": LanguageEN, "0": LanguageEN,
		"zh": LanguageZH, "zh_cn": LanguageZH, "cn": LanguageZH, "chinese": LanguageZH, "1": LanguageZH,
	}
	for name, want := range names {
		got, err := ParseLanguage(name)
		if err != nil || got != want {
			t.Fatalf("ParseLanguage(%q) = %d, %v", name, got, err)
		}
	}
	if _, err := ParseLanguage("fr"); err == nil {
		t.Fatal("未知语言应返回错误")
	}
}
