package load

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"strconv"
)

// CBM prints cubic millimetres as cubic metres to three decimals, rounded half
// up on the last place (0.0005 m³ and over goes up).
func CBM(mm3 int64) string {
	milli := (mm3 + 500_000) / 1_000_000 // thousandths of a cubic metre
	return fmt.Sprintf("%d.%03d", milli/1000, milli%1000)
}

// KgPlain prints grams as kilograms to three decimals with no grouping, for a
// spreadsheet to read.
func KgPlain(g int64) string { return fmt.Sprintf("%d.%03d", g/1000, g%1000) }

// PackingCSV writes the plan as this tool's own working layout of packing-list
// figures, one row per container and a total row. It is not a prescribed
// form: the header says so, and the buyer's or the carrier's packing-list
// format decides what is finally sent.
func PackingCSV(p Plan, in Input) []byte {
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	status := "FINAL FIGURES CONFIRMED BY USER"
	if p.Draft {
		status = "DRAFT - container figures not confirmed"
	}
	w.Write([]string{"Container Stuffing & Load Planner (Open MSME) - this tool's own working layout, not a prescribed packing-list form", status})
	w.Write([]string{"Estimated gross mass is a planning figure, NOT a verified gross mass (VGM): SOLAS VI/2 requires the VGM by Method 1 or Method 2 before loading"})
	w.Write([]string{"Container", "Type", "First carton no.", "Last carton no.", "Cartons", "Units", "Net weight kg", "Carton gross weight kg", "Pallets", "Volume m3", "Estimated gross mass kg (not a VGM)", "Gross limit kg", "Figures confirmed"})
	net := func(g int64) string {
		if !p.NetKnown {
			return "not given"
		}
		return KgPlain(g)
	}
	for _, l := range p.Loads {
		first, last := "", ""
		if l.Cartons > 0 {
			first, last = strconv.FormatInt(l.FirstCarton, 10), strconv.FormatInt(l.LastCarton, 10)
		}
		w.Write([]string{strconv.Itoa(l.Seq), l.Label, first, last, strconv.FormatInt(l.Cartons, 10), strconv.FormatInt(l.Units, 10),
			net(l.NetG), KgPlain(l.CargoG), strconv.FormatInt(l.Pallets, 10), CBM(l.VolumeMM3), KgPlain(l.EstGrossG), KgPlain(l.LimitG),
			map[bool]string{true: "yes", false: "no"}[l.Confirmed]})
	}
	w.Write([]string{"Total", "", "", "", strconv.FormatInt(p.CartonsShipped, 10), strconv.FormatInt(p.UnitsShipped, 10),
		net(p.NetG), KgPlain(p.CargoG), "", CBM(p.VolumeMM3), KgPlain(p.EstGrossG), "", ""})
	w.Write([]string{fmt.Sprintf("Carton %d x %d x %d mm, %s gross, %d units per carton; order %d units", in.Carton.L, in.Carton.W, in.Carton.H, KgPlain(in.Carton.GrossG), in.Carton.Units, in.OrderUnits)})
	for _, warn := range p.Warnings {
		w.Write([]string{"Note: " + warn})
	}
	w.Flush()
	return b.Bytes()
}
