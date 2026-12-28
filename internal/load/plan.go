package load

import (
	"errors"
	"fmt"
	"sort"
)

// Combo is one mix of containers that carries the whole order.
type Combo struct {
	Counts     map[string]int `json:"counts"`
	Containers int            `json:"containers"`
	Capacity   int64          `json:"capacity"` // cartons the mix takes
	Spare      int64          `json:"spare"`    // cartons of room left over
	Cost       int64          `json:"cost"`     // freight in minor units, or inside volume hired in mm³
	Basis      string         `json:"basis"`    // "freight" or "volume"
}

// maxCombos bounds the search; an order this large is more than a small
// exporter's planning sheet, and the search says so instead of hanging.
const maxCombos = 2_000_000

// Combos ranks the container mixes that carry the order. With a freight quote
// for every usable type, the cheapest mix wins; without one, the mix with the
// fewest containers, then the least inside volume hired, and Basis says which
// measure was used. Ties go to fewer containers, then to less spare room.
func Combos(specs []ContainerSpec, fits []Fit, needed int64, keep int) ([]Combo, string, error) {
	type opt struct {
		code string
		cap  int64
		cost int64
		vol  int64
		max  int
	}
	var opts []opt
	freightAll := true
	for i, s := range specs {
		if !s.Enabled || fits[i].Cartons <= 0 {
			continue
		}
		o := opt{code: s.Code, cap: fits[i].Cartons, cost: s.Freight,
			vol: s.InsideL.Value * s.InsideW.Value * s.InsideH.Value}
		o.max = int((needed + o.cap - 1) / o.cap)
		if s.Freight <= 0 {
			freightAll = false
		}
		opts = append(opts, o)
	}
	if len(opts) == 0 {
		return nil, "", errors.New("no container type in use takes even one carton — see the reason under each type")
	}
	space := 1
	for _, o := range opts {
		space *= o.max + 1
		if space > maxCombos {
			return nil, "", fmt.Errorf("the order needs too many containers to compare every mix (more than %d combinations): plan it in smaller lots", maxCombos)
		}
	}
	basis := "volume"
	if freightAll {
		basis = "freight"
	}
	var all []Combo
	counts := make([]int, len(opts))
	var walk func(i int)
	walk = func(i int) {
		if i == len(opts) {
			var c Combo
			c.Counts, c.Basis = map[string]int{}, basis
			for j, o := range opts {
				if counts[j] == 0 {
					continue
				}
				c.Counts[o.code] = counts[j]
				c.Containers += counts[j]
				c.Capacity += int64(counts[j]) * o.cap
				if basis == "freight" {
					c.Cost += int64(counts[j]) * o.cost
				} else {
					c.Cost += int64(counts[j]) * o.vol
				}
			}
			if c.Containers == 0 || c.Capacity < needed {
				return
			}
			// A mix with a container the order never reaches is not a candidate.
			for j, o := range opts {
				if counts[j] > 0 && c.Capacity-o.cap >= needed {
					return
				}
			}
			c.Spare = c.Capacity - needed
			all = append(all, c)
			return
		}
		for n := 0; n <= opts[i].max; n++ {
			counts[i] = n
			walk(i + 1)
		}
		counts[i] = 0
	}
	walk(0)
	sort.SliceStable(all, func(a, b int) bool {
		// Without quotes, volume alone put 2 × 20' (66.4 m³) above one 40'
		// (67.7 m³), which almost always costs less: each box pays its own
		// freight, handling and haulage, so fewer containers rank first.
		if basis == "volume" && all[a].Containers != all[b].Containers {
			return all[a].Containers < all[b].Containers
		}
		if all[a].Cost != all[b].Cost {
			return all[a].Cost < all[b].Cost
		}
		if all[a].Containers != all[b].Containers {
			return all[a].Containers < all[b].Containers
		}
		return all[a].Spare < all[b].Spare
	})
	if len(all) > keep {
		all = all[:keep]
	}
	why := "ranked by the fewest containers, then the least inside volume hired, because a freight quote is missing for at least one container type — enter your quotes to rank by cost"
	if freightAll {
		why = "ranked by your freight quotes"
	}
	return all, why, nil
}

// ContainerLoad is one container of the chosen plan.
type ContainerLoad struct {
	Seq         int    `json:"seq"`
	Code        string `json:"code"`
	Label       string `json:"label"`
	Capacity    int64  `json:"capacity"`
	Cartons     int64  `json:"cartons"`
	FirstCarton int64  `json:"firstCarton"`
	LastCarton  int64  `json:"lastCarton"`
	Units       int64  `json:"units"`
	NetG        int64  `json:"netG"`
	CargoG      int64  `json:"cargoG"` // cartons only
	Pallets     int64  `json:"pallets"`
	EstGrossG   int64  `json:"estGrossG"`
	LimitG      int64  `json:"limitG"`
	HeadroomG   int64  `json:"headroomG"`
	VolumeMM3   int64  `json:"volumeMM3"`
	FillBP      int64  `json:"fillBP"`
	Confirmed   bool   `json:"confirmed"`
	HasPartial  bool   `json:"hasPartial"` // carries the part-full last carton
}

// Plan is the load plan and the packing-list quantities for chosen containers.
type Plan struct {
	Loads           []ContainerLoad `json:"loads"`
	UnitsOrdered    int64           `json:"unitsOrdered"`
	CartonsNeeded   int64           `json:"cartonsNeeded"`
	CartonsShipped  int64           `json:"cartonsShipped"`
	UnitsShipped    int64           `json:"unitsShipped"`
	ShortCartons    int64           `json:"shortCartons"`
	ShortUnits      int64           `json:"shortUnits"`
	LastCartonUnits int64           `json:"lastCartonUnits"` // units in a part-full last carton that ships; 0 if none
	SpareCartons    int64           `json:"spareCartons"`
	NetG            int64           `json:"netG"`
	NetKnown        bool            `json:"netKnown"`
	CargoG          int64           `json:"cargoG"`
	EstGrossG       int64           `json:"estGrossG"`
	VolumeMM3       int64           `json:"volumeMM3"`
	Draft           bool            `json:"draft"`
	DraftReasons    []string        `json:"draftReasons"`
	Warnings        []string        `json:"warnings"`
}

