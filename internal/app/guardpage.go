package app

import (
	"fmt"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"larptop/internal/sys"
	"larptop/internal/ui"
)

func (m *Model) drawGuard(c *ui.Canvas, r ui.Rect) {
	if !m.haveSnap {
		return
	}
	if r.W < 100 {
		rows := ui.Stack(r, r.H*30/100, r.H*25/100, r.H*20/100, 0)
		m.panelFirewall(c, rows[0])
		m.panelSSH(c, rows[1])
		m.panelPorts(c, rows[2])
		m.panelSystem(c, rows[3])
		return
	}
	cols := ui.Columns(r, 1, 1)
	ports := minI(len(m.guard.Listeners)+3, r.H*35/100)
	left := ui.Stack(cols[0], 0, maxI(5, ports))
	m.panelFirewall(c, left[0])
	m.panelPorts(c, left[1])
	right := ui.Stack(cols[1], r.H*42/100, 0)
	m.panelSSH(c, right[0])
	m.panelSystem(c, right[1])
}

type fwSource struct {
	what    string
	ip      string
	n       int
	aimed   int
	last    time.Time
	port    int
	proto   string
	scanned map[int]bool
}

func (m *Model) panelFirewall(c *ui.Canvas, r ui.Rect) {
	th := m.th
	g := m.guard
	right, rc := "UFW ?", th.Dim
	alert := lvOK
	switch g.UFW {
	case "on":
		right, rc = "UFW "+string(m.g.Dot)+" on", th.Good
	case "off":
		right, rc, alert = "UFW OFF", th.Crit, lvWarn
	case "missing":
		right = "no UFW"
	}
	in := m.panel(c, r, "FIREWALL", right, rc, alert)
	if in.Empty() {
		return
	}
	if !m.haveJ || !m.jstat.OK {
		why := "reading the journal…"
		if m.haveJ {
			why = m.jstat.Err
		}
		c.TextMax(in.X, in.Y, in.W, why, th.Dim, 0)
		return
	}
	aimed1, noise1 := m.fwCounts(time.Hour)
	aimed24, noise24 := m.fwCounts(24 * time.Hour)
	y := in.Y
	m.segs(c, in.X, y, in.Right(), seg{"blocked 1h ", th.Dim, 0}, seg{fmt.Sprint(aimed1), m.countColor(aimed1), ui.Bold}, seg{" aimed at you", th.Text, 0},
		seg{fmt.Sprintf(" + %d noise", noise1), th.Dim, 0}, seg{fmt.Sprintf("   24h %d + %d", aimed24, noise24), th.Faint, 0})
	y++
	// The last hour, one cell per minute: red for aimed, dim for noise.
	if in.H >= 6 {
		w := minI(in.W-10, 60)
		var aimed, noise [60]int
		for _, e := range m.eventsSince(sys.EvFirewall, time.Hour) {
			i := 59 - int(m.now.Sub(e.T).Minutes())
			if i < 0 || i > 59 {
				continue
			}
			if e.Noise {
				noise[i]++
			} else {
				aimed[i]++
			}
		}
		x := c.Text(in.X, y, "1h ", th.Faint)
		for i := 0; i < w; i++ {
			j := 60 - w + i
			switch {
			case aimed[j] > 0:
				c.PutA(x+i, y, m.g.Dot, th.Crit, ui.Bold)
			case noise[j] > 0:
				c.Put(x+i, y, m.g.Bullet, th.Faint)
			default:
				c.Put(x+i, y, m.g.Mid, th.Border)
			}
		}
		c.Text(x+w+1, y, "now", th.Faint)
		y++
		// 24 hours, one cell per hour.
		var hours [24]int
		var hoursAimed [24]int
		for _, e := range m.eventsSince(sys.EvFirewall, 24*time.Hour) {
			i := 23 - int(m.now.Sub(e.T).Hours())
			if i >= 0 && i < 24 {
				hours[i]++
				if !e.Noise {
					hoursAimed[i]++
				}
			}
		}
		peak := 1
		for _, n := range hours {
			peak = maxI(peak, n)
		}
		x = c.Text(in.X, y, "24h", th.Faint) + 1
		for i, n := range hours {
			v := float64(n) / float64(peak)
			col := th.Dim
			if hoursAimed[i] > 0 {
				col = th.Crit
			}
			ch := m.g.Mid
			if n > 0 {
				if m.g.Low8 != nil {
					ch = m.g.Low8[clampInt(int(v*7.99), 0, 7)]
				} else {
					ch = m.g.Shade[clampInt(1+int(v*float64(len(m.g.Shade)-2)), 1, len(m.g.Shade)-1)]
				}
			}
			c.Put(x+i, y, ch, col)
		}
		c.Text(x+25, y, "per hour", th.Faint)
		y++
	}
	// Who's knocking.
	srcs := map[string]*fwSource{}
	for _, e := range m.eventsSince(sys.EvFirewall, 24*time.Hour) {
		s, ok := srcs[e.Src]
		if !ok {
			s = &fwSource{ip: e.Src, scanned: map[int]bool{}}
			srcs[e.Src] = s
		}
		s.n++
		if !e.Noise {
			s.aimed++
		}
		s.last, s.port, s.proto = e.T, e.DPort, e.Proto
		if e.Noise {
			s.what = sys.NoiseWhat(e)
		}
		if e.DPort > 0 {
			s.scanned[e.DPort] = true
		}
	}
	list := make([]*fwSource, 0, len(srcs))
	for _, s := range srcs {
		list = append(list, s)
	}
	sort.Slice(list, func(i, j int) bool {
		if (list[i].aimed > 0) != (list[j].aimed > 0) {
			return list[i].aimed > 0
		}
		return list[i].n > list[j].n
	})
	if y < in.Bottom() {
		c.Text(in.X, y, "who's knocking (24h)", th.Faint)
		y++
	}
	for _, s := range list {
		if y >= in.Bottom()-3 {
			break
		}
		kind, kc := "noise", th.Dim
		if s.aimed > 0 {
			kind, kc = "AIMED", th.Crit
		}
		what := s.proto
		if s.port > 0 {
			what = fmt.Sprintf("%s :%d", s.proto, s.port)
		}
		if s.aimed == 0 {
			what = s.what
		}
		if len(s.scanned) > 3 {
			what = fmt.Sprintf("%d ports, a scan?", len(s.scanned))
			kc = th.Crit
		}
		m.segs(c, in.X, y, in.Right(), seg{fmt.Sprintf("%-16s", s.ip), th.Text, 0}, seg{fmt.Sprintf("%5d× ", s.n), th.Accent2, 0},
			seg{fmt.Sprintf("%-6s ", kind), kc, ui.Bold}, seg{fmt.Sprintf("%-26s", what), th.Dim, 0}, seg{fmtAgo(s.last, m.now), th.Faint, 0})
		y++
	}
	if len(list) == 0 && y < in.Bottom() {
		c.Text(in.X, y, "nobody, all quiet", th.Good)
		y++
	}
	if aimed24 == 0 && y < in.Bottom()-1 {
		y++
		m.segs(c, in.X, y, in.Right(), seg{string(m.g.Check) + " ", th.Good, ui.Bold}, seg{"nothing aimed at you in 24h. ", th.Good, 0},
			seg{"The noise is normal network chatter; UFW drops it.", th.Dim, 0})
		y++
	}
	// Live feed of the latest blocks; new ones flash in.
	if in.Bottom()-y >= 3 {
		y++
		c.Text(in.X, y, "live feed", th.Faint)
		y++
		for _, e := range m.recentBlocks(in.Bottom() - y) {
			age := m.now.Sub(e.T).Seconds()
			col := th.Dim
			if !e.Noise {
				col = th.Crit
			}
			if age < 6 && m.ambient() {
				col = ui.Lerp(th.Accent.Scale(1.4), col, age/6)
			}
			port := ""
			if e.DPort > 0 {
				port = fmt.Sprintf(":%d", e.DPort)
			}
			why := "AIMED AT YOU"
			if e.Noise {
				why = sys.NoiseWhat(e)
			}
			m.segs(c, in.X, y, in.Right(), seg{e.T.In(m.loc).Format("15:04:05") + " ", th.Faint, 0}, seg{fmt.Sprintf("%-15s", e.Src), col, 0},
				seg{fmt.Sprintf(" %c %-16s", m.g.Right, e.Dst+port), th.Dim, 0}, seg{fmt.Sprintf("%-5s ", e.Proto), th.Dim, 0}, seg{why, col, 0})
			y++
		}
	}
}

