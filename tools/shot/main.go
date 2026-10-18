// shot turns captured ANSI terminal output (larptop --snapshot, or
// `tmux capture-pane -e -p`) into a PNG so the design can be checked by eye.
// Dev tool only; it isn't part of larptop.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"os"
	"strconv"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

type cell struct {
	r      rune
	fg, bg color.RGBA
	bold   bool
	dim    bool
}

var xterm16 = []string{"000000", "cd0000", "00cd00", "cdcd00", "0000ee", "cd00cd", "00cdcd", "e5e5e5",
	"7f7f7f", "ff0000", "00ff00", "ffff00", "5c5cff", "ff00ff", "00ffff", "ffffff"}

func hexc(s string) color.RGBA {
	s = strings.TrimPrefix(s, "#")
	v, _ := strconv.ParseUint(s, 16, 32)
	return color.RGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}
}

func c256(n int, pal []color.RGBA) color.RGBA {
	switch {
	case n < 16:
		return pal[n]
	case n < 232:
		n -= 16
		lv := []uint8{0, 95, 135, 175, 215, 255}
		return color.RGBA{lv[n/36], lv[n/6%6], lv[n%6], 255}
	}
	g := uint8(8 + (n-232)*10)
	return color.RGBA{g, g, g, 255}
}

func parse(data string, defFG, defBG color.RGBA, pal []color.RGBA, boldBright bool) [][]cell {
	var rows [][]cell
	row := []cell{}
	fg, bg := defFG, defBG
	fgIdx := -1
	bold, dim := false, false
	rs := []rune(data)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case r == 0x1b && i+1 < len(rs) && rs[i+1] == '[':
			j := i + 2
			for j < len(rs) && !(rs[j] >= 0x40 && rs[j] <= 0x7e) {
				j++
			}
			if j >= len(rs) {
				i = j
				continue
			}
			if rs[j] == 'm' {
				params := strings.Split(string(rs[i+2:j]), ";")
				for k := 0; k < len(params); k++ {
					p, _ := strconv.Atoi(params[k])
					if params[k] == "" {
						p = 0
					}
					switch {
					case p == 0:
						fg, bg, bold, dim, fgIdx = defFG, defBG, false, false, -1
					case p == 1:
						bold = true
						if boldBright && fgIdx >= 0 && fgIdx < 8 {
							fg = pal[fgIdx+8]
						}
					case p == 2:
						dim = true
					case p == 22:
						bold, dim = false, false
					case p >= 30 && p <= 37:
						fgIdx = p - 30
						fg = pal[fgIdx]
						if bold && boldBright {
							fg = pal[fgIdx+8]
						}
					case p == 39:
						fg, fgIdx = defFG, -1
					case p >= 40 && p <= 47:
						bg = pal[p-40]
					case p == 49:
						bg = defBG
					case p >= 90 && p <= 97:
						fg = pal[p-90+8]
					case p >= 100 && p <= 107:
						bg = pal[p-100+8]
					case (p == 38 || p == 48) && k+1 < len(params):
						mode, _ := strconv.Atoi(params[k+1])
						var c color.RGBA
						if mode == 2 && k+4 < len(params) {
							rr, _ := strconv.Atoi(params[k+2])
							gg, _ := strconv.Atoi(params[k+3])
							bb, _ := strconv.Atoi(params[k+4])
							c = color.RGBA{uint8(rr), uint8(gg), uint8(bb), 255}
							k += 4
						} else if mode == 5 && k+2 < len(params) {
							n, _ := strconv.Atoi(params[k+2])
							c = c256(n, pal)
							k += 2
						}
						if p == 38 {
							fg, fgIdx = c, -1
						} else {
							bg = c
						}
					}
				}
			}
			i = j
		case r == 0x1b:
			// Other escapes (OSC etc.): skip to BEL or ST.
			j := i + 1
			for j < len(rs) && rs[j] != 0x07 && !(rs[j] == '\\' && rs[j-1] == 0x1b) {
				j++
			}
			i = j
		case r == '\n':
			rows = append(rows, row)
			row = []cell{}
		case r == '\r':
		default:
			row = append(row, cell{r: r, fg: fg, bg: bg, bold: bold, dim: dim})
		}
	}
	if len(row) > 0 {
		rows = append(rows, row)
	}
	return rows
}

func blend(a, b color.RGBA, t float64) color.RGBA {
	l := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*t) }
	return color.RGBA{l(a.R, b.R), l(a.G, b.G), l(a.B, b.B), 255}
}

func fill(img *image.RGBA, x0, y0, x1, y1 int, c color.RGBA) {
	draw.Draw(img, image.Rect(x0, y0, x1, y1), &image.Uniform{c}, image.Point{}, draw.Src)
}

var quads = map[rune]int{'▖': 4, '▗': 8, '▘': 1, '▙': 1 | 4 | 8, '▚': 1 | 8, '▛': 1 | 2 | 4, '▜': 1 | 2 | 8, '▝': 2, '▞': 2 | 4, '▟': 2 | 4 | 8}

