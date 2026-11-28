package usbsniff

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func setU16(data []byte, off int, value uint16) {
	data[off] = byte(value)
	data[off+1] = byte(value >> 8)
}

func setU32(data []byte, off int, value uint32) {
	data[off] = byte(value)
	data[off+1] = byte(value >> 8)
	data[off+2] = byte(value >> 16)
	data[off+3] = byte(value >> 24)
}

func TestScanVIDs(t *testing.T) {
	raw := make([]byte, 96)
	putDescriptor := func(off int, vid uint16) {
		raw[off] = 0x12
		raw[off+1] = 0x01
		setU16(raw, off+8, vid)
	}
	putDescriptor(4, 0xFFE7)
	putDescriptor(30, 0xFFE7)
	putDescriptor(56, 0x1234)
	putDescriptor(70, 0)

	got := ScanVIDs(raw)
	want := []string{"0xFFE7", "0x1234"}
	if len(got) != len(want) {
		t.Fatalf("ScanVIDs 返回 %v，期望 %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ScanVIDs 返回 %v，期望 %v", got, want)
		}
	}
	if vids := ScanVIDs([]byte{0x00, 0x01, 0x02}); len(vids) != 0 {
		t.Fatalf("无描述符时应返回空列表，得到 %v", vids)
	}
}

func TestDecodeRequest(t *testing.T) {
	t.Run("ping", func(t *testing.T) {
		info := DecodeRequest([]byte{0xAA, 0x55, 0x01, 0x00})
		if info.Cmd != 0x01 || info.Name != "PING" {
			t.Fatalf("cmd/name = %d/%q", info.Cmd, info.Name)
		}
		if got := SummarizeRequest(info); got != "PING" {
			t.Fatalf("summary = %q", got)
		}
	})

	t.Run("key_sim", func(t *testing.T) {
		info := DecodeRequest([]byte{0xAA, 0x55, 0x02, 0x00, 0x01, 0x02, 0x64, 0x00})
		if info.KeyID == nil || *info.KeyID != 1 || info.KeyName != "left" {
			t.Fatalf("key = %v/%q", info.KeyID, info.KeyName)
		}
		if info.Count == nil || *info.Count != 2 || info.HoldMS == nil || *info.HoldMS != 100 {
			t.Fatalf("count/hold = %v/%v", info.Count, info.HoldMS)
		}
		if got := SummarizeRequest(info); got != "KEY_SIM key=left count=2 hold=100ms" {
			t.Fatalf("summary = %q", got)
		}
	})

	t.Run("settings_get", func(t *testing.T) {
		info := DecodeRequest([]byte{0xAA, 0x55, 0x03, 0x00})
		if info.Name != "SETTINGS_GET" || SummarizeRequest(info) != "SETTINGS_GET" {
			t.Fatalf("info = %+v", info)
		}
	})

	t.Run("settings_set_date", func(t *testing.T) {
		data := make([]byte, 12)
		data[0], data[1], data[2] = 0xAA, 0x55, 0x04
		data[4] = 6
		setU32(data, 8, 0x00180514)
		info := DecodeRequest(data)
		if info.Param != "date" || info.ValueText != "2024-05-20" {
			t.Fatalf("param/value_text = %q/%q", info.Param, info.ValueText)
		}
		if got := SummarizeRequest(info); got != "SETTINGS_SET date=1574164 (2024-05-20)" {
			t.Fatalf("summary = %q", got)
		}
	})

	t.Run("settings_set_time", func(t *testing.T) {
		data := make([]byte, 12)
		data[0], data[1], data[2] = 0xAA, 0x55, 0x04
		data[4] = 7
		setU32(data, 8, 0x00000C22)
		info := DecodeRequest(data)
		if info.Param != "time" || info.ValueText != "12:34" {
			t.Fatalf("param/value_text = %q/%q", info.Param, info.ValueText)
		}
	})

	t.Run("settings_set_emissivity", func(t *testing.T) {
		data := make([]byte, 12)
		data[0], data[1], data[2] = 0xAA, 0x55, 0x04
		data[4] = 9
		setU32(data, 8, math.Float32bits(0.95))
		info := DecodeRequest(data)
		if info.Param != "emissivity" || info.ValueText != "0.950" {
			t.Fatalf("param/value_text = %q/%q", info.Param, info.ValueText)
		}
	})

	t.Run("settings_set_named_values", func(t *testing.T) {
		cases := []struct {
			param byte
			value uint32
			want  string
		}{
			{4, 1, "rainbow"},
			{5, 3, "档位 3"},
			{11, 1, "zh"},
		}
		for _, tc := range cases {
			data := make([]byte, 12)
			data[0], data[1], data[2] = 0xAA, 0x55, 0x04
			data[4] = tc.param
			setU32(data, 8, tc.value)
			info := DecodeRequest(data)
			if info.ValueText != tc.want {
				t.Fatalf("param=%d value=%d value_text=%q，期望 %q", tc.param, tc.value, info.ValueText, tc.want)
			}
		}
	})

	t.Run("screen_chunk", func(t *testing.T) {
		data := make([]byte, 12)
		data[0], data[1], data[2] = 0xAA, 0x55, 0x05
		setU32(data, 4, 1024)
		setU32(data, 8, 30720)
		info := DecodeRequest(data)
		if info.Offset == nil || *info.Offset != 1024 || info.Length == nil || *info.Length != 30720 {
			t.Fatalf("offset/length = %v/%v", info.Offset, info.Length)
		}
		if got := SummarizeRequest(info); got != "SCREEN_CHUNK off=1024 len=30720" {
			t.Fatalf("summary = %q", got)
		}
	})

	t.Run("reboot", func(t *testing.T) {
		info := DecodeRequest([]byte{0xAA, 0x55, 0x06, 0x00})
		if info.Name != "REBOOT_BOOTLOADER" {
			t.Fatalf("name = %q", info.Name)
		}
		if got := SummarizeRequest(info); got != "REBOOT_BOOTLOADER" {
			t.Fatalf("summary = %q", got)
		}
	})

	t.Run("short_frame", func(t *testing.T) {
		info := DecodeRequest([]byte{0xAA})
		if info.Name != "RAW" {
			t.Fatalf("name = %q", info.Name)
		}
	})
}