// recentBlocks returns the newest firewall events, newest first.
func (m *Model) recentBlocks(n int) []sys.Event {
	var out []sys.Event
	for i := len(m.events) - 1; i >= 0 && len(out) < n; i-- {
		if e := m.events[i]; e.Kind == sys.EvFirewall {
			out = append(out, e)
		}
	}
	return out
}

func (m *Model) countColor(n int) ui.Color {
	if n > 0 {
		return m.th.Warn
	}
	return m.th.Good
}

func maxF(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func (m *Model) panelSSH(c *ui.Canvas, r ui.Rect) {
	th := m.th
	g := m.guard
	pw, known := g.SSHPassword()
	right, rc, alert := "", th.Dim, lvOK
	switch {
	case known && pw:
		right, rc, alert = "passwords allowed "+string(m.g.Warn), th.Warn, lvWarn
	case known:
		right, rc = "keys only "+string(m.g.Check), th.Good
	}
	in := m.panel(c, r, "SSH & SUDO", right, rc, alert)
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
	if known {
		line(seg{"sshd accepts ", th.Dim, 0}, seg{strings.Join(g.SSHMethods, ", "), th.Text, 0})
		if pw {
			line(seg{string(m.g.Right) + " you already log in with a key, so passwords can go:", th.Accent2, 0})
			line(seg{"  PasswordAuthentication no", th.Accent, ui.Bold}, seg{" in sshd_config.d/50-cloud-init.conf", th.Dim, 0})
			line(seg{"  then: sudo systemctl restart ssh", th.Dim, 0})
		}
	}
	if len(g.Sessions) == 0 {
		line(seg{"nobody logged in", th.Dim, 0})
	}
	for _, s := range g.Sessions {
		from := s.From
		if from == "" {
			from = "the console"
		}
		line(seg{string(m.g.Dot) + " ", th.Good, 0}, seg{s.User, th.Text, ui.Bold}, seg{" on " + s.TTY + " from " + from, th.Dim, 0}, seg{" since " + fmtWhen(s.Since, m.now, m.loc), th.Faint, 0})
	}
	logins := m.eventsSince(sys.EvSSHLogin, 24*time.Hour)
	fails := m.eventsSince(sys.EvSSHFail, 24*time.Hour)
	failCol := th.Good
	if len(fails) > 0 {
		failCol = th.Warn
	}
	line(seg{"24h: ", th.Dim, 0}, seg{plural(len(logins), "login", "logins"), th.Text, 0}, seg{" · ", th.Faint, 0}, seg{plural(len(fails), "failed attempt", "failed attempts"), failCol, 0})
	type row struct {
		t    time.Time
		segs []seg
	}
	var rows []row
	for _, e := range logins {
		rows = append(rows, row{e.T, []seg{{string(m.g.Check) + " ", th.Good, 0}, {e.User, th.Text, 0}, {" from " + e.From + " (" + e.Method + ")", th.Dim, 0}}})
	}
	for _, e := range fails {
		rows = append(rows, row{e.T, []seg{{string(m.g.Cross) + " ", th.Crit, 0}, {e.Text, th.Warn, 0}}})
	}
	for _, e := range m.eventsSince(sys.EvSudo, 24*time.Hour) {
		cmd := e.Text
		if i := strings.LastIndexByte(strings.Fields(cmd + " ")[0], '/'); i >= 0 {
			cmd = cmd[i+1:]
		}
		rows = append(rows, row{e.T, []seg{{"# ", th.Accent3, ui.Bold}, {e.User + " ", th.Text, 0}, {"sudo " + cmd, th.Dim, 0}}})
	}
	for _, e := range m.eventsSince(sys.EvSudoFail, 24*time.Hour) {
		rows = append(rows, row{e.T, []seg{{string(m.g.Cross) + " ", th.Crit, 0}, {e.User + " sudo: " + e.Text, th.Warn, 0}}})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].t.After(rows[j].t) })
	if len(rows) == 0 {
		line(seg{"no ssh or sudo activity in 24h", th.Faint, 0})
	}
	for _, rw := range rows {
		if y >= in.Bottom() {
			break
		}
		x := c.Text(in.X, y, fmt.Sprintf("%-10s", fmtWhen(rw.t, m.now, m.loc)), th.Faint)
		m.segs(c, x+1, y, in.Right(), rw.segs...)
		y++
	}
}

