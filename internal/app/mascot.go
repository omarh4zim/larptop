package app

import (
	"fmt"
	"math"
)

type mood int

const (
	moodChill mood = iota
	moodHappy
	moodBusy
	moodHot
	moodStressed
	moodWorried
	moodPanic
	moodSleepy
	moodReact
)

// mascot is the little face in the header. Its expression follows the
// server's state, and it reacts to events for a few seconds.
type mascot struct {
	mood       mood
	text       string
	lv         level
	nextBlink  float64
	blinkUntil float64
	say        string
	sayUntil   float64
	sayLv      level
}

func (ms *mascot) react(m *Model, text string, lv level, secs float64) {
	ms.say, ms.sayUntil, ms.sayLv = text, m.t+secs, lv
}

func (ms *mascot) update(m *Model) {
	if m.t >= ms.nextBlink {
		ms.blinkUntil = m.t + 0.15
		ms.nextBlink = m.t + 2.5 + 4*hash01(int(m.t*10))
	}
	ms.mood, ms.text, ms.lv = moodChill, "all chill", lvOK
	if !m.haveSnap {
		ms.mood, ms.text = moodBusy, "booting up"
		return
	}
	s := m.snap
	hour := m.now.In(m.loc).Hour()
	switch {
	case m.alerts.active["ac"]:
		ms.mood, ms.text, ms.lv = moodPanic, "ON BATTERY!", lvCrit
	case m.alerts.active["ts"]:
		ms.mood, ms.text, ms.lv = moodPanic, "TAILSCALE DOWN!", lvCrit
	case m.alerts.active["wifi"]:
		ms.mood, ms.text, ms.lv = moodPanic, "WI-FI DOWN!", lvCrit
	case s.Temps.CPU >= 80:
		ms.mood, ms.text, ms.lv = moodHot, fmt.Sprintf("running hot · %.0f°C", s.Temps.CPU), lvWarn
	case s.CPU.Total >= 85 || s.Mem.UsedPct >= 90:
		ms.mood, ms.text, ms.lv = moodStressed, "under pressure", lvWarn
	case s.CPU.Total >= 40:
		ms.mood, ms.text = moodBusy, "working hard"
	case m.health.Score < 75:
		ms.mood, ms.text, ms.lv = moodWorried, "needs some love", lvWarn
	case (hour < 6 || hour >= 23) && s.CPU.Total < 15:
		ms.mood, ms.text = moodSleepy, "sleepy"
	case m.health.Score >= 97:
		ms.mood, ms.text = moodHappy, "living the dream"
	case m.health.Issues > 0:
		ms.text = "all chill · " + plural(m.health.Issues, "thing", "things") + " to fix"
	}
	if m.t < ms.sayUntil {
		ms.text, ms.lv = ms.say, ms.sayLv
		if ms.mood != moodPanic {
			ms.mood = moodReact
		}
	}
}

func hash01(i int) float64 {
	x := uint32(i)*2654435761 + 12345
	x ^= x >> 15
	x *= 2246822519
	x ^= x >> 13
	return float64(x%1000) / 1000
}

// face returns the current expression, animated over time.
func (ms *mascot) face(m *Model) string {
	uni := m.g.Unicode
	blink := m.t < ms.blinkUntil && m.ambient()
	pick := func(u, c string) string {
		if uni {
			return u
		}
		return c
	}
	switch ms.mood {
	case moodHappy:
		if blink {
			return pick("(-ω-)", "(-_-)")
		}
		return pick("(^ω^)", "(^o^)")
	case moodBusy:
		if blink {
			return "(-_-)"
		}
		return "(ò_ó)"
	case moodHot:
		if int(m.t*3)%2 == 0 {
			return "(>_<);"
		}
		return "(>_<)'"
	case moodStressed:
		return pick("(°□°)", "(°o°)")
	case moodWorried:
		if blink {
			return "(-_-)"
		}
		return "(•_•)"
	case moodPanic:
		if int(m.t*4)%2 == 0 {
			return "(O_O)!"
		}
		return "(°o°)!"
	case moodSleepy:
		z := []string{"z", "zZ", "zZz", "zZ"}
		return "(-_-) " + z[int(m.t)%4]
	case moodReact:
		return "(•o•)"
	}
	if blink {
		return pick("(-ω-)", "(-_-)")
	}
	return pick("(•ω•)", "(^_^)")
}

// shake is a sideways jitter for panic mode.
func (ms *mascot) shake(m *Model) int {
	if ms.mood != moodPanic || !m.ambient() {
		return 0
	}
	return int(math.Round(math.Sin(m.t*40))) % 2
}
