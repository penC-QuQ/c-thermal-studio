package usbsniff

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

const (
	VID uint16 = 0xFFE7
	PID uint16 = 0x0721

	EpReq  byte = 0x05
	EpResp byte = 0x85
	EpData byte = 0x86

	DefaultUSBPcapCMD = `C:\Program Files\USBPcap\USBPcapCMD.exe`
	DefaultTshark     = `C:\Program Files\Wireshark\tshark.exe`
)

var VIDPIDBytes = [4]byte{0xE7, 0xFF, 0x21, 0x07}

var (
	CmdNames = map[byte]string{
		0x01: "PING",
		0x02: "KEY_SIM",
		0x03: "SETTINGS_GET",
		0x04: "SETTINGS_SET",
		0x05: "SCREEN_CHUNK",
		0x06: "REBOOT_BOOTLOADER",
		0x07: "THERMAL_READ",
	}
	ParamNames = map[byte]string{
		0:  "show_max",
		1:  "show_min",
		2:  "show_center",
		3:  "show_histogram",
		4:  "style",
		5:  "fps",
		6:  "date",
		7:  "time",
		8:  "backlight",
		9:  "emissivity",
		10: "reset",
		11: "language",
		12: "scale_algorithm",
	}
	KeyNames = map[byte]string{
		1: "left",
		2: "right",
		3: "enter/click",
		4: "power/snap",
	}
	StyleNames = map[uint32]string{
		0: "iron",
		1: "rainbow",
		2: "white_hot",
		3: "black_hot",
	}
	LangNames = map[uint32]string{
		0: "en",
		1: "zh",
	}
	TransferNames = map[int]string{
		0: "ISO",
		1: "INT",
		2: "CTRL",
		3: "BULK",
	}
	CSWStatusNames = map[uint8]string{
		0: "PASS",
		1: "FAILED",
		2: "PHASE_ERROR",
	}
)

type Frame struct {
	Number                int
	TimeRelative          float64
	DeviceAddress         int
	EndpointAddress       int
	TransferType          int
	DataLen               int
	CapData               []byte
	IDVendor              uint16
	IDProduct             uint16
	CBWSignature          string
	CBWTag                uint32
	CBWDataTransferLength uint32
	CBWFlags              uint8
	CBWLUN                uint8
	CSWSignature          string
	CSWDataResidue        uint32
	CSWStatus             uint8
	Info                  string
}

type HexBytes []byte

func (h HexBytes) MarshalJSON() ([]byte, error) {
	return json.Marshal(formatHex(h))
}

func (h *HexBytes) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		return err
	}
	text = strings.TrimSpace(text)
	if text == "" {
		*h = nil
		return nil
	}
	parts := strings.Fields(text)
	decoded := make(HexBytes, 0, len(parts))
	for _, part := range parts {
		value, err := strconv.ParseUint(part, 16, 8)
		if err != nil {
			return fmt.Errorf("非法 hex 字节 %q", part)
		}
		decoded = append(decoded, byte(value))
	}
	*h = decoded
	return nil
}

type RequestInfo struct {
	Cmd       uint8    `json:"cmd"`
	Name      string   `json:"name"`
	Raw       HexBytes `json:"raw"`
	KeyID     *uint8   `json:"key_id,omitempty"`
	KeyName   string   `json:"key_name,omitempty"`
	Count     *uint8   `json:"count,omitempty"`
	HoldMS    *uint16  `json:"hold_ms,omitempty"`
	ParamID   *uint8   `json:"param_id,omitempty"`
	Param     string   `json:"param,omitempty"`
	Value     *uint32  `json:"value,omitempty"`
	ValueText string   `json:"value_text,omitempty"`
	Offset    *uint32  `json:"offset,omitempty"`
	Length    *uint32  `json:"length,omitempty"`
}

type RTC struct {
	Year   int `json:"year"`
	Month  int `json:"month"`
	Day    int `json:"day"`
	Hour   int `json:"hour"`
	Minute int `json:"minute"`
	Second int `json:"second"`
}

