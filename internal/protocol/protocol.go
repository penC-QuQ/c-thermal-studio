package protocol

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Transport 抽象设备的 bulk 管道与 EP0 控制传输。
type Transport interface {
	Open() error
	Close() error
	WritePipe(ep byte, data []byte) error
	ReadPipe(ep byte, maxLen int) ([]byte, error)
	FlushPipes(eps ...byte) error
	ControlWrite(request byte, value, index uint16) error
}

const (
	EpCtrlOut byte = 0x05
	EpCtrlIn  byte = 0x85
	EpDataIn  byte = 0x86

	FrameMagic0 byte = 0xAA
	FrameMagic1 byte = 0x55

	CmdPing             byte = 0x01
	CmdKeySim           byte = 0x02
	CmdSettingsGet      byte = 0x03
	CmdSettingsSet      byte = 0x04
	CmdScreenReadChunk  byte = 0x05
	CmdRebootBootloader byte = 0x06
	CmdThermalRead      byte = 0x07
)

const (
	ScreenWidth      = 320
	ScreenHeight     = 240
	ScreenRawBytes   = ScreenWidth * ScreenHeight * 2
	ScreenChunkBytes = 30720
)

const (
	ParamShowMax byte = iota
	ParamShowMin
	ParamShowCenter
	ParamShowHistogram
	ParamStyle
	ParamFPS
	ParamDate
	ParamTime
	ParamBacklight
	ParamEmissivity
	ParamReset
	ParamLanguage
	ParamScaleAlgorithm
)

type Key byte

const (
	KeyLeft  Key = 1
	KeyRight Key = 2
	KeyEnter Key = 3
	KeyPower Key = 4
)

// ParseKey 把按键名称转换为协议按键编号。
func ParseKey(name string) (Key, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "left":
		return KeyLeft, nil
	case "right":
		return KeyRight, nil
	case "enter", "up", "click":
		return KeyEnter, nil
	case "power", "snap":
		return KeyPower, nil
	default:
		return 0, fmt.Errorf("未知按键名称: %q（支持 left/right/enter/up/click/power/snap）", name)
	}
}

type GradientStyle byte

const (
	StyleIron     GradientStyle = 0
	StyleRainbow  GradientStyle = 1
	StyleWhiteHot GradientStyle = 2
	StyleBlackHot GradientStyle = 3
)

func (s GradientStyle) String() string {
	switch s {
	case StyleIron:
		return "iron"
	case StyleRainbow:
		return "rainbow"
	case StyleWhiteHot:
		return "white_hot"
	case StyleBlackHot:
		return "black_hot"
	default:
		return fmt.Sprintf("GradientStyle(%d)", byte(s))
	}
}

// ParseGradientStyle 解析伪彩方案名称或编号。
func ParseGradientStyle(name string) (GradientStyle, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "iron", "0":
		return StyleIron, nil
	case "rainbow", "1":
		return StyleRainbow, nil
	case "white_hot", "white", "2":
		return StyleWhiteHot, nil
	case "black_hot", "black", "3":
		return StyleBlackHot, nil
	default:
		return 0, fmt.Errorf("未知伪彩方案: %q（支持 iron/rainbow/white_hot/black_hot）", name)
	}
}

type FPSLevel byte

const (
	FPS0_5 FPSLevel = 0
	FPS1   FPSLevel = 1
	FPS2   FPSLevel = 2
	FPS4   FPSLevel = 3
	FPS8   FPSLevel = 4
	FPS16  FPSLevel = 5
	FPS32  FPSLevel = 6
	FPS64  FPSLevel = 7
)

var fpsHzTable = [8]float64{0.5, 1, 2, 4, 8, 16, 32, 64}

// Hz 返回刷新率档位对应的频率。
func (l FPSLevel) Hz() float64 {
	if int(l) >= len(fpsHzTable) {
		return 0
	}
	return fpsHzTable[l]
}

// ClosestFPSLevel 选择与给定频率最接近的刷新率档位。
func ClosestFPSLevel(hz float64) FPSLevel {
	best := FPS0_5
	bestDiff := math.Inf(1)
	for level, value := range fpsHzTable {
		diff := math.Abs(hz - value)
		if diff < bestDiff {
			best = FPSLevel(level)
			bestDiff = diff
		}
	}
	return best
}

type Language byte

const (
	LanguageEN Language = 0
	LanguageZH Language = 1
)

func (l Language) String() string {
	switch l {
	case LanguageEN:
		return "en"
	case LanguageZH:
		return "zh"
	default:
		return "Language(" + strconv.Itoa(int(l)) + ")"
	}
}

// ParseLanguage 解析语言名称或编号。
func ParseLanguage(name string) (Language, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "en", "english", "0":
		return LanguageEN, nil
	case "zh", "zh_cn", "cn", "chinese", "1":
		return LanguageZH, nil
	default:
		return 0, fmt.Errorf("未知语言: %q（支持 en/zh）", name)
	}
}

type ScaleAlgorithm byte

const (
	ScaleNearestNeighbor ScaleAlgorithm = 0
	ScaleBilinearFast    ScaleAlgorithm = 1
)

func (s ScaleAlgorithm) String() string {
	switch s {
	case ScaleNearestNeighbor:
		return "nearest"
	case ScaleBilinearFast:
		return "bilinear"
	default:
		return fmt.Sprintf("ScaleAlgorithm(%d)", byte(s))
	}
}
