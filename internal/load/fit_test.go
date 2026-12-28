package load

import (
	"strings"
	"testing"
)

func spec(code string) ContainerSpec {
	for _, c := range DefaultContainers() {
		if c.Code == code {
			return c
		}
	}
	panic(code)
}

func carton() Input {
	return Input{Carton: Carton{L: 600, W: 400, H: 400, GrossG: 18000, Units: 24, Upright: true}, OrderUnits: 10000}
}

// Hand calculation, 20' with the default 50/20/50 mm allowance: usable
// 5848 × 2332 × 2343. Walls 600 deep hold 5 across (400) × 5 high (400) = 25;
// nine of them use 5400 mm; the 448 mm left takes one wall 400 deep of
// 3 across (600) × 5 high = 15. 9 × 25 + 15 = 240, with 48 mm spare.
func TestFloorLoadMatchesHandCalculation(t *testing.T) {
	f := FitContainer(spec("20GP"), carton(), DefaultAllowance(), 0)
	if f.SpaceCartons != 240 || f.SpareLength != 48 || f.Binding != "space" {
		t.Fatalf("got %d cartons, %d mm spare, %s", f.SpaceCartons, f.SpareLength, f.Binding)
	}
	if len(f.Walls) != 2 || f.Walls[0].Walls != 9 || f.Walls[0].Wall.NAcross != 5 || f.Walls[0].Wall.NUp != 5 ||
		f.Walls[1].Walls != 1 || f.Walls[1].Wall.Face.Count != 15 {
		t.Fatalf("walls: %+v", f.Walls)
	}
}

// Trap 1: the CBM shortcut. Usable volume ÷ carton volume says 332, which no
// one can load; the plan must not report it as the answer.
func TestVolumeCeilingIsNotTheAnswer(t *testing.T) {
	f := FitContainer(spec("20GP"), carton(), DefaultAllowance(), 0)
	if f.VolumeCeiling != 332 {
		t.Fatalf("ceiling %d", f.VolumeCeiling)
	}
	if f.Cartons >= f.VolumeCeiling {
		t.Fatal("the plan equals the volume division")
	}
	// The walls really fit: their depths add up inside the usable length.
	used := 0
	for _, w := range f.Walls {
		used += w.Walls * w.Wall.Depth
		if !w.Wall.Face.Valid() {
			t.Fatal("invalid wall face")
		}
	}
	if used > f.Usable[0] {
		t.Fatalf("walls use %d of %d mm", used, f.Usable[0])
	}
}

// "This way up" changes the answer: lying cartons on their side fits more,
// and the planner must only do that when the carton allows it.
func TestUprightIsRespected(t *testing.T) {
	in := carton()
	up := FitContainer(spec("20GP"), in, DefaultAllowance(), 0)
	in.Carton.Upright = false
	free := FitContainer(spec("20GP"), in, DefaultAllowance(), 0)
	if free.SpaceCartons <= up.SpaceCartons {
		t.Fatalf("free %d upright %d", free.SpaceCartons, up.SpaceCartons)
	}
	for _, w := range up.Walls {
		for _, r := range w.Wall.Face.Rects {
			if r.H != 400 {
				t.Fatal("an upright carton was laid on its side")
			}
		}
	}
}

// A stack limit caps the height and keeps cartons upright even when the
// upright box was not ticked.
func TestStackLimit(t *testing.T) {
	in := carton()
	in.Carton.Upright = false
	in.Carton.MaxStack = 3
	f := FitContainer(spec("20GP"), in, DefaultAllowance(), 0)
	for _, w := range f.Walls {
		if w.Wall.NUp > 3 {
			t.Fatalf("%d high with a limit of 3", w.Wall.NUp)
		}
		for _, r := range w.Wall.Face.Rects {
			if r.H != 400 {
				t.Fatal("stack-limited carton laid on its side")
			}
		}
	}
	if f.SpaceCartons != 9*15+1*9 {
		t.Fatalf("got %d, want 144", f.SpaceCartons)
	}
	if _, errs := (RawInput{CartonL: "600", CartonW: "400", CartonH: "400", GrossKg: "18", UnitsPer: "24", OrderUnits: "100", MaxStack: "3"}).Parse(); len(errs) != 0 {
		t.Fatal(errs)
	} else if in, _ := (RawInput{CartonL: "600", CartonW: "400", CartonH: "400", GrossKg: "18", UnitsPer: "24", OrderUnits: "100", MaxStack: "3"}).Parse(); !in.Carton.Upright {
		t.Fatal("a stack limit did not make the carton upright")
	}
}