func TestDecodeResponse(t *testing.T) {
	t.Run("ping", func(t *testing.T) {
		info := DecodeResponse([]byte{0xAA, 0x55, 0x01, 0x00, 0xA0, 0x00, 0x78, 0x00, 0x02, 0x01, 0x02})
		if info.Status == nil || *info.Status != 0 {
			t.Fatalf("status = %v", info.Status)
		}
		if info.Width == nil || *info.Width != 160 || info.Height == nil || *info.Height != 120 {
			t.Fatalf("width/height = %v/%v", info.Width, info.Height)
		}
		if info.PixelFormat == nil || *info.PixelFormat != 2 || info.Version != "1.2" {
			t.Fatalf("format/version = %v/%q", info.PixelFormat, info.Version)
		}
		if got := SummarizeResponse(info); got != "status=0 160x120 fmt=2 v1.2" {
			t.Fatalf("summary = %q", got)
		}
	})

	t.Run("ping_patch", func(t *testing.T) {
		info := DecodeResponse([]byte{0xAA, 0x55, 0x01, 0x00, 0xA0, 0x00, 0x78, 0x00, 0x02, 0x01, 0x02, 0x01, 0x04})
		if info.Version != "1.2.4" {
			t.Fatalf("version = %q", info.Version)
		}
		if info.Caps == nil || *info.Caps != 1 {
			t.Fatalf("caps = %v", info.Caps)
		}
		if got := SummarizeResponse(info); got != "status=0 160x120 fmt=2 v1.2.4 caps=0x01" {
			t.Fatalf("summary = %q", got)
		}
	})

	t.Run("thermal_read", func(t *testing.T) {
		data := make([]byte, 28)
		data[0], data[1], data[2], data[3] = 0xAA, 0x55, 0x07, 0x00
		setU16(data, 4, 24)
		setU16(data, 6, 32)
		data[8], data[9] = 1, 0x02
		setU16(data, 10, 1)
		setU32(data, 12, 1234)
		setU16(data, 16, 2534)
		setU16(data, 18, 2500)
		setU16(data, 20, 1800)
		setU16(data, 22, 3100)
		setU16(data, 24, 2367)

		info := DecodeResponse(data)
		if info.Name != "THERMAL_READ" || info.Thermal == nil {
			t.Fatalf("thermal 未解码: %+v", info)
		}
		if info.Thermal.Cols != 32 || info.Thermal.Rows != 24 || info.Thermal.Seq != 1234 || info.Thermal.Center != 2367 {
			t.Fatalf("thermal 字段 = %+v", info.Thermal)
		}
		want := "status=0 32x24 fmt=1 flags=0x02 seq=1234 ta=25.34 center=23.67"
		if got := SummarizeResponse(info); got != want {
			t.Fatalf("summary = %q，期望 %q", got, want)
		}
	})

	settings := make([]byte, 44)
	settings[0], settings[1], settings[2], settings[3] = 0xAA, 0x55, 0x03, 0x00
	setU32(settings, 4, 3000)
	setU32(settings, 8, 100)
	setU32(settings, 12, 1)
	setU32(settings, 16, 1)
	setU32(settings, 20, 3)
	setU32(settings, 24, 2)
	settings[28] = 26
	settings[29] = 11
	settings[30] = 20
	settings[31] = 12
	settings[32] = 34
	settings[33] = 56
	setU16(settings, 34, 80)
	setU32(settings, 36, math.Float32bits(0.95))
	setU32(settings, 40, 1)

	t.Run("settings_44", func(t *testing.T) {
		info := DecodeResponse(settings)
		if info.Settings == nil {
			t.Fatal("44 字节设置响应未解析")
		}
		s := info.Settings
		if s.ShowMax != 3000 || s.ShowMin != 100 || s.Style != 3 || s.StyleName != "black_hot" {
			t.Fatalf("settings = %+v", s)
		}
		if s.FPSIndex != 2 || s.RTC.Year != 2026 || s.RTC.Month != 11 || s.RTC.Day != 20 {
			t.Fatalf("fps/rtc = %d/%+v", s.FPSIndex, s.RTC)
		}
		if s.RTC.Hour != 12 || s.RTC.Minute != 34 || s.RTC.Second != 56 {
			t.Fatalf("rtc = %+v", s.RTC)
		}
		if s.Backlight != 80 || s.Emissivity != 0.95 {
			t.Fatalf("backlight/emissivity = %d/%v", s.Backlight, s.Emissivity)
		}
		if s.Language == nil || *s.Language != 1 || s.LanguageName != "zh" {
			t.Fatalf("language = %v/%q", s.Language, s.LanguageName)
		}
		want := "status=0 fps_idx=2 style=black_hot bl=80 lang=zh rtc=2026-11-20 12:34:56"
		if got := SummarizeResponse(info); got != want {
			t.Fatalf("summary = %q，期望 %q", got, want)
		}
	})

	t.Run("settings_48", func(t *testing.T) {
		data := append(append([]byte(nil), settings...), 0, 0, 0, 0)
		setU32(data, 44, 1)
		info := DecodeResponse(data)
		if info.Settings == nil || info.Settings.ScaleAlgorithm == nil || info.Settings.ScaleName != "bilinear" {
			t.Fatalf("插值方式未解析: %+v", info.Settings)
		}
		want := "status=0 fps_idx=2 style=black_hot bl=80 lang=zh rtc=2026-11-20 12:34:56 scale=bilinear"
		if got := SummarizeResponse(info); got != want {
			t.Fatalf("summary = %q，期望 %q", got, want)
		}
	})

	t.Run("settings_40", func(t *testing.T) {
		info := DecodeResponse(settings[:40])
		if info.Settings == nil {
			t.Fatal("40 字节设置响应未解析")
		}
		if info.Settings.Language != nil || info.Settings.LanguageName != "" {
			t.Fatalf("40 字节响应不应带语言：%v/%q", info.Settings.Language, info.Settings.LanguageName)
		}
		if !strings.Contains(SummarizeResponse(info), "rtc=2026-11-20 12:34:56") {
			t.Fatalf("summary = %q", SummarizeResponse(info))
		}
	})

	t.Run("screen_chunk", func(t *testing.T) {
		data := make([]byte, 8)
		data[0], data[1], data[2], data[3] = 0xAA, 0x55, 0x05, 0x00
		setU32(data, 4, 30720)
		info := DecodeResponse(data)
		if info.Length == nil || *info.Length != 30720 {
			t.Fatalf("length = %v", info.Length)
		}
		if got := SummarizeResponse(info); got != "status=0 len=30720" {
			t.Fatalf("summary = %q", got)
		}
	})

	t.Run("error_status", func(t *testing.T) {
		info := DecodeResponse([]byte{0xAA, 0x55, 0x7F, 0x03})
		if got := SummarizeResponse(info); got != "status=3 ❌status=3" {
			t.Fatalf("summary = %q", got)
		}
	})
}

