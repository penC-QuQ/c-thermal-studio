package analysis

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"html"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"

	"c-thermal-studio/internal/thermal"
)

func writeReportFile(path string, data reportData) error {
	img := thermal.Render(data.Frame, data.Render)
	pngData, err := encodePNG(img)
	if err != nil {
		return err
	}
	content := buildReportHTML(data, pngData)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("创建报告目录失败：%w", err)
	}
	if err := os.WriteFile(path, content, 0o644); err != nil {
		return fmt.Errorf("写入分析报告失败：%w", err)
	}
	return nil
}

func encodePNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := encoder.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("编码报告热图失败：%w", err)
	}
	return buf.Bytes(), nil
}

func buildReportHTML(data reportData, pngData []byte) []byte {
	var b strings.Builder
	b.WriteString("<!doctype html>\n<html lang=\"zh-CN\"><head><meta charset=\"utf-8\">")
	b.WriteString("<title>C-thermal 热成像分析报告</title><style>")
	b.WriteString("body{font:14px/1.6 -apple-system,'Segoe UI',sans-serif;margin:32px;color:#1f2937;background:#f8fafc}")
	b.WriteString("h1{font-size:24px;margin:0 0 6px}h2{font-size:17px;margin:26px 0 10px;color:#9a3412}")
	b.WriteString("table{border-collapse:collapse;background:#fff;margin:8px 0 12px;min-width:420px}")
	b.WriteString("th,td{border:1px solid #e5e7eb;padding:6px 12px;text-align:left;vertical-align:top}")
	b.WriteString("th{background:#f1f5f9;font-weight:600;width:150px}")
	b.WriteString("img{width:640px;max-width:100%;border:1px solid #e5e7eb;border-radius:8px;background:#0a0a0d}")
	b.WriteString(".muted{color:#64748b;font-size:12px}.grid{display:flex;gap:24px;flex-wrap:wrap}")
	b.WriteString("</style></head><body>")

	b.WriteString("<h1>C-thermal 热成像分析报告</h1>")
	fmt.Fprintf(&b, "<p class=\"muted\">生成时间：%s · C-thermal Studio</p>",
		html.EscapeString(data.Generated.Format("2006-01-02 15:04:05")))

	b.WriteString("<h2>设备与帧</h2><table>")
	writeReportRow(&b, "设备状态", data.DeviceState)
	if data.DeviceVersion != "" {
		writeReportRow(&b, "固件版本", data.DeviceVersion)
	}
	if data.Frame != nil {
		writeReportRow(&b, "帧序号", fmt.Sprintf("#%d", data.Frame.Seq))
		writeReportRow(&b, "采集时间", data.Frame.At.Format("2006-01-02 15:04:05.000"))
		writeReportRow(&b, "数据方向", orientationText(data.Frame.XFlipped))
		writeReportRow(&b, "Stale 标记", boolText(data.Frame.Stale))
		writeReportRow(&b, "TaRaw", formatTemp(data.Frame.TaRaw))
		writeReportRow(&b, "TaUsed", formatTemp(data.Frame.TaUsed))
	}
	writeReportRow(&b, "色阶范围", fmt.Sprintf("%s ~ %s（%s）",
		formatTemp(data.Span.Min), formatTemp(data.Span.Max), spanAutoText(data.Span.Auto)))
	writeReportRow(&b, "调色板", data.Render.Palette.String())
	b.WriteString("</table>")

	b.WriteString("<h2>热图</h2>")
	fmt.Fprintf(&b, "<img alt=\"640×480 热图\" src=\"data:image/png;base64,%s\">",
		base64.StdEncoding.EncodeToString(pngData))

	b.WriteString("<h2>全帧统计</h2><table>")
	writeStatsRows(&b, data.Full)
	b.WriteString("</table>")

	b.WriteString("<h2>区域统计</h2>")
	if data.Region == nil {
		b.WriteString("<p class=\"muted\">当前未建立矩形区域。</p>")
	} else {
		fmt.Fprintf(&b, "<p class=\"muted\">列 %d–%d · 行 %d–%d</p>",
			data.Region.X0, data.Region.X1, data.Region.Y0, data.Region.Y1)
		b.WriteString("<table>")
		writeStatsRows(&b, data.RegionStats)
		b.WriteString("</table>")
	}

	b.WriteString("<h2>线段剖面</h2>")
	if data.LineStart == nil || data.LineEnd == nil {
		b.WriteString("<p class=\"muted\">当前未建立线段。</p>")
	} else {
		fmt.Fprintf(&b, "<p class=\"muted\">(%d,%d) → (%d,%d) · %d 个采样点</p>",
			data.LineStart.X, data.LineStart.Y, data.LineEnd.X, data.LineEnd.Y, len(data.Profile))
		if stats, ok := profileStats(data.Profile); ok {
			b.WriteString("<table>")
			writeStatsRows(&b, stats)
			b.WriteString("</table>")
		}
		b.WriteString("<table><thead><tr><th>序号</th><th>温度</th></tr></thead><tbody>")
		for i, value := range data.Profile {
			fmt.Fprintf(&b, "<tr><td>%d</td><td>%s</td></tr>", i, html.EscapeString(formatTemp(value)))
		}
		b.WriteString("</tbody></table>")
	}

	b.WriteString("</body></html>\n")
	return []byte(b.String())
}

func writeReportRow(b *strings.Builder, key, value string) {
	fmt.Fprintf(b, "<tr><th>%s</th><td>%s</td></tr>",
		html.EscapeString(key), html.EscapeString(value))
}

func writeStatsRows(b *strings.Builder, stats thermal.Stats) {
	writeReportRow(b, "最高", formatTemp(stats.Max))
	writeReportRow(b, "最低", formatTemp(stats.Min))
	writeReportRow(b, "平均", formatTemp(stats.Mean))
	writeReportRow(b, "中心", formatTemp(stats.Center))
	writeReportRow(b, "有效像素", fmt.Sprintf("%d / %d", stats.Valid, stats.Total))
}

func boolText(v bool) string {
	if v {
		return "是"
	}
	return "否"
}

func spanAutoText(auto bool) string {
	if auto {
		return "自动"
	}
	return "手动"
}
