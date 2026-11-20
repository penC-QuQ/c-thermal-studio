package gallery

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"c-thermal-studio/internal/app"
	gal "c-thermal-studio/internal/gallery"
	"c-thermal-studio/internal/ui/common"
)

const thumbLimit = 300

var (
	zoomLabels = []string{"4×", "8×", "16×"}
	zoomScales = []int{4, 8, 16}
)

type Page struct {
	app *app.App

	inited  bool
	root    string
	roots   []string
	choice  string
	items   []gal.Item
	scanErr string

	grid   ui.GridState
	chosen int

	thumbs    map[string]*ui.Bitmap
	thumbErrs map[string]string

	zoom int

	busy     bool
	busyText string

	confirmDelete bool
}

func New(a *app.App) *Page {
	return &Page{
		app:       a,
		chosen:    -1,
		zoom:      1,
		thumbs:    map[string]*ui.Bitmap{},
		thumbErrs: map[string]string{},
	}
}

func (p *Page) View(c *ui.Context) {
	if !p.inited {
		p.inited = true
		p.detect()
	}

	ui.Row(c).Fill().AlignItems(ui.Stretch).Padding(20).Gap(16).Children(func() {
		ui.Column(c).Grow(1).Gap(14).Children(func() {
			p.toolbar(c)
			p.content(c)
		})
		ui.Column(c).Width(320).FillHeight().Children(func() {
			ui.Scroll(c).Grow(1).Children(func() {
				p.detail(c)
			})
		})
	})

	p.confirm(c)
}

func (p *Page) detect() {
	p.roots = gal.CandidateRoots()
	root, err := gal.FindDeviceRoot()
	if err != nil {
		p.root = ""
		p.items = nil
		p.chosen = -1
		p.scanErr = err.Error()
		p.clearThumbs()
		p.choice = ""
		if len(p.roots) > 0 {
			p.choice = p.roots[0]
		}
		return
	}
	p.scanRoot(root, "")
}

func (p *Page) scanRoot(root string, keepPath string) {
	if root != p.root {
		p.grid = ui.GridState{}
	}
	p.root = root
	p.choice = root
	items, err := gal.NewLibrary(root).List()
	if err != nil {
		p.items = nil
		p.chosen = -1
		p.scanErr = err.Error()
		p.clearThumbs()
		return
	}
	p.scanErr = ""
	p.setItems(items, keepPath)
}

func (p *Page) refresh() {
	if p.busy {
		return
	}
	roots := gal.CandidateRoots()
	p.roots = roots
	if p.root != "" && hasRoot(roots, p.root) {
		p.scanRoot(p.root, p.selectedPath())
		return
	}
	p.detect()
}

func (p *Page) setItems(items []gal.Item, keepPath string) {
	p.items = items
	p.clearThumbs()
	p.chosen = -1
	if keepPath != "" {
		for i := range items {
			if items[i].Path == keepPath {
				p.chosen = i
				break
			}
		}
	}
}

func (p *Page) clearThumbs() {
	clear(p.thumbs)
	clear(p.thumbErrs)
}

func (p *Page) selected() (gal.Item, bool) {
	if p.chosen < 0 || p.chosen >= len(p.items) {
		return gal.Item{}, false
	}
	return p.items[p.chosen], true
}

func (p *Page) selectedPath() string {
	item, ok := p.selected()
	if !ok {
		return ""
	}
	return item.Path
}

func (p *Page) scale() int {
	if p.zoom < 0 || p.zoom >= len(zoomScales) {
		return zoomScales[1]
	}
	return zoomScales[p.zoom]
}

