package load

import (
	"strings"
	"testing"
)

// Trap: a typed number read wrongly. A comma is accepted only as a
// well-formed thousands separator.
func TestParseDecimalGroupings(t *testing.T) {
	ok := []struct {
		in     string
		places int
		want   int64
	}{
		{"1,00,000", 0, 100000},   // Indian grouping
		{"10,00,000", 0, 1000000}, // Indian grouping
		{"100,000", 0, 100000},    // international grouping
		{"1,000,000", 0, 1000000},
		{"1,000", 0, 1000},
		{"12.5", 3, 12500}, // kg to grams, exact
		{"18.25", 3, 18250},
		{"0.001", 3, 1},
		{".5", 3, 500},
		{" 42 ", 0, 42},
		{"+7", 0, 7},
		{"1,234.56", 2, 123456},
	}
	for _, c := range ok {
		got, err := ParseDecimal(c.in, c.places, "x")
		if err != nil || got != c.want {
			t.Errorf("ParseDecimal(%q, %d) = %d, %v; want %d", c.in, c.places, got, err, c.want)
		}
	}
	refused := []struct{ in, says string }{
		{"1,5", `"1,5"`},         // decimal comma must not become 15
		{"1,00,00", `"1,00,00"`}, // misplaced group must not become 10000
		{"80,50", `"80,50"`},
		{"1,0000", `"1,0000"`},
		{",500", `",500"`},
		{"-3", `"-3"`},
		{"1.2.3", `"1.2.3"`},
		{"12kg", `"12kg"`},
		{"", "empty"},
		{"1.", `"1."`},
	}
	for _, c := range refused {
		_, err := ParseDecimal(c.in, 3, "Field")
		if err == nil {
			t.Errorf("ParseDecimal(%q) was accepted", c.in)
			continue
		}
		if !strings.Contains(err.Error(), c.says) {
			t.Errorf("ParseDecimal(%q) error %q does not repeat what was typed", c.in, err)
		}
	}
}

func TestParseDecimalTooManyPlacesIsRefusedNotRounded(t *testing.T) {
	if _, err := ParseKg("12.3456", "w"); err == nil {
		t.Fatal("four decimals of a kilogram were silently rounded")
	}
	if _, err := ParseLength("400.5", "mm", "len"); err == nil {
		t.Fatal("half a millimetre was silently rounded")
	}
}

func TestParseLengthUnits(t *testing.T) {
	if v, err := ParseLength("40.5", "cm", "len"); err != nil || v != 405 {
		t.Fatalf("40.5 cm = %d, %v; want 405 mm", v, err)
	}
	if v, err := ParseLength("405", "mm", "len"); err != nil || v != 405 {
		t.Fatalf("405 mm = %d, %v", v, err)
	}
	if _, err := ParseLength("40", "in", "len"); err == nil {
		t.Fatal("an unknown unit was accepted")
	}
	if _, err := ParseLength("200000", "mm", "len"); err == nil {
		t.Fatal("a 200 m carton was accepted")
	}
}

// Review fix: 60 × 40 × 40 typed with mm chosen (meant cm) read as a tiny
// carton of 18 kg, and one 20' was said to carry an order that needs two.
func TestCartonSizeInTheWrongUnitIsRefused(t *testing.T) {
	r := RawInput{CartonL: "60", CartonW: "40", CartonH: "40", CartonUnit: "mm", GrossKg: "18", UnitsPer: "24", OrderUnits: "10000"}
	if _, errs := r.Parse(); len(errs) != 1 || errs[0].Field != "cartonUnit" || !strings.Contains(errs[0].Message, "check the unit") {
		t.Fatalf("%+v", errs)
	}
	r.CartonUnit = "cm"
	if _, errs := r.Parse(); len(errs) != 0 {
		t.Fatalf("%+v", errs)
	}
	// A carton of gold bars, 19.3 g/cm³ at most, still reads.
	gold := RawInput{CartonL: "100", CartonW: "100", CartonH: "100", GrossKg: "19.3", UnitsPer: "1", OrderUnits: "1"}
	if _, errs := gold.Parse(); len(errs) != 0 {
		t.Fatalf("%+v", errs)
	}
}
