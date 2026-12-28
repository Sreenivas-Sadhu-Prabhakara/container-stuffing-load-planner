package load

import (
	"fmt"
	"regexp"
	"strings"
)

// Everything the planner counts is an integer: lengths in millimetres, masses
// in grams, money in minor units (paise or centavos). A typed number is read
// as an exact decimal and scaled, never through a binary float, so "18.25 kg"
// is 18 250 g and stays 18 250 g.

var (
	plainDigits   = regexp.MustCompile(`^[0-9]+$`)
	international = regexp.MustCompile(`^[0-9]{1,3}(,[0-9]{3})+$`)          // 100,000 and 1,000,000
	indian        = regexp.MustCompile(`^[0-9]{1,2}(,[0-9]{2})*,[0-9]{3}$`) // 1,00,000 and 10,00,000
)

// ParseDecimal reads a non-negative decimal typed by a person and returns it
// multiplied by 10^places. A comma is accepted only as a well-formed thousands
// separator, in Indian (1,00,000) or international (100,000) grouping. Anything
// else with a comma — a decimal comma such as 1,5 or a misplaced group such as
// 1,00,00 — is refused with a message that repeats what was typed, because
// stripping the commas would silently turn 1,5 into 15.
func ParseDecimal(typed string, places int, what string) (int64, error) {
	s := strings.TrimSpace(typed)
	if s == "" {
		return 0, fmt.Errorf("%s is empty", what)
	}
	if strings.HasPrefix(s, "-") {
		return 0, fmt.Errorf("%s cannot be negative (you typed %q)", what, typed)
	}
	s = strings.TrimPrefix(s, "+")
	whole, frac, hasPoint := strings.Cut(s, ".")
	if hasPoint && strings.Contains(frac, ".") {
		return 0, fmt.Errorf("%s: %q has more than one decimal point", what, typed)
	}
	if strings.Contains(whole, ",") {
		if !international.MatchString(whole) && !indian.MatchString(whole) {
			return 0, fmt.Errorf("%s: %q is not a number this tool can read safely — a comma is accepted only between groups of thousands (1,00,000 or 100,000); for a decimal use a point, e.g. 1.5", what, typed)
		}
		whole = strings.ReplaceAll(whole, ",", "")
	}
	if whole == "" {
		whole = "0"
	}
	if !plainDigits.MatchString(whole) {
		return 0, fmt.Errorf("%s: %q is not a number", what, typed)
	}
	if hasPoint {
		if frac == "" || !plainDigits.MatchString(frac) {
			return 0, fmt.Errorf("%s: %q is not a number", what, typed)
		}
		if len(frac) > places {
			return 0, fmt.Errorf("%s: %q has more decimal places than this field holds (at most %d)", what, typed, places)
		}
	}
	whole = strings.TrimLeft(whole, "0")
	if len(whole)+places > 15 {
		return 0, fmt.Errorf("%s: %q is too large", what, typed)
	}
	var v int64
	for _, c := range whole {
		v = v*10 + int64(c-'0')
	}
	for i := 0; i < places; i++ {
		v *= 10
		if i < len(frac) {
			v += int64(frac[i] - '0')
		}
	}
	return v, nil
}

// ParseLength reads a length typed in mm (whole millimetres) or cm (to one
// decimal place, which is a whole millimetre) and returns millimetres.
func ParseLength(typed, unit, what string) (int, error) {
	var v int64
	var err error
	switch unit {
	case "mm":
		v, err = ParseDecimal(typed, 0, what+" (mm)")
	case "cm":
		v, err = ParseDecimal(typed, 1, what+" (cm)")
	default:
		return 0, fmt.Errorf("%s: unit %q is not mm or cm", what, unit)
	}
	if err != nil {
		return 0, err
	}
	if v > 100000 {
		return 0, fmt.Errorf("%s: %s %s is longer than 100 m — check the unit", what, typed, unit)
	}
	return int(v), nil
}

// ParseKg reads kilograms to at most three decimals and returns grams.
func ParseKg(typed, what string) (int64, error) { return ParseDecimal(typed, 3, what+" (kg)") }

// ParseCount reads a whole number.
func ParseCount(typed, what string) (int64, error) { return ParseDecimal(typed, 0, what) }

// optional returns zero for an empty field and parses anything else.
func optional(typed string, parse func(string) (int64, error)) (int64, error) {
	if strings.TrimSpace(typed) == "" {
		return 0, nil
	}
	return parse(typed)
}
