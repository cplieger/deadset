package graph

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
)

// The members the canonical encoding names more than once.
const (
	keyNodes  = "nodes"
	keyPath   = "path"
	keyNode   = "node"
	keyReason = "reason"
	keySite   = "site"
	keyKey    = "key"
	keyKind   = "kind"
)

// canonical is a fragment's canonical encoding, the bytes its digest is taken
// over: JSON with sorted object keys and no insignificant whitespace, every
// string resolved from the table to its tagged form, nodes and candidates in
// their id order, and every other list sorted by its own key and then by its
// encoded bytes, so the order the front end discovered records in never shows.
func canonical(b *Built) ([]byte, error) {
	c := canon{names: b.Names}
	doc := map[string]any{
		"graph_version": version,
		"fragment":      c.fragment(&b.Fragment),
		keyNodes:        mapSlice(b.Nodes, c.node),
		"edges":         c.sortedBy("edge", mapSlice(b.Edges, c.edge), "from", "to", "kind", "use", "site"),
		"roots":         c.sortedBy("root", mapSlice(b.Roots, c.root), keyNode, keyReason),
		"candidates":    mapSlice(b.Candidates, c.candidate),
		"questions":     c.sortedBy("question", mapSlice(b.Questions, c.question), keySite, keyReason),
		"unread":        c.sortedBy("unread", mapSlice(b.Unread, c.unread)),
		"marks":         c.sortedBy("mark", mapSlice(b.Marks, c.mark), "record"),
		"notes":         c.sortedBy("note", mapSlice(b.Notes, c.note), keyPath, "code"),
	}
	if c.err != nil {
		return nil, c.err
	}
	return marshal(doc)
}

func marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

type canon struct {
	err   error
	names []Str
}

func mapSlice[T any](items []T, f func(*T) map[string]any) []map[string]any {
	out := make([]map[string]any, len(items))
	for i := range items {
		out[i] = f(&items[i])
	}
	return out
}

func (c *canon) bytesOf(v any) []byte {
	b, err := marshal(v)
	if err != nil && c.err == nil {
		c.err = err
	}
	return b
}

// sortedBy sorts records by the encoded values of the named fields in turn,
// then by each record's whole encoding, which makes the order total. Two equal
// records of one type are refused, so a fragment's counts count distinct records.
func (c *canon) sortedBy(record string, records []map[string]any, fields ...string) []any {
	type keyed struct {
		record map[string]any
		key    [][]byte
	}
	ks := make([]keyed, len(records))
	for i, r := range records {
		for _, f := range fields {
			ks[i].key = append(ks[i].key, c.bytesOf(r[f]))
		}
		ks[i].key = append(ks[i].key, c.bytesOf(r))
		ks[i].record = r
	}
	slices.SortStableFunc(ks, func(x, y keyed) int {
		for i := range x.key {
			if d := bytes.Compare(x.key[i], y.key[i]); d != 0 {
				return d
			}
		}
		return 0
	})
	out := make([]any, len(ks))
	for i, k := range ks {
		last := len(k.key) - 1
		if i > 0 && bytes.Equal(k.key[last], ks[i-1].key[last]) && c.err == nil {
			c.err = fmt.Errorf("two equal %s records", record)
		}
		out[i] = k.record
	}
	return out
}

func (c *canon) sortedStrs(strs []Str) []any {
	out := make([]any, len(strs))
	for i, s := range strs {
		out[i] = s
	}
	return c.sortedAny(out)
}

func (c *canon) sortedAny(items []any) []any {
	slices.SortStableFunc(items, func(x, y any) int { return bytes.Compare(c.bytesOf(x), c.bytesOf(y)) })
	return items
}

func (c *canon) strs(ns []Name) []Str {
	out := make([]Str, len(ns))
	for i, n := range ns {
		out[i] = c.names[n]
	}
	return out
}

// sorted is a sorted copy of items, empty and never nil, so an omitted list
// and an empty one encode alike.
func sorted[T ~string | ~uint32](items []T) []T {
	out := append(make([]T, 0, len(items)), items...)
	slices.Sort(out)
	return out
}

func (c *canon) fragment(f *Fragment) map[string]any {
	in := &f.Inputs
	return map[string]any{
		keyKey:           f.Key,
		"module":         f.Module,
		"configurations": c.sortedStrs(f.Configurations),
		"inputs": map[string]any{
			"front_end":    in.FrontEnd,
			"conventions":  in.Conventions,
			"rows":         c.sortedStrs(in.Rows),
			"reusable":     in.Reusable,
			"files":        c.sortedAny(toAny(in.Files, fileDigest)),
			"settings":     c.sortedAny(toAny(in.Settings, setting)),
			"dependencies": c.sortedAny(toAny(in.Dependencies, fileDigest)),
			"lookups":      c.sortedAny(toAny(in.Lookups, lookup)),
		},
	}
}

func toAny[T any](items []T, f func(T) map[string]any) []any {
	out := make([]any, len(items))
	for i, v := range items {
		out[i] = f(v)
	}
	return out
}

func fileDigest(d FileDigest) map[string]any {
	return map[string]any{"sha256": d.SHA256, keyPath: d.Path}
}

func setting(s Setting) map[string]any { return map[string]any{keyKey: s.Key, "value": s.Value} }

func lookup(l Lookup) map[string]any {
	return map[string]any{keyKind: l.Kind, keyPath: l.Path, "outcome": l.Outcome}
}

