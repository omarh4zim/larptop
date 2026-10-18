package app

import (
	"fmt"
	"math"
	"time"

	tea "charm.land/bubbletea/v2"

	"larptop/internal/sys"
	"larptop/internal/ui"
)

type histState struct {
	cursor int // slot under the cursor, -1 = none
	slots  int
}

func (hs *histState) move(m *Model, d int) {
	if hs.slots == 0 {
		return
	}
	if hs.cursor < 0 {
		hs.cursor = hs.slots - 1
	}
	hs.cursor = clampInt(hs.cursor+d, 0, hs.slots-1)
}

// histSlots maps each slot of a 24h timeline onto the sysstat sample that
// covers it, or nil where the box was off.
func (m *Model) histSlots(n int) ([]*sys.HistPoint, time.Time, time.Duration) {
	end := m.now
	start := end.Add(-24 * time.Hour)
	step := 24 * time.Hour / time.Duration(n)
	out := make([]*sys.HistPoint, n)
	pts := m.hist.Points
	j := 0
	for i := 0; i < n; i++ {
		t := start.Add(time.Duration(i)*step + step/2)
		for j < len(pts) && pts[j].T.Before(t) {
			j++
		}
		if j < len(pts) {
			p := &pts[j]
			iv := p.Interval
			if iv <= 0 || iv > 20*time.Minute {
				iv = 10 * time.Minute
			}
			if !t.Before(p.T.Add(-iv - time.Minute)) {
				out[i] = p
			}
		}
	}
	return out, start, step
}

