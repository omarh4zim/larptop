package app

import (
	"fmt"
	"math"
	"strings"

	"larptop/internal/ui"
)

// intro is the boot sequence: the logo decrypts out of noise, then a
// checklist runs real checks before dissolving into the dashboard.
type intro struct {
	logo     ui.BigText
	checks   []introCheck
	scramble []rune
	dissolve float64 // when the dissolve starts, 0 = not yet
	end      float64
}

type introCheck struct {
	name   string
	eval   func(m *Model) (ready bool, lv level, text string)
	at     float64 // when the line appears
	done   bool
	lv     level
	text   string
	doneAt float64
}

const (
	introLogoEnd   = 1.0
	introLineStart = 0.75
	introLineGap   = 0.11
	introDissolve  = 0.5
)

func newIntro(m *Model) *intro {
	in := &intro{scramble: ui.ScrambleGlyphs(m.g)}
	if b, ok := ui.BlockText(m.logoText(), 1); ok {
		in.logo = b
	} else if b, ok := ui.BlockText("LARPTOP", 1); ok {
		in.logo = b
	}
	in.checks = []introCheck{
		{name: "power", eval: func(m *Model) (bool, level, string) {
			if !m.haveSnap {
				return false, 0, ""
			}
			p := m.snap.Power
			switch {
			case p.HasAC && !p.ACOnline:
				return true, lvCrit, fmt.Sprintf("ON BATTERY · %s left", fmtPct(p.Pct))
			case p.HasBattery:
				return true, lvOK, fmt.Sprintf("charger in · battery %s (%s health)", fmtPct(p.Pct), fmtPct(p.HealthPct))
			}
			return true, lvOK, "on mains"
		}},
		{name: "network", eval: func(m *Model) (bool, level, string) {
			if !m.haveSnap {
				return false, 0, ""
			}
			w := m.snap.WiFi
			switch {
			case !m.snap.HasWiFi:
				if i, ok := m.mainIface(); ok {
					return true, lvOK, i.Name + " up"
				}
				return true, lvWarn, "no default route"
			case !w.Connected:
				return true, lvCrit, "wi-fi not connected"
			case w.Signal < -75:
				return true, lvWarn, fmt.Sprintf("%s · weak %d dBm", w.SSID, w.Signal)
			}
			return true, lvOK, fmt.Sprintf("%s · %d dBm · %s GHz", w.SSID, w.Signal, w.Band)
		}},
		{name: "tailscale", eval: func(m *Model) (bool, level, string) {
			if !m.haveTS {
				return false, 0, ""
			}
			switch {
			case !m.ts.Installed:
				return true, lvInfo, "not installed"
			case !m.ts.Up():
				return true, lvCrit, "DOWN · " + m.ts.State
			}
			ip := ""
			if len(m.ts.Self.IPs) > 0 {
				ip = m.ts.Self.IPs[0]
			}
			return true, lvOK, fmt.Sprintf("up · %s · relay %s", ip, m.ts.Self.Relay)
		}},
		{name: "firewall", eval: func(m *Model) (bool, level, string) {
			if !m.haveGuard || m.guard.UFW == "" {
				return false, 0, ""
			}
			switch m.guard.UFW {
			case "on":
				return true, lvOK, "UFW on · tailnet-only"
			case "off":
				return true, lvWarn, "UFW is OFF"
			}
			return true, lvInfo, "no UFW"
		}},
		{name: "ssh", eval: func(m *Model) (bool, level, string) {
			if !m.haveGuard {
				return false, 0, ""
			}
			pw, known := m.guard.SSHPassword()
			switch {
			case !known:
				return true, lvInfo, "couldn't ask sshd"
			case pw:
				return true, lvWarn, "accepts passwords (keys work, so you can turn them off)"
			}
			return true, lvOK, "keys only"
		}},
		{name: "services", eval: func(m *Model) (bool, level, string) {
			if !m.haveGuard || len(m.guard.Services) == 0 {
				return false, 0, ""
			}
			if n := len(m.guard.Failed); n > 0 {
				return true, lvWarn, plural(n, "service", "services") + " failed"
			}
			return true, lvOK, fmt.Sprintf("%d watched, none failed", len(m.guard.Services))
		}},
		{name: "updates", eval: func(m *Model) (bool, level, string) {
			if !m.haveGuard {
				return false, 0, ""
			}
			u := m.guard.Updates
			switch {
			case !u.Known:
				return true, lvInfo, "unknown"
			case u.Security > 0:
				return true, lvWarn, fmt.Sprintf("%d waiting · %d security", u.Total, u.Security)
			case u.Total > 0:
				return true, lvInfo, fmt.Sprintf("%d waiting", u.Total)
			}
			return true, lvOK, "all installed"
		}},
		{name: "disk", eval: func(m *Model) (bool, level, string) {
			if !m.haveSnap {
				return false, 0, ""
			}
			d := m.snap.Disk
			lv := lvOK
			if d.Pct >= 85 {
				lv = lvWarn
			}
			return true, lv, fmt.Sprintf("%s used of %s · %s free", fmtPct(d.Pct), fmtU(d.Total), fmtU(d.Free))
		}},
		{name: "heat", eval: func(m *Model) (bool, level, string) {
			if !m.haveSnap {
				return false, 0, ""
			}
			t := m.snap.Temps
			lv := lvOK
			if t.CPU >= 85 {
				lv = lvWarn
			}
			return true, lv, fmt.Sprintf("cpu %.0f°C · nvme %.0f°C", t.CPU, t.NVMe)
		}},
		{name: "last boot", eval: func(m *Model) (bool, level, string) {
			if !m.haveGuard {
				return false, 0, ""
			}
			if len(m.guard.Boots) < 2 {
				return true, lvOK, "first boot on record"
			}
			b := m.guard.Boots[1]
			lv := lvOK
			if !b.Clean {
				lv = lvWarn
			} else if b.End == "battery ran out" {
				lv = lvInfo
			}
			return true, lv, b.End + " · " + fmtWhen(b.Last, m.now, m.loc)
		}},
	}
	for i := range in.checks {
		in.checks[i].at = introLineStart + float64(i)*introLineGap
	}
	return in
}

