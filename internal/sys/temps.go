package sys

import (
	"path/filepath"
	"sort"
	"strings"
)

type TempItem struct {
	Name  string // short label: cpu, nvme, wifi, pch, gpu...
	Value float64
}

type Temps struct {
	CPU     float64   // package temperature
	CPUHigh float64   // where the CPU starts throttling (temp*_max/crit)
	Cores   []float64 // per physical core
	NVMe    float64
	Items   []TempItem // what the heat panel lists, hottest-relevant first
	Max     float64
	MaxName string
}

type tempSensor struct {
	path  string
	kind  string // cpu, core, nvme, wifi, pch, gpu, acpi
	order int
}

type tempReader struct {
	sensors []tempSensor
	cpuHigh float64
	found   bool
}

func (r *tempReader) discover() {
	r.found = true
	dirs, _ := filepath.Glob("/sys/class/hwmon/hwmon*")
	for _, d := range dirs {
		name := readTrim(filepath.Join(d, "name"))
		inputs, _ := filepath.Glob(filepath.Join(d, "temp*_input"))
		sort.Strings(inputs)
		for _, in := range inputs {
			base := strings.TrimSuffix(in, "_input")
			label := readTrim(base + "_label")
			var kind string
			order := 0
			switch {
			case name == "coretemp" && strings.HasPrefix(label, "Package"):
				kind = "cpu"
				if hi, ok := readInt(base + "_max"); ok && hi > 0 {
					r.cpuHigh = float64(hi) / 1000
				} else if c, ok := readInt(base + "_crit"); ok && c > 0 {
					r.cpuHigh = float64(c) / 1000
				}
			case name == "coretemp" && strings.HasPrefix(label, "Core"):
				kind, order = "core", atoi(strings.TrimPrefix(label, "Core "))
			case name == "k10temp" && (label == "Tctl" || label == "Tdie"):
				kind = "cpu"
			case name == "nvme" && (label == "Composite" || label == ""):
				kind = "nvme"
			case strings.HasPrefix(name, "iwlwifi") || strings.HasPrefix(name, "ath") || strings.HasPrefix(name, "mt7"):
				kind = "wifi"
			case strings.HasPrefix(name, "pch_"):
				kind = "pch"
			case name == "amdgpu" || name == "nouveau" || name == "radeon":
				kind = "gpu"
			case name == "acpitz":
				kind = "acpi"
			default:
				continue
			}
			// Keep only the first sensor of each single-value kind.
			dup := false
			if kind != "core" && kind != "acpi" {
				for _, s := range r.sensors {
					if s.kind == kind {
						dup = true
						break
					}
				}
			}
			if !dup {
				r.sensors = append(r.sensors, tempSensor{in, kind, order})
			}
		}
	}
	// No coretemp (VMs, odd kernels): fall back to the package thermal zone.
	hasCPU := false
	for _, s := range r.sensors {
		if s.kind == "cpu" {
			hasCPU = true
		}
	}
	if !hasCPU {
		zones, _ := filepath.Glob("/sys/class/thermal/thermal_zone*")
		for _, z := range zones {
			if t := readTrim(filepath.Join(z, "type")); t == "x86_pkg_temp" || t == "cpu-thermal" {
				r.sensors = append(r.sensors, tempSensor{filepath.Join(z, "temp"), "cpu", 0})
				break
			}
		}
	}
	if r.cpuHigh == 0 {
		r.cpuHigh = 100
	}
}

func (r *tempReader) read() Temps {
	if !r.found {
		r.discover()
	}
	t := Temps{CPUHigh: r.cpuHigh}
	type coreTemp struct {
		n int
		c float64
	}
	var cores []coreTemp
	var acpiMax float64
	for _, s := range r.sensors {
		v, ok := readInt(s.path)
		if !ok {
			continue
		}
		c := float64(v) / 1000
		if c <= 0 || c > 150 {
			continue
		}
		switch s.kind {
		case "cpu":
			t.CPU = c
		case "core":
			cores = append(cores, coreTemp{s.order, c})
		case "nvme":
			t.NVMe = c
		case "acpi":
			if c > acpiMax {
				acpiMax = c
			}
		}
		if s.kind != "core" && s.kind != "acpi" {
			t.Items = append(t.Items, TempItem{s.kind, c})
		}
		if c > t.Max && s.kind != "acpi" {
			t.Max, t.MaxName = c, s.kind
		}
	}
	sort.Slice(cores, func(i, j int) bool { return cores[i].n < cores[j].n })
	for _, ct := range cores {
		t.Cores = append(t.Cores, ct.c)
	}
	if t.CPU == 0 && len(t.Cores) > 0 {
		for _, c := range t.Cores {
			if c > t.CPU {
				t.CPU = c
			}
		}
	}
	if len(t.Items) == 0 && acpiMax > 0 {
		t.Items = append(t.Items, TempItem{"acpi", acpiMax})
		t.Max, t.MaxName = acpiMax, "acpi"
	}
	sort.SliceStable(t.Items, func(i, j int) bool { return kindRank(t.Items[i].Name) < kindRank(t.Items[j].Name) })
	return t
}

func kindRank(k string) int {
	switch k {
	case "cpu":
		return 0
	case "gpu":
		return 1
	case "nvme":
		return 2
	case "wifi":
		return 3
	case "pch":
		return 4
	}
	return 9
}
