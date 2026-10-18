package app

import (
	"fmt"
	"math"
	"strings"

	tea "charm.land/bubbletea/v2"

	"larptop/internal/ui"
)

const transDur = 0.28

type transition struct {
	from  Page
	start float64
	dir   int
}

type fxState struct {
	glitchUntil float64
	glitchSeed  int
	nextGlitch  float64
}

func (f *fxState) step(m *Model) {
	if !m.ambient() {
		return
	}
	if f.nextGlitch == 0 {
		f.nextGlitch = m.t + 6
	}
	if m.t >= f.nextGlitch {
		f.glitch(m, 0.16)
		f.nextGlitch = m.t + 9 + 14*hash01(f.glitchSeed*7+1)
	}
}

func (f *fxState) glitch(m *Model, d float64) {
	f.glitchUntil = m.t + d
	f.glitchSeed++
}

func (f *fxState) glitching(m *Model) bool { return m.t < f.glitchUntil }

func (m *Model) logoText() string {
	h := strings.ToUpper(m.hostName())
	if h == "" {
		return "LARPTOP"
	}
	return h
}

// headerLogo picks the biggest logo the terminal can draw.
func (m *Model) headerLogo() (ui.BigText, bool) {
	name := m.logoText()
	if m.g.Halves {
		if b, ok := ui.HalfText(name); ok {
			return b, true
		}
	}
	if m.g.Unicode || m.opts.Console {
		if b, ok := ui.CalvinText(name); ok {
			return b, true
		}
	}
	return ui.BigText{}, false
}

func (m *Model) headerHeight() int {
	if m.h < 22 || m.w < 72 {
		return 1
	}
	if logo, ok := m.headerLogo(); ok && m.w >= logo.W+44 {
		if logo.H == 3 && m.h < 30 {
			return 3
		}
		return logo.H + 2
	}
	return 3
}

func (m *Model) layout() (header, banner, body, footer ui.Rect) {
	hh := m.headerHeight()
	header = ui.Rect{0, 0, m.w, hh}
	y := hh
	if m.critBanner() != "" {
		banner = ui.Rect{0, y, m.w, 1}
		y++
	}
	footer = ui.Rect{0, m.h - 1, m.w, 1}
	body = ui.Rect{0, y, m.w, m.h - 1 - y}
	return
}

func (m *Model) drawScreen(c *ui.Canvas) {
	if m.w < 44 || m.h < 12 {
		m.drawTooSmall(c)
		return
	}
	hdr, banner, body, foot := m.layout()
	m.drawHeader(c, hdr)
	if !banner.Empty() {
		m.drawBanner(c, banner)
	}
	m.drawBody(c, body)
	m.drawFooter(c, foot)
	m.drawToasts(c, body)
	if m.modal != nil {
		m.modal.draw(m, c)
	}
}

func (m *Model) drawTooSmall(c *ui.Canvas) {
	msg := fmt.Sprintf("larptop needs at least 44x12 (now %dx%d)", m.w, m.h)
	c.TextCenter(ui.Rect{0, 0, m.w, m.h}, m.h/2, msg, m.th.Warn, ui.Bold)
}

func (m *Model) drawPage(c *ui.Canvas, p Page, r ui.Rect) {
	switch p {
	case PageHome:
		m.drawHome(c, r)
	case PageProcs:
		m.drawProcs(c, r)
	case PageNet:
		m.drawNet(c, r)
	case PageGuard:
		m.drawGuard(c, r)
	case Page24h:
		m.draw24h(c, r)
	}
}

