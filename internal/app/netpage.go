package app

import (
	"fmt"
	"math"
	"strings"
	"time"

	"larptop/internal/sys"
	"larptop/internal/ui"
)

func (m *Model) drawNet(c *ui.Canvas, r ui.Rect) {
	if !m.haveSnap {
		return
	}
	if r.W < 90 {
		rows := ui.Stack(r, minI(12, r.H/2), 0)
		m.panelWiFi(c, rows[0])
		rest := ui.Stack(rows[1], 0, 0)
		m.panelThroughput(c, rest[0])
		m.panelPeers(c, rest[1])
		return
	}
	cols := ui.Columns(r, 1, 1.15)
	left := ui.Stack(cols[0], 0, minI(9, r.H/3))
	m.panelWiFi(c, left[0])
	m.panelIfaces(c, left[1])
	right := ui.Stack(cols[1], 0, maxI(6, minI(r.H/2, len(m.ts.Peers)+5)))
	m.panelThroughput(c, right[0])
	m.panelPeers(c, right[1])
}

func signalWord(dbm int) string {
	switch {
	case dbm >= -55:
		return "excellent"
	case dbm >= -65:
		return "good"
	case dbm >= -72:
		return "fair"
	case dbm >= -80:
		return "weak"
	}
	return "very weak"
}

func (m *Model) panelWiFi(c *ui.Canvas, r ui.Rect) {
	s := m.snap
	th := m.th
	if !s.HasWiFi {
		in := m.panel(c, r, "WI-FI", "", th.Dim, lvOK)
		c.Text(in.X, in.Y, "no wireless interface", th.Dim)
		return
	}
	w := s.WiFi
	alert := lvOK
	right, rc := string(m.g.Dot)+" connected", th.Good
	if !w.Connected {
		alert, right, rc = lvCrit, "DISCONNECTED", th.Crit
	}
	in := m.panel(c, r, "WI-FI · "+w.Iface, right, rc, alert)
	if in.Empty() {
		return
	}
	y := in.Y
	line := func(parts ...seg) {
		if y < in.Bottom() {
			m.segs(c, in.X, y, in.Right(), parts...)
			y++
		}
	}
	if w.Connected {
		line(seg{w.SSID, th.Title, ui.Bold}, seg{"  ap " + w.BSSID, th.Dim, 0})
		gen := ""
		if w.Gen != "" {
			gen = " · wifi " + w.Gen
		}
		line(seg{fmt.Sprintf("%s GHz · channel %d · %d MHz%s", w.Band, w.Channel, w.FreqMHz, gen), th.Text, 0})
		if y < in.Bottom() {
			x := c.Text(in.X, y, "signal ", th.Dim)
			x = m.signalMeter(c, x, y, w.Quality)
			m.segs(c, x+1, y, in.Right(), seg{fmt.Sprintf("%d dBm", w.Signal), m.signalColor(w.Quality), ui.Bold},
				seg{fmt.Sprintf(" · %s · %d%%", signalWord(w.Signal), round(w.Quality)), th.Dim, 0})
			y++
		}
		line(seg{"link ", th.Dim, 0}, seg{fmt.Sprintf("%c %.0f Mb/s", m.g.Down, w.RxRate), th.Accent, 0}, seg{fmt.Sprintf("  %c %.0f Mb/s", m.g.Up, w.TxRate), th.Accent3, 0})
		ps := []seg{{"power save ", th.Dim, 0}}
		switch w.PowerSave {
		case "off":
			ps = append(ps, seg{"off " + string(m.g.Check), th.Good, 0}, seg{"  (good for a server)", th.Faint, 0})
		case "on":
			ps = append(ps, seg{"on", th.Warn, 0}, seg{"  (can add lag; see todo)", th.Faint, 0})
		default:
			ps = append(ps, seg{"?", th.Dim, 0})
		}
		line(ps...)
		if i, ok := s.Net.Get(w.Iface); ok && len(i.IPs) > 0 {
			line(seg{"ip ", th.Dim, 0}, seg{strings.Join(i.IPs, "  "), th.Text, 0})
		}
	} else {
		line(seg{"not connected to any network", th.Crit, ui.Bold})
	}
	// Signal history and recent wifi events share what's left.
	evs := m.eventsSince(sys.EvWiFi, 24*time.Hour)
	evRows := minI(len(evs), maxI(0, (in.Bottom()-y-3)/2))
	gh := in.Bottom() - y - evRows - 1
	if gh >= 2 {
		c.Text(in.X, y, "signal, last 10 min", th.Faint)
		y++
		per := 1
		if m.g.Braille {
			per = 2
		}
		n := (in.W - 4) * per
		k := maxI(1, 600/maxI(1, n))
		vals := Bucket(m.s.signal.Values(n*k), k)
		for i := range vals {
			vals[i] /= 100
		}
		ui.Graph(c, ui.Rect{in.X, y, in.W - 4, gh - 1}, vals, m.g, func(v float64) ui.Color {
			return ui.Grad([]ui.Color{th.Crit, th.Warn, th.Good}, 0.2+v*0.8)
		})
		m.graphAxis(c, in.Right()-3, y, gh-1, "100", "0")
		y += gh - 1
	}
	if evRows > 0 && y < in.Bottom() {
		c.Text(in.X, y, "events, 24h", th.Faint)
		y++
		for i := len(evs) - evRows; i < len(evs); i++ {
			if i < 0 || y >= in.Bottom() {
				continue
			}
			e := evs[i]
			col := th.Text
			switch {
			case strings.HasPrefix(e.Text, "lost"):
				col = th.Crit
			case strings.HasPrefix(e.Text, "switched"), strings.HasPrefix(e.Text, "reconnected"):
				col = th.Warn
			}
			m.segs(c, in.X, y, in.Right(), seg{fmtWhen(e.T, m.now, m.loc) + "  ", th.Dim, 0}, seg{e.Text, col, 0})
			y++
		}
	}
}

