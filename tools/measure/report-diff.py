#!/usr/bin/env python3
"""Published-report differential. ROOT mode: ROOT/<target>/{dev66,head}.json, the
previous tag's report and the candidate's; findings are compared as a multiset by
code, symbol ref and name, path, line and column, a raised confidence rank
(possible < probable < certain) and a changed root, component size or severity named.
--shared OUT [--against trio|prev] prints, for run.sh's OUT/<leg>/<target>/<side>.json,
the rows `measure shared` prints, one sorted line each; --self-test checks it.

Usage: report-diff.py ROOT | --shared OUT [--against trio|prev] | --self-test
"""

import collections
import json
import os
import sys

RANK = {"possible": 1, "probable": 2, "certain": 3}


def rank(value, where):
    if value not in RANK:
        raise SystemExit(f"{where}: unknown confidence {value!r}")
    return RANK[value]


def load(path):
    """The findings of one report, or None where the report is absent or malformed."""
    try:
        with open(path) as f:
            doc = json.load(f)
    except (OSError, ValueError):
        return None
    found = []
    for section in ("findings", "withheld"):
        for f in doc.get(section) or []:
            sym = f.get("symbol") or {}
            pos = f.get("position") or {}
            comp = f.get("component") or {}
            key = (
                f.get("code"),
                sym.get("ref"),
                sym.get("name"),
                pos.get("path"),
                pos.get("line"),
                pos.get("column"),
            )
            found.append(
                (
                    key,
                    {
                        "confidence": f.get("confidence"),
                        "root": comp.get("root"),
                        "component_size": comp.get("symbol_count"),
                        "severity": f.get("severity"),
                    },
                )
            )
    return found


def compare(old, new, where):
    rows = []
    by_key_old = collections.defaultdict(list)
    for key, attrs in old:
        by_key_old[key].append(attrs)
    by_key_new = collections.defaultdict(list)
    for key, attrs in new:
        by_key_new[key].append(attrs)
    for key, new_list in by_key_new.items():
        old_list = sorted(
            by_key_old.get(key, []), key=lambda a: rank(a["confidence"], where)
        )
        new_sorted = sorted(new_list, key=lambda a: rank(a["confidence"], where))
        for i, attrs in enumerate(new_sorted):
            if i >= len(old_list):
                rows.append(("new", key, attrs["confidence"], None))
                continue
            before = old_list[i]
            if rank(attrs["confidence"], where) > rank(before["confidence"], where):
                rows.append(("raised", key, attrs["confidence"], before["confidence"]))
            for field in ("root", "component_size", "severity"):
                if attrs[field] != before[field]:
                    rows.append((f"{field}-changed", key, attrs[field], before[field]))
    return rows


LEGS = ("defaults", "possible", "cap1")
SECTIONS = ("findings", "withheld")


def canon(value):
    return json.dumps(value, sort_keys=True, separators=(",", ":"), ensure_ascii=False)


def shared_rank(value):
    return RANK.get(value, 0) if isinstance(value, str) else 0


def shared_report(path):
    try:
        with open(path, encoding="utf-8") as f:
            doc = json.load(f)
    except (OSError, ValueError):
        return None
    return doc if isinstance(doc, dict) else None


def shared_attrs(f):
    comp = f.get("component") if isinstance(f.get("component"), dict) else {}
    return {
        "confidence": f.get("confidence"),
        "root": comp.get("root"),
        "component_size": comp.get("symbol_count"),
        "severity": f.get("severity"),
    }


def shared_key(f):
    sym = f.get("symbol") if isinstance(f.get("symbol"), dict) else {}
    pos = f.get("position") if isinstance(f.get("position"), dict) else {}
    return canon(
        [
            f.get("code"),
            sym.get("ref"),
            sym.get("name"),
            pos.get("path"),
            pos.get("line"),
            pos.get("column"),
        ]
    )


def shared_section(doc, section):
    found = doc.get(section)
    return [f for f in found if isinstance(f, dict)] if isinstance(found, list) else []


def shared_pair(old, new):
    """Pairs one key's findings: equal answers first, then the rest by index in order."""

    def order(a):
        return (shared_rank(a["confidence"]), canon(a))

    left = sorted(old, key=order)
    pairs, rest = [], []
    for a in sorted(new, key=order):
        at = next((i for i, b in enumerate(left) if canon(b) == canon(a)), None)
        if at is None:
            rest.append(a)
            continue
        pairs.append((left.pop(at), a))
    n = min(len(left), len(rest))
    pairs.extend(zip(left[:n], rest[:n], strict=True))
    return pairs, left[n:], rest[n:]


def target_dirs(leg_dir):
    out = []
    for here, _dirs, files in os.walk(leg_dir):
        if any(name.endswith(".exit") for name in files):
            out.append(os.path.relpath(here, leg_dir).replace(os.sep, "/"))
    return sorted(out)