// drawBody draws the current page, sliding it in over the old one while a
// page switch is animating.
func (m *Model) drawBody(c *ui.Canvas, r ui.Rect) {
	if m.trans == nil {
		m.drawPage(c, m.page, r)
		return
	}
	p := ui.EaseOutCubic((m.t - m.trans.start) / transDur)
	m.cvA.Clear(m.bg())
	m.cvB.Clear(m.bg())
	m.drawPage(m.cvA, m.trans.from, r)
	m.drawPage(m.cvB, m.page, r)
	shift := int(p * float64(r.W))
	seam := -1
	for y := r.Y; y < r.Bottom(); y++ {
		for x := r.X; x < r.Right(); x++ {
			var src *ui.Cell
			if m.trans.dir > 0 {
				ox := x + shift
				if ox < r.Right() {
					src = m.cvA.At(ox, y)
				} else {
					src = m.cvB.At(ox-r.W, y)
				}
				seam = r.Right() - shift
			} else {
				ox := x - shift
				if ox >= r.X {
					src = m.cvA.At(ox, y)
				} else {
					src = m.cvB.At(ox+r.W, y)
				}
				seam = r.X + shift - 1
			}
			if src != nil {
				*c.At(x, y) = *src
			}
		}
	}
	if seam >= r.X && seam < r.Right() && p < 1 {
		for y := r.Y; y < r.Bottom(); y++ {
			if cell := c.At(seam, y); cell != nil {
				cell.FG = m.th.Accent.Scale(1.3)
				if cell.Ch == ' ' {
					cell.Ch = m.g.V
				}
			}
		}
	}
}

func (m *Model) logoColor(x, y, w int) ui.Color {
	pos := float64(x) / float64(maxI(1, w))
	if !m.ambient() {
		return ui.Grad(m.th.Logo, pos)
	}
	return ui.GradLoop(m.th.Logo, pos*0.7-m.t*0.09+float64(y)*0.03)
}

