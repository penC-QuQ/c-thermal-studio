package logs

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"c-thermal-studio/internal/app"
	"c-thermal-studio/internal/logview"
	"c-thermal-studio/internal/serial"
	"c-thermal-studio/internal/ui/common"
)

const (
	autoPort  = "自动检测"
	allLevels = "全部级别"
	pollEvery = 300 * time.Millisecond
)

type logRow struct {
	at    string
	text  string
	key   string
	level logview.Level
}

var levelOptions = []string{allLevels, "信息", "警告", "错误"}

type Page struct {
	app     *app.App
	session *logview.Session

	ports       []serial.PortInfo
	portOptions []string
	portChoice  string
	portErr     string

	filter      string
	levelChoice string
	filtered    []logRow
	matched     []logview.Line
	list        ui.ListState

	startErr string
}

func New(a *app.App) *Page {
	p := &Page{
		app:         a,
		session:     logview.New(),
		portOptions: []string{autoPort},
		portChoice:  autoPort,
		levelChoice: allLevels,
	}
	p.loadPorts()
	return p
}

func (p *Page) View(c *ui.Context) {
	p.applyFilter(p.session.Lines())

	root := ui.Column(c).Fill().MinHeight(0).Padding(20).Gap(12)
	root.OnUnmount(p.session.Stop)
	root.Children(func() {
		p.toolbar(c)

		info := p.session.Info()
		paused := info.Running && info.Paused
		p.logArea(c)

		if info.Running || paused {
			c.After(pollEvery)
		}
	})
}

func (p *Page) toolbar(c *ui.Context) {
	t := c.Theme()
	info := p.session.Info()
	paused := info.Running && info.Paused

	ui.Column(c).Shrink(0).Padding(12).Gap(10).Radius(12).
		Background(t.Surface).Border(1, t.Border).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
			ui.Text(c, "端口").FontSize(12).TextColor(t.TextMuted)

			sel := ui.Select(c.Key("logs-port"), &p.portChoice, p.portOptions).
				Width(240).Label("串口端口").Disabled(info.Running)
			if sel.Changed() {
				p.startErr = ""
			}

			if common.ToolButton(c, common.IconRefresh, "刷新端口").Key("logs-ports").Clicked() {
				if err := p.loadPorts(); err != nil {
					p.app.Notify(app.NoticeError, err.Error())
				}
				c.Invalidate()
			}

			if info.Running {
				if ui.Button(c, "停止监视").Key("logs-toggle").Clicked() {
					p.session.Stop()
					c.Invalidate()
				}
			} else if ui.PrimaryButton(c, "开始监视").Key("logs-toggle").Clicked() {
				p.start(c)
			}

			pauseIcon := common.IconPause
			pauseLabel := "暂停"
			if paused {
				pauseIcon = common.IconPlay
				pauseLabel = "继续"
			}
			if common.ToolButton(c, pauseIcon, pauseLabel).Key("logs-pause").Disabled(!info.Running).Clicked() {
				p.session.SetPaused(!info.Paused)
				c.Invalidate()
			}

			if common.ToolButton(c, common.IconTrash, "清空").Key("logs-clear").
				Disabled(info.Lines == 0).Clicked() {
				p.session.Clear()
				p.filtered = nil
				p.matched = nil
				p.list = ui.ListState{}
				c.Invalidate()
			}

			if common.ToolButton(c, common.IconSave, "导出筛选").Key("logs-export").
				Disabled(len(p.filtered) == 0).Clicked() {
				p.export(p.matched, "导出筛选后的日志", "-filtered")
			}

			if common.ToolButton(c, common.IconSave, "导出全部").Key("logs-export-all").
				Disabled(info.Lines == 0).Clicked() {
				p.export(p.session.Lines(), "导出全部日志", "")
			}
		})

		info = p.session.Info()
		p.statusRow(c, info, info.Running && info.Paused)
	})
}

