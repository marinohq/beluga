#!/usr/bin/env python3
"""Line coverage per report for a job's summary page. A report, never a gate.

Usage: coverage-summary.py TITLE FILE... >> "$GITHUB_STEP_SUMMARY"
  *.cov              Go coverprofile (statements)
  *coverage.xml      Cobertura (pytest-cov)
  coverage-summary.json   istanbul json-summary (vitest)
"""

import json
import sys
import xml.etree.ElementTree as ET


def go(path):
    hit = total = 0
    seen = {}
    with open(path) as f:
        next(f, None)  # mode: line
        for line in f:
            block, n, count = line.rsplit(" ", 2)
            # the same block appears once per test binary: covered if any run covered it
            seen[block] = (int(n), seen.get(block, (0, False))[1] or int(count) > 0)
    for n, covered in seen.values():
        total += n
        hit += n if covered else 0
    return hit, total


def cobertura(path):
    root = ET.parse(path).getroot()
    return int(root.get("lines-covered", 0)), int(root.get("lines-valid", 0))


def istanbul(path):
    with open(path) as f:
        t = json.load(f)["total"]["lines"]
    return int(t["covered"]), int(t["total"])


def main(title, paths):
    print(f"### Coverage: {title}\n\n| Report | Covered | Of | % |\n|---|---|---|---|")
    for p in paths:
        try:
            if p.endswith(".cov"):
                hit, total = go(p)
            elif p.endswith(".xml"):
                hit, total = cobertura(p)
            else:
                hit, total = istanbul(p)
        except (OSError, ValueError, KeyError, ET.ParseError) as e:
            print(f"| {p} | - | - | unreadable: {e} |")
            continue
        pct = 100 * hit / total if total else 0
        print(f"| {p.rsplit('/', 1)[-1]} | {hit} | {total} | {pct:.1f} |")
    print()


if __name__ == "__main__":
    main(sys.argv[1], sys.argv[2:])
