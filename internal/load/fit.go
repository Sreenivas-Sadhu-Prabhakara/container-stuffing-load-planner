package load

import "fmt"

// Carton is one shipping carton, outer dimensions as measured (mm), masses in
// grams. MaxStack is the most cartons that may stand on top of one another
// (0 = no limit given). A stack limit is a rating for the carton standing the
// right way up, so setting one keeps the carton upright.
type Carton struct {
	L        int   `json:"l"`
	W        int   `json:"w"`
	H        int   `json:"h"`
	GrossG   int64 `json:"grossG"`
	NetG     int64 `json:"netG"` // 0 = not given
	Units    int64 `json:"units"`
	Upright  bool  `json:"upright"`
	MaxStack int   `json:"maxStack"`
}

// Pallet is the pallet the cartons are built on. H is the empty pallet's own
// height. MaxLoadH is the most the loaded pallet may stand, pallet included
// (0 = only the container and door decide). MaxLoadG is the most cargo the
// pallet may carry (0 = not given).
type Pallet struct {
	L           int   `json:"l"`
	W           int   `json:"w"`
	H           int   `json:"h"`
	WeightG     int64 `json:"weightG"`
	MaxLoadH    int   `json:"maxLoadH"`
	MaxLoadG    int64 `json:"maxLoadG"`
	DoubleStack bool  `json:"doubleStack"`
}

// Input is one planning job after parsing.
type Input struct {
	Carton     Carton `json:"carton"`
	OrderUnits int64  `json:"orderUnits"`
	UsePallets bool   `json:"usePallets"`
	Pallet     Pallet `json:"pallet"`
	DunnageG   int64  `json:"dunnageG"` // dunnage, bags, lashing per container
}

// CartonsNeeded is the whole cartons the order fills, the last possibly part-full.
func (in Input) CartonsNeeded() int64 {
	return (in.OrderUnits + in.Carton.Units - 1) / in.Carton.Units
}

// WallType is one cross-section pattern loaded across the container, Depth mm
// deep along its length. For a uniform wall Across × Up gives the carton's
// side across the container and its side upright; for a mixed wall they are 0
// and the pattern carries every carton.
type WallType struct {
	Depth   int     `json:"depth"`
	Across  int     `json:"across"`
	Up      int     `json:"up"`
	NAcross int     `json:"nAcross"`
	NUp     int     `json:"nUp"`
	Face    Pattern `json:"face"`
}

// WallUse is how many walls of one type the plan loads, front to door.
type WallUse struct {
	Wall  WallType `json:"wall"`
	Walls int      `json:"walls"`
}

// PalletLoad is how the cartons stand on one pallet and how the pallets stand
// in the container.
type PalletLoad struct {
	Vertical   int     `json:"vertical"`  // carton side upright
	Layer      Pattern `json:"layer"`     // cartons in one layer on the pallet deck
	Layers     int     `json:"layers"`    // layers on each pallet
	PerPallet  int     `json:"perPallet"` // cartons on a full pallet
	UnitHeight int     `json:"unitHeight"`
	Floor      Pattern `json:"floor"` // pallet positions on the container floor
	Tiers      int     `json:"tiers"` // 1, or 2 when double-stacked
	Positions  int     `json:"positions"`
}

// Fit is what one container type takes of this carton.
type Fit struct {
	Code          string      `json:"code"`
	Label         string      `json:"label"`
	Usable        [3]int      `json:"usable"` // length, width, height after the allowance
	Walls         []WallUse   `json:"walls,omitempty"`
	SpareLength   int         `json:"spareLength"`
	Pallets       *PalletLoad `json:"pallets,omitempty"`
	SpaceCartons  int64       `json:"spaceCartons"`
	WeightCartons int64       `json:"weightCartons"`
	Cartons       int64       `json:"cartons"`
	Binding       string      `json:"binding"` // "space", "weight", "space and weight", or "none fit"
	LimitG        int64       `json:"limitG"`  // the gross mass the plan stays under
	LimitFrom     string      `json:"limitFrom"`
	VolumeCeiling int64       `json:"volumeCeiling"` // usable volume ÷ carton volume: unreachable, shown for comparison
	FillBP        int64       `json:"fillBP"`        // carton volume as basis points of the full inside volume
	PalletsUsed   int64       `json:"palletsUsed"`
	EstGrossG     int64       `json:"estGrossG"`
	Problems      []string    `json:"problems"`
	Notes         []string    `json:"notes"`
}