func (p *Page) thumb(item gal.Item) (*ui.Bitmap, string) {
	if bmp, ok := p.thumbs[item.Path]; ok {
		return bmp, ""
	}
	if msg, ok := p.thumbErrs[item.Path]; ok {
		return nil, msg
	}
	if len(p.thumbs)+len(p.thumbErrs) >= thumbLimit {
		p.clearThumbs()
	}
	img, err := gal.LoadImage(item.Path)
	if err != nil {
		p.thumbErrs[item.Path] = err.Error()
		return nil, err.Error()
	}
	bmp := ui.NewBitmap(img).Pixelated()
	p.thumbs[item.Path] = bmp
	return bmp, ""
}

func (p *Page) toolbar(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Padding(12, 14).Gap(10).Radius(10).
		Background(t.Surface).Border(1, t.Border).Children(func() {
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, common.IconSDCard).FontSize(18).TextColor(t.Accent)

			ui.Column(c).Gap(2).Grow(1).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, "相册根目录").FontSize(11).TextColor(t.TextMuted)
					if p.root != "" {
						ui.Text(c, p.root).Font("monospace").FontSize(13).Bold()
						common.StatusPill(c, "可移动磁盘", t.Success)
					} else {
						ui.Text(c, "未检测到设备 SD 卡").FontSize(13).Bold().TextColor(t.Danger)
					}
				})
				ui.Text(c, p.subtitle()).FontSize(11).TextColor(t.TextMuted).SingleLine()
			})

			if len(p.roots) > 0 {
				if p.choice == "" {
					p.choice = p.roots[0]
				}
				sel := ui.Select(c, &p.choice, p.roots).Width(90)
				sel.Label("相册根目录").Tooltip("选择其他可移动磁盘")
				sel.Disabled(p.busy)
				if sel.Changed() && p.choice != "" {
					p.scanRoot(p.choice, "")
				}
			}
		})

		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Spacer(c)
			rescan := common.ToolButton(c, common.IconRefresh, "重新扫描").Key("gallery-refresh")
			rescan.Disabled(p.busy)
			if rescan.Clicked() {
				p.refresh()
			}
			open := common.ToolButton(c, common.IconFolder, "打开文件夹").Key("gallery-open")
			if p.root == "" {
				open.Disabled(true)
			} else if open.Clicked() {
				p.openFolder()
			}
		})
	})
}

func (p *Page) subtitle() string {
	if p.scanErr != "" {
		return "扫描失败：" + p.scanErr
	}
	if p.root == "" {
		return "未检测到可移动磁盘，请插入设备 SD 卡后重新扫描"
	}
	return fmt.Sprintf("自动检测的可移动磁盘 · 共 %d 张热图", len(p.items))
}

func (p *Page) content(c *ui.Context) {
	if p.scanErr != "" {
		p.emptyState(c, common.IconAlert, "无法读取 SD 卡相册", p.scanErr, "重试", p.refresh)
		return
	}
	if len(p.items) == 0 {
		p.emptyState(c, common.IconImage, "未找到热图",
			"请先在设备上拍照，SD 卡会生成 IMG_*.bmp 格式的热图文件。", "重新扫描", p.refresh)
		return
	}
	p.gridView(c)
}

func (p *Page) emptyState(c *ui.Context, svg *ui.SVG, title, desc, action string, fn func()) {
	t := c.Theme()
	ui.Box(c).Grow(1).FillWidth().Radius(12).Background(t.Surface).
		Border(1, t.Border).Children(func() {
		common.EmptyState(c, svg, title, desc)
		if action == "" {
			return
		}
		btn := ui.PrimaryButton(c, action).Padding(7, 20).
			Attach(ui.AnchorCenter, ui.AnchorCenter).Top(82)
		if btn.Clicked() {
			fn()
		}
	})
}