type Settings struct {
	ShowMax        uint32  `json:"show_max"`
	ShowMin        uint32  `json:"show_min"`
	ShowCenter     uint32  `json:"show_center"`
	ShowHistogram  uint32  `json:"show_histogram"`
	Style          uint32  `json:"style"`
	StyleName      string  `json:"style_name"`
	FPSIndex       uint32  `json:"fps_index"`
	RTC            RTC     `json:"rtc"`
	Backlight      uint16  `json:"backlight"`
	Emissivity     float64 `json:"emissivity"`
	Language       *uint32 `json:"language,omitempty"`
	LanguageName   string  `json:"language_name,omitempty"`
	ScaleAlgorithm *uint32 `json:"scale_algorithm,omitempty"`
	ScaleName      string  `json:"scale_name,omitempty"`
}

type Thermal struct {
	Rows   uint16 `json:"rows"`
	Cols   uint16 `json:"cols"`
	Format uint8  `json:"format"`
	Flags  uint8  `json:"flags"`
	Seq    uint32 `json:"seq"`
	TaRaw  int16  `json:"ta_raw"`
	TaUsed int16  `json:"ta_used"`
	Min    int16  `json:"min"`
	Max    int16  `json:"max"`
	Center int16  `json:"center"`
}

type ResponseInfo struct {
	Cmd         uint8     `json:"cmd"`
	Name        string    `json:"name"`
	Status      *uint8    `json:"status"`
	Raw         HexBytes  `json:"raw"`
	Width       *uint16   `json:"width,omitempty"`
	Height      *uint16   `json:"height,omitempty"`
	PixelFormat *uint8    `json:"pixel_format,omitempty"`
	Version     string    `json:"version,omitempty"`
	Caps        *uint8    `json:"caps,omitempty"`
	Settings    *Settings `json:"settings,omitempty"`
	Thermal     *Thermal  `json:"thermal,omitempty"`
	Length      *uint32   `json:"length,omitempty"`
}

type RawFrame struct {
	Name string   `json:"name"`
	Raw  HexBytes `json:"raw"`
}

type MSCStatus struct {
	Residue uint32 `json:"residue"`
	Status  uint8  `json:"status"`
}

type Transaction struct {
	TimeMS        float64       `json:"t_ms"`
	Kind          string        `json:"kind"`
	Endpoint      int           `json:"endpoint"`
	Req           *RequestInfo  `json:"req,omitempty"`
	Resp          *ResponseInfo `json:"resp,omitempty"`
	Decoded       *RawFrame     `json:"decoded,omitempty"`
	LatencyMS     *float64      `json:"latency_ms,omitempty"`
	ExpectBytes   *uint32       `json:"expect_bytes,omitempty"`
	DataBytes     *int          `json:"data_bytes,omitempty"`
	DataTruncated *bool         `json:"data_truncated,omitempty"`
	DataTimeMS    *float64      `json:"data_t_ms,omitempty"`
	Tag           uint32        `json:"tag,omitempty"`
	Name          string        `json:"name,omitempty"`
	DLen          int           `json:"dlen,omitempty"`
	Flags         uint8         `json:"flags,omitempty"`
	LUN           uint8         `json:"lun,omitempty"`
	CSW           *MSCStatus    `json:"csw,omitempty"`
	Size          int           `json:"size,omitempty"`
	Truncated     bool          `json:"truncated,omitempty"`
	Residue       uint32        `json:"residue,omitempty"`
	Status        *uint8        `json:"status,omitempty"`
}

type Meta struct {
	Pcap      string   `json:"pcap"`
	Frames    int      `json:"frames"`
	SizeMB    float64  `json:"size_mb"`
	Addr      *int     `json:"addr"`
	Hub       *int     `json:"hub"`
	Command   *string  `json:"command"`
	DurationS *float64 `json:"duration_s"`
}

type Report struct {
	Meta         Meta          `json:"meta"`
	Warnings     []string      `json:"warnings"`
	Transactions []Transaction `json:"transactions"`
}

func (r Report) MarshalJSONIndent() ([]byte, error) {
	return json.MarshalIndent(r, "", "  ")
}

