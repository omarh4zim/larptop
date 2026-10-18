// Package ui is larptop's drawing layer: a cell canvas, colors, themes,
// glyph sets for rich terminals and the bare Linux console, widgets and
// animation helpers. The app draws everything into a Canvas and the
// Renderer turns it into ANSI text for Bubble Tea.
package ui

import (
	"math"
	"strconv"
)

// Color is 0 for "terminal default", otherwise 1<<24 | 0xRRGGBB.
type Color uint32

const NoColor Color = 0

func RGB(r, g, b uint8) Color { return Color(1<<24 | uint32(r)<<16 | uint32(g)<<8 | uint32(b)) }

// Hex parses "#rrggbb". It panics on bad input; themes are compile-time data.
func Hex(s string) Color {
	if len(s) != 7 || s[0] != '#' {
		panic("bad color " + s)
	}
	v, err := strconv.ParseUint(s[1:], 16, 32)
	if err != nil {
		panic("bad color " + s)
	}
	return Color(1<<24 | uint32(v))
}

func (c Color) Set() bool { return c != 0 }

func (c Color) RGB() (r, g, b uint8) { return uint8(c >> 16), uint8(c >> 8), uint8(c) }

func lerp8(a, b uint8, t float64) uint8 {
	return uint8(math.Round(float64(a) + (float64(b)-float64(a))*t))
}

// Lerp blends from a to b. An unset color takes the other side's value.
func Lerp(a, b Color, t float64) Color {
	if !a.Set() {
		return b
	}
	if !b.Set() {
		return a
	}
	t = clamp01(t)
	ar, ag, ab := a.RGB()
	br, bg, bb := b.RGB()
	return RGB(lerp8(ar, br, t), lerp8(ag, bg, t), lerp8(ab, bb, t))
}

// Grad samples a multi-stop gradient at t in [0,1].
func Grad(stops []Color, t float64) Color {
	switch len(stops) {
	case 0:
		return NoColor
	case 1:
		return stops[0]
	}
	t = clamp01(t)
	f := t * float64(len(stops)-1)
	i := int(f)
	if i >= len(stops)-1 {
		return stops[len(stops)-1]
	}
	return Lerp(stops[i], stops[i+1], f-float64(i))
}

// GradLoop samples a gradient that wraps around, for scrolling shimmer.
func GradLoop(stops []Color, t float64) Color {
	t -= math.Floor(t)
	n := len(stops)
	if n == 0 {
		return NoColor
	}
	f := t * float64(n)
	i := int(f) % n
	return Lerp(stops[i], stops[(i+1)%n], f-math.Floor(f))
}

// Scale multiplies brightness: <1 darkens, >1 pushes toward white.
func (c Color) Scale(f float64) Color {
	if !c.Set() {
		return c
	}
	if f > 1 {
		return Lerp(c, RGB(255, 255, 255), clamp01(f-1))
	}
	r, g, b := c.RGB()
	return RGB(uint8(float64(r)*f), uint8(float64(g)*f), uint8(float64(b)*f))
}

func clamp01(t float64) float64 {
	if t < 0 {
		return 0
	}
	if t > 1 {
		return 1
	}
	return t
}

// Downsampling.

var cubeLevels = [6]int{0, 95, 135, 175, 215, 255}

func nearestCube(v uint8) int {
	best, bd := 0, 1<<30
	for i, l := range cubeLevels {
		if d := abs(int(v) - l); d < bd {
			best, bd = i, d
		}
	}
	return best
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func dist(r1, g1, b1, r2, g2, b2 int) int {
	// Cheap perceptual weighting ("redmean").
	rm := (r1 + r2) / 2
	dr, dg, db := r1-r2, g1-g2, b1-b2
	return ((512+rm)*dr*dr)>>8 + 4*dg*dg + ((767-rm)*db*db)>>8
}

// To256 maps to the xterm 256-color palette (cube or gray ramp).
func To256(c Color) int {
	r, g, b := c.RGB()
	ri, gi, bi := nearestCube(r), nearestCube(g), nearestCube(b)
	cube := 16 + 36*ri + 6*gi + bi
	cd := dist(int(r), int(g), int(b), cubeLevels[ri], cubeLevels[gi], cubeLevels[bi])
	avg := (int(r) + int(g) + int(b)) / 3
	gray := (avg - 8) / 10
	if gray < 0 {
		gray = 0
	}
	if gray > 23 {
		gray = 23
	}
	gv := 8 + gray*10
	if gd := dist(int(r), int(g), int(b), gv, gv, gv); gd < cd {
		return 232 + gray
	}
	return cube
}

// Nearest16 picks the closest entry of a 16-color palette.
func Nearest16(c Color, pal *[16]Color) int { return nearestN(c, pal, 16) }

func nearestN(c Color, pal *[16]Color, n int) int {
	r, g, b := c.RGB()
	best, bd := 7, 1<<62
	for i, p := range pal[:n] {
		pr, pg, pb := p.RGB()
		if d := dist(int(r), int(g), int(b), int(pr), int(pg), int(pb)); d < bd {
			best, bd = i, d
		}
	}
	return best
}

// XtermPalette is the usual default 16-color palette, used when we can't
// set our own.
var XtermPalette = [16]Color{
	Hex("#000000"), Hex("#cd0000"), Hex("#00cd00"), Hex("#cdcd00"), Hex("#0000ee"), Hex("#cd00cd"), Hex("#00cdcd"), Hex("#e5e5e5"),
	Hex("#7f7f7f"), Hex("#ff0000"), Hex("#00ff00"), Hex("#ffff00"), Hex("#5c5cff"), Hex("#ff00ff"), Hex("#00ffff"), Hex("#ffffff"),
}
