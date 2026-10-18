package app

import (
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"

	"larptop/internal/sys"
)

const maxEvents = 6000

func (m *Model) mainIface() (sys.Iface, bool) {
	if i, ok := m.snap.Net.Get(m.snap.Net.Main); ok {
		return i, true
	}
	for _, i := range m.snap.Net.Ifaces {
		if i.Kind == "wifi" || i.Kind == "ethernet" {
			return i, true
		}
	}
	return sys.Iface{}, false
}

func (m *Model) onSnapshot(s sys.Snapshot) {
	if m.opts.Demo != "" {
		applyDemo(&s, m.opts.Demo)
	}
	m.snap, m.haveSnap = s, true
	m.s.cpu.Push(s.CPU.Total)
	m.s.mem.Push(s.Mem.UsedPct)
	m.s.swap.Push(s.Mem.SwapPct)
	if i, ok := m.mainIface(); ok {
		m.s.rx.Push(i.RxBps)
		m.s.tx.Push(i.TxBps)
	}
	if i, ok := s.Net.Tailscale(); ok {
		m.s.tsRx.Push(i.RxBps)
		m.s.tsTx.Push(i.TxBps)
	}
	m.s.rd.Push(s.Disk.ReadBps)
	m.s.wr.Push(s.Disk.WriteBps)
	m.s.tcpu.Push(s.Temps.CPU)
	m.s.tnvme.Push(s.Temps.NVMe)
	if s.HasWiFi && s.WiFi.Connected {
		m.s.signal.Push(s.WiFi.Quality)
	} else {
		m.s.signal.Push(0)
	}
	if s.Power.HasBattery {
		m.s.bat.Push(s.Power.Pct)
	}
	for len(m.s.cores) < len(s.CPU.Cores) {
		m.s.cores = append(m.s.cores, NewSeries(300))
	}
	for i, c := range s.CPU.Cores {
		m.s.cores[i].Push(c)
		m.spring(fmt.Sprintf("core%d", i)).Set(c)
	}
	m.spring("cpu").Set(s.CPU.Total)
	m.spring("mem").Set(s.Mem.UsedPct)
	m.spring("swap").Set(s.Mem.SwapPct)
	m.spring("disk").Set(s.Disk.Pct)
	m.spring("bat").Set(s.Power.Pct)
	m.spring("wifi").Set(s.WiFi.Quality)
	m.spring("tcpu").Set(s.Temps.CPU)
	m.groups = sys.GroupProcs(s.Procs)
	m.procs.rebuild(m)
	m.health = computeHealth(m)
	m.spring("health").Set(float64(m.health.Score))
	m.lastDataFrame = m.t
}

func (m *Model) onGuard(g sys.Guard) {
	first := !m.haveGuard
	m.guard, m.haveGuard = g, true
	if first && len(m.state.KnownPorts) == 0 {
		// First run ever: whatever is open now is the baseline.
		for _, l := range g.Listeners {
			if l.Exposed() {
				m.state.KnownPorts = append(m.state.KnownPorts, l.Key())
			}
		}
		_ = m.state.Save()
	}
	m.health = computeHealth(m)
	m.spring("health").Set(float64(m.health.Score))
}

func (m *Model) knownPort(l sys.Listener) bool {
	// Tailscale's peerapi port changes every restart; the DHCP client has to listen.
	if !l.Exposed() || l.Label == "tailscale peerapi" || l.Label == "dhcp" {
		return true
	}
	key := l.Key()
	for _, k := range m.state.KnownPorts {
		if k == key {
			return true
		}
	}
	return false
}

// newPorts lists exposed listeners that weren't open when larptop first
// ran and have stayed open for half a minute (so a blip isn't an alarm).
func (m *Model) newPorts() []sys.Listener {
	var out []sys.Listener
	for _, l := range m.guard.Listeners {
		if !m.knownPort(l) && m.now.Sub(l.Since) >= 30*time.Second {
			out = append(out, l)
		}
	}
	return out
}

func (m *Model) acceptPorts() {
	for _, l := range m.newPorts() {
		m.state.KnownPorts = append(m.state.KnownPorts, l.Key())
	}
	_ = m.state.Save()
	m.flash("marked open ports as expected")
}

func (m *Model) onEvents(evs []sys.Event, st sys.JournalStatus) tea.Cmd {
	m.jstat, m.haveJ = st, true
	if len(evs) == 0 {
		return nil
	}
	m.events = append(m.events, evs...)
	if over := len(m.events) - maxEvents; over > 0 {
		m.events = append(m.events[:0:0], m.events[over:]...)
	}
	var cmds []tea.Cmd
	for _, e := range evs {
		if !e.Live {
			continue
		}
		cmds = append(cmds, m.liveEvent(e))
	}
	m.health = computeHealth(m)
	return tea.Batch(cmds...)
}

// eventsSince returns events of a kind newer than d ago.
func (m *Model) eventsSince(kind sys.EventKind, d time.Duration) []sys.Event {
	cut := m.now.Add(-d)
	var out []sys.Event
	for i := len(m.events) - 1; i >= 0; i-- {
		e := m.events[i]
		if e.T.Before(cut) {
			break
		}
		if e.Kind == kind {
			out = append(out, e)
		}
	}
	// Oldest first.
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// fwCounts splits firewall blocks in the window into aimed-at-us and noise.
func (m *Model) fwCounts(d time.Duration) (aimed, noise int) {
	for _, e := range m.eventsSince(sys.EvFirewall, d) {
		if e.Noise {
			noise++
		} else {
			aimed++
		}
	}
	return
}

// applyDemo fakes a scary condition so the alarms can be seen without
// unplugging anything (--demo battery|hot|full).
func applyDemo(s *sys.Snapshot, what string) {
	switch what {
	case "battery":
		s.Power.ACOnline = false
		s.Power.Status = "Discharging"
		s.Power.Pct = 37
		s.Power.Watts = 3.1
		s.Power.TimeLeft = 2*time.Hour + 47*time.Minute
	case "hot":
		s.Temps.CPU = 91
		for i := range s.Temps.Cores {
			s.Temps.Cores[i] = 88 + float64(i)
		}
		for i := range s.CPU.Cores {
			s.CPU.Cores[i] = 92 + float64(i%3)*3
		}
		s.CPU.Total = 95
	case "full":
		s.Mem.UsedPct = 94
		s.Mem.Used = s.Mem.Total * 94 / 100
		s.Disk.Pct = 93
	}
}
