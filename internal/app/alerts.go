package app

import (
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"larptop/internal/sys"
)

type toast struct {
	key     string
	lv      level
	title   string
	body    string
	born    float64
	ttl     float64
	leaving bool
	leftAt  float64
}

type alertTracker struct {
	active   map[string]bool
	lastFire map[string]float64
}

func (a *alertTracker) init() {
	a.active = map[string]bool{}
	a.lastFire = map[string]float64{}
}

func (m *Model) pushToast(lv level, title, body, key string) {
	for _, t := range m.toasts {
		if t.key == key && key != "" && !t.leaving {
			t.title, t.body = title, body
			return
		}
	}
	ttl := 7.0
	switch lv {
	case lvCrit:
		ttl = 25
	case lvWarn:
		ttl = 12
	case lvOK:
		ttl = 5
	}
	m.toasts = append(m.toasts, &toast{key: key, lv: lv, title: title, body: body, born: m.t, ttl: ttl})
	if len(m.toasts) > 5 {
		m.toasts = m.toasts[len(m.toasts)-5:]
	}
}

func (m *Model) dismissToasts() {
	for _, t := range m.toasts {
		if !t.leaving {
			t.leaving, t.leftAt = true, m.t
		}
	}
}

func (m *Model) dismissToast(key string) {
	for _, t := range m.toasts {
		if t.key == key && !t.leaving {
			t.leaving, t.leftAt = true, m.t
		}
	}
}

func (m *Model) stepToasts() {
	keep := m.toasts[:0]
	for _, t := range m.toasts {
		if !t.leaving && m.t-t.born > t.ttl {
			t.leaving, t.leftAt = true, m.t
		}
		if t.leaving && m.t-t.leftAt > 0.35 {
			continue
		}
		keep = append(keep, t)
	}
	m.toasts = keep
}

// critBanner is the one-line alarm shown under the header while something
// critical is going on.
func (m *Model) critBanner() string {
	if !m.haveSnap {
		return ""
	}
	p := m.snap.Power
	switch {
	case m.alerts.active["ac"]:
		s := "CHARGER UNPLUGGED · on battery " + fmtPct(p.Pct)
		if p.TimeLeft > 0 {
			s += " · ~" + fmtDur(p.TimeLeft) + " left"
		}
		return s
	case m.alerts.active["ts"]:
		return "TAILSCALE IS DOWN · you can't get in remotely"
	case m.alerts.active["wifi"]:
		return "WI-FI DISCONNECTED · the server is offline"
	case m.alerts.active["temp-crit"]:
		return fmt.Sprintf("CPU AT %.0f°C · throttling", m.snap.Temps.CPU)
	case m.alerts.active["ram-crit"]:
		return "RAM ALMOST FULL · " + fmtPct(m.snap.Mem.UsedPct)
	case m.alerts.active["disk-crit"]:
		return "DISK ALMOST FULL · " + fmtPct(m.snap.Disk.Pct)
	}
	return ""
}

