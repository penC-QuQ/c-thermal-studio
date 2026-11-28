package gallery

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"c-thermal-studio/internal/app"
	gal "c-thermal-studio/internal/gallery"
	"c-thermal-studio/internal/thermal"
	"c-thermal-studio/internal/ui/common"
)

const (
	thumbLimit = 300

	minViewZoom     = 1
	maxViewZoom     = 16
	defaultViewZoom = 8
	defaultViewW    = 284
	defaultViewH    = 213
	defaultSourceW  = 32
	defaultSourceH  = 24
)

var (
	zoomLabels   = []string{"4×", "8×", "16×"}
	zoomScales   = []int{4, 8, 16}
	formatLabels = []string{"PNG", "JPG"}
	formatValues = []string{"png", "jpg"}
)

type Page struct {
	app *app.App

	inited  bool
	stale   bool
	revSeen uint64
	root    string
	roots   []string
	choice  string
	items   []gal.Item
	scanErr string

	grid      ui.GridState
	chosen    int
	selection ui.Selection[string]

	thumbs    map[string]*ui.Bitmap
	thumbErrs map[string]string

	thermals    map[string]*gal.PhotoThermal
	thermalErrs map[string]error
	viewThermal *gal.PhotoThermal
	hoverX      int
	hoverY      int
	hoverOK     bool

	zoom int

	sideMode int

	viewPath   string
	viewZoom   float32
	viewPanX   float32
	viewPanY   float32
	viewW      float32
	viewH      float32
	viewSrcW   int
	viewSrcH   int
	viewDrag   bool
	dragX      float32
	dragY      float32
	wheelAccum float32

	batchFormat    int
	batchZoom      int
	batchOutDir    string
	batchOverwrite bool

	busy      bool
	busyText  string
	progress  float64
	jobCancel context.CancelFunc
	jobSeq    uint64

	confirmDelete bool
}

func New(a *app.App) *Page {
	return &Page{
		app:            a,
		chosen:         -1,
		zoom:           1,
		thumbs:         map[string]*ui.Bitmap{},
		thumbErrs:      map[string]string{},
		thermals:       map[string]*gal.PhotoThermal{},
		thermalErrs:    map[string]error{},
		batchZoom:      1,
		batchOutDir:    exportDir(),
		batchOverwrite: false,
	}
}

