//go:build windows

package transport

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestWinUSBSetupPacketLayout(t *testing.T) {
	var packet winusbSetupPacket
	if got := unsafe.Sizeof(packet); got != 8 {
		t.Fatalf("winusbSetupPacket 大小 = %d, 期望 8", got)
	}
	checks := []struct {
		name string
		got  uintptr
		want uintptr
	}{
		{"RequestType", unsafe.Offsetof(packet.RequestType), 0},
		{"Request", unsafe.Offsetof(packet.Request), 1},
		{"Value", unsafe.Offsetof(packet.Value), 2},
		{"Index", unsafe.Offsetof(packet.Index), 4},
		{"Length", unsafe.Offsetof(packet.Length), 6},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s 偏移 = %d, 期望 %d", c.name, c.got, c.want)
		}
	}
}

func TestGUIDParsing(t *testing.T) {
	thermal, err := windows.GUIDFromString(ThermalWinUSBGUID)
	if err != nil {
		t.Fatalf("解析 ThermalWinUSBGUID 失败: %v", err)
	}
	wantThermal := windows.GUID{
		Data1: 0xCDB3B5AD,
		Data2: 0x293B,
		Data3: 0x4663,
		Data4: [8]byte{0xAA, 0x36, 0x1A, 0xAE, 0x46, 0x46, 0x37, 0x76},
	}
	if thermal != wantThermal {
		t.Errorf("ThermalWinUSBGUID = %+v, 期望 %+v", thermal, wantThermal)
	}
	if got := unsafe.Sizeof(thermal); got != 16 {
		t.Errorf("GUID 大小 = %d, 期望 16", got)
	}

	usbDevice, err := windows.GUIDFromString(USBDeviceGUID)
	if err != nil {
		t.Fatalf("解析 USBDeviceGUID 失败: %v", err)
	}
	wantUSBDevice := windows.GUID{
		Data1: 0xA5DCBF10,
		Data2: 0x6530,
		Data3: 0x11D2,
		Data4: [8]byte{0x90, 0x1F, 0x00, 0xC0, 0x4F, 0xB9, 0x51, 0xED},
	}
	if usbDevice != wantUSBDevice {
		t.Errorf("USBDeviceGUID = %+v, 期望 %+v", usbDevice, wantUSBDevice)
	}

	if _, err := windows.GUIDFromString("not-a-guid"); err == nil {
		t.Error("无效 GUID 应返回错误")
	}
}

func TestSPDeviceInterfaceDataLayout(t *testing.T) {
	var iface spDeviceInterfaceData

	wantSize := uintptr(28)
	if unsafe.Sizeof(uintptr(0)) == 8 {
		wantSize = 32
	}
	wantReserved := uintptr(24)
	if got := unsafe.Sizeof(iface); got != wantSize {
		t.Errorf("spDeviceInterfaceData 大小 = %d, 期望 %d", got, wantSize)
	}
	if got := unsafe.Offsetof(iface.cbSize); got != 0 {
		t.Errorf("cbSize 偏移 = %d, 期望 0", got)
	}
	if got := unsafe.Offsetof(iface.interfaceClassGUID); got != 4 {
		t.Errorf("InterfaceClassGuid 偏移 = %d, 期望 4", got)
	}
	if got := unsafe.Offsetof(iface.flags); got != 20 {
		t.Errorf("Flags 偏移 = %d, 期望 20", got)
	}
	if got := unsafe.Offsetof(iface.reserved); got != wantReserved {
		t.Errorf("Reserved 偏移 = %d, 期望 %d", got, wantReserved)
	}
}

func TestDeviceInterfaceDetailCBSize(t *testing.T) {
	want := uint32(6)
	if unsafe.Sizeof(uintptr(0)) == 8 {
		want = 8
	}
	if got := deviceInterfaceDetailCBSize(); got != want {
		t.Errorf("detail cbSize = %d, 期望 %d", got, want)
	}
}

