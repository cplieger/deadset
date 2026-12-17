#!/usr/bin/env python3
"""The second check of `measure diff`'s finding rows.

report-diff.py --check OUT --against trio|prev reads OUT/<against>.tsv and,
for each leg and target, the findings both sides' reports publish there. It
pairs no finding: it counts each side's findings by declaration (symbol ref)
and holds the TSV's finding rows to those counts.

1. A declaration both sides publish alike (the same multiset of language,
   code, path, line, column, confidence, severity, fixability, component root
   and size) has no new, lost-true, raised or unresolved row.
2. A declaration they publish otherwise has a row; one the head publishes
   more of has that many new, raised or cap rows, or an unresolved row; one
   the reference publishes more of has that many lost-true or cap rows, or
   an unresolved row.
3. A declaration each side publishes once, at a higher confidence on the
   head, has a raised or unresolved row.
4. A declaration the head alone publishes once at the defaults or cap1 leg
   while the reference's possible run publishes it has a raised or
   unresolved row, or at cap1 a cap row where the reference's defaults run
   publishes it.
5. Every finding row names a declaration one of the two sides publishes, and
   after a reference that published no report each head finding is new.

It prints each problem, then one line:
report-diff check: <against> sha256:<the TSV's digest> <n> declarations, <p> problems
"""

import collections
import hashlib
import json
import os
import sys

RANK = {"possible": 1, "probable": 2, "certain": 3}
LEGS = ("defaults", "possible", "cap1")
EVENTS = ("new", "lost-true", "raised", "unresolved")


def rank(value):
    return RANK.get(value, 4) if isinstance(value, str) else 4


def report(path):
    try:
        with open(path, encoding="utf-8") as f:
            doc = json.load(f)
    except (OSError, ValueError):
        return None
    return doc if isinstance(doc, dict) else None


def findings(doc):
    found = doc.get("findings") if doc else None
    return [f for f in found if isinstance(f, dict)] if isinstance(found, list) else []


def ref_of(f):
    sym = f.get("symbol") if isinstance(f.get("symbol"), dict) else {}
    pos = f.get("position") if isinstance(f.get("position"), dict) else {}
    if isinstance(sym.get("ref"), str) and sym["ref"]:
        return sym["ref"]
    return json.dumps([None, f.get("code"), pos.get("path"), pos.get("line"), pos.get("column")], separators=(",", ":"), ensure_ascii=False)


def projection(f):
    pos = f.get("position") if isinstance(f.get("position"), dict) else {}
    comp = f.get("component") if isinstance(f.get("component"), dict) else {}
    return json.dumps(
        [
            f.get("language"),
            f.get("code"),
            pos.get("path"),
            pos.get("line"),
            pos.get("column"),
            f.get("confidence"),
            f.get("severity"),
            f.get("fixability"),
            comp.get("root"),
            comp.get("symbol_count"),
        ],
        sort_keys=True,
    )


def by_ref(doc):
    out = collections.defaultdict(list)
    for f in findings(doc):
        out[ref_of(f)].append(f)
    return out


def unescape(field):
    out, i = [], 0
    while i < len(field):
        if field[i] == "\\" and i + 1 < len(field):
            out.append({"\\": "\\", "t": "\t", "n": "\n", "r": "\r"}.get(field[i + 1], field[i + 1]))
            i += 2
            continue
        out.append(field[i])
        i += 1
    return "".join(out)


def rows_of(tsv):
    """The finding rows of the TSV by leg and target: (ref, event, class)."""
    rows = collections.defaultdict(list)
    with open(tsv, encoding="utf-8") as f:
        lines = f.read().split("\n")
    if not lines or not lines[0].startswith("leg\ttarget\tsubject\tn\tclass\t"):
        raise SystemExit(f"{tsv}: not a diff TSV")
    decoder = json.JSONDecoder()
    for line in lines[1:]:
        if not line:
            continue
        cols = [unescape(c) for c in line.split("\t")]
        leg, target, subject, klass = cols[0], cols[1], cols[2], cols[4]
        if not subject.startswith("finding "):
            continue
        try:
            ident, end = decoder.raw_decode(subject, len("finding "))
        except ValueError:
            rows[(leg, target)].append((None, subject, klass))
            continue
        rows[(leg, target)].append((ident[0], subject[end:].strip(), klass))
    return rows