func (m *Model) panelThroughput(c *ui.Canvas, r ui.Rect) {
	main, _ := m.mainIface()
	in := m.panel(c, r, "TRAFFIC · "+main.Name, fmt.Sprintf("since boot %c%s %c%s", m.g.Down, fmtU(main.RxTotal), m.g.Up, fmtU(main.TxTotal)), m.th.Dim, lvOK)
	if in.Empty() {
		return
	}
	ts, hasTS := m.snap.Net.Tailscale()
	tsRows := 0
	if hasTS && in.H >= 10 {
		tsRows = maxI(2, in.H/4)
	}
	mainRows := in.H - tsRows
	half := mainRows / 2
	m.bigNetGraph(c, ui.Rect{in.X, in.Y, in.W, half}, m.s.rx, true, "download")
	m.bigNetGraph(c, ui.Rect{in.X, in.Y + half, in.W, mainRows - half}, m.s.tx, false, "upload")
	if tsRows > 0 {
		y := in.Y + mainRows
		c.Text(in.X, y, fmt.Sprintf("tailscale0 · since boot %c%s %c%s", m.g.Down, fmtU(ts.RxTotal), m.g.Up, fmtU(ts.TxTotal)), m.th.Faint)
		h := tsRows - 1
		if h >= 2 {
			cols := ui.Columns(ui.Rect{in.X, y + 1, in.W, h}, 1, 1)
			m.netGraph(c, ui.Rect{cols[0].X, cols[0].Y, cols[0].W - 1, h}, m.s.tsRx, true)
			m.netGraph(c, ui.Rect{cols[1].X + 1, cols[1].Y, cols[1].W - 1, h}, m.s.tsTx, false)
		} else if h == 1 {
			m.netGraph(c, ui.Rect{in.X, y + 1, in.W, 1}, m.s.tsRx, true)
		}
	}
}

func (m *Model) bigNetGraph(c *ui.Canvas, r ui.Rect, s *Series, down bool, label string) {
	if r.H < 1 {
		return
	}
	arrow, stops, col := m.g.Down, m.th.Down, m.th.Accent
	if !down {
		arrow, stops, col = m.g.Up, m.th.Up, m.th.Accent3
	}
	per := 1
	if m.g.Braille {
		per = 2
	}
	gw := r.W - 14
	peak := math.Max(s.Max(gw*per), 16*1024)
	c.TextA(r.X, r.Y, fmt.Sprintf("%c %s", arrow, label), col, ui.Bold)
	if r.H >= 2 {
		c.TextA(r.X, r.Y+1, fmtRate(s.Last()), m.th.Text, ui.Bold)
	}
	if r.H >= 3 {
		c.Text(r.X, r.Y+2, "peak "+fmtBytes(peak), m.th.Faint)
	}
	if gw < 4 {
		return
	}
	g := ui.Rect{r.X + 13, r.Y, gw, r.H}
	if r.H == 1 {
		ui.Spark(c, g.X, g.Y, gw, s.Scaled(gw, peak), m.g, func(v float64) ui.Color { return ui.Grad(stops, 0.3+0.7*v) })
		return
	}
	m.timeGraph(c, g, s, peak, stops)
	c.TextRight(r.Right(), r.Y, fmtRate(peak), m.th.Faint, 0)
}