func (p *Page) View(c *ui.Context) {
	rev := p.app.GalleryRevision()
	if !p.inited {
		p.inited = true
		p.revSeen = rev
		p.detect()
	} else if !p.busy {
		switch {
		case p.stale:
			p.stale = false
			p.revSeen = rev
			p.refresh()
		case rev != p.revSeen:
			p.revSeen = rev
			p.refresh()
		}
	}

	root := ui.Column(c).Fill().MinHeight(0).Padding(20).Gap(12)
	root.OnUnmount(func() { p.stale = true })
	root.Children(func() {
		ui.Row(c).Grow(1).MinHeight(0).Gap(16).AlignItems(ui.Stretch).Children(func() {
			ui.Column(c).Grow(1).MinHeight(0).Gap(10).Children(func() {
				p.toolbar(c)
				if p.selection.Len() > 0 {
					p.selectionBar(c)
				}
				p.content(c)
			})
			ui.Column(c).Width(320).FillHeight().MinHeight(0).Gap(10).Children(func() {
				ui.Segmented(c.Key("gallery-side-mode"), &p.sideMode, "详情", "批量操作").FillEqually().Label("右侧面板")
				common.PanelScroll(c, func() {
					ui.Column(c).FillWidth().Padding(0, 0, 8, 0).Children(func() {
						if p.sideMode == 1 {
							p.batchCard(c)
						} else {
							p.detail(c)
						}
					})
				})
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
		p.selection.Clear()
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
		p.selection.Clear()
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
	p.pruneSelection()
}

func (p *Page) pruneSelection() {
	if p.selection.Len() == 0 {
		return
	}
	alive := make(map[string]struct{}, len(p.items))
	for _, item := range p.items {
		alive[item.Path] = struct{}{}
	}
	var stale []string
	for path := range p.selection.All() {
		if _, ok := alive[path]; !ok {
			stale = append(stale, path)
		}
	}
	for _, path := range stale {
		p.selection.Remove(path)
	}
}

func (p *Page) clearThumbs() {
	clear(p.thumbs)
	clear(p.thumbErrs)
	clear(p.thermals)
	clear(p.thermalErrs)
	p.viewThermal = nil
	p.hoverOK = false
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

func (p *Page) selectedItems() []gal.Item {
	if p.selection.Len() == 0 {
		return nil
	}
	items := make([]gal.Item, 0, p.selection.Len())
	for _, item := range p.items {
		if p.selection.Has(item.Path) {
			items = append(items, item)
		}
	}
	return items
}

func (p *Page) selectAll() {
	for _, item := range p.items {
		p.selection.Add(item.Path)
	}
	if p.chosen < 0 && len(p.items) > 0 {
		p.chosen = 0
	}
}

func (p *Page) scale() int {
	if p.zoom < 0 || p.zoom >= len(zoomScales) {
		return zoomScales[1]
	}
	return zoomScales[p.zoom]
}

func (p *Page) batchScale() int {
	if p.batchZoom < 0 || p.batchZoom >= len(zoomScales) {
		return zoomScales[1]
	}
	return zoomScales[p.batchZoom]
}

func (p *Page) batchFormatValue() string {
	if p.batchFormat < 0 || p.batchFormat >= len(formatValues) {
		return formatValues[0]
	}
	return formatValues[p.batchFormat]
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

func (p *Page) thermal(item gal.Item) (*gal.PhotoThermal, error) {
	if photo, ok := p.thermals[item.Path]; ok {
		return photo, nil
	}
	if err, ok := p.thermalErrs[item.Path]; ok {
		return nil, err
	}
	photo, err := gal.LoadThermalPhoto(item.Path)
	if err != nil {
		p.thermalErrs[item.Path] = err
		return nil, err
	}
	p.thermals[item.Path] = photo
	return photo, nil
}

func (p *Page) toolbar(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Shrink(0).Padding(10, 12).Gap(8).Radius(10).
		Background(t.Surface).Border(1, t.Border).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, common.IconSDCard).FontSize(18).TextColor(t.Accent)

			ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, "相册根目录").FontSize(11).TextColor(t.TextMuted).Shrink(0)
					if p.root != "" {
						ui.Text(c, p.root).Font("monospace").FontSize(12).Bold().
							Grow(1).SingleLine().Tooltip(p.root)
						common.StatusPill(c, "可移动磁盘", t.Success)
					} else {
						ui.Text(c, "未检测到设备 SD 卡").FontSize(12).Bold().TextColor(t.Danger)
					}
				})
				ui.Text(c, p.subtitle()).FontSize(11).TextColor(t.TextMuted).
					SingleLine().Tooltip(p.subtitle())
			})
		})

		ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
			if len(p.roots) > 0 {
				if p.choice == "" {
					p.choice = p.roots[0]
				}
				sel := ui.Select(c, &p.choice, p.roots).Grow(1).MinWidth(120)
				sel.Label("相册根目录").Tooltip("选择其他可移动磁盘")
				sel.Disabled(p.busy)
				if sel.Changed() && p.choice != "" {
					p.scanRoot(p.choice, "")
				}
			}
			rescan := common.ToolButton(c, common.IconRefresh, "重新扫描").Key("gallery-refresh").Shrink(0)
			rescan.Disabled(p.busy)
			if rescan.Clicked() {
				p.refresh()
			}
			open := common.ToolButton(c, common.IconFolder, "打开文件夹").Key("gallery-open").Shrink(0)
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
	return fmt.Sprintf("共 %d 张热图 · 已选 %d 张 · 支持批量导出与原图归档",
		len(p.items), p.selection.Len())
}

func (p *Page) selectionBar(c *ui.Context) {
	t := c.Theme()
	selected := p.selection.Len()
	ui.Row(c).Shrink(0).Padding(8, 12).Gap(8).AlignItems(ui.Center).Wrap().Radius(8).
		Background(t.Surface).Border(1, t.Border).Children(func() {
		ui.Icon(c, common.IconImage).FontSize(14).TextColor(t.Accent)
		ui.Text(c, fmt.Sprintf("已选择 %d / %d 张", selected, len(p.items))).
			FontSize(12).Bold().
			Tooltip("Ctrl+单击多选，Shift+单击连选，Ctrl+A 全选")

		all := ui.Button(c, "全选").Key("gallery-select-all").Padding(5, 12)
		all.Disabled(p.busy || selected == len(p.items))
		if all.Clicked() {
			p.selectAll()
		}

		clearBtn := ui.Button(c, "清除选择").Key("gallery-select-clear").Padding(5, 12)
		clearBtn.Disabled(p.busy || selected == 0)
		if clearBtn.Clicked() {
			p.selection.Clear()
		}

		batch := ui.Button(c, "批量操作").Key("gallery-batch-open").Padding(5, 12)
		batch.Disabled(p.busy)
		if batch.Clicked() {
			p.sideMode = 1
		}
	})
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
	ui.Box(c).Grow(1).MinHeight(0).FillWidth().Radius(12).Background(t.Surface).
		Border(1, t.Border).Children(func() {
		common.EmptyStateAction(c, svg, title, desc, action, fn)
	})
}

