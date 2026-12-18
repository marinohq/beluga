#!/usr/bin/env python3
"""Sum up JUnit XML files for a job's summary page: totals, every failure, the slowest tests.

Usage: junit-summary.py TITLE FILE... >> "$GITHUB_STEP_SUMMARY". Missing or broken files are reported, never fatal:
the test step decides whether the job fails, this only reports.
"""

import sys
import xml.etree.ElementTree as ET

MAX_MESSAGE = 300  # characters of a failure message shown per test; the full text is in the uploaded XML


def cases(path):
    root = ET.parse(path).getroot()
    for case in root.iter("testcase"):
        bad = case.find("failure")
        if bad is None:
            bad = case.find("error")
        state = "skipped" if case.find("skipped") is not None else "failed" if bad is not None else "passed"
        message = ""
        if bad is not None:
            message = (bad.get("message") or bad.text or "").strip().splitlines()
            message = message[0][:MAX_MESSAGE] if message else ""
        name = f"{case.get('classname', '')} › {case.get('name', '')}".strip(" ›")
        yield name, state, float(case.get("time") or 0), message


def cell(s):
    return s.replace("|", "\\|").replace("\n", " ")


def main(title, paths):
    rows, problems = [], []
    for p in paths:
        try:
            rows.extend(cases(p))
        except (OSError, ET.ParseError) as e:
            problems.append(f"{p}: {e}")
    count = {s: sum(1 for r in rows if r[1] == s) for s in ("passed", "failed", "skipped")}
    mark = "❌" if count["failed"] else "✅"
    print(f"### {mark} {title}: {count['passed']} passed, {count['failed']} failed, {count['skipped']} skipped\n")
    failed = [r for r in rows if r[1] == "failed"]
    if failed:
        print("| Failed | Time | Message |\n|---|---|---|")
        for name, _, t, msg in failed:
            print(f"| {cell(name)} | {t:.1f} s | {cell(msg)} |")
        print()
    slow = sorted((r for r in rows if r[1] != "skipped"), key=lambda r: -r[2])[:10]
    if slow:
        print("<details><summary>Slowest tests</summary>\n\n| Test | Time |\n|---|---|")
        for name, _, t, _ in slow:
            print(f"| {cell(name)} | {t:.1f} s |")
        print("\n</details>\n")
    for p in problems:
        print(f"- no results read from {cell(p)}")
    if not paths:
        print("- no result files (the tests did not get to run)")


if __name__ == "__main__":
    sys.stdout.reconfigure(encoding="utf-8")  # the summary page is UTF-8; Windows Python defaults to cp1252
    main(sys.argv[1], sys.argv[2:])
