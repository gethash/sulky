"""The string catalog against what the compiler extracts.

xcodebuild on the command line does not sync Localizable.xcstrings: new
strings only show up when Xcode builds. This script reads the .stringsdata
files of the last Debug build and
  missing            prints the keys the catalog lacks (JSON: key → comment, file)
  add <file.json>    adds keys: {"key": {"comment": "…", "de": "…"}} or, for a
                     plural, {"key": {"comment": "…", "en": {"one": "…", "other": "…"},
                     "de": {"one": "…", "other": "…"}}}
  check              fails when a used key is missing or has no German
  stale              lists catalog keys no source uses any more

Usage: python3 -I macos/Support/l10n.py <command> [file]
"""
import glob
import json
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
MACOS = os.path.dirname(HERE)
CATALOG = os.path.join(MACOS, "Sulky", "Localizable.xcstrings")
BUILD = os.path.join(MACOS, "build", "DerivedData.noindex", "Build", "Intermediates.noindex", "Sulky.build", "Debug",
                     "Sulky.build", "Objects-normal", "arm64")


def load():
    with open(CATALOG) as f:
        return json.load(f)


def save(cat):
    with open(CATALOG, "w") as f:
        # Xcode's own layout: two spaces, sorted keys, no final newline.
        json.dump(cat, f, ensure_ascii=False, indent=2, separators=(",", ": "), sort_keys=True)


def used():
    files = glob.glob(os.path.join(BUILD, "*.stringsdata"))
    if not files:
        raise SystemExit("no .stringsdata – build the app first (make app-test or xcodebuild build-for-testing)")
    keys = {}
    for path in files:
        with open(path) as f:
            d = json.load(f)
        for entries in d.get("tables", {}).values():
            for e in entries:
                keys.setdefault(e["key"], (e.get("comment", ""), os.path.basename(d["source"])))
    return keys


def unit(value):
    return {"stringUnit": {"state": "translated", "value": value}}


def localization(value):
    if isinstance(value, dict):
        return {"variations": {"plural": {form: unit(v) for form, v in value.items()}}}
    return unit(value)


def has_german(entry):
    de = entry.get("localizations", {}).get("de")
    if not de:
        return False
    if "stringUnit" in de:
        return de["stringUnit"].get("state") == "translated"
    forms = de.get("variations", {}).get("plural", {})
    return bool(forms) and all(v.get("stringUnit", {}).get("state") == "translated" for v in forms.values())


def main():
    cmd = sys.argv[1] if len(sys.argv) > 1 else "check"
    cat = load()
    strings = cat["strings"]
    if cmd == "missing":
        out = {k: {"comment": c, "file": src} for k, (c, src) in sorted(used().items()) if k not in strings}
        print(json.dumps(out, ensure_ascii=False, indent=1))
    elif cmd == "add":
        with open(sys.argv[2]) as f:
            new = json.load(f)
        for key, spec in new.items():
            entry = {"comment": spec.get("comment", ""), "extractionState": "manual", "localizations": {}}
            if "en" in spec:
                entry["localizations"]["en"] = localization(spec["en"])
            entry["localizations"]["de"] = localization(spec["de"])
            strings[key] = entry
        save(cat)
        print(f"added {len(new)}")
    elif cmd == "check":
        bad = []
        for key, (comment, src) in sorted(used().items()):
            entry = strings.get(key)
            if entry is None:
                bad.append(f"missing: {key!r} ({src})")
            elif entry.get("shouldTranslate") is not False and not has_german(entry):
                bad.append(f"no German: {key!r} ({src})")
        if bad:
            print("\n".join(bad))
            sys.exit(1)
        print("every string has German")
    elif cmd == "stale":
        live = used()
        for key in sorted(strings):
            if key not in live:
                print(repr(key))
    else:
        raise SystemExit(__doc__)


if __name__ == "__main__":
    main()
