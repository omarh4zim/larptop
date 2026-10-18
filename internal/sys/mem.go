package sys

import "strings"

// Mem is in bytes. Used follows modern `free`: total minus available.
type Mem struct {
	Total, Avail, Used, Free      uint64
	Buffers, Cached, Shmem, Dirty uint64
	SwapTotal, SwapUsed           uint64
	UsedPct, SwapPct              float64
}

func readMem() Mem {
	kv := map[string]uint64{}
	for _, line := range strings.Split(readFile("/proc/meminfo"), "\n") {
		i := strings.IndexByte(line, ':')
		if i < 0 {
			continue
		}
		f := fields(line[i+1:])
		if len(f) == 0 {
			continue
		}
		kv[line[:i]] = atou(f[0]) * 1024
	}
	m := Mem{
		Total:     kv["MemTotal"],
		Avail:     kv["MemAvailable"],
		Free:      kv["MemFree"],
		Buffers:   kv["Buffers"],
		Cached:    kv["Cached"] + kv["SReclaimable"],
		Shmem:     kv["Shmem"],
		Dirty:     kv["Dirty"],
		SwapTotal: kv["SwapTotal"],
	}
	if m.Avail > m.Total {
		m.Avail = m.Total
	}
	m.Used = m.Total - m.Avail
	if sf := kv["SwapFree"]; sf <= m.SwapTotal {
		m.SwapUsed = m.SwapTotal - sf
	}
	if m.Total > 0 {
		m.UsedPct = 100 * float64(m.Used) / float64(m.Total)
	}
	if m.SwapTotal > 0 {
		m.SwapPct = 100 * float64(m.SwapUsed) / float64(m.SwapTotal)
	}
	return m
}