func (p *Page) gridView(c *ui.Context) {
	t := c.Theme()
	p.grid.Selected = &p.chosen
	p.grid.Key = func(i int) any {
		if i < 0 || i >= len(p.items) {
			return i
		}
		return p.items[i].Path
	}
	p.grid.Label = func(i int) string {
		if i < 0 || i >= len(p.items) {
			return ""
		}
		return p.items[i].Name
	}

	ui.GridView(c, &p.grid, len(p.items), 148, 122, func(i int) {
		item := p.items[i]
		bmp, decodeErr := p.thumb(item)
		ui.Column(c).Fill().Gap(4).Children(func() {
			if bmp != nil {
				ui.Image(c, bmp).Fit(ui.Contain).Grow(1)
			} else {
				ui.Box(c).Grow(1).Center().Tooltip(decodeErr).Children(func() {
					ui.Icon(c, common.IconAlert).FontSize(20).TextColor(t.Danger)
				})
			}
			ui.Text(c, item.Name).FontSize(10).SingleLine().
				TextAlign(ui.Center).TextColor(t.TextMuted)
		})
	}).Grow(1)
}

func (p *Page) detail(c *ui.Context) {
	t := c.Theme()
	common.Card(c).Children(func() {
		common.SectionTitle(c, "热图详情", "点击左侧缩略图查看，可按倍率放大导出为 PNG")

		item, ok := p.selected()
		if !ok {
			ui.Column(c).Height(200).Center().Gap(8).Radius(8).
				Background(ui.Hex("#0a0a0d")).Children(func() {
				ui.Icon(c, common.IconImage).FontSize(26).TextColor(t.TextMuted)
				ui.Text(c, "尚未选择热图").FontSize(12).TextColor(t.TextMuted)
			})
			return
		}

		bmp, decodeErr := p.thumb(item)
		preview := ui.Box(c).FillWidth().AspectRatio(4.0/3.0).Radius(8).
			Background(ui.Hex("#0a0a0d")).Border(1, t.Border).Clip().Center()
		if bmp != nil {
			preview.Children(func() {
				ui.Image(c, bmp).Fill().Fit(ui.Contain)
			})
		} else {
			preview.Children(func() {
				ui.Column(c).Gap(6).Padding(10).Center().Children(func() {
					ui.Icon(c, common.IconAlert).FontSize(22).TextColor(t.Danger)
					ui.Text(c, "热图解码失败").FontSize(12).Bold()
					ui.Text(c, decodeErr).FontSize(10).TextColor(t.TextMuted).
						MaxLines(3).TextAlign(ui.Center)
				})
			})
		}

		common.KV(c, "文件名", item.Name)
		common.KV(c, "文件大小", common.FormatBytes(item.Size))
		common.KV(c, "修改时间", common.FormatDateTime(item.ModTime))
		common.KV(c, "原始分辨率", "32 × 24")

		ui.Divider(c)

		ui.Text(c, "导出倍率").FontSize(12).TextColor(t.TextMuted)
		ui.Segmented(c.Key("gallery-zoom"), &p.zoom, zoomLabels...).FillEqually().Label("导出倍率")
		common.Muted(c, fmt.Sprintf("最近邻放大 %d 倍，导出 %d × %d 像素 PNG",
			p.scale(), 32*p.scale(), 24*p.scale()))

		export := actionButton(c, common.IconDownload, "导出 PNG…", true).Key("gallery-export")
		export.Disabled(p.busy)
		if export.Clicked() {
			p.export(item, p.scale())
		}

		reveal := actionButton(c, common.IconExternal, "在资源管理器中显示", false).Key("gallery-reveal")
		if reveal.Clicked() {
			mygo.Shell.ShowItemInFolder(item.Path)
		}

		del := actionButton(c, common.IconTrash, "删除", false).Key("gallery-delete")
		del.Disabled(p.busy)
		if del.Clicked() {
			p.confirmDelete = true
		}

		if p.busy {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Spinner(c)
				ui.Text(c, p.busyText).FontSize(11).TextColor(t.TextMuted).SingleLine()
			})
		}
	})
}

func actionButton(c *ui.Context, svg *ui.SVG, label string, primary bool) ui.Element {
	var btn ui.Element
	if primary {
		btn = ui.PrimaryButton(c, "")
	} else {
		btn = ui.Button(c, "")
	}
	btn.Grow(1).Padding(7, 10)
	btn.Children(func() {
		ui.Icon(c, svg).FontSize(14)
		ui.Text(c, label).SingleLine()
	})
	return btn
}