func (p *Page) gridView(c *ui.Context) {
	t := c.Theme()
	p.grid.Selected = &p.chosen
	p.grid.Selection = &p.selection
	p.grid.Key = func(i int) any {
		if i < 0 || i >= len(p.items) {
			return ""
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
				ui.Image(c, bmp).Fit(ui.Contain).Grow(1).Clip().Tooltip(item.Name)
			} else {
				ui.Box(c).Grow(1).Center().Tooltip(decodeErr).Children(func() {
					ui.Icon(c, common.IconAlert).FontSize(20).TextColor(t.Danger)
				})
			}
			ui.Text(c, item.Name).FontSize(10).SingleLine().Tooltip(item.Name).
				TextAlign(ui.Center).TextColor(t.TextMuted)
		})
	}).Grow(1).MinHeight(0)
}

func (p *Page) detail(c *ui.Context) {
	t := c.Theme()
	item, ok := p.selected()
	if !ok {
		p.viewThermal = nil
		p.hoverOK = false
		common.Card(c).Children(func() {
			common.SectionTitle(c, "热图详情", "点击左侧缩略图查看，滚轮缩放，拖动平移")
			ui.Column(c).Height(200).Center().Gap(8).Radius(8).
				Background(ui.Hex("#0a0a0d")).Children(func() {
				ui.Icon(c, common.IconImage).FontSize(26).TextColor(t.TextMuted)
				ui.Text(c, "尚未选择热图").FontSize(12).TextColor(t.TextMuted)
			})
		})
		return
	}
	if p.viewPath != item.Path {
		p.resetView(item.Path)
		p.hoverOK = false
	}
	photo, photoErr := p.thermal(item)
	p.viewThermal = photo

	common.Card(c).Children(func() {
		common.SectionTitle(c, "热图详情", "点击左侧缩略图查看，滚轮缩放，拖动平移")

		bmp, decodeErr := p.thumb(item)
		cursor := ui.CursorCrosshair
		if p.viewDrag {
			cursor = ui.CursorGrabbing
		}
		preview := ui.Box(c).FillWidth().AspectRatio(4.0/3.0).Radius(8).
			Background(ui.Hex("#0a0a0d")).Border(1, t.Border).Clip().
			Cursor(cursor).Tooltip("滚轮缩放 1×–16×，拖动平移，双击复位，悬停读取像素温度")
		preview.HandleInput(func(ev ui.InputEvent) bool {
			return p.zoomInput(ev)
		})
		if bmp != nil {
			preview.Draw(func(pr *ui.Painter, r ui.Rect) {
				p.drawZoom(pr, r, bmp)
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

		if x, y, over := preview.PointerPosition(); over {
			if col, row, hit := p.pixelAt(x, y); hit {
				p.hoverX, p.hoverY, p.hoverOK = col, row, true
			} else {
				p.hoverOK = false
			}
		} else {
			p.hoverOK = false
		}

		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, fmt.Sprintf("查看 %s", viewZoomLabel(p.viewZoom))).FontSize(12).Bold()
			ui.Spacer(c)
			if photo != nil {
				ui.Text(c, p.pixelText(photo)).FontSize(11).TextColor(t.Accent).SingleLine()
			} else {
				common.Muted(c, "滚轮缩放 · 拖动平移")
			}
		})

		common.KV(c, "文件名", item.Name)
		common.KV(c, "文件大小", common.FormatBytes(item.Size))
		common.KV(c, "修改时间", common.FormatDateTime(item.ModTime))
		common.KV(c, "原始分辨率", "32 × 24")

		ui.Divider(c)
		common.SectionTitle(c, "像素温度", "温度矩阵随照片保存在 BMP 尾部，悬停预览图读取单点")
		p.thermalInfo(c, photo, photoErr)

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
				ui.Text(c, p.busyText).FontSize(11).TextColor(t.TextMuted).Grow(1).SingleLine()
				if p.jobCancel != nil {
					if ui.Button(c, "取消").Key("gallery-cancel").Padding(4, 10).Clicked() {
						p.cancelJob()
					}
				}
			})
			if p.jobCancel != nil {
				ui.Progress(c, p.progress).TextColor(t.Accent)
			}
		}
	})
}