def check_target(problems, out, against, leg, target, rows):
    here = os.path.join(out, leg, target)
    before, after = report(os.path.join(here, against + ".json")), report(os.path.join(here, "head.json"))
    b, a = by_ref(before), by_ref(after)
    by = collections.defaultdict(list)
    for ref, event, klass in rows:
        by[ref].append((event, klass))

    def say(ref, text):
        problems.append(f"{leg}\t{target}\t{ref}\t{text}")

    for ref in by:
        if ref is None or ref not in b and ref not in a:
            say(ref, "a finding row names no published declaration")
    if after is None:
        return 0
    if before is None:
        for ref, list_ in a.items():
            if sum(1 for e, k in by.get(ref, []) if k == "new") != len(list_):
                say(ref, f"after a reference with no report, {len(list_)} findings need as many new rows")
        return len(a)
    floor = report(os.path.join(out, "possible", target, against + ".json")) if leg != "possible" else None
    uncapped = report(os.path.join(out, "defaults", target, against + ".json")) if leg == "cap1" else None
    held = by_ref(floor)
    unc = by_ref(uncapped)
    for ref in set(b) | set(a):
        old, new = b.get(ref, []), a.get(ref, [])
        got = by.get(ref, [])
        classes = collections.Counter(k for _e, k in got)
        cap = sum(1 for e, k in got if e == "cap")
        if sorted(map(projection, old)) == sorted(map(projection, new)):
            if any(k in EVENTS for k in classes):
                say(ref, "both sides publish it alike, yet it has a " + ", ".join(sorted(k for k in classes if k in EVENTS)) + " row")
            continue
        if not got:
            say(ref, "the sides publish it otherwise and no row names it")
            continue
        unresolved = classes["unresolved"] > 0
        if len(new) > len(old) and not unresolved and classes["new"] + classes["raised"] + cap < len(new) - len(old):
            say(ref, f"the head publishes {len(new) - len(old)} more and fewer new, raised or cap rows name it")
        if len(old) > len(new) and not unresolved and classes["lost-true"] + cap < len(old) - len(new):
            say(ref, f"the reference publishes {len(old) - len(new)} more and fewer lost-true or cap rows name it")
        if len(old) == 1 and len(new) == 1 and rank(new[0].get("confidence")) > rank(old[0].get("confidence")) and not (classes["raised"] or unresolved):
            say(ref, "a raised confidence has no raised row")
        if leg != "possible" and not old and len(new) == 1 and len(held.get(ref, [])) > 0 and not (classes["raised"] or unresolved):
            if not (leg == "cap1" and len(unc.get(ref, [])) > 0 and cap > 0):
                say(ref, "the reference's possible run publishes it, yet no raised row names it")
    return len(set(b) | set(a))


def check(out, against):
    tsv = os.path.join(out, against + ".tsv")
    with open(tsv, "rb") as f:
        digest = hashlib.sha256(f.read()).hexdigest()
    rows = rows_of(tsv)
    problems, declarations = [], 0
    for leg in LEGS:
        leg_dir = os.path.join(out, leg)
        for here, _dirs, files in sorted(os.walk(leg_dir)):
            if not any(name.endswith(".exit") for name in files):
                continue
            target = os.path.relpath(here, leg_dir).replace(os.sep, "/")
            declarations += check_target(problems, out, against, leg, target, rows.pop((leg, target), []))
    for (leg, target), left in sorted(rows.items()):
        problems.append(f"{leg}\t{target}\t{len(left)} finding rows of a target no side ran")
    for p in problems:
        print(p)
    print(f"report-diff check: {against} sha256:{digest} {declarations} declarations, {len(problems)} problems")
    return 1 if problems else 0


def main():
    args = sys.argv[1:]
    if len(args) != 4 or args[0] != "--check" or args[2] != "--against" or args[3] not in ("trio", "prev"):
        raise SystemExit("usage: report-diff.py --check OUT --against trio|prev")
    return check(args[1], args[3])


if __name__ == "__main__":
    sys.exit(main())
