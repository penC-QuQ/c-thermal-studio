//go:build windows

package serial

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"time"
	"unsafe"
)

func TestClassifyPort(t *testing.T) {
	tests := []struct {
		name  string
		desc  string
		hwid  string
		label string
		score int
	}{
		{"cmsis-dap", "CMSIS-DAP Debugger", "", "CMSIS-DAP / DAPLink", 100},
		{"daplink", "", "USB VID:PID=0D28:0204", "CMSIS-DAP / DAPLink", 100},
		{"at-link", "AT-Link-EZ", "", "AT-Link / AT32", 95},
		{"at32", "", "USB VID:PID=2E3C:8000", "AT-Link / AT32", 95},
		{"stlink", "ST-Link Debugger", "", "STLink", 90},
		{"stlink-no-dash", "STLINK-V3", "", "STLink", 90},
		{"stlink-hwid", "", "USB VID:PID=0483:374B", "STLink", 90},
		{"jlink", "J-Link OB", "", "J-Link", 90},
		{"jlink-no-dash", "JLINK", "", "J-Link", 90},
		{"jlink-hwid", "", "USB VID:PID=1366:0101", "J-Link", 90},
		{"ch340", "USB-SERIAL CH340", "", "CH340/CH34x", 80},
		{"ch341", "", "USB VID:PID=1A86:5523", "CH340/CH34x", 80},
		{"ch343", "CH343 USB UART", "", "CH340/CH34x", 80},
		{"cp210", "CP2102 USB to UART Bridge", "", "CP210x", 80},
		{"cp210-hwid", "", "USB VID:PID=10C4:EA60", "CP210x", 80},
		{"ft232", "FT232R USB UART", "", "FTDI", 80},
		{"ftdi", "FTDI FT4232H", "", "FTDI", 80},
		{"ftdi-hwid", "", "USB VID:PID=0403:6001", "FTDI", 80},
		{"usb-serial", "USB Serial Port", "", "USB Serial", 70},
		{"usb-serial-cn", "USB 串行设备 (COM5)", "", "USB Serial", 70},
		{"usb-serial-dash", "USB-SERIAL CH340 (COM3)", "", "CH340/CH34x", 80},
		{"priority", "USB Serial CH340", "", "CH340/CH34x", 80},
		{"no-match", "Standard Serial Port", "ACPI\\PNP0501", "", 0},
		{"empty", "", "", "", 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			label, score := ClassifyPort(tt.desc, tt.hwid)
			if label != tt.label || score != tt.score {
				t.Fatalf("ClassifyPort(%q, %q) = (%q, %d), want (%q, %d)",
					tt.desc, tt.hwid, label, score, tt.label, tt.score)
			}
		})
	}
}

func TestFindVCPPort(t *testing.T) {
	pnp := PortInfo{Device: "COM5", HWID: `USB\VID_FFE7&PID_0721&MI_02\6&1A2B3C4D&0&0002`}
	instance := PortInfo{Device: "COM6", HWID: "USB VID:PID=FFE7:0721 SER=0123456789"}

	ports := []PortInfo{
		{Device: "COM3", HWID: "USB VID:PID=1234:5678"},
		pnp,
		instance,
	}

	got, ok := FindVCPPort(ports, vcpVID, vcpPID)
	if !ok || got.Device != "COM5" {
		t.Fatalf("FindVCPPort = (%+v, %v), want COM5", got, ok)
	}

	got, ok = FindVCPPort([]PortInfo{instance}, vcpVID, vcpPID)
	if !ok || got.Device != "COM6" {
		t.Fatalf("FindVCPPort colon form = (%+v, %v), want COM6", got, ok)
	}

	lower := PortInfo{Device: "COM7", HWID: "usb\\vid_ffe7&pid_0721&mi_00"}
	got, ok = FindVCPPort([]PortInfo{lower}, vcpVID, vcpPID)
	if !ok || got.Device != "COM7" {
		t.Fatalf("FindVCPPort lowercase = (%+v, %v), want COM7", got, ok)
	}

	if _, ok := FindVCPPort([]PortInfo{{Device: "COM8", HWID: "USB VID:PID=FFE7:0722"}}, vcpVID, vcpPID); ok {
		t.Fatal("FindVCPPort matched wrong PID")
	}
	if _, ok := FindVCPPort(nil, vcpVID, vcpPID); ok {
		t.Fatal("FindVCPPort matched empty list")
	}
}