// Allocate fills the chosen containers, the largest first, and works out what
// actually ships. counts is how many of each container type to use.
func Allocate(specs []ContainerSpec, fits []Fit, counts map[string]int, in Input) (Plan, error) {
	p := Plan{UnitsOrdered: in.OrderUnits, CartonsNeeded: in.CartonsNeeded(), NetKnown: in.Carton.NetG > 0,
		Loads: []ContainerLoad{}, DraftReasons: []string{}, Warnings: []string{}}
	type slot struct {
		i   int
		cap int64
	}
	var slots []slot
	for code, n := range counts {
		if n < 0 || n > 500 {
			return p, fmt.Errorf("%d containers of %s is not a count this tool will plan", n, code)
		}
		found := false
		for i, s := range specs {
			if s.Code == code {
				found = true
				if n > 0 && fits[i].Cartons == 0 {
					return p, fmt.Errorf("%s takes no cartons of this kind: %s", s.Label, firstOr(fits[i].Problems, "see its row"))
				}
				for j := 0; j < n; j++ {
					slots = append(slots, slot{i, fits[i].Cartons})
				}
			}
		}
		if !found {
			return p, fmt.Errorf("there is no container type %q", code)
		}
	}
	if len(slots) == 0 {
		return p, errors.New("choose at least one container")
	}
	sort.SliceStable(slots, func(a, b int) bool {
		if slots[a].cap != slots[b].cap {
			return slots[a].cap > slots[b].cap
		}
		return slots[a].i < slots[b].i
	})
	left := p.CartonsNeeded
	next := int64(1)
	vol := int64(in.Carton.L) * int64(in.Carton.W) * int64(in.Carton.H)
	draftSeen := map[string]bool{}
	for seq, s := range slots {
		spec, fit := specs[s.i], fits[s.i]
		n := min(left, s.cap)
		left -= n
		l := ContainerLoad{Seq: seq + 1, Code: spec.Code, Label: spec.Label, Capacity: s.cap, Cartons: n,
			LimitG: fit.LimitG, Confirmed: spec.Confirmed, VolumeMM3: n * vol}
		if n > 0 {
			l.FirstCarton, l.LastCarton = next, next+n-1
			next += n
		}
		l.Units = n * in.Carton.Units
		l.HasPartial = n > 0 && left == 0 && in.OrderUnits%in.Carton.Units != 0 && l.LastCarton == p.CartonsNeeded
		if l.HasPartial {
			l.Units -= in.Carton.Units - in.OrderUnits%in.Carton.Units
		}
		l.NetG = n * in.Carton.NetG
		l.CargoG = n * in.Carton.GrossG
		if in.UsePallets {
			l.Pallets = palletsFor(n, fit.Pallets)
		}
		l.EstGrossG = spec.TareG.Value + in.DunnageG + l.Pallets*in.Pallet.WeightG + l.CargoG
		l.HeadroomG = l.LimitG - l.EstGrossG
		inside := spec.InsideL.Value * spec.InsideW.Value * spec.InsideH.Value
		if inside > 0 {
			l.FillBP = l.VolumeMM3 * 10000 / inside
		}
		if n == 0 {
			p.Warnings = append(p.Warnings, fmt.Sprintf("container %d (%s) carries nothing: the order is already loaded — drop it", l.Seq, spec.Label))
		}
		if !spec.Confirmed && !draftSeen[spec.Code] {
			draftSeen[spec.Code] = true
			p.DraftReasons = append(p.DraftReasons, fmt.Sprintf("%s: the inside size, door, tare and maximum gross are typical figures, not checked against your container — confirm them under Containers & limits", spec.Label))
		}
		p.CartonsShipped += n
		p.add(l)
		p.SpareCartons += s.cap - n
		p.Loads = append(p.Loads, l)
	}
	p.ShortCartons = p.CartonsNeeded - p.CartonsShipped
	p.ShortUnits = p.UnitsOrdered - p.UnitsShipped
	if p.ShortCartons == 0 && in.OrderUnits%in.Carton.Units != 0 {
		p.LastCartonUnits = in.OrderUnits % in.Carton.Units
		p.Warnings = append(p.Warnings, fmt.Sprintf("the last carton (no. %d) holds %d of %d units; its weight is counted as a full carton — weigh it and correct the packing list", p.CartonsNeeded, p.LastCartonUnits, in.Carton.Units))
	}
	if p.ShortCartons > 0 {
		p.Warnings = append(p.Warnings, fmt.Sprintf("these containers carry %d of the %d cartons the order needs: %d cartons (%d units) do not ship — add a container or cut the order", p.CartonsShipped, p.CartonsNeeded, p.ShortCartons, p.ShortUnits))
	}
	p.Draft = len(p.DraftReasons) > 0
	return p, nil
}

// add adds one container's figures to the plan totals.
func (p *Plan) add(l ContainerLoad) {
	p.UnitsShipped += l.Units
	p.NetG += l.NetG
	p.CargoG += l.CargoG
	p.EstGrossG += l.EstGrossG
	p.VolumeMM3 += l.VolumeMM3
}

func firstOr(list []string, fallback string) string {
	if len(list) > 0 {
		return list[0]
	}
	return fallback
}
