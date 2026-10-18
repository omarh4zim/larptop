package sys

import (
	"math"
	"path/filepath"
	"regexp"
	"time"
)

type Power struct {
	HasAC      bool
	ACOnline   bool
	HasBattery bool
	Pct        float64 // charge, 0-100
	Status     string  // Charging, Discharging, Not charging, Full
	HealthPct  float64 // full capacity vs design capacity
	Cycles     int
	Watts      float64 // current draw or charge rate, always positive
	Volts      float64
	TimeLeft   time.Duration // to empty when discharging, to full when charging
	MadeYear   int
	Maker      string
}

// Discharging is true when the box is running off its battery.
func (p Power) Discharging() bool {
	if p.HasAC {
		return !p.ACOnline
	}
	return p.Status == "Discharging"
}

var dateRe = regexp.MustCompile(`(19|20)\d\d[/-]\d\d[/-]\d\d`)

type powerReader struct {
	ac, bat string
	found   bool
	// Things that barely change (capacity, wear, cycles) are re-read once
	// a minute instead of every second.
	full, design float64
	cycles, year int
	maker        string
	untilRefresh int
}

func (r *powerReader) discover() {
	r.found = true
	dirs, _ := filepath.Glob("/sys/class/power_supply/*")
	for _, d := range dirs {
		switch readTrim(filepath.Join(d, "type")) {
		case "Mains":
			if r.ac == "" {
				r.ac = d
			}
		case "Battery":
			// Skip peripheral batteries (mice, keyboards).
			if r.bat == "" && readTrim(filepath.Join(d, "scope")) != "Device" {
				r.bat = d
			}
		}
	}
}

func (r *powerReader) read() Power {
	if !r.found {
		r.discover()
	}
	var p Power
	if r.ac != "" {
		p.HasAC = true
		v, _ := readInt(filepath.Join(r.ac, "online"))
		p.ACOnline = v == 1
	}
	if r.bat == "" {
		return p
	}
	b := func(name string) (float64, bool) {
		v, ok := readInt(filepath.Join(r.bat, name))
		return float64(v), ok
	}
	if v, _ := b("present"); v != 1 {
		return p
	}
	p.HasBattery = true
	p.Status = readTrim(filepath.Join(r.bat, "status"))
	p.Pct, _ = b("capacity")
	volt, _ := b("voltage_now")
	p.Volts = volt / 1e6

	// Batteries report either energy (µWh) or charge (µAh).
	unit := "energy"
	now, ok := b("energy_now")
	if !ok {
		unit = "charge"
		now, _ = b("charge_now")
	}
	r.untilRefresh--
	if r.untilRefresh <= 0 {
		r.untilRefresh = 60
		r.full, _ = b(unit + "_full")
		r.design, _ = b(unit + "_full_design")
		cyc, _ := b("cycle_count")
		r.cycles = int(cyc)
		r.maker = readTrim(filepath.Join(r.bat, "manufacturer"))
		r.year = 0
		if y, ok := b("manufacture_year"); ok && y > 1990 {
			r.year = int(y)
		} else if m := dateRe.FindString(readTrim(filepath.Join(r.bat, "serial_number"))); m != "" {
			r.year = atoi(m[:4])
		}
	}
	p.Cycles, p.Maker, p.MadeYear = r.cycles, r.maker, r.year
	if r.design > 0 {
		p.HealthPct = clamp(100*r.full/r.design, 0, 120)
	}
	// rate is in the same unit per hour as now/full.
	var rate float64
	if unit == "energy" {
		if w, ok := b("power_now"); ok {
			rate = math.Abs(w)
			p.Watts = rate / 1e6
		}
	} else if cur, ok := b("current_now"); ok {
		rate = math.Abs(cur)
		p.Watts = rate * volt / 1e12
	}
	if rate > 0 {
		switch p.Status {
		case "Discharging":
			p.TimeLeft = time.Duration(now / rate * float64(time.Hour))
		case "Charging":
			if r.full > now {
				p.TimeLeft = time.Duration((r.full - now) / rate * float64(time.Hour))
			}
		}
	}
	if p.TimeLeft > 72*time.Hour {
		p.TimeLeft = 0
	}
	return p
}