func TestResolvePortRequested(t *testing.T) {
	got, hint, err := ResolvePort(nil, "COM9", false)
	if err != nil {
		t.Fatalf("ResolvePort: %v", err)
	}
	if got != "COM9" || hint != "" {
		t.Fatalf("ResolvePort = (%q, %q), want (COM9, \"\")", got, hint)
	}
}

func TestResolvePortVCP(t *testing.T) {
	ports := []PortInfo{
		{Device: "COM2", Description: "USB Serial Port"},
		{Device: "COM5", Description: "USB 串行设备", HWID: `USB\VID_FFE7&PID_0721&MI_02`},
	}

	got, hint, err := ResolvePort(ports, "COM9", true)
	if err != nil {
		t.Fatalf("ResolvePort vcp: %v", err)
	}
	if got != "COM5" {
		t.Fatalf("ResolvePort vcp = %q, want COM5", got)
	}
	if !strings.Contains(hint, "FFE7") || !strings.Contains(hint, "COM5") {
		t.Fatalf("ResolvePort vcp hint = %q", hint)
	}

	if _, _, err := ResolvePort(ports, "", true); err != nil {
		t.Fatalf("ResolvePort vcp without requested: %v", err)
	}
}

func TestResolvePortVCPMissing(t *testing.T) {
	_, _, err := ResolvePort([]PortInfo{{Device: "COM3", HWID: "USB VID:PID=1234:5678"}}, "", true)
	if err == nil || !strings.Contains(err.Error(), "虚拟串口") {
		t.Fatalf("ResolvePort vcp missing error = %v", err)
	}
}

func TestResolvePortSingle(t *testing.T) {
	ports := []PortInfo{{Device: "COM7", Description: "USB Serial Port", HWID: "USB VID:PID=1234:5678"}}
	got, hint, err := ResolvePort(ports, "", false)
	if err != nil {
		t.Fatalf("ResolvePort single: %v", err)
	}
	if got != "COM7" {
		t.Fatalf("ResolvePort single = %q, want COM7", got)
	}
	if !strings.Contains(hint, "自动选择唯一串口") {
		t.Fatalf("ResolvePort single hint = %q", hint)
	}
}

func TestResolvePortBestMatch(t *testing.T) {
	ports := []PortInfo{
		{Device: "COM4", Description: "USB Serial Port", HWID: "USB VID:PID=1234:5678"},
		{Device: "COM3", Description: "USB-SERIAL CH340", HWID: "USB VID:PID=1A86:7523"},
	}

	got, hint, err := ResolvePort(ports, "", false)
	if err != nil {
		t.Fatalf("ResolvePort best: %v", err)
	}
	if got != "COM3" {
		t.Fatalf("ResolvePort best = %q, want COM3", got)
	}
	if !strings.Contains(hint, "自动选择最匹配串口") || !strings.Contains(hint, "CH340") {
		t.Fatalf("ResolvePort best hint = %q", hint)
	}
}

func TestResolvePortAmbiguous(t *testing.T) {
	ports := []PortInfo{
		{Device: "COM3", Description: "USB-SERIAL CH340", HWID: "USB VID:PID=1A86:7523"},
		{Device: "COM4", Description: "CP2102 USB to UART Bridge", HWID: "USB VID:PID=10C4:EA60"},
	}

	_, _, err := ResolvePort(ports, "", false)
	if err == nil {
		t.Fatal("ResolvePort ambiguous should fail")
	}
	if !strings.Contains(err.Error(), "存在多个串口") {
		t.Fatalf("ResolvePort ambiguous error = %v", err)
	}
	if !strings.Contains(err.Error(), "COM3") || !strings.Contains(err.Error(), "COM4") {
		t.Fatalf("ResolvePort ambiguous list = %v", err)
	}
}

