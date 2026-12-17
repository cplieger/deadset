#!/usr/bin/env python3
"""The second check of `measure diff`: report-diff.py --check OUT --against
trio|prev rebuilds, from each leg and target's reports and companion runs,
the finding, evidence and report rows OUT/<against>.tsv must hold exactly,
and prints each problem, then one line:

report-diff check: <against> sha256:<the TSV's digest> <n> keys, <p> problems
"""

import collections
import copy
import hashlib
import json
import os
import re
import sys

LEGS = ("defaults", "possible", "cap1")
LEVELS = ("certain", "probable", "possible")
RANK = {"possible": 1, "probable": 2, "certain": 3}
REPORT_EXITS = ("0", "1", "4")
NO_REPORT_EXITS = ("2", "3", "no-program")
FIXABILITIES = ("deletable", "narrowable", "manual", "none")
HEADER = "leg\ttarget\tsubject\tn\tclass\tbefore\tafter\trule\tstatus\tinput"
ABSENT = "<absent>"
NO_REPORT_HERE = "no report at this leg"
NO_EVIDENCE = "no publication evidence"
MAY_BE_PREDECESSOR = "may be a lower or unpublished reference record"
UNNAMED = "the unit has members no report names"
# Rows whose before and after name a diagnostic, compared by class alone.
BY_CLASS = ("findings publication evidence", "findings head evidence", "report")


class Num(str):
    """A JSON number as written."""


def unique(pairs):
    out = {}
    for k, v in pairs:
        if k in out:
            raise ValueError(f"the member {k!r} appears twice in one object")
        out[k] = v
    return out


def refuse(name):
    raise ValueError(f"{name} is not JSON")


def load(data):
    return json.loads(data.decode("utf-8"), object_pairs_hook=unique, parse_int=Num, parse_float=Num, parse_constant=refuse)


def text(v):
    return isinstance(v, str) and not isinstance(v, Num) and v != ""


def enc(s):
    """A string as Go's encoder writes it without HTML escaping."""
    return json.dumps(s, ensure_ascii=False).replace("\u2028", "\\u2028").replace("\u2029", "\\u2029")


def canon(v):
    """v as Go's canon writes it: compact, keys sorted, numbers as written."""
    if isinstance(v, Num):
        return str(v)
    if isinstance(v, str):
        return enc(v)
    if v is True:
        return "true"
    if v is False:
        return "false"
    if v is None:
        return "null"
    if isinstance(v, list):
        return "[" + ",".join(canon(x) for x in v) + "]"
    if isinstance(v, dict):
        return "{" + ",".join(enc(k) + ":" + canon(v[k]) for k in sorted(v)) + "}"
    raise TypeError(type(v))


def obj(v):
    return v if isinstance(v, dict) else {}


def word(v):
    """v as Go's fmt.Sprint writes a decoded value: the counts compare so."""
    return "<nil>" if v is None else str(v)


def integer(v, low):
    return isinstance(v, Num) and re.fullmatch(r"-?[0-9]+", v) is not None and int(v) >= low


def toint(v):
    return int(v) if integer(v, -(1 << 62)) else 0


def valid_position(p):
    return isinstance(p, dict) and text(p.get("path")) and all(integer(p.get(k), 1) for k in ("line", "column", "end_line")) and int(p["end_line"]) >= int(p["line"])


def valid_report(doc):
    """Whether a report holds what every reading of it relies on."""
    if not isinstance(doc, dict) or not isinstance(doc.get("findings"), list) or not isinstance(doc.get("totals"), dict):
        return False
    totals = doc["totals"]
    withheld = obj(totals.get("withheld"))
    if not all(integer(n, 0) for n in (totals.get("findings"), totals.get("omitted"), withheld.get("certain"), withheld.get("probable"), withheld.get("possible"))):
        return False
    listed = None
    if "components" in doc:
        if not isinstance(doc["components"], list):
            return False
        listed = {}
        for entry in doc["components"]:
            entry = obj(entry)
            eid, members = entry.get("id"), entry.get("members")
            if not text(eid) or eid in listed or not isinstance(members, list):
                return False
            for m in members:
                m = obj(m)
                if not (text(m.get("ref")) and text(m.get("name")) and valid_position(m.get("position"))):
                    return False
            if len({canon(m) for m in members}) != len(members):
                return False
            listed[eid] = len(members)
    for f in doc["findings"]:
        if not isinstance(f, dict):
            return False
        sym = obj(f.get("symbol"))
        if not all(text(v) for v in (f.get("language"), f.get("code"), sym.get("ref"), sym.get("kind"), sym.get("name"))):
            return False
        if not valid_position(f.get("position")) or f.get("confidence") not in LEVELS or f.get("fixability") not in FIXABILITIES:
            return False
        if isinstance(f.get("confidence"), Num) or isinstance(f.get("fixability"), Num):
            return False
        if "severity" in f and not text(f["severity"]):
            return False
        comp = f.get("component")
        if not isinstance(comp, dict) or len(comp) != 4 or not text(comp.get("id")) or not integer(comp.get("symbol_count"), 1):
            return False
        if not integer(comp.get("deletable_lines"), 0) or not isinstance(comp.get("root"), bool):
            return False
        if listed is not None and (comp["id"] not in listed or int(comp["symbol_count"]) != listed[comp["id"]]):
            return False
    return toint(totals["findings"]) == len(doc["findings"]) + toint(totals["omitted"])


