package firmware

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"c-thermal-studio/internal/app"
	"c-thermal-studio/internal/flashjob"
	"c-thermal-studio/internal/uf2"
	"c-thermal-studio/internal/ui/common"
)

type Page struct {
	app     *app.App
	job     *flashjob.Job
	path    string
	size    string
	log     ui.ListState
	seenSeq uint64

	confirmBoot bool
	choosing    bool
	preparing   bool
	stopping    bool
	rescueOpen  bool
	startErr    string
	pollAt      time.Time
}

func New(a *app.App) *Page {
	return &Page{
		app: a,
		job: flashjob.New(),
		log: ui.ListState{FollowEnd: true},
	}
}

func (p *Page) View(c *ui.Context) {
	snap := p.job.Snapshot()
	st := p.app.Dev.Status()
	volume, _ := uf2.FindVolumeByLabel(uf2.DefaultVolumeLabel)

	p.notifyTerminal(snap)
	p.scheduleRefresh(c, snap)
	if p.confirmBoot && st.State != app.StateOnline {
		p.confirmBoot = false
	}
	if p.stopping && !isRunning(snap.State) && !snap.Stopping {
		p.stopping = false
	}

	ui.Column(c).Fill().MinHeight(0).Padding(20).Gap(12).Children(func() {
		p.statusBar(c, st, volume)
		ui.Row(c).Grow(1).MinHeight(0).Gap(16).AlignItems(ui.Stretch).Children(func() {
			ui.Column(c).Grow(1).MinHeight(0).Children(func() {
				common.PanelScroll(c, func() {
					ui.Column(c).FillWidth().Gap(12).Children(func() {
						common.Muted(c, "升级前确认连接模式、固件版本与升级盘；升级期间请保持 USB 连接，切勿拔线、断电或关闭应用，写入中断可能使设备停留在 Bootloader。")
						p.fileCard(c, snap)
						p.upgradeCard(c, snap)
						p.bootloaderCard(c, st, volume)
					})
				})
			})
			ui.Column(c).Width(380).FillHeight().MinHeight(0).Children(func() {
				p.logCard(c, snap)
			})
		})
	})

	ui.Modal(c, &p.rescueOpen, func() {
		p.rescueDialog(c)
	})
}

func (p *Page) statusBar(c *ui.Context, st app.Status, volume string) {
	t := c.Theme()
	common.ActionBar(c, func() {
		common.StatusPill(c, st.State.String(), connColor(c, st.State)).Tooltip(connSummary(st.State))
		ui.Text(c, "固件版本 "+dash(st.Version)).FontSize(12).TextColor(t.TextMuted).SingleLine()
		ui.Text(c, "C-THERMAL 盘 "+volumeDetail(volume, st.State)).FontSize(12).TextColor(t.TextMuted).SingleLine()
		if st.Error != "" {
			common.StatusPill(c, "设备错误", t.Danger).Tooltip(st.Error)
		}
	})
}

func (p *Page) fileCard(c *ui.Context, snap flashjob.Snapshot) {
	t := c.Theme()
	running := isRunning(snap.State)
	common.Card(c).Children(func() {
		common.SectionTitle(c, "选择固件", "支持 .uf2 与 .bin；.bin 会先校验向量表并自动转换为 UF2")
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			if ui.Button(c, "选择固件…").Key("firmware-file").Disabled(running || p.choosing).Clicked() {
				p.openPicker()
			}
			switch {
			case p.choosing:
				common.Muted(c, "正在等待文件选择…")
			case running:
				common.Muted(c, "升级进行中，完成或取消后可重新选择")
			default:
				common.Muted(c, "仅接受单个固件文件")
			}
		})
		if p.path == "" {
			common.Muted(c, "尚未选择固件文件。")
			return
		}
		ui.Column(c).Gap(8).Children(func() {
			common.KV(c, "文件名", filepath.Base(p.path))
			common.KV(c, "大小", p.size)
			common.KV(c, "类型", fileType(p.path))
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "路径").FontSize(12).TextColor(t.TextMuted).Width(96)
				ui.Text(c, p.path).Font("monospace").FontSize(11).
					TextColor(t.TextMuted).Grow(1).SingleLine()
			})
		})
	})
}