func ScanVIDs(raw []byte) []string {
	vids := []string{}
	seen := map[uint16]bool{}
	for i := 0; i+12 < len(raw); i++ {
		if raw[i] != 0x12 || raw[i+1] != 0x01 {
			continue
		}
		vid := uint16(raw[i+8]) | uint16(raw[i+9])<<8
		if vid == 0 || seen[vid] {
			continue
		}
		seen[vid] = true
		vids = append(vids, fmt.Sprintf("0x%04X", vid))
	}
	return vids
}

func DecodeRequest(data []byte) RequestInfo {
	info := RequestInfo{Raw: append(HexBytes(nil), data...)}
	if len(data) < 3 {
		info.Name = "RAW"
		return info
	}
	info.Cmd = data[2]
	info.Name = cmdName(info.Cmd)
	switch info.Cmd {
	case 0x02:
		if len(data) >= 8 {
			key := data[4]
			count := data[5]
			hold := u16(data, 6)
			info.KeyID = u8ptr(key)
			info.KeyName = keyName(key)
			info.Count = u8ptr(count)
			info.HoldMS = u16ptr(hold)
		}
	case 0x04:
		if len(data) >= 12 {
			param := data[4]
			value := u32(data, 8)
			info.ParamID = u8ptr(param)
			info.Param = paramName(param)
			info.Value = u32ptr(value)
			switch param {
			case 4:
				info.ValueText = styleName(value)
			case 5:
				info.ValueText = fmt.Sprintf("档位 %d", value)
			case 6:
				year := 2000 + int((value>>16)&0xFF)
				month := (value >> 8) & 0xFF
				day := value & 0xFF
				info.ValueText = fmt.Sprintf("%04d-%02d-%02d", year, month, day)
			case 7:
				info.ValueText = fmt.Sprintf("%02d:%02d", (value>>8)&0xFF, value&0xFF)
			case 9:
				info.ValueText = fmt.Sprintf("%.3f", f32(data, 8))
			case 11:
				info.ValueText = langName(value)
			}
		}
	case 0x05:
		if len(data) >= 12 {
			offset := u32(data, 4)
			length := u32(data, 8)
			info.Offset = u32ptr(offset)
			info.Length = u32ptr(length)
		}
	}
	return info
}

func DecodeResponse(data []byte) ResponseInfo {
	info := ResponseInfo{Raw: append(HexBytes(nil), data...)}
	if len(data) < 3 {
		info.Name = "RAW"
		return info
	}
	info.Cmd = data[2]
	info.Name = cmdName(info.Cmd)
	if len(data) > 3 {
		status := data[3]
		info.Status = u8ptr(status)
	}
	switch info.Cmd {
	case 0x01:
		if len(data) >= 11 {
			width := u16(data, 4)
			height := u16(data, 6)
			format := data[8]
			info.Width = u16ptr(width)
			info.Height = u16ptr(height)
			info.PixelFormat = u8ptr(format)
			if len(data) >= 12 {
				info.Caps = u8ptr(data[11])
			}
			if len(data) >= 13 {
				info.Version = fmt.Sprintf("%d.%d.%d", data[9], data[10], data[12])
			} else {
				info.Version = fmt.Sprintf("%d.%d", data[9], data[10])
			}
		}
	case 0x07:
		if len(data) >= 28 {
			info.Thermal = &Thermal{
				Rows:   u16(data, 4),
				Cols:   u16(data, 6),
				Format: data[8],
				Flags:  data[9],
				Seq:    u32(data, 12),
				TaRaw:  int16(u16(data, 16)),
				TaUsed: int16(u16(data, 18)),
				Min:    int16(u16(data, 20)),
				Max:    int16(u16(data, 22)),
				Center: int16(u16(data, 24)),
			}
		}
	case 0x03:
		if len(data) >= 40 {
			settings := &Settings{
				ShowMax:       u32(data, 4),
				ShowMin:       u32(data, 8),
				ShowCenter:    u32(data, 12),
				ShowHistogram: u32(data, 16),
				Style:         u32(data, 20),
				FPSIndex:      u32(data, 24),
				RTC: RTC{
					Year:   2000 + int(data[28]),
					Month:  int(data[29]),
					Day:    int(data[30]),
					Hour:   int(data[31]),
					Minute: int(data[32]),
					Second: int(data[33]),
				},
				Backlight:  u16(data, 34),
				Emissivity: round4(f32(data, 36)),
			}
			settings.StyleName = styleName(settings.Style)
			if len(data) >= 44 {
				language := u32(data, 40)
				settings.Language = u32ptr(language)
				settings.LanguageName = langName(language)
			}
			if len(data) >= 48 {
				scale := u32(data, 44)
				settings.ScaleAlgorithm = u32ptr(scale)
				settings.ScaleName = scaleName(scale)
			}
			info.Settings = settings
		}
	case 0x05:
		if len(data) >= 8 {
			length := u32(data, 4)
			info.Length = u32ptr(length)
		}
	}
	return info
}