func (m *Model) drawHeader(c *ui.Canvas, r ui.Rect) {
	th := m.th
	upTxt := ""
	if m.haveSnap {
		upTxt = "up " + fmtDur(m.snap.Uptime) + " · "
	}
	clock := m.now.In(m.loc).Format("15:04") + " " + m.locName
	if m.w >= 110 {
		clock += " · " + m.now.UTC().Format("15:04") + " UTC"
	}
	if r.H == 1 {
		x := c.TextA(1, r.Y, m.logoText(), th.Title, ui.Bold)
		x = c.Text(x+2, r.Y, m.mascot.face(m), m.moodColor())
		c.TextMax(x+1, r.Y, m.w/3, m.mascot.text, th.Dim, 0)
		right := fmt.Sprintf("%s%s  health %d", upTxt, clock, round(m.val("health")))
		c.TextRight(m.w-1, r.Y, right, th.Dim, 0)
		return
	}
	border := th.Border
	if m.health.Worst == lvCrit {
		border = ui.Lerp(th.Border, th.Crit, ui.Pulse(m.t, 1.2))
	}
	in := ui.Box(c, r, m.g, ui.BoxStyle{Title: "larptop", Right: upTxt + clock, Border: border, TitleFG: th.Accent, RightFG: th.Dim})
	logo, ok := m.headerLogo()
	rightW := 34
	lx := in.X + 1
	if ok && r.H-2 >= logo.H {
		glitch := m.fx.glitching(m)
		logo.Draw(c, lx, in.Y+(in.H-logo.H)/2, func(cx, cy int) ui.Color {
			return m.logoColor(cx, cy, logo.W)
		})
		if glitch {
			m.glitchLogo(c, ui.Rect{lx, in.Y, logo.W, in.H})
		}
	} else {
		x := lx
		name := m.logoText()
		for i, ch := range name {
			c.PutA(x, in.Y+in.H/2, ch, m.logoColor(i, 0, len(name)), ui.Bold)
			x += 2
		}
	}
	// Mascot, mood and health on the right.
	rx := in.Right() - rightW
	if rx < in.X+logo.W+3 {
		rx = in.X + logo.W + 3
	}
	if in.H == 1 {
		rx = in.X + 2*len(m.logoText()) + 2
	}
	// Live vitals in the gap between the logo and the mascot.
	if gap := rx - (in.X + logo.W + 2); gap >= 34 && m.haveSnap {
		vw := minI(gap-4, 46)
		m.drawVitals(c, ui.Rect{in.X + logo.W + 2 + (gap-vw)/2, in.Y + (in.H-2)/2, vw, 2})
	}
	rows := []int{in.Y, in.Y + 1}
	if in.H >= 3 {
		rows = []int{in.Y, in.Y + 1, in.Y + 2}
	}
	hv := m.val("health")
	hcol := m.healthColor(hv)
	if in.H == 1 {
		// One row: mood, then the health score at the far right.
		score := fmt.Sprintf("health %d %s", round(hv), m.health.Grade)
		hx := c.TextRight(in.Right()-1, in.Y, score, hcol, ui.Bold)
		x := c.TextA(rx+m.mascot.shake(m), in.Y, m.mascot.face(m), m.moodColor(), ui.Bold)
		c.TextMax(x+1, in.Y, hx-x-2, m.mascot.text, m.moodTextColor(), 0)
		return
	}
	face := m.mascot.face(m)
	fx := rx + m.mascot.shake(m)
	x := c.TextA(fx, rows[0], face, m.moodColor(), ui.Bold)
	c.TextMax(x+1, rows[0], in.Right()-x-1, m.mascot.text, m.moodTextColor(), 0)
	if len(rows) > 1 {
		x = c.Text(rx, rows[1], "health ", th.Dim)
		barW := in.Right() - x - 6
		if barW > 14 {
			barW = 14
		}
		ui.HBar(c, x, rows[1], barW, hv/100, m.g, func(t float64) ui.Color {
			return ui.Lerp(hcol.Scale(0.6), hcol, t)
		}, th.Track, th.Faint)
		c.TextA(x+barW+1, rows[1], fmt.Sprintf("%3d", round(hv)), hcol, ui.Bold)
		c.TextA(x+barW+5, rows[1], m.health.Grade, hcol, 0)
		m.addHit(c, ui.Rect{rx, rows[1], in.Right() - rx, 1}, func(int, int) tea.Cmd {
			m.openModal(&healthModal{})
			return nil
		})
	}
	if len(rows) > 2 && m.haveSnap {
		s := m.snap
		line := fmt.Sprintf("%s · %s", strings.TrimSuffix(s.OS, " LTS"), s.Kernel)
		c.TextMax(rx, rows[2], in.Right()-rx, line, th.Faint, 0)
	}
}

// glitchLogo smears a couple of logo rows sideways for a moment.
func (m *Model) glitchLogo(c *ui.Canvas, r ui.Rect) {
	seed := m.fx.glitchSeed
	for y := r.Y; y < r.Bottom(); y++ {
		if ui.Hash(y, 0, seed) > 0.6 {
			continue
		}
		shift := 1 + int(ui.Hash(y, 1, seed)*2)
		if ui.Hash(y, 2, seed) < 0.5 {
			shift = -shift
		}
		row := make([]ui.Cell, r.W)
		for x := 0; x < r.W; x++ {
			if cell := c.At(r.X+x, y); cell != nil {
				row[x] = *cell
			}
		}
		for x := 0; x < r.W; x++ {
			sx := x - shift
			if sx < 0 || sx >= r.W {
				continue
			}
			if cell := c.At(r.X+x, y); cell != nil {
				*cell = row[sx]
				if ui.Hash(x, y, seed) < 0.25 {
					cell.FG = m.th.Accent
				} else if ui.Hash(x, y, seed+1) < 0.15 {
					cell.FG = m.th.Accent3
				}
			}
		}
	}
}

func (m *Model) moodColor() ui.Color {
	switch m.mascot.lv {
	case lvCrit:
		return ui.Lerp(m.th.Crit, m.th.Text, ui.Pulse(m.t, 0.5)*0.5)
	case lvWarn:
		return m.th.Warn
	case lvInfo:
		return m.th.Accent
	}
	return m.th.Accent2
}