class Run:
    """One side's run in one directory: ran, exit, report (valid, else
    None), bad (a report file that is not valid), analyzers (own reports)."""

    def __init__(self, here, side):
        self.ran, self.exit, self.report, self.bad, self.analyzers = False, None, None, False, False
        try:
            with open(os.path.join(here, side + ".exit"), encoding="utf-8") as f:
                self.exit = f.read().strip()
        except FileNotFoundError:
            return
        self.ran = True
        self.analyzers = any(n.startswith(side + ".analyzer.") and n.endswith(".json") for n in os.listdir(here))
        try:
            with open(os.path.join(here, side + ".json"), "rb") as f:
                data = f.read()
        except FileNotFoundError:
            return
        try:
            doc = load(data)
        except ValueError:
            doc = None
        if valid_report(doc):
            for f in doc["findings"]:
                f.pop("analyzer", None)
            self.report = doc
        else:
            self.bad = True


class Record:
    pass


class Unit:
    """One member list, canonical, shared by every record that names it."""

    def __init__(self, text, members):
        self.text, self.members, self.names = text, members, frozenset(canon(m) for m in members)


def unit_of(units, members):
    """The one Unit of members in the interner units of one comparison."""
    text = canon(members)
    if text not in units:
        units[text] = Unit(text, members)
    return units[text]


def unit_text(r):
    return ABSENT if r.unit is None else r.unit.text


def member_lists(doc):
    """Each unit's members: its listing's, in order, else its findings', sorted."""
    if "components" in doc:
        return {word(entry["id"]): entry["members"] for entry in doc["components"]}
    sets = {}
    for f in doc["findings"]:
        if f.get("code") == "DS1701":
            continue
        sym = f["symbol"]
        m = {"ref": sym["ref"], "name": sym["name"], "position": f["position"]}
        sets.setdefault(word(f["component"]["id"]), {})[canon(m)] = m
    return {k: [v[c] for c in sorted(v)] for k, v in sets.items()}


def records(doc, state, interner):
    if doc is None:
        return []
    units = {k: unit_of(interner, v) for k, v in member_lists(doc).items()}
    out = []
    for i, finding in enumerate(doc["findings"]):
        r = Record()
        r.f, r.state, r.index, r.rank = dict(finding), state, i, RANK.get(finding.get("confidence"), 0)
        r.comp, r.unit, r.unnamed, r.listed = "", None, False, "components" in doc
        comp = finding.get("component")
        if isinstance(comp, dict):
            r.comp = word(comp.get("id"))
            r.f["component"] = {k: v for k, v in comp.items() if k != "id"}
            r.unit = units.get(r.comp) or unit_of(interner, [])
            r.unnamed = toint(comp.get("symbol_count")) > len(r.unit.members)
        r.raw = canon(r.f)
        sym, pos = obj(r.f.get("symbol")), obj(r.f.get("position"))
        r.key = canon([r.f.get("language"), sym.get("ref"), sym.get("kind"), sym.get("name"), r.f.get("code"), pos.get("path"), pos.get("line"), pos.get("column")])
        out.append(r)
    return out


def claim(r):
    if r.unit is None:
        return canon(r.f)
    f = dict(r.f)
    f["component"] = dict(f["component"], members=r.unit.members)
    return canon(f)