func (m *Model) draw24h(c *ui.Canvas, r ui.Rect) {
	th := m.th
	in := m.panel(c, r, "LAST 24 HOURS", "sysstat · 10-min averages · ←/→ move", th.Dim, lvOK)
	if in.Empty() {
		return
	}
	if !m.haveHist {
		c.Text(in.X, in.Y, "loading history…", th.Dim)
		return
	}
	if len(m.hist.Points) == 0 {
		c.TextMax(in.X, in.Y, in.W, "no history: "+m.hist.Err, th.Dim, 0)
		return
	}
	labelW := 9
	gw := in.W - labelW - 1
	per := 1
	if m.g.Braille {
		per = 2
	}
	n := gw * per
	slots, start, step := m.histSlots(n)
	m.h24.slots = gw
	cur := m.h24.cursor
	if cur >= gw {
		cur = gw - 1
	}
	// Summary + readout line.
	y := in.Y
	readAt := -1
	if cur >= 0 {
		readAt = cur*per + per - 1
	} else {
		for i := len(slots) - 1; i >= 0; i-- {
			if slots[i] != nil {
				readAt = i
				break
			}
		}
	}
	if readAt >= 0 {
		t := start.Add(time.Duration(readAt)*step + step/2)
		if p := slots[readAt]; p != nil {
			m.segs(c, in.X, y, in.Right(), seg{fmtWhen(t, m.now, m.loc), th.Title, ui.Bold}, seg{"  cpu ", th.Dim, 0}, seg{fmtPct(p.CPU), m.pctColor(p.CPU), 0},
				seg{"  iowait ", th.Dim, 0}, seg{fmtPct(p.IOWait), th.Text, 0}, seg{"  ram ", th.Dim, 0}, seg{fmtPct(p.MemPct), m.pctColor(p.MemPct), 0},
				seg{"  load ", th.Dim, 0}, seg{fmt.Sprintf("%.2f", p.Load1), th.Text, 0},
				seg{fmt.Sprintf("  net %c%s %c%s", m.g.Down, fmtRate(p.RxKBs*1024), m.g.Up, fmtRate(p.TxKBs*1024)), th.Accent, 0},
				seg{fmt.Sprintf("  disk r %s w %s", fmtRate(p.ReadKBs*1024), fmtRate(p.WriteKBs*1024)), th.Accent2, 0})
		} else {
			m.segs(c, in.X, y, in.Right(), seg{fmtWhen(t, m.now, m.loc), th.Title, ui.Bold}, seg{"  the server was off", th.Warn, 0})
		}
	}
	y++
	// Charts.
	type chart struct {
		name   string
		legend string
		h      int
		mirror bool
		val    func(p *sys.HistPoint) (float64, float64)
		max    float64
		stops  []ui.Color
		stops2 []ui.Color
		unit   func(float64) string
	}
	var peakNet, peakDisk, peakCPU float64
	for _, p := range m.hist.Points {
		peakNet = math.Max(peakNet, math.Max(p.RxKBs, p.TxKBs))
		peakDisk = math.Max(peakDisk, math.Max(p.ReadKBs, p.WriteKBs))
		peakCPU = math.Max(peakCPU, p.CPU)
	}
	// CPU scales to its busiest moment (at least 10%) so quiet days still
	// show a shape; the label says what the top means.
	cpuMax := math.Min(100, math.Max(10, math.Ceil(peakCPU*1.25/10)*10))
	up, dn := "▲", "▼"
	if m.opts.ASCII {
		up, dn = "^", "v"
	}
	charts := []chart{
		{"cpu", "", 0, false, func(p *sys.HistPoint) (float64, float64) { return p.CPU, 0 }, cpuMax, th.Graph, nil, func(v float64) string { return fmtPct(v) }},
		{"ram", "", 0, false, func(p *sys.HistPoint) (float64, float64) { return p.MemPct, 0 }, 100, th.Mem, nil, func(v float64) string { return fmtPct(v) }},
		{"load", "", 0, false, func(p *sys.HistPoint) (float64, float64) { return p.Load1, 0 }, math.Max(1, m.maxLoad()), th.Bar, nil, func(v float64) string { return fmt.Sprintf("%.1f", v) }},
		{"network", up + "in " + dn + "out", 0, true, func(p *sys.HistPoint) (float64, float64) { return p.RxKBs, p.TxKBs }, math.Max(peakNet, 1), th.Down, th.Up, func(v float64) string { return fmtBytes(v*1024) + "/s" }},
		{"disk", up + "rd " + dn + "wr", 0, true, func(p *sys.HistPoint) (float64, float64) { return p.ReadKBs, p.WriteKBs }, math.Max(peakDisk, 1), th.Graph, th.Mem, func(v float64) string { return fmtBytes(v*1024) + "/s" }},
	}
	avail := in.Bottom() - y - 3 // axis, hour labels, summary
	each := avail / len(charts)
	if each < 2 {
		charts = charts[:2]
		each = avail / 2
	}
	extra := avail - each*len(charts)
	for i := range charts {
		charts[i].h = each
		if i < extra {
			charts[i].h++
		}
	}
	for _, ch := range charts {
		gr := ui.Rect{in.X + labelW + 1, y, gw, ch.h}
		c.TextA(in.X, y, ch.name, th.Text, ui.Bold)
		if ch.h >= 2 {
			c.Text(in.X, y+1, ch.unit(ch.max), th.Faint)
		}
		if ch.mirror && ch.h >= 2 {
			top := ch.h / 2
			up := make([]float64, n)
			down := make([]float64, n)
			for i, p := range slots {
				if p == nil {
					up[i], down[i] = -1, -1
					continue
				}
				a, b := ch.val(p)
				up[i], down[i] = a/ch.max, b/ch.max
			}
			ui.Graph(c, ui.Rect{gr.X, gr.Y, gr.W, top}, up, m.g, func(v float64) ui.Color { return ui.Grad(ch.stops, v) })
			m.graphDown(c, ui.Rect{gr.X, gr.Y + top, gr.W, ch.h - top}, down, ch.stops2)
			if ch.h >= 3 {
				c.Text(in.X, y+ch.h-1, ch.legend, th.Faint)
			}
		} else {
			vals := make([]float64, n)
			for i, p := range slots {
				if p == nil {
					vals[i] = -1
					continue
				}
				a, _ := ch.val(p)
				vals[i] = a / ch.max
			}
			ui.Graph(c, gr, vals, m.g, func(v float64) ui.Color { return ui.Grad(ch.stops, v) })
		}
		// Mark the off periods, and name the longest one on the first chart.
		for cx := 0; cx < gw; cx++ {
			if slots[minI(cx*per, n-1)] == nil && slots[minI(cx*per+per-1, n-1)] == nil {
				for yy := gr.Y; yy < gr.Bottom(); yy++ {
					if (cx+yy)%3 == 0 {
						c.Put(gr.X+cx, yy, m.g.Mid, th.Faint)
					}
				}
			}
		}
		if ch.name == "cpu" {
			m.labelOff(c, gr, slots, per)
		}
		y += ch.h
	}
	// Time axis in local time, a tick every 3 hours.
	axisY := y
	for cx := 0; cx < gw; cx++ {
		c.Put(in.X+labelW+1+cx, axisY, m.g.H, th.Faint)
	}
	first := start.In(m.loc).Truncate(time.Hour).Add(time.Hour)
	for t := first; t.Before(m.now); t = t.Add(time.Hour) {
		if t.Hour()%3 != 0 {
			continue
		}
		cx := int(t.Sub(start) / (step * time.Duration(per)))
		if cx < 0 || cx >= gw-4 {
			continue
		}
		c.Put(in.X+labelW+1+cx, axisY, '┴', th.Dim)
		c.Text(in.X+labelW+1+cx-2, axisY+1, t.Format("15:04"), th.Dim)
	}
	c.Text(in.X, axisY+1, m.locName, th.Faint)
	// Cursor line.
	if cur >= 0 {
		x := in.X + labelW + 1 + cur
		for yy := in.Y + 1; yy < axisY; yy++ {
			if cell := c.At(x, yy); cell != nil {
				if cell.Ch == ' ' {
					cell.Ch = '│'
					if !m.g.Unicode {
						cell.Ch = m.g.V
					}
				}
				cell.FG = th.Accent
				cell.BG = th.Select
			}
		}
	}
	m.addHit(c, ui.Rect{in.X + labelW + 1, in.Y + 1, gw, axisY - in.Y - 1}, func(x, _ int) tea.Cmd {
		m.h24.cursor = x - (in.X + labelW + 1)
		return nil
	})
	m.histSummary(c, in, slots, step)
}

