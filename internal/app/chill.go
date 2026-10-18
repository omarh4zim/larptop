package app

import (
	"fmt"

	"larptop/internal/ui"
)

// chill is the screensaver: digital rain or a starfield behind a big clock.
type chill struct {
	mode  int
	rain  *ui.Rain
	stars *ui.Stars
	auto  bool // started by the idle timer
	since float64
}

func newChill(m *Model, auto bool) *chill {
	ch := &chill{auto: auto, since: m.t}
	ch.rain = ui.NewRain(m.w, m.h, m.g)
	ch.stars = ui.NewStars(maxI(60, m.w*m.h/40))
	return ch
}

func (ch *chill) next() { ch.mode = (ch.mode + 1) % 2 }

func (ch *chill) resize(w, h int) { ch.rain.Resize(w, h) }

func (ch *chill) step(dt float64) {
	if ch.mode == 0 {
		ch.rain.Step(dt)
	} else {
		ch.stars.Step(dt)
	}
}

func (m *Model) drawChill(c *ui.Canvas) {
	ch := m.chill
	th := m.th
	if ch.mode == 0 {
		ch.rain.Draw(c, th)
	} else {
		ch.stars.Draw(c, th, m.g)
	}
	now := m.now.In(m.loc)
	clock := now.Format("15:04")
	if int(m.t)%2 == 1 && m.ambient() {
		clock = now.Format("15 04")
	}
	big, ok := ui.BlockText(clock, 1)
	w := 50
	if ok {
		w = maxI(w, big.W+8)
	}
	h := 13
	if !ok {
		h = 8
	}
	r := ui.Rect{(c.W - w) / 2, (c.H - h) / 2, w, h}
	if r.X < 0 || r.Y < 0 {
		return
	}
	fill := th.BG
	c.Fill(r, ' ', th.Text, fill)
	border := ui.Lerp(th.Border, th.Accent, m.pulse(4))
	in := ui.Box(c, r, m.g, ui.BoxStyle{Title: m.logoText(), Right: m.locName, Border: border, TitleFG: th.Title, RightFG: th.Dim})
	y := in.Y + 1
	if ok {
		bx := in.X + (in.W-big.W)/2
		big.Draw(c, bx, y, func(cx, cy int) ui.Color { return m.logoColor(cx, cy, big.W) })
		y += big.H + 1
	} else {
		c.TextCenter(in, y, clock, th.Title, ui.Bold)
		y += 2
	}
	c.TextCenter(in, y, now.Format("Monday 2 January"), th.Dim, 0)
	y++
	if m.haveSnap {
		s := m.snap
		stats := fmt.Sprintf("cpu %s · ram %s · %.0f°C · health %d %s", fmtPct(s.CPU.Total), fmtPct(s.Mem.UsedPct), s.Temps.CPU, m.health.Score, m.health.Grade)
		c.TextCenter(in, y, stats, th.Text, 0)
		y++
		face := m.mascot.face(m) + " " + m.mascot.text
		c.TextCenter(in, y, face, m.moodColor(), 0)
	}
	hint := "z / esc: back · space: next effect"
	c.TextCenter(ui.Rect{0, 0, c.W, c.H}, minI(c.H-1, r.Bottom()+1), hint, th.Faint, 0)
}