func SummarizeRequest(info RequestInfo) string {
	switch info.Name {
	case "PING", "SETTINGS_GET", "REBOOT_BOOTLOADER", "THERMAL_READ":
		return info.Name
	case "KEY_SIM":
		key := info.KeyName
		count, hold := uint8(0), uint16(0)
		if info.Count != nil {
			count = *info.Count
		}
		if info.HoldMS != nil {
			hold = *info.HoldMS
		}
		return fmt.Sprintf("%s key=%s count=%d hold=%dms", info.Name, key, count, hold)
	case "SETTINGS_SET":
		value := uint32(0)
		if info.Value != nil {
			value = *info.Value
		}
		tail := ""
		if info.ValueText != "" {
			tail = " (" + info.ValueText + ")"
		}
		return fmt.Sprintf("%s %s=%d%s", info.Name, info.Param, value, tail)
	case "SCREEN_CHUNK":
		offset, length := uint32(0), uint32(0)
		if info.Offset != nil {
			offset = *info.Offset
		}
		if info.Length != nil {
			length = *info.Length
		}
		return fmt.Sprintf("%s off=%d len=%d", info.Name, offset, length)
	}
	return fmt.Sprintf("%s %s", info.Name, formatHex(info.Raw))
}

func SummarizeResponse(info ResponseInfo) string {
	status := statusText(info.Status)
	flag := ""
	if info.Status != nil && *info.Status != 0 {
		flag = fmt.Sprintf(" ❌status=%d", *info.Status)
	}
	switch info.Name {
	case "PING":
		if info.Width != nil && info.Height != nil && info.PixelFormat != nil {
			summary := fmt.Sprintf("status=%s %dx%d fmt=%d v%s", status, *info.Width, *info.Height, *info.PixelFormat, info.Version)
			if info.Caps != nil {
				summary += fmt.Sprintf(" caps=0x%02X", *info.Caps)
			}
			return summary
		}
	case "THERMAL_READ":
		if t := info.Thermal; t != nil {
			return fmt.Sprintf("status=%s %dx%d fmt=%d flags=0x%02X seq=%d ta=%.2f center=%.2f",
				status, t.Cols, t.Rows, t.Format, t.Flags, t.Seq,
				float64(t.TaRaw)/100, float64(t.Center)/100)
		}
	case "SETTINGS_GET":
		if info.Settings != nil {
			s := info.Settings
			rtc := s.RTC
			summary := fmt.Sprintf(
				"status=%s fps_idx=%d style=%s bl=%d lang=%s rtc=%d-%02d-%02d %02d:%02d:%02d",
				status, s.FPSIndex, s.StyleName, s.Backlight, s.LanguageName,
				rtc.Year, rtc.Month, rtc.Day, rtc.Hour, rtc.Minute, rtc.Second,
			)
			if s.ScaleAlgorithm != nil {
				summary += " scale=" + s.ScaleName
			}
			return summary + flag
		}
	case "SCREEN_CHUNK":
		if info.Length != nil {
			return fmt.Sprintf("status=%s len=%d%s", status, *info.Length, flag)
		}
	}
	return "status=" + status + flag
}

