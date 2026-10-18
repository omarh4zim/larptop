package ui

import "math"

type BoxStyle struct {
	Title   string
	Right   string
	Border  Color
	TitleFG Color
	RightFG Color
	Heavy   bool
	Fill    Color // background inside the box; NoColor leaves it alone
}

// Box draws a panel border with a title on the top edge and returns the
// area inside it.
func Box(c *Canvas, r Rect, g *Glyphs, s BoxStyle) Rect {
	if r.W < 2 || r.H < 2 {
		return Rect{}
	}
	tl, tr, bl, br, hz, vt := g.TL, g.TR, g.BL, g.BR, g.H, g.V
	if s.Heavy {
		tl, tr, bl, br, hz, vt = g.HTL, g.HTR, g.HBL, g.HBR, g.HH, g.HV
	}
	if s.Fill.Set() {
		c.FillBG(r, s.Fill)
	}
	x2, y2 := r.Right()-1, r.Bottom()-1
	for x := r.X + 1; x < x2; x++ {
		c.Put(x, r.Y, hz, s.Border)
		c.Put(x, y2, hz, s.Border)
	}
	for y := r.Y + 1; y < y2; y++ {
		c.Put(r.X, y, vt, s.Border)
		c.Put(x2, y, vt, s.Border)
	}
	c.Put(r.X, r.Y, tl, s.Border)
	c.Put(x2, r.Y, tr, s.Border)
	c.Put(r.X, y2, bl, s.Border)
	c.Put(x2, y2, br, s.Border)
	room := r.W - 4
	if s.Right != "" && room > 6 {
		rw := Width(s.Right) + 2
		if rw > room/2 && Width(s.Title)+2 > room/2 {
			rw = room / 2
		}
		start := r.Right() - 2 - rw
		c.Put(start, r.Y, ' ', s.Border)
		c.TextMax(start+1, r.Y, rw-2, s.Right, s.RightFG, 0)
		c.Put(start+rw-1, r.Y, ' ', s.Border)
		room -= rw + 1
	}
	if s.Title != "" && room > 2 {
		c.Put(r.X+1, r.Y, hz, s.Border)
		c.Put(r.X+2, r.Y, ' ', s.Border)
		end := c.TextMax(r.X+3, r.Y, room-2, s.Title, s.TitleFG, Bold)
		c.Put(end, r.Y, ' ', s.Border)
	}
	return r.Inset(1)
}

// HBar draws a horizontal bar w cells wide, filled to frac. col(t) colors
// the cell at position t (0 = left end, 1 = right end), which makes the bar
// change color as it grows.
func HBar(c *Canvas, x, y, w int, frac float64, g *Glyphs, col func(t float64) Color, track, trackFG Color) {
	if w <= 0 {
		return
	}
	frac = clamp01(frac)
	cells := frac * float64(w)
	full := int(cells)
	part := cells - float64(full)
	for i := 0; i < w; i++ {
		t := (float64(i) + 0.5) / float64(w)
		var r rune
		switch {
		case i < full:
			r = g.Full
		case i == full && part > 0 && g.Left8 != nil:
			r = g.Left8[int(part*8)]
		case i == full && part > 0:
			r = g.Quarter[int(part*4)]
		}
		switch {
		case r != 0 && r != ' ':
			c.PutBG(x+i, y, r, col(t), track, 0)
		case g.Unicode:
			c.PutBG(x+i, y, ' ', trackFG, track, 0)
		default:
			c.PutBG(x+i, y, g.Mid, trackFG, track, 0)
		}
	}
}

var (
	brailleLeft  = [5]rune{0, 0x40, 0x44, 0x46, 0x47}
	brailleRight = [5]rune{0, 0x80, 0xA0, 0xB0, 0xB8}
)

