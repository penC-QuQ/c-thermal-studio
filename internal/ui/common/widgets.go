package common

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
)

func Card(c *ui.Context) ui.Element {
	t := c.Theme()
	return ui.Column(c).Padding(18).Gap(14).Radius(12).
		Background(t.Surface).Border(1, t.Border)
}

// PageBody 固定页面骨架，滚动交给页面内的局部区域。
func PageBody(c *ui.Context, fn func()) ui.Element {
	return ui.Column(c).Fill().MinHeight(0).Padding(20).Gap(16).Children(fn)
}

// PanelScroll 让一侧面板独立滚动，父容器必须有确定高度。
func PanelScroll(c *ui.Context, fn func()) ui.Element {
	return ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().Children(fn)
	})
}

// ActionBar 是页面顶部的固定操作条。
func ActionBar(c *ui.Context, fn func()) ui.Element {
	t := c.Theme()
	return ui.Row(c).Shrink(0).FillWidth().Height(60).Padding(10, 14).Gap(10).Radius(12).
		Background(t.Surface).Border(1, t.Border).AlignItems(ui.Center).Children(fn)
}

func IconButton(c *ui.Context, svg *ui.SVG, tip string) ui.Element {
	return ui.Button(c, "").Padding(6, 8).Children(func() {
		ui.Icon(c, svg).FontSize(14)
	}).Tooltip(tip).Label(tip)
}

func ToolButton(c *ui.Context, svg *ui.SVG, label string) ui.Element {
	return ui.Button(c, "").Padding(6, 10).Children(func() {
		ui.Icon(c, svg).FontSize(14)
		ui.Text(c, label).SingleLine()
	})
}

func CardRow(c *ui.Context) ui.Element {
	t := c.Theme()
	return ui.Row(c).Padding(16, 18).Gap(14).Radius(12).AlignItems(ui.Center).
		Background(t.Surface).Border(1, t.Border)
}

func SectionTitle(c *ui.Context, title, desc string) {
	t := c.Theme()
	ui.Column(c).Gap(3).Children(func() {
		ui.Text(c, title).FontSize(15).Bold()
		if desc != "" {
			ui.Text(c, desc).FontSize(12).TextColor(t.TextMuted)
		}
	})
}

func Muted(c *ui.Context, text string) ui.Element {
	return ui.Text(c, text).FontSize(12).TextColor(c.Theme().TextMuted)
}

func Body(c *ui.Context, text string) ui.Element {
	return ui.Text(c, text).FontSize(13)
}

func Mono(c *ui.Context, text string) ui.Element {
	return ui.Text(c, text).Font("monospace").FontSize(12)
}

func Dot(c *ui.Context, color ui.Color) ui.Element {
	return ui.Box(c).Size(8, 8).Radius(4).Background(color)
}

func StatusPill(c *ui.Context, label string, color ui.Color) ui.Element {
	t := c.Theme()
	return ui.Row(c).Gap(6).Padding(4, 10).Radius(999).AlignItems(ui.Center).
		Background(t.Background).Border(1, t.Border).Children(func() {
		Dot(c, color)
		ui.Text(c, label).FontSize(12).TextColor(t.Text)
	})
}

func KV(c *ui.Context, key, value string) {
	t := c.Theme()
	ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Text(c, key).FontSize(12).TextColor(t.TextMuted).Width(96)
		ui.Text(c, value).FontSize(13).Grow(1).SingleLine().Tooltip(value)
	})
}

func KeyHint(c *ui.Context, key, label string) ui.Element {
	t := c.Theme()
	return ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
		ui.Text(c, key).Font("monospace").FontSize(10).Padding(2, 5).Radius(4).
			Background(t.Background).Border(1, t.Border).TextColor(t.TextMuted).SingleLine()
		ui.Text(c, label).FontSize(11).TextColor(t.TextMuted).SingleLine()
	})
}

func Hint(c *ui.Context, text string) ui.Element {
	t := c.Theme()
	return ui.Row(c).Gap(8).Padding(10, 12).Radius(8).AlignItems(ui.Start).
		Background(t.Background).Border(1, t.Border).Children(func() {
		ui.Icon(c, IconAlert).FontSize(14).TextColor(t.Warning)
		ui.Text(c, text).FontSize(12).TextColor(t.TextMuted).Grow(1)
	})
}

func EmptyState(c *ui.Context, svg *ui.SVG, title, desc string) ui.Element {
	return emptyState(c, svg, title, desc, "", nil)
}

// EmptyStateAction 在空状态下方按文档流放置操作按钮。
func EmptyStateAction(c *ui.Context, svg *ui.SVG, title, desc, action string, fn func()) ui.Element {
	return emptyState(c, svg, title, desc, action, fn)
}

func emptyState(c *ui.Context, svg *ui.SVG, title, desc, action string, fn func()) ui.Element {
	t := c.Theme()
	return ui.Column(c).Fill().Center().Gap(10).Padding(40).Children(func() {
		ui.Icon(c, svg).FontSize(34).TextColor(t.TextMuted)
		ui.Text(c, title).FontSize(15).Bold()
		if desc != "" {
			ui.Text(c, desc).FontSize(12).TextColor(t.TextMuted).TextAlign(ui.Center).MaxWidth(420)
		}
		if action != "" {
			btn := ui.PrimaryButton(c, action).Padding(6, 18)
			if btn.Clicked() && fn != nil {
				fn()
			}
		}
	})
}

func FormatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

func FormatClock(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.Format("15:04:05")
}

func FormatDateTime(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.Format("2006-01-02 15:04:05")
}

func Ago(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	d := time.Since(t)
	switch {
	case d < time.Second:
		return "刚刚"
	case d < time.Minute:
		return fmt.Sprintf("%d 秒前", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%d 分钟前", int(d.Minutes()))
	default:
		return fmt.Sprintf("%d 小时前", int(d.Hours()))
	}
}