func BuildTransactions(frames []Frame, addrs map[int]bool, includeMSC bool) []Transaction {
	txs := []Transaction{}
	pendingReq := map[byte]int{}
	pendingCBW := map[uint32]int{}
	lastScreen := -1

	for _, frame := range frames {
		if len(addrs) > 0 && !addrs[frame.DeviceAddress] {
			continue
		}
		tMS := frame.TimeRelative * 1000

		if includeMSC && frame.CBWSignature != "" {
			name := strings.ReplaceAll(strings.TrimSpace(frame.Info), "SCSI ", "")
			if idx := strings.Index(name, " LUN:"); idx >= 0 {
				name = name[:idx]
			}
			name = strings.TrimSpace(name)
			if name == "" {
				name = "UNKNOWN"
			}
			txs = append(txs, Transaction{
				TimeMS:   tMS,
				Kind:     "msc",
				Endpoint: frame.EndpointAddress,
				Tag:      frame.CBWTag,
				Name:     name,
				DLen:     int(frame.CBWDataTransferLength),
				Flags:    frame.CBWFlags,
				LUN:      frame.CBWLUN,
			})
			pendingCBW[frame.CBWTag] = len(txs) - 1
			continue
		}
		if includeMSC && frame.CSWSignature != "" {
			if idx, ok := pendingCBW[frame.CBWTag]; ok {
				delete(pendingCBW, frame.CBWTag)
				txs[idx].CSW = &MSCStatus{Residue: frame.CSWDataResidue, Status: frame.CSWStatus}
				txs[idx].LatencyMS = f64ptr(tMS - txs[idx].TimeMS)
			} else {
				txs = append(txs, Transaction{
					TimeMS:   tMS,
					Kind:     "msc_csw",
					Endpoint: frame.EndpointAddress,
					Tag:      frame.CBWTag,
					Residue:  frame.CSWDataResidue,
					Status:   u8ptr(frame.CSWStatus),
				})
			}
			continue
		}

		data := frame.CapData
		if len(data) == 0 {
			continue
		}

		if int(frame.EndpointAddress) == int(EpReq) {
			if len(data) < 4 || data[0] != 0xAA || data[1] != 0x55 {
				txs = append(txs, Transaction{
					TimeMS:   tMS,
					Kind:     "request",
					Endpoint: frame.EndpointAddress,
					Decoded:  &RawFrame{Name: "RAW", Raw: append(HexBytes(nil), data...)},
				})
				continue
			}
			req := DecodeRequest(data)
			txs = append(txs, Transaction{TimeMS: tMS, Kind: "request", Endpoint: frame.EndpointAddress, Req: &req})
			pendingReq[req.Cmd] = len(txs) - 1
			if req.Cmd == 0x05 {
				lastScreen = len(txs) - 1
			}
			continue
		}

		if int(frame.EndpointAddress) == int(EpResp) {
			if len(data) < 4 || data[0] != 0xAA || data[1] != 0x55 {
				txs = append(txs, Transaction{
					TimeMS:   tMS,
					Kind:     "response",
					Endpoint: frame.EndpointAddress,
					Decoded:  &RawFrame{Name: "RAW", Raw: append(HexBytes(nil), data...)},
				})
				continue
			}
			resp := DecodeResponse(data)
			if idx, ok := pendingReq[resp.Cmd]; ok {
				delete(pendingReq, resp.Cmd)
				txs[idx].Resp = &resp
				txs[idx].LatencyMS = f64ptr(tMS - txs[idx].TimeMS)
				if resp.Cmd == 0x05 && resp.Length != nil {
					txs[idx].ExpectBytes = u32ptr(*resp.Length)
				}
			} else {
				txs = append(txs, Transaction{TimeMS: tMS, Kind: "response", Endpoint: frame.EndpointAddress, Resp: &resp})
			}
			continue
		}

		if int(frame.EndpointAddress) == int(EpData) {
			size := frame.DataLen
			if size == 0 {
				size = len(data)
			}
			truncated := len(data) < size
			if lastScreen >= 0 && txs[lastScreen].DataBytes == nil {
				txs[lastScreen].DataBytes = iptr(size)
				txs[lastScreen].DataTruncated = boolptr(truncated)
				txs[lastScreen].DataTimeMS = f64ptr(tMS)
			} else {
				txs = append(txs, Transaction{
					TimeMS:    tMS,
					Kind:      "data",
					Endpoint:  frame.EndpointAddress,
					Size:      size,
					Truncated: truncated,
				})
			}
		}
	}
	return txs
}

