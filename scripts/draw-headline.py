#!/usr/bin/env python3
"""Draws the name of the program: "Disc" in Expanse, "Selector" in Protomolecule
and "-flow" in Orbitron, as shapes, so that no font has to be passed on.

Writes internal/web/static/wordmark.svg for the program, which colours it, and
docs/assets/headline.svg with the logo for the README, and internal/sheet/mark.svg,
the same with INK and ACCENT for the colours, for the printed pages. Needs the three fonts in
assets/fonts/, which git ignores. Run it from the repository root after a change.
"""
import struct

FONTS = "assets/fonts/"
PARTS = [("disc", "Disc", "Expanse.otf"), ("sel", "Selector", "Protomolecule.ttf"), ("flow", "-flow", "Orbitron-Bold.ttf")]
HEIGHT, SPACE = 100, 14  # of a capital, and between the parts


class Font:
    """Reads the outlines of a TrueType font."""

    def __init__(self, path):
        with open(path, "rb") as f:  # skipcq: PTC-W6004
            self.b = b = f.read()
        self.t = {}
        for i in range(self.u16(4)):
            tag, _, at, _ = struct.unpack(">4sIII", b[12 + 16 * i:28 + 16 * i])
            self.t[tag.decode()] = at
        self.long = self.u16(self.t["head"] + 50)
        self.wide = self.u16(self.t["hhea"] + 34)
        cmap = self.t["cmap"]
        at = [cmap + struct.unpack(">I", b[cmap + 8 + 8 * i:cmap + 12 + 8 * i])[0] for i in range(self.u16(cmap + 2))]
        try:
            self.map = next(a for a in at if self.u16(a) == 4)
        except StopIteration:
            self.map = None
        if self.map is None: raise SystemExit("no format 4 cmap in this font")

    def u16(self, at): return struct.unpack(">H", self.b[at:at + 2])[0]
    def i16(self, at): return struct.unpack(">h", self.b[at:at + 2])[0]

    def glyph(self, char):
        c, m = ord(char), self.map
        n = self.u16(m + 6)
        for i in range(0, n, 2):
            if c <= self.u16(m + 14 + i):
                start, delta, ro = m + 16 + n + i, m + 16 + 2 * n + i, m + 16 + 3 * n + i
                if c < self.u16(start): break
                if not self.u16(ro): return (c + self.u16(delta)) & 0xffff
                g = self.u16(ro + self.u16(ro) + 2 * (c - self.u16(start)))
                return (g + self.u16(delta)) & 0xffff if g else 0
        raise SystemExit(f"no {char!r} in this font")

    def advance(self, g): return self.u16(self.t["hmtx"] + 4 * min(g, self.wide - 1))

    def contours(self, g):
        loca = self.t["loca"]
        a, z = (struct.unpack(">II", self.b[loca + 4 * g:loca + 4 * g + 8]) if self.long else (2 * self.u16(loca + 2 * g), 2 * self.u16(loca + 2 * g + 2)))
        if a == z: return []
        p = self.t["glyf"] + a
        n = self.i16(p)
        p += 10
        if n < 0: raise SystemExit("composite letters are not supported")
        ends = [self.u16(p + 2 * i) for i in range(n)]
        p += 2 * n
        p += 2 + self.u16(p)
        flags = []
        while len(flags) <= ends[-1]:
            f = self.b[p]
            p += 1
            flags.append(f)
            if f & 8:
                flags += [f] * self.b[p]
                p += 1
        axes = []
        for short, same in ((2, 16), (4, 32)):
            v, out = 0, []
            for f in flags:
                if f & short:
                    v += self.b[p] if f & same else -self.b[p]
                    p += 1
                elif not f & same:
                    v += self.i16(p)
                    p += 2
                out.append(v)
            axes.append(out)
        pts = list(zip(axes[0], axes[1], [f & 1 for f in flags]))
        return [pts[s:e + 1] for s, e in zip([0] + [e + 1 for e in ends], ends)]


def outline(points, put):
    """One closed line as SVG: straight, or quadratic with the points off it."""

    def mid(a, b): return ((a[0] + b[0]) / 2, (a[1] + b[1]) / 2, 1)
    full = []
    for i, p in enumerate(points):
        if not p[2] and not points[i - 1][2]: full.append(mid(points[i - 1], p))
        full.append(p)
    try:
        first = next(i for i, p in enumerate(full) if p[2])
    except StopIteration:
        first = None
    if first is None: raise SystemExit("no on-curve point in a contour")
    full = full[first:] + full[:first + 1]
    d, i = "M" + put(full[0]), 1
    while i < len(full):
        if full[i][2]:
            d += "L" + put(full[i])
            i += 1
        else:
            d += "Q" + put(full[i]) + " " + put(full[i + 1])
            i += 2
    return d + "Z"


def main():
    x, paths = 0, {}
    for name, text, file in PARTS:
        font = Font(FONTS + file)
        tall = max(y for c in font.contours(font.glyph("l" if name == "flow" else text[0])) for _, y, _ in c)
        scale, d = HEIGHT / tall, ""
        glyphs = [font.glyph(c) for c in text]
        x -= scale * min(px for c in font.contours(glyphs[0]) for px, _, _ in c)  # no empty edge
        for g in glyphs:
            for c in font.contours(g):
                d += outline(c, lambda p, x=x, scale=scale: f"{x + p[0] * scale:.1f} {HEIGHT - p[1] * scale:.1f}")
            x += font.advance(g) * scale
        paths[name] = d
        x += SPACE
    width = round(x - SPACE)

    box = f"-1 -6 {width + 2} 112"
    with open("internal/web/static/wordmark.svg", "w") as f:
        f.write(f'<svg xmlns="http://www.w3.org/2000/svg">\n  <!-- Made by scripts/draw-headline.py. The colours come from app.css. -->\n  <symbol id="name" viewBox="{box}">\n'
                f'    <path fill="currentColor" d="{paths["disc"]}"/>\n    <path fill="var(--selector)" d="{paths["sel"]}"/>\n    <path fill="currentColor" d="{paths["flow"]}"/>\n  </symbol>\n</svg>\n')
    # The inner shapes of the logo, without the outer <svg> and the <title> and
    # <desc> that only describe the file.
    with open("internal/web/static/logo.svg") as f:
        lines = f.read().splitlines()
    logo = "\n".join(line for line in lines if not line.lstrip().startswith(("<svg", "</svg", "<title", "</title", "<desc", "</desc"))).strip()
    with open("docs/assets/headline.svg", "w") as f:
        f.write(f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {width + 210} 176" role="img" aria-label="DiscSelector-flow">\n'
                '  <style>.a { fill: #142136 } .b { fill: #e65c00 } @media (prefers-color-scheme: dark) { .a { fill: #f0f4f8 } .b { fill: #ff7a1f } }</style>\n'
                f'  <g transform="translate(0 0) scale(1.375)">{logo}</g>\n  <g transform="translate(204 38)"><path class="a" d="{paths["disc"]}"/><path class="b" d="{paths["sel"]}"/><path class="a" d="{paths["flow"]}"/></g>\n</svg>\n')
    with open("internal/sheet/mark.svg", "w") as f:  # the size is in mark.go
        f.write(f'<g transform="scale(1.375)">{logo}</g><g transform="translate(204 38)"><path fill="INK" d="{paths["disc"]}{paths["flow"]}"/><path fill="ACCENT" d="{paths["sel"]}"/></g>\n')
    print("width", width, "with the logo", width + 204)


if __name__ == "__main__":
    main()
