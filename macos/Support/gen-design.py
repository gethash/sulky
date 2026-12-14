"""Generate the app's design constants from the design system "sulky - Mac".

Reads macos/Design/tokens.json (a copy of the design system's tokens; the
build must not depend on .artifact/) and macos/Design/sulky-app-icon.svg
(the foundation's mark on its dot display), and writes

  macos/Sulky/Assets.xcassets/Colors/<token>.colorset   one per color token with a
                                                          value: Light, Dark and both
                                                          with Increase Contrast
  macos/Sulky/Assets.xcassets/Colors/AccentColor.colorset   the `accent` alias
  macos/Sulky/Design/Tokens.swift                        colors, aliases, type, space,
                                                          radii, layout, the mark's dots

Usage: python3 -I macos/Support/gen-design.py [--check]
--check writes nothing and exits 1 when a generated file is missing, differs or
is left over (make app-design-check, part of make check).
"""
import json
import os
import re
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
MACOS = os.path.dirname(HERE)
TOKENS = os.path.join(MACOS, "Design", "tokens.json")
ICON = os.path.join(MACOS, "Design", "sulky-app-icon.svg")
WORDMARK = os.path.join(MACOS, "Sulky", "Assets.xcassets", "Wordmark.imageset", "wordmark-light.svg")
COLORS = os.path.join(MACOS, "Sulky", "Assets.xcassets", "Colors")
SWIFT = os.path.join(MACOS, "Sulky", "Design", "Tokens.swift")

THEMES = [  # token theme id -> asset catalog appearances
    ("light", []),
    ("dark", [{"appearance": "luminosity", "value": "dark"}]),
    ("light-hc", [{"appearance": "contrast", "value": "high"}]),
    ("dark-hc", [{"appearance": "luminosity", "value": "dark"}, {"appearance": "contrast", "value": "high"}]),
]
WEIGHTS = {400: ".regular", 500: ".medium", 600: ".semibold", 700: ".bold"}


def camel(name):
    parts = re.split(r"[-_]", name)
    out = parts[0] + "".join(p[:1].upper() + p[1:] for p in parts[1:])
    return out


def points(v):
    v = str(v).strip()
    if v.endswith("px"):
        v = v[:-2]
    f = float(v)
    return str(int(f)) if f == int(f) else str(f)


def colorset(values):
    colors = []
    for theme, appearances in THEMES:
        hexv = values[theme].lstrip("#")
        if len(hexv) not in (6, 8):
            raise SystemExit(f"bad color {values[theme]!r}")
        r, g, b = (hexv[i:i + 2].upper() for i in (0, 2, 4))
        a = int(hexv[6:8], 16) / 255 if len(hexv) == 8 else 1.0
        c = {"idiom": "universal", "color": {"color-space": "srgb", "components": {
            "red": "0x" + r, "green": "0x" + g, "blue": "0x" + b, "alpha": f"{a:.3f}"}}}
        if appearances:
            c["appearances"] = appearances
        colors.append(c)
    return json.dumps({"colors": colors, "info": {"author": "xcode", "version": 1}}, indent=2) + "\n"