func (p *Page) upgradeCard(c *ui.Context, snap flashjob.Snapshot) {
	t := c.Theme()
	running := isRunning(snap.State)
	stopping := p.stopping || snap.Stopping
	common.Card(c).Children(func() {
		common.SectionTitle(c, "升级", "开始后自动检测升级盘并写入固件")
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			label := stateLabel(snap.State)
			color := stateColor(c, snap.State)
			if p.preparing {
				label = "准备升级环境"
				color = t.Accent
			}
			if stopping {
				label = "正在停止"
				color = t.Warning
			}
			common.StatusPill(c, label, color)
			if running && !stopping {
				common.Muted(c, "升级进行中，请勿拔线")
			}
			if stopping {
				common.Muted(c, "正在等待写协程安全退出，请勿拔线…")
			}
			if p.preparing {
				common.Muted(c, "正在重启设备并等待 C-THERMAL 盘挂载…")
			}
		})
		if running || p.preparing {
			value := -1.0
			if snap.State == flashjob.Flashing && snap.Total > 0 {
				value = float64(snap.BytesWritten) / float64(snap.Total)
				if value < 0 {
					value = 0
				}
				if value > 1 {
					value = 1
				}
			}
			ui.Progress(c, value).TextColor(t.Accent)
			if snap.State == flashjob.Flashing && snap.Total > 0 {
				common.Muted(c, fmt.Sprintf("已写入 %s / %s（%d%%）",
					common.FormatBytes(snap.BytesWritten),
					common.FormatBytes(snap.Total),
					int(value*100)))
			}
		}
		common.Muted(c, "开始后会自动查找 C-THERMAL 盘；若设备仍在 App 模式，将自动重启进入 Bootloader，写入完成后等待 App 恢复。")

		if snap.State == flashjob.Done {
			msg := "升级成功。"
			if snap.Version != "" {
				msg = "升级成功，设备返回固件版本 " + snap.Version
			}
			ui.Text(c, msg).FontSize(13).TextColor(t.Success)
		}
		if snap.State == flashjob.Canceled {
			common.Muted(c, "本次升级已取消，可重新开始。")
		}

		errText := p.startErr
		if errText == "" && snap.State == flashjob.Failed {
			errText = snap.Error
		}
		if errText == "" && snap.State == flashjob.Failed {
			errText = "升级失败，请检查 USB 连接与固件文件后重试。"
		}
		if errText != "" {
			ui.Column(c).Gap(3).Children(func() {
				ui.Text(c, "错误原因").FontSize(12).Bold().TextColor(t.Danger)
				ui.Text(c, errText).FontSize(12).TextColor(t.Danger)
			})
		}

		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			if p.preparing {
				common.Muted(c, "正在准备，请稍候…")
				return
			}
			if running {
				cancelLabel := "取消升级"
				if stopping {
					cancelLabel = "正在停止"
				}
				if ui.Button(c, cancelLabel).Key("firmware-cancel").
					Disabled(stopping).Clicked() {
					p.stopping = true
					p.invalidate()
					go func() {
						p.job.Cancel()
						mygo.RunOnMain(func() {
							p.stopping = false
							p.invalidate()
						})
					}()
				}
				return
			}

			label := "开始升级"
			if snap.State == flashjob.Failed {
				label = "重试"
			}
			if ui.PrimaryButton(c, label).Key("firmware-start").Disabled(p.path == "").Clicked() {
				p.startFlash()
			}
			if p.showRescue(snap) {
				if ui.Button(c, "查看救砖步骤").Key("firmware-rescue").Clicked() {
					p.rescueOpen = true
				}
			}
			if p.path == "" {
				common.Muted(c, "请先选择固件文件")
			}
		})
	})
}

func (p *Page) showRescue(snap flashjob.Snapshot) bool {
	if snap.State == flashjob.Failed {
		return true
	}
	text := strings.ToLower(p.startErr)
	return strings.Contains(p.startErr, "超时") ||
		strings.Contains(text, "timeout") || strings.Contains(text, "deadline")
}

