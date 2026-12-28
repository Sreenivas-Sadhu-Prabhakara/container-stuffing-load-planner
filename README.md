# Container Stuffing & Load Planner

Part of **Open MSME**, free open-source tools for micro and small businesses in India and the Philippines
(https://sreenivas-sadhu-prabhakara.github.io/openmsme/).

## What it does

You enter a carton's outer size, its gross (and, if you like, net) weight, the units per carton and the
order quantity. The tool then works out, for a 20' standard, a 40' standard and a 40' high cube container:

- **cartons by space**, built as a real load. Floor-loaded cartons go in walls from the front end to the door,
  each wall a guillotine pattern a loader can follow, with walls of different depths combined to use up the
  length. Palletised cartons are built into unit loads first (no overhang, under your height limit and the door
  opening), then placed on the floor one or two high;
- **cartons by weight**: tare + dunnage + pallets + cartons against the container's maximum gross mass, or your own
  lower limit, less a margin you choose. Whichever limit runs out first decides, and the tool names it;
- **the mixes of containers that carry the order**, ranked by your freight quotes or, without them, by the fewest
  containers and then the inside volume hired;
- **the load plan and packing-list figures** for the mix you choose: carton numbers per container, cartons, units,
  net and gross weight, pallets, m³, the estimated gross mass against the limit, wall-by-wall or pallet loading
  steps, a top view and wall view of each container, a CSV download and a print view.

The usable-volume ÷ carton-volume figure is shown beside each answer as a warning of how far the usual CBM
shortcut overstates what fits. It is never the answer.

## Who it's for

Small exporters in India and the Philippines who pack one kind of carton, loose or on pallets, into full
containers. It suits anyone who wants to know before booking whether the order fits a 20' or needs a 40',
and what to write on the packing list.

## The named rules it implements

| Rule | What the tool does | Source (read 2026-12-29) |
|---|---|---|
| SOLAS chapter VI regulation 2, verified gross mass (in force 1 July 2016); IMO MSC.1/Circ.1475 | Every gross figure is labelled an estimate, **not a VGM**. The VGM has to be obtained by weighing (Method 1: the packed container; Method 2: all contents plus the tare), by the shipper, before loading. The tool declares no VGM. | https://www.imo.org/en/ourwork/safety/pages/verification-of-the-gross-mass.aspx |
| Maximum gross mass on the container's CSC plate | The plan stays under it. The starting value of 30,480 kg is the rating ISO 668:1995 Amd 1:2005 set for 1CC and the figure most widely quoted for a 20'. Later ISO 668 editions allow higher ratings, so it may understate a 40'. **Editable; DRAFT until you confirm.** | https://cdn.standards.iteh.ai/samples/39867/fba26754ab2c48f6a47e019795ce76bd/ISO-668-1995-Amd-1-2005.pdf |
| 20' tare (starting value 2,180 kg) | 30,480 kg less Maersk's published 28,300 kg maximum payload for a 20' standard steel container. **Editable; DRAFT until you confirm.** | https://www.maersk.com/en/support/faqs/cargo-weight-limit |
| 40' high cube inside size and door (12,032 × 2,352 × 2,700 mm; door 2,340 × 2,597 mm) | Read from Hapag-Lloyd's fleet page as it appeared in a search result: the page refused a direct read and its labels were not visible, so width/height pairs are inferred. **Editable; DRAFT until you confirm.** | https://www.hapag-lloyd.com/en/services-information/cargo-fleet/container/40-standard-high-cube.html |
| 20'/40' standard inside size and door, 40' tares | Commonly published typical values; **no source was checked**, and the interface says so beside each figure. | — |
| National VGM tolerances; road gross and axle limits (India, Philippines) | **Not applied**: set per country and per truck. Enter your own lower gross limit and a margin. | — (the catalog's law check left the SOLAS VGM tolerances unsettled) |
| Pallet footprints 1200×800, 1200×1000, 1219×1016 (48×40 in), 1100×1100 | Footprint presets only. The pallet's height and empty weight are always typed by you. | — |

The planning allowance (50 / 20 / 50 mm free in length, width, height) is the tool's own starting choice and is
labelled that way. It is not a rule.

The IMDG Code and IATA DGR edition changes noted in the catalog's law check (Amendment 42-24 mandatory through
2027, 43-26 from 2028; IATA 68th edition from 1 January 2027) do not apply here: this tool does not plan or
declare dangerous goods.

All container figures live in one file, `internal/load/params.go`, each with its source.

## Install and run

Go 1.25 or later, standard library only.

```sh
go build -o container-stuffing-load-planner .
./container-stuffing-load-planner                       # http://127.0.0.1:8080/
./container-stuffing-load-planner -addr 127.0.0.1:8174 -data ~/load-planner.json
go test ./...
```

The data file (default `./container-stuffing-load-planner-data.json`) holds your container figures,
confirmations, freight quotes and saved jobs. It is written atomically with mode 0600, so only your user
account (and an administrator of the machine) can read it. An empty, cut-off or foreign file is refused at
start-up rather than opened as new. The tool binds to loopback and makes no outbound network call. The CSV is
always named `load-plan.csv` and carries no order or buyer detail in its name.

## Scope and accuracy — what it does NOT do

- **It does not produce a VGM.** Its gross mass is a planning estimate from your figures. Weigh, by Method 1 or 2.
- **Container figures are typical until you confirm them.** Inside size, door, tare and maximum gross vary by
  container series. Every plan is stamped DRAFT, on screen, in print and in the CSV, until each type it uses has
  been confirmed. Changing a confirmed figure un-confirms it.
- **The patterns are good, buildable layouts, not a proven maximum.** The 2D search covers guillotine patterns.
  Very small cartons fall back to the best uniform or two-block pattern. A careful loader may sometimes fit a few
  more, and a bulging carton fewer.
- **One carton size per job.** No mixed cartons, no non-box cargo, no centre-of-gravity or floor-load
  distribution check, no lashing calculation, no reefers, open-tops or flat-racks.
- **A part-full last carton is weighed as a full one** (an upper bound), and the plan tells you to weigh it.
- **The CSV is this tool's own working layout**, not a prescribed packing-list form. Copy its figures into the
  form your buyer, bank or carrier asks for.
- **Double stacking** is offered when you tick it, and the plan warns you to check that cartons and pallets are
  rated for the load above. The tool cannot know that.
- It does not book containers, and it does not plan dangerous goods.

## Licence

MIT. See `LICENSE`.
