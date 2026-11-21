package analysis

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"

	"c-thermal-studio/internal/protocol"
	"c-thermal-studio/internal/thermal"
)

func containRect(boxW, boxH float32, srcW, srcH int) ui.Rect {
	if boxW <= 0 || boxH <= 0 || srcW <= 0 || srcH <= 0 {
		return ui.Rect{}
	}
	scale := boxW / float32(srcW)
	if s := boxH / float32(srcH); s < scale {
		scale = s
	}
	w, h := float32(srcW)*scale, float32(srcH)*scale
	return ui.Rect{X: (boxW - w) / 2, Y: (boxH - h) / 2, W: w, H: h}
}

func pointToGrid(x, y, boxW, boxH float32) (gridPoint, bool) {
	r := containRect(boxW, boxH, protocol.ThermalCols, protocol.ThermalRows)
	if r.W <= 0 || r.H <= 0 {
		return gridPoint{}, false
	}
	if x < r.X || y < r.Y || x > r.X+r.W || y > r.Y+r.H {
		return gridPoint{}, false
	}
	col := int((x - r.X) / r.W * protocol.ThermalCols)
	row := int((y - r.Y) / r.H * protocol.ThermalRows)
	return clampGridPoint(gridPoint{X: col, Y: row}), true
}

func clampPointToGrid(x, y, boxW, boxH float32) gridPoint {
	r := containRect(boxW, boxH, protocol.ThermalCols, protocol.ThermalRows)
	if r.W <= 0 || r.H <= 0 {
		return gridPoint{}
	}
	x = clampF(x, r.X, r.X+r.W-0.001)
	y = clampF(y, r.Y, r.Y+r.H-0.001)
	col := int((x - r.X) / r.W * protocol.ThermalCols)
	row := int((y - r.Y) / r.H * protocol.ThermalRows)
	return clampGridPoint(gridPoint{X: col, Y: row})
}

func clampGridPoint(pt gridPoint) gridPoint {
	pt.X = clampInt(pt.X, 0, protocol.ThermalCols-1)
	pt.Y = clampInt(pt.Y, 0, protocol.ThermalRows-1)
	return pt
}

func regionFromPoints(a, b gridPoint) thermal.Region {
	a, b = clampGridPoint(a), clampGridPoint(b)
	r := thermal.Region{X0: a.X, Y0: a.Y, X1: b.X, Y1: b.Y}
	if r.X0 > r.X1 {
		r.X0, r.X1 = r.X1, r.X0
	}
	if r.Y0 > r.Y1 {
		r.Y0, r.Y1 = r.Y1, r.Y0
	}
	return r
}

