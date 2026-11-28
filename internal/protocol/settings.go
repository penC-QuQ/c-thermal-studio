package protocol

import (
	"encoding/binary"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Settings struct {
	ShowMax           bool
	ShowMin           bool
	ShowCenter        bool
	ShowHistogram     bool
	Style             GradientStyle
	FPS               FPSLevel
	Year              int
	Month             int
	Day               int
	Hour              int
	Minute            int
	Second            int
	Backlight         uint16
	Emissivity        float32
	Language          Language
	ScaleAlgorithm    ScaleAlgorithm
	HasScaleAlgorithm bool
}

type SettingsPatch struct {
	ShowMax        *bool
	ShowMin        *bool
	ShowCenter     *bool
	ShowHistogram  *bool
	Style          *GradientStyle
	FPS            *FPSLevel
	FPSHz          *float64
	SyncTime       *bool
	Date           *string
	Time           *string
	Backlight      *uint16
	Emissivity     *float32
	Reset          *bool
	Language       *Language
	ScaleAlgorithm *ScaleAlgorithm
}

type settingOp struct {
	id    byte
	value uint32
}

// GetSettings 读取设备全部参数，兼容 40、44 与 48 字节应答。
func (c *Client) GetSettings() (Settings, error) {
	resp, err := c.request(CmdSettingsGet, nil, 40)
	if err != nil {
		return Settings{}, err
	}

	language := LanguageZH
	if len(resp) >= 44 {
		language = Language(binary.LittleEndian.Uint32(resp[40:44]))
	}

	out := Settings{
		ShowMax:       binary.LittleEndian.Uint32(resp[4:8]) != 0,
		ShowMin:       binary.LittleEndian.Uint32(resp[8:12]) != 0,
		ShowCenter:    binary.LittleEndian.Uint32(resp[12:16]) != 0,
		ShowHistogram: binary.LittleEndian.Uint32(resp[16:20]) != 0,
		Style:         GradientStyle(binary.LittleEndian.Uint32(resp[20:24])),
		FPS:           FPSLevel(binary.LittleEndian.Uint32(resp[24:28])),
		Year:          2000 + int(resp[28]),
		Month:         int(resp[29]),
		Day:           int(resp[30]),
		Hour:          int(resp[31]),
		Minute:        int(resp[32]),
		Second:        int(resp[33]),
		Backlight:     binary.LittleEndian.Uint16(resp[34:36]),
		Emissivity:    math.Float32frombits(binary.LittleEndian.Uint32(resp[36:40])),
		Language:      language,
	}
	if len(resp) >= 48 {
		out.ScaleAlgorithm = ScaleAlgorithm(binary.LittleEndian.Uint32(resp[44:48]))
		out.HasScaleAlgorithm = true
	}
	return out, nil
}

// SetSetting 设置单个底层参数。
func (c *Client) SetSetting(paramID byte, value uint32) error {
	payload := make([]byte, 8)
	payload[0] = paramID
	binary.LittleEndian.PutUint32(payload[4:8], value)
	_, err := c.request(CmdSettingsSet, payload, 4)
	return err
}

// UpdateSettings 批量校验并下发参数修改。
func (c *Client) UpdateSettings(patch SettingsPatch) error {
	ops, err := patch.operations(time.Now())
	if err != nil {
		return err
	}
	for _, op := range ops {
		if err := c.SetSetting(op.id, op.value); err != nil {
			return err
		}
	}
	return nil
}

func (p SettingsPatch) operations(now time.Time) ([]settingOp, error) {
	var ops []settingOp

	appendBool := func(id byte, value *bool) {
		if value == nil {
			return
		}
		n := uint32(0)
		if *value {
			n = 1
		}
		ops = append(ops, settingOp{id: id, value: n})
	}

	appendBool(ParamShowMax, p.ShowMax)
	appendBool(ParamShowMin, p.ShowMin)
	appendBool(ParamShowCenter, p.ShowCenter)
	appendBool(ParamShowHistogram, p.ShowHistogram)

	if p.Style != nil {
		if *p.Style > StyleBlackHot {
			return nil, fmt.Errorf("伪彩方案必须在 0..3 之间: %d", *p.Style)
		}
		ops = append(ops, settingOp{id: ParamStyle, value: uint32(*p.Style)})
	}

	if p.FPS != nil {
		if *p.FPS > FPS64 {
			return nil, fmt.Errorf("刷新率档位必须在 0..7 之间: %d", *p.FPS)
		}
		ops = append(ops, settingOp{id: ParamFPS, value: uint32(*p.FPS)})
	} else if p.FPSHz != nil {
		ops = append(ops, settingOp{id: ParamFPS, value: uint32(ClosestFPSLevel(*p.FPSHz))})
	}

	if p.SyncTime != nil && *p.SyncTime {
		ops = append(ops,
			settingOp{id: ParamDate, value: uint32(now.Year()-2000)<<16 | uint32(now.Month())<<8 | uint32(now.Day())},
			settingOp{id: ParamTime, value: uint32(now.Hour())<<8 | uint32(now.Minute())},
		)
	}

	if p.Date != nil {
		value, err := parseDateValue(*p.Date)
		if err != nil {
			return nil, err
		}
		ops = append(ops, settingOp{id: ParamDate, value: value})
	}

	if p.Time != nil {
		value, err := parseTimeValue(*p.Time)
		if err != nil {
			return nil, err
		}
		ops = append(ops, settingOp{id: ParamTime, value: value})
	}

	if p.Backlight != nil {
		if *p.Backlight > 1000 {
			return nil, fmt.Errorf("背光亮度必须在 0..1000 之间: %d", *p.Backlight)
		}
		ops = append(ops, settingOp{id: ParamBacklight, value: uint32(*p.Backlight)})
	}

	if p.Emissivity != nil {
		value := *p.Emissivity
		if math.IsNaN(float64(value)) || value < 0.1 || value > 1.0 {
			return nil, fmt.Errorf("发射率必须在 0.1..1.0 之间且不能为 NaN: %v", value)
		}
		ops = append(ops, settingOp{id: ParamEmissivity, value: math.Float32bits(value)})
	}

	if p.Reset != nil && *p.Reset {
		ops = append(ops, settingOp{id: ParamReset, value: 1})
	}

	if p.Language != nil {
		if *p.Language > LanguageZH {
			return nil, fmt.Errorf("语言参数必须是 0(en) 或 1(zh): %d", *p.Language)
		}
		ops = append(ops, settingOp{id: ParamLanguage, value: uint32(*p.Language)})
	}

	if p.ScaleAlgorithm != nil {
		if *p.ScaleAlgorithm > ScaleBilinearFast {
			return nil, fmt.Errorf("插值方式必须是 0(nearest) 或 1(bilinear): %d", *p.ScaleAlgorithm)
		}
		ops = append(ops, settingOp{id: ParamScaleAlgorithm, value: uint32(*p.ScaleAlgorithm)})
	}

	return ops, nil
}

var (
	datePattern = regexp.MustCompile(`^(\d{4})[-./](\d{1,2})[-./](\d{1,2})$`)
	timePattern = regexp.MustCompile(`^(\d{1,2}):(\d{1,2})$`)
)

func parseDateValue(value string) (uint32, error) {
	match := datePattern.FindStringSubmatch(strings.TrimSpace(value))
	if match == nil {
		return 0, fmt.Errorf("日期格式错误: %q（期望 YYYY-MM-DD）", value)
	}
	year, _ := strconv.Atoi(match[1])
	month, _ := strconv.Atoi(match[2])
	day, _ := strconv.Atoi(match[3])
	if year < 2000 || year > 2099 || month < 1 || month > 12 || day < 1 || day > 31 {
		return 0, fmt.Errorf("日期超出范围: %q（年份 2000..2099，月 1..12，日 1..31）", value)
	}
	return uint32(year-2000)<<16 | uint32(month)<<8 | uint32(day), nil
}

func parseTimeValue(value string) (uint32, error) {
	match := timePattern.FindStringSubmatch(strings.TrimSpace(value))
	if match == nil {
		return 0, fmt.Errorf("时间格式错误: %q（期望 HH:MM）", value)
	}
	hour, _ := strconv.Atoi(match[1])
	minute, _ := strconv.Atoi(match[2])
	if hour < 0 || hour > 23 || minute < 0 || minute > 59 {
		return 0, fmt.Errorf("时间超出范围: %q（时 0..23，分 0..59）", value)
	}
	return uint32(hour)<<8 | uint32(minute), nil
}