// checkAlerts compares the current state with what we last alerted on and
// pops a toast when something starts or stops being wrong.
func (m *Model) checkAlerts() tea.Cmd {
	if !m.haveSnap {
		return nil
	}
	bell := false
	cond := func(key string, on bool, lv level, title, body, resolved string) {
		was := m.alerts.active[key]
		switch {
		case on && !was:
			m.alerts.active[key] = true
			m.pushToast(lv, title, body, key)
			if lv == lvCrit {
				bell = true
				m.mascot.react(m, title, lv, 6)
			}
		case !on && was:
			delete(m.alerts.active, key)
			m.dismissToast(key)
			if resolved != "" {
				m.pushToast(lvOK, resolved, "", key+".ok")
			}
		}
	}
	// Hysteresis: once on, a numeric alert needs to drop a bit to clear.
	above := func(key string, v, on, off float64) bool {
		if m.alerts.active[key] {
			return v >= off
		}
		return v >= on
	}
	s := m.snap
	p := s.Power
	cond("ac", p.HasAC && !p.ACOnline, lvCrit, "Charger unplugged", "running on battery: "+fmtPct(p.Pct), "Charger is back")
	cond("batlow", p.HasBattery && p.Discharging() && p.Pct < 20, lvCrit, "Battery low", fmtPct(p.Pct)+" left", "")
	if s.HasWiFi {
		cond("wifi", !s.WiFi.Connected, lvCrit, "Wi-Fi disconnected", "no network at all", "Wi-Fi is back")
		cond("wifi-weak", s.WiFi.Connected && s.WiFi.Signal < -78, lvWarn, "Weak Wi-Fi", fmt.Sprintf("%d dBm", s.WiFi.Signal), "")
	}
	if m.haveTS && m.ts.Installed {
		cond("ts", !m.ts.Up(), lvCrit, "Tailscale down", "remote access is cut", "Tailscale is back")
	}
	cond("temp-crit", above("temp-crit", s.Temps.CPU, 95, 90), lvCrit, "CPU very hot", fmt.Sprintf("%.0f°C", s.Temps.CPU), "")
	cond("temp", above("temp", s.Temps.CPU, 85, 80), lvWarn, "CPU running hot", fmt.Sprintf("%.0f°C", s.Temps.CPU), "CPU cooled down")
	cond("ram-crit", above("ram-crit", s.Mem.UsedPct, 95, 92), lvCrit, "RAM almost full", fmtPct(s.Mem.UsedPct)+" used", "")
	cond("ram", above("ram", s.Mem.UsedPct, 88, 84), lvWarn, "RAM getting full", fmtPct(s.Mem.UsedPct)+" used", "")
	cond("disk-crit", above("disk-crit", s.Disk.Pct, 96, 94), lvCrit, "Disk almost full", fmtPct(s.Disk.Pct), "")
	cond("disk", above("disk", s.Disk.Pct, 90, 88), lvWarn, "Disk getting full", fmtPct(s.Disk.Pct), "")
	if m.haveGuard {
		for _, f := range m.guard.Failed {
			cond("failed:"+f.Name, true, lvWarn, "Service failed", f.Name, "")
		}
		for k := range m.alerts.active {
			if len(k) > 7 && k[:7] == "failed:" {
				still := false
				for _, f := range m.guard.Failed {
					if "failed:"+f.Name == k {
						still = true
					}
				}
				cond(k, still, lvWarn, "", "", k[7:]+" recovered")
			}
		}
		open := map[string]bool{}
		for _, l := range m.newPorts() {
			open["port:"+l.Key()] = true
			cond("port:"+l.Key(), true, lvWarn, "New open port", fmt.Sprintf("%d/%s on %s", l.Port, l.Proto, l.Scope), "")
		}
		for k := range m.alerts.active {
			if strings.HasPrefix(k, "port:") && !open[k] {
				cond(k, false, lvWarn, "", "", "")
			}
		}
		cond("reboot", m.guard.Updates.RebootRequired, lvInfo, "Reboot needed", "to finish installing updates", "")
	}
	if bell && m.cfg.BellOn() && !m.opts.NoBell && m.intro == nil {
		return tea.Raw("\a")
	}
	return nil
}

// liveEvent reacts to something that just happened in the journal.
func (m *Model) liveEvent(e sys.Event) tea.Cmd {
	limited := func(key string, secs float64) bool {
		if last, ok := m.alerts.lastFire[key]; ok && m.t-last < secs {
			return true
		}
		m.alerts.lastFire[key] = m.t
		return false
	}
	switch e.Kind {
	case sys.EvSSHLogin:
		m.pushToast(lvInfo, "SSH login", e.User+" from "+e.From+" ("+e.Method+")", "")
		m.mascot.react(m, "hi "+e.User+"!", lvInfo, 5)
	case sys.EvSSHFail:
		if !limited("sshfail", 30) {
			m.pushToast(lvWarn, "Failed SSH login", e.Text, "sshfail")
			m.mascot.react(m, "who's that?", lvWarn, 5)
		}
	case sys.EvSudoFail:
		m.pushToast(lvWarn, "Wrong sudo password", e.User+": "+e.Text, "")
	case sys.EvOOM:
		m.pushToast(lvCrit, "Out of memory", e.Text, "")
		m.mascot.react(m, "something got killed!", lvCrit, 6)
		if m.cfg.BellOn() && !m.opts.NoBell {
			return tea.Raw("\a")
		}
	case sys.EvWiFi:
		if !limited("wifi:"+e.Text, 20) {
			m.pushToast(lvInfo, "Wi-Fi "+e.Text, "", "")
		}
	case sys.EvFirewall:
		if !e.Noise {
			m.mascot.react(m, "blocked "+e.Src+"!", lvWarn, 4)
			if !limited("fw", 60) {
				body := e.Src + " tried " + e.Proto
				if e.DPort > 0 {
					body += " port " + strconv.Itoa(e.DPort)
				}
				m.pushToast(lvInfo, "Firewall blocked", body, "fw")
			}
		}
	}
	return nil
}