func (p *Page) thermalInfo(c *ui.Context, photo *gal.PhotoThermal, loadErr error) {
	t := c.Theme()
	if loadErr != nil {
		color := t.TextMuted
		title := "该照片未附带温度数据"
		desc := "可能由旧固件保存，或拍照时热成像快照无效。"
		if !errors.Is(loadErr, gal.ErrNoThermalTail) {
			color = t.Warning
			title = "温度数据解析失败"
			desc = loadErr.Error()
		}
		ui.Row(c).Gap(8).Padding(8, 10).Radius(7).AlignItems(ui.Center).
			Background(t.Background).Border(1, t.Border).Children(func() {
			ui.Icon(c, common.IconAlert).FontSize(14).TextColor(color)
			ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, title).FontSize(11).Bold().TextColor(color).SingleLine()
				ui.Text(c, desc).FontSize(10).TextColor(t.TextMuted).MaxLines(2).Tooltip(desc)
			})
		})
		return
	}
	if photo == nil {
		return
	}

	common.KV(c, "光标像素", p.pixelText(photo))
	common.KV(c, "最高温度", fmt.Sprintf("%s · 列 %d 行 %d",
		photoTempText(photo.Max), photo.MaxX, photo.MaxY))
	common.KV(c, "最低温度", fmt.Sprintf("%s · 列 %d 行 %d",
		photoTempText(photo.Min), photo.MinX, photo.MinY))
	common.KV(c, "平均温度", photoTempText(photo.Mean))
	common.KV(c, "中心温度", photoTempText(photo.Center))
	common.KV(c, "环境温度", fmt.Sprintf("TaRaw %s · TaUsed %s",
		photoTempText(photo.TaRaw), photoTempText(photo.TaUsed)))
	common.KV(c, "色阶范围", fmt.Sprintf("%s ~ %s",
		photoTempText(photo.ScaleMin), photoTempText(photo.ScaleMax)))
	common.KV(c, "帧序号", fmt.Sprintf("#%d", photo.Seq))
	common.KV(c, "发射率", fmt.Sprintf("%.3f", photo.Emissivity))
	common.KV(c, "调色板", thermal.Palette(photo.Palette).String())
	common.KV(c, "数据状态", thermalStateText(photo))
	if photo.Valid < photo.Total {
		common.KV(c, "有效像素", fmt.Sprintf("%d / %d", photo.Valid, photo.Total))
	}
	common.Muted(c, "预览图白框为光标像素，红/蓝点分别为最高/最低温度位置。")
}

func (p *Page) pixelText(photo *gal.PhotoThermal) string {
	if photo == nil {
		return "—"
	}
	if !p.hoverOK {
		return "悬停预览图读取像素温度"
	}
	temp, ok := photo.At(p.hoverX, p.hoverY)
	if !ok {
		return fmt.Sprintf("列 %d · 行 %d · —", p.hoverX, p.hoverY)
	}
	return fmt.Sprintf("列 %d · 行 %d · %s", p.hoverX, p.hoverY, photoTempText(temp))
}

func (p *Page) pixelAt(x, y float32) (int, int, bool) {
	if p.viewZoom <= 0 || p.viewSrcW <= 0 || p.viewSrcH <= 0 || p.viewW <= 0 || p.viewH <= 0 {
		return 0, 0, false
	}
	dw := float32(p.viewSrcW) * p.viewZoom
	dh := float32(p.viewSrcH) * p.viewZoom
	ox, oy := p.originX(dw), p.originY(dh)
	if x < ox || y < oy || x >= ox+dw || y >= oy+dh {
		return 0, 0, false
	}
	col := int((x - ox) / p.viewZoom)
	row := int((y - oy) / p.viewZoom)
	if col < 0 || col >= p.viewSrcW || row < 0 || row >= p.viewSrcH {
		return 0, 0, false
	}
	return col, row, true
}

func photoTempText(v float32) string {
	if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
		return "—"
	}
	return fmt.Sprintf("%.2f °C", v)
}

func thermalStateText(photo *gal.PhotoThermal) string {
	var parts []string
	if photo.XFlipped {
		parts = append(parts, "方向已校正")
	}
	if photo.Stale {
		parts = append(parts, "快照过期")
	}
	if photo.FrameSkew {
		parts = append(parts, "半帧错位")
	}
	if len(parts) == 0 {
		return "原始数据"
	}
	return strings.Join(parts, " · ")
}

func paintTag(pr *ui.Painter, bounds ui.Rect, x, y float32, text string, bg, fg ui.Color) {
	const size = float32(11)
	w := float32(len([]rune(text)))*size*0.75 + 10
	h := float32(19)
	x = clampFloat(x, bounds.X+2, bounds.X+bounds.W-w-2)
	y = clampFloat(y, bounds.Y+2, bounds.Y+bounds.H-h-2)
	pr.Fill(ui.Rect{X: x, Y: y, W: w, H: h}, bg, 4)
	pr.Text(x+5, y+3, text, size, fg)
}

