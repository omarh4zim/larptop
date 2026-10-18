package sys

import (
	"path/filepath"
	"strings"
	"time"
)

type WiFi struct {
	Iface     string
	Connected bool
	SSID      string
	BSSID     string // the access point we're on; changes when we roam
	FreqMHz   int
	Channel   int
	Band      string  // 2.4, 5, 6 (GHz)
	Signal    int     // dBm
	Quality   float64 // 0-100, from dBm
	RxRate    float64 // Mbit/s
	TxRate    float64
	Gen       string // Wi-Fi 4/5/6/7
	PowerSave string // on, off, or "" if unknown
}

type wifiReader struct {
	iface     string
	found     bool
	last      WiFi
	linkAt    time.Time
	psAt      time.Time
	powerSave string
}

func (r *wifiReader) discover() {
	r.found = true
	dirs, _ := filepath.Glob("/sys/class/net/*/wireless")
	for _, d := range dirs {
		r.iface = filepath.Base(filepath.Dir(d))
		return
	}
	dirs, _ = filepath.Glob("/sys/class/net/*/phy80211")
	for _, d := range dirs {
		r.iface = filepath.Base(filepath.Dir(d))
		return
	}
}

// SignalQuality maps dBm onto 0-100: -50 dBm or better is 100, -100 is 0.
func SignalQuality(dbm int) float64 {
	return clamp(2*float64(dbm+100), 0, 100)
}

func freqToChannel(f int) (int, string) {
	switch {
	case f >= 2412 && f <= 2472:
		return (f - 2407) / 5, "2.4"
	case f == 2484:
		return 14, "2.4"
	case f >= 5160 && f <= 5885:
		return (f - 5000) / 5, "5"
	case f >= 5955 && f <= 7115:
		return (f - 5950) / 5, "6"
	}
	return 0, ""
}

func parseRate(s string) (float64, string) {
	// "129.0 MBit/s HE-MCS 10 HE-NSS 1 ..."
	f := fields(s)
	if len(f) == 0 {
		return 0, ""
	}
	gen := ""
	switch {
	case strings.Contains(s, "EHT-"):
		gen = "7"
	case strings.Contains(s, "HE-"):
		gen = "6"
	case strings.Contains(s, "VHT-"):
		gen = "5"
	case strings.Contains(s, "MCS"):
		gen = "4"
	}
	return atof(f[0]), gen
}

func (r *wifiReader) read(now time.Time) (WiFi, bool) {
	if !r.found {
		r.discover()
	}
	if r.iface == "" {
		return WiFi{}, false
	}
	w := r.last
	w.Iface = r.iface
	// Cheap every-second signal reading.
	for _, line := range strings.Split(readFile("/proc/net/wireless"), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, r.iface+":") {
			continue
		}
		f := fields(line[len(r.iface)+1:])
		if len(f) >= 3 {
			if lvl := int(atof(f[2])); lvl < 0 && lvl > -120 {
				w.Signal = lvl
			}
		}
	}
	if now.Sub(r.linkAt) >= 3*time.Second {
		r.linkAt = now
		out, err := run(2*time.Second, "iw", "dev", r.iface, "link")
		if err == nil {
			w = WiFi{Iface: r.iface}
			for _, line := range strings.Split(out, "\n") {
				line = strings.TrimSpace(line)
				switch {
				case strings.HasPrefix(line, "Connected to "):
					w.Connected = true
					if f := fields(line); len(f) >= 3 {
						w.BSSID = f[2]
					}
				case strings.HasPrefix(line, "SSID:"):
					w.SSID = strings.TrimSpace(strings.TrimPrefix(line, "SSID:"))
				case strings.HasPrefix(line, "freq:"):
					w.FreqMHz = int(atof(strings.TrimPrefix(line, "freq:")))
					w.Channel, w.Band = freqToChannel(w.FreqMHz)
				case strings.HasPrefix(line, "signal:"):
					if f := fields(strings.TrimPrefix(line, "signal:")); len(f) > 0 {
						w.Signal = atoi(f[0])
					}
				case strings.HasPrefix(line, "rx bitrate:"):
					w.RxRate, w.Gen = parseRate(strings.TrimPrefix(line, "rx bitrate:"))
				case strings.HasPrefix(line, "tx bitrate:"):
					var g string
					w.TxRate, g = parseRate(strings.TrimPrefix(line, "tx bitrate:"))
					if g > w.Gen {
						w.Gen = g
					}
				}
			}
		}
	}
	if now.Sub(r.psAt) >= 30*time.Second {
		r.psAt = now
		if out, err := run(2*time.Second, "iw", "dev", r.iface, "get", "power_save"); err == nil {
			s := strings.ToLower(out)
			switch {
			case strings.Contains(s, ": on"):
				r.powerSave = "on"
			case strings.Contains(s, ": off"):
				r.powerSave = "off"
			}
		}
	}
	w.PowerSave = r.powerSave
	if w.Connected {
		w.Quality = SignalQuality(w.Signal)
	} else {
		w.Quality = 0
	}
	r.last = w
	return w, true
}
