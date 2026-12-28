package run

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/cplieger/deadset/v2/internal/core"
	"github.com/cplieger/deadset/v2/internal/documents"
	"github.com/cplieger/deadset/v2/internal/failure"
	"github.com/cplieger/deadset/v2/internal/host/publish"
	"github.com/cplieger/deadset/v2/internal/host/suppress"
	"github.com/cplieger/deadset/v2/internal/plan"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// solved is the core of one run, before and after it was solved, with what
// the later stages read beside it.
type solved struct {
	req     *Request
	planned *plan.Plan

	// base is the core every fragment was folded into, with the edges,
	// roots and dials but no record: a baseline write's rounds solve copies
	// of it.
	base *core.Core
	res  *core.Result

	dials publish.Dials

	// refused is the suppressions the grammar refused; external is the
	// ignore entries' records then the baseline rows', in the order the core
	// was handed them, ignore the first of them.
	refused  []suppress.Refusal
	ignore   []suppress.Record
	graphs   []*sent
	found    []core.Finding
	external []suppress.Record
	withheld []suppress.Withholding

	// pub is the run's findings as the dials read them, aligned with found.
	pub []publish.Finding

	// baseline is the baseline document as the run read it.
	baseline suppress.Read
}

// newSolve folds every graph into one core, hands it the edges document, the
// roots cap, the configured roots, the dials and the ignore and baseline
// records, and solves it.
func newSolve(ctx context.Context, req *Request, planned *plan.Plan, graphs []*sent) (*solved, error) {
	s := &solved{req: req, planned: planned}
	c := core.New()
	for _, g := range graphs {
		if g.noProgram != nil {
			continue
		}
		s.graphs = append(s.graphs, g)
		if err := s.fold(c, g); err != nil {
			return nil, err
		}
	}
	if err := edgesOf(ctx, c, req.Root); err != nil {
		return nil, err
	}
	// A pattern of a language no front end of the run read names nothing
	// the run could match, so it is no unmatched root.
	for _, pattern := range req.Resolved.Config.RootPatterns {
		if vocab.ReadsRoot(s.languages(), pattern) {
			c.UserRoot(pattern, string(vocab.UnmatchedRoot))
		}
	}
	c.Publication(req.Resolved.Config.MinConfidence, s.allows)
	s.dials = publish.Dials{Minimum: req.Resolved.Config.MinConfidence, Rooted: publish.RootedLanguages(s.languages(), req.Resolved.Config.RootPatterns)}
	if err := s.readRecords(ctx); err != nil {
		return nil, err
	}
	s.base = c.Clone()
	suppress.Seed(c, s.external)
	res, err := c.Solve()
	if err != nil {
		return nil, failureOf(err)
	}
	s.res = res
	s.found = res.Findings()
	s.withheld = s.withhold(res, s.found)
	s.refused = append(s.refused, suppress.ReasonlessDirectives(res)...)
	return s, nil
}

// fold folds g's fragments into c with its coverage and, for TypeScript,
// the roots cap.
func (s *solved) fold(c *core.Core, g *sent) error {
	for _, f := range g.built {
		if err := c.Fold(f); err != nil {
			return frontendFailed(g.language, err)
		}
	}
	c.Coverage(string(g.language), g.covered)
	if g.language == vocab.TS {
		c.RootsCap(string(vocab.TS), s.req.Resolved.Config.TSRootsComplete)
	}
	return nil
}

// languages is every language whose front end the run kept, in the order
// they ran.
func (s *solved) languages() []vocab.Language {
	out := make([]vocab.Language, 0, len(s.graphs))
	for _, g := range s.graphs {
		out = append(out, g.language)
	}
	return out
}

// severity is the severity the configuration gives code, or its kind's
// default.
func (s *solved) severity(code vocab.Code) vocab.Severity {
	if set, ok := s.req.Resolved.Severity(string(code)); ok {
		return set
	}
	kind, _ := vocab.KindOf(code)
	return kind.DefaultSeverity
}

// allows reports whether the configuration turns code off.
func (s *solved) allows(code string) bool { return s.severity(vocab.Code(code)) == vocab.Allow }

// withhold is what the dials withhold of each finding the unmarked view
// publishes, aligned with found, empty for one it does not publish.
func (s *solved) withhold(res *core.Result, found []core.Finding) []suppress.Withholding {
	pub := make([]publish.Finding, len(found))
	for i := range found {
		f := &found[i]
		pub[i] = publish.Finding{
			Code: vocab.Code(f.Code), Language: vocab.Language(res.Language(f.Node)), Severity: s.severity(vocab.Code(f.Code)),
			Confidence: f.Confidence, Shared: f.Shared, Component: f.Component, Root: f.Root,
			UnseenReader: f.UnseenReader,
		}
	}
	out := publish.Withhold(pub, &s.dials)
	for i := range found {
		if !found[i].Published || found[i].Folded {
			out[i] = ""
		}
	}
	if res == s.res {
		s.pub = pub
	}
	return out
}

// readRecords reads the ignore file's entries and the baseline's rows the
// run reads into records the core resolves, keeping each refusal and the
// baseline rows of a scheme no language of the run reads.
func (s *solved) readRecords(ctx context.Context) error {
	inScope := s.inScope()
	for _, held := range []struct {
		read      func([]byte) ([]suppress.Entry, error)
		name      string
		mechanism suppress.Mechanism
	}{
		{name: suppress.IgnoreFileName, read: suppress.ReadIgnore, mechanism: suppress.Ignore},
		{name: suppress.BaselineFileName, read: suppress.ReadBaseline, mechanism: suppress.Baseline},
	} {
		data, err := documents.Read(ctx, s.req.Root, held.name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		entries, err := held.read(data)
		if err != nil {
			return err
		}
		records, refused, err := suppress.External(entries, held.mechanism, inScope)
		if err != nil {
			return err
		}
		s.external = append(s.external, records...)
		s.refused = append(s.refused, refused...)
		if held.mechanism == suppress.Ignore {
			s.ignore = records
			continue
		}
		s.baseline = suppress.Read{Data: data, Exists: true}
	}
	return nil
}

// inScope reports whether an entry names a symbol of a language the run
// reads, at a path inside the target root.
func (s *solved) inScope() func(symbol, at string) bool {
	languages := s.languages()
	return func(symbol, at string) bool {
		scheme, _, ok := strings.Cut(symbol, "://")
		if !ok || !slices.Contains(languages, vocab.Language(scheme)) {
			return false
		}
		return at == "" || (!path.IsAbs(at) && at != ".." && !strings.HasPrefix(path.Clean(at), "../"))
	}
}

// edgesOf gives the core every entry of the target's edges document, in
// identifier order. A target with no document declares no edge.
func edgesOf(ctx context.Context, c *core.Core, target string) error {
	data, err := documents.Read(ctx, target, vocab.EdgesFileName)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var doc struct {
		Edges map[string]struct {
			Provides string `json:"provides"`
			UsedBy   string `json:"used_by"`
		} `json:"edges"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("read %s: %w", vocab.EdgesFileName, err)
	}
	for _, id := range slices.Sorted(maps.Keys(doc.Edges)) {
		c.EdgesEntry(id, doc.Edges[id].Provides, doc.Edges[id].UsedBy)
	}
	return nil
}

// failureOf is a core refusal: the core refuses only a graph its builders
// let through, a product fault.
func failureOf(err error) error {
	return failure.Wrap(vocab.RunProductFault, err)
}
