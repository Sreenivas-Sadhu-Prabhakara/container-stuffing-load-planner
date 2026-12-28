package load

import (
	"fmt"
	"strings"
)

// RawInput is a planning job exactly as typed. It is what a saved job keeps,
// so reopening a job shows the owner their own figures and units, and it is
// parsed again every time a plan is made.
type RawInput struct {
	Name        string `json:"name"`
	CartonL     string `json:"cartonL"`
	CartonW     string `json:"cartonW"`
	CartonH     string `json:"cartonH"`
	CartonUnit  string `json:"cartonUnit"` // mm or cm
	GrossKg     string `json:"grossKg"`
	NetKg       string `json:"netKg"`
	UnitsPer    string `json:"unitsPer"`
	Upright     bool   `json:"upright"`
	MaxStack    string `json:"maxStack"`
	OrderUnits  string `json:"orderUnits"`
	UsePallets  bool   `json:"usePallets"`
	PalletL     string `json:"palletL"`
	PalletW     string `json:"palletW"`
	PalletH     string `json:"palletH"` // mm
	PalletKg    string `json:"palletKg"`
	PalletMaxH  string `json:"palletMaxH"` // mm, pallet included
	PalletMaxKg string `json:"palletMaxKg"`
	DoubleStack bool   `json:"doubleStack"`
	DunnageKg   string `json:"dunnageKg"`
}

// FieldError names the field a problem belongs to, so the interface can put
// the message beside it.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// Parse checks every field and returns the job in millimetres and grams. All
// problems are reported together; a job with any problem is not planned.
func (r RawInput) Parse() (Input, []FieldError) {
	var in Input
	var errs []FieldError
	bad := func(field string, err error) { errs = append(errs, FieldError{field, err.Error()}) }
	need := func(field, msg string) { errs = append(errs, FieldError{field, msg}) }

	unit := r.CartonUnit
	if unit == "" {
		unit = "mm"
	}
	length := func(field, typed, unit, what string, required bool) int {
		if strings.TrimSpace(typed) == "" {
			if required {
				need(field, what+" is needed")
			}
			return 0
		}
		v, err := ParseLength(typed, unit, what)
		if err != nil {
			bad(field, err)
			return 0
		}
		if required && v == 0 {
			need(field, what+" cannot be zero")
		}
		return v
	}
	in.Carton.L = length("cartonL", r.CartonL, unit, "Carton length", true)
	in.Carton.W = length("cartonW", r.CartonW, unit, "Carton width", true)
	in.Carton.H = length("cartonH", r.CartonH, unit, "Carton height", true)
	for _, d := range []struct {
		f string
		v int
	}{{"cartonL", in.Carton.L}, {"cartonW", in.Carton.W}, {"cartonH", in.Carton.H}} {
		if d.v > 0 && d.v < 20 {
			need(d.f, fmt.Sprintf("%d mm is smaller than any shipping carton — check that the unit (%s) is right", d.v, unit))
		}
	}

	if strings.TrimSpace(r.GrossKg) == "" {
		need("grossKg", "the gross weight of one full carton is needed: weight decides as often as space does")
	} else if g, err := ParseKg(r.GrossKg, "Carton gross weight"); err != nil {
		bad("grossKg", err)
	} else if g == 0 {
		need("grossKg", "a carton gross weight of zero would let any number of cartons pass the weight limit")
	} else {
		in.Carton.GrossG = g
	}
	// Denser than osmium (22.6 g/cm³, the densest metal) cannot be a carton:
	// the size was typed in cm with mm chosen, which makes it a thousand times
	// smaller and lets one container "take" the whole order.
	if vol := int64(in.Carton.L) * int64(in.Carton.W) * int64(in.Carton.H); vol > 0 && in.Carton.GrossG*1000 > 23*vol {
		need("cartonUnit", fmt.Sprintf("%s in a %d × %d × %d mm carton is denser than any metal — check the unit (%s)", Kg(in.Carton.GrossG), in.Carton.L, in.Carton.W, in.Carton.H, unit))
	}
	if g, err := optional(r.NetKg, func(s string) (int64, error) { return ParseKg(s, "Carton net weight") }); err != nil {
		bad("netKg", err)
	} else {
		in.Carton.NetG = g
		if in.Carton.GrossG > 0 && g > in.Carton.GrossG {
			need("netKg", "the net weight is more than the gross weight — the two look swapped")
		}
	}
	if strings.TrimSpace(r.UnitsPer) == "" {
		need("unitsPer", "units per carton are needed to turn the order into cartons")
	} else if n, err := ParseCount(r.UnitsPer, "Units per carton"); err != nil {
		bad("unitsPer", err)
	} else if n == 0 {
		need("unitsPer", "a carton must hold at least one unit")
	} else {
		in.Carton.Units = n
	}
	if n, err := optional(r.MaxStack, func(s string) (int64, error) { return ParseCount(s, "Stack limit") }); err != nil {
		bad("maxStack", err)
	} else if strings.TrimSpace(r.MaxStack) != "" && n == 0 {
		need("maxStack", "a stack limit of 0 means nothing may be loaded — leave it empty for no limit")
	} else if n > 1000 {
		need("maxStack", "that stack limit is not a carton marking")
	} else {
		in.Carton.MaxStack = int(n)
	}
	in.Carton.Upright = r.Upright || in.Carton.MaxStack > 0

	if strings.TrimSpace(r.OrderUnits) == "" {
		need("orderUnits", "the order quantity in units is needed")
	} else if n, err := ParseCount(r.OrderUnits, "Order quantity"); err != nil {
		bad("orderUnits", err)
	} else if n == 0 {
		need("orderUnits", "an order of zero units has nothing to load")
	} else {
		in.OrderUnits = n
	}

	if g, err := optional(r.DunnageKg, func(s string) (int64, error) { return ParseKg(s, "Dunnage and lashing") }); err != nil {
		bad("dunnageKg", err)
	} else {
		in.DunnageG = g
	}

	in.UsePallets = r.UsePallets
	if r.UsePallets {
		in.Pallet.L = length("palletL", r.PalletL, "mm", "Pallet length", true)
		in.Pallet.W = length("palletW", r.PalletW, "mm", "Pallet width", true)
		in.Pallet.H = length("palletH", r.PalletH, "mm", "Pallet height", true)
		in.Pallet.MaxLoadH = length("palletMaxH", r.PalletMaxH, "mm", "Loaded pallet height limit", false)
		if in.Pallet.MaxLoadH > 0 && in.Pallet.MaxLoadH <= in.Pallet.H {
			need("palletMaxH", "the loaded height limit is no taller than the empty pallet")
		}
		if strings.TrimSpace(r.PalletKg) == "" {
			need("palletKg", "type the empty pallet's weight: pallets are weighed into the gross mass and a forgotten one is a common way to go over")
		} else if g, err := ParseKg(r.PalletKg, "Pallet weight"); err != nil {
			bad("palletKg", err)
		} else if g == 0 {
			need("palletKg", "an empty pallet always weighs something — weigh one")
		} else {
			in.Pallet.WeightG = g
		}
		if g, err := optional(r.PalletMaxKg, func(s string) (int64, error) { return ParseKg(s, "Pallet load rating") }); err != nil {
			bad("palletMaxKg", err)
		} else {
			in.Pallet.MaxLoadG = g
			if r.PalletMaxKg != "" && g > 0 && in.Carton.GrossG > g {
				need("palletMaxKg", "one carton is heavier than the pallet's load rating")
			}
		}
		in.Pallet.DoubleStack = r.DoubleStack
	}
	return in, errs
}