// labelOff writes "off" (and why, if the boot history knows) over the
// longest stretch where the server was down.
func (m *Model) labelOff(c *ui.Canvas, gr ui.Rect, slots []*sys.HistPoint, per int) {
	bestStart, bestLen, run := -1, 0, 0
	for cx := 0; cx <= gr.W; cx++ {
		off := cx < gr.W && slots[minI(cx*per, len(slots)-1)] == nil
		if off {
			run++
			continue
		}
		if run > bestLen {
			bestStart, bestLen = cx-run, run
		}
		run = 0
	}
	if bestLen < 8 {
		return
	}
	label := "server off"
	if m.haveGuard && len(m.guard.Boots) > 1 && m.guard.Boots[1].End != "" {
		label += ": " + m.guard.Boots[1].End
	}
	if ui.Width(label) > bestLen-2 {
		label = "off"
	}
	x := gr.X + bestStart + (bestLen-ui.Width(label))/2
	c.TextA(x, gr.Y+gr.H/2, label, m.th.Warn, 0)
}

// graphDown draws an area chart hanging from the top edge (for the
// "out" half of mirrored charts).
func (m *Model) graphDown(c *ui.Canvas, r ui.Rect, vals []float64, stops []ui.Color) {
	tmp := ui.NewCanvas(r.W, r.H)
	ui.Graph(tmp, ui.Rect{0, 0, r.W, r.H}, vals, m.g, func(v float64) ui.Color { return ui.Grad(stops, v) })
	for y := 0; y < r.H; y++ {
		for x := 0; x < r.W; x++ {
			src := tmp.At(x, r.H-1-y)
			if src.Ch == 0 || src.Ch == ' ' {
				continue
			}
			c.Put(r.X+x, r.Y+y, flipV(src.Ch), src.FG)
		}
	}
}

// flipV mirrors a braille or block glyph top to bottom.
func flipV(ch rune) rune {
	if ch >= 0x2800 && ch <= 0x28FF {
		b := ch - 0x2800
		// Left column dots 1,2,3,7 and right 4,5,6,8, top to bottom.
		left := []rune{0x01, 0x02, 0x04, 0x40}
		right := []rune{0x08, 0x10, 0x20, 0x80}
		var out rune
		for i := 0; i < 4; i++ {
			if b&left[i] != 0 {
				out |= left[3-i]
			}
			if b&right[i] != 0 {
				out |= right[3-i]
			}
		}
		return 0x2800 + out
	}
	return ch
}

func (m *Model) maxLoad() float64 {
	var v float64
	for _, p := range m.hist.Points {
		v = math.Max(v, p.Load1)
	}
	return v
}

func (m *Model) histSummary(c *ui.Canvas, in ui.Rect, slots []*sys.HistPoint, step time.Duration) {
	th := m.th
	var peakCPU, peakMem float64
	var peakCPUAt time.Time
	var rx, tx float64
	for _, p := range m.hist.Points {
		if p.CPU > peakCPU {
			peakCPU, peakCPUAt = p.CPU, p.T
		}
		peakMem = math.Max(peakMem, p.MemPct)
		rx += p.RxKBs * 1024 * p.Interval.Seconds()
		tx += p.TxKBs * 1024 * p.Interval.Seconds()
	}
	off := 0
	for _, s := range slots {
		if s == nil {
			off++
		}
	}
	down := time.Duration(off) * step
	y := in.Bottom() - 1
	parts := []seg{{"peak cpu ", th.Dim, 0}, {fmtPct(peakCPU), m.pctColor(peakCPU), ui.Bold}, {" at " + fmtWhen(peakCPUAt, m.now, m.loc), th.Dim, 0},
		{" · peak ram ", th.Dim, 0}, {fmtPct(peakMem), m.pctColor(peakMem), ui.Bold},
		{fmt.Sprintf(" · moved %c%s %c%s", m.g.Down, fmtBytes(rx), m.g.Up, fmtBytes(tx)), th.Accent, 0}}
	if down > 20*time.Minute {
		parts = append(parts, seg{" · off for " + fmtDur(down), th.Warn, ui.Bold})
	} else {
		parts = append(parts, seg{" · up the whole time " + string(m.g.Check), th.Good, 0})
	}
	m.segs(c, in.X, y, in.Right(), parts...)
}