func (m *Model) panelPorts(c *ui.Canvas, r ui.Rect) {
	th := m.th
	np := m.newPorts()
	right, rc, alert := "nothing new "+string(m.g.Check), th.Good, lvOK
	if len(np) > 0 {
		right, rc, alert = fmt.Sprintf("%d NEW · p = expected", len(np)), th.Warn, lvWarn
	}
	in := m.panel(c, r, "LISTENING PORTS", right, rc, alert)
	if in.Empty() {
		return
	}
	y := in.Y
	for _, l := range m.guard.Listeners {
		if y >= in.Bottom() {
			break
		}
		scopeCol := th.Dim
		switch {
		case l.Label == "dhcp":
			// The DHCP client has to listen on the LAN; that's fine.
		case l.Scope == "all":
			scopeCol = th.Warn
		case l.Scope == "lan" || l.Scope == "public":
			scopeCol = th.Crit
		case l.Scope == "tailnet":
			scopeCol = th.Accent
		}
		scope := l.Scope
		switch l.Scope {
		case "all":
			scope = "all interfaces"
		case "lan":
			scope = "office lan"
		case "loopback":
			scope = "this box only"
		}
		addr := l.Addr
		if l.Both {
			addr += " (v4+v6)"
		}
		mark, mc := " ", th.Dim
		if !m.knownPort(l) {
			mark, mc = "NEW", th.Warn
		}
		label := l.Label
		switch label {
		case "":
			label = "?"
		case "dhcp":
			label = "dhcp client"
		}
		m.segs(c, in.X, y, in.Right(), seg{fmt.Sprintf("%-4s", mark), mc, ui.Bold}, seg{fmt.Sprintf("%5d/%-4s", l.Port, l.Proto), th.Text, ui.Bold},
			seg{fmt.Sprintf("%-18s", label), th.Accent2, 0}, seg{fmt.Sprintf("%-16s", scope), scopeCol, 0}, seg{addr, th.Faint, 0})
		y++
	}
	if y < in.Bottom() && m.haveGuard && m.guard.UFW == "on" {
		c.TextMax(in.X, y, in.W, "UFW only lets the tailnet in, so 'all interfaces' means tailnet only", th.Faint, 0)
	}
}