// Trap 2: weight ignored. Dense cartons fill the space long before they fit
// under the gross limit; the plan must stop at the weight, and say weight is
// the reason.
func TestWeightBinds(t *testing.T) {
	in := Input{Carton: Carton{L: 300, W: 300, H: 300, GrossG: 40000, Units: 1, Upright: true}, OrderUnits: 2000}
	f := FitContainer(spec("20GP"), in, DefaultAllowance(), 0)
	// space: 7 × 7 per 300 mm wall, 19 walls = 931; weight: (30,480 − 2,180) ÷ 40 = 707.5 → 707
	if f.SpaceCartons != 931 || f.WeightCartons != 707 || f.Cartons != 707 || f.Binding != "weight" {
		t.Fatalf("space %d weight %d cartons %d %s", f.SpaceCartons, f.WeightCartons, f.Cartons, f.Binding)
	}
	if f.EstGrossG != 2180000+707*40000 || f.EstGrossG > f.LimitG {
		t.Fatalf("estimated gross %d over limit %d", f.EstGrossG, f.LimitG)
	}
	// One more carton would have gone over: the cap is exact, not rounded up.
	if f.EstGrossG+in.Carton.GrossG <= f.LimitG {
		t.Fatal("the weight cap left a whole carton of room")
	}
}

func TestOwnLimitDunnageAndMargin(t *testing.T) {
	in := Input{Carton: Carton{L: 300, W: 300, H: 300, GrossG: 40000, Units: 1}, OrderUnits: 2000, DunnageG: 100000}
	c := spec("20GP")
	c.OtherLimitG = 20000000 // a road limit of 20 t gross
	f := FitContainer(c, in, DefaultAllowance(), 500000)
	// (20,000 − 500 margin − 2,180 tare − 100 dunnage) ÷ 40 = 430.5 → 430
	if f.WeightCartons != 430 || f.LimitG != 20000000 || !strings.Contains(f.LimitFrom, "your own") {
		t.Fatalf("weight %d limit %d from %q", f.WeightCartons, f.LimitG, f.LimitFrom)
	}
	// An own limit above the container rating does not raise it.
	c.OtherLimitG = 40000000
	if g := FitContainer(c, in, DefaultAllowance(), 0); g.LimitG != 30480000 {
		t.Fatalf("limit raised to %d", g.LimitG)
	}
}

// Trap 22: rounded to nothing. A carton heavier than the whole payload must
// say so, not report zero cartons as if nothing were needed.
func TestNotOneCartonByWeight(t *testing.T) {
	in := Input{Carton: Carton{L: 300, W: 300, H: 300, GrossG: 29000000, Units: 1}, OrderUnits: 1}
	f := FitContainer(spec("20GP"), in, DefaultAllowance(), 0)
	if f.Cartons != 0 || f.Binding != "none fit" || len(f.Problems) == 0 || !strings.Contains(f.Problems[0], "not one carton") {
		t.Fatalf("%+v", f)
	}
}

func TestOversizeCartonIsLoud(t *testing.T) {
	in := Input{Carton: Carton{L: 3000, W: 2500, H: 2500, GrossG: 1000, Units: 1}, OrderUnits: 1}
	f := FitContainer(spec("20GP"), in, DefaultAllowance(), 0)
	if f.Cartons != 0 || len(f.Problems) == 0 || !strings.Contains(f.Problems[0], "does not fit") {
		t.Fatalf("%+v", f)
	}
	specs := []ContainerSpec{spec("20GP")}
	if _, err := Allocate(specs, []Fit{f}, map[string]int{"20GP": 1}, in); err == nil {
		t.Fatal("a plan was made for a container that takes nothing")
	}
}

