package sys

import (
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

type Disk struct {
	Mount    string
	Dev      string // whole-disk device, e.g. nvme0n1
	Model    string
	Total    uint64
	Used     uint64
	Free     uint64 // available to normal users
	Pct      float64
	InodePct float64
	ReadBps  float64
	WriteBps float64
	Util     float64 // % of time the disk was busy
}

type diskReader struct {
	dev    string
	model  string
	found  bool
	prevR  uint64
	prevW  uint64
	prevIO uint64
	prevT  time.Time
}

// wholeDisk turns a partition name into its disk: nvme0n1p2 -> nvme0n1, sda1 -> sda.
func wholeDisk(part string) string {
	if exists("/sys/block/" + part) {
		return part
	}
	matches, _ := filepath.Glob("/sys/block/*/" + part)
	if len(matches) > 0 {
		return filepath.Base(filepath.Dir(matches[0]))
	}
	return part
}

func (r *diskReader) discover() {
	r.found = true
	for _, line := range strings.Split(readFile("/proc/mounts"), "\n") {
		f := fields(line)
		if len(f) >= 2 && f[1] == "/" && strings.HasPrefix(f[0], "/dev/") {
			dev := strings.TrimPrefix(f[0], "/dev/")
			if strings.HasPrefix(dev, "mapper/") || strings.HasPrefix(dev, "dm-") {
				// LVM/LUKS: use the first slave's disk.
				if real, err := filepath.EvalSymlinks(f[0]); err == nil {
					dm := filepath.Base(real)
					slaves, _ := filepath.Glob("/sys/block/" + dm + "/slaves/*")
					if len(slaves) > 0 {
						dev = filepath.Base(slaves[0])
					}
				}
			}
			r.dev = wholeDisk(dev)
		}
	}
	if r.dev != "" {
		r.model = strings.TrimSpace(readTrim("/sys/block/" + r.dev + "/device/model"))
	}
}

func (r *diskReader) read(now time.Time) Disk {
	if !r.found {
		r.discover()
	}
	d := Disk{Mount: "/", Dev: r.dev, Model: r.model}
	var st syscall.Statfs_t
	if syscall.Statfs("/", &st) == nil {
		bs := uint64(st.Bsize)
		d.Total = st.Blocks * bs
		d.Free = st.Bavail * bs
		d.Used = (st.Blocks - st.Bfree) * bs
		if d.Used+d.Free > 0 {
			d.Pct = 100 * float64(d.Used) / float64(d.Used+d.Free)
		}
		if st.Files > 0 {
			d.InodePct = 100 * float64(st.Files-st.Ffree) / float64(st.Files)
		}
	}
	if r.dev == "" {
		return d
	}
	for _, line := range strings.Split(readFile("/proc/diskstats"), "\n") {
		f := fields(line)
		if len(f) < 13 || f[2] != r.dev {
			continue
		}
		rd, wr, io := atou(f[5])*512, atou(f[9])*512, atou(f[12])
		if !r.prevT.IsZero() {
			dt := now.Sub(r.prevT).Seconds()
			if dt > 0 && rd >= r.prevR && wr >= r.prevW {
				d.ReadBps = float64(rd-r.prevR) / dt
				d.WriteBps = float64(wr-r.prevW) / dt
				d.Util = clamp(float64(io-r.prevIO)/(dt*10), 0, 100)
			}
		}
		r.prevR, r.prevW, r.prevIO, r.prevT = rd, wr, io, now
		break
	}
	return d
}