def shared_lines(out, against):
    lines = []
    for leg in LEGS:
        leg_dir = os.path.join(out, leg)
        for target in target_dirs(leg_dir):
            d = os.path.join(leg_dir, target)
            before = shared_report(os.path.join(d, against + ".json"))
            after = shared_report(os.path.join(d, "head.json"))

            def add(kind, key, b, a, leg=leg, target=target):
                lines.append(f"{leg}\t{target}\t{kind}\t{key}\t{b}\t{a}")

            if before is None and after is None:
                continue
            if before is None or after is None:
                add("missing", against if before is None else "head", "", "")
                continue
            for section in SECTIONS:
                groups = collections.defaultdict(lambda: ([], []))
                for f in shared_section(before, section):
                    groups[shared_key(f)][0].append(shared_attrs(f))
                for f in shared_section(after, section):
                    groups[shared_key(f)][1].append(shared_attrs(f))
                for key, (old, new) in groups.items():
                    subject = section + " " + key
                    pairs, only_old, only_new = shared_pair(old, new)
                    for b, a in pairs:
                        rb, ra = (
                            shared_rank(b["confidence"]),
                            shared_rank(a["confidence"]),
                        )
                        if ra > rb:
                            add(
                                "raised",
                                subject,
                                canon(b["confidence"]),
                                canon(a["confidence"]),
                            )
                        elif ra < rb:
                            add(
                                "lowered",
                                subject,
                                canon(b["confidence"]),
                                canon(a["confidence"]),
                            )
                        for name in ("root", "component_size", "severity"):
                            if canon(b[name]) != canon(a[name]):
                                add(name, subject, canon(b[name]), canon(a[name]))
                    for a in only_new:
                        add("new", subject, "", canon(a["confidence"]))
                    for b in only_old:
                        add("gone", subject, canon(b["confidence"]), "")
    return sorted(lines)


def write(path, text):
    with open(path, "w", encoding="utf-8") as f:
        f.write(text)


def self_test():
    import tempfile

    def finding(conf="certain", root=True, size=1, severity="warning", line=3):
        return {
            "code": "DS1001",
            "symbol": {"ref": "go:x.F", "name": "F"},
            "position": {"path": "x.go", "line": line, "column": 6},
            "confidence": conf,
            "severity": severity,
            "component": {"root": root, "symbol_count": size},
        }

    cases = {
        "same": ([finding()], [finding()], []),
        "new": ([], [finding()], ["new"]),
        "gone": ([finding()], [], ["gone"]),
        "raised": ([finding("probable")], [finding("certain")], ["raised"]),
        "lowered": ([finding("certain")], [finding("possible")], ["lowered"]),
        "root": ([finding()], [finding(root=False)], ["root"]),
        "size": ([finding()], [finding(size=2)], ["component_size"]),
        "severity": ([finding()], [finding(severity="error")], ["severity"]),
        "two-on-a-line": ([finding(), finding("possible")], [finding()], ["gone"]),
    }
    failed = 0
    with tempfile.TemporaryDirectory() as out:
        for name, (old, new, want) in cases.items():
            d = os.path.join(out, "defaults", "seeded", name)
            os.makedirs(d)
            for side, found in (("trio", old), ("head", new)):
                with open(os.path.join(d, side + ".json"), "w", encoding="utf-8") as f:
                    json.dump({"findings": found}, f)
                write(os.path.join(d, side + ".exit"), "1\n")
        for name, exit_record in (
            ("missing", "3"),
            ("crash", "139"),
            ("timeout", "timeout"),
        ):
            d = os.path.join(out, "defaults", "seeded", name)
            os.makedirs(d)
            with open(os.path.join(d, "trio.json"), "w", encoding="utf-8") as f:
                json.dump({"findings": []}, f)
            write(os.path.join(d, "trio.exit"), "0\n")
            write(os.path.join(d, "head.exit"), exit_record + "\n")
            cases[name] = ([], [], ["missing"])
        got = collections.defaultdict(list)
        for line in shared_lines(out, "trio"):
            cols = line.split("\t")
            got[cols[1].split("/")[-1]].append(cols[2])
        for name, (_old, _new, want) in cases.items():
            if sorted(got.get(name, [])) != sorted(want):
                print(f"self-test {name}: got {got.get(name, [])}, want {want}")
                failed += 1
    if failed:
        return 1
    print(f"self-test: {len(cases)} cases pass")
    return 0


def main():
    if sys.argv[1:2] == ["--self-test"]:
        return self_test()
    if sys.argv[1:2] == ["--shared"]:
        if len(sys.argv) not in (3, 5) or (
            len(sys.argv) == 5
            and (sys.argv[3] != "--against" or sys.argv[4] not in ("trio", "prev"))
        ):
            raise SystemExit("usage: report-diff.py --shared OUT [--against trio|prev]")
        against = sys.argv[4] if len(sys.argv) == 5 else "trio"
        for line in shared_lines(sys.argv[2], against):
            print(line)
        return 0
    root = sys.argv[1]
    compared = both_missing = 0
    one_sided = []
    rows = []
    for d in sorted(os.listdir(root)):
        old = load(os.path.join(root, d, "dev66.json"))
        new = load(os.path.join(root, d, "head.json"))
        if old is None and new is None:
            both_missing += 1
            continue
        if old is None or new is None:
            one_sided.append((d, "dev66" if old is None else "head"))
            continue
        compared += 1
        rows.extend((d,) + row for row in compare(old, new, d))
    counts = collections.Counter(row[1] for row in rows)
    print(
        f"runs compared {compared}, both sides without a report {both_missing}, "
        f"one side without a report {len(one_sided)}, "
        + ", ".join(f"{k} {v}" for k, v in sorted(counts.items()))
    )
    for d, side in one_sided:
        print(("missing", d, side))
    for row in rows:
        print(row)
    return 1 if one_sided else 0


if __name__ == "__main__":
    sys.exit(main())