func TestBuildTransactions(t *testing.T) {
	pingResp := []byte{0xAA, 0x55, 0x01, 0x00, 0xA0, 0x00, 0x78, 0x00, 0x02, 0x01, 0x02}
	frames := []Frame{
		{Number: 1, TimeRelative: 1.0, DeviceAddress: 3, EndpointAddress: 0x05, CapData: []byte{0xAA, 0x55, 0x01, 0x00}},
		{Number: 2, TimeRelative: 1.05, DeviceAddress: 3, EndpointAddress: 0x85, CapData: pingResp},
	}

	txs := BuildTransactions(frames, map[int]bool{3: true}, false)
	if len(txs) != 1 {
		t.Fatalf("事务数 = %d，期望 1", len(txs))
	}
	tx := txs[0]
	if tx.Kind != "request" || tx.Req == nil || tx.Req.Name != "PING" {
		t.Fatalf("请求事务 = %+v", tx)
	}
	if tx.Resp == nil || tx.Resp.Name != "PING" {
		t.Fatalf("应答未配对：%+v", tx.Resp)
	}
	if tx.LatencyMS == nil || math.Abs(*tx.LatencyMS-50) > 0.001 {
		t.Fatalf("latency = %v，期望 50ms", tx.LatencyMS)
	}

	t.Run("no_response", func(t *testing.T) {
		txs := BuildTransactions(frames[:1], map[int]bool{3: true}, false)
		if len(txs) != 1 || txs[0].Resp != nil || txs[0].LatencyMS != nil {
			t.Fatalf("无应答事务 = %+v", txs)
		}
	})

	t.Run("address_filter", func(t *testing.T) {
		if txs := BuildTransactions(frames, map[int]bool{4: true}, false); len(txs) != 0 {
			t.Fatalf("地址过滤失败，得到 %d 个事务", len(txs))
		}
	})

	t.Run("detect_addresses", func(t *testing.T) {
		detected := DetectDeviceAddresses([]Frame{
			{IDVendor: VID, DeviceAddress: 5},
			{IDVendor: VID, DeviceAddress: 3},
			{IDVendor: 0x1234, DeviceAddress: 9},
			{IDVendor: VID, DeviceAddress: 5},
		})
		if len(detected) != 2 || detected[0] != 3 || detected[1] != 5 {
			t.Fatalf("设备地址 = %v，期望 [3 5]", detected)
		}
	})
}

