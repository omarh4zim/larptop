package app

import (
	"fmt"
	"math"
	"time"
)

// fmtBytes is compact binary units: 999B, 12K, 340M, 1.2G, 2.0T.
func fmtBytes(b float64) string {
	const k = 1024.0
	switch {
	case b < k:
		return fmt.Sprintf("%.0fB", b)
	case b < k*k:
		return trimUnit(b/k, "K")
	case b < k*k*k:
		return trimUnit(b/(k*k), "M")
	case b < k*k*k*k:
		return trimUnit(b/(k*k*k), "G")
	}
	return trimUnit(b/(k*k*k*k), "T")
}

func trimUnit(v float64, u string) string {
	if v < 10 {
		return fmt.Sprintf("%.1f%s", v, u)
	}
	return fmt.Sprintf("%.0f%s", v, u)
}

func fmtU(b uint64) string { return fmtBytes(float64(b)) }

// fmtRate shows bytes per second: "1.2M/s".
func fmtRate(bps float64) string { return fmtBytes(bps) + "/s" }

func fmtPct(p float64) string {
	if p > 0 && p < 1 {
		return "<1%"
	}
	return fmt.Sprintf("%.0f%%", p)
}

// fmtDur is a short human duration: 45s, 12m, 2h 8m, 3d 4h.
func fmtDur(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	s := int(d.Seconds())
	switch {
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s < 3600:
		return fmt.Sprintf("%dm", s/60)
	case s < 86400:
		if m := s % 3600 / 60; m > 0 {
			return fmt.Sprintf("%dh %dm", s/3600, m)
		}
		return fmt.Sprintf("%dh", s/3600)
	}
	if h := s % 86400 / 3600; h > 0 {
		return fmt.Sprintf("%dd %dh", s/86400, h)
	}
	return fmt.Sprintf("%dd", s/86400)
}

func fmtAgo(t, now time.Time) string {
	if t.IsZero() || t.Year() < 2000 {
		return "never"
	}
	d := now.Sub(t)
	if d < 45*time.Second {
		return "just now"
	}
	return fmtDur(d) + " ago"
}

// fmtWhen is a time relative to today: 13:36, yday 22:25, Oct 15 07:14.
func fmtWhen(t, now time.Time, loc *time.Location) string {
	t, now = t.In(loc), now.In(loc)
	y1, m1, d1 := t.Date()
	y2, m2, d2 := now.Date()
	switch {
	case y1 == y2 && m1 == m2 && d1 == d2:
		return t.Format("15:04")
	case y1 == y2 && t.YearDay() == now.YearDay()-1:
		return "yday " + t.Format("15:04")
	case now.Sub(t) < 6*24*time.Hour:
		return t.Format("Mon 15:04")
	}
	return t.Format("Jan 2 15:04")
}

func fmtCPUTime(d time.Duration) string {
	s := int(d.Seconds())
	if s < 3600 {
		return fmt.Sprintf("%d:%02d", s/60, s%60)
	}
	return fmt.Sprintf("%dh%02d", s/3600, s%3600/60)
}

func round(v float64) int { return int(math.Round(v)) }

func clampF(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }

func maxI(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minI(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}
