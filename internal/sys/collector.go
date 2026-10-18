package sys

import (
	"context"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

// ProcsFast asks for the process list every second (the procs page is
// open). Otherwise it's refreshed every 3 seconds, which is plenty for the
// "hungry" line and saves reading ~200 files a second.
var ProcsFast atomic.Bool

type Snapshot struct {
	T       time.Time
	Host    string
	Kernel  string
	OS      string
	Uptime  time.Duration
	Boot    time.Time
	CPU     CPU
	Mem     Mem
	Temps   Temps
	Power   Power
	Net     Net
	WiFi    WiFi
	HasWiFi bool
	Disk    Disk
	Procs   []Proc
	ProcSum ProcSummary
}

// Messages the collector sends to the UI.
type (
	SnapshotMsg  struct{ Snapshot }
	TailscaleMsg struct{ Tailscale }
	GuardMsg     struct{ Guard }
	EventsMsg    struct {
		Events []Event
		Status JournalStatus
	}
	HistoryMsg struct{ History }
)

type Collector struct {
	cpu   cpuReader
	temps tempReader
	power powerReader
	net   netReader
	wifi  wifiReader
	disk  diskReader
	procs procReader
	ts    tsReader
	guard guardReader

	host, kernel, osName string

	procTick  int
	lastProcs []Proc
	lastSum   ProcSummary
}

func NewCollector() *Collector {
	c := &Collector{}
	c.host, _ = os.Hostname()
	c.kernel = readTrim("/proc/sys/kernel/osrelease")
	for _, line := range strings.Split(readFile("/etc/os-release"), "\n") {
		if strings.HasPrefix(line, "PRETTY_NAME=") {
			c.osName = strings.Trim(strings.TrimPrefix(line, "PRETTY_NAME="), `"`)
		}
	}
	c.wifi.discover()
	c.guard.wifiIface = c.wifi.iface
	return c
}

// Sample reads all the fast-changing numbers. Rates (CPU %, bytes/s) need a
// previous sample, so the first call returns zeros for those.
func (c *Collector) Sample(now time.Time) Snapshot {
	s := Snapshot{T: now, Host: c.host, Kernel: c.kernel, OS: c.osName}
	if f := fields(readFile("/proc/uptime")); len(f) > 0 {
		s.Uptime = time.Duration(atof(f[0]) * float64(time.Second))
		s.Boot = now.Add(-s.Uptime)
	}
	s.CPU = c.cpu.read()
	s.Mem = readMem()
	s.Temps = c.temps.read()
	s.Power = c.power.read()
	s.Net = c.net.read(now)
	s.WiFi, s.HasWiFi = c.wifi.read(now)
	s.Disk = c.disk.read(now)
	c.procTick++
	if ProcsFast.Load() || c.lastProcs == nil || c.procTick%3 == 0 {
		c.lastProcs, c.lastSum = c.procs.read(now, s.Mem.Total)
	}
	s.Procs, s.ProcSum = c.lastProcs, c.lastSum
	return s
}

func (c *Collector) Tailscale(now time.Time) Tailscale { return c.ts.read(now) }
func (c *Collector) Guard(now time.Time) Guard         { return c.guard.read(now) }

// History loads the sysstat history for the main interface and root disk.
func (c *Collector) History(now time.Time, s Snapshot) History {
	iface := s.Net.Main
	if iface == "" && s.HasWiFi {
		iface = s.WiFi.Iface
	}
	return LoadHistory(now, iface, s.Disk.Dev)
}

// PanicHandler, if set, hears about a collector that crashed. The
// collector recovers so a bad read can't take the terminal down with it.
var PanicHandler func(where string, r any)

func safe(where string, fn func()) {
	defer func() {
		if r := recover(); r != nil && PanicHandler != nil {
			PanicHandler(where, r)
		}
	}()
	fn()
}

// Run feeds the UI until ctx is cancelled. Each source runs on its own
// goroutine and schedule, so a slow command never stalls the fast numbers.
func (c *Collector) Run(ctx context.Context, send func(any)) {
	first := make(chan Snapshot, 1)
	go safe("sampler", func() {
		c.Sample(time.Now())
		time.Sleep(300 * time.Millisecond)
		s := c.Sample(time.Now())
		first <- s
		send(SnapshotMsg{s})
		every(ctx, time.Second, false, func(now time.Time) { send(SnapshotMsg{c.Sample(now)}) })
	})
	go safe("tailscale", func() {
		every(ctx, 5*time.Second, true, func(now time.Time) { send(TailscaleMsg{c.Tailscale(now)}) })
	})
	go safe("guard", func() {
		every(ctx, 5*time.Second, true, func(now time.Time) { send(GuardMsg{c.Guard(now)}) })
	})
	go safe("journal", func() {
		FollowJournal(ctx, 24*time.Hour, func(evs []Event, st JournalStatus) {
			send(EventsMsg{Events: evs, Status: st})
		})
	})
	go safe("history", func() {
		var s Snapshot
		select {
		case s = <-first:
		case <-ctx.Done():
			return
		}
		every(ctx, 10*time.Minute, true, func(now time.Time) { send(HistoryMsg{c.History(now, s)}) })
	})
}

// every calls fn on each tick (and once right away if now is set) until ctx
// ends. A panic in one call is logged and the loop carries on.
func every(ctx context.Context, d time.Duration, now bool, fn func(time.Time)) {
	call := func(t time.Time) { safe("tick", func() { fn(t) }) }
	if now {
		call(time.Now())
	}
	t := time.NewTicker(d)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case tm := <-t.C:
			call(tm)
		}
	}
}
