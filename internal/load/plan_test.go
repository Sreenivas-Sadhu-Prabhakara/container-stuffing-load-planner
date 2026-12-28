package load

import (
	"strings"
	"testing"
)

func fitsFor(in Input, specs []ContainerSpec) []Fit {
	var out []Fit
	for _, s := range specs {
		out = append(out, FitContainer(s, in, DefaultAllowance(), 0))
	}
	return out
}

// Trap 6: the shippable quantity. 10,000 units at 24 a carton is 417 cartons,
// the last holding 16 (10,000 − 416 × 24). Two 20' boxes at 240 each carry
// all of it: cartons 1–240 and 241–417.
func TestShippableQuantityAndPartLastCarton(t *testing.T) {
	in := carton()
	specs := []ContainerSpec{spec("20GP")}
	p, err := Allocate(specs, fitsFor(in, specs), map[string]int{"20GP": 2}, in)
	if err != nil {
		t.Fatal(err)
	}
	if p.CartonsNeeded != 417 || p.CartonsShipped != 417 || p.UnitsShipped != 10000 || p.LastCartonUnits != 16 || p.ShortUnits != 0 {
		t.Fatalf("%+v", p)
	}
	a, b := p.Loads[0], p.Loads[1]
	if a.FirstCarton != 1 || a.LastCarton != 240 || a.Units != 5760 || b.FirstCarton != 241 || b.LastCarton != 417 || b.Units != 177*24-8 || !b.HasPartial {
		t.Fatalf("%+v %+v", a, b)
	}
	if p.SpareCartons != 63 {
		t.Fatalf("spare %d", p.SpareCartons)
	}
	if !hasWarning(p, "holds 16 of 24") {
		t.Fatalf("no part-carton warning: %v", p.Warnings)
	}
}

// Too few containers: the shortfall is stated in cartons and units, and the
// packing-list quantity is what fits, never the order.
func TestShortfallIsStated(t *testing.T) {
	in := carton()
	specs := []ContainerSpec{spec("20GP")}
	p, err := Allocate(specs, fitsFor(in, specs), map[string]int{"20GP": 1}, in)
	if err != nil {
		t.Fatal(err)
	}
	if p.CartonsShipped != 240 || p.UnitsShipped != 5760 || p.ShortCartons != 177 || p.ShortUnits != 4240 || p.LastCartonUnits != 0 {
		t.Fatalf("%+v", p)
	}
	if !hasWarning(p, "do not ship") {
		t.Fatalf("%v", p.Warnings)
	}
}

func TestEmptyContainerIsFlagged(t *testing.T) {
	in := carton()
	specs := []ContainerSpec{spec("20GP")}
	p, _ := Allocate(specs, fitsFor(in, specs), map[string]int{"20GP": 3}, in)
	if p.Loads[2].Cartons != 0 || !hasWarning(p, "carries nothing") {
		t.Fatalf("%+v", p)
	}
}