func (p *Page) batchCard(c *ui.Context) {
	t := c.Theme()
	selected := p.selection.Len()
	total := len(p.items)
	busy := p.busy

	common.Card(c).Children(func() {
		common.SectionTitle(c, "批量导出与原图归档", "多选后批量导出 PNG/JPG，或复制 SD 卡原始 BMP")

		if selected == 0 {
			ui.Row(c).Gap(8).Children(func() {
				all := ui.Button(c, "全选").Key("gallery-select-all").Grow(1).Padding(5, 10)
				all.Disabled(busy || total == 0)
				if all.Clicked() {
					p.selectAll()
				}

				clearBtn := ui.Button(c, "清除选择").Key("gallery-select-clear").Grow(1).Padding(5, 10)
				clearBtn.Disabled(true)
				if clearBtn.Clicked() {
					p.selection.Clear()
				}
			})
		}

		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "格式").FontSize(12).TextColor(t.TextMuted).Width(44)
			seg := ui.Segmented(c.Key("gallery-batch-format"), &p.batchFormat, formatLabels...)
			seg.FillEqually().Grow(1).Label("批量导出格式")
			seg.Disabled(busy)
		})

		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "倍率").FontSize(12).TextColor(t.TextMuted).Width(44)
			seg := ui.Segmented(c.Key("gallery-batch-scale"), &p.batchZoom, zoomLabels...)
			seg.FillEqually().Grow(1).Label("批量导出倍率")
			seg.Disabled(busy)
		})
		common.Muted(c, fmt.Sprintf("最近邻放大 %d 倍，单张输出 %d × %d 像素",
			p.batchScale(), 32*p.batchScale(), 24*p.batchScale()))

		ui.Column(c).Gap(6).Children(func() {
			ui.Text(c, "导出目录").FontSize(12).TextColor(t.TextMuted)
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, p.batchOutDir).Font("monospace").FontSize(11).
					TextColor(t.TextMuted).Grow(1).SingleLine().Tooltip(p.batchOutDir)
				choose := ui.Button(c, "选择…").Key("gallery-batch-dir").Padding(5, 12)
				choose.Disabled(busy)
				if choose.Clicked() {
					p.chooseBatchDir()
				}
			})
		})

		overwrite := ui.Checkbox(c.Key("gallery-batch-overwrite"), &p.batchOverwrite, "覆盖同名文件")
		overwrite.Disabled(busy)

		ui.Row(c).Gap(8).Children(func() {
			exportSelected := ui.PrimaryButton(c, fmt.Sprintf("导出选中 (%d)", selected)).
				Key("gallery-batch-export").Grow(1).Padding(7, 10)
			exportSelected.Disabled(busy || selected == 0)
			if exportSelected.Clicked() {
				p.startBatchExport(p.selectedItems())
			}

			exportAll := ui.Button(c, fmt.Sprintf("导出全部 (%d)", total)).
				Key("gallery-batch-export-all").Grow(1).Padding(7, 10)
			exportAll.Disabled(busy || total == 0)
			if exportAll.Clicked() {
				p.startBatchExport(append([]gal.Item(nil), p.items...))
			}
		})

		ui.Divider(c)

		ui.Row(c).Gap(8).Children(func() {
			archiveSelected := ui.Button(c, fmt.Sprintf("归档选中 (%d)", selected)).
				Key("gallery-archive-selected").Grow(1).Padding(7, 10)
			archiveSelected.Disabled(busy || selected == 0)
			if archiveSelected.Clicked() {
				p.startArchive(p.selectedItems())
			}

			archiveAll := ui.Button(c, fmt.Sprintf("归档全部 (%d)", total)).
				Key("gallery-archive-all").Grow(1).Padding(7, 10)
			archiveAll.Disabled(busy || total == 0)
			if archiveAll.Clicked() {
				p.startArchive(append([]gal.Item(nil), p.items...))
			}
		})
		common.Muted(c, "原图归档到 图片\\C-thermal\\archive\\<yyyyMMdd-HHmmss>\\，文件名保持不变。")

		if busy && p.jobCancel != nil {
			ui.Divider(c)
			ui.Progress(c, p.progress).TextColor(t.Accent)
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, p.busyText).FontSize(11).TextColor(t.TextMuted).Grow(1).SingleLine()
				cancel := ui.Button(c, "取消").Key("gallery-cancel").Padding(5, 12)
				if cancel.Clicked() {
					p.cancelJob()
				}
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
	p.progress, p.jobCancel = 0, nil
	p.jobSeq++
	seq := p.jobSeq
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
			if p.jobSeq != seq {
				return
			}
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
	p.progress, p.jobCancel = 0, nil
	p.jobSeq++
	seq := p.jobSeq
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
			if p.jobSeq != seq {
				return
			}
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
				delete(p.thermals, path)
				delete(p.thermalErrs, path)
				p.pruneSelection()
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
	delete(p.thermals, path)
	delete(p.thermalErrs, path)
	p.selection.Remove(path)
	if p.viewPath == path {
		p.resetView("")
		p.viewThermal = nil
		p.hoverOK = false
	}
}