func (c *canon) span(s *Span) map[string]any {
	return map[string]any{
		keyPath: c.names[s.Path], "start": s.Start, "end": s.End,
		"line": s.Line, "end_line": s.EndLine, "column": s.Column,
	}
}

func (c *canon) site(s *Site) map[string]any {
	if s == nil {
		return nil
	}
	return map[string]any{keyPath: c.names[s.Path], "line": s.Line, "column": s.Column}
}

func (c *canon) node(n *Node) map[string]any {
	caps := make([]any, len(n.Caps))
	for i, cp := range n.Caps {
		caps[i] = map[string]any{"class": c.names[cp.Class], "row": c.names[cp.Row]}
	}
	hazards := sorted(n.Hazards)
	m := map[string]any{
		"id": n.ID, "ref": c.names[n.Ref], keyKind: c.names[n.Kind],
		"spans":      mapSlice(n.Spans, c.span),
		"reportable": n.Reportable, "generated": n.Generated, "test": n.Test,
		"caps": c.sortedAny(caps), "hazards": hazards, "dependents": sorted(n.Dependents),
		"owner": n.Owner,
	}
	return m
}

func (c *canon) endpoint(e *Endpoint) map[string]any {
	switch {
	case e.Node != nil:
		return map[string]any{keyNode: *e.Node}
	case e.Remote != nil:
		r := e.Remote
		return map[string]any{"remote": map[string]any{
			"language": c.names[r.Language], "package": c.names[r.Package],
			"reading": c.names[r.Reading], "ref": c.names[r.Ref],
		}}
	}
	bd := e.Boundary
	m := map[string]any{
		"protocol": c.names[bd.Protocol], "namespace": c.names[bd.Namespace],
		"name": c.names[bd.Name], "file": c.names[bd.File], "role": bd.Role,
	}
	if bd.Scope != nil {
		m["scope"] = c.names[*bd.Scope]
	}
	if bd.Cap != nil {
		m["cap"] = c.names[*bd.Cap]
	}
	return map[string]any{"boundary": m}
}

func (c *canon) edge(e *Edge) map[string]any {
	return map[string]any{
		"from": c.endpoint(&e.From), "to": c.endpoint(&e.To),
		keyKind: e.Kind, "use": e.Use, "tier": e.Tier,
		"when": sorted(e.When), "gives": sorted(e.Gives),
		keyReason: c.names[e.Reason], keySite: c.site(e.Site), "test": e.Test,
		"discards": sorted(e.Discards),
	}
}

func (c *canon) root(r *Root) map[string]any {
	root := map[string]any{
		keyNode: r.Node, "gives": sorted(r.Gives), "tier": r.Tier,
		keyReason: c.names[r.Reason], "caller": r.Caller,
	}
	if r.Use != "" {
		root["use"], root["discards"] = r.Use, sorted(r.Discards)
	}
	return root
}

func (c *canon) candidate(k *Candidate) map[string]any {
	details := make([]any, len(k.Details))
	for i, d := range k.Details {
		details[i] = map[string]any{keyKey: c.names[d.Key], "value": c.names[d.Value]}
	}
	condition := make([]any, len(k.Condition))
	for i, p := range k.Condition {
		uses := sorted(p.Uses)
		predicate := map[string]any{"op": p.Op, "uses": uses, "result": p.Result}
		if p.Module {
			predicate["module"] = true
		}
		if p.References {
			predicate["references"] = true
		}
		condition[i] = predicate
	}
	subject := map[string]any{keyNode: k.Subject.Node}
	if k.Subject.Part != nil {
		subject["part"] = c.span(k.Subject.Part)
	}
	f := &k.Finding
	optional := func(n *Name) any {
		if n == nil {
			return nil
		}
		return c.names[*n]
	}
	finding := map[string]any{
		"kind": f.Kind, "name": c.names[f.Name], "parent": optional(f.Parent), "exported": f.Exported, "end_line": f.EndLine,
		"message": c.names[f.Message], "referenced": optional(f.Referenced), "details": f.Details,
	}
	return map[string]any{
		"id": k.ID, "subject": subject, "code": c.names[k.Code], keySite: c.site(&k.Site),
		"details": c.sortedAny(details), "condition": c.sortedAny(condition), "finding": finding,
	}
}

func (c *canon) question(q *Question) map[string]any {
	return map[string]any{
		"scope": q.Scope, keyNodes: sorted(q.Nodes), keySite: c.site(&q.Site), keyReason: c.names[q.Reason],
	}
}

func (c *canon) unread(u *Unread) map[string]any {
	return map[string]any{"scope": u.Scope, "paths": c.sortedStrs(c.strs(u.Paths)), "class": c.names[u.Class]}
}

func (c *canon) mark(m *Mark) map[string]any {
	var written any
	if m.Written != nil {
		written = c.names[*m.Written]
	}
	return map[string]any{
		"record": c.site(&m.Record), "text": c.names[m.Text], "mechanism": c.names[m.Mechanism],
		"codes": c.sortedStrs(c.strs(m.Codes)), keyReason: c.names[m.Reason], "exact": m.Exact,
		keyNodes: sorted(m.Nodes), "candidates": sorted(m.Candidates), "written": written,
	}
}

func (c *canon) note(n *Note) map[string]any {
	return map[string]any{"code": c.names[n.Code], keyPath: c.names[n.Path], "text": c.names[n.Text]}
}