func DetectDeviceAddresses(frames []Frame) []int {
	seen := map[int]bool{}
	for _, frame := range frames {
		if frame.IDVendor == VID && frame.DeviceAddress >= 0 {
			seen[frame.DeviceAddress] = true
		}
	}
	addrs := make([]int, 0, len(seen))
	for addr := range seen {
		addrs = append(addrs, addr)
	}
	sort.Ints(addrs)
	return addrs
}

func DisplayWidth(s string) int {
	width := 0
	for _, r := range s {
		if isWideRune(r) {
			width += 2
		} else {
			width++
		}
	}
	return width
}

func Pad(s string, width int) string {
	if gap := width - DisplayWidth(s); gap > 0 {
		return s + strings.Repeat(" ", gap)
	}
	return s
}

func (r Report) Render(hexdump bool) string {
	sep := strings.Repeat("=", 78)
	bar := strings.Repeat("-", 78)
	lines := make([]string, 0, 16+len(r.Transactions)*2)
	lines = append(lines, sep, "[抓包] "+r.Meta.Pcap)

	if r.Meta.DurationS != nil {
		lines = append(lines, fmt.Sprintf(
			"[概况] 时长 %.2fs | 帧数 %d | 文件 %.2f MB",
			*r.Meta.DurationS, r.Meta.Frames, r.Meta.SizeMB,
		))
	}
	hubText := "自动识别"
	if r.Meta.Hub != nil && *r.Meta.Hub != 0 {
		hubText = fmt.Sprintf("USBPcap%d", *r.Meta.Hub)
	}
	addrText := "None"
	if r.Meta.Addr != nil {
		addrText = strconv.Itoa(*r.Meta.Addr)
	}
	lines = append(lines, fmt.Sprintf("[拓扑] 根集线器 %s | 设备地址 %s | VID_FFE7 PID_0721", hubText, addrText))
	command := "(无，纯时间抓包)"
	if r.Meta.Command != nil && *r.Meta.Command != "" {
		command = *r.Meta.Command
	}
	lines = append(lines, "[命令] "+command, bar)
	lines = append(lines, Pad("  时间(ms)", 12)+Pad("方向", 6)+Pad("EP", 7)+Pad("事务", 34)+Pad("结果", 32)+"用时")

	paired, anomalies := 0, 0
	for _, tx := range r.Transactions {
		switch tx.Kind {
		case "request":
			if tx.Req == nil {
				continue
			}
			detail := SummarizeRequest(*tx.Req)
			result := ""
			latency := ""
			if tx.Resp == nil {
				result = "（无应答）"
				anomalies++
			} else {
				paired++
				result = SummarizeResponse(*tx.Resp)
				latency = formatLatency(tx.LatencyMS)
				if tx.Resp.Status != nil && *tx.Resp.Status != 0 {
					anomalies++
				}
				if tx.ExpectBytes != nil && tx.DataBytes != nil && int(*tx.ExpectBytes) != *tx.DataBytes {
					result += fmt.Sprintf(" 数据长度 %d/%d ❌", *tx.DataBytes, *tx.ExpectBytes)
					anomalies++
				}
			}
			lines = append(lines, Pad(fmt.Sprintf("%9.2f", tx.TimeMS), 12)+Pad("OUT", 6)+Pad("0x05", 7)+Pad(detail, 34)+Pad(result, 32)+latency)
			if tx.DataBytes != nil {
				note := ""
				if tx.DataTruncated != nil && *tx.DataTruncated {
					note = "（pcap 截断）"
				}
				dataMS := 0.0
				if tx.DataTimeMS != nil {
					dataMS = *tx.DataTimeMS - tx.TimeMS
				}
				lines = append(lines, Pad("", 12)+Pad("IN", 6)+Pad("0x86", 7)+Pad("屏幕数据块", 34)+Pad(fmt.Sprintf("%d 字节%s", *tx.DataBytes, note), 32)+fmt.Sprintf("+%.2fms", dataMS))
			}
			if hexdump && len(tx.Req.Raw) > 0 {
				lines = append(lines, strings.Repeat(" ", 12)+"  req: "+formatHex(tx.Req.Raw))
				if tx.Resp != nil && len(tx.Resp.Raw) > 0 {
					lines = append(lines, strings.Repeat(" ", 12)+"  rsp: "+formatHex(tx.Resp.Raw))
				}
			}
		case "response":
			if tx.Resp == nil {
				continue
			}
			lines = append(lines, Pad(fmt.Sprintf("%9.2f", tx.TimeMS), 12)+Pad("IN", 6)+Pad(fmt.Sprintf("0x%02X", tx.Endpoint), 7)+Pad(SummarizeResponse(*tx.Resp), 34)+Pad("（无对应请求）", 32))
		case "data":
			note := ""
			if tx.Truncated {
				note = "（pcap 截断）"
			}
			lines = append(lines, Pad(fmt.Sprintf("%9.2f", tx.TimeMS), 12)+Pad("IN", 6)+Pad(fmt.Sprintf("0x%02X", tx.Endpoint), 7)+Pad("孤立数据块", 34)+Pad(fmt.Sprintf("%d 字节%s", tx.Size, note), 32))
		case "msc":
			direction := "OUT"
			if tx.Flags&0x80 != 0 {
				direction = "IN"
			}
			detail := "MSC " + tx.Name
			if tx.DLen != 0 {
				detail += fmt.Sprintf(" %s %dB", direction, tx.DLen)
			}
			result := ""
			latency := ""
			if tx.CSW == nil {
				result = "（无 CSW）"
				anomalies++
			} else {
				paired++
				statusName := CSWStatusNames[tx.CSW.Status]
				if statusName == "" {
					statusName = fmt.Sprintf("0x%02X", tx.CSW.Status)
				}
				result = fmt.Sprintf("%s residue=%d", statusName, tx.CSW.Residue)
				latency = formatLatency(tx.LatencyMS)
				if tx.CSW.Status != 0 {
					anomalies++
				}
			}
			lines = append(lines, Pad(fmt.Sprintf("%9.2f", tx.TimeMS), 12)+Pad("OUT", 6)+Pad("0x04", 7)+Pad(detail, 34)+Pad(result, 32)+latency)
			if hexdump {
				lines = append(lines, strings.Repeat(" ", 12)+fmt.Sprintf("  tag: 0x%08x lun=%d flags=0x%02x", tx.Tag, tx.LUN, tx.Flags))
			}
		}
	}

	lines = append(lines, bar)
	counts := []nameCount{}
	for _, tx := range r.Transactions {
		switch tx.Kind {
		case "request":
			if tx.Req != nil {
				counts = addNameCount(counts, tx.Req.Name)
			}
		case "msc":
			counts = addNameCount(counts, "MSC:"+tx.Name)
		}
	}
	parts := make([]string, 0, len(counts))
	for _, item := range counts {
		parts = append(parts, fmt.Sprintf("%sx%d", item.name, item.count))
	}
	summary := strings.Join(parts, "  ")
	if summary == "" {
		summary = "无请求"
	}
	lines = append(lines, fmt.Sprintf("[统计] %s | 已配对 %d 组 | 异常 %d 处", summary, paired, anomalies))
	for _, warning := range r.Warnings {
		lines = append(lines, "[警告] "+warning)
	}
	lines = append(lines, sep)
	return strings.Join(lines, "\n")
}

