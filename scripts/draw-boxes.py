#!/usr/bin/env python3
"""Draws the storage units in internal/web/static/icons.svg.

Every box is built from a cross-section that is pushed along its length and
shaded, so the drawings are our own: right in shape, proportion and colour, but
not traced from product pictures and without any logo.
Run it from the repository root after a change.
"""
import math, re

FILE = "internal/web/static/icons.svg"
GREY, BLACK, FX = (96, 99, 105), (48, 50, 54), (58, 60, 66)
SILVER = (176, 179, 184)


def hexa(c, f=1.0):
    return "#" + "".join(f"{max(0, min(255, round(v * f))):02x}" for v in c)


def path(pts, fill, extra=""):
    d = "M" + "L".join(f"{x:.1f} {y:.1f}" for x, y in pts) + "Z"
    return f'<path d="{d}" fill="{fill}"{extra}/>'


def seam(color):  # hides the hairline between two neighbouring faces
    return f' stroke="{color}" stroke-width=".25"'


def oval(depth, n=2.0, steps=28, tilt=0.0):
    """Cross-section: (forward, up), 1 high, standing on 0."""
    out = []
    for i in range(steps):
        a = 2 * math.pi * i / steps
        c, s = math.cos(a), math.sin(a)
        u = math.copysign(abs(c) ** (2 / n), c) * depth / 2
        z = math.copysign(abs(s) ** (2 / n), s) / 2 + .5
        out.append((u + tilt * (z - .5), z))
    return out


def rect(depth):
    d = depth / 2
    return [(d, 0), (d, 1), (-d, 1), (-d, 0)]


class Box:
    """Seen from the front left: the left end and the front are visible."""

    def __init__(self, length, height, profile, color, rise=.2):
        self.h, self.profile, self.color, self.out = height, profile, color, []
        self.along = (length, -length * rise)
        ends = [self.at(0, u, z) for u, z in profile] + [self.at(1, u, z) for u, z in profile]
        xs, ys = [p[0] for p in ends], [p[1] for p in ends]
        self.dx, self.dy = 32 - (min(xs) + max(xs)) / 2, 21 - (min(ys) + max(ys)) / 2

    dx = dy = 0

    def at(self, t, u, z):
        return (self.along[0] * t + .5 * u * self.h + self.dx, self.along[1] * t + (.2 * u - z) * self.h + self.dy)

    def body(self):
        n = len(self.profile)
        for i, a in enumerate(self.profile):
            b = self.profile[(i + 1) % n]
            q = [self.at(0, *a), self.at(1, *a), self.at(1, *b), self.at(0, *b)]
            area = sum(q[k][0] * q[(k + 1) % 4][1] - q[(k + 1) % 4][0] * q[k][1] for k in range(4))
            if area >= 0:  # faces away
                continue
            nu, nz = b[1] - a[1], a[0] - b[0]
            size = math.hypot(nu, nz) or 1
            light = max(0, (nu * .55 + nz * .83) / size)
            c = hexa(self.color, .55 + .5 * light + 1.1 * light ** 14)
            self.out.append(path(q, c, seam(c)))
        return self

    def end(self, f=.5, inner=None):
        c = hexa(self.color, f)
        self.out.append(path([self.at(0, *p) for p in self.profile], c, seam(c)))
        if inner:
            pts = [self.at(0, u * .72, (z - .5) * .72 + .5) for u, z in self.profile]
            self.out.append(path(pts, hexa(inner)))
        return self

    def front(self, z):
        """How far forward the cross-section reaches at height z."""
        n, best = len(self.profile), 0
        for i, a in enumerate(self.profile):
            b = self.profile[(i + 1) % n]
            lo, hi = sorted((a[1], b[1]))
            if lo <= z <= hi:
                f = (z - a[1]) / (b[1] - a[1]) if b[1] != a[1] else 0
                best = max(best, a[0] + f * (b[0] - a[0]))
        return best

    def band(self, z0, z1, color, t0=.03, t1=.97):
        a, b = self.front(z0), self.front(z1)
        self.out.append(path([self.at(t0, a, z0), self.at(t1, a, z0), self.at(t1, b, z1), self.at(t0, b, z1)], color))
        return self

    def slider(self, z=.27, t=.46):
        """The slot along the front with the button that picks a disc."""
        self.band(z - .035, z + .035, "#c9ccd2")
        self.band(z - .075, z + .075, "#f4f5f7", t, t + .07)
        return self

    def feet(self):
        u = self.front(.2) * .8
        q = [self.at(.1, u, .1), self.at(.98, u, .1), self.at(1, u * 1.35, -.02), self.at(.08, u * 1.35, -.02)]
        self.out.insert(0, path(q, hexa(self.color, .45)))
        return self

    def handle(self):
        a, b = self.at(.22, 0, .97), self.at(.78, 0, .97)
        rise = self.h * .42
        d = f"M{a[0]:.1f} {a[1]:.1f}C{a[0]:.1f} {a[1] - rise:.1f} {b[0]:.1f} {b[1] - rise:.1f} {b[0]:.1f} {b[1]:.1f}"
        self.out.insert(0, f'<path d="{d}" fill="none" stroke="{hexa(self.color, .8)}" stroke-width="2.4" stroke-linecap="round"/>')
        return self

    def svg(self):
        return "".join(self.out)


def selector(length, height, color=BLACK, depth=1.0, n=3.2):
    return Box(length, height, oval(depth, n), color).feet().body().end().slider()


def fx(length, height):
    b = Box(length, height, oval(.95, 2.2, tilt=-.18), FX, rise=.26).body().end(.42)
    return b.band(.13, .2, "#e3e5e9").slider(.3, .5)


