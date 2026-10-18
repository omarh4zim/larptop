package app

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"larptop/internal/sys"
	"larptop/internal/ui"
)

// panel draws a themed box and returns the padded inside.
func (m *Model) panel(c *ui.Canvas, r ui.Rect, title, right string, rightCol ui.Color, alert level) ui.Rect {
	border := m.th.Border
	heavy := false
	switch alert {
	case lvCrit:
		border = ui.Lerp(m.th.Border, m.th.Crit, 0.4+0.6*m.pulse(0.9))
		heavy = true
	case lvWarn:
		border = ui.Lerp(m.th.Border, m.th.Warn, 0.35+0.35*m.pulse(1.6))
	}
	if !rightCol.Set() {
		rightCol = m.th.Dim
	}
	in := ui.Box(c, r, m.g, ui.BoxStyle{Title: title, Right: right, Border: border, TitleFG: m.th.Title, RightFG: rightCol, Heavy: heavy})
	return ui.Rect{in.X + 1, in.Y, in.W - 2, in.H}
}

// pulse is a 0..1 wave, flat at 1 when animations are off.
func (m *Model) pulse(period float64) float64 {
	if !m.ambient() {
		return 1
	}
	return ui.Pulse(m.t, period)
}

func (m *Model) gradFn(stops []ui.Color) func(float64) ui.Color {
	return func(t float64) ui.Color { return ui.Grad(stops, t) }
}

// usageBar draws a 0-100 bar that changes color as it fills, with a bright
// tip and a shimmer when it's pegged.
func (m *Model) usageBar(c *ui.Canvas, x, y, w int, pct float64, stops []ui.Color) {
	frac := clampF(pct/100, 0, 1)
	hot := pct >= 90 && m.ambient()
	tip := int(frac * float64(w))
	ui.HBar(c, x, y, w, frac, m.g, func(t float64) ui.Color {
		col := ui.Grad(stops, t)
		cell := int(t * float64(w))
		if cell == tip || cell == tip-1 {
			col = col.Scale(1.2)
		}
		if hot && ui.Hash(cell, y, int(m.t*12)) < 0.3 {
			col = col.Scale(1.35)
		}
		return col
	}, m.th.Track, m.th.Faint)
}

func (m *Model) pctColor(p float64) ui.Color {
	switch {
	case p >= 90:
		return m.th.Crit
	case p >= 75:
		return m.th.Warn
	}
	return m.th.Text
}

func (m *Model) heatColor(temp float64) ui.Color {
	return ui.Grad(m.th.Heat, clampF((temp-35)/60, 0, 1))
}

func (m *Model) okMark(ok bool) (string, ui.Color) {
	if ok {
		return string(m.g.Check), m.th.Good
	}
	return string(m.g.Warn), m.th.Warn
}

// seg writes colored pieces left to right and returns the x after them.
type seg struct {
	s string
	c ui.Color
	a ui.Attr
}

func (m *Model) segs(c *ui.Canvas, x, y, maxX int, parts ...seg) int {
	for _, p := range parts {
		if x >= maxX {
			break
		}
		x = c.TextMax(x, y, maxX-x, p.s, p.c, p.a)
	}
	return x
}

func (m *Model) drawHome(c *ui.Canvas, r ui.Rect) {
	if !m.haveSnap {
		c.TextCenter(r, r.Y+r.H/2, "reading the system…", m.th.Dim, 0)
		return
	}
	switch {
	case r.W < 80:
		m.homeNarrow(c, r)
	case r.W >= 150:
		m.homeWide(c, r)
	default:
		m.homeMedium(c, r)
	}
}

func (m *Model) homeMedium(c *ui.Canvas, r ui.Rect) {
	guardH := 5
	if r.H < 24 {
		guardH = 4
	}
	if r.H < 19 {
		guardH = 0
	}
	rest := r.H - guardH
	topH := rest * 52 / 100
	if topH < 8 {
		topH = minI(8, rest)
	}
	midH := rest - topH
	if midH < 7 && rest >= 15 {
		midH = 7
		topH = rest - midH
	}
	cols := ui.Columns(ui.Rect{r.X, r.Y, r.W, topH}, 1, 1)
	m.panelCPU(c, cols[0])
	m.panelMem(c, cols[1])
	if midH >= 3 {
		mid := ui.Columns(ui.Rect{r.X, r.Y + topH, r.W, midH}, 1, 1)
		ph := maxI(3, midH/2)
		if midH-ph < 3 {
			m.panelPower(c, mid[0])
		} else {
			m.panelPower(c, ui.Rect{mid[0].X, mid[0].Y, mid[0].W, ph})
			m.panelHeat(c, ui.Rect{mid[0].X, mid[0].Y + ph, mid[0].W, midH - ph})
		}
		m.panelNet(c, mid[1], true)
	}
	if guardH > 0 {
		m.panelGuard(c, ui.Rect{r.X, r.Bottom() - guardH, r.W, guardH})
	}
}