// Settings are the shipper's own figures, kept in the data file.
type Settings struct {
	Containers []ContainerSpec `json:"containers"`
	Allowance  Allowance       `json:"allowance"`
	MarginG    int64           `json:"marginG"`  // kept below every gross limit
	Currency   string          `json:"currency"` // of the freight quotes: INR, PHP or USD
}

// DefaultSettings is the starting point for a new data file.
func DefaultSettings() Settings {
	return Settings{Containers: DefaultContainers(), Allowance: DefaultAllowance(), Currency: "INR"}
}

// RawContainer is one container type's figures as typed in the settings form.
type RawContainer struct {
	Code       string `json:"code"`
	Enabled    bool   `json:"enabled"`
	InsideL    string `json:"insideL"`
	InsideW    string `json:"insideW"`
	InsideH    string `json:"insideH"`
	DoorW      string `json:"doorW"`
	DoorH      string `json:"doorH"`
	TareKg     string `json:"tareKg"`
	MaxGrossKg string `json:"maxGrossKg"`
	OtherLimit string `json:"otherLimitKg"`
	Freight    string `json:"freight"`
	Confirm    bool   `json:"confirm"` // the owner says these figures are checked against the real container
}

// RawSettings is the settings form as typed.
type RawSettings struct {
	Containers []RawContainer `json:"containers"`
	AllowL     string         `json:"allowL"`
	AllowW     string         `json:"allowW"`
	AllowH     string         `json:"allowH"`
	MarginKg   string         `json:"marginKg"`
	Currency   string         `json:"currency"`
}