func (m *Model) moodTextColor() ui.Color {
	switch m.mascot.lv {
	case lvCrit:
		return m.th.Crit
	case lvWarn:
		return m.th.Warn
	}
	return m.th.Text
}

func (m *Model) healthColor(v float64) ui.Color {
	switch {
	case v >= 90:
		return m.th.Good
	case v >= 70:
		return m.th.Warn
	}
	return m.th.Crit
}

func (m *Model) lvColor(lv level) ui.Color {
	switch lv {
	case lvCrit:
		return m.th.Crit
	case lvWarn:
		return m.th.Warn
	case lvInfo:
		return m.th.Accent
	}
	return m.th.Good
}

func (m *Model) drawBanner(c *ui.Canvas, r ui.Rect) {
	text := m.critBanner()
	p := ui.Pulse(m.t, 1.0)
	if !m.ambient() {
		p = 1
	}
	bg := ui.Lerp(m.th.Crit.Scale(0.35), m.th.Crit, p)
	c.Fill(r, ' ', m.th.Text, bg)
	msg := fmt.Sprintf(" %c %s %c ", m.g.Warn, text, m.g.Warn)
	c.TextCenter(r, r.Y, msg, ui.RGB(255, 255, 255), ui.Bold)
	for x := r.X; x < r.Right(); x++ {
		c.SetBG(x, r.Y, bg)
	}
}

func (m *Model) drawFooter(c *ui.Canvas, r ui.Rect) {
	th := m.th
	x := r.X + 1
	for i := Page(0); i < pageCount; i++ {
		label := fmt.Sprintf(" %d %s ", i+1, pageNames[i])
		fg, bg, a := th.Dim, ui.NoColor, ui.Attr(0)
		if i == m.page {
			fg, bg, a = th.BG, th.Accent, ui.Bold
			if !th.BG.Set() || m.opts.Transparent {
				fg = ui.RGB(0, 0, 0)
			}
		}
		start := x
		for _, ch := range label {
			if bg.Set() {
				c.PutBG(x, r.Y, ch, fg, bg, a)
			} else {
				c.PutA(x, r.Y, ch, fg, a)
			}
			x++
		}
		page := i
		m.addHit(c, ui.Rect{start, r.Y, x - start, 1}, func(int, int) tea.Cmd {
			m.setPage(page)
			return nil
		})
		x++
	}
	hints := "t theme  z chill  h health  ? help  q quit"
	if m.w < 110 {
		hints = "t theme  z chill  ? help  q quit"
	}
	if m.now.Before(m.statusUntil) && m.status != "" {
		c.TextRight(r.Right()-1, r.Y, m.status, th.Accent, ui.Bold)
		return
	}
	if r.Right()-x > ui.Width(hints)+2 {
		hx := r.Right() - 1 - ui.Width(hints)
		for _, part := range strings.Split(hints, "  ") {
			k, label, _ := strings.Cut(part, " ")
			hx = c.TextA(hx, r.Y, k, th.Accent, ui.Bold)
			hx = c.Text(hx+1, r.Y, label, th.Dim) + 2
		}
	}
}

