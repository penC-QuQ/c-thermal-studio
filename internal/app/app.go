package app

import (
	"image"
	"sync"
	"time"

	"c-thermal-studio/internal/protocol"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	PageDashboard = "dashboard"
	PageScreen    = "screen"
	PageCamera    = "camera"
	PageAnalysis  = "analysis"
	PageGallery   = "gallery"
	PageLogs      = "logs"
	PageFirmware  = "firmware"
	PageSettings  = "settings"
)

const Version = "0.4.1"

func DisplayVersion() string {
	if v := mygo.App.Version(); v != "" {
		return v
	}
	return Version
}

type PageDef struct {
	ID       string
	Title    string
	Subtitle string
}

var Pages = []PageDef{
	{PageDashboard, "概览", "设备状态与快捷入口"},
	{PageScreen, "设备屏幕", "320×240 屏幕镜像与虚拟遥控"},
	{PageCamera, "热成像预览", "UVC 实时热成像画面"},
	{PageAnalysis, "热成像分析", "实时温度矩阵、区域统计与温度曲线"},
	{PageGallery, "SD 卡相册", "热图浏览与批量导出"},
	{PageLogs, "串口日志", "固件运行日志实时监视"},
	{PageFirmware, "固件升级", "UF2 一键升级与救砖"},
	{PageSettings, "设备设置", "成像参数与系统选项"},
}

func PageDefByID(id string) PageDef {
	for _, p := range Pages {
		if p.ID == id {
			return p
		}
	}
	return Pages[0]
}

type NoticeKind int

const (
	NoticeInfo NoticeKind = iota
	NoticeSuccess
	NoticeWarning
	NoticeError
)

type Notice struct {
	Text string
	Kind NoticeKind
	At   time.Time
}

type App struct {
	Dev *Device
	Scr *Screen
	Thm *Thermal

	mu        sync.Mutex
	page      string
	notice    Notice
	noticeSeq uint64

	winMu sync.RWMutex
	win   *mygo.Window

	bitmap    *ui.Bitmap
	bitmapSeq uint64

	thermalMu  sync.Mutex
	thermal    *protocol.ThermalFrame
	thermalSeq uint64

	photoMu    sync.Mutex
	galleryRev uint64
}

func New() *App {
	return &App{page: PageDashboard, Dev: NewDevice(), Scr: NewScreen(), Thm: NewThermal()}
}

func (a *App) Close() {
	a.Thm.Stop()
	a.Scr.Stop()
	a.Dev.Stop()
}

func (a *App) Attach(w *mygo.Window) {
	a.winMu.Lock()
	a.win = w
	a.winMu.Unlock()
	a.Scr.Start(a.Dev.GrabScreen, a.postFrame, a.invalidate)
	a.Thm.Start(a.Dev.GrabThermal, a.postThermal, a.invalidate)
	a.Dev.Start(a.invalidate)
}

func (a *App) Window() *mygo.Window {
	a.winMu.RLock()
	defer a.winMu.RUnlock()
	return a.win
}

func (a *App) Page() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.page
}

func (a *App) SetPage(id string) {
	a.mu.Lock()
	changed := a.page != id
	a.page = id
	a.mu.Unlock()
	if changed && a.Window() != nil {
		a.invalidate()
	}
}

func (a *App) Notify(kind NoticeKind, text string) {
	a.mu.Lock()
	a.notice = Notice{Text: text, Kind: kind, At: time.Now()}
	a.noticeSeq++
	a.mu.Unlock()
	a.invalidate()
}

func (a *App) CurrentNotice() (Notice, uint64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.notice, a.noticeSeq
}

func (a *App) GalleryRevision() uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.galleryRev
}

func (a *App) bumpGallery() {
	a.mu.Lock()
	a.galleryRev++
	a.mu.Unlock()
	a.invalidate()
}

func (a *App) invalidate() {
	mygo.RunOnMain(func() {
		w := a.Window()
		if w != nil && !w.IsDestroyed() {
			w.Invalidate()
		}
	})
}

func (a *App) postFrame(img *image.RGBA) {
	mygo.RunOnMain(func() {
		w := a.Window()
		if w == nil || w.IsDestroyed() {
			return
		}
		w.Update(func() {
			if a.bitmap == nil {
				a.bitmap = ui.NewBitmap(img)
			} else {
				a.bitmap.Update(img)
			}
			a.bitmapSeq++
		})
	})
}

func (a *App) Bitmap() *ui.Bitmap {
	return a.bitmap
}

func (a *App) BitmapSeq() uint64 {
	return a.bitmapSeq
}

func (a *App) postThermal(frame *protocol.ThermalFrame) {
	a.thermalMu.Lock()
	a.thermal = frame
	a.thermalSeq++
	a.thermalMu.Unlock()
	a.invalidate()
}

func (a *App) ThermalSnapshot() (*protocol.ThermalFrame, uint64) {
	a.thermalMu.Lock()
	defer a.thermalMu.Unlock()
	return a.thermal, a.thermalSeq
}
