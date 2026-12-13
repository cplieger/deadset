package corpus

import (
	"errors"
	"fmt"
	"maps"
	"slices"
)

// The defects of a fixture's logical names, each wrapped with the name it caught.
var (
	errDuplicateSymbol = errors.New("logical name expected twice")
	errUnboundSymbol   = errors.New("logical name absent from the manifest")
	errOrphanSymbol    = errors.New("manifest name no expectation uses")
	errOrphanRoot      = errors.New("configured root no expectation uses")
	errRootAlsoBound   = errors.New("configured root a manifest binds as well")
	errOrphanEntry     = errors.New("configured declaration no expectation uses")
	errEntryAlsoBound  = errors.New("configured declaration a manifest or configured_roots binds as well")
	errNoFile          = errors.New("manifest entry has no file")
	errNoLine          = errors.New("manifest entry has no line")
	errSharedPosition  = errors.New("manifest binds two names to one file and line")
	errStrayRef        = errors.New("manifest entry no row reporting a finding names has a ref")
)

// resolve binds every logical name the expectation file uses to its site in the
// manifest of language's rendering: each row's symbol, type_error_skips name,
// name_literal and edge evaluation's symbol, and the names of each facts entry
// that applies to language, which also need the manifest's ref. A ref is
// allowed besides only on the name of a row that reports a finding. A configured
// root or declaration resolves to no site: its finding sits in the configuration
// document the runner writes. It fails on a name used twice or bound by neither
// or both documents, an entry without a file or a line, a manifest name or
// configured entry no expectation uses, and two names at one position.
func resolve(expect *Expectation, language string, manifest *Manifest) (map[string]lineSite, error) {
	r := &resolver{expect: expect, language: language, manifest: manifest, sites: map[string]lineSite{}, used: map[string]bool{}, rows: map[string]bool{}, reported: map[string]bool{}}
	for i := range expect.Expect {
		r.rows[expect.Expect[i].Symbol] = true
		if expect.Expect[i].pinsRef() {
			r.reported[expect.Expect[i].Symbol] = true
		}
	}
	r.skips()
	r.literals()
	r.declaredRows()
	r.manifestNames()
	r.configuredEntries()
	if err := errors.Join(r.errs...); err != nil {
		return nil, err
	}
	return r.sites, nil
}

type resolver struct {
	expect   *Expectation
	language string
	manifest *Manifest
	sites    map[string]lineSite
	used     map[string]bool
	rows     map[string]bool
	reported map[string]bool
	facts    map[string]bool
	errs     []error
}

func (r *resolver) fail(err error, name string) {
	r.errs = append(r.errs, fmt.Errorf("%w: %q", err, name))
}

// bind resolves one logical name through the manifest, marking it used once it
// resolves.
func (r *resolver) bind(name string) {
	entry, ok := r.manifest.Symbols[name]
	switch {
	case !ok:
		r.fail(errUnboundSymbol, name)
	case entry.File == "":
		r.fail(errNoFile, name)
	case entry.Line == nil || *entry.Line < 1:
		r.fail(errNoLine, name)
	default:
		r.used[name] = true
		r.sites[name] = lineSite{File: entry.File, Line: *entry.Line}
	}
}

func (r *resolver) skips() {
	for _, name := range r.expect.TypeErrorSkips {
		if r.rows[name] {
			r.fail(errDuplicateSymbol, name)
			continue
		}
		r.bind(name)
	}
}

// literals binds each name_literal once, however many rows share it.
func (r *resolver) literals() {
	seen := map[string]bool{}
	for i := range r.expect.Expect {
		details := r.expect.Expect[i].Details
		if details == nil || details.NameLiteral == "" || seen[details.NameLiteral] {
			continue
		}
		name := details.NameLiteral
		seen[name] = true
		if r.used[name] {
			r.fail(errDuplicateSymbol, name)
			continue
		}
		r.bind(name)
	}
}

// declaredRows binds each row's symbol, a configured entry's to no site.
func (r *resolver) declaredRows() {
	for i := range r.expect.Expect {
		name := r.expect.Expect[i].Symbol
		if r.used[name] {
			r.fail(errDuplicateSymbol, name)
			continue
		}
		r.used[name] = true
		_, bound := r.manifest.Symbols[name]
		_, root := r.expect.ConfiguredRoots[name]
		_, declared := r.expect.ConfiguredDeclarations[name]
		switch {
		case declared && (bound || root):
			r.fail(errEntryAlsoBound, name)
		case declared:
		case root && bound:
			r.fail(errRootAlsoBound, name)
		case root:
		default:
			r.bind(name)
		}
	}
}

// manifestNames names every manifest name nothing uses, every position two
// names share, and every ref on a name that neither a facts entry nor a row
// reporting a finding names.
func (r *resolver) manifestNames() {
	at := map[lineSite]string{}
	for _, name := range slices.Sorted(maps.Keys(r.manifest.Symbols)) {
		if !r.used[name] {
			r.fail(errOrphanSymbol, name)
		}
		entry := r.manifest.Symbols[name]
		if entry.Ref != "" && !r.reported[name] {
			r.fail(errStrayRef, name)
		}
		if entry.File == "" || entry.Line == nil {
			continue
		}
		site := lineSite{File: entry.File, Line: *entry.Line}
		if other, taken := at[site]; taken {
			r.errs = append(r.errs, fmt.Errorf("%w: %q and %q at %s", errSharedPosition, other, name, site))
			continue
		}
		at[site] = name
	}
}

func (r *resolver) configuredEntries() {
	for _, name := range slices.Sorted(maps.Keys(r.expect.ConfiguredRoots)) {
		if !r.used[name] {
			r.fail(errOrphanRoot, name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(r.expect.ConfiguredDeclarations)) {
		if !r.used[name] {
			r.fail(errOrphanEntry, name)
		}
	}
}
