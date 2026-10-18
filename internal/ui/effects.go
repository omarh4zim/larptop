package ui

import (
	"math"
	"math/rand"
)

// ScrambleGlyphs are what text looks like before it "decrypts".
func ScrambleGlyphs(g *Glyphs) []rune {
	s := []rune("!<>-_\\/[]{}=+*^?#$%&@01")
	if g.Unicode {
		s = append(s, '░', '▒', '▓', '▚', '▞', '¦', '§', '¤')
	} else if g.Shade != nil && g.Shade[1] != '.' {
		s = append(s, '░', '▒', '¦', '§', '¤')
	}
	return s
}

// Rain is digital rain for chill mode.
type Rain struct {
	w, h   int
	drops  []rainDrop
	glyphs []rune
	rng    *rand.Rand
	frame  int
}

type rainDrop struct {
	x       int
	y       float64
	speed   float64
	length  int
	seed    int
	waiting float64
}

func NewRain(w, h int, g *Glyphs) *Rain {
	r := &Rain{rng: rand.New(rand.NewSource(42))}
	r.glyphs = []rune("0123456789ABCDEF<>/\\|=+*:.-$#@%&")
	if g.Unicode {
		r.glyphs = append(r.glyphs, '¦', '§', '¤', 'Ξ', 'Σ', 'Ψ', 'λ', 'ψ', 'ζ')
	}
	r.Resize(w, h)
	return r
}

func (r *Rain) Resize(w, h int) {
	if w == r.w && h == r.h {
		return
	}
	r.w, r.h = w, h
	r.drops = r.drops[:0]
	for x := 0; x < w; x++ {
		if r.rng.Float64() < 0.55 {
			r.drops = append(r.drops, r.newDrop(x, true))
		}
	}
}

func (r *Rain) newDrop(x int, scatter bool) rainDrop {
	d := rainDrop{x: x, speed: 6 + r.rng.Float64()*18, length: 5 + r.rng.Intn(maxInt(6, r.h/2)), seed: r.rng.Int()}
	if scatter {
		d.y = r.rng.Float64() * float64(r.h+d.length)
	} else {
		d.y = -r.rng.Float64() * float64(r.h/2)
		d.waiting = r.rng.Float64() * 1.5
	}
	return d
}

func (r *Rain) Step(dt float64) {
	r.frame++
	for i := range r.drops {
		d := &r.drops[i]
		if d.waiting > 0 {
			d.waiting -= dt
			continue
		}
		d.y += d.speed * dt
		if int(d.y)-d.length > r.h {
			*d = r.newDrop(d.x, false)
		}
	}
}

func (r *Rain) Draw(c *Canvas, th *Theme) {
	for _, d := range r.drops {
		head := int(d.y)
		for k := 0; k < d.length; k++ {
			y := head - k
			if y < 0 || y >= r.h {
				continue
			}
			// Most cells keep their glyph; a few flicker.
			flick := 0
			if Hash(d.x, y, d.seed) < 0.15 {
				flick = r.frame / 3
			}
			g := r.glyphs[int(Hash(d.x, y+flick*31, d.seed)*float64(len(r.glyphs)))]
			var col Color
			switch {
			case k == 0:
				col = th.Rain[0]
			case k < 3:
				col = Lerp(th.Rain[0], th.Rain[1], float64(k)/3)
			default:
				t := float64(k-3) / float64(maxInt(1, d.length-3))
				col = Lerp(th.Rain[1], th.Rain[2], t)
			}
			a := Attr(0)
			if k == 0 {
				a = Bold
			}
			c.PutA(d.x, y, g, col, a)
		}
	}
}

// Stars is a 3D starfield flying at the viewer.
type Stars struct {
	stars []star
	rng   *rand.Rand
}

type star struct{ x, y, z, pz float64 }

func NewStars(n int) *Stars {
	s := &Stars{rng: rand.New(rand.NewSource(7))}
	for i := 0; i < n; i++ {
		st := s.spawn()
		st.z = 0.05 + s.rng.Float64()*0.95
		st.pz = st.z
		s.stars = append(s.stars, st)
	}
	return s
}

func (s *Stars) spawn() star {
	return star{x: s.rng.Float64()*2 - 1, y: s.rng.Float64()*2 - 1, z: 1, pz: 1}
}

func (s *Stars) Step(dt float64) {
	for i := range s.stars {
		st := &s.stars[i]
		st.pz = st.z
		st.z -= dt * 0.28
		if st.z <= 0.03 {
			*st = s.spawn()
		}
	}
}

func (s *Stars) Draw(c *Canvas, th *Theme, g *Glyphs) {
	cx, cy := float64(c.W)/2, float64(c.H)/2
	for _, st := range s.stars {
		sx := cx + st.x/st.z*cx*0.6
		sy := cy + st.y/st.z*cy*0.6
		x, y := int(sx), int(sy)
		if x < 0 || y < 0 || x >= c.W || y >= c.H {
			continue
		}
		near := 1 - st.z
		var ch rune
		switch {
		case near > 0.85:
			ch = '@'
			if g.Unicode {
				ch = '✦'
			}
		case near > 0.65:
			ch = '*'
		case near > 0.4:
			ch = '+'
		case near > 0.2:
			ch = g.Bullet
		default:
			ch = g.Mid
		}
		col := Lerp(th.Faint, Grad(th.Logo, Hash(int(st.x*1000), int(st.y*1000), 3)), math.Min(1, near*1.4))
		if near > 0.75 {
			col = col.Scale(1.4)
		}
		c.Put(x, y, ch, col)
		// Streak toward the center for close, fast stars.
		if near > 0.55 {
			px := int(cx + st.x/st.pz*cx*0.6)
			py := int(cy + st.y/st.pz*cy*0.6)
			if (px != x || py != y) && px >= 0 && py >= 0 && px < c.W && py < c.H {
				c.Put(px, py, g.Mid, col.Scale(0.6))
			}
		}
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