type nameCount struct {
	name  string
	count int
}

func addNameCount(counts []nameCount, name string) []nameCount {
	for i := range counts {
		if counts[i].name == name {
			counts[i].count++
			return counts
		}
	}
	return append(counts, nameCount{name: name, count: 1})
}

func cmdName(cmd byte) string {
	if name, ok := CmdNames[cmd]; ok {
		return name
	}
	return fmt.Sprintf("0x%02X", cmd)
}

func paramName(param byte) string {
	if name, ok := ParamNames[param]; ok {
		return name
	}
	return fmt.Sprintf("0x%02X", param)
}

func keyName(key byte) string {
	if name, ok := KeyNames[key]; ok {
		return name
	}
	return fmt.Sprintf("0x%02X", key)
}

func styleName(style uint32) string {
	if name, ok := StyleNames[style]; ok {
		return name
	}
	return strconv.FormatUint(uint64(style), 10)
}

func langName(lang uint32) string {
	if name, ok := LangNames[lang]; ok {
		return name
	}
	return strconv.FormatUint(uint64(lang), 10)
}

func scaleName(scale uint32) string {
	switch scale {
	case 0:
		return "nearest"
	case 1:
		return "bilinear"
	default:
		return strconv.FormatUint(uint64(scale), 10)
	}
}

