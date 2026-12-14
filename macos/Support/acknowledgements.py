"""Writes macos/Sulky/Resources/Acknowledgements.json: what the app ships that
others wrote, with each license's text, for sulky › About sulky ›
Acknowledgements in the About window. Never typed by hand.

  - the Swift packages the app links (every pin in Package.resolved, so
    the packages SulkyKit depends on count too; texts from the checkouts
    that `make app` fetches into APP_PACKAGES);
  - the Go modules compiled into the helper (`go list -deps ./cmd/sulky`
    for darwin/arm64; texts from the module cache).

Usage: python3 -I macos/Support/acknowledgements.py [write|check]
  write (default)  regenerate the file
  check            fail when the file is stale (release.sh runs it)
APP_PACKAGES       Swift package checkouts, default ~/Library/Caches/sulky/SourcePackages
"""
import glob
import hashlib
import json
import os
import re
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
MACOS = os.path.dirname(HERE)
REPO = os.path.dirname(MACOS)
OUT = os.path.join(MACOS, "Sulky", "Resources", "Acknowledgements.json")
PBXPROJ = os.path.join(MACOS, "Sulky.xcodeproj", "project.pbxproj")
RESOLVED = os.path.join(MACOS, "Sulky.xcodeproj", "project.xcworkspace", "xcshareddata", "swiftpm", "Package.resolved")
PACKAGES = os.environ.get("APP_PACKAGES") or os.path.expanduser("~/Library/Caches/sulky/SourcePackages")

def die(msg):
    sys.exit("acknowledgements: " + msg)


def license_file(d):
    for pat in ("LICENSE*", "LICENCE*", "COPYING*", "License*", "license*"):
        for f in sorted(glob.glob(os.path.join(d, pat))):
            if os.path.isfile(f):
                return f
    return None


def classify(text):
    t = " ".join(text.split())
    if "Apache License" in t and "Version 2.0" in t:
        return "Apache-2.0"
    if "Mozilla Public License" in t and "2.0" in t:
        return "MPL-2.0"
    if "Permission is hereby granted, free of charge" in t:
        return "MIT"
    if "Permission to use, copy, modify, and/or distribute" in t or "Permission to use, copy, modify, and distribute" in t:
        return "ISC"
    if "Redistribution and use in source and binary forms" in t:
        return "BSD-3-Clause" if ("Neither the name" in t or "names of its contributors" in t) else "BSD-2-Clause"
    return "other"


def swift_packages():
    refs = re.findall(r'repositoryURL = "([^"]+)"', open(PBXPROJ).read())
    pins = json.load(open(RESOLVED))["pins"]
    resolved = {p["location"].rstrip("/").removesuffix(".git").lower() for p in pins}
    for url in refs:
        if url.rstrip("/").removesuffix(".git").lower() not in resolved:
            die(f"{url} is not in Package.resolved")
    out = []
    for pin in pins:
        url = pin["location"]
        name = url.rstrip("/").split("/")[-1].removesuffix(".git")
        d = os.path.join(PACKAGES, "checkouts", name)
        f = license_file(d) or die(f"no license in {d} (run make app once, or set APP_PACKAGES)")
        out.append(dict(name=name, version=pin["state"].get("version") or pin["state"]["revision"][:7], url=url, text=open(f, errors="replace").read()))
    return sorted(out, key=lambda p: p["name"].lower())


def go_modules():
    env = dict(os.environ, GOOS="darwin", GOARCH="arm64", CGO_ENABLED="0")
    fmt = "{{with .Module}}{{if not .Main}}{{.Path}}\t{{.Version}}\t{{.Dir}}{{end}}{{end}}"
    lines = subprocess.run(["go", "list", "-deps", "-f", fmt, "./cmd/sulky"], cwd=REPO, env=env, capture_output=True, text=True, check=True, timeout=300).stdout
    mods = {}
    for line in lines.splitlines():
        if line.strip():
            path, version, d = line.split("\t")
            mods[path] = (version, d)
    out = []
    for path, (version, d) in sorted(mods.items()):
        f = license_file(d) or die(f"no license in {d} ({path})")
        out.append(dict(name=path, version=version.removeprefix("v"), url="https://" + path if "." in path.split("/")[0] else "", text=open(f, errors="replace").read()))
    return out


def build():
    texts, projects = {}, []

    def add(group, p):
        text = p.pop("text", "")
        entry = dict(group=group, **p)
        if text:
            h = hashlib.sha256(text.encode()).hexdigest()[:12]
            texts[h] = text
            entry["text"] = h
            entry.setdefault("license", classify(text))
        projects.append(entry)

    for p in swift_packages():
        add("swift", p)
    for p in go_modules():
        add("go", p)
    return {"projects": projects, "texts": dict(sorted(texts.items()))}


def dump(data):
    return json.dumps(data, ensure_ascii=False, indent=1, sort_keys=True) + "\n"


def main():
    cmd = sys.argv[1] if len(sys.argv) > 1 else "write"
    data = dump(build())
    if cmd == "write":
        with open(OUT, "w") as f:
            f.write(data)
        n = data.count('"group"')
        print(f"{os.path.relpath(OUT, REPO)}: {n} projects")
    elif cmd == "check":
        cur = open(OUT).read() if os.path.exists(OUT) else ""
        if cur != data:
            die("Acknowledgements.json is stale: run make acknowledgements and commit it")
    else:
        die(f"unknown command {cmd}")


if __name__ == "__main__":
    main()
