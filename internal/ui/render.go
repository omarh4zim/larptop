package ui

import (
	"strconv"
	"strings"
)

type Profile int

const (
	TrueColor Profile = iota
	ANSI256
	ANSI16
)

func (p Profile) String() string {
	switch p {
	case TrueColor:
		return "truecolor"
	case ANSI256:
		return "256"
	}
	return "16"
}

// Renderer turns a Canvas into ANSI text. Bubble Tea diffs the result
// cell by cell, so simple full SGR resets here cost nothing on the wire.
type Renderer struct {
	Profile Profile
	// Palette is what the 16 ANSI colors look like. On the Linux console
	// we set it to the theme's colors ourselves.
	Palette *[16]Color
	// BoldBright: bright colors via bold + base color (Linux console).
	BoldBright bool
	sb         strings.Builder
}

func (r *Renderer) color(sb *strings.Builder, c Color, bg bool) {
	if !c.Set() {
		if bg {
			sb.WriteString(";49")
		} else {
			sb.WriteString(";39")
		}
		return
	}
	switch r.Profile {
	case TrueColor:
		cr, cg, cb := c.RGB()
		if bg {
			sb.WriteString(";48;2;")
		} else {
			sb.WriteString(";38;2;")
		}
		sb.WriteString(strconv.Itoa(int(cr)))
		sb.WriteByte(';')
		sb.WriteString(strconv.Itoa(int(cg)))
		sb.WriteByte(';')
		sb.WriteString(strconv.Itoa(int(cb)))
	case ANSI256:
		if bg {
			sb.WriteString(";48;5;")
		} else {
			sb.WriteString(";38;5;")
		}
		sb.WriteString(strconv.Itoa(To256(c)))
	default:
		pal := r.Palette
		if pal == nil {
			pal = &XtermPalette
		}
		n := 16
		if bg && r.BoldBright {
			n = 8 // the console can't do bright backgrounds
		}
		i := nearestN(c, pal, n)
		switch {
		case bg && i >= 8 && r.BoldBright:
			sb.WriteString(";4" + strconv.Itoa(i-8))
		case bg && i >= 8:
			sb.WriteString(";10" + strconv.Itoa(i-8))
		case bg:
			sb.WriteString(";4" + strconv.Itoa(i))
		case i >= 8 && r.BoldBright:
			sb.WriteString(";1;3" + strconv.Itoa(i-8))
		case i >= 8:
			sb.WriteString(";9" + strconv.Itoa(i-8))
		default:
			sb.WriteString(";3" + strconv.Itoa(i))
		}
	}
}

func (r *Renderer) sgr(sb *strings.Builder, c Cell) {
	sb.WriteString("\x1b[0")
	if c.A&Bold != 0 {
		sb.WriteString(";1")
	}
	if c.A&Faint != 0 && !r.BoldBright {
		sb.WriteString(";2")
	}
	if c.A&Italic != 0 && r.Profile != ANSI16 {
		sb.WriteString(";3")
	}
	if c.A&Underline != 0 {
		sb.WriteString(";4")
	}
	if c.A&Reverse != 0 {
		sb.WriteString(";7")
	}
	r.color(sb, c.FG, false)
	r.color(sb, c.BG, true)
	sb.WriteByte('m')
}

func (r *Renderer) Render(c *Canvas) string {
	sb := &r.sb
	sb.Reset()
	sb.Grow(c.W * c.H * 4)
	for y := 0; y < c.H; y++ {
		var cur Cell
		first := true
		row := c.Cells[y*c.W : (y+1)*c.W]
		for _, cell := range row {
			if cell.Ch == 0 {
				cell.Ch = ' '
			}
			if first || cell.FG != cur.FG || cell.BG != cur.BG || cell.A != cur.A {
				r.sgr(sb, cell)
				cur, first = cell, false
			}
			sb.WriteRune(cell.Ch)
		}
		sb.WriteString("\x1b[0m")
		if y < c.H-1 {
			sb.WriteByte('\n')
		}
	}
	return sb.String()
}

// ConsolePalette builds the Linux console escape that sets all 16 colors.
func ConsolePalette(pal *[16]Color) string {
	var sb strings.Builder
	for i, c := range pal {
		r, g, b := c.RGB()
		sb.WriteString("\x1b]P")
		sb.WriteString(strconv.FormatInt(int64(i), 16))
		for _, v := range []uint8{r, g, b} {
			if v < 16 {
				sb.WriteByte('0')
			}
			sb.WriteString(strconv.FormatInt(int64(v), 16))
		}
	}
	return sb.String()
}

// ConsolePaletteReset restores the console's default colors.
const ConsolePaletteReset = "\x1b]R"

// Diff writes only the cells of cur that differ from prev (what the
// terminal shows now), then makes prev a copy of cur. A full repaint
// rewrites everything. This is how larptop draws: it's far cheaper than
// handing the whole screen to a renderer as text every frame.
func (r *Renderer) Diff(prev, cur *Canvas, full bool, out *strings.Builder) {
	if prev.W != cur.W || prev.H != cur.H {
		prev.Resize(cur.W, cur.H)
		full = true
	}
	out.WriteString("\x1b[?2026h") // synchronized update: no tearing where supported
	var style Cell
	haveStyle := false
	w := cur.W
	for y := 0; y < cur.H; y++ {
		row := cur.Cells[y*w : (y+1)*w]
		old := prev.Cells[y*w : (y+1)*w]
		x := 0
		for x < w {
			if !full && row[x] == old[x] {
				x++
				continue
			}
			out.WriteString("\x1b[")
			out.WriteString(strconv.Itoa(y + 1))
			out.WriteByte(';')
			out.WriteString(strconv.Itoa(x + 1))
			out.WriteByte('H')
			for x < w {
				if !full && row[x] == old[x] {
					// Rewriting a few unchanged cells is cheaper than a
					// cursor jump; stop at a longer gap.
					gap := 0
					for x+gap < w && gap <= 4 && row[x+gap] == old[x+gap] {
						gap++
					}
					if gap > 4 || x+gap >= w {
						break
					}
				}
				c := row[x]
				if c.Ch == 0 {
					c.Ch = ' '
				}
				if !haveStyle || c.FG != style.FG || c.BG != style.BG || c.A != style.A {
					r.sgr(out, c)
					style, haveStyle = c, true
				}
				out.WriteRune(c.Ch)
				x++
			}
		}
	}
	out.WriteString("\x1b[0m\x1b[?2026l")
	copy(prev.Cells, cur.Cells)
}