func TestResolvePortNoPorts(t *testing.T) {
	_, _, err := ResolvePort(nil, "", false)
	if err == nil || !strings.Contains(err.Error(), "未检测到任何可用串口") {
		t.Fatalf("ResolvePort no ports error = %v", err)
	}
}

func TestResolvePortNoSignature(t *testing.T) {
	ports := []PortInfo{
		{Device: "COM3", Description: "Standard Serial Port", HWID: "ACPI\\PNP0501"},
		{Device: "COM4", Description: "Another Serial Port", HWID: "ACPI\\PNP0501"},
	}
	_, _, err := ResolvePort(ports, "", false)
	if err == nil || !strings.Contains(err.Error(), "存在多个串口") {
		t.Fatalf("ResolvePort no signature error = %v", err)
	}
}

func TestCheckLineConditions(t *testing.T) {
	kind, token, ok := CheckLineConditions("boot FAIL boom", "READY", []string{"", "FAIL"})
	if !ok || kind != "fail" || token != "FAIL" {
		t.Fatalf("CheckLineConditions fail = (%q, %q, %v)", kind, token, ok)
	}

	kind, token, ok = CheckLineConditions("system READY now", "READY", []string{"FAIL"})
	if !ok || kind != "until" || token != "READY" {
		t.Fatalf("CheckLineConditions until = (%q, %q, %v)", kind, token, ok)
	}

	kind, token, ok = CheckLineConditions("FAIL READY", "READY", []string{"FAIL"})
	if !ok || kind != "fail" || token != "FAIL" {
		t.Fatalf("CheckLineConditions precedence = (%q, %q, %v)", kind, token, ok)
	}

	if kind, token, ok = CheckLineConditions("ready", "READY", nil); ok {
		t.Fatalf("CheckLineConditions should be case-sensitive, got (%q, %q)", kind, token)
	}

	if kind, token, ok = CheckLineConditions("nothing", "", nil); ok || kind != "" || token != "" {
		t.Fatalf("CheckLineConditions no match = (%q, %q, %v)", kind, token, ok)
	}
}

func TestMonitorReaderUntil(t *testing.T) {
	var out bytes.Buffer
	result := MonitorReader(context.Background(), strings.NewReader("boot\nREADY\nmore\n"), MonitorOptions{
		Duration: time.Second,
		Until:    "READY",
		Out:      &out,
	})

	if result.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0 (status %q)", result.ExitCode, result.Status)
	}
	if result.Lines != 2 {
		t.Fatalf("Lines = %d, want 2", result.Lines)
	}
	if !strings.Contains(result.Status, "READY") || !strings.Contains(result.Status, "提前结束") {
		t.Fatalf("Status = %q", result.Status)
	}
	if !strings.Contains(out.String(), "[+") || !strings.Contains(out.String(), "READY") {
		t.Fatalf("output = %q", out.String())
	}
	if strings.Contains(out.String(), "more") {
		t.Fatalf("output should stop at until match, got %q", out.String())
	}
}

func TestMonitorReaderFailOn(t *testing.T) {
	var out bytes.Buffer
	result := MonitorReader(context.Background(), strings.NewReader("boot\nFAIL boom\nREADY\n"), MonitorOptions{
		Duration: time.Second,
		Until:    "READY",
		FailOn:   []string{"FAIL"},
		Out:      &out,
	})

	if result.ExitCode != 1 {
		t.Fatalf("ExitCode = %d, want 1 (status %q)", result.ExitCode, result.Status)
	}
	if result.Lines != 2 {
		t.Fatalf("Lines = %d, want 2", result.Lines)
	}
	if !strings.Contains(result.Status, "FAIL") || !strings.Contains(result.Status, "失败关键字") {
		t.Fatalf("Status = %q", result.Status)
	}
}

