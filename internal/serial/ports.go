package serial

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

const (
	vcpVID uint16 = 0xFFE7
	vcpPID uint16 = 0x0721
)

// PortInfo 描述一个可用串口及其设备信息。
type PortInfo struct {
	Device      string
	Description string
	HWID        string
}

type portSignature struct {
	pattern *regexp.Regexp
	label   string
	score   int
}

var portSignatures = []portSignature{
	{regexp.MustCompile(`(?i)CMSIS-DAP|DAPLink|0D28:0204`), "CMSIS-DAP / DAPLink", 100},
	{regexp.MustCompile(`(?i)AT-Link|2E3C:`), "AT-Link / AT32", 95},
	{regexp.MustCompile(`(?i)ST-?Link|0483:374`), "STLink", 90},
	{regexp.MustCompile(`(?i)J-?Link|1366:`), "J-Link", 90},
	{regexp.MustCompile(`(?i)CH340|CH341|CH343|1A86:`), "CH340/CH34x", 80},
	{regexp.MustCompile(`(?i)CP210|10C4:`), "CP210x", 80},
	{regexp.MustCompile(`(?i)FT232|FTDI|0403:`), "FTDI", 80},
	{regexp.MustCompile(`(?i)USB Serial|USB 串行设备|USB-SERIAL`), "USB Serial", 70},
}

// ClassifyPort 按描述与 HWID 识别调试器或 USB 串口芯片。
func ClassifyPort(description, hwid string) (string, int) {
	target := description + " " + hwid
	for _, sig := range portSignatures {
		if sig.pattern.MatchString(target) {
			return sig.label, sig.score
		}
	}
	return "", 0
}

// FindVCPPort 按 VID/PID 查找固件枚举出的 USB 虚拟串口。
func FindVCPPort(ports []PortInfo, vid, pid uint16) (PortInfo, bool) {
	pnpTag := fmt.Sprintf("VID_%04X&PID_%04X", vid, pid)
	instanceTag := fmt.Sprintf("VID:PID=%04X:%04X", vid, pid)
	for _, port := range ports {
		hwid := strings.ToUpper(port.HWID)
		if strings.Contains(hwid, pnpTag) || strings.Contains(hwid, instanceTag) {
			return port, true
		}
	}
	return PortInfo{}, false
}

// ResolvePort 解析显式端口、虚拟串口或自动匹配的串口。
func ResolvePort(ports []PortInfo, requested string, vcp bool) (string, string, error) {
	if vcp {
		port, ok := FindVCPPort(ports, vcpVID, vcpPID)
		if !ok {
			return "", "", errors.New("未找到 C-thermal 的 USB 虚拟串口，请确认设备已连接且固件已包含 CDC 功能")
		}
		hint := fmt.Sprintf("[monitor] 已按 VID:PID=%04X:%04X 选中虚拟串口: %s", vcpVID, vcpPID, port.Device)
		return port.Device, hint, nil
	}

	if requested != "" {
		return requested, "", nil
	}

	sorted := append([]PortInfo(nil), ports...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Device < sorted[j].Device })

	if len(sorted) == 0 {
		return "", "", errors.New("未检测到任何可用串口，请检查调试器/USB 连接或使用 --port 指定")
	}

	if len(sorted) == 1 {
		sole := sorted[0]
		hint := fmt.Sprintf("[monitor] 自动选择唯一串口: %s", describePort(sole))
		return sole.Device, hint, nil
	}

	type scoredPort struct {
		score int
		label string
		port  PortInfo
	}

	var scored []scoredPort
	for _, port := range sorted {
		label, score := ClassifyPort(port.Description, port.HWID)
		if score > 0 {
			scored = append(scored, scoredPort{score: score, label: label, port: port})
		}
	}

	if len(scored) > 0 {
		maxScore := 0
		for _, item := range scored {
			if item.score > maxScore {
				maxScore = item.score
			}
		}
		var top []scoredPort
		for _, item := range scored {
			if item.score == maxScore {
				top = append(top, item)
			}
		}
		if len(top) == 1 {
			best := top[0]
			hint := fmt.Sprintf("[monitor] 自动选择最匹配串口: %s (%s)", describePort(best.port), best.label)
			return best.port.Device, hint, nil
		}
	}

	var message strings.Builder
	message.WriteString("存在多个串口且无法唯一自动匹配，请通过 --port 显式指定：")
	for _, port := range sorted {
		label, _ := ClassifyPort(port.Description, port.HWID)
		fmt.Fprintf(&message, "\n  - %s: %s", port.Device, port.Description)
		if label != "" {
			fmt.Fprintf(&message, " [%s]", label)
		}
	}
	return "", "", errors.New(message.String())
}

func describePort(port PortInfo) string {
	if port.Description == "" {
		return port.Device
	}
	return port.Device + " (" + port.Description + ")"
}