def same_run(a, b):
    def lines(name):
        with open(name, encoding="utf-8") as f:
            return [l for l in f.read().split("\n") if not l.startswith(("leg ", "central ", "config "))]
    try:
        return lines(a) == lines(b)
    except FileNotFoundError:
        return False


def unlisted(totals):
    return word(totals.get("omitted")) != "0" or any(word(obj(totals.get("withheld")).get(l)) != "0" for l in LEVELS)


class Evidence:
    def __init__(self, leg):
        self.leg, self.floor, self.uncapped, self.floor_why, self.capped_why = leg, None, None, "", ""
        self.no_report = self.none = False


def companion(out, leg, target, side, here):
    """The side's run at leg as evidence: (report, why it cannot serve)."""
    there = os.path.join(out, leg, target)
    run = Run(there, side)
    if not run.ran or run.report is None or run.exit not in REPORT_EXITS:
        return None, f"the {leg} run wrote no valid report or exited otherwise"
    if not same_run(os.path.join(here, side + ".identity"), os.path.join(there, side + ".identity")):
        return None, f"the {leg} run records no identity or another build or target"
    totals = run.report["totals"]
    if word(totals.get("omitted")) != "0" or leg == "possible" and unlisted(totals):
        return None, f"the {leg} run withheld or omitted findings"
    return run.report, ""


def answered_nowhere(out, target, side):
    for leg in LEGS:
        run = Run(os.path.join(out, leg, target), side)
        if not run.ran or run.report is not None or run.bad or run.analyzers or run.exit not in NO_REPORT_EXITS:
            return False
    return True


def read_evidence(out, leg, target, side, run):
    ev = Evidence(leg)
    if run.report is None:
        ev.no_report, ev.none = True, answered_nowhere(out, target, side)
        return ev
    if leg == "possible":
        return ev
    here = os.path.join(out, leg, target)
    ev.floor, ev.floor_why = companion(out, "possible", target, side, here)
    if leg == "cap1":
        ev.uncapped, ev.capped_why = companion(out, "defaults", target, side, here)
    return ev


class Inventory:
    def __init__(self, published, units):
        self.published, self.hidden, self.missing, self.contradiction = published, [], "", ""
        self.no_report = self.none = False
        self.units = units

    def complete(self):
        return not self.missing and not self.contradiction


def holds(memo, a, b):
    if a is b or b is None:
        return a is b
    if a is None:
        return False
    if (id(a), id(b)) not in memo:
        memo[(id(a), id(b))] = b.names <= a.names
    return memo[(id(a), id(b))]


def fits(memo, u, r):
    """Whether u can be r's unit: r's own where its run lists it, else one
    naming every member r's findings name."""
    return u is r.unit if r.listed else holds(memo, u, r.unit)


def split(comp, lst):
    """(twins, rest, ok): each record of lst's twin in comp, the next equal
    finding in the one unit of comp's copies that fits it, in its state and
    place, whatever either order; and comp's records left over."""
    units, queues = collections.defaultdict(list), collections.defaultdict(dict)
    for c in comp:
        if id(c.unit) not in queues[c.raw]:
            units[c.raw].append(c.unit)
            queues[c.raw][id(c.unit)] = collections.deque()
        queues[c.raw][id(c.unit)].append(c)
    taken, memo, twins = set(), {}, []
    for r in lst:
        fit = [u for u in units.get(r.raw, []) if fits(memo, u, r)]
        if len(fit) != 1 or not queues[r.raw][id(fit[0])]:
            return None, None, False
        twin = queues[r.raw][id(fit[0])].popleft()
        taken.add(id(twin))
        twin = copy.copy(twin)
        twin.state, twin.index = r.state, r.index
        twins.append(twin)
    return twins, [r for r in comp if id(r) not in taken], True


def covers(rest, totals):
    """Whether a floor's records beside a cap1 run's one are what it omits
    and withholds: as many, and at each confidence at least its withheld."""
    got = collections.Counter(word(r.f.get("confidence")) for r in rest)
    w = obj(totals.get("withheld"))
    want = toint(totals.get("omitted")) + sum(toint(w.get(l)) for l in LEVELS)
    return len(rest) == want and all(got[l] >= toint(w.get(l)) for l in LEVELS)


def same_partition(a, b):
    ab, ba = {}, {}
    for x, y in zip((r.comp for r in a), (r.comp for r in b)):
        if not x or not y:
            if x != y:
                return False
            continue
        if ab.get(x, y) != y or ba.get(y, x) != x:
            return False
        ab[x], ba[y] = y, x
    return True