func (m *Model) homeWide(c *ui.Canvas, r ui.Rect) {
	guardH := 5
	rest := r.H - guardH
	topH := rest * 55 / 100
	midH := rest - topH
	top := ui.Columns(ui.Rect{r.X, r.Y, r.W, topH}, 1.1, 1, 1)
	m.panelCPU(c, top[0])
	m.panelMem(c, top[1])
	m.panelNet(c, top[2], false)
	mid := ui.Columns(ui.Rect{r.X, r.Y + topH, r.W, midH}, 1.1, 1, 1)
	ph := maxI(4, midH/2)
	m.panelPower(c, ui.Rect{mid[0].X, mid[0].Y, mid[0].W, ph})
	m.panelHeat(c, ui.Rect{mid[0].X, mid[0].Y + ph, mid[0].W, midH - ph})
	m.panelTop(c, mid[1])
	m.panelTailscale(c, mid[2])
	m.panelGuard(c, ui.Rect{r.X, r.Bottom() - guardH, r.W, guardH})
}

func (m *Model) homeNarrow(c *ui.Canvas, r ui.Rect) {
	cores := len(m.snap.CPU.Cores)
	panels := []struct {
		h    int
		draw func(ui.Rect)
	}{
		{minI(cores/2+4, 9), func(rr ui.Rect) { m.panelCPU(c, rr) }},
		{5, func(rr ui.Rect) { m.panelMem(c, rr) }},
		{4, func(rr ui.Rect) { m.panelPower(c, rr) }},
		{7, func(rr ui.Rect) { m.panelNet(c, rr, true) }},
		{5, func(rr ui.Rect) { m.panelGuard(c, rr) }},
	}
	y := r.Y
	for i, p := range panels {
		h := p.h
		if i == len(panels)-1 || y+h > r.Bottom() {
			h = r.Bottom() - y
		}
		if h < 3 {
			break
		}
		p.draw(ui.Rect{r.X, y, r.W, h})
		y += h
	}
}

func (m *Model) panelCPU(c *ui.Canvas, r ui.Rect) {
	s := m.snap
	total := m.val("cpu")
	title := "CPU"
	if s.CPU.Model != "" {
		title += " · " + s.CPU.Model
	}
	alert := lvOK
	if s.CPU.Total >= 95 {
		alert = lvWarn
	}
	in := m.panel(c, r, title, fmt.Sprintf("%d%%", round(total)), m.pctColor(total), alert)
	if in.Empty() {
		return
	}
	n := len(s.CPU.Cores)
	colsN := 1
	if in.W >= 34 && n > 1 {
		colsN = 2
	}
	if in.W >= 70 && n >= 8 {
		colsN = 4
	}
	rowsN := (n + colsN - 1) / colsN
	if rowsN > in.H-1 && colsN < 4 && in.W >= 34 {
		colsN = 4
		rowsN = (n + colsN - 1) / colsN
	}
	if rowsN > in.H-1 {
		rowsN = maxI(0, in.H-1)
	}
	gap := 2
	colW := (in.W - gap*(colsN-1)) / colsN
	labelW := len(fmt.Sprint(n - 1))
	for i := 0; i < n && i/colsN < rowsN; i++ {
		row, col := i/colsN, i%colsN
		if colsN == 2 {
			// Fill the left column first, like htop.
			row, col = i%rowsN, i/rowsN
		}
		x := in.X + col*(colW+gap)
		y := in.Y + row
		v := m.val(fmt.Sprintf("core%d", i))
		c.Text(x, y, fmt.Sprintf("%*d", labelW, i), m.th.Dim)
		bw := colW - labelW - 6
		m.usageBar(c, x+labelW+1, y, bw, v, m.th.Bar)
		c.TextA(x+labelW+2+bw, y, fmt.Sprintf("%3d%%", round(v)), m.pctColor(v), 0)
	}
	gy := in.Y + rowsN
	gh := in.Bottom() - 1 - gy
	if gh >= 1 {
		m.timeGraph(c, ui.Rect{in.X, gy, in.W - 4, gh}, m.s.cpu, 100, m.th.Graph)
		m.graphAxis(c, in.Right()-3, gy, gh, "100", "0")
	}
	if in.H > rowsN {
		y := in.Bottom() - 1
		l := s.CPU.Load
		x := m.segs(c, in.X, y, in.Right(), seg{"load ", m.th.Dim, 0}, seg{fmt.Sprintf("%.2f %.2f %.2f", l[0], l[1], l[2]), m.loadColor(l[0]), 0})
		if s.Temps.CPU > 0 {
			t := fmt.Sprintf("%.0f%s", s.Temps.CPU, string(m.g.Deg))
			c.TextRight(in.Right(), y, t, m.heatColor(s.Temps.CPU), ui.Bold)
			c.TextRight(in.Right()-ui.Width(t)-1, y, "pkg", m.th.Dim, 0)
		}
		if in.W > 46 {
			c.Text(x+2, y, fmt.Sprintf("%d tasks · %d running", m.snap.ProcSum.Total-m.snap.ProcSum.Kernel, maxI(1, s.CPU.Running)), m.th.Faint)
		}
	}
}

