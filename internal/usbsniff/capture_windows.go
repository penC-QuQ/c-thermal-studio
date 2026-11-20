//go:build windows

package usbsniff

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

const createNoWindow = 0x08000000

var isUserAnAdmin = windows.NewLazySystemDLL("shell32.dll").NewProc("IsUserAnAdmin")

// IsAdmin 报告当前进程是否具备管理员令牌。
func IsAdmin() bool {
	result, _, _ := isUserAnAdmin.Call()
	return result != 0
}

// RelaunchAsAdminWait 通过 PowerShell RunAs 重新拉起当前程序并等待其退出。
func RelaunchAsAdminWait(args []string, logPath string) (int, error) {
	exe, err := os.Executable()
	if err != nil {
		return -1, fmt.Errorf("获取当前可执行文件失败：%w", err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		cwd = "."
	}
	script := "$ErrorActionPreference = 'Stop'\n" +
		fmt.Sprintf(
			"$p = Start-Process -FilePath '%s' -ArgumentList '%s' -WorkingDirectory '%s' -Verb RunAs -Wait -PassThru -WindowStyle Hidden\n",
			psQuote(exe), psQuote(quoteWindowsArgs(args)), psQuote(cwd),
		) +
		"exit $p.ExitCode\n"

	file, err := os.CreateTemp("", "usbsniff_*.ps1")
	if err != nil {
		return -1, fmt.Errorf("创建临时脚本失败：%w", err)
	}
	psPath := file.Name()
	defer os.Remove(psPath)
	if _, err := file.WriteString("\ufeff" + script); err != nil {
		file.Close()
		return -1, fmt.Errorf("写入临时脚本失败：%w", err)
	}
	file.Close()

	cmd := exec.Command("powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", psPath)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	runErr := cmd.Run()
	if cmd.ProcessState == nil {
		return -1, fmt.Errorf("启动 PowerShell 失败：%w", runErr)
	}
	rc := cmd.ProcessState.ExitCode()
	if rc != 0 && !fileExists(logPath) {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = strings.TrimSpace(stdout.String())
		}
		if detail == "" && runErr != nil {
			detail = runErr.Error()
		}
		return rc, fmt.Errorf("提权失败（rc=%d）：%s", rc, truncateText(detail, 300))
	}
	return rc, nil
}

// FindTool 按 环境变量 -> 默认路径 -> PATH 的顺序查找外部工具。
func FindTool(envName, defaultPath, exeName string) string {
	if override := os.Getenv(envName); override != "" && fileExists(override) {
		return override
	}
	if fileExists(defaultPath) {
		return defaultPath
	}
	if path, err := exec.LookPath(exeName); err == nil {
		return path
	}
	return ""
}

type CaptureProc struct {
	cmd     *exec.Cmd
	outPath string
	done    chan struct{}
}

// StartCapture 启动一个无窗口的 USBPcapCMD 抓包进程，并等待它开始写文件。
func StartCapture(captureExe string, hub int, outPath string, snaplen int, deviceAddr int) (*CaptureProc, error) {
	if captureExe == "" {
		return nil, fmt.Errorf("未找到 USBPcapCMD.exe")
	}
	_ = os.Remove(outPath)

	args := []string{
		"-d", fmt.Sprintf(`\\.\USBPcap%d`, hub),
		"-s", strconv.Itoa(snaplen),
		"-b", "67108864",
		"-o", outPath,
		"--inject-descriptors",
	}
	if deviceAddr > 0 {
		args = append(args, "--devices", strconv.Itoa(deviceAddr))
	} else {
		args = append(args, "-A")
	}

	cmd := exec.Command(captureExe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("启动 USBPcapCMD 失败：%w", err)
	}

	proc := &CaptureProc{cmd: cmd, outPath: outPath, done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(proc.done)
	}()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if proc.exited() {
			return nil, fmt.Errorf("USBPcapCMD 退出（码 %d），无法在 USBPcap%d 上抓包", proc.exitCode(), hub)
		}
		if info, err := os.Stat(outPath); err == nil && info.Size() > 0 {
			return proc, nil
		}
		time.Sleep(50 * time.Millisecond)
	}

	proc.Stop()
	return nil, fmt.Errorf("USBPcapCMD 在 USBPcap%d 上 3 秒内没有开始写入数据", hub)
}

