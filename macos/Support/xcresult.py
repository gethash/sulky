"""A test result bundle in a few lines: failures, the slowest tests, counts.

Called by xcb.sh after a test run:

  python3 -I macos/Support/xcresult.py <bundle.xcresult>

XCB_SLOW (seconds, default 60) is the duration from which a test is listed
as slow.
"""

import json
import os
import subprocess
import sys


def get(kind, bundle):
    run = subprocess.run(
        ["xcrun", "xcresulttool", "get", "test-results", kind, "--path", bundle, "--compact"],
        capture_output=True, text=True,
    )
    if run.returncode != 0:
        return {}
    try:
        return json.loads(run.stdout)
    except ValueError:
        return {}


def cases(node):
    if node.get("nodeType") == "Test Case":
        yield node.get("durationInSeconds", 0), node.get("nodeIdentifier") or node.get("name", "?")
    for child in node.get("children", []):
        yield from cases(child)


def main():
    bundle = sys.argv[1]
    summary = get("summary", bundle)
    if not summary:
        return
    for failure in summary.get("testFailures", []):
        name = failure.get("testIdentifierString") or failure.get("testName", "?")
        text = " ".join(failure.get("failureText", "").split())
        print(f"FAILED {name}: {text[:400]}")

    limit = float(os.environ.get("XCB_SLOW", "60"))
    slow = sorted((c for n in get("tests", bundle).get("testNodes", []) for c in cases(n)), reverse=True)
    for seconds, name in slow[:5]:
        if seconds >= limit:
            print(f"slow   {name}: {seconds:.0f}s")

    total = summary.get("totalTestCount", 0)
    print(f"tests  {summary.get('result', '?')}: {summary.get('passedTests', 0)} passed, "
          f"{summary.get('failedTests', 0)} failed, {summary.get('skippedTests', 0)} skipped"
          + (f", {summary['expectedFailures']} expected failures" if summary.get("expectedFailures") else "")
          + f" of {total}")
    if total == 0:
        print("tests  none ran: -only-testing selects whole suites (SulkyTests/<Suite>), not single functions")
    return 3 if summary.get("testFailures") else 0


if __name__ == "__main__":
    # 3: failures were listed, so xcb.sh need not show the log's tail.
    sys.exit(main())