func (m *Model) loadColor(l float64) ui.Color {
	n := float64(maxI(1, len(m.snap.CPU.Cores)))
	switch {
	case l >= n:
		return m.th.Crit
	case l >= n*0.7:
		return m.th.Warn
	}
	return m.th.Text
}

// timeGraph draws the last samples of a series as an area chart, newest
// on the right, scaled to max.
func (m *Model) timeGraph(c *ui.Canvas, r ui.Rect, s *Series, max float64, stops []ui.Color) {
	if r.Empty() {
		return
	}
	per := 1
	if m.g.Braille {
		per = 2
	}
	vals := s.Scaled(r.W*per, max)
	ui.Graph(c, r, vals, m.g, func(y float64) ui.Color { return ui.Grad(stops, y) })
}

func (m *Model) graphAxis(c *ui.Canvas, x, y, h int, top, bottom string) {
	if h >= 2 {
		c.Text(x, y, top, m.th.Faint)
		c.Text(x, y+h-1, bottom, m.th.Faint)
	} else if h == 1 {
		c.Text(x, y, top, m.th.Faint)
	}
}

func (m *Model) panelMem(c *ui.Canvas, r ui.Rect) {
	s := m.snap.Mem
	in := m.panel(c, r, "MEMORY", fmt.Sprintf("%s / %s", fmtU(s.Used), fmtU(s.Total)), m.pctColor(s.UsedPct), m.memAlert())
	if in.Empty() {
		return
	}
	bw := in.W - 10
	y := in.Y
	mv := m.val("mem")
	c.Text(in.X, y, "ram", m.th.Dim)
	m.usageBar(c, in.X+5, y, bw, mv, m.th.Mem)
	c.TextA(in.Right()-4, y, fmt.Sprintf("%3d%%", round(mv)), m.pctColor(mv), 0)
	y++
	if y < in.Bottom() && s.SwapTotal > 0 {
		sv := m.val("swap")
		c.Text(in.X, y, "swap", m.th.Dim)
		m.usageBar(c, in.X+5, y, bw, sv, m.th.Mem)
		c.TextA(in.Right()-4, y, fmt.Sprintf("%3d%%", round(sv)), m.pctColor(sv), 0)
		y++
	}
	// Lines below the graph: breakdown, top users, oom.
	var lines [][]seg
	lines = append(lines, []seg{{"cache ", m.th.Dim, 0}, {fmtU(s.Cached), m.th.Text, 0}, {"  avail ", m.th.Dim, 0}, {fmtU(s.Avail), m.th.Good, 0}, {"  dirty ", m.th.Dim, 0}, {fmtU(s.Dirty), m.th.Text, 0}})
	top := m.topGroups(4)
	if len(top) > 0 {
		l := []seg{{"hungry: ", m.th.Dim, 0}}
		for i, g := range top {
			if i > 0 {
				l = append(l, seg{" · ", m.th.Faint, 0})
			}
			name := g.Name
			if len(g.PIDs) > 1 {
				name += fmt.Sprintf(" ×%d", len(g.PIDs))
			}
			l = append(l, seg{name + " ", m.th.Accent2, 0}, seg{fmtU(g.RSS), m.th.Text, 0})
		}
		lines = append(lines, l)
	}
	oom := len(m.eventsSince(sys.EvOOM, 24*time.Hour))
	mark, col := m.okMark(oom == 0)
	lines = append(lines, []seg{{"oom kills 24h: ", m.th.Dim, 0}, {fmt.Sprint(oom), m.th.Text, 0}, {" " + mark, col, 0}})
	avail := in.Bottom() - y
	textRows := minI(len(lines), maxI(0, avail-2))
	if avail <= 2 {
		textRows = minI(len(lines), avail)
	}
	gh := avail - textRows
	if gh > 0 {
		m.timeGraph(c, ui.Rect{in.X, y, in.W - 4, gh}, m.s.mem, 100, m.th.Mem)
		m.graphAxis(c, in.Right()-3, y, gh, "100", "0")
		y += gh
	}
	order := []int{1, 0, 2}
	if textRows < len(lines) {
		order = order[:textRows]
	}
	sort.Ints(order)
	for _, i := range order {
		if i < len(lines) && y < in.Bottom() {
			m.segs(c, in.X, y, in.Right(), lines[i]...)
			y++
		}
	}
}

func (m *Model) memAlert() level {
	switch {
	case m.snap.Mem.UsedPct >= 95:
		return lvCrit
	case m.snap.Mem.UsedPct >= 88:
		return lvWarn
	}
	return lvOK
}

