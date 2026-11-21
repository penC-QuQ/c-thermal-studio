package analysis

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"c-thermal-studio/internal/app"
	"c-thermal-studio/internal/protocol"
	"c-thermal-studio/internal/thermal"
)

type reportData struct {
	Generated     time.Time
	DeviceState   string
	DeviceVersion string
	Frame         *protocol.ThermalFrame
	Span          thermal.Span
	Render        thermal.RenderOptions
	Full          thermal.Stats
	Region        *thermal.Region
	RegionStats   thermal.Stats
	LineStart     *gridPoint
	LineEnd       *gridPoint
	Profile       []float32
}

func (p *Page) exportFrame() {
	if exportDisabled(p.frame != nil, p.online(), p.busy) {
		return
	}
	path, err := p.chooseSave("导出当前帧 CSV", defaultFrameCSVPath(), "CSV 文件", "csv")
	if err != nil {
		p.fail("打开保存对话框失败：" + err.Error())
		return
	}
	if path == "" {
		return
	}
	path = ensureExtension(path, ".csv")
	frame := p.frame
	p.beginJob("正在导出当前帧 " + filepath.Base(path) + "…")
	go func() {
		err := writeFrameCSVFile(path, frame)
		mygo.RunOnMain(func() {
			p.finishJob(err, "已导出当前帧："+path)
		})
	}()
}

func (p *Page) exportSeries() {
	if exportDisabled(p.series.Len() > 0, p.online(), p.busy) {
		return
	}
	path, err := p.chooseSave("导出温度曲线 CSV", defaultSeriesCSVPath(), "CSV 文件", "csv")
	if err != nil {
		p.fail("打开保存对话框失败：" + err.Error())
		return
	}
	if path == "" {
		return
	}
	path = ensureExtension(path, ".csv")
	samples := p.series.Samples()
	p.beginJob("正在导出温度曲线 " + filepath.Base(path) + "…")
	go func() {
		err := writeSeriesCSVFile(path, samples)
		mygo.RunOnMain(func() {
			p.finishJob(err, "已导出温度曲线："+path)
		})
	}()
}

func (p *Page) exportReport() {
	if exportDisabled(p.frame != nil, p.online(), p.busy) {
		return
	}
	path, err := p.chooseSave("保存分析报告", defaultReportPath(), "HTML 报告", "html")
	if err != nil {
		p.fail("打开保存对话框失败：" + err.Error())
		return
	}
	if path == "" {
		return
	}
	path = ensureExtension(path, ".html")
	data := p.reportSnapshot()
	p.beginJob("正在生成分析报告 " + filepath.Base(path) + "…")
	go func() {
		err := writeReportFile(path, data)
		mygo.RunOnMain(func() {
			p.finishJob(err, "已保存分析报告："+path)
		})
	}()
}

func (p *Page) reportSnapshot() reportData {
	status := p.app.Dev.Status()
	span := p.currentSpan()
	data := reportData{
		Generated:     time.Now(),
		DeviceState:   status.State.String(),
		DeviceVersion: status.Version,
		Frame:         p.frame,
		Span:          span,
		Render: thermal.RenderOptions{
			Palette:  p.paletteValue(),
			Span:     span,
			Width:    renderWidth,
			Height:   renderHeight,
			Smooth:   true,
			Isotherm: p.isothermPtr(),
		},
		Full: p.full,
	}
	if p.rectActive {
		region := regionFromPoints(p.rectStart, p.rectEnd)
		data.Region = &region
		data.RegionStats = p.rectStats
	}
	if p.lineActive {
		start, end := p.lineStart, p.lineEnd
		data.LineStart = &start
		data.LineEnd = &end
		data.Profile = append([]float32(nil), p.profile...)
	}
	return data
}

func (p *Page) chooseSave(title, defaultPath, filterName string, extensions ...string) (string, error) {
	return mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      p.app.Window(),
		Title:       title,
		DefaultPath: defaultPath,
		Filters:     []mygo.FileFilter{{Name: filterName, Extensions: extensions}},
	})
}

func (p *Page) beginJob(note string) {
	p.busy = true
	p.busyNote = note
	p.note = ""
	p.errText = ""
	p.redraw()
}

func (p *Page) finishJob(err error, note string) {
	p.busy = false
	p.busyNote = ""
	if err != nil {
		p.errText = err.Error()
		p.note = ""
		p.app.Notify(app.NoticeError, err.Error())
	} else {
		p.errText = ""
		p.note = note
		p.app.Notify(app.NoticeSuccess, note)
	}
	p.redraw()
}

func (p *Page) fail(message string) {
	p.errText = message
	p.note = ""
	p.app.Notify(app.NoticeError, message)
	p.redraw()
}

func writeFrameCSVFile(path string, frame *protocol.ThermalFrame) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("创建导出目录失败：%w", err)
	}
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("创建 CSV 文件失败：%w", err)
	}
	if err := thermal.WriteFrameCSV(f, frame); err != nil {
		_ = f.Close()
		return fmt.Errorf("写入帧 CSV 失败：%w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("保存帧 CSV 失败：%w", err)
	}
	return nil
}

func writeSeriesCSVFile(path string, samples []thermal.Sample) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("创建导出目录失败：%w", err)
	}
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("创建 CSV 文件失败：%w", err)
	}
	if err := thermal.WriteSeriesCSV(f, samples); err != nil {
		_ = f.Close()
		return fmt.Errorf("写入曲线 CSV 失败：%w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("保存曲线 CSV 失败：%w", err)
	}
	return nil
}

func ensureExtension(path, ext string) string {
	if path == "" {
		return ""
	}
	current := filepath.Ext(path)
	if strings.EqualFold(current, ext) {
		return path
	}
	if current == "" {
		return path + ext
	}
	return strings.TrimSuffix(path, current) + ext
}

func analysisExportDir() string {
	root, err := mygo.App.Path(mygo.PathDocuments)
	if err != nil || root == "" {
		if home, homeErr := os.UserHomeDir(); homeErr == nil {
			root = filepath.Join(home, "Documents")
		}
	}
	return filepath.Join(root, "C-thermal", "analysis")
}

func defaultFrameCSVPath() string {
	return filepath.Join(analysisExportDir(), "frame_"+time.Now().Format("20060102_150405")+".csv")
}

func defaultSeriesCSVPath() string {
	return filepath.Join(analysisExportDir(), "series_"+time.Now().Format("20060102_150405")+".csv")
}

func defaultReportPath() string {
	return filepath.Join(analysisExportDir(), "analysis_"+time.Now().Format("20060102_150405")+".html")
}