func statusText(status *uint8) string {
	if status == nil {
		return "None"
	}
	return strconv.Itoa(int(*status))
}

func formatLatency(ms *float64) string {
	if ms == nil {
		return ""
	}
	return fmt.Sprintf("+%.2fms", *ms)
}

func formatHex(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	const digits = "0123456789abcdef"
	var sb strings.Builder
	sb.Grow(len(data)*3 - 1)
	for i, b := range data {
		if i > 0 {
			sb.WriteByte(' ')
		}
		sb.WriteByte(digits[b>>4])
		sb.WriteByte(digits[b&0x0F])
	}
	return sb.String()
}

func isWideRune(r rune) bool {
	switch {
	case r >= 0x1100 && r <= 0x115F,
		r == 0x2329 || r == 0x232A,
		r >= 0x2E80 && r <= 0x303E,
		r >= 0x3041 && r <= 0x33FF,
		r >= 0x3400 && r <= 0x4DBF,
		r >= 0x4E00 && r <= 0x9FFF,
		r >= 0xA000 && r <= 0xA4CF,
		r >= 0xA960 && r <= 0xA97F,
		r >= 0xAC00 && r <= 0xD7A3,
		r >= 0xF900 && r <= 0xFAFF,
		r >= 0xFE10 && r <= 0xFE19,
		r >= 0xFE30 && r <= 0xFE6F,
		r >= 0xFF00 && r <= 0xFF60,
		r >= 0xFFE0 && r <= 0xFFE6,
		r >= 0x1B000 && r <= 0x1B001,
		r >= 0x1F004 && r <= 0x1F004,
		r >= 0x1F0CF && r <= 0x1F0CF,
		r >= 0x1F18E && r <= 0x1F18E,
		r >= 0x1F191 && r <= 0x1F19A,
		r >= 0x1F200 && r <= 0x1F202,
		r >= 0x1F210 && r <= 0x1F23B,
		r >= 0x1F240 && r <= 0x1F248,
		r >= 0x1F250 && r <= 0x1F251,
		r >= 0x1F300 && r <= 0x1F64F,
		r >= 0x1F900 && r <= 0x1F9FF,
		r >= 0x1FA70 && r <= 0x1FAFF,
		r >= 0x20000 && r <= 0x3FFFD:
		return true
	}
	return false
}

func u8ptr(v uint8) *uint8      { return &v }
func u16ptr(v uint16) *uint16   { return &v }
func u32ptr(v uint32) *uint32   { return &v }
func iptr(v int) *int           { return &v }
func f64ptr(v float64) *float64 { return &v }
func boolptr(v bool) *bool      { return &v }

func u16(data []byte, off int) uint16 {
	return uint16(data[off]) | uint16(data[off+1])<<8
}

func u32(data []byte, off int) uint32 {
	return uint32(data[off]) | uint32(data[off+1])<<8 | uint32(data[off+2])<<16 | uint32(data[off+3])<<24
}

func f32(data []byte, off int) float32 {
	return math.Float32frombits(u32(data, off))
}

func round4(v float32) float64 {
	return math.Round(float64(v)*10000) / 10000
}
