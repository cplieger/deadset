#!/usr/bin/env python3
"""The second check of `measure diff`'s finding rows.

report-diff.py --check OUT --against trio|prev reads OUT/<against>.tsv and,
for each leg and target, both sides' reports there. It rebuilds each side's
inventory on its own: the findings the run published, and those it withheld
or omitted, read from the same side's possible run (and, at cap1, its
defaults run) as the findings those runs list and this one does not. It
pairs findings only where identity settles it (an equal finding, the same
part at the same place, the one finding of a part on each side) and holds
the TSV's finding rows to what each head finding is:

1. A head finding equal to one the reference published needs no row.
2. One equal to a finding the reference withheld has a raised or unresolved
   row; one the reference's cap omitted has a cap, raised or unresolved row;
   one the reference may have published at a leg it wrote no report for has
   an unresolved row.
3. One whose part the reference reported once at a lower confidence, or
   withheld, has a raised or unresolved row.
4. One of a part the reference reported more than once, where some reading
   raises a confidence or publishes more, has an unresolved row.
5. One no reference finding of its part or place stands for has a new or
   unresolved row of its own, and an unresolved one where the reference
   reported a lower-ranked, withheld or omitted finding in its file or its
   evidence is incomplete.
6. Every other head finding that differs from the reference has a row, and
   so has every reference finding the head does not publish alike.
7. A cap row is at the cap1 leg, where the other side omitted a finding of
   its part. Every finding row names a finding of one side, and a target
   whose two sides are equal has no new, lost-true, raised or unresolved row.

It prints each problem, then one line:
report-diff check: <against> sha256:<the TSV's digest> <n> declarations, <p> problems
"""

import collections
import hashlib
import json
import os
import sys

RANK = {"possible": 1, "probable": 2, "certain": 3}
LEVELS = ("certain", "probable", "possible")
LEGS = ("defaults", "possible", "cap1")
EXITS = ("0", "1", "4")
EVENTS = ("new", "lost-true", "raised", "unresolved")


def canon(v):
    return json.dumps(v, sort_keys=True, separators=(",", ":"), ensure_ascii=False)


def obj(v):
    return v if isinstance(v, dict) else {}


def read_run(here, side):
    """The side's run in here: (ran, report, exit), report None where it wrote
    none or one whose findings are not objects."""
    try:
        with open(os.path.join(here, side + ".exit"), encoding="utf-8") as f:
            code = f.read().strip()
    except OSError:
        return False, None, None
    try:
        with open(os.path.join(here, side + ".json"), encoding="utf-8") as f:
            doc = json.load(f)
    except (OSError, ValueError):
        return True, None, code
    if not isinstance(doc, dict) or not isinstance(doc.get("findings"), list) or not isinstance(doc.get("totals", {}), dict):
        return True, None, code
    doc.setdefault("totals", {})
    if not all(isinstance(f, dict) for f in doc["findings"]):
        return True, None, code
    return True, doc, code


class Record:
    def __init__(self, f, state, index):
        f = json.loads(json.dumps(f))
        if isinstance(f.get("component"), dict):
            f["component"].pop("id", None)
        f.pop("analyzer", None)
        self.raw = canon(f)
        sym, pos = obj(f.get("symbol")), obj(f.get("position"))
        at = [f.get("code"), pos.get("path"), pos.get("line"), pos.get("column")]
        self.part = [f.get("language"), sym.get("ref"), sym.get("kind"), sym.get("name")]
        if not (isinstance(sym.get("ref"), str) and sym.get("ref")):
            self.part += at
        self.anchor = canon(self.part + at)
        self.site = canon([f.get("language")] + at)
        self.file = canon([f.get("language"), pos.get("path")])
        self.name = canon([f.get("language"), sym.get("ref"), sym.get("kind"), sym.get("name")] + at)
        self.group = self.name if len(self.part) > 4 else canon(self.part + [None, None, None, None])
        conf = f.get("confidence")
        self.rank = RANK.get(conf, 4) if isinstance(conf, str) else 4
        self.confidence = conf
        self.state = state
        self.index = index