func TestMonitorReaderTimeout(t *testing.T) {
	pr, pw := io.Pipe()
	defer pw.Close()

	var out bytes.Buffer
	results := make(chan MonitorResult, 1)
	go func() {
		results <- MonitorReader(context.Background(), pr, MonitorOptions{
			Duration: 100 * time.Millisecond,
			Until:    "READY",
			Out:      &out,
		})
	}()

	if _, err := pw.Write([]byte("boot\n")); err != nil {
		t.Fatalf("write pipe: %v", err)
	}

	result := <-results
	pr.Close()

	if result.ExitCode != 1 {
		t.Fatalf("ExitCode = %d, want 1 (status %q)", result.ExitCode, result.Status)
	}
	if result.Lines != 1 {
		t.Fatalf("Lines = %d, want 1", result.Lines)
	}
	if !strings.Contains(result.Status, "监听超时") || !strings.Contains(result.Status, "READY") {
		t.Fatalf("Status = %q", result.Status)
	}
}

func TestMonitorReaderTimeoutWithoutUntil(t *testing.T) {
	var out bytes.Buffer
	result := MonitorReader(context.Background(), strings.NewReader("boot\ntail"), MonitorOptions{
		Duration: 50 * time.Millisecond,
		Out:      &out,
	})

	if result.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0 (status %q)", result.ExitCode, result.Status)
	}
	if result.Lines != 2 {
		t.Fatalf("Lines = %d, want 2", result.Lines)
	}
	if result.Status != "监听超时结束" {
		t.Fatalf("Status = %q", result.Status)
	}
	if !strings.Contains(out.String(), "tail") {
		t.Fatalf("output = %q", out.String())
	}
}

func TestMonitorReaderCancel(t *testing.T) {
	pr, pw := io.Pipe()
	defer pw.Close()
	defer pr.Close()

	ctx, cancel := context.WithCancel(context.Background())
	results := make(chan MonitorResult, 1)
	go func() {
		results <- MonitorReader(ctx, pr, MonitorOptions{
			Duration: time.Second,
			Until:    "READY",
			Out:      io.Discard,
		})
	}()

	if _, err := pw.Write([]byte("hello\n")); err != nil {
		t.Fatalf("write pipe: %v", err)
	}
	cancel()

	select {
	case result := <-results:
		if result.ExitCode != 130 {
			t.Fatalf("ExitCode = %d, want 130 (status %q)", result.ExitCode, result.Status)
		}
		if !strings.Contains(result.Status, "用户中断") {
			t.Fatalf("Status = %q", result.Status)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("MonitorReader did not return after context cancellation")
	}
}

func TestDCBLayout(t *testing.T) {
	if got := unsafe.Sizeof(dcb{}); got != 28 {
		t.Fatalf("sizeof(DCB) = %d, want 28", got)
	}

	offsets := []struct {
		name string
		got  uintptr
		want uintptr
	}{
		{"BaudRate", unsafe.Offsetof(dcb{}.BaudRate), 4},
		{"Flags", unsafe.Offsetof(dcb{}.Flags), 8},
		{"ByteSize", unsafe.Offsetof(dcb{}.ByteSize), 18},
		{"EvtChar", unsafe.Offsetof(dcb{}.EvtChar), 25},
		{"wReserved1", unsafe.Offsetof(dcb{}.wReserved1), 26},
	}
	for _, item := range offsets {
		if item.got != item.want {
			t.Errorf("offset of DCB.%s = %d, want %d", item.name, item.got, item.want)
		}
	}

	if unsafe.Sizeof(commTimeouts{}) != 20 {
		t.Fatalf("sizeof(COMMTIMEOUTS) = %d, want 20", unsafe.Sizeof(commTimeouts{}))
	}
}

func TestListPorts(t *testing.T) {
	ports, err := ListPorts()
	if err != nil {
		t.Fatalf("ListPorts: %v", err)
	}

	seen := make(map[string]bool)
	for i, port := range ports {
		key := strings.ToUpper(port.Device)
		if seen[key] {
			t.Errorf("duplicate device %q", port.Device)
		}
		seen[key] = true
		if i > 0 && ports[i-1].Device > port.Device {
			t.Errorf("ports not sorted: %q before %q", ports[i-1].Device, port.Device)
		}
	}

	t.Logf("检测到 %d 个串口", len(ports))
	for _, port := range ports {
		t.Logf("%s | %s | %s", port.Device, port.Description, port.HWID)
	}
}
