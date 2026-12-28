---
name: storage-units
description: Use when adding or changing a storage unit type, a titlesheet or index card, its measurements, the printed designs, paper sizes or anything in internal/sheet.
---

# Storage units and titlesheets

Everything is in millimetres. `internal/sheet/types.go` lists the types,
`sheets.json` holds the official sheets, `render.go` draws SVG.

## Adding a box

1. Get the maker's template. Measure it from the vector data, not from a picture:
   `pdftocairo -svg template.pdf out.svg` gives the paths (1 pt = 25.4/72 mm).
   Keep the template outside the repository.
2. Add the geometry. A card with five columns and numbers on the frame can follow
   `mediaRange100` or `fanSheet` in `types.go`.
3. Add it to `types`. `Shape` names a drawing in `icons.svg`
   (`shape-<name>`, made by `scripts/draw-boxes.py`).
4. Mark a layout `Estimated` when it was not measured.
5. Add a test in `sheet_test.go`: number of places, size, that it fits its paper.
6. Say in the README table where the size comes from, and add a CHANGELOG line.

## Check

Render a page, turn it into a PNG with `rsvg-convert -d 200 -p 200`, and lay it
over the template rendered by `pdftoppm -r 200` with
`magick ours.png theirs.png -compose difference -composite diff.png`. The page is
centred, so move one picture first if the template is not.

A screen check is not a print check: a new size needs one try on paper, at 100 %.

## Gotchas

- A unit stores the type ID. Never rename or remove one.
- Draw frames and designs ourselves. No artwork or logo of a maker.