def records(doc, state):
    return [Record(f, state, i) for i, f in enumerate(doc["findings"])] if doc else []


def rest(companion, published):
    want = collections.Counter(r.raw for r in published)
    out = []
    for r in companion:
        if want[r.raw] > 0:
            want[r.raw] -= 1
        else:
            out.append(r)
    return (out, True) if not +want else (None, False)


def number(v):
    return v if isinstance(v, int) and not isinstance(v, bool) else None


def unlisted(totals):
    return number(totals.get("omitted")) != 0 or any(number(obj(totals.get("withheld")).get(l)) != 0 for l in LEVELS)


def same_run(a, b):
    def lines(name):
        try:
            with open(name, encoding="utf-8") as f:
                return [l for l in f.read().split("\n") if not l.startswith(("leg ", "central ", "config "))]
        except OSError:
            return None
    return lines(a) == lines(b)


def companion(out, leg, target, side, here, floor):
    """The side's run at leg as evidence: (report, absent, why)."""
    there = os.path.join(out, leg, target)
    ran, doc, code = read_run(there, side)
    if not ran:
        return None, True, f"no {leg} run"
    if doc is None:
        return None, not os.path.exists(os.path.join(there, side + ".json")), f"no readable {leg} report"
    if code not in EXITS:
        return None, False, f"the {leg} run exited {code}"
    if not same_run(os.path.join(here, side + ".identity"), os.path.join(there, side + ".identity")):
        return None, False, f"the {leg} run records another build"
    totals = doc["totals"]
    if number(totals.get("omitted")) != 0:
        return None, False, f"the {leg} run omitted findings"
    if floor and unlisted(totals):
        return None, False, f"the {leg} run withheld findings"
    return doc, False, ""


def withheld_matches(withheld, totals):
    got = collections.Counter(r.confidence for r in withheld)
    w = obj(totals.get("withheld"))
    return all(number(w.get(l)) == got.pop(l, 0) for l in LEVELS) and not +got


def inventory(out, leg, target, side, here, doc):
    """(published, hidden, incomplete) of the side's run in here."""
    published = records(doc, "published")
    if leg == "possible":
        if doc is not None and unlisted(doc["totals"]):
            return published, [], "withheld or omitted"
        return published, [], ""
    floor, absent, why = companion(out, "possible", target, side, here, True)
    if doc is None:
        if absent:
            return [], [], ""
        return [], ([] if why else records(floor, "unknown")), why
    if why:
        return published, [], why
    totals = doc["totals"]
    if leg == "defaults":
        if number(totals.get("omitted")) != 0:
            return published, [], "omitted"
        withheld, ok = rest(records(floor, "withheld"), published)
        if not ok or not withheld_matches(withheld, totals):
            return published, [], "the possible run does not reconcile"
        return published, withheld, ""
    uncapped_doc, _absent, why = companion(out, "defaults", target, side, here, False)
    if why:
        return published, [], why
    uncapped = records(uncapped_doc, "omitted")
    omitted, ok = rest(uncapped, published)
    if not ok or number(totals.get("omitted")) != len(omitted) or canon(uncapped_doc["totals"].get("withheld")) != canon(totals.get("withheld")):
        return published, [], "the defaults run does not reconcile"
    withheld, ok = rest(records(floor, "withheld"), uncapped)
    if not ok or not withheld_matches(withheld, uncapped_doc["totals"]):
        return published, [], "the possible run does not reconcile"
    return published, omitted + withheld, ""