func TestBuildTransactionsScreenData(t *testing.T) {
	request := make([]byte, 12)
	request[0], request[1], request[2] = 0xAA, 0x55, 0x05
	setU32(request, 8, 30720)
	response := make([]byte, 8)
	response[0], response[1], response[2] = 0xAA, 0x55, 0x05
	setU32(response, 4, 30720)

	frames := []Frame{
		{TimeRelative: 2.0, DeviceAddress: 3, EndpointAddress: 0x05, CapData: request},
		{TimeRelative: 2.01, DeviceAddress: 3, EndpointAddress: 0x85, CapData: response},
		{TimeRelative: 2.02, DeviceAddress: 3, EndpointAddress: 0x86, DataLen: 30720, CapData: []byte{0xDE, 0xAD, 0xBE, 0xEF}},
	}
	txs := BuildTransactions(frames, map[int]bool{3: true}, false)
	if len(txs) != 1 {
		t.Fatalf("事务数 = %d，期望 1", len(txs))
	}
	tx := txs[0]
	if tx.ExpectBytes == nil || *tx.ExpectBytes != 30720 {
		t.Fatalf("expect_bytes = %v", tx.ExpectBytes)
	}
	if tx.DataBytes == nil || *tx.DataBytes != 30720 {
		t.Fatalf("data_bytes = %v", tx.DataBytes)
	}
	if tx.DataTruncated == nil || !*tx.DataTruncated {
		t.Fatalf("data_truncated = %v，期望 true", tx.DataTruncated)
	}
	if tx.DataTimeMS == nil || math.Abs(*tx.DataTimeMS-2020) > 0.001 {
		t.Fatalf("data_t_ms = %v，期望 2020", tx.DataTimeMS)
	}

	orphan := BuildTransactions([]Frame{
		{TimeRelative: 3.0, DeviceAddress: 3, EndpointAddress: 0x86, DataLen: 4, CapData: []byte{1, 2, 3, 4}},
	}, nil, false)
	if len(orphan) != 1 || orphan[0].Kind != "data" || orphan[0].Truncated || orphan[0].Size != 4 {
		t.Fatalf("孤立数据块 = %+v", orphan)
	}
}