func (p *Page) rescueDialog(c *ui.Context) {
	t := c.Theme()
	steps := []string{
		"断开 USB 电源，等待设备完全断电。",
		"按住编码器中键（PB12）不要松开。",
		"重新上电或按复位，保持按住约 1 秒，直到进入 C-THERMAL UF2 模式。",
		"在资源管理器中把固件 .uf2 拖入 C-THERMAL 盘，等待设备自动复位。",
	}
	ui.Column(c).Gap(14).MaxWidth(620).Children(func() {
		ui.Text(c, "救砖步骤").FontSize(18).Bold()
		common.Muted(c, "仅在升级失败、设备无法进入 App 或 USB 无响应时使用；设备仍可进入 C-THERMAL 盘时优先重新拖入 UF2。")
		ui.Column(c).Gap(6).Children(func() {
			for i, step := range steps {
				ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
					ui.Text(c, fmt.Sprintf("%d.", i+1)).FontSize(12).Bold().
						TextColor(t.Accent).Width(18)
					ui.Text(c, step).FontSize(13).Grow(1)
				})
			}
		})
		common.Hint(c, "UF2 只写入 App 区（0x08010000..0x080FF800），不会覆盖 Bootloader 和设置区。")
		ui.Text(c, "USB 完全无效时，用 DAPLink 通过 SWD 烧录 Bootloader 与 App：").FontSize(12).Bold()
		common.Mono(c, `tools\cthermal.exe flash --backend uv4 --project bootloader`)
		common.Mono(c, `tools\cthermal.exe flash --backend uv4 --project app`)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.PrimaryButton(c, "关闭").Key("firmware-rescue-close").Clicked() {
				p.rescueOpen = false
			}
		})
	})
}

func (p *Page) logCard(c *ui.Context, snap flashjob.Snapshot) {
	p.log.FollowEnd = true
	common.Card(c).FillHeight().Children(func() {
		common.SectionTitle(c, "升级日志", "转换、写入与设备恢复的实时输出")
		if len(snap.Log) == 0 {
			ui.Box(c).Grow(1).MinHeight(0).Center().Children(func() {
				common.Muted(c, "升级开始后显示进度")
			})
			return
		}
		ui.List(c, &p.log, len(snap.Log), func(i int) {
			ui.Text(c, snap.Log[i]).Font("monospace").FontSize(11).Padding(3, 0)
		}).Grow(1).MinHeight(0)
	})
}

func (p *Page) bootloaderCard(c *ui.Context, st app.Status, volume string) {
	common.Card(c).Children(func() {
		common.SectionTitle(c, "Bootloader", "进入 UF2 模式或打开 C-THERMAL 升级盘")
		switch st.State {
		case app.StateOnline:
			common.Muted(c, "重启后 App 连接会中断，设备将挂载 C-THERMAL 升级盘。")
			if ui.Button(c, "重启进入 Bootloader").Key("firmware-bootloader").Clicked() {
				p.confirmBoot = true
			}
		case app.StateBootloader:
			ui.Row(c).Gap(10).Children(func() {
				if ui.Button(c, "打开升级盘").Disabled(volume == "").Clicked() {
					if err := mygo.Shell.OpenPath(volume); err != nil {
						p.app.Notify(app.NoticeError, "打开升级盘失败: "+err.Error())
					}
				}
				if ui.Button(c, "重新检测").Clicked() {
					p.app.Dev.Reconnect()
					p.app.Notify(app.NoticeInfo, "正在重新检测设备与 C-THERMAL 盘…")
				}
			})
			if volume == "" {
				common.Muted(c, "未检测到 C-THERMAL 升级盘，请重新插拔设备后点击「重新检测」。")
			} else {
				common.Muted(c, "升级盘已挂载："+volume)
			}
		default:
			common.Muted(c, "设备未连接，无法进入 Bootloader。请检查 USB 连接后重试。")
			if ui.Button(c, "重新检测").Clicked() {
				p.app.Dev.Reconnect()
				p.app.Notify(app.NoticeInfo, "正在重新检测设备…")
			}
		}
	})

	if p.confirmBoot {
		switch ui.AlertDialog(c, &p.confirmBoot, "重启进入 Bootloader？",
			"设备会断开 App 连接并挂载 C-THERMAL 升级盘，当前画面与操作会中断。",
			"取消", "重启进入") {
		case 1:
			p.app.RebootToBootloader()
		}
	}
}

func (p *Page) openPicker() {
	if p.choosing || isRunning(p.job.Snapshot().State) {
		return
	}
	p.choosing = true
	win := p.app.Window()
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:      win,
			Title:       "选择固件",
			ButtonLabel: "选择",
			Filters: []mygo.FileFilter{{
				Name:       "固件文件（.uf2 / .bin）",
				Extensions: []string{"uf2", "bin"},
			}},
		})
		mygo.RunOnMain(func() {
			p.choosing = false
			if err != nil {
				p.app.Notify(app.NoticeError, "打开文件选择框失败: "+err.Error())
				return
			}
			if len(paths) > 0 {
				p.selectFile(paths[0])
			}
			p.invalidate()
		})
	}()
}

func (p *Page) selectFile(path string) {
	p.path = path
	p.size = "—"
	p.startErr = ""
	info, err := os.Stat(path)
	if err != nil {
		p.startErr = "读取固件文件信息失败: " + err.Error()
		return
	}
	p.size = common.FormatBytes(info.Size())
}