// FitContainer works out the most cartons one container of type c takes, by
// space and by weight, and how to load them.
func FitContainer(c ContainerSpec, in Input, al Allowance, marginG int64) Fit {
	f := Fit{Code: c.Code, Label: c.Label, Problems: []string{}, Notes: []string{}}
	k := in.Carton
	ul, uw, uh := int(c.InsideL.Value)-al.L, int(c.InsideW.Value)-al.W, int(c.InsideH.Value)-al.H
	f.Usable = [3]int{ul, uw, uh}
	if ul <= 0 || uw <= 0 || uh <= 0 {
		f.Problems = append(f.Problems, "the allowance is larger than the container")
		f.Binding = "none fit"
		return f
	}
	cartonVol := int64(k.L) * int64(k.W) * int64(k.H)
	f.VolumeCeiling = int64(ul) * int64(uw) * int64(uh) / cartonVol

	if in.UsePallets {
		f.palletise(c, in, al, ul, uw, uh)
	} else {
		f.floorLoad(k, ul, uw, uh)
	}

	// Weight. The limit is the container's maximum gross, or the shipper's own
	// lower limit, less the margin the shipper keeps.
	f.LimitG, f.LimitFrom = c.MaxGrossG.Value, "the container's maximum gross mass"
	if c.OtherLimitG > 0 && c.OtherLimitG < f.LimitG {
		f.LimitG, f.LimitFrom = c.OtherLimitG, "your own gross limit (road, carrier or port)"
	}
	cap := f.LimitG - marginG
	base := c.TareG.Value + in.DunnageG
	if in.UsePallets && f.Pallets != nil && f.Pallets.PerPallet > 0 {
		// Weight alone, as if the floor had no end: each pallet adds its own
		// weight, so the weight cap is found pallet by pallet.
		per := int64(f.Pallets.PerPallet)
		for p := int64(1); p <= 1_000_000; p++ { // bounded: a zero pallet weight (refused at input) would never run out
			room := cap - base - p*in.Pallet.WeightG
			if room < k.GrossG {
				break
			}
			if n := min(p*per, room/k.GrossG); n > f.WeightCartons {
				f.WeightCartons = n
			}
		}
	} else if room := cap - base; room >= k.GrossG {
		f.WeightCartons = room / k.GrossG
	}

	f.Cartons = min(f.SpaceCartons, f.WeightCartons)
	switch {
	case f.SpaceCartons == 0:
		f.Binding = "none fit"
	case f.WeightCartons == 0:
		f.Binding = "none fit"
		f.Problems = append(f.Problems, fmt.Sprintf("not one carton fits under the weight limit: the limit is %s, the tare and dunnage%s already come to %s",
			Kg(cap), map[bool]string{true: " and one pallet", false: ""}[in.UsePallets], Kg(base+map[bool]int64{true: in.Pallet.WeightG, false: 0}[in.UsePallets])))
	case f.SpaceCartons < f.WeightCartons:
		f.Binding = "space"
	case f.SpaceCartons > f.WeightCartons:
		f.Binding = "weight"
		f.Notes = append(f.Notes, fmt.Sprintf("weight stops the load at %d cartons although the space takes %d: spread the load along the floor rather than piling it at one end", f.WeightCartons, f.SpaceCartons))
	default:
		f.Binding = "space and weight"
	}
	f.PalletsUsed = palletsFor(f.Cartons, f.Pallets)
	f.EstGrossG = base + f.PalletsUsed*in.Pallet.WeightG + f.Cartons*k.GrossG
	inside := c.InsideL.Value * c.InsideW.Value * c.InsideH.Value
	if inside > 0 {
		f.FillBP = f.Cartons * cartonVol * 10000 / inside
	}
	return f
}

func palletsFor(cartons int64, p *PalletLoad) int64 {
	if p == nil || p.PerPallet == 0 {
		return 0
	}
	return (cartons + int64(p.PerPallet) - 1) / int64(p.PerPallet)
}