// procedural draws block, shade and braille glyphs exactly, so they tile
// with no gaps like they do in a real terminal.
func procedural(img *image.RGBA, x, y, w, h int, c cell) bool {
	r, fg, bg := c.r, c.fg, c.bg
	switch {
	case r == '█':
		fill(img, x, y, x+w, y+h, fg)
	case r == '▀':
		fill(img, x, y, x+w, y+h/2, fg)
	case r == '▄':
		fill(img, x, y+h/2, x+w, y+h, fg)
	case r == '▐':
		fill(img, x+w/2, y, x+w, y+h, fg)
	case r == '▔':
		fill(img, x, y, x+w, y+h/8, fg)
	case r == '▕':
		fill(img, x+w*7/8, y, x+w, y+h, fg)
	case r >= 0x2581 && r <= 0x2587:
		n := int(r-0x2580) * h / 8
		fill(img, x, y+h-n, x+w, y+h, fg)
	case r >= 0x2589 && r <= 0x258F:
		n := int(0x2590-r) * w / 8
		fill(img, x, y, x+n, y+h, fg)
	case r == '▌':
		fill(img, x, y, x+w/2, y+h, fg)
	case r == '░' || r == '▒' || r == '▓':
		t := map[rune]float64{'░': 0.25, '▒': 0.5, '▓': 0.75}[r]
		fill(img, x, y, x+w, y+h, blend(bg, fg, t))
	case quads[r] != 0:
		q := quads[r]
		if q&1 != 0 {
			fill(img, x, y, x+w/2, y+h/2, fg)
		}
		if q&2 != 0 {
			fill(img, x+w/2, y, x+w, y+h/2, fg)
		}
		if q&4 != 0 {
			fill(img, x, y+h/2, x+w/2, y+h, fg)
		}
		if q&8 != 0 {
			fill(img, x+w/2, y+h/2, x+w, y+h, fg)
		}
	case r >= 0x2800 && r <= 0x28FF:
		b := int(r - 0x2800)
		dots := [][3]int{{0, 0, 0x01}, {0, 1, 0x02}, {0, 2, 0x04}, {1, 0, 0x08}, {1, 1, 0x10}, {1, 2, 0x20}, {0, 3, 0x40}, {1, 3, 0x80}}
		dw, dh := w/2, h/4
		rad := dw / 3
		if rad < 1 {
			rad = 1
		}
		for _, d := range dots {
			if b&d[2] == 0 {
				continue
			}
			cx, cy := x+d[0]*dw+dw/2, y+d[1]*dh+dh/2
			fill(img, cx-rad, cy-rad, cx+rad+1, cy+rad+1, fg)
		}
	default:
		return false
	}
	return true
}

func main() {
	in := flag.String("in", "-", "ANSI input file")
	out := flag.String("out", "shot.png", "PNG output")
	size := flag.Float64("size", 15, "font size in px")
	defBG := flag.String("bg", "#0c0c0c", "terminal default background")
	defFG := flag.String("fg", "#cccccc", "terminal default foreground")
	palette := flag.String("palette", "", "16 comma-separated hex colors (default xterm)")
	boldBright := flag.Bool("boldbright", false, "bold makes colors 0-7 bright, like the Linux console")
	fontDir := flag.String("fonts", "/usr/share/fonts/truetype/dejavu", "where DejaVuSansMono*.ttf live")
	flag.Parse()

	var r io.Reader = os.Stdin
	if *in != "-" {
		f, err := os.Open(*in)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		defer f.Close()
		r = f
	}
	data, _ := io.ReadAll(bufio.NewReader(r))
	pal := make([]color.RGBA, 16)
	for i, s := range xterm16 {
		pal[i] = hexc(s)
	}
	if *palette != "" {
		for i, s := range strings.Split(*palette, ",") {
			if i < 16 {
				pal[i] = hexc(s)
			}
		}
	}
	rows := parse(string(data), hexc(*defFG), hexc(*defBG), pal, *boldBright)
	cols := 0
	for _, row := range rows {
		if len(row) > cols {
			cols = len(row)
		}
	}
	load := func(name string) font.Face {
		b, err := os.ReadFile(*fontDir + "/" + name)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		f, err := opentype.Parse(b)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		face, _ := opentype.NewFace(f, &opentype.FaceOptions{Size: *size, DPI: 72, Hinting: font.HintingFull})
		return face
	}
	regular, bold := load("DejaVuSansMono.ttf"), load("DejaVuSansMono-Bold.ttf")
	adv, _ := regular.GlyphAdvance('M')
	cw := adv.Ceil()
	met := regular.Metrics()
	ch := (met.Ascent + met.Descent).Ceil() + 1
	img := image.NewRGBA(image.Rect(0, 0, cols*cw, len(rows)*ch))
	fill(img, 0, 0, cols*cw, len(rows)*ch, hexc(*defBG))
	for y, row := range rows {
		for x, c := range row {
			px, py := x*cw, y*ch
			fill(img, px, py, px+cw, py+ch, c.bg)
			if c.r == ' ' {
				continue
			}
			fg := c.fg
			if c.dim {
				fg = blend(c.bg, fg, 0.6)
				c.fg = fg
			}
			if procedural(img, px, py, cw, ch, c) {
				continue
			}
			face := regular
			if c.bold {
				face = bold
			}
			d := &font.Drawer{Dst: img, Src: &image.Uniform{fg}, Face: face,
				Dot: fixed.Point26_6{X: fixed.I(px), Y: fixed.I(py) + met.Ascent}}
			d.DrawString(string(c.r))
		}
	}
	f, err := os.Create(*out)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer f.Close()
	_ = png.Encode(f, img)
	fmt.Printf("%s: %dx%d cells, %dx%d px\n", *out, cols, len(rows), cols*cw, len(rows)*ch)
}