def match(left, right, key, unique):
    by = collections.defaultdict(list)
    for r in right:
        by[key(r)].append(r)
    count = collections.Counter(key(l) for l in left)
    pairs, rest_left, used = [], [], set()
    for l in left:
        k = key(l)
        cands = by.get(k, [])
        if not cands or unique and (count[k] != 1 or len(cands) != 1):
            rest_left.append(l)
            continue
        pairs.append((l, cands[0]))
        used.add(id(cands[0]))
        by[k] = cands[1:]
    return pairs, rest_left, [r for r in right if id(r) not in used]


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


def rows_of(data, tsv):
    """The finding rows of the TSV by leg and target: (name, event, class)."""
    rows = collections.defaultdict(list)
    lines = data.decode("utf-8").split("\n")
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
            name, end = decoder.raw_decode(subject, len("finding "))
        except ValueError:
            rows[(leg, target)].append((None, subject, klass))
            continue
        rows[(leg, target)].append((canon(name), subject[end:].strip(), klass))
    return rows


class Target:
    def __init__(self, leg, target, rows, problems):
        self.leg, self.target, self.problems = leg, target, problems
        self.rows = rows
        self.by_name = collections.defaultdict(list)
        for i, (name, event, klass) in enumerate(rows):
            self.by_name[name].append(i)
        self.taken = set()

    def say(self, name, text):
        self.problems.append(f"{self.leg}\t{self.target}\t{name}\t{text}")

    def has(self, names):
        return any(self.by_name.get(n) for n in names)

    def take(self, name, group, classes, events=None):
        """Takes one row of the given classes naming name, or a group row of
        the part; false where there is none."""
        for i in self.by_name.get(name, []):
            n, event, klass = self.rows[i]
            if i not in self.taken and klass in classes and (events is None or event in events):
                self.taken.add(i)
                return True
        return any(self.rows[i][2] == "unresolved" for i in self.by_name.get(group, []))