func (p *Page) drawViewport(pr *ui.Painter, r ui.Rect) {
	pr.Fill(r, ui.Hex("#0a0a0d"), 0)
	if p.bmp == nil {
		return
	}
	pr.Image(p.bmp, r, ui.Contain)
	ir := containRect(r.W, r.H, renderWidth, renderHeight)
	ir.X += r.X
	ir.Y += r.Y
	if ir.W <= 0 || ir.H <= 0 {
		return
	}

	if p.rectActive {
		rr := rectPixels(ir, regionFromPoints(p.rectStart, p.rectEnd))
		pr.Fill(rr, ui.RGBA(251, 146, 60, 0.16), 0)
		pr.Stroke(rr, ui.Hex("#fb923c"), 0, 1.5)
		p.paintTag(pr, ir, rr.X+2, rr.Y-20,
			fmt.Sprintf("区域 MAX %s · MIN %s", formatTemp(p.rectStats.Max), formatTemp(p.rectStats.Min)),
			ui.RGBA(12, 12, 16, 0.88), ui.Hex("#fdba74"))
	}

	if p.lineActive {
		a := cellCenter(ir, p.lineStart)
		b := cellCenter(ir, p.lineEnd)
		pr.StrokePolyline([][2]float32{{a.X, a.Y}, {b.X, b.Y}}, 2, ui.Hex("#38bdf8"))
		p.marker(pr, a, ui.Hex("#38bdf8"))
		p.marker(pr, b, ui.Hex("#38bdf8"))
		p.paintTag(pr, ir, a.X+6, a.Y-20,
			"A "+formatTemp(p.tempAt(p.lineStart)),
			ui.RGBA(12, 12, 16, 0.88), ui.Hex("#7dd3fc"))
		p.paintTag(pr, ir, b.X+6, b.Y+6,
			"B "+formatTemp(p.tempAt(p.lineEnd)),
			ui.RGBA(12, 12, 16, 0.88), ui.Hex("#7dd3fc"))
	}

	if p.hasExt {
		p.marker(pr, cellCenter(ir, p.maxAt), ui.Hex("#ef4444"))
		p.marker(pr, cellCenter(ir, p.minAt), ui.Hex("#3b82f6"))
		p.marker(pr, cellCenter(ir, p.midAt), ui.Hex("#fbbf24"))
		p.paintTag(pr, ir, cellCenter(ir, p.maxAt).X+7, cellCenter(ir, p.maxAt).Y-20,
			"MAX "+formatTemp(p.full.Max), ui.RGBA(12, 12, 16, 0.88), ui.Hex("#fca5a5"))
		p.paintTag(pr, ir, cellCenter(ir, p.minAt).X+7, cellCenter(ir, p.minAt).Y+6,
			"MIN "+formatTemp(p.full.Min), ui.RGBA(12, 12, 16, 0.88), ui.Hex("#93c5fd"))
		mid := p.frame.Temps[p.midAt.Y*protocol.ThermalCols+p.midAt.X]
		p.paintTag(pr, ir, cellCenter(ir, p.midAt).X+7, cellCenter(ir, p.midAt).Y+6,
			"C "+formatTemp(mid), ui.RGBA(12, 12, 16, 0.88), ui.Hex("#fde68a"))
	}

	if p.hoverOK {
		c := cellCenter(ir, p.hover)
		pr.Fill(ui.Rect{X: ir.X, Y: c.Y - 0.5, W: ir.W, H: 1}, ui.RGBA(255, 255, 255, 0.28), 0)
		pr.Fill(ui.Rect{X: c.X - 0.5, Y: ir.Y, W: 1, H: ir.H}, ui.RGBA(255, 255, 255, 0.28), 0)
		pr.Stroke(ui.Rect{X: c.X - 4, Y: c.Y - 4, W: 8, H: 8}, ui.Hex("#ffffff"), 0, 1.5)
		if p.frame != nil {
			temp := p.frame.Temps[p.hover.Y*protocol.ThermalCols+p.hover.X]
			p.paintTag(pr, ir, c.X+8, c.Y+8,
				fmt.Sprintf("列 %d · 行 %d · %s", p.hover.X, p.hover.Y, formatTemp(temp)),
				ui.RGBA(12, 12, 16, 0.92), ui.Hex("#ffffff"))
		}
	}

	if p.pointActive && p.mode == 0 {
		c := cellCenter(ir, p.point)
		pr.Stroke(ui.Rect{X: c.X - 6, Y: c.Y - 6, W: 12, H: 12}, ui.Hex("#fb923c"), 0, 2)
		if p.frame != nil {
			temp := p.frame.Temps[p.point.Y*protocol.ThermalCols+p.point.X]
			p.paintTag(pr, ir, c.X+9, c.Y-20,
				fmt.Sprintf("P(%d,%d) %s", p.point.X, p.point.Y, formatTemp(temp)),
				ui.RGBA(12, 12, 16, 0.92), ui.Hex("#fdba74"))
		}
	}
}

