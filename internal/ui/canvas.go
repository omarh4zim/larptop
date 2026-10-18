package ui

import (
	"unicode/utf8"

	"github.com/mattn/go-runewidth"
)

type Attr uint8

const (
	Bold Attr = 1 << iota
	Faint
	Italic
	Underline
	Reverse
)

type Cell struct {
	Ch rune
	FG Color
	BG Color
	A  Attr
}

type Rect struct{ X, Y, W, H int }

func (r Rect) Inset(d int) Rect { return Rect{r.X + d, r.Y + d, r.W - 2*d, r.H - 2*d} }
func (r Rect) Right() int       { return r.X + r.W }
func (r Rect) Bottom() int      { return r.Y + r.H }
func (r Rect) Empty() bool      { return r.W <= 0 || r.H <= 0 }
func (r Rect) Contains(x, y int) bool {
	return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

// Canvas is a grid of cells. Every glyph we draw is one cell wide; wider
// runes from outside (process names, SSIDs) are replaced so columns line up.
type Canvas struct {
	W, H  int
	Cells []Cell
}

func NewCanvas(w, h int) *Canvas {
	c := &Canvas{}
	c.Resize(w, h)
	return c
}

func (c *Canvas) Resize(w, h int) {
	if w < 0 {
		w = 0
	}
	if h < 0 {
		h = 0
	}
	c.W, c.H = w, h
	if cap(c.Cells) >= w*h {
		c.Cells = c.Cells[:w*h]
	} else {
		c.Cells = make([]Cell, w*h)
	}
}

func (c *Canvas) Clear(bg Color) {
	for i := range c.Cells {
		c.Cells[i] = Cell{Ch: ' ', BG: bg}
	}
}

func (c *Canvas) At(x, y int) *Cell {
	if x < 0 || y < 0 || x >= c.W || y >= c.H {
		return nil
	}
	return &c.Cells[y*c.W+x]
}

// Put sets a glyph and its color, keeping the background.
func (c *Canvas) Put(x, y int, ch rune, fg Color) {
	if p := c.At(x, y); p != nil {
		p.Ch, p.FG, p.A = ch, fg, 0
	}
}

func (c *Canvas) PutA(x, y int, ch rune, fg Color, a Attr) {
	if p := c.At(x, y); p != nil {
		p.Ch, p.FG, p.A = ch, fg, a
	}
}

func (c *Canvas) PutBG(x, y int, ch rune, fg, bg Color, a Attr) {
	if p := c.At(x, y); p != nil {
		p.Ch, p.FG, p.BG, p.A = ch, fg, bg, a
	}
}

func (c *Canvas) SetBG(x, y int, bg Color) {
	if p := c.At(x, y); p != nil {
		p.BG = bg
	}
}

func (c *Canvas) SetFG(x, y int, fg Color) {
	if p := c.At(x, y); p != nil {
		p.FG = fg
	}
}

// safe replaces runes that aren't exactly one cell wide.
func safe(r rune) rune {
	if r < 0x20 || r == utf8.RuneError || r == 0x7f {
		return '?'
	}
	if r < 0x2000 {
		return r // ASCII, Latin, Greek...: always narrow
	}
	if runewidth.RuneWidth(r) != 1 {
		return '?'
	}
	return r
}

// Text draws s at (x,y) and returns the x after it.
func (c *Canvas) Text(x, y int, s string, fg Color) int { return c.TextA(x, y, s, fg, 0) }

func (c *Canvas) TextA(x, y int, s string, fg Color, a Attr) int {
	for _, r := range s {
		c.PutA(x, y, safe(r), fg, a)
		x++
	}
	return x
}

// TextMax draws at most max cells, ending with an ellipsis if cut.
func (c *Canvas) TextMax(x, y, max int, s string, fg Color, a Attr) int {
	if max <= 0 {
		return x
	}
	n := utf8.RuneCountInString(s)
	if n <= max {
		return c.TextA(x, y, s, fg, a)
	}
	i := 0
	for _, r := range s {
		if i == max-1 {
			c.PutA(x+i, y, '…', fg, a)
			return x + max
		}
		c.PutA(x+i, y, safe(r), fg, a)
		i++
	}
	return x + max
}

// TextRight right-aligns s so it ends just before x.
func (c *Canvas) TextRight(x, y int, s string, fg Color, a Attr) int {
	start := x - utf8.RuneCountInString(s)
	c.TextA(start, y, s, fg, a)
	return start
}

func (c *Canvas) TextCenter(r Rect, y int, s string, fg Color, a Attr) {
	n := utf8.RuneCountInString(s)
	c.TextA(r.X+(r.W-n)/2, y, s, fg, a)
}

func (c *Canvas) Fill(r Rect, ch rune, fg, bg Color) {
	for y := r.Y; y < r.Bottom(); y++ {
		for x := r.X; x < r.Right(); x++ {
			c.PutBG(x, y, ch, fg, bg, 0)
		}
	}
}

func (c *Canvas) FillBG(r Rect, bg Color) {
	for y := r.Y; y < r.Bottom(); y++ {
		for x := r.X; x < r.Right(); x++ {
			c.SetBG(x, y, bg)
		}
	}
}

// Blit copies src onto c with its top-left at (dx,dy).
func (c *Canvas) Blit(src *Canvas, dx, dy int) {
	for y := 0; y < src.H; y++ {
		ty := y + dy
		if ty < 0 || ty >= c.H {
			continue
		}
		for x := 0; x < src.W; x++ {
			tx := x + dx
			if tx < 0 || tx >= c.W {
				continue
			}
			c.Cells[ty*c.W+tx] = src.Cells[y*src.W+x]
		}
	}
}

// Width counts cells in s (one per rune, matching how we draw).
func Width(s string) int { return utf8.RuneCountInString(s) }