def withheld_matches(withheld, totals):
    got = collections.Counter(word(r.f.get("confidence")) for r in withheld)
    w = obj(totals.get("withheld"))
    return all(word(w.get(l)) == str(got[l]) for l in LEVELS)


def from_floor(inv, floor, shown, totals):
    twins, withheld, ok = split(records(floor, "withheld", inv.units), shown)
    if not ok or not same_partition(shown, twins) or not withheld_matches(withheld, totals):
        inv.contradiction = "the possible run does not reconcile"
        return
    inv.published = [r for r in twins if r.state == "published"]
    inv.hidden = withheld + [r for r in twins if r.state != "published"]


def capped(inv, ev, totals):
    if len(inv.published) != min(1, toint(totals.get("findings"))):
        inv.contradiction = "the cap of one does not hold"
        return
    if ev.uncapped is None:
        inv.missing = ev.capped_why
        if ev.floor is not None:
            twins, rest, ok = split(records(ev.floor, "withheld", inv.units), inv.published)
            if ok and covers(rest, totals):
                inv.published = twins
            else:
                inv.contradiction = "the possible run does not hold what this run publishes and counts"
        return
    uncapped = records(ev.uncapped, "omitted", inv.units)
    twins, omitted, ok = split(uncapped, inv.published)
    if not ok or len(inv.published) != min(1, len(uncapped)) or word(totals.get("omitted")) != str(len(omitted)) \
            or canon(obj(ev.uncapped["totals"]).get("withheld")) != canon(totals.get("withheld")):
        inv.contradiction = "the defaults run does not reconcile"
    elif ev.floor is None:
        inv.missing = ev.floor_why
    else:
        from_floor(inv, ev.floor, twins + omitted, ev.uncapped["totals"])


def inventory_of(doc, ev, units):
    if ev.no_report:
        inv = Inventory([], units)
        inv.missing, inv.no_report, inv.none = NO_REPORT_HERE, True, ev.none
        return inv
    inv = Inventory(records(doc, "published", units), units)
    totals = doc["totals"]
    if any(c is not None and ("components" in c) != ("components" in doc) for c in (ev.floor, ev.uncapped)):
        inv.contradiction = "a companion run lists components where this run does not, or the reverse"
    elif ev.leg == "possible":
        if unlisted(totals):
            inv.missing = "the run withheld or omitted findings no run lists"
    elif ev.leg == "cap1":
        capped(inv, ev, totals)
    elif word(totals.get("omitted")) != "0":
        inv.missing = "the run omitted findings no run lists"
    elif ev.floor is None:
        inv.missing = ev.floor_why
    else:
        from_floor(inv, ev.floor, inv.published, totals)
    return inv


def quote(k):
    """k as Go's strconv.Quote writes it."""
    out = []
    for c in k:
        if c in "\"\\":
            out.append("\\" + c)
        elif c in "\a\b\f\n\r\t\v":
            out.append({"\a": "\\a", "\b": "\\b", "\f": "\\f", "\n": "\\n", "\r": "\\r", "\t": "\\t", "\v": "\\v"}[c])
        elif c.isprintable():
            out.append(c)
        elif ord(c) < 0x80:
            out.append(f"\\x{ord(c):02x}")
        elif ord(c) < 0x10000:
            out.append(f"\\u{ord(c):04x}")
        else:
            out.append(f"\\U{ord(c):08x}")
    return '"' + "".join(out) + '"'


def member_name(k):
    return quote(k) if any(c in k for c in '.[] #"') else k


