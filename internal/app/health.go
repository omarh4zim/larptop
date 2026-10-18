package app

import (
	"fmt"
	"strings"
	"time"

	"larptop/internal/sys"
)

type level int

const (
	lvOK level = iota
	lvInfo
	lvWarn
	lvCrit
)

type check struct {
	Group   string
	Name    string
	Lv      level
	Penalty int
	Detail  string
	Fix     string
}

type Health struct {
	Score  int
	Grade  string
	Checks []check
	Worst  level
	Issues int
}

func grade(score int) string {
	switch {
	case score >= 97:
		return "A+"
	case score >= 90:
		return "A"
	case score >= 80:
		return "B"
	case score >= 70:
		return "C"
	case score >= 55:
		return "D"
	}
	return "F"
}

// computeHealth scores the box out of 100. Each check that fails costs
// points; the health popup lists them with how to fix each one.
func computeHealth(m *Model) Health {
	var h Health
	add := func(group, name string, lv level, pen int, detail, fix string) {
		h.Checks = append(h.Checks, check{group, name, lv, pen, detail, fix})
		if lv > h.Worst {
			h.Worst = lv
		}
		if lv >= lvWarn {
			h.Issues++
		}
		h.Score -= pen
	}
	h.Score = 100
	if !m.haveSnap {
		h.Grade = "?"
		return h
	}
	s := m.snap
	deg := "°C"

	// Power.
	p := s.Power
	switch {
	case p.HasAC && !p.ACOnline:
		left := ""
		if p.TimeLeft > 0 {
			left = " · ~" + fmtDur(p.TimeLeft) + " left"
		}
		add("power", "charger", lvCrit, 30, fmt.Sprintf("unplugged, running on battery (%s%s)", fmtPct(p.Pct), left), "plug the charger back in")
	case p.HasAC:
		add("power", "charger", lvOK, 0, "plugged in", "")
	}
	if p.HasBattery && p.Discharging() && p.Pct < 20 {
		add("power", "battery low", lvCrit, 20, fmtPct(p.Pct)+" left", "plug in now or it will power off")
	}
	if p.HasBattery && p.HealthPct > 0 && p.HealthPct < 70 {
		add("power", "battery wear", lvInfo, 2, fmt.Sprintf("holds %s of its design charge, %d cycles", fmtPct(p.HealthPct), p.Cycles),
			"kept at 100% 24/7 it can swell: check the case now and then, enable battery care in the BIOS")
	} else if p.HasBattery {
		add("power", "battery wear", lvOK, 0, fmtPct(p.HealthPct)+" of design capacity", "")
	}

	// Heat.
	t := s.Temps
	switch {
	case t.CPU >= 95:
		add("heat", "cpu temp", lvCrit, 25, fmt.Sprintf("%.0f%s, throttling", t.CPU, deg), "find what's busy on the procs page; check the vents")
	case t.CPU >= 85:
		add("heat", "cpu temp", lvWarn, 10, fmt.Sprintf("%.0f%s, running hot", t.CPU, deg), "find what's busy on the procs page")
	case t.CPU > 0:
		add("heat", "cpu temp", lvOK, 0, fmt.Sprintf("%.0f%s", t.CPU, deg), "")
	}
	if t.NVMe >= 70 {
		add("heat", "nvme temp", lvWarn, 8, fmt.Sprintf("%.0f%s", t.NVMe, deg), "heavy disk writes; check the 24h page")
	}

	// Memory and disk.
	switch mem := s.Mem.UsedPct; {
	case mem >= 95:
		add("memory", "ram", lvCrit, 25, fmtPct(mem)+" used", "something may get killed; check procs (press M to sort by memory)")
	case mem >= 85:
		add("memory", "ram", lvWarn, 10, fmtPct(mem)+" used", "check procs, sorted by memory (M)")
	default:
		add("memory", "ram", lvOK, 0, fmtPct(mem)+" used", "")
	}
	if s.Mem.SwapPct >= 50 {
		add("memory", "swap", lvWarn, 5, fmtPct(s.Mem.SwapPct)+" of swap used", "RAM is tight; things will be slow")
	}
	if oom := m.eventsSince(sys.EvOOM, 24*time.Hour); len(oom) > 0 {
		add("memory", "oom kills", lvWarn, 8, plural(len(oom), "process", "processes")+" killed for memory in 24h", "see the guard page")
	}
	switch d := s.Disk.Pct; {
	case d >= 95:
		add("disk", "disk", lvCrit, 25, fmtPct(d)+" full", "free space: old logs, caches, ~/.npm")
	case d >= 85:
		add("disk", "disk", lvWarn, 10, fmtPct(d)+" full", "free some space soon")
	default:
		add("disk", "disk", lvOK, 0, fmt.Sprintf("%s used of %s", fmtPct(d), fmtU(s.Disk.Total)), "")
	}

	// Network.
	if s.HasWiFi {
		w := s.WiFi
		switch {
		case !w.Connected:
			add("network", "wi-fi", lvCrit, 30, "not connected", "the server has no other network; check the router")
		case w.Signal < -75:
			add("network", "wi-fi", lvWarn, 8, fmt.Sprintf("weak signal, %d dBm", w.Signal), "move it closer to the access point")
		default:
			add("network", "wi-fi", lvOK, 0, fmt.Sprintf("%s, %d dBm", w.SSID, w.Signal), "")
		}
	}
	if m.haveTS && m.ts.Installed {
		if m.ts.Up() {
			add("network", "tailscale", lvOK, 0, "connected", "")
		} else {
			why := m.ts.State
			if m.ts.Err != "" {
				why = m.ts.Err
			}
			add("network", "tailscale", lvCrit, 30, "down: "+why+", remote access is cut", "sudo systemctl restart tailscaled")
		}
	}

	// Security.
	if m.haveGuard {
		g := m.guard
		switch g.UFW {
		case "on":
			add("security", "firewall", lvOK, 0, "on", "")
		case "off":
			add("security", "firewall", lvWarn, 10, "UFW is off", "sudo ufw enable")
		}
		if pw, known := g.SSHPassword(); known && pw {
			add("security", "ssh passwords", lvWarn, 5, "sshd accepts password logins", "you log in with a key already: set PasswordAuthentication no")
		} else if known {
			add("security", "ssh passwords", lvOK, 0, "keys only", "")
		}
		if np := m.newPorts(); len(np) > 0 {
			var names []string
			for _, l := range np {
				names = append(names, fmt.Sprintf("%d/%s", l.Port, l.Proto))
			}
			add("security", "open ports", lvWarn, minI(20, 10*len(np)), "new: "+strings.Join(names, ", "), "if you meant it, press p on the guard page")
		} else {
			add("security", "open ports", lvOK, 0, "nothing new exposed", "")
		}
		u := g.Updates
		switch {
		case u.Security > 0:
			add("updates", "security updates", lvWarn, 5, fmt.Sprintf("%d security, %d total waiting", u.Security, u.Total), "press u to install")
		case u.Total > 40:
			add("updates", "updates", lvInfo, 2, fmt.Sprintf("%d waiting", u.Total), "press u to install")
		case u.Known:
			add("updates", "updates", lvOK, 0, fmt.Sprintf("%d waiting", u.Total), "")
		}
		if u.RebootRequired {
			add("updates", "reboot", lvWarn, 5, "a reboot is needed to finish updates", "sudo reboot (when it suits you)")
		}
		if n := len(g.Failed); n > 0 {
			var names []string
			for _, f := range g.Failed {
				names = append(names, f.Name)
			}
			add("services", "failed services", lvWarn, minI(24, 8*n), strings.Join(names, ", "), "press f on the guard page to restart")
		} else if len(g.Services) > 0 {
			add("services", "services", lvOK, 0, "nothing failed", "")
		}
		if len(g.Boots) > 1 {
			b := g.Boots[1]
			recent := m.now.Sub(b.Last) < 7*24*time.Hour
			switch {
			case recent && !b.Clean:
				add("power", "last shutdown", lvWarn, 5, "crashed or lost power at "+fmtWhen(b.Last, m.now, m.loc), "check the power and the journal for that boot")
			case recent && b.End == "battery ran out":
				add("power", "last shutdown", lvInfo, 3, "battery ran out at "+fmtWhen(b.Last, m.now, m.loc), "keep the charger plugged in")
			}
		}
	}
	fails := 0
	for _, e := range m.eventsSince(sys.EvSSHFail, 24*time.Hour) {
		if e.From != "" {
			fails++
		}
	}
	if fails >= 5 {
		add("security", "ssh attempts", lvWarn, 5, fmt.Sprintf("%d failed logins in 24h", fails), "see the guard page")
	}
	if h.Score < 0 {
		h.Score = 0
	}
	h.Grade = grade(h.Score)
	return h
}