// floorLoad builds the container wall by wall from the front end to the door,
// the way a container is hand-stuffed. Each wall is one cross-section pattern;
// walls of different depths may follow each other to use up the length.
func (f *Fit) floorLoad(k Carton, ul, uw, uh int) {
	upright := k.Upright || k.MaxStack > 0
	high := uh
	if k.MaxStack > 0 && k.MaxStack*k.H < high {
		high = k.MaxStack * k.H
		f.Notes = append(f.Notes, fmt.Sprintf("the stack limit of %d cartons keeps the load to %d mm high", k.MaxStack, high))
	}
	dims := [3]int{k.L, k.W, k.H}
	var types []WallType
	seen := map[[2]int]bool{}
	for d := 0; d < 3; d++ {
		if upright && d == 2 {
			continue
		}
		var w WallType
		if upright {
			across := dims[1-d] // depth L → across W, depth W → across L
			w = WallType{Depth: dims[d], Across: across, Up: k.H, Face: grid(uw, high, across, k.H)}
			w.NAcross, w.NUp = uw/across, high/k.H
		} else {
			p, q := dims[(d+1)%3], dims[(d+2)%3]
			if seen[[2]int{dims[d], p * q}] {
				continue // the same wall again (two equal sides)
			}
			seen[[2]int{dims[d], p * q}] = true
			w = WallType{Depth: dims[d], Face: Pack2D(uw, uh, p, q, true)}
			w.Across, w.Up, w.NAcross, w.NUp = uniform(w.Face)
		}
		if w.Face.Count > 0 && w.Depth <= ul {
			types = append(types, w)
		}
	}
	if len(types) == 0 {
		f.Problems = append(f.Problems, fmt.Sprintf("the carton (%d × %d × %d mm) does not fit the usable space (%d × %d × %d mm) %s",
			k.L, k.W, k.H, ul, uw, high, map[bool]string{true: "standing upright", false: "in any orientation"}[upright]))
		return
	}

	// Unbounded knapsack over the length: the most cartons from walls whose
	// depths add up to no more than the usable length.
	best := make([]int64, ul+1)
	pick := make([]int, ul+1)
	for x := 0; x <= ul; x++ {
		pick[x] = -1
		if x > 0 {
			best[x], pick[x] = best[x-1], -2 // -2: this length is the one below plus spare
		}
		for i, w := range types {
			if w.Depth <= x {
				if n := best[x-w.Depth] + int64(w.Face.Count); n > best[x] {
					best[x], pick[x] = n, i
				}
			}
		}
	}
	counts := make([]int, len(types))
	used := 0
	for x := ul; x > 0; {
		switch pick[x] {
		case -2:
			x--
		case -1:
			x = 0
		default:
			counts[pick[x]]++
			used += types[pick[x]].Depth
			x -= types[pick[x]].Depth
		}
	}
	for i, w := range types {
		if counts[i] > 0 {
			f.Walls = append(f.Walls, WallUse{Wall: w, Walls: counts[i]})
		}
	}
	// Load the fullest walls first, at the front end.
	for i := 1; i < len(f.Walls); i++ {
		for j := i; j > 0 && f.Walls[j].Wall.Face.Count > f.Walls[j-1].Wall.Face.Count; j-- {
			f.Walls[j], f.Walls[j-1] = f.Walls[j-1], f.Walls[j]
		}
	}
	f.SpaceCartons = best[ul]
	f.SpareLength = ul - used
}

// uniform reports a pattern's grid shape when every box lies the same way.
func uniform(p Pattern) (across, up, nAcross, nUp int) {
	if p.Count == 0 {
		return 0, 0, 0, 0
	}
	a, b := p.Rects[0].W, p.Rects[0].H
	for _, r := range p.Rects {
		if r.W != a || r.H != b {
			return 0, 0, 0, 0
		}
	}
	return a, b, p.W / a, p.H / b
}