func (p *Page) statusRow(c *ui.Context, info logview.Info, paused bool) {
	t := c.Theme()

	ui.Column(c).Gap(8).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			level := ui.Select(c.Key("logs-level"), &p.levelChoice, levelOptions).
				Width(120).Label("日志级别")
			if level.Changed() {
				p.applyFilter(p.session.Lines())
				p.list = ui.ListState{}
			}

			field := ui.SearchField(c.Key("logs-search"), &p.filter).
				Placeholder("过滤日志关键字（不区分大小写）").
				Label("过滤串口日志").Grow(1).MaxWidth(420)
			if field.Changed() {
				p.applyFilter(p.session.Lines())
				p.list = ui.ListState{}
			}

			if errText := p.errorText(info); errText != "" {
				ui.Text(c, errText).FontSize(12).TextColor(t.Danger).
					MaxLines(1).MaxWidth(320).Tooltip(errText)
			}
		})

		ui.Row(c).Gap(10).AlignItems(ui.Center).Wrap().Children(func() {
			label := "已停止"
			color := t.TextMuted
			if info.Running {
				label = "运行中"
				color = t.Success
			}
			if paused {
				label = "已暂停"
				color = t.Warning
			}
			common.StatusPill(c, label, color)

			port := info.Port
			if port == "" {
				port = "—"
			}
			common.Muted(c, "端口 "+port).SingleLine()
			common.Muted(c, fmt.Sprintf("累计 %d 行", info.Total)).SingleLine()
			if p.filterActive() {
				common.Muted(c, fmt.Sprintf("匹配 %d 行", len(p.filtered))).SingleLine()
			}
		})
	})
}

func (p *Page) logArea(c *ui.Context) {
	t := c.Theme()
	filtered := p.filtered

	p.list.FollowEnd = true
	p.list.Key = func(i int) any { return filtered[i].key }

	if len(filtered) == 0 {
		title := "暂无日志"
		desc := "连接 C-thermal 后点击「开始监视」，固件输出会实时显示在这里。"
		if p.filterActive() {
			title = "没有匹配的日志"
			desc = "当前关键字或级别没有匹配的日志，清空筛选条件可显示全部内容。"
		}
		ui.Box(c).Grow(1).MinHeight(0).Padding(6).Background(t.Surface).
			Border(1, t.Border).Radius(12).Children(func() {
			common.EmptyState(c, common.IconLogs, title, desc)
		})
		return
	}

	ui.List(c, &p.list, len(filtered), func(i int) {
		line := filtered[i]
		tag, tagColor := logLevelTag(t, line.level)
		ui.Row(c).Padding(4, 12).Gap(8).AlignItems(ui.Center).
			Selectable().Children(func() {
			ui.Text(c, tag).FontSize(10).Width(30).Shrink(0).TextColor(tagColor)
			ui.Text(c, line.at).Font("monospace").FontSize(12).
				TextColor(t.TextMuted).Shrink(0)
			ui.Text(c, line.text).Font("monospace").FontSize(12).
				Grow(1).SingleLine().Tooltip(line.text)
		})
	}).Grow(1).MinHeight(0).Label("串口日志").Padding(6).Background(t.Surface).
		Border(1, t.Border).Radius(12).KeepScrollbars(true)
}

func logLevelTag(t *ui.Theme, level logview.Level) (string, ui.Color) {
	switch level {
	case logview.LevelWarning:
		return "警告", t.Warning
	case logview.LevelError:
		return "错误", t.Danger
	case logview.LevelInfo:
		return "信息", t.TextMuted
	}
	return "", t.TextMuted
}