// Trap 3: typical figures shown as the container's own. Unconfirmed figures
// make every plan DRAFT; confirming removes it; changing a confirmed figure
// brings it back even if the confirm tick is sent again.
func TestDraftUntilConfirmed(t *testing.T) {
	in := carton()
	s := DefaultSettings()
	p, _ := Allocate(s.Containers, fitsFor(in, s.Containers), map[string]int{"20GP": 2}, in)
	if !p.Draft || len(p.DraftReasons) != 1 {
		t.Fatalf("not draft: %+v", p.DraftReasons)
	}
	raw := rawFrom(s)
	raw.Containers[0].Confirm = true
	s2, errs := ApplySettings(s, raw, "2026-12-29")
	if len(errs) != 0 || !s2.Containers[0].Confirmed || s2.Containers[0].ConfirmedAt != "2026-12-29" {
		t.Fatalf("%+v %+v", s2.Containers[0], errs)
	}
	p, _ = Allocate(s2.Containers, fitsFor(in, s2.Containers), map[string]int{"20GP": 2}, in)
	if p.Draft {
		t.Fatal("still draft after confirming")
	}
	// Mixed plan: the unconfirmed 40' makes it draft again.
	p, _ = Allocate(s2.Containers, fitsFor(in, s2.Containers), map[string]int{"20GP": 1, "40GP": 1}, in)
	if !p.Draft {
		t.Fatal("an unconfirmed container in the mix did not make the plan draft")
	}

	raw = rawFrom(s2)
	raw.Containers[0].Confirm = true // the tick still on
	raw.Containers[0].TareKg = "2,300"
	s3, errs := ApplySettings(s2, raw, "2026-12-30")
	if len(errs) != 0 || s3.Containers[0].Confirmed || s3.Containers[0].TareG.Value != 2300000 || s3.Containers[0].TareG.Source != "your figure" {
		t.Fatalf("%+v %+v", s3.Containers[0], errs)
	}
	// Confirming again in a later save works.
	raw = rawFrom(s3)
	raw.Containers[0].Confirm = true
	s4, _ := ApplySettings(s3, raw, "2026-12-30")
	if !s4.Containers[0].Confirmed {
		t.Fatal("could not confirm the new figures")
	}
	// A freight quote is not a container figure and leaves confirmation alone.
	raw = rawFrom(s4)
	raw.Containers[0].Confirm = true
	raw.Containers[0].Freight = "85,000"
	s5, _ := ApplySettings(s4, raw, "2026-12-31")
	if !s5.Containers[0].Confirmed || s5.Containers[0].Freight != 8500000 || s5.Containers[0].ConfirmedAt != "2026-12-30" {
		t.Fatalf("%+v", s5.Containers[0])
	}
}

func TestSettingsRefuseImpossibleFigures(t *testing.T) {
	s := DefaultSettings()
	raw := rawFrom(s)
	raw.Containers[0].TareKg = "40,000"
	raw.Containers[1].DoorH = "3000"
	raw.Containers[2].InsideL = "12,03"
	_, errs := ApplySettings(s, raw, "2026-12-29")
	if len(errs) != 3 {
		t.Fatalf("%+v", errs)
	}
}

// Trap 4: the estimate is not a VGM. Its parts add up exactly, and the CSV
// says on its face that it is not one, and that the layout is the tool's own.
func TestEstimateAddsUpAndIsLabelled(t *testing.T) {
	in := pallets()
	in.DunnageG = 80000
	specs := []ContainerSpec{spec("40HC")}
	fits := fitsFor(in, specs)
	p, err := Allocate(specs, fits, map[string]int{"40HC": 1}, in)
	if err != nil {
		t.Fatal(err)
	}
	l := p.Loads[0]
	want := specs[0].TareG.Value + in.DunnageG + l.Pallets*in.Pallet.WeightG + l.Cartons*in.Carton.GrossG
	if l.EstGrossG != want || l.HeadroomG != l.LimitG-want || p.EstGrossG != want {
		t.Fatalf("gross %d want %d", l.EstGrossG, want)
	}
	csv := string(PackingCSV(p, in))
	for _, must := range []string{"NOT a verified gross mass", "not a prescribed packing-list form", "DRAFT", "not given"} {
		if !strings.Contains(csv, must) {
			t.Errorf("CSV lacks %q:\n%s", must, csv)
		}
	}
}

func TestCBMRounding(t *testing.T) {
	cases := map[int64]string{96_000_000: "0.096", 499_999: "0.000", 500_000: "0.001", 1_000_000_000: "1.000", 40_032_000_000: "40.032"}
	for mm3, want := range cases {
		if got := CBM(mm3); got != want {
			t.Errorf("CBM(%d) = %s, want %s", mm3, got, want)
		}
	}
	if Kg(18250) != "18.25 kg" || Kg(30480000) != "30,480 kg" || Kg(-500) != "-0.5 kg" {
		t.Fatal(Kg(18250), Kg(30480000), Kg(-500))
	}
}

