package load

import "sort"

// Rect is one box placed in a 2D pattern: X,Y is its corner, W along the
// pattern's width, H along its height. Millimetres.
type Rect struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

// Pattern is a packing of identical a×b rectangles into a W×H area.
type Pattern struct {
	W     int    `json:"w"`
	H     int    `json:"h"`
	Count int    `json:"count"`
	Rects []Rect `json:"rects"`
}

// rasterLimit bounds the guillotine search. Beyond it the pattern falls back
// to the best uniform or two-block layout, which is still buildable.
// shortcut: very small boxes in a large area (hundreds of raster points) get the simpler fallback, upgrade only if users report a clearly better hand layout.
const rasterLimit = 260

// Pack2D finds a buildable pattern of a×b rectangles in a W×H area. With
// rotate, a rectangle may also lie b×a. The search is over guillotine
// patterns — every layout that can be cut into blocks by straight lines from
// edge to edge — which is what a person loading by hand or by pallet can
// actually follow. It is a good pattern, not a proven maximum.
func Pack2D(W, H, a, b int, rotate bool) Pattern {
	p := Pattern{W: W, H: H, Rects: []Rect{}}
	if W <= 0 || H <= 0 || a <= 0 || b <= 0 {
		return p
	}
	if !rotate || a == b {
		return grid(W, H, a, b)
	}
	sizes := []int{a, b}
	rx, ry := raster(W, sizes), raster(H, sizes)
	if len(rx) > rasterLimit || len(ry) > rasterLimit {
		return twoBlock(W, H, a, b)
	}
	g := &guillotine{rx: rx, ry: ry, a: a, b: b}
	g.solve()
	p.Rects = g.build(len(rx)-1, len(ry)-1, 0, 0, nil)
	p.Count = len(p.Rects)
	return p
}

// grid is a uniform layout of a (along W) × b (along H).
func grid(W, H, a, b int) Pattern {
	p := Pattern{W: W, H: H, Rects: []Rect{}}
	if a <= 0 || b <= 0 {
		return p
	}
	for x := 0; x+a <= W; x += a {
		for y := 0; y+b <= H; y += b {
			p.Rects = append(p.Rects, Rect{x, y, a, b})
		}
	}
	p.Count = len(p.Rects)
	return p
}

// twoBlock tries every split of the area into two uniform blocks of opposite
// orientation, across either axis, and keeps the best.
func twoBlock(W, H, a, b int) Pattern {
	best := grid(W, H, a, b)
	consider := func(p Pattern) {
		if p.Count > best.Count {
			best = p
		}
	}
	consider(grid(W, H, b, a))
	for _, o := range [][2]int{{a, b}, {b, a}} {
		for x := o[0]; x < W; x += o[0] {
			left, right := grid(x, H, o[0], o[1]), grid(W-x, H, o[1], o[0])
			consider(join(W, H, left, right, x, 0))
		}
		for y := o[1]; y < H; y += o[1] {
			low, high := grid(W, y, o[0], o[1]), grid(W, H-y, o[1], o[0])
			consider(join(W, H, low, high, 0, y))
		}
	}
	return best
}

func join(W, H int, first, second Pattern, dx, dy int) Pattern {
	p := Pattern{W: W, H: H, Rects: append([]Rect{}, first.Rects...)}
	for _, r := range second.Rects {
		p.Rects = append(p.Rects, Rect{r.X + dx, r.Y + dy, r.W, r.H})
	}
	p.Count = len(p.Rects)
	return p
}

// raster lists every length up to max that is a sum of whole box sides: the
// only places a guillotine cut needs to be tried.
func raster(max int, sizes []int) []int {
	seen := map[int]bool{0: true}
	frontier := []int{0}
	for len(frontier) > 0 && len(seen) <= rasterLimit+1 {
		var next []int
		for _, v := range frontier {
			for _, s := range sizes {
				if n := v + s; n <= max && !seen[n] {
					seen[n] = true
					next = append(next, n)
				}
			}
		}
		frontier = next
	}
	out := make([]int, 0, len(seen))
	for v := range seen {
		out = append(out, v)
	}
	sort.Ints(out)
	if out[len(out)-1] != max {
		out = append(out, max) // the full extent itself, so leftover edges are kept
	}
	return out
}

const (
	pickNone = iota
	pickGridA
	pickGridB
	pickV
	pickH
)

type cell struct {
	n    int
	pick int
	at   int // cut index for pickV / pickH
}

type guillotine struct {
	rx, ry []int
	a, b   int
	f      [][]cell
}

// down returns the index of the largest raster value not above v.
func down(r []int, v int) int {
	return sort.Search(len(r), func(i int) bool { return r[i] > v }) - 1
}

func (g *guillotine) solve() {
	g.f = make([][]cell, len(g.rx))
	for i := range g.f {
		g.f[i] = make([]cell, len(g.ry))
	}
	for i := range g.rx {
		for j := range g.ry {
			x, y := g.rx[i], g.ry[j]
			best := cell{}
			if n := (x / g.a) * (y / g.b); n > best.n {
				best = cell{n: n, pick: pickGridA}
			}
			if n := (x / g.b) * (y / g.a); n > best.n {
				best = cell{n: n, pick: pickGridB}
			}
			for k := 1; k < i && 2*g.rx[k] <= x; k++ {
				n := g.f[k][j].n + g.f[down(g.rx, x-g.rx[k])][j].n
				if n > best.n {
					best = cell{n: n, pick: pickV, at: k}
				}
			}
			for k := 1; k < j && 2*g.ry[k] <= y; k++ {
				n := g.f[i][k].n + g.f[i][down(g.ry, y-g.ry[k])].n
				if n > best.n {
					best = cell{n: n, pick: pickH, at: k}
				}
			}
			g.f[i][j] = best
		}
	}
}

func (g *guillotine) build(i, j, ox, oy int, out []Rect) []Rect {
	if out == nil {
		out = []Rect{}
	}
	c := g.f[i][j]
	x, y := g.rx[i], g.ry[j]
	switch c.pick {
	case pickGridA:
		for _, r := range grid(x, y, g.a, g.b).Rects {
			out = append(out, Rect{r.X + ox, r.Y + oy, r.W, r.H})
		}
	case pickGridB:
		for _, r := range grid(x, y, g.b, g.a).Rects {
			out = append(out, Rect{r.X + ox, r.Y + oy, r.W, r.H})
		}
	case pickV:
		w := g.rx[c.at]
		out = g.build(c.at, j, ox, oy, out)
		out = g.build(down(g.rx, x-w), j, ox+w, oy, out)
	case pickH:
		h := g.ry[c.at]
		out = g.build(i, c.at, ox, oy, out)
		out = g.build(i, down(g.ry, y-h), ox, oy+h, out)
	}
	return out
}

// Valid reports whether every rectangle lies inside the area and no two
// overlap. The tests hold every pattern the planner can produce to it.
func (p Pattern) Valid() bool {
	for i, r := range p.Rects {
		if r.X < 0 || r.Y < 0 || r.X+r.W > p.W || r.Y+r.H > p.H || r.W <= 0 || r.H <= 0 {
			return false
		}
		for _, s := range p.Rects[i+1:] {
			if r.X < s.X+s.W && s.X < r.X+r.W && r.Y < s.Y+s.H && s.Y < r.Y+r.H {
				return false
			}
		}
	}
	return len(p.Rects) == p.Count
}