// palletise builds the cartons into unit loads and the unit loads into the
// container, single-tier or (when allowed) two-high, and keeps the better.
func (f *Fit) palletise(c ContainerSpec, in Input, al Allowance, ul, uw, uh int) {
	pl, k := in.Pallet, in.Carton
	doorW, doorH := int(c.DoorW.Value), int(c.DoorH.Value)-al.H
	if pl.L > doorW && pl.W > doorW {
		f.Problems = append(f.Problems, fmt.Sprintf("the pallet (%d × %d mm) is wider than the door opening (%d mm) whichever way it is turned", pl.L, pl.W, doorW))
		return
	}
	// A pallet goes in through the door with its across side no wider than the door.
	var floor Pattern
	switch {
	case pl.L > doorW:
		floor = grid(ul, uw, pl.L, pl.W)
	case pl.W > doorW:
		floor = grid(ul, uw, pl.W, pl.L)
	default:
		floor = Pack2D(ul, uw, pl.L, pl.W, true)
	}
	if floor.Count == 0 {
		f.Problems = append(f.Problems, fmt.Sprintf("the pallet (%d × %d mm) does not fit the usable floor (%d × %d mm)", pl.L, pl.W, ul, uw))
		return
	}

	single := min(uh, doorH)
	if pl.MaxLoadH > 0 {
		single = min(single, pl.MaxLoadH)
	}
	best := f.unit(k, pl, single, k.MaxStack)
	best.Tiers = 1
	if pl.DoubleStack {
		two := min(uh/2, doorH)
		if pl.MaxLoadH > 0 {
			two = min(two, pl.MaxLoadH)
		}
		// The bottom cartons carry the pallet above as well: the stack limit
		// is shared between the two tiers.
		stack := k.MaxStack / 2
		if k.MaxStack > 0 && stack == 0 {
			f.Notes = append(f.Notes, "two-high stacking is not tried: the stack limit is below 2 cartons")
		} else if d := f.unit(k, pl, two, stack); 2*d.PerPallet > best.PerPallet {
			best, best.Tiers = d, 2
		}
	}
	if best.PerPallet == 0 {
		f.Problems = append(f.Problems, fmt.Sprintf("no carton fits on the pallet under the height limit of %d mm (pallet %d mm, door opening less allowance %d mm, usable height %d mm)",
			single, pl.H, doorH, uh))
		return
	}
	best.Floor = floor
	best.Positions = floor.Count * best.Tiers
	f.Pallets = &best
	f.SpaceCartons = int64(best.Positions) * int64(best.PerPallet)
	if best.Tiers == 2 {
		f.Notes = append(f.Notes, "pallets stand two high: check that the cartons and pallets are rated for the weight of the pallet above")
	}
}

// unit finds the most cartons a pallet carries with the loaded pallet no
// taller than limit.
func (f *Fit) unit(k Carton, pl Pallet, limit, stack int) PalletLoad {
	upright := k.Upright || k.MaxStack > 0
	dims := [3]int{k.L, k.W, k.H}
	var best PalletLoad
	for v := 0; v < 3; v++ {
		if upright && v != 2 {
			continue
		}
		layers := (limit - pl.H) / dims[v]
		if stack > 0 {
			layers = min(layers, stack)
		}
		if layers <= 0 {
			continue
		}
		layer := Pack2D(pl.L, pl.W, dims[(v+1)%3], dims[(v+2)%3], true) // no overhang past the deck
		per := layer.Count * layers
		if pl.MaxLoadG > 0 {
			if byWeight := int(pl.MaxLoadG / k.GrossG); byWeight < per {
				per = byWeight
				layers = min(layers, (per+layer.Count-1)/max(layer.Count, 1))
			}
		}
		if per > best.PerPallet {
			best = PalletLoad{Vertical: dims[v], Layer: layer, Layers: layers, PerPallet: per, UnitHeight: pl.H + layers*dims[v]}
		}
	}
	return best
}

// Kg prints grams as kilograms with the decimals it needs.
func Kg(g int64) string {
	sign := ""
	if g < 0 {
		sign, g = "-", -g
	}
	s := fmt.Sprintf("%s%s", sign, group(g/1000))
	if r := g % 1000; r != 0 {
		frac := fmt.Sprintf("%03d", r)
		for frac[len(frac)-1] == '0' {
			frac = frac[:len(frac)-1]
		}
		s += "." + frac
	}
	return s + " kg"
}

// group writes a whole number with international thousands separators.
func group(n int64) string {
	s := fmt.Sprintf("%d", n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