func (p *Page) applyFilter(lines []logview.Line) {
	query := strings.ToLower(strings.TrimSpace(p.filter))
	level := p.selectedLevel()
	rows := p.filtered[:0]
	matched := p.matched[:0]
	for i := range lines {
		if !level.Matches(lines[i].Level()) {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(lines[i].Text), query) {
			continue
		}
		matched = append(matched, lines[i])
		rows = append(rows, logRow{
			at:    "[" + lines[i].At.Format("15:04:05.000") + "]",
			text:  lines[i].Text,
			key:   strconv.Itoa(i) + "|" + strconv.FormatInt(lines[i].At.UnixNano(), 10),
			level: lines[i].Level(),
		})
	}
	p.filtered = rows
	p.matched = matched
}

func (p *Page) selectedLevel() logview.Level {
	switch p.levelChoice {
	case "信息":
		return logview.LevelInfo
	case "警告":
		return logview.LevelWarning
	case "错误":
		return logview.LevelError
	default:
		return logview.LevelAll
	}
}

func (p *Page) filterActive() bool {
	return strings.TrimSpace(p.filter) != "" || p.selectedLevel() != logview.LevelAll
}

func (p *Page) start(c *ui.Context) {
	if err := p.session.Start(p.selectedPort()); err != nil {
		p.startErr = err.Error()
		p.app.Notify(app.NoticeError, err.Error())
	} else {
		p.startErr = ""
		p.portErr = ""
	}
	c.Invalidate()
}

func (p *Page) export(lines []logview.Line, title, suffix string) {
	if len(lines) == 0 {
		p.app.Notify(app.NoticeWarning, "没有可导出的日志行")
		return
	}

	snapshot := make([]logview.Line, len(lines))
	copy(snapshot, lines)

	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      p.app.Window(),
		Title:       title,
		DefaultPath: defaultExportPath(suffix),
		Filters:     []mygo.FileFilter{{Name: "日志文件", Extensions: []string{"log"}}},
	})
	if err != nil {
		p.app.Notify(app.NoticeError, "打开保存对话框失败: "+err.Error())
		return
	}
	if path == "" {
		return
	}
	if filepath.Ext(path) == "" {
		path += ".log"
	}
	go func() {
		if err := logview.ExportLines(path, snapshot); err != nil {
			p.app.Notify(app.NoticeError, "导出日志失败: "+err.Error())
			return
		}
		p.app.Notify(app.NoticeSuccess, "日志已导出: "+path)
	}()
}

func (p *Page) errorText(info logview.Info) string {
	if info.Error != "" {
		return info.Error
	}
	if p.startErr != "" {
		return p.startErr
	}
	return p.portErr
}

func (p *Page) loadPorts() error {
	previous := p.selectedPort()
	ports, err := serial.ListPorts()
	if err != nil {
		p.portErr = err.Error()
		return err
	}

	p.ports = ports
	p.portOptions = make([]string, 0, len(ports)+1)
	p.portOptions = append(p.portOptions, autoPort)
	for _, port := range ports {
		p.portOptions = append(p.portOptions, portLabel(port))
	}

	p.portChoice = autoPort
	for _, port := range ports {
		if port.Device == previous {
			p.portChoice = portLabel(port)
			break
		}
	}
	p.portErr = ""
	return nil
}

func (p *Page) selectedPort() string {
	if p.portChoice == "" || p.portChoice == autoPort {
		return ""
	}
	for _, port := range p.ports {
		if portLabel(port) == p.portChoice {
			return port.Device
		}
	}
	return ""
}

func portLabel(port serial.PortInfo) string {
	description := strings.TrimSpace(port.Description)
	if description == "" {
		return port.Device
	}
	return port.Device + " · " + description
}

func defaultExportPath(suffix string) string {
	dir, err := mygo.App.Path(mygo.PathDocuments)
	if err != nil || dir == "" {
		if home, homeErr := os.UserHomeDir(); homeErr == nil && home != "" {
			dir = filepath.Join(home, "Documents")
		} else {
			dir = "."
		}
	}
	name := "cthermal-" + time.Now().Format("20060102-150405") + suffix + ".log"
	return filepath.Join(dir, "C-thermal", "logs", name)
}
