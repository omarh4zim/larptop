package sys

import (
	"regexp"
	"strings"
)

type CPU struct {
	Model   string
	Threads int
	Total   float64   // all threads, 0-100
	User    float64   // share of Total spent in user code (incl. nice)
	System  float64   // kernel + irq
	IOWait  float64   // waiting on disk
	Cores   []float64 // per thread, 0-100
	MHz     []float64 // per thread; static on boxes without cpufreq
	Load    [3]float64
	Running int // runnable tasks right now
	Tasks   int // all tasks (procs + threads)
}

type cpuTimes struct {
	user, nice, system, idle, iowait, irq, softirq, steal uint64
}

func (t cpuTimes) total() uint64 {
	return t.user + t.nice + t.system + t.idle + t.iowait + t.irq + t.softirq + t.steal
}

type cpuReader struct {
	prevAll   cpuTimes
	prevCores []cpuTimes
	model     string
	primed    bool
	mhz       []float64
	infoAt    int
}

func parseCPULine(f []string) cpuTimes {
	var v [8]uint64
	for i := 0; i < 8 && i+1 < len(f); i++ {
		v[i] = atou(f[i+1])
	}
	return cpuTimes{v[0], v[1], v[2], v[3], v[4], v[5], v[6], v[7]}
}

var cpuModelRe = regexp.MustCompile(`(i[3579]-\w+|Ryzen \d+ \w+|Core\(TM\) Ultra \d \w+|Celeron \w+|Pentium \w+|Xeon\S* \S+|N\d{3})`)

func shortModel(s string) string {
	if m := cpuModelRe.FindString(s); m != "" {
		return strings.ReplaceAll(m, "(TM)", "")
	}
	r := strings.NewReplacer("(R)", "", "(TM)", "", " CPU", "", "Processor", "")
	s = r.Replace(s)
	if i := strings.Index(s, "@"); i > 0 {
		s = s[:i]
	}
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 22 {
		s = s[:22]
	}
	return s
}

func (r *cpuReader) read() CPU {
	var c CPU
	stat := readFile("/proc/stat")
	var all cpuTimes
	var cores []cpuTimes
	for _, line := range strings.Split(stat, "\n") {
		if !strings.HasPrefix(line, "cpu") {
			continue
		}
		f := fields(line)
		if len(f) < 5 {
			continue
		}
		if f[0] == "cpu" {
			all = parseCPULine(f)
		} else {
			cores = append(cores, parseCPULine(f))
		}
	}
	c.Threads = len(cores)
	c.Cores = make([]float64, len(cores))
	if r.primed && len(r.prevCores) == len(cores) {
		dt := float64(all.total() - r.prevAll.total())
		if dt > 0 {
			idle := float64((all.idle + all.iowait) - (r.prevAll.idle + r.prevAll.iowait))
			c.Total = clamp(100*(1-idle/dt), 0, 100)
			c.User = clamp(100*float64((all.user+all.nice)-(r.prevAll.user+r.prevAll.nice))/dt, 0, 100)
			c.System = clamp(100*float64((all.system+all.irq+all.softirq)-(r.prevAll.system+r.prevAll.irq+r.prevAll.softirq))/dt, 0, 100)
			c.IOWait = clamp(100*float64(all.iowait-r.prevAll.iowait)/dt, 0, 100)
		}
		for i, t := range cores {
			p := r.prevCores[i]
			d := float64(t.total() - p.total())
			if d <= 0 {
				continue
			}
			idle := float64((t.idle + t.iowait) - (p.idle + p.iowait))
			c.Cores[i] = clamp(100*(1-idle/d), 0, 100)
		}
	}
	r.prevAll, r.prevCores, r.primed = all, cores, true

	if la := fields(readFile("/proc/loadavg")); len(la) >= 4 {
		for i := 0; i < 3; i++ {
			c.Load[i] = atof(la[i])
		}
		if rt := strings.SplitN(la[3], "/", 2); len(rt) == 2 {
			c.Running, c.Tasks = atoi(rt[0]), atoi(rt[1])
		}
	}

	// cpuinfo is big; clocks don't need second-by-second precision.
	r.infoAt--
	if r.infoAt > 0 {
		c.MHz, c.Model = r.mhz, r.model
		return c
	}
	r.infoAt = 5
	info := readFile("/proc/cpuinfo")
	for _, line := range strings.Split(info, "\n") {
		if strings.HasPrefix(line, "cpu MHz") {
			if i := strings.IndexByte(line, ':'); i > 0 {
				c.MHz = append(c.MHz, atof(line[i+1:]))
			}
		} else if r.model == "" && strings.HasPrefix(line, "model name") {
			if i := strings.IndexByte(line, ':'); i > 0 {
				r.model = shortModel(strings.TrimSpace(line[i+1:]))
			}
		}
	}
	c.Model = r.model
	r.mhz = c.MHz
	return c
}