// topGroups returns the biggest apps by memory, skipping kernel threads.
func (m *Model) topGroups(n int) []sys.ProcGroup {
	var out []sys.ProcGroup
	for _, g := range m.groups {
		if g.Kernel {
			continue
		}
		out = append(out, g)
		if len(out) == n {
			break
		}
	}
	return out
}

func (m *Model) panelPower(c *ui.Canvas, r ui.Rect) {
	p := m.snap.Power
	right, rc, alert := "", m.th.Dim, lvOK
	switch {
	case p.HasAC && p.ACOnline:
		right, rc = "AC "+string(m.g.Dot)+" plugged", m.th.Good
	case p.HasAC:
		right, rc, alert = "ON BATTERY", ui.Lerp(m.th.Crit, ui.RGB(255, 255, 255), 0.3*m.pulse(0.6)), lvCrit
	}
	in := m.panel(c, r, "POWER", right, rc, alert)
	if in.Empty() {
		return
	}
	if !p.HasBattery {
		c.Text(in.X, in.Y, "no battery", m.th.Dim)
		return
	}
	y := in.Y
	state := "full"
	stateCol := m.th.Good
	switch p.Status {
	case "Charging":
		state, stateCol = "charging", m.th.Accent
		if p.TimeLeft > 0 {
			state += " " + fmtDur(p.TimeLeft)
		}
	case "Discharging":
		state, stateCol = "draining", m.th.Crit
		if p.TimeLeft > 0 {
			state = "~" + fmtDur(p.TimeLeft) + " left"
		}
	case "Not charging":
		state = "held"
		if p.Pct >= 95 {
			state = "full"
		}
	}
	bv := m.val("bat")
	c.Text(in.X, y, "bat", m.th.Dim)
	tail := fmt.Sprintf(" %3d%% ", round(bv))
	bw := in.W - 4 - ui.Width(tail) - ui.Width(state)
	stops := []ui.Color{m.th.Crit, m.th.Warn, m.th.Good}
	batCol := ui.Grad(stops, bv/100)
	sweep := -1.0
	if p.Status == "Charging" && m.ambient() {
		sweep = math.Mod(m.t*0.6, 1.4) - 0.2
	}
	ui.HBar(c, in.X+4, y, bw, bv/100, m.g, func(t float64) ui.Color {
		col := batCol
		if sweep > -1 && math.Abs(t-sweep) < 0.08 {
			col = col.Scale(1.5)
		}
		if p.Discharging() && m.ambient() {
			col = ui.Lerp(col, m.th.Crit, 0.5*m.pulse(0.8))
		}
		return col
	}, m.th.Track, m.th.Faint)
	x := c.TextA(in.X+4+bw, y, tail, batCol, ui.Bold)
	c.Text(x, y, state, stateCol)
	y++
	if y >= in.Bottom() {
		return
	}
	hcol := m.th.Text
	if p.HealthPct < 70 {
		hcol = m.th.Warn
	}
	parts := []seg{{"health ", m.th.Dim, 0}, {fmtPct(p.HealthPct), hcol, 0}, {" · ", m.th.Faint, 0}, {fmt.Sprintf("%d cycles", p.Cycles), m.th.Text, 0}}
	if p.MadeYear > 0 {
		parts = append(parts, seg{" · ", m.th.Faint, 0}, seg{fmt.Sprintf("cell %d", p.MadeYear), m.th.Dim, 0})
	}
	m.segs(c, in.X, y, in.Right(), parts...)
	y++
	if y >= in.Bottom() {
		return
	}
	if p.Watts > 0.05 {
		verb := "drawing"
		if p.Status == "Charging" {
			verb = "charging at"
		}
		m.segs(c, in.X, y, in.Right(), seg{verb + " ", m.th.Dim, 0}, seg{fmt.Sprintf("%.1f W", p.Watts), m.th.Text, 0}, seg{fmt.Sprintf(" · %.2f V", p.Volts), m.th.Dim, 0})
	} else {
		m.segs(c, in.X, y, in.Right(), seg{"on AC, battery resting", m.th.Dim, 0}, seg{fmt.Sprintf(" · %.2f V", p.Volts), m.th.Faint, 0})
	}
	y++
	if y < in.Bottom() && m.haveGuard && len(m.guard.Boots) > 1 {
		b := m.guard.Boots[1]
		col := m.th.Dim
		if !b.Clean || b.End == "battery ran out" {
			col = m.th.Warn
		}
		m.segs(c, in.X, y, in.Right(), seg{"last off: ", m.th.Dim, 0}, seg{b.End, col, 0}, seg{" " + fmtWhen(b.Last, m.now, m.loc), m.th.Faint, 0})
	}
}