func (m *Model) drawToasts(c *ui.Canvas, body ui.Rect) {
	if len(m.toasts) == 0 {
		return
	}
	w := minI(48, body.W/2+6)
	y := body.Y
	for i := len(m.toasts) - 1; i >= 0 && y < body.Bottom()-3; i-- {
		t := m.toasts[i]
		h := 3
		if t.body != "" {
			h = 4
		}
		age := m.t - t.born
		off := 0.0
		switch {
		case t.leaving:
			off = ui.EaseInOutCubic((m.t - t.leftAt) / 0.35)
		case age < 0.4:
			off = 1 - ui.EaseOutBack(age/0.4)
		}
		x := body.Right() - w - 1 + int(math.Round(off*float64(w+2)))
		r := ui.Rect{x, y, w, h}
		col := m.lvColor(t.lv)
		fill := ui.Lerp(m.th.BG, col, 0.12)
		if m.opts.Profile == ui.ANSI16 {
			fill = m.th.BG
		}
		border := col
		if t.lv == lvCrit && m.ambient() {
			border = ui.Lerp(col, ui.RGB(255, 255, 255), ui.Pulse(m.t, 0.8)*0.4)
		}
		// Clear behind the toast so the page doesn't show through.
		for yy := r.Y; yy < r.Bottom(); yy++ {
			for xx := r.X; xx < r.Right() && xx < c.W; xx++ {
				c.PutBG(xx, yy, ' ', m.th.Text, fill, 0)
			}
		}
		icon := map[level]string{lvOK: string(m.g.Check), lvInfo: "i", lvWarn: string(m.g.Warn), lvCrit: "!!"}[t.lv]
		in := ui.Box(c, r, m.g, ui.BoxStyle{Border: border, Heavy: t.lv == lvCrit})
		xx := c.TextA(in.X+1, in.Y, icon, col, ui.Bold)
		c.TextMax(xx+1, in.Y, in.W-ui.Width(icon)-2, t.title, col, ui.Bold)
		if t.body != "" {
			c.TextMax(in.X+1, in.Y+1, in.W-2, t.body, m.th.Text, 0)
		}
		tt := t
		m.addHit(c, r, func(int, int) tea.Cmd {
			tt.leaving, tt.leftAt = true, m.t
			return nil
		})
		y += h
	}
}

// drawVitals is the at-a-glance strip in the header: cpu, ram, temp on one
// line, network and links on the next.
func (m *Model) drawVitals(c *ui.Canvas, r ui.Rect) {
	th := m.th
	s := m.snap
	bw := maxI(4, (r.W-30)/2)
	x := c.Text(r.X, r.Y, "cpu ", th.Dim)
	cpu := m.val("cpu")
	m.usageBar(c, x, r.Y, bw, cpu, th.Bar)
	x = c.TextA(x+bw+1, r.Y, fmt.Sprintf("%3d%%", round(cpu)), m.pctColor(cpu), 0)
	x = c.Text(x+2, r.Y, "ram ", th.Dim)
	mem := m.val("mem")
	m.usageBar(c, x, r.Y, bw, mem, th.Mem)
	x = c.TextA(x+bw+1, r.Y, fmt.Sprintf("%3d%%", round(mem)), m.pctColor(mem), 0)
	if s.Temps.CPU > 0 {
		c.TextRight(r.Right(), r.Y, fmt.Sprintf("%.0f%s", s.Temps.CPU, string(m.g.Deg)), m.heatColor(s.Temps.CPU), ui.Bold)
	}
	if r.H < 2 {
		return
	}
	y := r.Y + 1
	x = r.X
	if i, ok := m.mainIface(); ok {
		x = m.segs(c, x, y, r.Right(), seg{string(m.g.Down) + " ", th.Accent, 0}, seg{fmt.Sprintf("%-8s", fmtRate(i.RxBps)), th.Text, 0},
			seg{string(m.g.Up) + " ", th.Accent3, 0}, seg{fmt.Sprintf("%-8s", fmtRate(i.TxBps)), th.Text, 0})
	}
	right := r.Right()
	if s.HasWiFi {
		q := s.WiFi.Quality
		if !s.WiFi.Connected {
			q = 0
		}
		right = c.TextRight(right, y, fmt.Sprintf("%d", s.WiFi.Signal), m.signalColor(q), 0)
		right = m.signalMeter(c, right-5, y, q) - 5
		right = c.TextRight(right-1, y, "wifi", th.Dim, 0)
	}
	if m.haveTS && m.ts.Installed {
		dc := th.Good
		if !m.ts.Up() {
			dc = th.Crit
		}
		right = c.TextRight(right-2, y, "ts", th.Dim, 0)
		c.Put(right-2, y, m.g.Dot, dc)
	}
	_ = x
}