func pallets() Input {
	return Input{Carton: Carton{L: 400, W: 300, H: 250, GrossG: 12000, Units: 10, Upright: true}, OrderUnits: 10000,
		UsePallets: true, Pallet: Pallet{L: 1200, W: 800, H: 150, WeightG: 25000, DoubleStack: true}}
}

// Hand calculation: 8 cartons of 400 × 300 per layer on a 1200 × 800 deck.
// 20' door 2280 less 50 headroom = 2230; (2230 − 150) ÷ 250 = 8 layers, a
// 2150 mm unit load of 64 cartons. Two-high would be 2343 ÷ 2 = 1171 mm per
// unit, 4 layers, 2 × 32 = 64 — no better, so single tier. 11 EUR pallets on
// the floor: 704 cartons.
func TestPalletsMatchHandCalculation(t *testing.T) {
	f := FitContainer(spec("20GP"), pallets(), DefaultAllowance(), 0)
	p := f.Pallets
	if p == nil || p.Layer.Count != 8 || p.Layers != 8 || p.PerPallet != 64 || p.UnitHeight != 2150 || p.Tiers != 1 || p.Floor.Count != 11 {
		t.Fatalf("%+v", p)
	}
	if f.SpaceCartons != 704 || f.PalletsUsed != 11 {
		t.Fatalf("cartons %d pallets %d", f.SpaceCartons, f.PalletsUsed)
	}
	// Pallets are in the gross: 2,180 + 11 × 25 + 704 × 12 = 10,903 kg.
	if f.EstGrossG != 10903000 {
		t.Fatalf("gross %d", f.EstGrossG)
	}
	if f.Binding != "space" {
		t.Fatalf("binding %q: weight does not bind here", f.Binding)
	}
}

// Trap 5: a unit load taller than the door. In a high cube the inside is
// 2700 but the door is 2597: the unit load must clear the door.
func TestUnitLoadClearsTheDoor(t *testing.T) {
	c := spec("40HC")
	f := FitContainer(c, pallets(), DefaultAllowance(), 0)
	if f.Pallets.UnitHeight > int(c.DoorH.Value)-DefaultAllowance().H {
		t.Fatalf("unit load %d mm does not clear the door", f.Pallets.UnitHeight)
	}
	in := pallets()
	in.Pallet.MaxLoadH = 1800
	g := FitContainer(c, in, DefaultAllowance(), 0)
	if g.Pallets.UnitHeight > 1800 {
		t.Fatalf("own height limit ignored: %d", g.Pallets.UnitHeight)
	}
}

func TestDoubleStackingShareTheStackLimit(t *testing.T) {
	in := pallets()
	in.Carton = Carton{L: 400, W: 300, H: 200, GrossG: 5000, Units: 10, Upright: true}
	f := FitContainer(spec("40HC"), in, DefaultAllowance(), 0)
	// HC: single (2547 − 150) ÷ 200 = 11 layers = 88; two-high 2650 ÷ 2 = 1325,
	// (1325 − 150) ÷ 200 = 5 layers = 40 × 2 = 80. Single wins.
	if f.Pallets.Tiers != 1 || f.Pallets.PerPallet != 88 {
		t.Fatalf("%+v", f.Pallets)
	}
	in.Carton.H = 100 // single (2547−150)/100 = 23 → 184; two-high (1325−150)/100 = 11 → 88 × 2 = 176
	in.Carton.MaxStack = 0
	f = FitContainer(spec("40HC"), in, DefaultAllowance(), 0)
	if f.Pallets.Tiers != 1 {
		t.Fatalf("%+v", f.Pallets)
	}
	in.Carton.H = 300 // single (2547−150)/300 = 7 → 56; two-high (1325−150)/300 = 3 → 24 × 2 = 48
	in.Pallet.MaxLoadH = 1300
	f = FitContainer(spec("40HC"), in, DefaultAllowance(), 0)
	// own limit 1300: single (1300−150)/300 = 3 → 24; two-high min(1325,1300) → 3 → 48
	if f.Pallets.Tiers != 2 || f.Pallets.PerPallet != 24 || f.Pallets.Positions != 2*f.Pallets.Floor.Count {
		t.Fatalf("%+v", f.Pallets)
	}
	in.Carton.MaxStack = 4 // two tiers share 4 → 2 layers each
	f = FitContainer(spec("40HC"), in, DefaultAllowance(), 0)
	if f.Pallets.Tiers == 2 && f.Pallets.Layers > 2 {
		t.Fatalf("each tier has %d layers under a shared limit of 4", f.Pallets.Layers)
	}
}

