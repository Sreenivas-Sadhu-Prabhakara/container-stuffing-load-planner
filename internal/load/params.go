package load

// This is the ONE file that holds the figures the planner is measured against.
// None of them is a figure for the container a shipper will actually be given:
// inside dimensions, door openings and tare differ from one manufacturer and
// one container series to the next, and the maximum gross mass that counts is
// the one on that container's CSC safety-approval plate. So every container
// type starts as "typical, unconfirmed", the interface shows where each figure
// came from, and every plan is stamped DRAFT until the shipper has checked the
// figures of each container type the plan uses against their booking or the
// box itself and confirmed them.

// Sources, as read on 29 December 2026.
const (
	SrcMaerskPayload = "Maersk, 'What is the weight limit for the cargo?' — 20' standard steel maximum payload 28,300 kg; 40' standard steel 28,870 kg; country limits may differ (https://www.maersk.com/en/support/faqs/cargo-weight-limit, read 2026-12-29)"
	SrcMaxGross      = "30,480 kg is the maximum gross mass quoted most widely for a 20' dry container and is the rating ISO 668:1995 Amd 1:2005 set for 1CC containers; later ISO 668 editions allow higher ratings, so the container's own CSC plate governs (https://cdn.standards.iteh.ai/samples/39867/fba26754ab2c48f6a47e019795ce76bd/ISO-668-1995-Amd-1-2005.pdf, read 2026-12-29)"
	SrcHapag40HC     = "Hapag-Lloyd 40' standard high cube fleet page, as shown in a search result (the page itself refused the request): inside length 12,032 mm, 2,352 × 2,700 mm and 2,340 × 2,597 mm (the labels were not visible; read here as inside width × height and door width × height) (https://www.hapag-lloyd.com/en/services-information/cargo-fleet/container/40-standard-high-cube.html, read 2026-12-29)"
	SrcUnsourced     = "no source checked — a commonly published typical value; enter the figure for your container"
)

// SrcVGM is the rule behind the warning printed on every gross-mass figure.
const SrcVGM = "SOLAS chapter VI regulation 2 (in force 1 July 2016) and IMO MSC.1/Circ.1475: a packed container may not be loaded on a ship without a verified gross mass obtained by Method 1 (weighing the packed container) or Method 2 (weighing all contents and adding the tare). The shipper is responsible for it (https://www.imo.org/en/ourwork/safety/pages/verification-of-the-gross-mass.aspx, read 2026-12-29)"

// Figure is one number of a container type with the source it came from.
type Figure struct {
	Value  int64  `json:"value"`
	Source string `json:"source"`
}

// ContainerSpec is one container type. Lengths are millimetres, masses grams,
// freight in minor units of the settings currency.
type ContainerSpec struct {
	Code        string `json:"code"`
	Label       string `json:"label"`
	InsideL     Figure `json:"insideL"`
	InsideW     Figure `json:"insideW"`
	InsideH     Figure `json:"insideH"`
	DoorW       Figure `json:"doorW"`
	DoorH       Figure `json:"doorH"`
	TareG       Figure `json:"tareG"`
	MaxGrossG   Figure `json:"maxGrossG"`
	OtherLimitG int64  `json:"otherLimitG"` // a lower gross limit the shipper sets (road, carrier booking, port); 0 = none set
	Freight     int64  `json:"freight"`     // the shipper's own freight quote per container; 0 = none set
	Enabled     bool   `json:"enabled"`
	Confirmed   bool   `json:"confirmed"`
	ConfirmedAt string `json:"confirmedAt,omitempty"`
}

// DefaultContainers are the three types the planner compares by default.
func DefaultContainers() []ContainerSpec {
	return []ContainerSpec{
		{
			Code: "20GP", Label: "20' standard (dry)",
			InsideL: Figure{5898, SrcUnsourced}, InsideW: Figure{2352, SrcUnsourced}, InsideH: Figure{2393, SrcUnsourced},
			DoorW: Figure{2340, SrcUnsourced}, DoorH: Figure{2280, SrcUnsourced},
			// Tare is the Maersk payload taken from the 30,480 kg maximum gross.
			TareG:     Figure{2180000, "30,480 kg max gross less Maersk's 28,300 kg maximum payload — " + SrcMaerskPayload},
			MaxGrossG: Figure{30480000, SrcMaxGross},
			Enabled:   true,
		},
		{
			Code: "40GP", Label: "40' standard (dry)",
			InsideL: Figure{12032, SrcUnsourced}, InsideW: Figure{2352, SrcUnsourced}, InsideH: Figure{2393, SrcUnsourced},
			DoorW: Figure{2340, SrcUnsourced}, DoorH: Figure{2280, SrcUnsourced},
			TareG:     Figure{3750000, SrcUnsourced},
			MaxGrossG: Figure{30480000, SrcMaxGross + "; many 40' boxes are plated higher, which this lower figure understates"},
			Enabled:   true,
		},
		{
			Code: "40HC", Label: "40' high cube (dry)",
			InsideL: Figure{12032, SrcHapag40HC}, InsideW: Figure{2352, SrcHapag40HC}, InsideH: Figure{2700, SrcHapag40HC},
			DoorW: Figure{2340, SrcHapag40HC}, DoorH: Figure{2597, SrcHapag40HC},
			TareG:     Figure{3900000, SrcUnsourced},
			MaxGrossG: Figure{30480000, SrcMaxGross + "; many 40' boxes are plated higher, which this lower figure understates"},
			Enabled:   true,
		},
	}
}

// PalletPreset is a footprint only. Pallet height and the empty pallet's
// weight vary with the pallet in front of you, so the shipper always types
// those two: a forgotten pallet weight is a classic way to go overweight.
type PalletPreset struct {
	Code  string `json:"code"`
	Label string `json:"label"`
	L     int    `json:"l"`
	W     int    `json:"w"`
}

// PalletPresets are footprints in common use. 1200×800 is the EUR pallet and
// 1219×1016 is 48×40 inches; 1200×1000 and 1100×1100 are the other two
// footprints met most in Indian and Philippine export loading.
func PalletPresets() []PalletPreset {
	return []PalletPreset{
		{"1200x800", "1200 × 800 mm (EUR)", 1200, 800},
		{"1200x1000", "1200 × 1000 mm", 1200, 1000},
		{"1219x1016", "1219 × 1016 mm (48 × 40 in)", 1219, 1016},
		{"1100x1100", "1100 × 1100 mm", 1100, 1100},
	}
}

// Allowance is the space the shipper keeps free in each container: a gap at
// the door, side play for loading, headroom. It is the shipper's own planning
// choice, not a rule. The defaults below are this tool's, and they are shown
// as such.
type Allowance struct {
	L int `json:"l"`
	W int `json:"w"`
	H int `json:"h"`
}

// DefaultAllowance is this tool's starting allowance, in millimetres.
func DefaultAllowance() Allowance { return Allowance{L: 50, W: 20, H: 50} }