func (p *Page) confirm(c *ui.Context) {
	item, ok := p.selected()
	message := "所选热图将从 SD 卡中永久删除，此操作无法撤销。"
	if ok {
		message = fmt.Sprintf("将永久删除 %s，此操作无法撤销。", item.Name)
	}
	if ui.AlertDialog(c, &p.confirmDelete, "删除热图？", message, "取消", "删除") == 1 && ok {
		p.deleteItem(item)
	}
}

func (p *Page) export(item gal.Item, scale int) {
	if p.busy {
		return
	}
	p.busy, p.busyText = true, "正在导出 "+item.Name+"…"
	lib := gal.NewLibrary(p.root)
	name := strings.TrimSuffix(item.Name, filepath.Ext(item.Name)) + ".png"

	go func() {
		dir := exportDir()
		_ = os.MkdirAll(dir, 0o755)

		var (
			dest string
			err  error
		)
		mygo.RunOnMain(func() {
			dest, err = mygo.Dialog.Save(mygo.SaveDialogOptions{
				Parent:      p.app.Window(),
				Title:       "导出热图",
				DefaultPath: filepath.Join(dir, name),
				Filters:     []mygo.FileFilter{{Name: "PNG 图片", Extensions: []string{"png"}}},
			})
		})
		if err == nil && dest != "" {
			err = lib.Export(item, dest, scale)
		}

		mygo.RunOnMain(func() {
			p.busy, p.busyText = false, ""
			switch {
			case err != nil:
				p.app.Notify(app.NoticeError, "导出热图失败: "+err.Error())
			case dest != "":
				p.app.Notify(app.NoticeSuccess, "已导出热图: "+dest)
			}
			p.redraw()
		})
	}()
}

func (p *Page) deleteItem(item gal.Item) {
	if p.busy {
		return
	}
	p.busy, p.busyText = true, "正在删除 "+item.Name+"…"
	lib := gal.NewLibrary(p.root)
	path := item.Path

	go func() {
		err := lib.Delete(item)
		var (
			items   []gal.Item
			listErr error
		)
		if err == nil {
			items, listErr = lib.List()
		}

		mygo.RunOnMain(func() {
			p.busy, p.busyText = false, ""
			switch {
			case err != nil:
				p.app.Notify(app.NoticeError, err.Error())
			case listErr != nil:
				p.dropItem(path)
				p.app.Notify(app.NoticeWarning,
					"已删除 "+item.Name+"，但刷新列表失败: "+listErr.Error())
			default:
				p.items = items
				p.chosen = -1
				delete(p.thumbs, path)
				delete(p.thumbErrs, path)
				p.app.Notify(app.NoticeSuccess, "已删除热图: "+item.Name)
			}
			p.redraw()
		})
	}()
}

func (p *Page) dropItem(path string) {
	kept := make([]gal.Item, 0, len(p.items))
	for _, item := range p.items {
		if item.Path != path {
			kept = append(kept, item)
		}
	}
	p.items = kept
	p.chosen = -1
	delete(p.thumbs, path)
	delete(p.thumbErrs, path)
}

func (p *Page) openFolder() {
	if p.root == "" {
		return
	}
	if err := mygo.Shell.OpenPath(p.root); err != nil {
		p.app.Notify(app.NoticeError, "打开相册文件夹失败: "+err.Error())
	}
}

func (p *Page) redraw() {
	w := p.app.Window()
	if w == nil || w.IsDestroyed() {
		return
	}
	w.Update(func() {})
}

func exportDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "."
	}
	return filepath.Join(home, "Pictures", "C-thermal", "exports")
}

func hasRoot(roots []string, root string) bool {
	for _, r := range roots {
		if strings.EqualFold(r, root) {
			return true
		}
	}
	return false
}