class Rows:
    """The rows this check derives for one leg and target."""

    def __init__(self):
        self.exact, self.by_class = [], []

    def add(self, subject, klass, before, after):
        if subject in BY_CLASS:
            self.by_class.append((subject, klass))
        else:
            self.exact.append((subject, klass, before, after))

    def diff_value(self, path, klass, a, b, has_a, has_b):
        if has_a != has_b:
            self.add(path, klass, canon(a) if has_a else ABSENT, canon(b) if has_b else ABSENT)
            return
        if canon(a) == canon(b):
            return
        if isinstance(a, dict) and isinstance(b, dict):
            for k in sorted(set(a) | set(b)):
                self.diff_value(path + "." + member_name(k), klass, a.get(k), b.get(k), k in a, k in b)
            return
        if isinstance(a, list) and isinstance(b, list) and len(a) == len(b):
            for i in range(len(a)):
                self.diff_value(f"{path}[{i}]", klass, a[i], b[i], True, True)
            return
        self.add(path, klass, canon(a), canon(b))

    def compare_claims(self, key, b, a, moved=False):
        subject = "finding " + key
        bc, ac = b.f.get("confidence"), a.f.get("confidence")
        br, ar = RANK.get(bc, 0), RANK.get(ac, 0)
        if br != ar or canon(bc) != canon(ac):
            self.add(subject + " confidence", "raised" if ar > br or ar == 0 else "lost-true", canon(bc), canon(ac))
        for m in sorted(set(b.f) | set(a.f)):
            if m != "confidence":
                self.diff_value(subject + " " + member_name(m), "changed", b.f.get(m), a.f.get(m), m in b.f, m in a.f)
        if b.unit is not a.unit:
            self.add(subject + " component.members", "changed", unit_text(b), unit_text(a))
        self.unit_row(key, b, a, moved or b.unit is not a.unit or canon(b.f.get("component")) != canon(a.f.get("component")))

    def unit_row(self, key, b, a, applies):
        if applies and (a.unnamed or b.unnamed):
            self.add("finding " + key + " component unit", "unresolved", "", UNNAMED)


def by_key(inv):
    out = collections.defaultdict(list)
    for r in inv.published + inv.hidden:
        out[r.key].append(r)
    return out


def stated(lst):
    return "[" + ",".join(sorted("[" + canon(r.state) + "," + claim(r) + "]" for r in lst)) + "]"


def derive(rows, before, after):
    """Derives the finding rows of two inventories; returns their keys."""
    if after.contradiction:
        rows.add("findings publication evidence", "unresolved", None, None)
    lowest = min([r.rank for r in before.published], default=4)
    hides = bool(before.hidden)
    both = before.complete() and after.complete()
    gb, ga = by_key(before), by_key(after)
    pairs = []

    def sub(k, event):
        return "finding " + k + " " + event

    for k in sorted(set(gb) | set(ga)):
        rb, ra = gb.get(k, []), ga.get(k, [])
        if collections.Counter((r.state, r.raw, r.unit) for r in rb) == collections.Counter((r.state, r.raw, r.unit) for r in ra):
            copies = collections.defaultdict(collections.deque)
            for r in sorted((r for r in rb if r.state == "published"), key=lambda r: r.index):
                copies[(r.state, r.raw, r.unit)].append(r)
            for r in sorted((r for r in ra if r.state == "published"), key=lambda r: r.index):
                pairs.append((r, copies[(r.state, r.raw, r.unit)].popleft()))
        elif len(rb) > 1 or len(ra) > 1:
            rows.add(sub(k, "ambiguous"), "unresolved", stated(rb), stated(ra))
        elif rb and ra:
            b, a = rb[0], ra[0]
            if b.state == "published" and a.state == "published":
                pairs.append((a, b))
                rows.compare_claims(k, b, a)
            elif a.state == "published" and b.state == "withheld":
                rows.add(sub(k, "promoted"), "raised", "withheld", claim(a))
                rows.compare_claims(k, b, a)
            elif a.state == "published" and both:
                rows.add(sub(k, "cap"), "changed", "omitted", claim(a))
                rows.compare_claims(k, b, a, True)
            elif a.state == "published":
                rows.add(sub(k, "publication evidence"), "unresolved", b.state, claim(a))
            elif b.state != "published":
                pass
            elif a.state == "withheld":
                rows.add(sub(k, "demoted"), "lost-true", claim(b), "withheld")
            elif both:
                rows.add(sub(k, "cap"), "changed", claim(b), "omitted")
                rows.unit_row(k, b, a, True)
            else:
                rows.add(sub(k, "publication evidence"), "unresolved", claim(b), a.state)
        elif rb:
            if rb[0].state == "published":
                rows.add(sub(k, "vanished"), "lost-true", claim(rb[0]), ABSENT)
        elif ra[0].state == "published":
            a, why = ra[0], None
            if before.none:
                pass
            elif before.no_report:
                why = NO_REPORT_HERE
            elif not before.complete():
                why = NO_EVIDENCE
            elif hides or lowest < a.rank:
                why = MAY_BE_PREDECESSOR
            if why is None and a.unnamed:
                why = UNNAMED
            if why is None:
                rows.add(sub(k, "appeared"), "new", ABSENT, claim(a))
            else:
                rows.add(sub(k, "appeared"), "unresolved", why, claim(a))
    pairs.sort(key=lambda p: p[0].index)
    if any(pairs[i][1].index < pairs[i - 1][1].index for i in range(1, len(pairs))):
        rows.add("findings order", "changed", "", "the findings both sides publish in another order")
    return set(gb) | set(ga)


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