func (m *Model) panelHeat(c *ui.Canvas, r ui.Rect) {
	t := m.snap.Temps
	word, wc, alert := "cool", m.th.Good, lvOK
	switch {
	case t.CPU >= 90:
		word, wc, alert = "HOT", m.th.Crit, lvCrit
	case t.CPU >= 75:
		word, wc, alert = "warm", m.th.Warn, lvWarn
	case t.CPU >= 60:
		word, wc = "warm", m.th.Warn
	}
	in := m.panel(c, r, "HEAT", word, wc, alert)
	if in.Empty() {
		return
	}
	x := in.X
	for _, it := range t.Items {
		if x >= in.Right() {
			break
		}
		x = c.Text(x, in.Y, it.Name+" ", m.th.Dim)
		x = c.TextA(x, in.Y, fmt.Sprintf("%.0f%s", it.Value, string(m.g.Deg)), m.heatColor(it.Value), ui.Bold) + 2
	}
	y := in.Y + 1
	if y >= in.Bottom() {
		return
	}
	if len(t.Cores) > 0 && in.H >= 3 {
		x = c.Text(in.X, y, "cores ", m.th.Dim)
		for _, ct := range t.Cores {
			x = c.Text(x, y, fmt.Sprintf("%.0f", ct), m.heatColor(ct)) + 1
		}
		c.TextRight(in.Right(), y, fmt.Sprintf("throttle at %.0f%s", t.CPUHigh, string(m.g.Deg)), m.th.Faint, 0)
		y++
	}
	rows := in.Bottom() - y
	if rows <= 0 {
		return
	}
	peak := m.s.tcpu.Max(600)
	if rows >= 2 {
		// A real graph of the CPU temperature, 30-100°C.
		per := 1
		if m.g.Braille {
			per = 2
		}
		gw := in.W - 5
		n := gw * per
		k := maxI(1, 600/n)
		vals := Bucket(m.s.tcpu.Values(n*k), k)
		for i := range vals {
			vals[i] = clampF((vals[i]-30)/70, 0, 1)
		}
		ui.Graph(c, ui.Rect{in.X, y, gw, rows}, vals, m.g, func(v float64) ui.Color { return ui.Grad(m.th.Heat, v*0.85) })
		c.Text(in.Right()-4, y, fmt.Sprintf("%3.0f%s", peak, string(m.g.Deg)), m.th.Faint)
		c.Text(in.Right()-4, y+rows-1, " 30"+string(m.g.Deg), m.th.Faint)
		return
	}
	w := in.W - 11
	vals := Bucket(m.s.tcpu.Values(w*4), 4)
	norm := make([]float64, len(vals))
	for i, v := range vals {
		norm[i] = clampF((v-30)/60, 0, 1)
	}
	ui.Spark(c, in.X, y, w, norm, m.g, func(v float64) ui.Color { return ui.Grad(m.th.Heat, v) })
	c.TextRight(in.Right(), y, fmt.Sprintf("peak %.0f%s", peak, string(m.g.Deg)), m.th.Dim, 0)
}

func (m *Model) panelNet(c *ui.Canvas, r ui.Rect, withTS bool) {
	s := m.snap
	main, _ := m.mainIface()
	alert := lvOK
	if s.HasWiFi && !s.WiFi.Connected {
		alert = lvCrit
	}
	in := m.panel(c, r, "NETWORK", main.Name, m.th.Dim, alert)
	if in.Empty() {
		return
	}
	y := in.Y
	if s.HasWiFi {
		w := s.WiFi
		if w.Connected {
			x := m.segs(c, in.X, y, in.Right(), seg{"wifi ", m.th.Dim, 0}, seg{w.SSID, m.th.Text, ui.Bold}, seg{" · " + w.Band + "GHz", m.th.Dim, 0})
			x = m.signalMeter(c, x+2, y, w.Quality)
			c.TextMax(x+1, y, in.Right()-x-1, fmt.Sprintf("%d dBm", w.Signal), m.signalColor(w.Quality), 0)
		} else {
			c.TextA(in.X, y, "wifi DISCONNECTED", m.th.Crit, ui.Bold)
		}
		y++
		if y < in.Bottom() && w.Connected && in.H >= 5 {
			roams := 0
			for _, e := range m.eventsSince(sys.EvWiFi, 24*time.Hour) {
				if strings.HasPrefix(e.Text, "switched") {
					roams++
				}
			}
			parts := []seg{{"link ", m.th.Dim, 0}, {fmt.Sprintf("%.0f/%.0f Mb/s", w.RxRate, w.TxRate), m.th.Text, 0}}
			if w.Gen != "" {
				parts = append(parts, seg{" · wifi " + w.Gen, m.th.Dim, 0})
			}
			parts = append(parts, seg{fmt.Sprintf(" · %s 24h", plural(roams, "AP switch", "AP switches")), m.th.Dim, 0})
			m.segs(c, in.X, y, in.Right(), parts...)
			y++
		}
	}
	// Leave room for tailscale lines.
	tsLines := 0
	if withTS && m.haveTS {
		tsLines = minI(1+len(m.ts.Peers), maxI(1, (in.Bottom()-y)/3))
	}
	gRows := in.Bottom() - y - tsLines
	rx, tx := m.s.rx, m.s.tx
	if gRows >= 2 {
		each := gRows / 2
		m.netGraph(c, ui.Rect{in.X, y, in.W, each}, rx, true)
		m.netGraph(c, ui.Rect{in.X, y + each, in.W, gRows - each}, tx, false)
		y += gRows
	} else if gRows == 1 {
		m.segs(c, in.X, y, in.Right(), seg{string(m.g.Down) + " ", m.th.Accent, 0}, seg{fmtRate(rx.Last()), m.th.Text, 0},
			seg{"   " + string(m.g.Up) + " ", m.th.Accent3, 0}, seg{fmtRate(tx.Last()), m.th.Text, 0})
		y++
	}
	if tsLines > 0 && y < in.Bottom() {
		m.tsSummary(c, in, y, tsLines)
	}
}