func (m *Model) panelIfaces(c *ui.Canvas, r ui.Rect) {
	in := m.panel(c, r, "INTERFACES", "", m.th.Dim, lvOK)
	y := in.Y
	for _, i := range m.snap.Net.Ifaces {
		if y >= in.Bottom() {
			break
		}
		if i.Kind == "loopback" {
			continue
		}
		dot, dc := m.g.Dot, m.th.Good
		if !i.Up {
			dot, dc = m.g.Ring, m.th.Faint
		}
		ip := strings.Join(i.IPs, " ")
		if ip == "" {
			ip = "no address"
		}
		m.segs(c, in.X, y, in.Right(), seg{string(dot) + " ", dc, 0}, seg{fmt.Sprintf("%-11s", i.Name), m.th.Text, ui.Bold},
			seg{fmt.Sprintf("%-9s ", i.Kind), m.th.Dim, 0}, seg{ip, m.th.Accent2, 0})
		y++
	}
}

// panelPeers lists tailnet devices with an animated link: dots flow along
// it while traffic moves.
func (m *Model) panelPeers(c *ui.Canvas, r ui.Rect) {
	ts := m.ts
	right, rc, alert := "", m.th.Dim, lvOK
	switch {
	case !m.haveTS:
	case !ts.Installed:
		right = "not installed"
	case ts.Up():
		right, rc = fmt.Sprintf("%s up · relay %s", string(m.g.Dot), ts.Self.Relay), m.th.Good
	default:
		right, rc, alert = "DOWN · "+ts.State, m.th.Crit, lvCrit
	}
	in := m.panel(c, r, "TAILNET", right, rc, alert)
	if in.Empty() || !m.haveTS || !ts.Installed {
		return
	}
	y := in.Y
	me := ts.Self.Name
	if len(ts.Self.IPs) > 0 {
		m.segs(c, in.X, y, in.Right(), seg{me, m.th.Title, ui.Bold}, seg{"  " + ts.Self.IPs[0], m.th.Accent, 0}, seg{"  " + ts.DNSSuffix, m.th.Faint, 0})
		y++
	}
	if len(ts.Peers) == 0 && y < in.Bottom() {
		c.Text(in.X, y, "no other devices on the tailnet", m.th.Dim)
		return
	}
	nameW := 4
	for _, p := range ts.Peers {
		nameW = maxI(nameW, ui.Width(p.Name))
	}
	nameW = minI(nameW, in.W/3)
	linkW := maxI(6, minI(18, in.W-nameW-34))
	for i, p := range ts.Peers {
		if y >= in.Bottom() {
			break
		}
		branch := m.g.TeeL
		if i == len(ts.Peers)-1 {
			branch = m.g.BL
		}
		x := in.X
		c.Put(x, y, branch, m.th.Border)
		x++
		// The link.
		active := p.Online && (p.RxBps > 20 || p.TxBps > 20 || p.Active)
		for k := 0; k < linkW; k++ {
			ch, col := m.g.H, m.th.Faint
			if !p.Online {
				ch = ' '
				if k%2 == 0 {
					ch = m.g.Mid
				}
			} else if active && m.ambient() {
				speed := 6 + math.Min(20, math.Log1p((p.RxBps+p.TxBps)/1024)*3)
				pos := math.Mod(m.t*speed, float64(linkW))
				if d := math.Abs(float64(k) - pos); d < 1 || math.Abs(float64(k)-math.Mod(pos+float64(linkW)/2, float64(linkW))) < 1 {
					ch, col = m.g.Bullet, m.th.Accent
				} else {
					col = m.th.Border
				}
			} else {
				col = m.th.Border
			}
			c.Put(x+k, y, ch, col)
		}
		x += linkW
		dot, dc := m.g.Ring, m.th.Faint
		if p.Online {
			dot, dc = m.g.Dot, m.th.Good
		}
		x = c.Text(x, y, " "+string(dot)+" ", dc)
		x = c.TextMax(x, y, nameW, p.Name, m.th.Text, ui.Bold)
		x = c.Text(maxI(x, in.X+1+linkW+3+nameW)+1, y, fmt.Sprintf("%-8s", strings.ToLower(p.OS)), m.th.Dim)
		var st []seg
		switch {
		case p.Online && p.Direct:
			st = append(st, seg{"direct", m.th.Good, 0}, seg{" " + p.CurAddr, m.th.Faint, 0})
		case p.Online:
			st = append(st, seg{"relay " + p.Relay, m.th.Warn, 0})
		default:
			st = append(st, seg{"offline · seen " + fmtAgo(p.LastSeen, m.now), m.th.Faint, 0})
		}
		if p.Online {
			st = append(st, seg{fmt.Sprintf("  %c%s %c%s", m.g.Down, fmtRate(p.RxBps), m.g.Up, fmtRate(p.TxBps)), m.th.Accent, 0})
		}
		m.segs(c, x+1, y, in.Right(), st...)
		y++
	}
	if len(ts.Health) > 0 && y < in.Bottom() {
		c.TextMax(in.X, y, in.W, string(m.g.Warn)+" "+ts.Health[0], m.th.Warn, 0)
	}
}