func (p *Page) drawHistogram(pr *ui.Painter, r ui.Rect) {
	t := pr.Theme()
	pr.Fill(r, t.Background, 0)
	counts := thermal.Histogram(p.frame, p.currentSpan(), 32)
	if len(counts) == 0 {
		return
	}
	maxCount := 0
	for _, n := range counts {
		if n > maxCount {
			maxCount = n
		}
	}
	plot := ui.Rect{X: r.X + 10, Y: r.Y + 10, W: r.W - 20, H: r.H - 32}
	if plot.W <= 0 || plot.H <= 0 {
		return
	}
	for i := 0; i <= 3; i++ {
		y := plot.Y + plot.H*float32(i)/3
		pr.Fill(ui.Rect{X: plot.X, Y: y, W: plot.W, H: 1}, t.Border, 0)
	}
	if maxCount > 0 {
		barW := plot.W / float32(len(counts))
		palette := p.paletteValue()
		for i, n := range counts {
			if n == 0 {
				continue
			}
			h := plot.H * float32(n) / float32(maxCount)
			x := plot.X + float32(i)*barW
			c := palette.Color((float32(i) + 0.5) / float32(len(counts)))
			pr.Fill(ui.Rect{X: x + 0.5, Y: plot.Y + plot.H - h, W: barW - 1, H: h},
				ui.RGB(c.R, c.G, c.B), 1)
		}
	}
	span := p.currentSpan()
	pr.Text(plot.X, plot.Y+plot.H+7, formatTemp(span.Min), 10, t.TextMuted)
	mid := (span.Min + span.Max) / 2
	label := formatTemp(mid)
	pr.Text(plot.X+plot.W/2-float32(len([]rune(label)))*2.6, plot.Y+plot.H+7, label, 10, t.TextMuted)
	label = formatTemp(span.Max)
	pr.Text(plot.X+plot.W-float32(len([]rune(label)))*5.2, plot.Y+plot.H+7, label, 10, t.TextMuted)
}

func (p *Page) drawSeries(pr *ui.Painter, r ui.Rect) {
	t := pr.Theme()
	pr.Fill(r, t.Background, 0)
	samples := p.chartSamples()
	if len(samples) == 0 {
		return
	}
	end := samples[len(samples)-1].At
	if end.IsZero() {
		return
	}
	start := end.Add(-seriesWindow)
	lo, hi := float32(math.Inf(1)), float32(math.Inf(-1))
	for _, s := range samples {
		for _, v := range []float32{s.Max, s.Min, s.Center} {
			if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
				continue
			}
			if v < lo {
				lo = v
			}
			if v > hi {
				hi = v
			}
		}
	}
	if math.IsInf(float64(lo), 1) || math.IsInf(float64(hi), -1) {
		return
	}
	if hi-lo < 1 {
		mid := (hi + lo) / 2
		lo, hi = mid-0.5, mid+0.5
	}
	pad := (hi - lo) * 0.12
	lo -= pad
	hi += pad
	plot := ui.Rect{X: r.X + 46, Y: r.Y + 8, W: r.W - 56, H: r.H - 30}
	if plot.W <= 0 || plot.H <= 0 {
		return
	}
	for i := 0; i <= 3; i++ {
		y := plot.Y + plot.H*float32(i)/3
		pr.Fill(ui.Rect{X: plot.X, Y: y, W: plot.W, H: 1}, t.Border, 0)
		v := hi - (hi-lo)*float32(i)/3
		pr.Text(r.X+2, y-6, fmt.Sprintf("%.1f", v), 10, t.TextMuted)
	}
	span := hi - lo
	point := func(s thermal.Sample, v float32) [2]float32 {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return [2]float32{float32(math.NaN()), float32(math.NaN())}
		}
		x := plot.X + plot.W*float32(s.At.Sub(start))/float32(seriesWindow)
		y := plot.Y + plot.H*(hi-v)/span
		return [2]float32{x, y}
	}
	series := func(color ui.Color, pick func(thermal.Sample) float32) {
		pts := make([][2]float32, 0, len(samples))
		for _, s := range samples {
			pts = append(pts, point(s, pick(s)))
		}
		pr.StrokePolyline(pts, 1.6, color)
	}
	series(ui.Hex("#f97316"), func(s thermal.Sample) float32 { return s.Max })
	series(ui.Hex("#60a5fa"), func(s thermal.Sample) float32 { return s.Min })
	series(ui.Hex("#22c55e"), func(s thermal.Sample) float32 { return s.Center })
	pr.Text(plot.X, plot.Y+plot.H+7, "−60 s", 10, t.TextMuted)
	pr.Text(plot.X+plot.W-30, plot.Y+plot.H+7, "现在", 10, t.TextMuted)
}

func (p *Page) chartSamples() []thermal.Sample {
	all := p.series.Samples()
	if len(all) == 0 {
		return nil
	}
	end := all[len(all)-1].At
	if end.IsZero() {
		return nil
	}
	start := end.Add(-seriesWindow)
	out := make([]thermal.Sample, 0, len(all))
	for _, s := range all {
		if s.At.IsZero() || s.At.Before(start) || s.At.After(end) {
			continue
		}
		out = append(out, s)
	}
	return out
}