func (m *Model) netGraph(c *ui.Canvas, r ui.Rect, s *Series, down bool) {
	arrow, stops, col := m.g.Down, m.th.Down, m.th.Accent
	if !down {
		arrow, stops, col = m.g.Up, m.th.Up, m.th.Accent3
	}
	label := fmt.Sprintf("%c %s", arrow, fmtRate(s.Last()))
	lw := 12
	c.TextA(r.X, r.Y, label, col, ui.Bold)
	if r.H >= 2 {
		peak := s.Max(r.W * 2)
		c.Text(r.X, r.Y+1, "pk "+fmtBytes(peak), m.th.Faint)
	}
	gw := r.W - lw
	if gw < 4 {
		return
	}
	scale := math.Max(s.Max(gw*2), 16*1024)
	g := ui.Rect{r.X + lw, r.Y, gw, r.H}
	if r.H == 1 {
		vals := s.Scaled(gw, scale)
		ui.Spark(c, g.X, g.Y, gw, vals, m.g, func(v float64) ui.Color { return ui.Grad(stops, 0.3+0.7*v) })
		return
	}
	m.timeGraph(c, g, s, scale, stops)
}

func (m *Model) signalColor(q float64) ui.Color {
	switch {
	case q >= 60:
		return m.th.Good
	case q >= 35:
		return m.th.Warn
	}
	return m.th.Crit
}

// signalMeter draws wifi bars with a little "ping" sweep every few seconds.
func (m *Model) signalMeter(c *ui.Canvas, x, y int, q float64) int {
	phase := -1
	if m.ambient() {
		if p := math.Mod(m.t, 5); p < 0.6 {
			phase = int(p / 0.15)
		}
	}
	col := m.signalColor(q)
	return ui.SignalBars(c, x, y, q, m.g, func(i int) ui.Color {
		if i == phase {
			return col.Scale(1.5)
		}
		return col
	}, m.th.Faint)
}

func (m *Model) tsSummary(c *ui.Canvas, in ui.Rect, y, lines int) {
	ts := m.ts
	if !ts.Installed {
		c.Text(in.X, y, "tailscale not installed", m.th.Dim)
		return
	}
	if ts.Up() {
		online := 0
		for _, p := range ts.Peers {
			if p.Online {
				online++
			}
		}
		m.segs(c, in.X, y, in.Right(), seg{"tailscale ", m.th.Dim, 0}, seg{string(m.g.Dot) + " up", m.th.Good, ui.Bold},
			seg{" · relay " + ts.Self.Relay, m.th.Dim, 0}, seg{fmt.Sprintf(" · %d/%d online", online, len(ts.Peers)), m.th.Dim, 0})
	} else {
		c.TextA(in.X, y, "tailscale "+string(m.g.Dot)+" DOWN "+ts.State, m.th.Crit, ui.Bold)
	}
	y++
	for i := 0; i < len(ts.Peers) && i < lines-1 && y < in.Bottom(); i++ {
		m.peerLine(c, in.X, y, in.Right(), ts.Peers[i])
		y++
	}
}

func (m *Model) peerLine(c *ui.Canvas, x, y, maxX int, p sys.TSPeer) {
	dot, dc := m.g.Ring, m.th.Faint
	if p.Online {
		dot, dc = m.g.Dot, m.th.Good
	}
	parts := []seg{{string(dot) + " ", dc, 0}, {p.Name, m.th.Text, 0}, {" " + strings.ToLower(p.OS), m.th.Dim, 0}}
	switch {
	case p.Online && p.Direct:
		parts = append(parts, seg{" · direct", m.th.Good, 0})
	case p.Online:
		parts = append(parts, seg{" · via " + p.Relay, m.th.Warn, 0})
	default:
		parts = append(parts, seg{" · seen " + fmtAgo(p.LastSeen, m.now), m.th.Faint, 0})
	}
	if p.Online && (p.RxBps > 0 || p.TxBps > 0) {
		parts = append(parts, seg{fmt.Sprintf(" %c%s %c%s", m.g.Down, fmtBytes(p.RxBps), m.g.Up, fmtBytes(p.TxBps)), m.th.Accent, 0})
	}
	m.segs(c, x, y, maxX, parts...)
}