func (m *Model) panelSystem(c *ui.Canvas, r ui.Rect) {
	th := m.th
	g := m.guard
	in := m.panel(c, r, "SYSTEM", "", th.Dim, lvOK)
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
	u := g.Updates
	switch {
	case !u.Known:
		line(seg{"updates unknown", th.Dim, 0})
	case u.Total == 0:
		line(seg{"updates ", th.Dim, 0}, seg{"all installed " + string(m.g.Check), th.Good, 0})
	default:
		col := th.Text
		if u.Security > 0 {
			col = th.Warn
		}
		line(seg{"updates ", th.Dim, 0}, seg{fmt.Sprintf("%d waiting", u.Total), col, ui.Bold}, seg{fmt.Sprintf(", %d security", u.Security), col, 0},
			seg{"  [u] install", th.Accent, ui.Bold}, seg{"  checked " + fmtAgo(u.Checked, m.now), th.Faint, 0})
	}
	if !g.AutoUpgrade.Last.IsZero() {
		parts := []seg{{"auto-updates ", th.Dim, 0}, {"last ran " + fmtWhen(g.AutoUpgrade.Last, m.now, m.loc), th.Text, 0}}
		if sm := g.AutoUpgrade.Summary; sm != "" && sm != "ran" {
			parts = append(parts, seg{" · " + sm, th.Dim, 0})
		}
		line(parts...)
	}
	if u.RebootRequired {
		pk := ""
		if len(u.RebootPkgs) > 0 {
			pk = " for " + strings.Join(u.RebootPkgs, ", ")
		}
		line(seg{"reboot needed" + pk, th.Warn, ui.Bold})
	}
	if len(g.Failed) > 0 {
		var names []string
		for _, f := range g.Failed {
			names = append(names, f.Name)
		}
		line(seg{string(m.g.Cross) + " failed: ", th.Crit, ui.Bold}, seg{strings.Join(names, ", "), th.Warn, 0}, seg{"  [f] restart", th.Accent, ui.Bold})
	}
	if len(g.Services) > 0 && y < in.Bottom() {
		x := in.X
		for _, s := range g.Services {
			name := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(s.Name, ".service"), ".socket"), ".timer")
			name = strings.TrimPrefix(name, "systemd-")
			w := ui.Width(name) + 3
			if x+w > in.Right() {
				y++
				x = in.X
				if y >= in.Bottom() {
					break
				}
			}
			dc := th.Good
			if s.Active != "active" {
				dc = th.Crit
			}
			x = c.Text(x, y, string(m.g.Dot), dc)
			x = c.Text(x+1, y, name, th.Dim) + 1
		}
		y++
	}
	oom := m.eventsSince(sys.EvOOM, 7*24*time.Hour)
	for _, e := range oom {
		line(seg{string(m.g.Warn) + " " + fmtWhen(e.T, m.now, m.loc) + " ", th.Warn, 0}, seg{e.Text, th.Text, 0})
	}
	if len(g.Boots) > 0 && y < in.Bottom() {
		c.Text(in.X, y, "boots", th.Faint)
		y++
		for _, b := range g.Boots {
			if y >= in.Bottom() {
				break
			}
			if b.Index == 0 {
				line(seg{string(m.g.Dot) + " ", th.Good, 0}, seg{fmt.Sprintf("%-8s", "now"), th.Text, ui.Bold}, seg{"up since " + fmtWhen(b.First, m.now, m.loc), th.Text, 0}, seg{" (" + fmtDur(m.now.Sub(b.First)) + ")", th.Dim, 0})
				continue
			}
			col := th.Dim
			if !b.Clean {
				col = th.Crit
			} else if b.End == "battery ran out" {
				col = th.Warn
			}
			line(seg{string(m.g.Mid) + " ", th.Faint, 0}, seg{fmt.Sprintf("%-8s", fmtDur(b.Last.Sub(b.First))), th.Dim, 0},
				seg{fmtWhen(b.First, m.now, m.loc) + " " + string(m.g.Right) + " " + fmtWhen(b.Last, m.now, m.loc), th.Faint, 0}, seg{"  " + b.End, col, 0})
		}
	}
}

// guardKey handles u/p/f, which work from any page.
func (m *Model) fixKey(key string) (bool, tea.Cmd) {
	switch key {
	case "u":
		if !m.haveGuard || m.guard.Updates.Total == 0 {
			m.flash("no updates waiting")
			return true, nil
		}
		m.openModal(newRunModal("Install updates?",
			[]string{fmt.Sprintf("%d updates are waiting (%d security).", m.guard.Updates.Total, m.guard.Updates.Security),
				"This runs: sudo apt full-upgrade", "It asks for your password, then larptop comes back."},
			"sudo apt update && sudo apt full-upgrade"))
		return true, nil
	case "p":
		if m.page != PageGuard {
			return false, nil
		}
		if len(m.newPorts()) == 0 {
			m.flash("no new ports")
		} else {
			m.acceptPorts()
		}
		return true, nil
	case "f":
		if m.page != PageGuard || len(m.guard.Failed) == 0 {
			return false, nil
		}
		var names []string
		for _, f := range m.guard.Failed {
			names = append(names, f.Name)
		}
		m.openModal(newRunModal("Restart failed services?", []string{strings.Join(names, ", ")},
			"sudo systemctl restart "+strings.Join(names, " ")))
		return true, nil
	}
	return false, nil
}
