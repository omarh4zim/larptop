package sys

import (
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"time"
)

// HistPoint is one sysstat sample (usually a 10-minute average).
type HistPoint struct {
	T                 time.Time // end of the interval
	Interval          time.Duration
	CPU               float64 // busy %, all threads
	IOWait            float64
	MemPct            float64
	Load1             float64
	RxKBs, TxKBs      float64 // main interface, kB/s
	ReadKBs, WriteKBs float64 // root disk, kB/s
}

type History struct {
	Points []HistPoint
	Err    string
	At     time.Time
}

type sadfJSON struct {
	Sysstat struct {
		Hosts []struct {
			FileDate   string `json:"file-date"`
			Statistics []struct {
				Timestamp struct {
					Date     string `json:"date"`
					Time     string `json:"time"`
					UTC      int    `json:"utc"`
					Interval int    `json:"interval"`
				} `json:"timestamp"`
				CPULoad []struct {
					CPU    string  `json:"cpu"`
					IOWait float64 `json:"iowait"`
					Idle   float64 `json:"idle"`
				} `json:"cpu-load"`
				Memory *struct {
					UsedPct float64 `json:"memused-percent"`
				} `json:"memory"`
				Queue *struct {
					Load1 float64 `json:"ldavg-1"`
				} `json:"queue"`
				Network *struct {
					NetDev []struct {
						Iface string  `json:"iface"`
						RxKB  float64 `json:"rxkB"`
						TxKB  float64 `json:"txkB"`
					} `json:"net-dev"`
				} `json:"network"`
				Disk []struct {
					Device string  `json:"disk-device"`
					RkB    float64 `json:"rkB"`
					WkB    float64 `json:"wkB"`
				} `json:"disk"`
			} `json:"statistics"`
		} `json:"hosts"`
	} `json:"sysstat"`
}

func sysstatFile(day time.Time) string {
	for _, p := range []string{
		fmt.Sprintf("/var/log/sysstat/sa%s", day.Format("20060102")),
		fmt.Sprintf("/var/log/sysstat/sa%02d", day.Day()),
		fmt.Sprintf("/var/log/sa/sa%02d", day.Day()),
	} {
		if exists(p) {
			return p
		}
	}
	return ""
}

func loadDay(day time.Time, iface, disk string) ([]HistPoint, error) {
	file := sysstatFile(day)
	if file == "" {
		return nil, nil
	}
	out, err := run(10*time.Second, "sadf", "-j", file, "--", "-u", "-r", "-q", "-n", "DEV", "-d")
	if err != nil && out == "" {
		return nil, err
	}
	var js sadfJSON
	if err := json.Unmarshal([]byte(out), &js); err != nil {
		return nil, errors.New("can't read sysstat data")
	}
	var pts []HistPoint
	for _, h := range js.Sysstat.Hosts {
		// saDD files get reused every month; skip a stale one.
		if h.FileDate != "" && h.FileDate != day.Format("2006-01-02") {
			continue
		}
		for _, s := range h.Statistics {
			loc := time.Local
			if s.Timestamp.UTC == 1 {
				loc = time.UTC
			}
			t, err := time.ParseInLocation("2006-01-02 15:04:05", s.Timestamp.Date+" "+s.Timestamp.Time, loc)
			if err != nil {
				continue
			}
			p := HistPoint{T: t, Interval: time.Duration(s.Timestamp.Interval) * time.Second}
			for _, c := range s.CPULoad {
				if c.CPU == "all" || c.CPU == "-1" {
					p.CPU, p.IOWait = clamp(100-c.Idle, 0, 100), c.IOWait
				}
			}
			if s.Memory != nil {
				p.MemPct = s.Memory.UsedPct
			}
			if s.Queue != nil {
				p.Load1 = s.Queue.Load1
			}
			if s.Network != nil {
				for _, n := range s.Network.NetDev {
					if n.Iface == iface {
						p.RxKBs, p.TxKBs = n.RxKB, n.TxKB
					}
				}
			}
			for _, d := range s.Disk {
				if d.Device == disk {
					p.ReadKBs, p.WriteKBs = d.RkB, d.WkB
				}
			}
			pts = append(pts, p)
		}
	}
	return pts, nil
}

// LoadHistory returns the last 24 hours from sysstat.
func LoadHistory(now time.Time, iface, disk string) History {
	h := History{At: now}
	if _, err := exec.LookPath("sadf"); err != nil {
		h.Err = "sysstat isn't installed"
		return h
	}
	from := now.Add(-24 * time.Hour)
	for _, day := range []time.Time{from, now} {
		pts, err := loadDay(day, iface, disk)
		if err != nil {
			h.Err = err.Error()
		}
		for _, p := range pts {
			if p.T.After(from) && !p.T.After(now) {
				h.Points = append(h.Points, p)
			}
		}
	}
	sort.Slice(h.Points, func(i, j int) bool { return h.Points[i].T.Before(h.Points[j].T) })
	// Both files can hold the midnight sample.
	dedup := h.Points[:0]
	for _, p := range h.Points {
		if n := len(dedup); n > 0 && p.T.Equal(dedup[n-1].T) {
			continue
		}
		dedup = append(dedup, p)
	}
	h.Points = dedup
	if len(h.Points) == 0 && h.Err == "" {
		h.Err = "no sysstat data yet"
	}
	return h
}