func TestDecodeDevicePath(t *testing.T) {
	path := `\\?\usb#vid_ffe7&pid_0721&mi_03#8&1126a9e8&1&0003#{cdb3b5ad-293b-4663-aa36-1aae46463776}`
	encoded, err := windows.UTF16FromString(path)
	if err != nil {
		t.Fatalf("编码路径失败: %v", err)
	}

	buf := make([]byte, 4+2*len(encoded)+2)
	binary.LittleEndian.PutUint32(buf[:4], 8)
	for i, v := range encoded {
		binary.LittleEndian.PutUint16(buf[4+i*2:], v)
	}

	if got := decodeDevicePath(buf); got != path {
		t.Errorf("decodeDevicePath = %q, 期望 %q", got, path)
	}
	if got := decodeDevicePath(nil); got != "" {
		t.Errorf("空缓冲应返回空字符串, 实际 %q", got)
	}
}

func TestOptionsDefaults(t *testing.T) {
	tr := NewWinUSB(Options{})
	if tr.vid != DefaultVID {
		t.Errorf("默认 VID = 0x%04X, 期望 0x%04X", tr.vid, DefaultVID)
	}
	if tr.pid != DefaultPID {
		t.Errorf("默认 PID = 0x%04X, 期望 0x%04X", tr.pid, DefaultPID)
	}
	if !tr.attachSession {
		t.Error("默认应启用会话握手")
	}
	if tr.timeoutMS != DefaultPipeTimeoutMS {
		t.Errorf("默认超时 = %d, 期望 %d", tr.timeoutMS, DefaultPipeTimeoutMS)
	}

	disabled := false
	custom := NewWinUSB(Options{VID: 0x1234, PID: 0x5678, AttachSession: &disabled, TimeoutMS: 750})
	if custom.vid != 0x1234 || custom.pid != 0x5678 {
		t.Errorf("自定义 VID/PID 未生效: 0x%04X/0x%04X", custom.vid, custom.pid)
	}
	if custom.attachSession {
		t.Error("AttachSession=false 应关闭会话握手")
	}
	if custom.timeoutMS != 750 {
		t.Errorf("自定义超时 = %d, 期望 750", custom.timeoutMS)
	}

	enabled := true
	if tr := NewWinUSB(Options{AttachSession: &enabled}); !tr.attachSession {
		t.Error("AttachSession=true 应启用会话握手")
	}
}

func TestNotOpenBehavior(t *testing.T) {
	tr := NewWinUSB(Options{})

	if err := tr.WritePipe(0x05, []byte{0xAA}); err == nil {
		t.Error("未打开时 WritePipe 应返回错误")
	}
	if _, err := tr.ReadPipe(0x85, 8); err == nil {
		t.Error("未打开时 ReadPipe 应返回错误")
	}
	if _, err := tr.ReadPipe(0x85, 0); err == nil {
		t.Error("非法读取长度应返回错误")
	}
	if err := tr.WritePipe(0x05, nil); err == nil {
		t.Error("空写入应返回错误")
	}
	if err := tr.FlushPipes(); err == nil {
		t.Error("未打开时 FlushPipes 应返回错误")
	}
	if err := tr.ControlWrite(SessionRequestCode, SessionOpAttach, 0); err == nil {
		t.Error("未打开时 ControlWrite 应返回错误")
	}
	if err := tr.Close(); err != nil {
		t.Errorf("未打开时 Close 应返回 nil: %v", err)
	}
	if err := tr.Close(); err != nil {
		t.Errorf("重复 Close 应返回 nil: %v", err)
	}
}

type sessionRecorder struct {
	mu  sync.Mutex
	ops []uint16
}

func (r *sessionRecorder) send(op uint16) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ops = append(r.ops, op)
	return nil
}

func (r *sessionRecorder) snapshot() []uint16 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]uint16(nil), r.ops...)
}

func (r *sessionRecorder) count(op uint16) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, v := range r.ops {
		if v == op {
			n++
		}
	}
	return n
}