func (p *CaptureProc) Stop() {
	if p == nil || p.exited() {
		return
	}
	_ = p.cmd.Process.Kill()
	select {
	case <-p.done:
		return
	case <-time.After(3 * time.Second):
	}

	kill := exec.Command("taskkill", "/F", "/PID", strconv.Itoa(p.cmd.Process.Pid))
	kill.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	_ = kill.Run()
	select {
	case <-p.done:
	case <-time.After(3 * time.Second):
	}
}

func (p *CaptureProc) exited() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

func (p *CaptureProc) exitCode() int {
	if p.cmd.ProcessState == nil {
		return -1
	}
	return p.cmd.ProcessState.ExitCode()
}

// ProbeHubs 逐个根集线器短抓，返回 {集线器号: [VID 列表]}。
func ProbeHubs(captureExe string, maxHub int, probeDur time.Duration, workdir string) map[int][]string {
	result := map[int][]string{}
	for hub := 1; hub <= maxHub; hub++ {
		probe := filepath.Join(workdir, fmt.Sprintf("probe_hub%d.pcap", hub))
		proc, err := StartCapture(captureExe, hub, probe, 64, 0)
		if err != nil {
			continue
		}
		time.Sleep(probeDur)
		proc.Stop()
		time.Sleep(150 * time.Millisecond)

		if raw, err := os.ReadFile(probe); err == nil {
			if vids := ScanVIDs(raw); len(vids) > 0 {
				result[hub] = vids
			}
		}
		_ = os.Remove(probe)
	}
	return result
}

// FindDeviceHub 找到挂着 C-thermal 的根集线器号，找不到返回 0。
func FindDeviceHub(captureExe string, maxHub int, workdir string) int {
	for hub := 1; hub <= maxHub; hub++ {
		probe := filepath.Join(workdir, fmt.Sprintf("find_hub%d.pcap", hub))
		proc, err := StartCapture(captureExe, hub, probe, 256, 0)
		if err != nil {
			continue
		}
		time.Sleep(1200 * time.Millisecond)
		proc.Stop()
		time.Sleep(150 * time.Millisecond)

		hit := false
		if raw, err := os.ReadFile(probe); err == nil {
			hit = bytes.Contains(raw, VIDPIDBytes[:])
		}
		_ = os.Remove(probe)
		if hit {
			return hub
		}
	}
	return 0
}

var tsharkFields = []string{
	"frame.number",
	"frame.time_relative",
	"usb.device_address",
	"usb.endpoint_address",
	"usb.transfer_type",
	"usb.data_len",
	"usb.capdata",
	"usb.idVendor",
	"usb.idProduct",
	"usbms.dCBWSignature",
	"usbms.dCBWTag",
	"usbms.dCBWDataTransferLength",
	"usbms.dCBWFlags",
	"usbms.dCBWLUN",
	"usbms.dCSWSignature",
	"usbms.dCSWDataResidue",
	"usbms.dCSWStatus",
	"_ws.col.Info",
}

// ReadFrames 调用 tshark 把 pcap 摊平成帧字段列表。
func ReadFrames(tshark, pcapPath string) ([]Frame, error) {
	if tshark == "" {
		return nil, fmt.Errorf("找不到 tshark.exe，无法解析 pcap；请安装 Wireshark 或设置环境变量 USB_SNIFF_TSHARK")
	}
	args := []string{"-r", pcapPath, "-T", "fields", "-E", "separator=\t", "-E", "occurrence=f"}
	for _, field := range tsharkFields {
		args = append(args, "-e", field)
	}

	cmd := exec.Command(tshark, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil && stdout.Len() == 0 {
		return nil, fmt.Errorf("tshark 解析失败：%s", truncateText(strings.TrimSpace(stderr.String()), 400))
	}

	text := strings.ReplaceAll(stdout.String(), "\r\n", "\n")
	frames := []Frame{}
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		for len(parts) < len(tsharkFields) {
			parts = append(parts, "")
		}
		frames = append(frames, frameFromFields(parts))
	}
	return frames, nil
}