func (p *Page) chooseBatchDir() {
	if p.busy {
		return
	}
	p.busy, p.busyText = true, "正在等待目录选择…"
	p.progress, p.jobCancel = 0, nil
	p.jobSeq++
	seq := p.jobSeq
	win := p.app.Window()
	start := p.batchOutDir
	if strings.TrimSpace(start) == "" {
		start = exportDir()
	}

	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:      win,
			Title:       "选择导出目录",
			ButtonLabel: "选择",
			DefaultPath: start,
			Directory:   true,
		})
		mygo.RunOnMain(func() {
			if p.jobSeq != seq {
				return
			}
			p.busy, p.busyText = false, ""
			switch {
			case err != nil:
				p.app.Notify(app.NoticeError, "选择导出目录失败: "+err.Error())
			case len(paths) > 0 && paths[0] != "":
				p.batchOutDir = paths[0]
			}
			p.redraw()
		})
	}()
}

func (p *Page) startBatchExport(items []gal.Item) {
	if p.busy || len(items) == 0 {
		return
	}
	outDir := strings.TrimSpace(p.batchOutDir)
	if outDir == "" {
		p.app.Notify(app.NoticeError, "请先选择批量导出目录")
		return
	}
	opts := gal.ExportOptions{
		Scale:     p.batchScale(),
		Format:    p.batchFormatValue(),
		OutDir:    outDir,
		Overwrite: p.batchOverwrite,
	}

	ctx, cancel := context.WithCancel(context.Background())
	p.jobSeq++
	seq := p.jobSeq
	p.busy, p.busyText = true, fmt.Sprintf("正在导出 0/%d…", len(items))
	p.progress, p.jobCancel = 0, cancel
	p.redraw()

	go func() {
		defer cancel()
		result, err := gal.ExportManyContext(ctx, items, opts, func(done, total int) {
			mygo.RunOnMain(func() {
				if p.jobSeq != seq {
					return
				}
				p.progress = float64(done) / float64(total)
				p.busyText = fmt.Sprintf("正在导出 %d/%d…", done, total)
				p.redraw()
			})
		})
		mygo.RunOnMain(func() {
			if p.jobSeq != seq {
				return
			}
			p.finishJob()
			switch {
			case err != nil:
				p.app.Notify(app.NoticeError, "批量导出失败: "+err.Error())
			case result.Canceled:
				p.app.Notify(app.NoticeWarning,
					fmt.Sprintf("批量导出已取消，已完成 %d/%d 张", result.Done, result.Total))
			case len(result.Failed) > 0:
				p.app.Notify(app.NoticeWarning, fmt.Sprintf(
					"批量导出完成：成功 %d 张，失败 %d 张。%v",
					result.Succeeded, len(result.Failed), result.FirstError()))
			default:
				p.app.Notify(app.NoticeSuccess,
					fmt.Sprintf("已导出 %d 张热图到 %s", result.Succeeded, outDir))
			}
			p.redraw()
		})
	}()
}

func (p *Page) startArchive(items []gal.Item) {
	if p.busy || len(items) == 0 {
		return
	}
	base, err := gal.DefaultArchiveDir(time.Now())
	if err != nil {
		p.app.Notify(app.NoticeError, "无法确定归档目录: "+err.Error())
		return
	}
	archiveDir := uniqueArchiveDir(base)

	ctx, cancel := context.WithCancel(context.Background())
	p.jobSeq++
	seq := p.jobSeq
	p.busy, p.busyText = true, fmt.Sprintf("正在归档 0/%d…", len(items))
	p.progress, p.jobCancel = 0, cancel
	p.redraw()

	go func() {
		defer cancel()
		result, err := gal.ArchiveManyContext(ctx, items, archiveDir, func(done, total int) {
			mygo.RunOnMain(func() {
				if p.jobSeq != seq {
					return
				}
				p.progress = float64(done) / float64(total)
				p.busyText = fmt.Sprintf("正在归档 %d/%d…", done, total)
				p.redraw()
			})
		})
		mygo.RunOnMain(func() {
			if p.jobSeq != seq {
				return
			}
			p.finishJob()
			switch {
			case err != nil:
				p.app.Notify(app.NoticeError, "原图归档失败: "+err.Error())
			case result.Canceled:
				p.app.Notify(app.NoticeWarning,
					fmt.Sprintf("原图归档已取消，已完成 %d/%d 张", result.Done, result.Total))
			case len(result.Failed) > 0:
				p.app.Notify(app.NoticeWarning, fmt.Sprintf(
					"原图归档完成：成功 %d 张，失败 %d 张。%v",
					result.Succeeded, len(result.Failed), result.FirstError()))
			default:
				p.app.Notify(app.NoticeSuccess,
					fmt.Sprintf("已归档 %d 张原图到 %s", result.Succeeded, archiveDir))
			}
			p.redraw()
		})
	}()
}