func (m *Model) panelGuard(c *ui.Canvas, r ui.Rect) {
	issues := 0
	for _, ch := range m.health.Checks {
		if ch.Lv >= lvWarn && (ch.Group == "security" || ch.Group == "updates" || ch.Group == "services") {
			issues++
		}
	}
	right, rc := "all good "+string(m.g.Check), m.th.Good
	if issues > 0 {
		right, rc = plural(issues, "thing", "things")+" to fix", m.th.Warn
	}
	in := m.panel(c, r, "GUARD", right, rc, lvOK)
	if in.Empty() {
		return
	}
	g := m.guard
	th := m.th
	sep := seg{" · ", th.Faint, 0}
	var lines [][]seg
	// Line 1: firewall + ssh.
	aimed, noise := m.fwCounts(time.Hour)
	fw := []seg{{"firewall ", th.Dim, 0}}
	switch g.UFW {
	case "on":
		fw = append(fw, seg{"ON", th.Good, ui.Bold})
	case "off":
		fw = append(fw, seg{"OFF", th.Crit, ui.Bold})
	default:
		fw = append(fw, seg{"?", th.Dim, 0})
	}
	if m.haveJ && m.jstat.OK {
		ac := th.Text
		if aimed > 0 {
			ac = th.Warn
		}
		fw = append(fw, sep, seg{"1h: ", th.Dim, 0}, seg{fmt.Sprintf("%d aimed at you", aimed), ac, 0}, seg{fmt.Sprintf(", %d noise", noise), th.Dim, 0})
	}
	fw = append(fw, sep)
	fw = append(fw, m.sshSegs()...)
	lines = append(lines, fw)
	// Line 2: ports, services, boots.
	var l2 []seg
	np := m.newPorts()
	var exposed []string
	seen := map[int]bool{}
	for _, l := range g.Listeners {
		if l.Exposed() && !seen[l.Port] && l.Scope != "tailnet" && l.Label != "dhcp" {
			exposed = append(exposed, fmt.Sprint(l.Port))
			seen[l.Port] = true
		}
	}
	mark, mc := m.okMark(len(np) == 0)
	l2 = append(l2, seg{"open ports ", th.Dim, 0}, seg{strings.Join(exposed, ", "), th.Text, 0}, seg{" " + mark, mc, 0})
	if len(np) > 0 {
		l2 = append(l2, seg{fmt.Sprintf(" %d NEW", len(np)), th.Warn, ui.Bold})
	}
	l2 = append(l2, sep)
	activeN := 0
	for _, s := range g.Services {
		if s.Active == "active" {
			activeN++
		}
	}
	mark, mc = m.okMark(len(g.Failed) == 0)
	l2 = append(l2, seg{"services ", th.Dim, 0}, seg{fmt.Sprintf("%d/%d", activeN, len(g.Services)), th.Text, 0}, seg{" " + mark, mc, 0})
	if len(g.Failed) > 0 {
		l2 = append(l2, seg{fmt.Sprintf(" %d failed", len(g.Failed)), th.Warn, ui.Bold})
	}
	l2 = append(l2, sep)
	if g.Updates.RebootRequired {
		l2 = append(l2, seg{"reboot needed", th.Warn, ui.Bold})
	} else {
		l2 = append(l2, seg{"reboot ", th.Dim, 0}, seg{"no " + string(m.g.Check), th.Good, 0})
	}
	lines = append(lines, l2)
	// Line 3: updates + disk.
	u := g.Updates
	var l3 []seg
	switch {
	case !u.Known:
		l3 = append(l3, seg{"updates ?", th.Dim, 0})
	case u.Total == 0:
		l3 = append(l3, seg{"updates ", th.Dim, 0}, seg{"none " + string(m.g.Check), th.Good, 0})
	default:
		col := th.Text
		if u.Security > 0 {
			col = th.Warn
		}
		l3 = append(l3, seg{"updates ", th.Dim, 0}, seg{fmt.Sprintf("%d waiting", u.Total), col, 0})
		if u.Security > 0 {
			l3 = append(l3, seg{fmt.Sprintf(" (%d security) %c", u.Security, m.g.Warn), th.Warn, 0})
		}
		l3 = append(l3, seg{" [u] install", th.Accent, 0})
	}
	d := m.snap.Disk
	l3 = append(l3, sep, seg{"disk ", th.Dim, 0}, seg{fmt.Sprintf("%s / %s", fmtU(d.Used), fmtU(d.Total)), th.Text, 0}, seg{" · " + fmtPct(d.Pct), m.pctColor(d.Pct), 0})
	if m.snap.Temps.NVMe > 0 {
		l3 = append(l3, seg{fmt.Sprintf(" · nvme %.0f%s", m.snap.Temps.NVMe, string(m.g.Deg)), m.heatColor(m.snap.Temps.NVMe), 0})
	}
	lines = append(lines, l3)
	if !m.haveGuard {
		c.Text(in.X, in.Y, "checking…", th.Dim)
		return
	}
	for i := 0; i < len(lines) && i < in.H; i++ {
		row := lines[i]
		if in.H == 2 && i == 1 {
			row = lines[2]
		}
		m.segs(c, in.X, in.Y+i, in.Right(), row...)
	}
}