func TestBuildTransactionsMSC(t *testing.T) {
	frames := []Frame{
		{
			TimeRelative:          0.100,
			DeviceAddress:         3,
			EndpointAddress:       0x01,
			CBWSignature:          "0x43425355",
			CBWTag:                7,
			CBWDataTransferLength: 512,
			CBWFlags:              0x80,
			CBWLUN:                0,
			Info:                  "SCSI Read(10) LUN: 0",
		},
		{
			TimeRelative:    0.112,
			DeviceAddress:   3,
			EndpointAddress: 0x81,
			CSWSignature:    "0x53425355",
			CBWTag:          7,
			CSWDataResidue:  0,
			CSWStatus:       0,
		},
	}
	txs := BuildTransactions(frames, map[int]bool{3: true}, true)
	if len(txs) != 1 {
		t.Fatalf("MSC 事务数 = %d，期望 1", len(txs))
	}
	tx := txs[0]
	if tx.Kind != "msc" || tx.Name != "Read(10)" || tx.DLen != 512 || tx.Flags != 0x80 {
		t.Fatalf("CBW 事务 = %+v", tx)
	}
	if tx.CSW == nil || tx.CSW.Status != 0 || tx.CSW.Residue != 0 {
		t.Fatalf("CSW = %+v", tx.CSW)
	}
	if tx.LatencyMS == nil || math.Abs(*tx.LatencyMS-12) > 0.001 {
		t.Fatalf("latency = %v，期望 12ms", tx.LatencyMS)
	}

	if txs := BuildTransactions(frames, map[int]bool{3: true}, false); len(txs) != 0 {
		t.Fatalf("未启用 MSC 时不应产生事务，得到 %d 个", len(txs))
	}
}

