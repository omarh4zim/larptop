package ui

import "math"

// Spring eases a value toward its target with a little overshoot, so bars
// glide instead of jumping. It starts at 0, which makes everything grow in
// on startup.
type Spring struct {
	Pos, Vel, Target float64
}

const (
	springK = 140.0 // stiffness
	springD = 19.0  // damping; critical would be ~23.7, so this overshoots a touch
)

func (s *Spring) Set(target float64) { s.Target = target }

func (s *Spring) Snap(v float64) { s.Pos, s.Vel, s.Target = v, 0, v }

func (s *Spring) Step(dt float64) {
	if dt > 0.25 {
		dt = 0.25
	}
	// Fixed small substeps keep it stable at any frame rate.
	for dt > 0 {
		h := math.Min(dt, 1.0/120)
		a := springK*(s.Target-s.Pos) - springD*s.Vel
		s.Vel += a * h
		s.Pos += s.Vel * h
		dt -= h
	}
	if !s.Moving() {
		s.Pos, s.Vel = s.Target, 0
	}
}

// Moving reports whether the spring still needs frames. Springs hold 0-100
// values (percent, °C), where a tenth is far below what a bar can show.
func (s *Spring) Moving() bool {
	return math.Abs(s.Target-s.Pos) > 0.1 || math.Abs(s.Vel) > 0.3
}

func EaseOutCubic(t float64) float64 {
	t = clamp01(t)
	return 1 - math.Pow(1-t, 3)
}

func EaseInOutCubic(t float64) float64 {
	t = clamp01(t)
	if t < 0.5 {
		return 4 * t * t * t
	}
	return 1 - math.Pow(-2*t+2, 3)/2
}

func EaseOutBack(t float64) float64 {
	t = clamp01(t)
	const c1 = 1.70158
	const c3 = c1 + 1
	return 1 + c3*math.Pow(t-1, 3) + c1*math.Pow(t-1, 2)
}

// Pulse goes 0 -> 1 -> 0 smoothly with the given period in seconds.
func Pulse(t, period float64) float64 {
	return 0.5 - 0.5*math.Cos(2*math.Pi*t/period)
}

// Hash gives a stable pseudo-random value in [0,1) for a cell and seed.
func Hash(x, y, seed int) float64 {
	h := uint32(x)*374761393 + uint32(y)*668265263 + uint32(seed)*2246822519
	h = (h ^ (h >> 13)) * 1274126177
	h ^= h >> 16
	return float64(h) / float64(1<<32)
}