func TestSessionLifecycle(t *testing.T) {
	recorder := &sessionRecorder{}
	keeper := newSessionKeeper(2*time.Millisecond, recorder.send)

	keeper.start(context.Background())
	waitFor(t, time.Second, func() bool {
		return recorder.count(SessionOpKeepalive) >= 3
	})

	if err := keeper.stop(); err != nil {
		t.Fatalf("stop 失败: %v", err)
	}
	ops := recorder.snapshot()
	if len(ops) < 3 {
		t.Fatalf("会话操作过少: %v", ops)
	}
	if ops[0] != SessionOpAttach {
		t.Errorf("首个操作 = %d, 期望 ATTACH(%d)", ops[0], SessionOpAttach)
	}
	if ops[len(ops)-1] != SessionOpDetach {
		t.Errorf("最后操作 = %d, 期望 DETACH(%d)", ops[len(ops)-1], SessionOpDetach)
	}
	if got := recorder.count(SessionOpAttach); got != 1 {
		t.Errorf("ATTACH 次数 = %d, 期望 1", got)
	}
	if got := recorder.count(SessionOpDetach); got != 1 {
		t.Errorf("DETACH 次数 = %d, 期望 1", got)
	}

	before := len(recorder.snapshot())
	time.Sleep(15 * time.Millisecond)
	if after := len(recorder.snapshot()); after != before {
		t.Errorf("stop 后仍有心跳: %d -> %d", before, after)
	}
	if err := keeper.stop(); err != nil {
		t.Errorf("重复 stop 应返回 nil: %v", err)
	}
	if after := len(recorder.snapshot()); after != before {
		t.Errorf("重复 stop 不应发送操作: %d -> %d", before, after)
	}

	keeper.start(context.Background())
	waitFor(t, time.Second, func() bool {
		return recorder.count(SessionOpKeepalive) >= 4
	})
	if err := keeper.stop(); err != nil {
		t.Fatalf("重启后 stop 失败: %v", err)
	}
	ops = recorder.snapshot()
	if ops[len(ops)-1] != SessionOpDetach {
		t.Errorf("重启后最后操作 = %d, 期望 DETACH(%d)", ops[len(ops)-1], SessionOpDetach)
	}
	if got := recorder.count(SessionOpDetach); got != 2 {
		t.Errorf("重启后 DETACH 次数 = %d, 期望 2", got)
	}
}

func TestSessionKeepaliveFailure(t *testing.T) {
	var keepalives atomic.Int32
	keeper := newSessionKeeper(2*time.Millisecond, func(op uint16) error {
		if op == SessionOpKeepalive {
			keepalives.Add(1)
			return errors.New("模拟心跳失败")
		}
		return nil
	})

	keeper.start(context.Background())
	waitFor(t, time.Second, func() bool {
		return keepalives.Load() >= 3
	})
	if err := keeper.stop(); err != nil {
		t.Fatalf("心跳失败不应影响 DETACH: %v", err)
	}
}

func TestHardwareDevice(t *testing.T) {
	if os.Getenv("CTHERMAL_LIVE_TEST") == "" {
		t.Skip("设置 CTHERMAL_LIVE_TEST=1 后运行真机测试")
	}

	tr := NewWinUSB(Options{})
	path, err := tr.FindDevicePath()
	if err != nil {
		t.Fatalf("FindDevicePath 失败: %v", err)
	}
	if !strings.Contains(strings.ToLower(path), "vid_ffe7") || !strings.Contains(strings.ToLower(path), "pid_0721") {
		t.Fatalf("设备路径未匹配 VID/PID: %s", path)
	}

	if err := tr.Open(); err != nil {
		t.Fatalf("Open 失败: %v", err)
	}
	t.Cleanup(func() {
		if err := tr.Close(); err != nil {
			t.Errorf("Close 失败: %v", err)
		}
	})
	if err := tr.Open(); err != nil {
		t.Fatalf("重复 Open 应幂等: %v", err)
	}

	ping := []byte{0xAA, 0x55, 0x01, 0x00}
	if err := tr.WritePipe(0x05, ping); err != nil {
		t.Fatalf("发送 PING 失败: %v", err)
	}
	resp, err := tr.ReadPipe(0x85, 64)
	if err != nil {
		t.Fatalf("读取 PING 应答失败: %v", err)
	}
	if len(resp) < 11 || resp[0] != 0xAA || resp[1] != 0x55 || resp[2] != 0x01 || resp[3] != 0 {
		t.Fatalf("PING 应答异常: % X", resp)
	}

	time.Sleep(SessionHeartbeatInterval + 200*time.Millisecond)

	if err := tr.WritePipe(0x05, ping); err != nil {
		t.Fatalf("心跳运行期间发送失败: %v", err)
	}
	if _, err := tr.ReadPipe(0x85, 64); err != nil {
		t.Fatalf("心跳运行期间读取失败: %v", err)
	}
}

func waitFor(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("等待条件超时")
}