func (p *Page) startFlash() {
	if isRunning(p.job.Snapshot().State) || p.preparing {
		return
	}
	if p.path == "" {
		p.startErr = "尚未选择固件文件"
		return
	}
	p.startErr = ""
	p.preparing = true
	p.app.Notify(app.NoticeInfo, "正在准备升级环境，必要时会重启设备进入 Bootloader…")
	p.invalidate()

	path := p.path
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		err := p.app.Dev.PrepareFlash(ctx)
		cancel()
		if err == nil {
			err = p.job.Start(path)
		}
		mygo.RunOnMain(func() {
			p.preparing = false
			if err != nil {
				p.startErr = err.Error()
				p.app.Notify(app.NoticeError, "无法开始升级: "+err.Error())
				p.app.Dev.Resume()
			}
			p.invalidate()
		})
		if err != nil {
			return
		}
		for isRunning(p.job.Snapshot().State) {
			time.Sleep(500 * time.Millisecond)
		}
		time.Sleep(1500 * time.Millisecond)
		p.app.Dev.Resume()
	}()
}

func (p *Page) notifyTerminal(snap flashjob.Snapshot) {
	if snap.Seq == p.seenSeq {
		return
	}
	switch snap.State {
	case flashjob.Done:
		p.seenSeq = snap.Seq
		msg := "固件升级完成"
		if snap.Version != "" {
			msg += "，版本 " + snap.Version
		}
		p.app.Notify(app.NoticeSuccess, msg)
	case flashjob.Failed:
		p.seenSeq = snap.Seq
		msg := snap.Error
		if msg == "" {
			msg = "固件升级失败"
		}
		p.app.Notify(app.NoticeError, msg)
	case flashjob.Canceled:
		p.seenSeq = snap.Seq
		p.app.Notify(app.NoticeWarning, "固件升级已取消")
	}
}

func (p *Page) scheduleRefresh(c *ui.Context, snap flashjob.Snapshot) {
	if !isRunning(snap.State) {
		return
	}
	now := time.Now()
	if now.Before(p.pollAt) {
		return
	}
	c.After(300 * time.Millisecond)
	p.pollAt = now.Add(300 * time.Millisecond)
}

func (p *Page) invalidate() {
	if w := p.app.Window(); w != nil && !w.IsDestroyed() {
		w.Invalidate()
	}
}

func isRunning(state flashjob.State) bool {
	return state == flashjob.Converting || state == flashjob.Flashing
}

func stateLabel(state flashjob.State) string {
	switch state {
	case flashjob.Converting:
		return "转换中"
	case flashjob.Flashing:
		return "写入中"
	case flashjob.Done:
		return "已完成"
	case flashjob.Failed:
		return "失败"
	case flashjob.Canceled:
		return "已取消"
	default:
		return "待开始"
	}
}

func stateColor(c *ui.Context, state flashjob.State) ui.Color {
	t := c.Theme()
	switch state {
	case flashjob.Converting, flashjob.Flashing:
		return t.Accent
	case flashjob.Done:
		return t.Success
	case flashjob.Failed:
		return t.Danger
	case flashjob.Canceled:
		return t.Warning
	default:
		return t.TextMuted
	}
}

func connColor(c *ui.Context, state app.ConnState) ui.Color {
	t := c.Theme()
	switch state {
	case app.StateOnline:
		return t.Success
	case app.StateBootloader:
		return t.Warning
	case app.StateConnecting:
		return t.Accent
	default:
		return t.TextMuted
	}
}

func connSummary(state app.ConnState) string {
	switch state {
	case app.StateOnline:
		return "可通讯，升级时会自动切换到 Bootloader"
	case app.StateBootloader:
		return "升级盘已挂载，可直接写入 UF2"
	case app.StateConnecting:
		return "正在扫描设备与升级盘…"
	default:
		return "请检查 USB 连接或重新插拔设备"
	}
}

func volumeDetail(volume string, state app.ConnState) string {
	if volume != "" {
		return volume + "（已挂载）"
	}
	if state == app.StateOnline {
		return "未挂载（App 模式）"
	}
	return "未检测到"
}

func fileType(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".uf2":
		return "UF2 固件"
	case ".bin":
		return "BIN 镜像（将自动转换为 UF2）"
	default:
		return "未知类型"
	}
}

func dash(value string) string {
	if value == "" {
		return "—"
	}
	return value
}