// Best fit across types: with freight quotes the cheapest mix wins; without
// them the least volume hired, and the reason says which.
func TestCombos(t *testing.T) {
	s := DefaultContainers()
	in := carton()
	fits := fitsFor(in, s) // 240, 490, 588 cartons; 417 needed
	combos, why, err := Combos(s, fits, in.CartonsNeeded(), 5)
	if err != nil {
		t.Fatal(err)
	}
	// Review fix: without quotes, two 20' (2 × 33.2 = 66.4 m³) ranked above
	// one 40' GP (67.7 m³) on volume alone, though one box is the cheaper
	// booking (see the quotes below). Fewest containers first, then volume:
	// one 40' GP, then one 40' HC, then two 20'.
	if combos[0].Counts["40GP"] != 1 || combos[0].Containers != 1 || combos[0].Basis != "volume" || !strings.Contains(why, "fewest containers") {
		t.Fatalf("%+v %s", combos[0], why)
	}
	if combos[1].Counts["40HC"] != 1 || combos[2].Counts["20GP"] != 2 {
		t.Fatalf("%+v", combos)
	}
	for i := range s {
		s[i].Freight = []int64{9000000, 12000000, 13000000}[i]
	}
	combos, why, _ = Combos(s, fits, in.CartonsNeeded(), 5)
	// Freight: 2 × 90,000 = 180,000 against 120,000 for one 40' GP.
	if combos[0].Counts["40GP"] != 1 || combos[0].Containers != 1 || combos[0].Cost != 12000000 || !strings.Contains(why, "freight") {
		t.Fatalf("%+v", combos[0])
	}
	for _, c := range combos {
		if c.Capacity < in.CartonsNeeded() {
			t.Fatalf("a mix that does not carry the order: %+v", c)
		}
		if c.Counts["20GP"] > 0 && c.Capacity-240 >= in.CartonsNeeded() {
			t.Fatalf("a mix with an unneeded container: %+v", c)
		}
	}
	// A type switched off is never offered.
	s[1].Enabled = false
	combos, _, _ = Combos(s, fits, in.CartonsNeeded(), 5)
	for _, c := range combos {
		if c.Counts["40GP"] > 0 {
			t.Fatal("a disabled type was offered")
		}
	}
}

func TestCombosRefuseHugeOrders(t *testing.T) {
	s := DefaultContainers()
	in := carton()
	in.OrderUnits = 200_000_000
	if _, _, err := Combos(s, fitsFor(in, s), in.CartonsNeeded(), 5); err == nil {
		t.Fatal("a huge search ran")
	}
}

func hasWarning(p Plan, s string) bool {
	for _, w := range p.Warnings {
		if strings.Contains(w, s) {
			return true
		}
	}
	return false
}

func rawFrom(s Settings) RawSettings {
	r := RawSettings{AllowL: "50", AllowW: "20", AllowH: "50", Currency: s.Currency}
	for _, c := range s.Containers {
		r.Containers = append(r.Containers, RawContainer{Code: c.Code, Enabled: c.Enabled,
			InsideL: itoa(c.InsideL.Value), InsideW: itoa(c.InsideW.Value), InsideH: itoa(c.InsideH.Value),
			DoorW: itoa(c.DoorW.Value), DoorH: itoa(c.DoorH.Value), TareKg: KgPlain(c.TareG.Value), MaxGrossKg: KgPlain(c.MaxGrossG.Value),
			Freight: money(c.Freight), Confirm: c.Confirmed})
	}
	return r
}

func itoa(v int64) string { return strings.TrimSpace(strings.ReplaceAll(group(v), ",", "")) }

func money(v int64) string {
	if v == 0 {
		return ""
	}
	return itoa(v/100) + "." + string([]byte{byte('0' + v%100/10), byte('0' + v%10)})
}