// sshSegs summarizes logins: last login and whether passwords are allowed.
func (m *Model) sshSegs() []seg {
	th := m.th
	out := []seg{{"ssh ", th.Dim, 0}}
	logins := m.eventsSince(sys.EvSSHLogin, 24*time.Hour)
	if n := len(m.guard.Sessions); n > 0 {
		remote := 0
		for _, s := range m.guard.Sessions {
			if s.From != "" {
				remote++
			}
		}
		if remote > 0 {
			out = append(out, seg{fmt.Sprintf("%d in now", remote), th.Accent, 0}, seg{" · ", th.Faint, 0})
		}
	}
	if len(logins) > 0 {
		l := logins[len(logins)-1]
		out = append(out, seg{"last " + fmtWhen(l.T, m.now, m.loc), th.Text, 0})
	} else {
		out = append(out, seg{"no logins 24h", th.Dim, 0})
	}
	if pw, known := m.guard.SSHPassword(); known {
		if pw {
			out = append(out, seg{" · passwords ON " + string(m.g.Warn), th.Warn, 0})
		} else {
			out = append(out, seg{" · keys only " + string(m.g.Check), th.Good, 0})
		}
	}
	return out
}

func (m *Model) panelTop(c *ui.Canvas, r ui.Rect) {
	in := m.panel(c, r, "TOP APPS", "by cpu", m.th.Dim, lvOK)
	if in.Empty() {
		return
	}
	gs := append([]sys.ProcGroup(nil), m.groups...)
	sort.SliceStable(gs, func(i, j int) bool {
		if math.Abs(gs[i].CPU-gs[j].CPU) > 0.05 {
			return gs[i].CPU > gs[j].CPU
		}
		return gs[i].RSS > gs[j].RSS
	})
	y := in.Y
	for _, g := range gs {
		if y >= in.Bottom() {
			break
		}
		if g.Kernel {
			continue
		}
		name := g.Name
		if len(g.PIDs) > 1 {
			name += fmt.Sprintf(" ×%d", len(g.PIDs))
		}
		bw := minI(12, in.W/4)
		c.TextMax(in.X, y, in.W-bw-14, name, m.th.Text, 0)
		x := in.Right() - bw - 13
		m.usageBar(c, x, y, bw, math.Min(100, g.CPU), m.th.Bar)
		c.Text(x+bw+1, y, fmt.Sprintf("%5.1f%%", g.CPU), m.pctColor(g.CPU))
		c.TextRight(in.Right(), y, fmtU(g.RSS), m.th.Dim, 0)
		y++
	}
}

func (m *Model) panelTailscale(c *ui.Canvas, r ui.Rect) {
	ts := m.ts
	right, rc, alert := "", m.th.Dim, lvOK
	switch {
	case !m.haveTS:
	case !ts.Installed:
		right = "not installed"
	case ts.Up():
		right, rc = string(m.g.Dot)+" up", m.th.Good
	default:
		right, rc, alert = "DOWN", m.th.Crit, lvCrit
	}
	in := m.panel(c, r, "TAILSCALE", right, rc, alert)
	if in.Empty() || !m.haveTS {
		return
	}
	y := in.Y
	if len(ts.Self.IPs) > 0 {
		m.segs(c, in.X, y, in.Right(), seg{"me ", m.th.Dim, 0}, seg{ts.Self.IPs[0], m.th.Accent, 0}, seg{" · relay " + ts.Self.Relay, m.th.Dim, 0}, seg{" · v" + ts.Version, m.th.Faint, 0})
		y++
	}
	if ts.DNSSuffix != "" && y < in.Bottom() {
		m.segs(c, in.X, y, in.Right(), seg{"dns ", m.th.Dim, 0}, seg{m.ts.Self.Name + "." + ts.DNSSuffix, m.th.Text, 0})
		y++
	}
	if i, ok := m.snap.Net.Tailscale(); ok && y < in.Bottom() {
		m.segs(c, in.X, y, in.Right(), seg{string(m.g.Down) + " " + fmtRate(i.RxBps), m.th.Accent, 0}, seg{"  " + string(m.g.Up) + " " + fmtRate(i.TxBps), m.th.Accent3, 0})
		y++
	}
	for _, p := range ts.Peers {
		if y >= in.Bottom() {
			break
		}
		m.peerLine(c, in.X, y, in.Right(), p)
		y++
	}
}