def dot_mark(svg):
    """The lit dots of the mark's two cells as (column, row) per cell.

    Every dot of the display is a round rect (rx = half its width). The
    columns split into two cells of five at the wider gap; the rows are
    eight. Lit dots are the ones not drawn in the unlit colour.
    """
    dots = [(float(x), float(y), float(w), fill) for x, y, w, h, rx, fill in re.findall(
        r'<rect x="([\d.]+)" y="([\d.]+)" width="([\d.]+)" height="([\d.]+)" rx="([\d.]+)" fill="(#[0-9a-fA-F]+)"', svg)
        if abs(float(rx) * 2 - float(w)) < 0.01]
    xs = sorted({d[0] for d in dots})
    ys = sorted({d[1] for d in dots})
    if len(xs) != 10 or len(ys) != 8 or len(dots) != 80:
        raise SystemExit(f"{ICON}: expected two cells of 5 x 8 dots, found {len(xs)} columns, {len(ys)} rows, {len(dots)} dots")
    unlit = max({d[3] for d in dots}, key=lambda c: sum(1 for d in dots if d[3] == c))
    cells = ([], [])
    for x, y, _, fill in dots:
        if fill == unlit:
            continue
        col = xs.index(x)
        cells[col // 5].append((col % 5, ys.index(y)))
    s, cursor = (sorted(c, key=lambda d: (d[1], d[0])) for c in cells)
    if cursor != [(c, 7) for c in range(5)]:
        raise SystemExit(f"{ICON}: the second cell should light exactly its bottom row, found {cursor}")
    return s, cursor


def wordmark_dots(svg):
    """The lit dots of the wordmark's letters (s, u, l, k, y) as (column, row) per cell.

    The wordmark is six cells of 5 x 8 round dots; the sixth is the cursor,
    which lights its bottom row in a colour of its own. Lit dots are the ones
    in neither the unlit colour nor the cursor's.
    """
    dots = [(float(x), float(y), fill) for x, y, w, h, rx, fill in re.findall(
        r'<rect x="([\d.]+)" y="([\d.]+)" width="([\d.]+)" height="([\d.]+)" rx="([\d.]+)" fill="(#[0-9a-fA-F]+)"', svg)]
    xs = sorted({d[0] for d in dots})
    ys = sorted({d[1] for d in dots})
    if len(xs) != 30 or len(ys) != 8 or len(dots) != 240:
        raise SystemExit(f"{WORDMARK}: expected six cells of 5 x 8 dots, found {len(xs)} columns, {len(ys)} rows, {len(dots)} dots")
    unlit = max({d[2] for d in dots}, key=lambda c: sum(1 for d in dots if d[2] == c))
    cursor = {d[2] for d in dots if xs.index(d[0]) >= 25 and d[2] != unlit}
    if len(cursor) != 1:
        raise SystemExit(f"{WORDMARK}: the cursor's cell should light in one colour, found {sorted(cursor)}")
    cells = [[] for _ in range(6)]
    for x, y, fill in dots:
        if fill in (unlit, *cursor):
            if fill in cursor and (xs.index(x) < 25 or ys.index(y) != 7):
                raise SystemExit(f"{WORDMARK}: a cursor-coloured dot off the cursor row at {x}, {y}")
            continue
        col = xs.index(x)
        cells[col // 5].append((col % 5, ys.index(y)))
    if cells[5]:
        raise SystemExit(f"{WORDMARK}: the cursor's cell lights letter dots {cells[5]}")
    return [sorted(c, key=lambda d: (d[1], d[0])) for c in cells[:5]]


def generate():
    t = json.load(open(TOKENS))
    files = {}

    concrete, aliases = [], []
    for c in t["color"]["tokens"]:
        v = c["value"]
        if isinstance(v, dict):
            concrete.append(c)
            files[os.path.join(COLORS, c["name"] + ".colorset", "Contents.json")] = colorset(v)
        else:
            aliases.append((c["name"], v.strip("{}"), c.get("usage", "")))
    by_name = {c["name"]: c["value"] for c in concrete}
    accent = next(target for name, target, _ in aliases if name == "accent")
    files[os.path.join(COLORS, "AccentColor.colorset", "Contents.json")] = colorset(by_name[accent])

    out = ["// Generated by macos/Support/gen-design.py from macos/Design/tokens.json",
           f"// ({t['name']}, version {t['version']}). Do not edit: change the design",
           "// system, copy its tokens.json and run `make app-design`.",
           "",
           "import SwiftUI",
           "",
           "/// The color tokens. Values live in Assets.xcassets/Colors with Light, Dark",
           "/// and Increase Contrast appearances; the checked contrast pairs are in the",
           "/// design system's Accessibility page. Aliases name a role: use them where one",
           "/// fits (a state's dot, the context bands).",
           "enum Palette {"]
    for c in concrete:
        usage = c.get("usage", "").split(". ")[0].rstrip(".")
        if usage:
            out.append(f"    /// {usage}.")
        out.append(f'    static let {camel(c["name"])} = Color("{c["name"]}")')
    out.append("")
    for name, target, usage in aliases:
        out.append(f"    static let {camel(name)} = {camel(target)}")
    out.append("}")
    out.append("")

    out += ["/// The type scale: SF Pro for everything but code, SF Mono 12 for code.",
            "struct TypeStyle: Sendable {",
            "    let size: CGFloat",
            "    let weight: Font.Weight",
            "    let lineHeight: CGFloat",
            "    let mono: Bool",
            ""]
    for g in t["type"]["groups"]:
        mono = g["family"] == "mono"
        for s in g["styles"]:
            out.append(f'    static let {camel(s["name"])} = TypeStyle(size: {points(s["fontSize"])}, weight: {WEIGHTS[s["fontWeight"]]}, '
                       f'lineHeight: {points(s["lineHeight"])}, mono: {"true" if mono else "false"})')
    out += ["}", ""]

    out += ["/// Spacing on a 4-point grid.", "enum Space {"]
    for s in t["spacing"]["tokens"]:
        out.append(f'    static let {s["name"].replace("space-", "s")}: CGFloat = {points(s["value"])}')
    out += ["}", ""]

    out += ["/// Corner radii: only things you act on are rounded; panes stay square.", "enum Radius {"]
    for r in t["radius"]["tokens"]:
        out.append(f'    static let {camel(r["name"].replace("radius-", ""))}: CGFloat = {points(r["value"])}')
    out += ["}", ""]

    out += ["/// Window structure, row heights per density and the sizes of the drawn marks.", "enum Layout {"]
    for l in t["layout"]["tokens"]:
        out.append(f'    static let {camel(l["name"])}: CGFloat = {points(l["value"])}')
    out += ["}", ""]

    s_dots, cursor_dots = dot_mark(open(ICON).read())
    cells = lambda ds: ", ".join(f"({c}, {r})" for c, r in ds)
    out += ["/// The foundation's mark `s_` on its dot display (sulky-app-icon.svg):",
            "/// two cells of 5 × 8 round dots. Lit dots as (column, row) inside",
            "/// their cell, row 0 on top. The geometry (pitch, dot size, origin)",
            "/// belongs to each drawing: the menu bar tile, the activity display.",
            "enum DotMark {",
            "    static let columns = 5",
            "    static let rows = 8",
            "    /// The s, lit in the first cell.",
            f"    static let s: [(column: Int, row: Int)] = [{cells(s_dots)}]",
            "    /// The cursor, lit in the second cell: its bottom row.",
            f"    static let cursor: [(column: Int, row: Int)] = [{cells(cursor_dots)}]",
            "    /// The wordmark's letters s, u, l, k, y (Wordmark.imageset), one cell",
            "    /// each; the sixth cell is `cursor`.",
            "    static let wordmark: [[(column: Int, row: Int)]] = [",
            *[f"        [{cells(c)}]," for c in wordmark_dots(open(WORDMARK).read())],
            "    ]",
            "}"]
    files[SWIFT] = "\n".join(out) + "\n"
    return files


def main():
    check = "--check" in sys.argv[1:]
    files = generate()
    wanted_sets = {os.path.basename(os.path.dirname(p)) for p in files if p.startswith(COLORS)}
    present_sets = {d for d in os.listdir(COLORS) if d.endswith(".colorset")} if os.path.isdir(COLORS) else set()
    stale = sorted(present_sets - wanted_sets)
    bad = []
    for path, text in sorted(files.items()):
        old = open(path).read() if os.path.exists(path) else None
        if old == text:
            continue
        bad.append(os.path.relpath(path, MACOS))
        if not check:
            os.makedirs(os.path.dirname(path), exist_ok=True)
            with open(path, "w") as f:
                f.write(text)
    for s in stale:
        bad.append(os.path.relpath(os.path.join(COLORS, s), MACOS) + " (not a token)")
        if not check:
            d = os.path.join(COLORS, s)
            for name in os.listdir(d):
                os.remove(os.path.join(d, name))
            os.rmdir(d)
    if check and bad:
        print("generated design files are out of date – run `make app-design`:")
        for b in bad:
            print("  " + b)
        sys.exit(1)
    if not check:
        for b in bad:
            print("wrote " + b)


if __name__ == "__main__":
    main()