def check_target(problems, out, against, leg, target, rows):
    here = os.path.join(out, leg, target)
    t = Target(leg, target, rows, problems)
    ran_b, before, _ = read_run(here, against)
    ran_a, after, _ = read_run(here, "head")
    if not ran_b or not ran_a or after is None:
        for name, _e, _k in rows:
            t.say(name, "a finding row where a side wrote no report to compare")
        return 0
    pb, hb, incomplete = inventory(out, leg, target, against, here, before)
    pa, ha, _ = inventory(out, leg, target, "head", here, after)
    every = pb + hb + pa + ha
    names = {r.name for r in every} | {r.group for r in every}
    for name, _e, _k in rows:
        if name not in names:
            t.say(name, "a finding row names no finding of either side")
    for name, event, klass in rows:
        if event == "cap" and (leg != "cap1" or not any(r.state == "omitted" for r in hb + ha)):
            t.say(name, "a cap row where neither side's cap omitted a finding")
    if sorted(r.raw for r in pb) == sorted(r.raw for r in pa) and sorted(r.raw + r.state for r in hb) == sorted(r.raw + r.state for r in ha):
        for name, event, klass in rows:
            if klass in EVENTS:
                t.say(name, f"both sides are equal, yet a {klass} row names it")
        return len({canon(r.part) for r in pb + pa})

    def need(r, classes, text, events=None):
        if not t.take(r.name, r.group, classes, events):
            t.say(r.name, text)

    def raise_needed(a, text):
        need(a, ("raised", "unresolved"), text)

    # Equal findings are the same claim.
    _pairs, ua, ub = match(pa, pb, lambda r: r.raw, False)
    pairs, ua, hb = match(ua, hb, lambda r: r.raw, False)
    for a, b in pairs:
        if b.state == "withheld":
            raise_needed(a, "the reference withheld it, and no raised or unresolved row names it")
        elif b.state == "omitted":
            need(a, ("changed", "raised", "unresolved"), "the reference's cap omitted it, and no cap row names it", {"cap", "promoted", "appeared"})
        else:
            need(a, ("unresolved",), "the reference's possible run holds it, and no unresolved row names it")
    _pairs, ub, ha = match(ub, ha, lambda r: r.raw, False)
    # The same part at the same place.
    pairs, ua, pool = match(ua, ub + hb, lambda r: r.anchor, True)
    for a, b in pairs:
        if b.state == "omitted" and a.rank <= b.rank:
            need(a, ("changed", "raised", "unresolved"), "the reference's cap omitted it, and no cap row names it", {"cap", "promoted", "appeared"})
        elif b.state != "published" or a.rank > b.rank:
            raise_needed(a, "a raise of the same part at the same place has no raised or unresolved row")
        elif not t.has([a.name]):
            t.say(a.name, "the same part at the same place differs, and no row names it")
    ub = [r for r in pool if r.state == "published"]
    hb = [r for r in pool if r.state != "published"]
    _pairs, ub, _ha = match(ub, ha, lambda r: r.anchor, True)
    # Each part on its own.
    theirs_by_part = collections.defaultdict(list)
    for r in ub + hb:
        theirs_by_part[canon(r.part)].append(r)
    mine_by_part = collections.defaultdict(list)
    for r in ua:
        mine_by_part[canon(r.part)].append(r)
    alone = []
    for part, mine in mine_by_part.items():
        theirs = theirs_by_part.pop(part, [])
        published = [r for r in theirs if r.state == "published"]
        hidden = [r for r in theirs if r.state != "published"]
        if not theirs:
            alone.extend(mine)
        elif len(mine) == 1 and len(theirs) == 1:
            a, b = mine[0], theirs[0]
            if b.state == "omitted" and a.rank <= b.rank:
                need(a, ("changed", "raised", "unresolved"), "the reference's cap omitted the part, and no cap row names it", {"cap", "promoted", "appeared"})
            elif b.state != "published" or a.rank > b.rank:
                raise_needed(a, "a raised confidence of the part has no raised or unresolved row")
            elif not t.has([a.name]):
                t.say(a.name, "the part's finding differs, and no row names it")
        elif incomplete or hidden or len(mine) > len(published) or max(r.rank for r in mine) > min(r.rank for r in published):
            if not t.take(mine[0].group, mine[0].group, ("unresolved",)):
                t.say(mine[0].group, "a part some reading of which raises or publishes more has no unresolved row")
        elif not t.has([r.name for r in mine] + [mine[0].group]):
            t.say(mine[0].group, "the part's findings differ, and no row names them")
    # Another identity at the same place, then what is left.
    others = [r for group in theirs_by_part.values() for r in group]
    pairs, alone, others = match(alone, others, lambda r: r.site, True)
    for a, b in pairs:
        if b.state == "omitted" and a.rank <= b.rank:
            need(a, ("changed", "raised", "unresolved"), "the reference's cap omitted it, and no cap row names it", {"cap", "promoted", "appeared"})
        elif b.state != "published" or a.rank > b.rank:
            raise_needed(a, "a raise under another identity at the same place has no raised or unresolved row")
        elif not t.has([a.name]):
            t.say(a.name, "a finding under another identity at the same place has no row")
    for a in alone:
        if incomplete or any(o.file == a.file and (o.state != "published" or o.rank < a.rank) for o in others):
            need(a, ("unresolved",), "a finding the reference's evidence cannot tell from a raise has no unresolved row")
        else:
            need(a, ("new", "unresolved"), "a finding only the head publishes has no new row of its own")
    heads = {r.site for r in pa}
    for r in others:
        if r.state == "published" and not t.has([r.name, r.group]) and r.site not in heads:
            t.say(r.name, "a finding the head does not publish alike has no row")
    return len({canon(r.part) for r in pb + pa})


def check(out, against):
    tsv = os.path.join(out, against + ".tsv")
    with open(tsv, "rb") as f:
        data = f.read()
    digest = hashlib.sha256(data).hexdigest()
    rows = rows_of(data, tsv)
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
