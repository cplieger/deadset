package core

import (
	"slices"
	"strings"

	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

type edgeEntry struct{ id, provides, usedBy int }

type userRoot struct {
	pattern, code string
}

// EdgesEntry is one entry of the edges file: its identifier and the public
// refs of its two sides. Either side live holds the other.
func (c *Core) EdgesEntry(id, provides, usedBy string) {
	c.entries = append(c.entries, edgeEntry{id: c.intern(graph.Text(id)), provides: c.intern(graph.Text(provides)), usedBy: c.intern(graph.Text(usedBy))})
}

// UserRoot is one configured root pattern, reported under code (DS9004 or
// DS9006) when it matches no public ref.
func (c *Core) UserRoot(pattern, code string) {
	c.userRoots = append(c.userRoots, userRoot{pattern: pattern, code: code})
}

// Publication sets the dials the eligibility rounds read: the minimum
// confidence, and the codes a severity turns off.
func (c *Core) Publication(minimum vocab.Class, off func(code string) bool) {
	c.minimum, c.off, c.publication = minimum, off, true
}

// UnmatchedRoot is a configured root pattern that matched no public ref.
type UnmatchedRoot struct{ Pattern, Code string }

// UnmatchedRoots is every configured root that matched nothing, in the
// order configured.
func (r *Result) UnmatchedRoots() []UnmatchedRoot {
	out := make([]UnmatchedRoot, 0, len(r.unmatched))
	for _, i := range r.unmatched {
		out = append(out, UnmatchedRoot{Pattern: r.c.userRoots[i].pattern, Code: r.c.userRoots[i].code})
	}
	return out
}

// StaleEdges is the identifier of every edges-file entry with a side proven
// absent (DS9005), in entry order.
func (r *Result) StaleEdges() []string {
	out := make([]string, 0, len(r.stale))
	for _, i := range r.stale {
		out = append(out, r.c.str[r.c.entries[i].id].Value)
	}
	return out
}

// linkEntries links each edges-file entry's two sides both ways through one
// node per entry, at tier exemption. A side no node carries holds the other
// side whole; it is proven absent, and the entry stale, only when its
// language read the package the ref names completely.
func (r *Result) linkEntries(pairs *[][3]int) {
	c := r.c
	for i, en := range c.entries {
		id := r.node(en.id)
		attr := r.syntheticAt(c.str[en.id].Value, allFacts, tierExemption)
		r.c.edges[attr].role = graph.RoleEdgeSide
		stale := false
		for _, side := range [2][2]int{{en.provides, en.usedBy}, {en.usedBy, en.provides}} {
			nodes := r.refIndex[side[0]]
			for _, n := range nodes {
				*pairs = append(*pairs, [3]int{n, id, attr}, [3]int{id, n, attr})
			}
			if len(nodes) > 0 {
				continue
			}
			stale = stale || r.readCompletely(c.str[side[0]].Value)
			for _, n := range r.refIndex[side[1]] {
				r.addSeed(n, 1<<factUsed, tierExemption, en.id, seedEdgeSide, i)
			}
		}
		if stale {
			r.stale = append(r.stale, i)
		}
	}
}

// readCompletely reports whether the front end of ref's language read the
// package ref names in every configuration, loaded or complete and empty.
func (r *Result) readCompletely(ref string) bool {
	lang, rest, ok := strings.Cut(ref, "://")
	if !ok {
		return false
	}
	pkg, _, _ := strings.Cut(rest, "#")
	l, p := r.c.lookup(graph.Text(lang)), r.c.lookup(graph.Text(pkg))
	seen := false
	for _, rd := range r.readings() {
		if rd.language != l || rd.subject != p {
			continue
		}
		if rd.state != graph.StateLoaded && rd.state != graph.StateEmpty {
			return false
		}
		seen = true
	}
	return seen && l >= 0 && p >= 0
}

// userRootSeeds roots every node whose public ref a configured pattern
// matches, at tier caller, and records each pattern that matches none.
func (r *Result) userRootSeeds() {
	c := r.c
	reason := c.intern(graph.Text("configured-root"))
	refs := make([]int, 0, len(r.refIndex))
	for ref := range r.refIndex {
		refs = append(refs, ref)
	}
	slices.Sort(refs)
	for i, u := range c.userRoots {
		matched := false
		for _, ref := range refs {
			if !MatchRef(u.pattern, c.str[ref].Value) {
				continue
			}
			matched = true
			for _, n := range r.refIndex[ref] {
				r.addSeed(n, 1<<factUsed, tierCaller, reason, seedUserRoot, i)
			}
		}
		if !matched {
			r.unmatched = append(r.unmatched, i)
		}
	}
}

// MatchRef reports whether a configured root names the public ref: an entry
// with no wildcard names only the ref it spells; `*` matches any run of
// characters and `?` exactly one code point (contract/config.schema.json
// analysis.roots.patterns).
func MatchRef(pattern, ref string) bool {
	if !strings.ContainsAny(pattern, "*?") {
		return pattern == ref
	}
	return matchGlob([]rune(pattern), []rune(ref))
}

// matchGlob matches ref against a pattern of * and ?. A star keeps the
// position it last stood at, so the shortest run it can stand for is tried
// first.
func matchGlob(pattern, ref []rune) bool {
	next, star, resume := 0, -1, 0
	for at := 0; at < len(ref); {
		switch {
		case next < len(pattern) && (pattern[next] == '?' || pattern[next] == ref[at]):
			next++
			at++
		case next < len(pattern) && pattern[next] == '*':
			star, resume = next, at
			next++
		case star >= 0:
			resume++
			next, at = star+1, resume
		default:
			return false
		}
	}
	for next < len(pattern) && pattern[next] == '*' {
		next++
	}
	return next == len(pattern)
}

// eligibility runs the rounds after the dials: a dead edges-file side,
// implementer or declared RPC whose every published finding the dials
// withhold reads as live for the other side, which is rooted at tier
// exemption; the pass runs again until no endpoint changes. Each round adds
// a root, so the rounds end within the number of endpoints.
func (r *Result) eligibility() {
	if !r.c.publication {
		return
	}
	given := map[int]bool{}
	for {
		withheld := r.withheldDead(r.Findings())
		added := 0
		give := func(nodes []int, reason, index int) {
			for _, n := range nodes {
				if !given[n] {
					given[n] = true
					r.addSeed(n, 1<<factUsed, tierExemption, reason, seedEligible, index)
					added++
				}
			}
		}
		r.eligibleEntries(withheld, give)
		r.boundary.eligible(r, withheld, give)
		if added == 0 {
			return
		}
		r.sortSeeds()
		r.pass()
	}
}

// eligibleEntries gives the other side of each edges-file entry one of whose
// sides is withheld.
func (r *Result) eligibleEntries(withheld func([]int) bool, give func([]int, int, int)) {
	c := r.c
	for i, en := range c.entries {
		p, u := r.refIndex[en.provides], r.refIndex[en.usedBy]
		if withheld(p) {
			give(u, en.id, i)
		}
		if withheld(u) {
			give(p, en.id, i)
		}
	}
}

// withheldDead is the test a set of nodes passes when it is dead and every
// published declaration finding about it the dials withhold, with at least
// one such finding.
func (r *Result) withheldDead(fs []Finding) func([]int) bool {
	held := map[int]int{}
	for i := range fs {
		f := &fs[i]
		if !f.Published || f.Part != nil {
			continue
		}
		ref := r.refOf[f.Node]
		if rank(f.Confidence) < rank(r.c.minimum) || (r.c.off != nil && r.c.off(f.Code)) {
			if held[ref] == 0 {
				held[ref] = 1
			}
			continue
		}
		held[ref] = -1
	}
	return func(nodes []int) bool {
		if len(nodes) == 0 || !r.dead(nodes[0], tierExemption) {
			return false
		}
		return held[r.refOf[nodes[0]]] == 1
	}
}
