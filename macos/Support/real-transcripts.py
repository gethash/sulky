#!/usr/bin/env python3
"""Saves workspaces' transcripts and outlines from the running daemon for
TranscriptLayoutTests.realTranscriptsSwitchBack (docs/testing.md).

    python3 -I macos/Support/real-transcripts.py <dir> <project/workspace>...

Writes <dir>/<workspace>.transcript.json (session.transcript, limit 500, as
the app's feed asks), <dir>/<workspace>.outline.json and
<dir>/<workspace>.subagents.json (session.subagents). It only reads. The
files hold the person's transcripts: keep them out of the repository.
"""
import json
import os
import socket
import sys


def call(sock_path, method, params):
    s = socket.socket(socket.AF_UNIX)
    s.connect(sock_path)
    s.sendall((json.dumps({"jsonrpc": "2.0", "id": 1, "method": method, "params": params}) + "\n").encode())
    buf = b""
    while not buf.endswith(b"\n"):
        chunk = s.recv(1 << 20)
        if not chunk:
            break
        buf += chunk
    s.close()
    reply = json.loads(buf)
    if "error" in reply:
        raise SystemExit(f"{method}: {reply['error']}")
    return reply["result"]


def main():
    if len(sys.argv) < 3:
        raise SystemExit(__doc__)
    out, refs = sys.argv[1], sys.argv[2:]
    home = os.environ.get("SULKY_HOME", os.path.expanduser("~/.sulky"))
    sock_path = os.path.join(home, "run", "sulky.sock")
    os.makedirs(out, exist_ok=True)
    for ref in refs:
        name = ref.split("/", 1)[-1]
        t = call(sock_path, "session.transcript", {"workspace": ref, "limit": 500})
        o = call(sock_path, "session.outline", {"workspace": ref})
        a = call(sock_path, "session.subagents", {"workspace": ref})
        with open(os.path.join(out, f"{name}.transcript.json"), "w") as f:
            json.dump(t, f)
        with open(os.path.join(out, f"{name}.outline.json"), "w") as f:
            json.dump(o, f)
        with open(os.path.join(out, f"{name}.subagents.json"), "w") as f:
            json.dump(a, f)
        print(f"{name}: {len(t['entries'])} entries, {len(o.get('turns') or [])} turns, {len(a.get('subagents') or [])} subagents")


if __name__ == "__main__":
    main()