func TestReportRender(t *testing.T) {
	addr, hub := 3, 1
	command := "ping"
	duration := 1.25
	latency := 12.5
	report := Report{
		Meta: Meta{
			Pcap:      "usb_cap.pcap",
			Frames:    12,
			SizeMB:    0.5,
			Addr:      &addr,
			Hub:       &hub,
			Command:   &command,
			DurationS: &duration,
		},
		Warnings: []string{"测试警告"},
		Transactions: []Transaction{{
			TimeMS:    1000,
			Kind:      "request",
			Endpoint:  0x05,
			Req:       &RequestInfo{Cmd: 1, Name: "PING", Raw: HexBytes{0xAA, 0x55, 0x01, 0x00}},
			Resp:      &ResponseInfo{Cmd: 1, Name: "PING", Status: u8ptr(0), Raw: HexBytes{0xAA, 0x55, 0x01, 0x00}},
			LatencyMS: &latency,
		}},
	}

	text := report.Render(false)
	for _, want := range []string{
		"[抓包] usb_cap.pcap",
		"[概况] 时长 1.25s | 帧数 12 | 文件 0.50 MB",
		"[拓扑] 根集线器 USBPcap1 | 设备地址 3 | VID_FFE7 PID_0721",
		"[命令] ping",
		"PINGx1",
		"已配对 1 组",
		"异常 0 处",
		"+12.50ms",
		"[警告] 测试警告",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("渲染结果缺少 %q:\n%s", want, text)
		}
	}

	hexText := report.Render(true)
	if !strings.Contains(hexText, "req: aa 55 01 00") {
		t.Fatalf("hexdump 缺少请求字节:\n%s", hexText)
	}
	if !strings.Contains(hexText, "rsp: aa 55 01 00") {
		t.Fatalf("hexdump 缺少应答字节:\n%s", hexText)
	}

	empty := Report{}
	if !strings.Contains(empty.Render(false), "无请求") {
		t.Fatalf("空报告统计异常:\n%s", empty.Render(false))
	}
}

func TestReportMarshalJSONIndent(t *testing.T) {
	addr := 3
	latency := 12.5
	report := Report{
		Meta: Meta{Pcap: "usb_cap.pcap", Frames: 2, SizeMB: 0.01, Addr: &addr},
		Transactions: []Transaction{{
			TimeMS:    1,
			Kind:      "request",
			Endpoint:  0x05,
			Req:       &RequestInfo{Cmd: 1, Name: "PING", Raw: HexBytes{0xAA, 0x55, 0x01, 0x00}},
			Resp:      &ResponseInfo{Cmd: 1, Name: "PING", Status: u8ptr(0), Raw: HexBytes{0xAA, 0x55, 0x01, 0x00}},
			LatencyMS: &latency,
		}},
	}

	data, err := report.MarshalJSONIndent()
	if err != nil {
		t.Fatalf("MarshalJSONIndent 失败：%v", err)
	}
	text := string(data)
	if !strings.Contains(text, `"raw": "aa 55 01 00"`) {
		t.Fatalf("原始字节未按空格分隔 hex 输出:\n%s", text)
	}
	if !strings.Contains(text, `"pcap": "usb_cap.pcap"`) {
		t.Fatalf("meta 缺失:\n%s", text)
	}

	var decoded struct {
		Meta         Meta          `json:"meta"`
		Transactions []Transaction `json:"transactions"`
	}
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("JSON 反解失败：%v", err)
	}
	if decoded.Meta.Addr == nil || *decoded.Meta.Addr != 3 {
		t.Fatalf("addr = %v", decoded.Meta.Addr)
	}
	if len(decoded.Transactions) != 1 {
		t.Fatalf("transactions = %d", len(decoded.Transactions))
	}
	tx := decoded.Transactions[0]
	if tx.Req == nil || tx.Req.Name != "PING" || len(tx.Req.Raw) != 4 {
		t.Fatalf("req = %+v", tx.Req)
	}
	if tx.Resp == nil || tx.Resp.Status == nil || *tx.Resp.Status != 0 {
		t.Fatalf("resp = %+v", tx.Resp)
	}
	if tx.LatencyMS == nil || *tx.LatencyMS != 12.5 {
		t.Fatalf("latency = %v", tx.LatencyMS)
	}
}

func TestDisplayWidthPad(t *testing.T) {
	if got := DisplayWidth("abc"); got != 3 {
		t.Fatalf("ASCII 宽度 = %d", got)
	}
	if got := DisplayWidth("事务"); got != 4 {
		t.Fatalf("中文宽度 = %d", got)
	}
	padded := Pad("事务", 10)
	if padded != "事务      " {
		t.Fatalf("Pad = %q", padded)
	}
	if got := DisplayWidth(padded); got != 10 {
		t.Fatalf("填充后宽度 = %d", got)
	}
	if got := Pad("abcdef", 3); got != "abcdef" {
		t.Fatalf("超宽字符串被截断：%q", got)
	}
}
