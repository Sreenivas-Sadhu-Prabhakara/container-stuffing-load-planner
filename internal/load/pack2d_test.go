package load

import (
	"math/rand"
	"testing"
)

func TestPack2DGridAndRotation(t *testing.T) {
	// 400×300 cartons on a 1200×800 deck: 6 lying one way, 8 the other — 8 is
	// also the area bound, so nothing better exists.
	if p := Pack2D(1200, 800, 400, 300, false); p.Count != 6 || !p.Valid() {
		t.Fatalf("no rotation: %d", p.Count)
	}
	if p := Pack2D(1200, 800, 400, 300, true); p.Count != 8 || !p.Valid() {
		t.Fatalf("with rotation: %d", p.Count)
	}
}

func TestPack2DMixedBeatsUniform(t *testing.T) {
	// A 1100×1100 deck with 500×300 boxes: uniform layouts give 2×3 = 6;
	// a mixed guillotine layout gives at least 7.
	uniform := max(grid(1100, 1100, 500, 300).Count, grid(1100, 1100, 300, 500).Count)
	p := Pack2D(1100, 1100, 500, 300, true)
	if !p.Valid() || p.Count <= uniform {
		t.Fatalf("mixed %d, uniform %d", p.Count, uniform)
	}
	if bound := 1100 * 1100 / (500 * 300); p.Count > bound {
		t.Fatalf("%d beats the area bound %d", p.Count, bound)
	}
}

func TestPack2DEuroPalletsIn40(t *testing.T) {
	// 40' floor less a 50 mm / 20 mm allowance takes EUR pallets; the area
	// bound is 29, practice says 23 to 25.
	p := Pack2D(12032-50, 2352-20, 1200, 800, true)
	if !p.Valid() || p.Count < 23 || p.Count > 29 {
		t.Fatalf("EUR pallets in a 40': %d", p.Count)
	}
}

func TestPack2DNothingFits(t *testing.T) {
	if p := Pack2D(100, 100, 200, 50, true); p.Count != 0 || len(p.Rects) != 0 {
		t.Fatalf("an oversize box was placed: %+v", p)
	}
	if p := Pack2D(0, 100, 10, 10, true); p.Count != 0 {
		t.Fatal("placed in a zero area")
	}
}

// Every pattern, for many random boxes and areas, is inside the area, has no
// overlap and stays under the area bound — including the fallback path for
// small boxes.
func TestPack2DAlwaysValid(t *testing.T) {
	r := rand.New(rand.NewSource(174))
	for i := 0; i < 300; i++ {
		W, H := 200+r.Intn(2400), 200+r.Intn(2400)
		a, b := 30+r.Intn(700), 30+r.Intn(700)
		p := Pack2D(W, H, a, b, true)
		if !p.Valid() {
			t.Fatalf("invalid pattern for %dx%d in %dx%d", a, b, W, H)
		}
		if p.Count > W*H/(a*b) {
			t.Fatalf("%d boxes beat the area bound in %dx%d with %dx%d", p.Count, W, H, a, b)
		}
		if g := max(grid(W, H, a, b).Count, grid(W, H, b, a).Count); p.Count < g {
			t.Fatalf("worse than a plain grid: %d < %d", p.Count, g)
		}
	}
}