func (in *intro) skip(m *Model) {
	if in.dissolve == 0 {
		in.dissolve = m.t
	}
}

// step advances the intro and reports whether it's over.
func (in *intro) step(m *Model, dt float64) bool {
	all := true
	for i := range in.checks {
		ch := &in.checks[i]
		if ch.done || m.t < ch.at+0.22 {
			if !ch.done {
				all = false
			}
			continue
		}
		if ok, lv, text := ch.eval(m); ok {
			ch.done, ch.lv, ch.text, ch.doneAt = true, lv, text, m.t
		} else if m.t > ch.at+2.5 {
			ch.done, ch.lv, ch.text, ch.doneAt = true, lvInfo, "no answer yet", m.t
		} else {
			all = false
		}
	}
	if in.dissolve == 0 && all && m.t > in.checks[len(in.checks)-1].at+0.75 {
		in.dissolve = m.t
	}
	return in.dissolve > 0 && m.t-in.dissolve >= introDissolve
}

func (m *Model) drawIntro(c *ui.Canvas) {
	in := m.intro
	if in.dissolve > 0 {
		p := (m.t - in.dissolve) / introDissolve
		m.cvA.Clear(m.bg())
		m.drawIntroFrame(m.cvA)
		m.drawScreen(c)
		// Cells flip to the dashboard in a random order, with a bright
		// sparkle on the edge.
		for y := 0; y < c.H; y++ {
			for x := 0; x < c.W; x++ {
				h := ui.Hash(x, y, 99)*0.85 + 0.15*float64(y)/float64(maxI(1, c.H))
				switch {
				case h > p+0.04:
					*c.At(x, y) = *m.cvA.At(x, y)
				case h > p-0.02:
					cell := c.At(x, y)
					cell.Ch = in.scramble[int(ui.Hash(x, y, int(m.t*30))*float64(len(in.scramble)))]
					cell.FG = m.th.Accent.Scale(1.3)
				}
			}
		}
		return
	}
	m.drawIntroFrame(c)
}