def checked(subject):
    return subject.startswith("finding ") or subject in BY_CLASS or subject == "findings order"


def rows_of(data, tsv):
    """The TSV's checked rows by leg and target: (subject, n, class, before, after)."""
    rows = collections.defaultdict(list)
    lines = data.decode("utf-8").split("\n")
    if lines[0] != HEADER:
        raise SystemExit(f"{tsv}: not a diff TSV")
    for line in lines[1:]:
        if not line:
            continue
        cols = [unescape(c) for c in line.split("\t")]
        if len(cols) != 10:
            raise SystemExit(f"{tsv}: a row of {len(cols)} columns")
        if checked(cols[2]):
            rows[(cols[0], cols[1])].append((cols[2], cols[3], cols[4], cols[5], cols[6]))
    return rows


def check_target(problems, out, against, leg, target, held):
    here = os.path.join(out, leg, target)
    before, after = Run(here, against), Run(here, "head")
    rows, keys, units, told = Rows(), set(), {}, set()
    if before.ran and after.ran and after.exit != "timeout":
        if after.bad:
            rows.add("report", "crash", None, None)
        if before.bad:
            rows.add("report", "missing", None, None)
        if before.report is not None and after.report is None and not after.bad:
            rows.add("report", "missing", None, None)
            told.add("head")
        if before.report is None and after.report is not None and not before.bad:
            rows.add("report", "changed", None, None)
            told.add(against)
    if before.ran and after.ran and after.report is not None:
        inv_b = inventory_of(before.report, read_evidence(out, leg, target, against, before), units)
        inv_a = inventory_of(after.report, read_evidence(out, leg, target, "head", after), units)
        if inv_a.missing:
            rows.add("findings head evidence", "missing", None, None)
        keys = derive(rows, inv_b, inv_a)
    for side, run in ((against, before), ("head", after)):
        if side not in told and run.ran and run.exit in REPORT_EXITS and run.report is None and not run.bad:
            problems.append(f"{leg}\t{target}\tthe {side} run exited {run.exit} and wrote no report, and no row names it")
    count = collections.Counter()
    want = collections.Counter()
    for subject, klass, b, a in rows.exact:
        count[(subject, klass, b, a)] += 1
        want[(subject, str(count[(subject, klass, b, a)]), klass, b, a)] += 1
    want.update(rows.by_class)
    got = collections.Counter((s, k) if s in BY_CLASS else (s, n, k, b, a) for s, n, k, b, a in held)
    for row in sorted((want - got).elements()):
        problems.append(f"{leg}\t{target}\tno row\t{json.dumps(row, ensure_ascii=False)}")
    for row in sorted((got - want).elements()):
        problems.append(f"{leg}\t{target}\ta row this check does not derive\t{json.dumps(row, ensure_ascii=False)}")
    return len(keys)


def check(out, against):
    tsv = os.path.join(out, against + ".tsv")
    with open(tsv, "rb") as f:
        data = f.read()
    digest = hashlib.sha256(data).hexdigest()
    rows = rows_of(data, tsv)
    problems, keys = [], 0
    for leg in LEGS:
        leg_dir = os.path.join(out, leg)
        for here, dirs, files in os.walk(leg_dir):
            dirs.sort()
            if not any(name.endswith(".exit") for name in files):
                continue
            target = os.path.relpath(here, leg_dir).replace(os.sep, "/")
            keys += check_target(problems, out, against, leg, target, rows.pop((leg, target), []))
    for (leg, target), left in sorted(rows.items()):
        problems.append(f"{leg}\t{target}\t{len(left)} checked rows of a target no side ran")
    for p in problems:
        print(p)
    print(f"report-diff check: {against} sha256:{digest} {keys} keys, {len(problems)} problems")
    return 1 if problems else 0


def main():
    args = sys.argv[1:]
    if len(args) != 4 or args[0] != "--check" or args[2] != "--against" or args[3] not in ("trio", "prev"):
        raise SystemExit("usage: report-diff.py --check OUT --against trio|prev")
    return check(args[1], args[3])


if __name__ == "__main__":
    sys.exit(main())