func (p *Page) cancelJob() {
	if p.jobCancel == nil {
		return
	}
	p.jobCancel()
	p.busyText = "正在取消…"
	p.redraw()
}

func (p *Page) finishJob() {
	p.jobSeq++
	p.busy, p.busyText = false, ""
	p.progress, p.jobCancel = 0, nil
}

func (p *Page) resetView(path string) {
	p.viewPath = path
	p.viewZoom = defaultViewZoom
	p.viewPanX, p.viewPanY = 0, 0
	p.viewDrag = false
	p.wheelAccum = 0
}

func (p *Page) resetZoom() {
	p.viewZoom = defaultViewZoom
	p.viewPanX, p.viewPanY = 0, 0
	p.viewDrag = false
	p.wheelAccum = 0
}

func (p *Page) zoomInput(ev ui.InputEvent) bool {
	switch ev.Kind {
	case ui.InputScroll:
		p.ensureViewGeometry()
		steps := float32(0)
		if ev.Precise {
			p.wheelAccum += ev.DY
			for p.wheelAccum <= -40 {
				steps++
				p.wheelAccum += 40
			}
			for p.wheelAccum >= 40 {
				steps--
				p.wheelAccum -= 40
			}
		} else if ev.DY < 0 {
			steps = 1
		} else if ev.DY > 0 {
			steps = -1
		}
		if steps != 0 {
			p.zoomAt(ev.X, ev.Y, p.viewZoom+steps)
		}
		return true
	case ui.InputZoom:
		z := float32(math.Round(float64(p.viewZoom * ev.Scale)))
		p.zoomAt(ev.X, ev.Y, z)
		return true
	case ui.InputPointerDown:
		if ev.Button != 0 {
			return false
		}
		if ev.Clicks >= 2 {
			p.resetZoom()
			return true
		}
		p.viewDrag = true
		p.dragX, p.dragY = ev.X, ev.Y
		return true
	case ui.InputPointerMove:
		if !p.viewDrag {
			return false
		}
		p.panBy(ev.X-p.dragX, ev.Y-p.dragY)
		p.dragX, p.dragY = ev.X, ev.Y
		return true
	case ui.InputPointerUp:
		if !p.viewDrag {
			return false
		}
		p.viewDrag = false
		return true
	}
	return false
}

func (p *Page) ensureViewGeometry() {
	if p.viewW <= 0 {
		p.viewW = defaultViewW
	}
	if p.viewH <= 0 {
		p.viewH = defaultViewH
	}
	if p.viewSrcW <= 0 {
		p.viewSrcW = defaultSourceW
	}
	if p.viewSrcH <= 0 {
		p.viewSrcH = defaultSourceH
	}
}

func (p *Page) zoomAt(x, y, z float32) {
	p.ensureViewGeometry()
	z = clampFloat(z, minViewZoom, maxViewZoom)
	if z == p.viewZoom {
		return
	}

	old := p.viewZoom
	if old <= 0 {
		old = 1
	}
	dwOld := float32(p.viewSrcW) * old
	dhOld := float32(p.viewSrcH) * old
	ox := p.originX(dwOld)
	oy := p.originY(dhOld)
	srcX := (x - ox) / old
	srcY := (y - oy) / old

	p.viewZoom = z
	dwNew := float32(p.viewSrcW) * z
	dhNew := float32(p.viewSrcH) * z
	if dwNew <= p.viewW {
		p.viewPanX = 0
	} else {
		p.viewPanX = clampFloat(x-srcX*z, p.viewW-dwNew, 0)
	}
	if dhNew <= p.viewH {
		p.viewPanY = 0
	} else {
		p.viewPanY = clampFloat(y-srcY*z, p.viewH-dhNew, 0)
	}
	p.wheelAccum = 0
}

func (p *Page) panBy(dx, dy float32) {
	p.ensureViewGeometry()
	dw := float32(p.viewSrcW) * p.viewZoom
	dh := float32(p.viewSrcH) * p.viewZoom
	p.viewPanX = clampFloat(p.viewPanX+dx, minFloat(p.viewW-dw, 0), 0)
	p.viewPanY = clampFloat(p.viewPanY+dy, minFloat(p.viewH-dh, 0), 0)
}

func (p *Page) originX(width float32) float32 {
	if width <= p.viewW {
		return (p.viewW - width) / 2
	}
	return clampFloat(p.viewPanX, p.viewW-width, 0)
}

func (p *Page) originY(height float32) float32 {
	if height <= p.viewH {
		return (p.viewH - height) / 2
	}
	return clampFloat(p.viewPanY, p.viewH-height, 0)
}