func (m *Model) drawIntroFrame(c *ui.Canvas) {
	in := m.intro
	th := m.th
	t := m.t
	logo := in.logo
	lines := len(in.checks)
	block := logo.H + 3 + lines
	top := maxI(1, (c.H-block)/2)
	lx := (c.W - logo.W) / 2
	if logo.W > c.W-2 {
		// Too narrow for the big logo: plain text.
		c.TextCenter(ui.Rect{0, 0, c.W, c.H}, top+2, m.logoText(), th.Title, ui.Bold)
	} else {
		for cy, row := range logo.Rows {
			for cx, r := range row {
				if r == ' ' {
					continue
				}
				x, y := lx+cx, top+cy
				// Each cell "decrypts" at its own moment, sweeping left to right.
				reveal := 0.1 + 0.75*float64(cx)/float64(maxI(1, logo.W)) + 0.15*ui.Hash(cx, cy, 5)
				reveal *= introLogoEnd
				col := m.logoColor(cx, cy, logo.W)
				switch {
				case t >= reveal:
					// Drop shadow one cell down-right.
					if sh := c.At(x+1, y+1); sh != nil && sh.Ch == ' ' {
						sh.Ch, sh.FG = '░', th.Border
						if !m.g.Unicode && m.g.Shade[1] == '.' {
							sh.Ch = '.'
						}
					}
					c.PutA(x, y, r, col, ui.Bold)
				case t >= reveal-0.35:
					g := in.scramble[int(ui.Hash(cx, cy, int(t*24))*float64(len(in.scramble)))]
					c.Put(x, y, g, ui.Lerp(th.Faint, col, (t-(reveal-0.35))/0.35))
				}
			}
		}
	}
	// A scanline sweeping down once.
	if sy := int(t / 0.7 * float64(c.H)); t < 0.7 && sy < c.H {
		for x := 0; x < c.W; x++ {
			if cell := c.At(x, sy); cell != nil {
				cell.FG = th.Accent.Scale(1.2)
				if cell.Ch == ' ' && x%2 == 0 {
					cell.Ch = m.g.H
				}
			}
		}
	}
	sub := "server monitor · " + strings.ToLower(m.hostName())
	if t > 0.5 {
		c.TextCenter(ui.Rect{0, 0, c.W, c.H}, top+logo.H+1, sub, th.Dim, 0)
	}
	// Checklist.
	labelW := 10
	textW := minI(64, c.W-labelW-12)
	x0 := (c.W - (8 + labelW + textW)) / 2
	spin := []rune("|/-\\")
	if m.g.Braille {
		spin = []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")
	}
	for i, ch := range in.checks {
		if t < ch.at {
			continue
		}
		y := top + logo.H + 3 + i
		var tag string
		var tc ui.Color
		switch {
		case !ch.done:
			tag, tc = fmt.Sprintf("[ %c%c ]", spin[int(t*14+float64(i))%len(spin)], spin[int(t*14+float64(i)+3)%len(spin)]), th.Accent
		case ch.lv == lvOK:
			tag, tc = "[ OK ]", th.Good
		case ch.lv == lvInfo:
			tag, tc = "[INFO]", th.Accent
		case ch.lv == lvWarn:
			tag, tc = "[WARN]", th.Warn
		default:
			tag, tc = "[FAIL]", th.Crit
		}
		x := c.TextA(x0, y, tag, tc, ui.Bold)
		// Typewriter label.
		typed := int(math.Min(float64(len(ch.name)), (t-ch.at)*60))
		x = c.Text(x+2, y, ch.name[:typed], th.Text)
		if ch.done {
			dots := labelW - len(ch.name)
			for k := 0; k < dots; k++ {
				c.Put(x+k, y, m.g.Mid, th.Faint)
			}
			reveal := int(math.Min(float64(len([]rune(ch.text))), (t-ch.doneAt)*120))
			txt := string([]rune(ch.text)[:reveal])
			col := th.Dim
			if ch.lv >= lvWarn {
				col = tc
			}
			c.TextMax(x+dots+1, y, textW, txt, col, 0)
		}
	}
	if t > 1.2 {
		c.TextCenter(ui.Rect{0, 0, c.W, c.H}, minI(c.H-1, top+logo.H+4+lines+1), "press any key to skip", th.Faint, 0)
	}
}