func frameFromFields(parts []string) Frame {
	return Frame{
		Number:                atoiOr(parts[0], 0),
		TimeRelative:          parseFloat(parts[1]),
		DeviceAddress:         atoiOr(parts[2], -1),
		EndpointAddress:       parseEndpoint(parts[3]),
		TransferType:          atoiOr(parts[4], 0),
		DataLen:               atoiOr(parts[5], 0),
		CapData:               parseHexBytes(parts[6]),
		IDVendor:              uint16(parseUint(parts[7])),
		IDProduct:             uint16(parseUint(parts[8])),
		CBWSignature:          strings.TrimSpace(parts[9]),
		CBWTag:                uint32(parseUint(parts[10])),
		CBWDataTransferLength: uint32(parseUint(parts[11])),
		CBWFlags:              uint8(parseUint(parts[12])),
		CBWLUN:                uint8(parseUint(parts[13])),
		CSWSignature:          strings.TrimSpace(parts[14]),
		CSWDataResidue:        uint32(parseUint(parts[15])),
		CSWStatus:             uint8(parseUint(parts[16])),
		Info:                  parts[17],
	}
}

func parseEndpoint(text string) int {
	text = strings.ToLower(strings.TrimSpace(text))
	if text == "" {
		return -1
	}
	if strings.HasPrefix(text, "0x") {
		value, err := strconv.ParseUint(text[2:], 16, 32)
		if err != nil {
			return -1
		}
		return int(value)
	}
	value, err := strconv.Atoi(text)
	if err != nil {
		return -1
	}
	return value
}

func parseHexBytes(text string) []byte {
	replacer := strings.NewReplacer(":", "", " ", "", "-", "")
	cleaned := replacer.Replace(strings.TrimSpace(text))
	if cleaned == "" || len(cleaned)%2 != 0 {
		return nil
	}
	data, err := hex.DecodeString(cleaned)
	if err != nil {
		return nil
	}
	return data
}

func atoiOr(text string, fallback int) int {
	text = strings.TrimSpace(text)
	if text == "" {
		return fallback
	}
	value, err := strconv.Atoi(text)
	if err != nil {
		return fallback
	}
	return value
}

func parseFloat(text string) float64 {
	value, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	if err != nil {
		return 0
	}
	return value
}

func parseUint(text string) uint64 {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0
	}
	for _, base := range []int{0, 10, 16} {
		if value, err := strconv.ParseUint(text, base, 64); err == nil {
			return value
		}
	}
	return 0
}

func fileExists(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func truncateText(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}

func psQuote(text string) string {
	return strings.ReplaceAll(text, "'", "''")
}

func quoteWindowsArgs(args []string) string {
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = quoteWinArg(arg)
	}
	return strings.Join(quoted, " ")
}

func quoteWinArg(arg string) string {
	if arg == "" {
		return `""`
	}
	if !strings.ContainsAny(arg, " \t\n\v\"") {
		return arg
	}
	var builder strings.Builder
	builder.WriteByte('"')
	backslashes := 0
	for _, r := range arg {
		switch r {
		case '\\':
			backslashes++
		case '"':
			builder.WriteString(strings.Repeat(`\`, backslashes*2+1))
			builder.WriteByte('"')
			backslashes = 0
		default:
			if backslashes > 0 {
				builder.WriteString(strings.Repeat(`\`, backslashes))
				backslashes = 0
			}
			builder.WriteRune(r)
		}
	}
	if backslashes > 0 {
		builder.WriteString(strings.Repeat(`\`, backslashes*2))
	}
	builder.WriteByte('"')
	return builder.String()
}