func (p *Page) drawZoom(pr *ui.Painter, r ui.Rect, bmp *ui.Bitmap) {
	srcW, srcH := bmp.Size()
	if srcW <= 0 || srcH <= 0 || r.W <= 0 || r.H <= 0 {
		return
	}
	p.viewW, p.viewH = r.W, r.H
	p.viewSrcW, p.viewSrcH = srcW, srcH
	p.viewZoom = clampFloat(p.viewZoom, minViewZoom, maxViewZoom)

	dw := float32(srcW) * p.viewZoom
	dh := float32(srcH) * p.viewZoom
	p.viewPanX = clampFloat(p.viewPanX, minFloat(p.viewW-dw, 0), 0)
	p.viewPanY = clampFloat(p.viewPanY, minFloat(p.viewH-dh, 0), 0)

	ox := p.originX(dw)
	oy := p.originY(dh)
	imgRect := ui.Rect{X: r.X + ox, Y: r.Y + oy, W: dw, H: dh}
	pr.Clip(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H}, 8, func() {
		pr.ImageRegion(bmp,
			ui.Rect{W: float32(srcW), H: float32(srcH)},
			imgRect,
			ui.ImageOptions{})
		p.drawThermalOverlay(pr, r, imgRect, srcW, srcH)
	})
}

func (p *Page) drawThermalOverlay(pr *ui.Painter, view, imgRect ui.Rect, srcW, srcH int) {
	if p.viewThermal == nil {
		return
	}
	if p.viewThermal.Valid > 0 {
		p.drawTempMarker(pr, imgRect, p.viewThermal.MaxX, p.viewThermal.MaxY, ui.Hex("#ef4444"))
		p.drawTempMarker(pr, imgRect, p.viewThermal.MinX, p.viewThermal.MinY, ui.Hex("#3b82f6"))
	}
	if !p.hoverOK || p.hoverX < 0 || p.hoverY < 0 || p.hoverX >= srcW || p.hoverY >= srcH {
		return
	}

	cell := ui.Rect{
		X: imgRect.X + float32(p.hoverX)*p.viewZoom,
		Y: imgRect.Y + float32(p.hoverY)*p.viewZoom,
		W: p.viewZoom,
		H: p.viewZoom,
	}
	cx, cy := cell.X+cell.W/2, cell.Y+cell.H/2
	pr.Fill(ui.Rect{X: imgRect.X, Y: cy - 0.5, W: imgRect.W, H: 1}, ui.RGBA(255, 255, 255, 0.30), 0)
	pr.Fill(ui.Rect{X: cx - 0.5, Y: imgRect.Y, W: 1, H: imgRect.H}, ui.RGBA(255, 255, 255, 0.30), 0)
	pr.Stroke(cell, ui.Hex("#ffffff"), 0, 1.5)

	temp, ok := p.viewThermal.At(p.hoverX, p.hoverY)
	label := fmt.Sprintf("列 %d · 行 %d · %s", p.hoverX, p.hoverY, photoTempText(temp))
	if !ok {
		label = fmt.Sprintf("列 %d · 行 %d · —", p.hoverX, p.hoverY)
	}
	tagBounds := ui.Rect{
		X: maxFloat(imgRect.X, view.X),
		Y: maxFloat(imgRect.Y, view.Y),
		W: minFloat(imgRect.X+imgRect.W, view.X+view.W) - maxFloat(imgRect.X, view.X),
		H: minFloat(imgRect.Y+imgRect.H, view.Y+view.H) - maxFloat(imgRect.Y, view.Y),
	}
	if tagBounds.W > 0 && tagBounds.H > 0 {
		paintTag(pr, tagBounds, cx+8, cy+8, label, ui.RGBA(12, 12, 16, 0.92), ui.Hex("#ffffff"))
	}
}

func (p *Page) drawTempMarker(pr *ui.Painter, imgRect ui.Rect, x, y int, color ui.Color) {
	cx := imgRect.X + (float32(x)+0.5)*p.viewZoom
	cy := imgRect.Y + (float32(y)+0.5)*p.viewZoom
	pr.Fill(ui.Rect{X: cx - 3, Y: cy - 3, W: 6, H: 6}, color, 3)
	pr.Stroke(ui.Rect{X: cx - 4, Y: cy - 4, W: 8, H: 8}, ui.RGBA(0, 0, 0, 0.6), 0, 1)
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

func uniqueArchiveDir(base string) string {
	if _, err := os.Stat(base); os.IsNotExist(err) {
		return base
	}
	for i := 2; i < 1000; i++ {
		candidate := fmt.Sprintf("%s-%d", base, i)
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
	return base
}

func viewZoomLabel(z float32) string {
	return fmt.Sprintf("%.0f×", z)
}

func clampFloat(v, lo, hi float32) float32 {
	if hi < lo {
		lo, hi = hi, lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func minFloat(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}

func maxFloat(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

func hasRoot(roots []string, root string) bool {
	for _, r := range roots {
		if strings.EqualFold(r, root) {
			return true
		}
	}
	return false
}