// Graph draws vals (each 0..1, newest last) as a filled area chart in r.
// Negative values mean "no data" and leave a gap. col(y) colors each row
// by its height (0 = bottom, 1 = top).
func Graph(c *Canvas, r Rect, vals []float64, g *Glyphs, col func(y float64) Color) {
	if r.Empty() {
		return
	}
	per := 1
	if g.Braille {
		per = 2
	}
	need := r.W * per
	sample := func(i int) float64 {
		j := len(vals) - need + i
		if j < 0 || j >= len(vals) {
			return -1
		}
		return vals[j]
	}
	levelsPerRow := 4
	total := r.H * levelsPerRow
	level := func(v float64) int {
		if v < 0 {
			return -1
		}
		l := int(math.Round(clamp01(v) * float64(total)))
		if l == 0 && v > 0.004 {
			l = 1
		}
		return l
	}
	rowCols := make([]Color, r.H)
	for ry := range rowCols {
		rowCols[ry] = col((float64(r.H-1-ry) + 0.5) / float64(r.H))
	}
	for cx := 0; cx < r.W; cx++ {
		var la, lb int
		if per == 2 {
			la, lb = level(sample(2*cx)), level(sample(2*cx+1))
		} else {
			la = level(sample(cx))
			lb = la
		}
		for ry := 0; ry < r.H; ry++ {
			base := (r.H - 1 - ry) * levelsPerRow
			rowCol := rowCols[ry]
			x, y := r.X+cx, r.Y+ry
			if per == 2 {
				na := clampInt(la-base, 0, 4)
				nb := clampInt(lb-base, 0, 4)
				if na == 0 && nb == 0 {
					continue
				}
				c.Put(x, y, 0x2800+brailleLeft[na]+brailleRight[nb], rowCol)
				continue
			}
			n := la - base
			switch {
			case n >= 4:
				c.Put(x, y, g.Full, rowCol)
			case n >= 3:
				c.Put(x, y, g.Shade[len(g.Shade)-2], rowCol)
			case n >= 1:
				c.Put(x, y, g.Shade[1], rowCol)
			}
		}
	}
}

// Spark draws a one-row sparkline of vals (0..1), newest last.
func Spark(c *Canvas, x, y, w int, vals []float64, g *Glyphs, col func(v float64) Color) {
	for i := 0; i < w; i++ {
		j := len(vals) - w + i
		if j < 0 {
			continue
		}
		v := vals[j]
		if v < 0 {
			continue
		}
		v = clamp01(v)
		if g.Low8 != nil {
			l := int(math.Round(v * 7))
			c.Put(x+i, y, g.Low8[l], col(v))
		} else {
			l := int(math.Round(v * float64(len(g.Shade)-1)))
			if l == 0 {
				c.Put(x+i, y, g.Mid, col(v))
			} else {
				c.Put(x+i, y, g.Shade[l], col(v))
			}
		}
	}
}

// SignalBars draws a 4-step strength meter. lit(i) colors bar i (0..3).
func SignalBars(c *Canvas, x, y int, quality float64, g *Glyphs, lit func(i int) Color, off Color) int {
	n := int(math.Ceil(clamp01(quality/100) * 4))
	glyphs := []rune{'▂', '▄', '▆', '█'}
	if !g.Unicode {
		glyphs = []rune{'■', '■', '■', '■'}
	}
	for i := 0; i < 4; i++ {
		col := off
		if i < n {
			col = lit(i)
		}
		c.Put(x+i, y, glyphs[i], col)
	}
	return x + 4
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// Stack splits r vertically into rows with the given heights; a height of
// 0 takes an equal share of what's left.
func Stack(r Rect, heights ...int) []Rect {
	fixed, flex := 0, 0
	for _, h := range heights {
		if h > 0 {
			fixed += h
		} else {
			flex++
		}
	}
	rest := r.H - fixed
	out := make([]Rect, len(heights))
	y := r.Y
	for i, h := range heights {
		if h <= 0 {
			h = 0
			if flex > 0 && rest > 0 {
				h = rest / flex
				rest -= h
				flex--
			}
		}
		out[i] = Rect{r.X, y, r.W, h}
		y += h
	}
	return out
}

// Columns splits r horizontally by weights.
func Columns(r Rect, weights ...float64) []Rect {
	var sum float64
	for _, w := range weights {
		sum += w
	}
	out := make([]Rect, len(weights))
	x := r.X
	for i, w := range weights {
		cw := int(math.Round(float64(r.W) * w / sum))
		if i == len(weights)-1 {
			cw = r.Right() - x
		}
		out[i] = Rect{x, r.Y, cw, r.H}
		x += cw
	}
	return out
}