func (p *Page) drawColorbar(pr *ui.Painter, r ui.Rect) {
	palette := p.paletteValue()
	const steps = 64
	for i := 0; i < steps; i++ {
		c := palette.Color((float32(i) + 0.5) / steps)
		x := r.X + r.W*float32(i)/steps
		w := r.W/float32(steps) + 1
		pr.Fill(ui.Rect{X: x, Y: r.Y, W: w, H: r.H}, ui.RGB(c.R, c.G, c.B), 0)
	}
}

func (p *Page) drawProfile(pr *ui.Painter, r ui.Rect) {
	t := pr.Theme()
	pr.Fill(r, t.Background, 0)
	if len(p.profile) < 2 {
		return
	}
	stats, ok := profileStats(p.profile)
	if !ok {
		return
	}
	lo, hi := stats.Min, stats.Max
	if hi-lo < 0.5 {
		mid := (hi + lo) / 2
		lo, hi = mid-0.25, mid+0.25
	}
	plot := ui.Rect{X: r.X + 8, Y: r.Y + 8, W: r.W - 16, H: r.H - 24}
	if plot.W <= 0 || plot.H <= 0 {
		return
	}
	for i := 0; i <= 2; i++ {
		y := plot.Y + plot.H*float32(i)/2
		pr.Fill(ui.Rect{X: plot.X, Y: y, W: plot.W, H: 1}, t.Border, 0)
	}
	span := hi - lo
	pts := make([][2]float32, 0, len(p.profile))
	for i, v := range p.profile {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			pts = append(pts, [2]float32{float32(math.NaN()), float32(math.NaN())})
			continue
		}
		x := plot.X + plot.W*float32(i)/float32(len(p.profile)-1)
		y := plot.Y + plot.H*(hi-v)/span
		pts = append(pts, [2]float32{x, y})
	}
	pr.StrokePolyline(pts, 1.6, ui.Hex("#38bdf8"))
	pr.Text(r.X+2, r.Y+2, formatTemp(hi), 9, t.TextMuted)
	pr.Text(r.X+2, r.Y+r.H-13, formatTemp(lo), 9, t.TextMuted)
}

func (p *Page) tempAt(pt gridPoint) float32 {
	if p.frame == nil {
		return float32(math.NaN())
	}
	pt = clampGridPoint(pt)
	return p.frame.Temps[pt.Y*protocol.ThermalCols+pt.X]
}

func (p *Page) paintTag(pr *ui.Painter, bounds ui.Rect, x, y float32, text string, bg, fg ui.Color) {
	const size = float32(11)
	w := float32(len([]rune(text)))*size*0.75 + 10
	h := float32(19)
	x = clampF(x, bounds.X+2, bounds.X+bounds.W-w-2)
	y = clampF(y, bounds.Y+2, bounds.Y+bounds.H-h-2)
	pr.Fill(ui.Rect{X: x, Y: y, W: w, H: h}, bg, 4)
	pr.Text(x+5, y+3, text, size, fg)
}

func (p *Page) marker(pr *ui.Painter, at ui.Point, c ui.Color) {
	pr.Fill(ui.Rect{X: at.X - 4, Y: at.Y - 4, W: 8, H: 8}, c, 4)
	pr.Stroke(ui.Rect{X: at.X - 5, Y: at.Y - 5, W: 10, H: 10}, ui.RGBA(0, 0, 0, 0.6), 0, 1)
}

func cellCenter(ir ui.Rect, pt gridPoint) ui.Point {
	cw := ir.W / float32(protocol.ThermalCols)
	ch := ir.H / float32(protocol.ThermalRows)
	return ui.Point{
		X: ir.X + (float32(pt.X)+0.5)*cw,
		Y: ir.Y + (float32(pt.Y)+0.5)*ch,
	}
}

func rectPixels(ir ui.Rect, r thermal.Region) ui.Rect {
	cw := ir.W / float32(protocol.ThermalCols)
	ch := ir.H / float32(protocol.ThermalRows)
	return ui.Rect{
		X: ir.X + float32(r.X0)*cw,
		Y: ir.Y + float32(r.Y0)*ch,
		W: float32(r.X1-r.X0+1) * cw,
		H: float32(r.Y1-r.Y0+1) * ch,
	}
}

func clampF(v, lo, hi float32) float32 {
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