def chest(color, top, knob):
    """A square box with a lid: the Browser and the Studio."""

    def f(k): return hexa(color, k)
    o = [path([(14, 12), (34, 15), (34, 38), (18, 34)], f(.6)), path([(34, 15), (50, 11), (47, 33), (34, 38)], f(1)),
         path([(14, 12), (31, 7), (50, 11), (34, 15)], top)]
    return "".join(o) + knob


def discus(cx, cy, rx, ry, thick, color):
    side = f"M{cx - rx} {cy}V{cy + thick}A{rx} {ry} 0 0 0 {cx + rx} {cy + thick}V{cy}Z"
    return (f'<path d="{side}" fill="{hexa(color, .6)}"/><ellipse cx="{cx}" cy="{cy}" rx="{rx}" ry="{ry}" fill="{hexa(color, 1.15)}"/>'
            f'<ellipse cx="{cx}" cy="{cy}" rx="{rx * .62:.1f}" ry="{ry * .62:.1f}" fill="none" stroke="{hexa(color, 1.7)}" stroke-width=".9"/>')


def dome():
    o = ['<ellipse cx="33" cy="25" rx="16" ry="12" fill="#6f7277"/>']
    for r, dx, dy, c in ((15, 0, 0, "#878a90"), (12, -1.2, -1.2, "#94979d"), (8, -2.6, -2.6, "#a4a7ad"), (3.4, -4, -4.4, "#c3c6cb")):
        o.append(f'<circle cx="{32 + dx}" cy="{19 + dy}" r="{r}" fill="{c}"/>')
    return "".join(o) + '<path d="M17.500 23Q32 34 46.500 23" fill="none" stroke="#5c5f64" stroke-width=".9"/>'


def pages(x, y):
    return (f'<path d="M{x} {y}L{x + 15} {y - 2.5}V{y + 17}L{x} {y + 20}Z" fill="#e4e6ea" stroke="#8d9097" stroke-width=".5"/>'
            f'<circle cx="{x + 7.5}" cy="{y + 8.500}" r="5" fill="#b9bdc5"/><circle cx="{x + 7.5}" cy="{y + 8.500}" r="1.300" fill="#e4e6ea"/>')


BOXES = {
    "selector-40": selector(17, 17), "selector-60": selector(26, 17, SILVER), "selector-80": selector(35, 17),
    "selector-40h": selector(19, 18, n=2.8).handle(), "selector-60h": selector(27, 18, n=2.8).handle(),
    "selector-80h": selector(36, 18, n=2.8).handle(),
    "selector-80s": Box(32, 19, oval(1, 2, 32), BLACK, .24).feet().body().end(.6, (128, 131, 137)).slider(.3, .42),
    "selector-50": selector(24, 23, GREY, .9, 2.5).band(.04, .15, "#d5d7dc"),
    "selector-100": selector(43, 19, FX, .9, 2.5).band(.04, .15, "#d5d7dc"),
    "selector-50fx": fx(24, 22), "selector-100fx": fx(42, 18),
    "selector-120hd": Box(44, 16, rect(1.15), BLACK, .22).body().end(.55).band(.07, .15, "#eceef1").band(.52, .64, "#d5d7dc", .47, .53),
    "locker": Box(18, 24, oval(1.05, 2.4), SILVER).body().end(.6).slider(.24),
    "browser-100st": chest(BLACK, "#55585e", '<path d="M15 19.500L34 23.200Q43 23.500 49.200 18.800" fill="none" stroke="#a4a7ad" stroke-width="1.100"/>'),
    "studio-100": chest((112, 94, 84), "#5b2630", '<circle cx="42" cy="20" r="2.300" fill="#241d1a"/><circle cx="42" cy="20" r=".9" fill="#c9ccd2"/>'),
    "discus-20": dome(),
    "discus-40": '<path d="M19 17C6 20 8 35 18 35S30 30 26 27" fill="none" stroke="#9aa0a8" stroke-width="1.200"/>'
                 + discus(36, 23, 17, 6, 6, BLACK) + discus(36, 13, 17, 6, 6, BLACK),
    "album-80": '<path d="M8 7L26 4V33L8 36Z" fill="#26282b"/>' + pages(26, 9) + pages(42, 9) + '<path d="M57 6.500L61 7V31L57 30Z" fill="#26282b"/>',
    "album-100": '<path d="M20 3L36 2V23L20 24Z" fill="#303236"/><path d="M6 28L30 22L60 25L38 37Z" fill="#26282b"/>'
                 '<path d="M10 28L30 23.300L33 28.600L15 33Z" fill="#e4e6ea"/><path d="M33 24L55 25.800L38 34.500L35 28.800Z" fill="#d3d6dc"/>'
                 '<ellipse cx="22" cy="28" rx="5.500" ry="2.400" fill="#a4a7ad"/><ellipse cx="43" cy="28.600" rx="5.500" ry="2.400" fill="#a4a7ad"/>',
    "box": Box(30, 20, rect(1), GREY).body().end(.6).band(.3, .75, "#e4e6ea", .25, .75).svg(),
}


def tidy(svg):  # 12.500 is 12.5
    return re.sub(r"(\.\d*?)0+(?=[^\d])", lambda m: m.group(1) if len(m.group(1)) > 1 else "", svg)


def main():
    with open(FILE) as f:
        lines = [line for line in f.read().split("\n") if 'id="shape-' not in line]
    end = lines.index("</svg>")
    lines[end:end] = [f'  <symbol id="shape-{k}" viewBox="0 0 64 40">{tidy(v if isinstance(v, str) else v.svg())}</symbol>' for k, v in BOXES.items()]
    with open(FILE, "w") as f:
        f.write("\n".join(lines))


main()
