"""Render the app icon's PNGs from the foundation's mark.

Reads macos/Design/sulky-app-icon.svg (`s_` on a dot display, the tile its
own bezel) and writes macos/Sulky/Assets.xcassets/AppIcon.appiconset/
icon_<n>.png for n in 16 … 1024. The tile sits on the macOS icon grid: 824
of 1024, centred on a transparent canvas. Below 32 px the dots merge, so
the 32 px file drops the unlit dots and the glow, and the 16 px file also
draws the lit dots as square pixels (sulky - Mac, App icon › Small sizes).

Headless Chrome renders a 1024 px master per form; sips scales it down.

Usage: python3 -I macos/Support/app-icon.py
"""
import os
import re
import subprocess
import tempfile

HERE = os.path.dirname(os.path.abspath(__file__))
MACOS = os.path.dirname(HERE)
ICON = os.path.join(MACOS, "Design", "sulky-app-icon.svg")
OUT = os.path.join(MACOS, "Sulky", "Assets.xcassets", "AppIcon.appiconset")
CHROME = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
UNLIT = "#222327"
GRID, CANVAS = 824, 1024
SIZES = [1024, 512, 256, 128, 64, 32, 16]


def small(svg, square):
    """The mark without unlit dots and glow; square dots at 16 px."""
    svg = re.sub(r'<rect [^>]*fill="' + UNLIT + r'"[^>]*>(</rect>)?', "", svg)
    svg = re.sub(r'\sfilter="url\(#[^)]*\)"', "", svg)
    if square:
        # Lit dots only: every rect but the tile (rx 21) loses its corners.
        svg = re.sub(r'(<rect (?![^>]*rx="21")[^>]*?)rx="[\d.]+"', r'\1rx="0"', svg)
    return svg


def render(svg, png):
    inset = (CANVAS - GRID) // 2
    html = ("<!doctype html><html><head><style>html,body{margin:0;background:transparent}"
            f"svg{{position:absolute;left:{inset}px;top:{inset}px;width:{GRID}px;height:{GRID}px}}</style>"
            f"</head><body>{svg}</body></html>")
    with tempfile.TemporaryDirectory() as d:
        page = os.path.join(d, "icon.html")
        with open(page, "w") as f:
            f.write(html)
        subprocess.run([CHROME, "--headless=new", "--disable-gpu", "--hide-scrollbars", "--force-device-scale-factor=1",
                        "--default-background-color=00000000", f"--window-size={CANVAS},{CANVAS}",
                        f"--screenshot={png}", "file://" + page],
                       stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=90, check=True)
    if not os.path.exists(png):
        raise SystemExit("app-icon: Chrome wrote no screenshot")


def main():
    if not os.path.exists(CHROME):
        raise SystemExit("app-icon: Google Chrome not found at " + CHROME)
    svg = open(ICON).read()
    with tempfile.TemporaryDirectory() as d:
        masters = {"full": os.path.join(d, "full.png"), "round": os.path.join(d, "round.png"), "square": os.path.join(d, "square.png")}
        render(svg, masters["full"])
        render(small(svg, square=False), masters["round"])
        render(small(svg, square=True), masters["square"])
        for n in SIZES:
            master = masters["square"] if n == 16 else masters["round"] if n == 32 else masters["full"]
            out = os.path.join(OUT, f"icon_{n}.png")
            subprocess.run(["sips", "-z", str(n), str(n), master, "--out", out],
                           stdout=subprocess.DEVNULL, check=True, timeout=60)
            print("wrote", os.path.relpath(out, MACOS))


if __name__ == "__main__":
    main()