// ApplySettings returns current with the typed figures applied. A figure the
// owner changes takes "your figure" as its source. Confirming is a statement
// about exact numbers: a confirmed container whose figures change goes back to
// unconfirmed, even if the confirm box arrived still ticked, and must be
// confirmed again in a later save.
func ApplySettings(current Settings, raw RawSettings, today string) (Settings, []FieldError) {
	var errs []FieldError
	next := current
	next.Containers = append([]ContainerSpec{}, current.Containers...)
	mm := func(field, typed, what string) int64 {
		v, err := ParseLength(typed, "mm", what)
		if err != nil {
			errs = append(errs, FieldError{field, err.Error()})
		}
		return int64(v)
	}
	kg := func(field, typed, what string) int64 {
		v, err := ParseKg(typed, what)
		if err != nil {
			errs = append(errs, FieldError{field, err.Error()})
		}
		return v
	}
	for _, rc := range raw.Containers {
		i := -1
		for j, c := range next.Containers {
			if c.Code == rc.Code {
				i = j
			}
		}
		if i < 0 {
			errs = append(errs, FieldError{"containers", fmt.Sprintf("there is no container type %q", rc.Code)})
			continue
		}
		c := next.Containers[i]
		p := rc.Code + "."
		before := len(errs)
		set := func(fig *Figure, v int64) bool {
			if fig.Value == v {
				return false
			}
			fig.Value, fig.Source = v, "your figure"
			return true
		}
		changed := false
		changed = set(&c.InsideL, mm(p+"insideL", rc.InsideL, c.Label+" inside length")) || changed
		changed = set(&c.InsideW, mm(p+"insideW", rc.InsideW, c.Label+" inside width")) || changed
		changed = set(&c.InsideH, mm(p+"insideH", rc.InsideH, c.Label+" inside height")) || changed
		changed = set(&c.DoorW, mm(p+"doorW", rc.DoorW, c.Label+" door width")) || changed
		changed = set(&c.DoorH, mm(p+"doorH", rc.DoorH, c.Label+" door height")) || changed
		changed = set(&c.TareG, kg(p+"tareKg", rc.TareKg, c.Label+" tare")) || changed
		changed = set(&c.MaxGrossG, kg(p+"maxGrossKg", rc.MaxGrossKg, c.Label+" maximum gross")) || changed
		if other, err := optional(rc.OtherLimit, func(s string) (int64, error) { return ParseKg(s, c.Label+" own gross limit") }); err != nil {
			errs = append(errs, FieldError{p + "otherLimitKg", err.Error()})
		} else {
			changed = changed || other != c.OtherLimitG
			c.OtherLimitG = other
		}
		if f, err := optional(rc.Freight, func(s string) (int64, error) { return ParseDecimal(s, 2, c.Label+" freight") }); err != nil {
			errs = append(errs, FieldError{p + "freight", err.Error()})
		} else {
			c.Freight = f // a freight quote is not a container figure: it does not touch confirmation
		}
		c.Enabled = rc.Enabled
		if len(errs) > before {
			continue // the figures did not all read; checking them against each other would only add noise
		}
		if c.DoorW.Value > c.InsideW.Value || c.DoorH.Value > c.InsideH.Value {
			errs = append(errs, FieldError{p + "doorH", c.Label + ": the door opening is larger than the inside — check the figures"})
		}
		if c.TareG.Value >= c.MaxGrossG.Value {
			errs = append(errs, FieldError{p + "tareKg", c.Label + ": the tare is not below the maximum gross"})
		}
		if c.InsideL.Value == 0 || c.InsideW.Value == 0 || c.InsideH.Value == 0 || c.MaxGrossG.Value == 0 {
			errs = append(errs, FieldError{p + "insideL", c.Label + ": inside size and maximum gross must not be zero"})
		}
		switch {
		case !rc.Confirm:
			c.Confirmed, c.ConfirmedAt = false, ""
		case changed && c.Confirmed:
			// The tick was given for the old numbers. Changed numbers are
			// unconfirmed until the owner confirms them in a save of their own.
			c.Confirmed, c.ConfirmedAt = false, ""
		case !c.Confirmed:
			c.Confirmed, c.ConfirmedAt = true, today
		}
		next.Containers[i] = c
	}
	for _, a := range []struct {
		f, typed string
		dst      *int
		what     string
	}{{"allowL", raw.AllowL, &next.Allowance.L, "Length allowance"}, {"allowW", raw.AllowW, &next.Allowance.W, "Width allowance"}, {"allowH", raw.AllowH, &next.Allowance.H, "Height allowance"}} {
		v, err := optional(a.typed, func(s string) (int64, error) { l, e := ParseLength(s, "mm", a.what); return int64(l), e })
		if err != nil {
			errs = append(errs, FieldError{a.f, err.Error()})
			continue
		}
		*a.dst = int(v)
	}
	if m, err := optional(raw.MarginKg, func(s string) (int64, error) { return ParseKg(s, "Weight margin") }); err != nil {
		errs = append(errs, FieldError{"marginKg", err.Error()})
	} else {
		next.MarginG = m
	}
	switch raw.Currency {
	case "INR", "PHP", "USD":
		next.Currency = raw.Currency
	case "":
	default:
		errs = append(errs, FieldError{"currency", fmt.Sprintf("%q is not INR, PHP or USD", raw.Currency)})
	}
	return next, errs
}
