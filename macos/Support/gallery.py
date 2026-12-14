"""Build .app-gallery/index.html: each scene of the app beside its board or its
component preview from the design system "sulky - Mac".

Usage: python3 -I macos/Support/gallery.py <out dir> [ids…]
<out dir>/<lang>/<theme>/<id>.png and <out dir>/<lang>/scenes.json come from the
gallery test (make app-gallery). This script renders the matching boards and
previews with headless Chrome from the local copies in .artifact/ (outside git):
boards with .artifact/render_boards.py in light and dark, previews wrapped with the boards' CSS
(tokens and component styles in one file).
"""
import html
import json
import os
import re
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.dirname(os.path.dirname(HERE))
ART = os.path.join(REPO, ".artifact")
BOARDS = os.path.join(ART, "sulky-macos-boards", "project")
COMPONENTS = os.path.join(ART, "sulky-macos", "project", "components")
CHROME = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
THEMES = ["light", "dark", "light-hc", "dark-hc"]


def chrome(url, png, w, h):
    if not os.path.exists(CHROME):
        raise SystemExit("Google Chrome not found at " + CHROME + " – it renders the boards and previews")
    subprocess.run([CHROME, "--headless=new", "--disable-gpu", "--hide-scrollbars", f"--window-size={w},{h}",
                    f"--screenshot={png}", url], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=90)


def preview(name, out):
    src = os.path.join(COMPONENTS, name, "preview.html")
    if not os.path.exists(src):
        return None
    text = open(src).read()
    m = re.search(r"width=(\d+)", text)
    w = int(m.group(1)) if m else 800
    m = re.search(r"height=(\d+)", text)
    h = int(m.group(1)) if m else 600
    css = "file://" + os.path.join(BOARDS, "boards.css")
    page = text.replace("<head>", f'<head><link rel="stylesheet" href="{css}">', 1)
    tmp = os.path.join(out, "previews", name + ".html")
    os.makedirs(os.path.dirname(tmp), exist_ok=True)
    with open(tmp, "w") as f:
        f.write(page)
    png = os.path.join(out, "previews", name + ".png")
    chrome("file://" + tmp, png, w, h)
    return "previews/" + name + ".png"


def board(bid, out):
    """The board in both appearances (its Theme prop pinned), as [(caption, path)]."""
    refs = []
    for theme in ("light", "dark"):
        d = os.path.join(out, "boards", theme)
        os.makedirs(d, exist_ok=True)
        subprocess.run([sys.executable, "-I", os.path.join(ART, "render_boards.py"), d, bid], stdout=subprocess.DEVNULL, timeout=120,
                       env={**os.environ, "THEME": theme})
        if os.path.exists(os.path.join(d, bid + ".png")):
            refs.append(("board · " + theme, f"boards/{theme}/{bid}.png"))
    return refs


def main():
    out = os.path.abspath(sys.argv[1])
    only = set(sys.argv[2:])
    langs = sorted(d for d in os.listdir(out) if os.path.isfile(os.path.join(out, d, "scenes.json")))
    if not langs:
        raise SystemExit("no scenes – run the gallery test first (make app-gallery)")
    scenes = json.load(open(os.path.join(out, langs[0], "scenes.json")))
    rows = []
    for s in scenes:
        if only and s["id"] not in only:
            continue
        if s["source"] == "board":
            refs = board(s["id"], out)
        else:
            png = preview(s["id"], out)
            refs = [("preview", png)] if png else []
        shots = "".join(
            f'<figure><figcaption>{l} · {t}</figcaption><img loading="lazy" src="{l}/{t}/{s["id"]}.png"></figure>'
            for l in langs for t in THEMES if os.path.exists(os.path.join(out, l, t, s["id"] + ".png")))
        refimg = "".join(f'<figure><figcaption>{c}</figcaption><img loading="lazy" src="{r}"></figure>' for c, r in refs) or "<p>no reference</p>"
        rows.append(f'<section id="{s["id"]}"><h2>{html.escape(s["id"])} <small>{html.escape(s["title"])}</small></h2>'
                    f'<div class="pair"><div class="ref">{refimg}</div><div class="app">{shots}</div></div></section>')
    nav = " · ".join(f'<a href="#{s["id"]}">{s["id"]}</a>' for s in scenes if not only or s["id"] in only)
    page = f"""<!doctype html><meta charset="utf-8"><title>sulky app gallery</title>
<style>
body{{font:13px -apple-system,system-ui,sans-serif;margin:24px;background:#f4f4f2;color:#1a1a19}}
h2{{font-size:15px;margin:32px 0 8px}} h2 small{{font-weight:400;color:#62615c}}
nav{{line-height:1.8}} a{{color:#1a1a19}}
.pair{{display:grid;grid-template-columns:minmax(0,1fr) minmax(0,1fr);gap:16px;align-items:start}}
figure{{margin:0 0 12px}} figcaption{{font-size:11px;color:#62615c;margin-bottom:4px}}
img{{max-width:100%;border:.5px solid #d4d3ce;border-radius:6px;background:#fff}}
.app img{{zoom:.5}}
</style>
<h1>sulky app gallery</h1><p>Left: the board or the component's preview (design system “sulky - Mac”). Right: the app, per language and theme (rendered at 2×, shown at 1×).</p>
<nav>{nav}</nav>{"".join(rows)}"""
    with open(os.path.join(out, "index.html"), "w") as f:
        f.write(page)
    print("open " + os.path.join(out, "index.html"))


if __name__ == "__main__":
    main()