func TestPalletTooWideForTheDoor(t *testing.T) {
	in := pallets()
	in.Pallet.L, in.Pallet.W = 2400, 2400
	f := FitContainer(spec("20GP"), in, DefaultAllowance(), 0)
	if f.Cartons != 0 || len(f.Problems) == 0 || !strings.Contains(f.Problems[0], "door") {
		t.Fatalf("%+v", f.Problems)
	}
}

// The pallet weight is counted: heavy cartons on pallets go weight-bound one
// pallet sooner than without the pallets.
func TestPalletWeightCounts(t *testing.T) {
	in := pallets()
	in.Carton.GrossG = 45000
	in.Pallet.WeightG = 300000 // a heavy steel pallet makes the effect plain
	f := FitContainer(spec("20GP"), in, DefaultAllowance(), 0)
	if f.Binding != "weight" {
		t.Fatalf("binding %s", f.Binding)
	}
	if f.EstGrossG > f.LimitG {
		t.Fatalf("gross %d over limit %d", f.EstGrossG, f.LimitG)
	}
	// Check by hand: p pallets, n cartons, 2,180 + 300p + 45n ≤ 30,480.
	if want := f.PalletsUsed*300000 + f.Cartons*45000 + 2180000; want != f.EstGrossG {
		t.Fatalf("gross %d, parts %d", f.EstGrossG, want)
	}
	if room := f.LimitG - f.EstGrossG; room >= 45000 && f.Cartons%int64(f.Pallets.PerPallet) != 0 {
		t.Fatal("room for another carton on a part-full pallet was left")
	}
}

func TestPalletInputIsRequired(t *testing.T) {
	raw := RawInput{CartonL: "40", CartonW: "30", CartonH: "25", CartonUnit: "cm", GrossKg: "12", UnitsPer: "10", OrderUnits: "1,000",
		UsePallets: true, PalletL: "1200", PalletW: "800", PalletH: "150"}
	_, errs := raw.Parse()
	if len(errs) != 1 || errs[0].Field != "palletKg" {
		t.Fatalf("%+v", errs)
	}
	raw.PalletKg = "0"
	if _, errs = raw.Parse(); len(errs) != 1 || errs[0].Field != "palletKg" {
		t.Fatalf("zero pallet weight: %+v", errs)
	}
	raw.PalletKg = "25"
	in, errs := raw.Parse()
	if len(errs) != 0 || in.Carton.L != 400 || in.Pallet.WeightG != 25000 || in.OrderUnits != 1000 {
		t.Fatalf("%+v %+v", in, errs)
	}
}

func TestParseRefusesNonsense(t *testing.T) {
	_, errs := RawInput{CartonL: "60", CartonW: "40", CartonH: "40", CartonUnit: "mm", GrossKg: "0", NetKg: "", UnitsPer: "0", OrderUnits: "1,5"}.Parse()
	fields := map[string]bool{}
	for _, e := range errs {
		fields[e.Field] = true
	}
	// 60 mm is plausible; a gross of 0, zero units and "1,5" are not.
	for _, f := range []string{"grossKg", "unitsPer", "orderUnits"} {
		if !fields[f] {
			t.Errorf("%s not refused: %+v", f, errs)
		}
	}
	_, errs = RawInput{CartonL: "6", CartonW: "4", CartonH: "4", CartonUnit: "mm", GrossKg: "18", NetKg: "19", UnitsPer: "1", OrderUnits: "1"}.Parse()
	if len(errs) != 5 { // three tiny sides (likely cm typed as mm), denser than any metal, and net above gross
		t.Fatalf("%+v", errs)
	}
}
