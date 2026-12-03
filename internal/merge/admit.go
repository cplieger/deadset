package merge

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/cplieger/deadset-spec/v8/report"
	"github.com/cplieger/deadset-spec/v8/vocab"
)

// errNoInput is a merge given no report to merge.
var errNoInput = errors.New("merge: no input report")

// The reasons an admission refusal names, one per admission rule. An
// [*admissionError] wraps one of the first three, a [*languageKindsError] the
// fourth, a [*targetError] the fifth, a [*kindClaimError] the sixth, an
// [*entryError] one of the next two and a [*nameError] the last.
var (
	errSchemaVersion   = errors.New("the report's schema version is outside the accepted range")
	errConformance     = errors.New("the report's analyzer has no conformance pass")
	errOmitted         = errors.New("the report omits findings its analysis produced")
	errLanguageKinds   = errors.New("the report's language kinds are not the kinds of its languages")
	errTarget          = errors.New("two reports name different targets")
	errKindClaims      = errors.New("two reports give one language two kinds")
	errEntryIdentity   = errors.New("two reports hold different entries under one id")
	errEntryState      = errors.New("two reports place one id in two states")
	errAnalyzerName    = errors.New("two reports carry one analyzer name")
	errFactsAnalyzer   = errors.New("the report's facts document names another analyzer or version")
	errFactsLanguage   = errors.New("the report's facts document is about a language the report does not cover")
	errFactsFinding    = errors.New("the report's facts document carries a finding the report names")
	errFindingLanguage = errors.New("the report owns a finding or a stale record of a language its analyzer.languages does not name")
	errDeclaration     = errors.New("the report owns a narrowing finding or a stale record about a declaration of another language")
)

// languageError is an input owning a record of a language its
// analyzer.languages does not name, merge.md step 1 rule 11: a finding of its
// findings, the finding of one of its edge evaluations, a finding its facts
// document carries, or a stale record, whose language its symbol's scheme
// names. Record is the record's code and symbol reference. Err is
// [errFindingLanguage], or [errDeclaration] where the language is the report's
// and the record's declaration, by its reference's scheme, is another's.
type languageError struct {
	Err      error
	Analyzer string
	Language string
	Record   string
}

// Error names the report, the language and the record.
func (e *languageError) Error() string {
	return fmt.Sprintf("merge: %s: %v: %s, of %s", e.Analyzer, e.Err, e.Record, e.Language)
}

// Unwrap is Err.
func (e *languageError) Unwrap() error { return e.Err }

// factsError is an input whose facts document the admission step refuses,
// merge.md step 1 rules 8 to 10. Err is [errFactsAnalyzer],
// [errFactsLanguage] or [errFactsFinding]; Named is what the rule read: the
// facts document's analyzer, its language, or the component or reference.
type factsError struct {
	Err      error
	Analyzer string
	Named    string
}

// Error names the report and what its facts document names.
func (e *factsError) Error() string {
	return fmt.Sprintf("merge: %s: %v: %s", e.Analyzer, e.Err, e.Named)
}

// Unwrap is the reason for the refusal.
func (e *factsError) Unwrap() error { return e.Err }

// admissionError is one input report the admission step refuses. Err is
// [errSchemaVersion], [errConformance] or [errOmitted].
type admissionError struct {
	Err error

	// Analyzer is the refused report's analyzer name.
	Analyzer string

	// SchemaVersion is the schema version the refused report names, and
	// Accepted the versions the merge admits.
	SchemaVersion string

	// Result is the refused report's conformance result.
	Result report.Result

	Accepted []string

	// Omitted is how many findings the refused report's totals count as
	// omitted.
	Omitted int
}

// Error names the analyzer and what the refusal reads: for a schema version
// both versions, for a conformance block its result, and for an omission the
// count.
func (e *admissionError) Error() string {
	switch {
	case errors.Is(e.Err, errSchemaVersion):
		return fmt.Sprintf("merge: %s writes schema version %s, and the merge accepts %s",
			e.Analyzer, e.SchemaVersion, strings.Join(e.Accepted, ", "))
	case errors.Is(e.Err, errOmitted):
		return fmt.Sprintf("merge: %s omitted %d findings from its report, and a merge reads every finding an analysis produced",
			e.Analyzer, e.Omitted)
	default:
		return fmt.Sprintf("merge: %s has no conformance pass: its conformance result is %q", e.Analyzer, e.Result)
	}
}

// Unwrap is the reason for the refusal.
func (e *admissionError) Unwrap() error { return e.Err }

// languageKindsError is an input report whose kind is mixed and whose
// language kinds name other languages than the report covers, or one kind for
// every language it covers.
type languageKindsError struct {
	Kinds     map[vocab.Language]report.TargetKind
	Analyzer  string
	Languages []vocab.Language
}

// Error names the analyzer, its languages and the kinds it gives.
func (e *languageKindsError) Error() string {
	return fmt.Sprintf("merge: %s covers %s and names the language kinds %s, and a mixed kind names two kinds, one per language the report covers",
		e.Analyzer, joined(e.Languages), describeKinds(e.Kinds))
}

// Unwrap is [errLanguageKinds].
func (*languageKindsError) Unwrap() error { return errLanguageKinds }

// describeKinds is a target's language kinds as an error message names them.
func describeKinds(kinds map[vocab.Language]report.TargetKind) string {
	if len(kinds) == 0 {
		return "of no language"
	}
	var named []string
	for _, language := range vocab.Languages() {
		if kind, held := kinds[language]; held {
			named = append(named, string(language)+" "+string(kind))
		}
	}
	return strings.Join(named, ", ")
}

// joined is languages as a message lists them.
func joined(languages []vocab.Language) string {
	names := make([]string, len(languages))
	for i, language := range languages {
		names[i] = string(language)
	}
	return strings.Join(names, ", ")
}

// targetError is two input reports naming different targets, a root or an
// identity, where a merged report names the one target every input names.
type targetError struct {
	Analyzers [2]string
	Targets   [2]report.Target
}

// Error names both analyzers and the target each names.
func (e *targetError) Error() string {
	return fmt.Sprintf("merge: %s reports on target %s and %s on target %s, and a merge reads reports of one target",
		e.Analyzers[0], describeTarget(e.Targets[0]), e.Analyzers[1], describeTarget(e.Targets[1]))
}

// Unwrap is [errTarget].
func (*targetError) Unwrap() error { return errTarget }

// describeTarget is a target as an error message names it.
func describeTarget(t report.Target) string {
	return fmt.Sprintf("%q at %q", t.Identity, t.Root)
}

// kindClaimError is two input reports giving one language two kinds, where
// the reports of one target agree on each language's kind.
type kindClaimError struct {
	Analyzers [2]string
	Language  vocab.Language
	Kinds     [2]report.TargetKind
}

// Error names both analyzers, the language and the kind each gives it.
func (e *kindClaimError) Error() string {
	return fmt.Sprintf("merge: %s gives the %s code of the target the kind %s and %s gives it %s, and the reports of one target agree on each language's kind",
		e.Analyzers[0], e.Language, e.Kinds[0], e.Analyzers[1], e.Kinds[1])
}

// Unwrap is [errKindClaims].
func (*kindClaimError) Unwrap() error { return errKindClaims }

// entryError is two input reports that disagree on what one identifier of the
// run names. Err is [errEntryIdentity] when both list the id in one array and
// the entries differ in an identity member, and [errEntryState] when one lists
// it as built or loaded and the other as not built or unavailable.
type entryError struct {
	Err error

	// Analyzers names the two reports, and Arrays the array of each that
	// holds the id, each spelled as the report document names it.
	Analyzers [2]string
	Arrays    [2]string
	ID        string
}

// Error names both reports, the id and the arrays holding it.
func (e *entryError) Error() string {
	if errors.Is(e.Err, errEntryState) {
		return fmt.Sprintf("merge: %s lists %q in %s and %s lists it in %s, and one id of a run is in one state",
			e.Analyzers[0], e.ID, e.Arrays[0], e.Analyzers[1], e.Arrays[1])
	}
	return fmt.Sprintf("merge: %s and %s list different entries under %q in %s, and one id names one entry of a run",
		e.Analyzers[0], e.Analyzers[1], e.ID, e.Arrays[0])
}

// Unwrap is the reason for the refusal.
func (e *entryError) Unwrap() error { return e.Err }

// nameError is two input reports carrying one analyzer name. The name prefixes
// every component id an analyzer mints and stamps every record a merge carries
// from its report, so a merged report cannot tell the two apart, whatever their
// versions and digests.
type nameError struct {
	Name     string
	Versions [2]string
}

// Error names the analyzer and both versions.
func (e *nameError) Error() string {
	return fmt.Sprintf("merge: two input reports carry the analyzer name %s, at versions %s and %s, and a merge reads one report per name",
		e.Name, e.Versions[0], e.Versions[1])
}

// Unwrap is [errAnalyzerName].
func (*nameError) Unwrap() error { return errAnalyzerName }

// admit runs the admission step over inputs in merged_from's order. Each
// report is refused on its own first: its schema version, its conformance
// result, its omitted count, its language kinds. Then the first pair that
// cannot merge is refused: two targets, two kinds of one language, one analyzer
// name, two entries under one id that differ, one id in two states. Every
// refusal is in merged_from's order, and two reports of one name are refused on
// the name before their entries are compared, so the error does not depend on
// the order of the inputs.
func admit(ordered []Input, accepted []string) error {
	var refused []error
	for i := range ordered {
		if err := admitOne(ordered[i].Report, accepted); err != nil {
			refused = append(refused, err)
		} else if err := admitFacts(&ordered[i]); err != nil {
			refused = append(refused, err)
		} else if err := admitLanguages(&ordered[i]); err != nil {
			refused = append(refused, err)
		}
	}
	if len(refused) == 1 {
		return refused[0]
	}
	if refused != nil {
		return errors.Join(refused...)
	}
	held := make([]idEntries, len(ordered))
	for i := range ordered {
		held[i] = entriesOf(ordered[i].Report)
	}
	for i := range ordered {
		for j := i + 1; j < len(ordered); j++ {
			if err := admitPair(&ordered[i], &ordered[j], &held[i], &held[j]); err != nil {
				return err
			}
		}
	}
	return nil
}

// admitOne is the refusal of one report, or nil. A report of a schema version
// the merge does not accept is refused on that alone, because its other
// members are of a shape the merge does not model.
func admitOne(r *report.Report, accepted []string) error {
	switch {
	case !slices.Contains(accepted, r.SchemaVersion):
		return &admissionError{
			Err:           errSchemaVersion,
			Analyzer:      r.Analyzer.Name,
			SchemaVersion: r.SchemaVersion,
			Accepted:      slices.Clone(accepted),
		}
	case r.Analyzer.Conformance.Result != report.ResultPass:
		return &admissionError{Err: errConformance, Analyzer: r.Analyzer.Name, Result: r.Analyzer.Conformance.Result}
	case r.Totals.Omitted != 0:
		return &admissionError{Err: errOmitted, Analyzer: r.Analyzer.Name, Omitted: r.Totals.Omitted}
	case r.Target.Kind == report.TargetKindMixed && !coversItsLanguages(r):
		return &languageKindsError{
			Analyzer:  r.Analyzer.Name,
			Kinds:     r.Target.LanguageKinds,
			Languages: slices.Clone(r.Analyzer.Languages),
		}
	}
	return nil
}

// admitFacts runs rules 8 to 10 over an input's facts document: its analyzer
// and version are the report's, its language one the report covers, and no
// finding it carries names a component or a reference a finding of the
// report names.
func admitFacts(in *Input) error {
	d, r := in.Facts, in.Report
	if d == nil {
		return nil
	}
	if d.Analyzer.Name != r.Analyzer.Name || d.Analyzer.Version != r.Analyzer.Version {
		return &factsError{Err: errFactsAnalyzer, Analyzer: r.Analyzer.Name, Named: d.Analyzer.Name + " " + d.Analyzer.Version}
	}
	if !slices.Contains(r.Analyzer.Languages, d.Language) {
		return &factsError{Err: errFactsLanguage, Analyzer: r.Analyzer.Name, Named: string(d.Language)}
	}
	reported := map[string]bool{}
	for i := range r.Findings {
		reported[r.Findings[i].Component.ID], reported[r.Findings[i].Symbol.Ref] = true, true
	}
	for i := range d.Bindings {
		b := &d.Bindings[i]
		embedded := slices.Clone(b.Carried)
		if b.Finding != nil {
			embedded = append(embedded, *b.Finding)
		}
		for j := range embedded {
			if f := &embedded[j]; reported[f.Component.ID] || reported[f.Symbol.Ref] {
				return &factsError{Err: errFactsFinding, Analyzer: r.Analyzer.Name, Named: f.Component.ID + " " + f.Symbol.Ref}
			}
		}
	}
	return nil
}

// admitLanguages runs rule 11 over an input: every finding the report owns,
// carried, pending on one of its edge evaluations or carried by its facts
// document, and every stale record it carries, by its symbol's scheme, is of
// a language its analyzer.languages names. A narrowing finding's declaration,
// by its reference's scheme, is of its own language, and so is a stale record's
// entry where it names a symbol. An edge side's symbol is a peer endpoint of
// the edge and is not read.
func admitLanguages(in *Input) error {
	r := in.Report
	for _, f := range ownedFindings(in) {
		record := string(f.Code) + " " + f.Symbol.Ref
		if !slices.Contains(r.Analyzer.Languages, f.Language) {
			return &languageError{Err: errFindingLanguage, Analyzer: r.Analyzer.Name, Language: string(f.Language), Record: record}
		}
		if narrowing(f.Code) && schemeOf(f.Symbol.Ref) != string(f.Language) {
			return &languageError{Err: errDeclaration, Analyzer: r.Analyzer.Name, Language: string(f.Language), Record: record}
		}
	}
	for i := range r.StaleSuppressions {
		s := &r.StaleSuppressions[i]
		record := string(s.Entry.Code) + " " + s.Symbol
		scheme := schemeOf(s.Symbol)
		if !slices.Contains(r.Analyzer.Languages, vocab.Language(scheme)) {
			return &languageError{Err: errFindingLanguage, Analyzer: r.Analyzer.Name, Language: scheme, Record: record}
		}
		if s.Entry.Symbol != "" && schemeOf(s.Entry.Symbol) != scheme {
			return &languageError{Err: errDeclaration, Analyzer: r.Analyzer.Name, Language: scheme, Record: record + " " + s.Entry.Symbol}
		}
	}
	return nil
}

// schemeOf is the language a symbol reference names by its scheme.
func schemeOf(ref string) string {
	scheme, _, _ := strings.Cut(ref, "://")
	return scheme
}

// ownedFindings is every finding an input owns: its findings, the pending
// finding of each of its edge evaluations, and every finding its facts
// document carries.
func ownedFindings(in *Input) []*report.Finding {
	r := in.Report
	owned := make([]*report.Finding, 0, len(r.Findings))
	for i := range r.Findings {
		owned = append(owned, &r.Findings[i])
	}
	for i := range r.EdgeEvaluations {
		if f := r.EdgeEvaluations[i].Finding; f != nil {
			owned = append(owned, f)
		}
	}
	if d := in.Facts; d != nil {
		for i := range d.Bindings {
			b := &d.Bindings[i]
			for j := range b.Carried {
				owned = append(owned, &b.Carried[j])
			}
			if b.Finding != nil {
				owned = append(owned, b.Finding)
			}
		}
	}
	return owned
}

// coversItsLanguages reports whether a mixed report's language kinds name
// exactly the languages it covers whose rows take a target kind, and not one
// kind for all of them.
func coversItsLanguages(r *report.Report) bool {
	kinds := r.Target.LanguageKinds
	languages := kindTaking(r.Analyzer.Languages)
	distinct := map[report.TargetKind]bool{}
	for language, kind := range kinds {
		if !slices.Contains(languages, language) {
			return false
		}
		distinct[kind] = true
	}
	for _, language := range languages {
		if _, held := kinds[language]; !held {
			return false
		}
	}
	return len(distinct) > 1
}

// admitPair is the refusal of two reports that cannot merge, or nil.
func admitPair(a, b *Input, aEntries, bEntries *idEntries) error {
	first, second := a.Report, b.Report
	names := [2]string{first.Analyzer.Name, second.Analyzer.Name}
	if first.Target.Root != second.Target.Root || first.Target.Identity != second.Target.Identity {
		return &targetError{Analyzers: names, Targets: [2]report.Target{first.Target, second.Target}}
	}
	for _, language := range kindTaking(first.Analyzer.Languages) {
		if !slices.Contains(second.Analyzer.Languages, language) {
			continue
		}
		if kinds := [2]report.TargetKind{first.Target.KindOf(language), second.Target.KindOf(language)}; kinds[0] != kinds[1] {
			return &kindClaimError{Analyzers: names, Language: language, Kinds: kinds}
		}
	}
	if first.Analyzer.Name == second.Analyzer.Name {
		return &nameError{
			Name:     first.Analyzer.Name,
			Versions: [2]string{first.Analyzer.Version, second.Analyzer.Version},
		}
	}
	return collide(names, aEntries, bEntries)
}

// The id-keyed arrays of a report, as admission indexes them and as a refusal
// names them.
const (
	builtArray = iota
	notBuiltArray
	loadedArray
	unavailableArray
	idArrays
)

var arrayNames = [idArrays]string{
	"configurations", "configurations_not_built", "consumers.loaded", "consumers.unavailable",
}

// pairedArray is, for each id-keyed array, the array holding the same ids in
// the other state.
var pairedArray = [idArrays]int{notBuiltArray, builtArray, unavailableArray, loadedArray}

// idEntries is every entry of a report's id-keyed arrays, by array and then by
// id, each as the compact encoding of its identity members: everything but the
// free text of a configuration's error and a consumer's reason.
type idEntries [idArrays]map[string]string

func entriesOf(r *report.Report) idEntries {
	var held idEntries
	for i := range held {
		held[i] = map[string]string{}
	}
	for i := range r.Configurations {
		held[builtArray][r.Configurations[i].ID] = report.Compact(&r.Configurations[i])
	}
	for i := range r.ConfigurationsNotBuilt {
		dropped := &r.ConfigurationsNotBuilt[i].Configuration
		held[notBuiltArray][dropped.ID] = report.Compact(dropped)
	}
	for i := range r.Consumers.Loaded {
		held[loadedArray][r.Consumers.Loaded[i].ID] = report.Compact(&r.Consumers.Loaded[i])
	}
	for i := range r.Consumers.Unavailable {
		consumer := &r.Consumers.Unavailable[i]
		held[unavailableArray][consumer.ID] = report.Compact(&report.UnavailableConsumer{ID: consumer.ID, Role: consumer.Role})
	}
	return held
}

// collide is the refusal of two reports' id-keyed entries, or nil: an id both
// list in one array under entries whose identity members differ, and then an
// id one lists in an array and the other in the array paired with it. The
// arrays are read in a fixed order and the ids in ascending order, so the
// refusal is the same on every run.
func collide(names [2]string, a, b *idEntries) error {
	for array := range idArrays {
		for _, id := range sortedIDs(a[array]) {
			if other, held := b[array][id]; held && other != a[array][id] {
				return &entryError{
					Err: errEntryIdentity, Analyzers: names, ID: id,
					Arrays: [2]string{arrayNames[array], arrayNames[array]},
				}
			}
		}
	}
	for array := range idArrays {
		paired := pairedArray[array]
		for _, id := range sortedIDs(a[array]) {
			if _, held := b[paired][id]; held {
				return &entryError{
					Err: errEntryState, Analyzers: names, ID: id,
					Arrays: [2]string{arrayNames[array], arrayNames[paired]},
				}
			}
		}
	}
	return nil
}

func sortedIDs(entries map[string]string) []string { return slices.Sorted(maps.Keys(entries)) }

// compareInputs orders two inputs as merged_from orders their entries, by
// analyzer name. Admission refuses two inputs of one name, so the members
// after the name only break the ties between inputs it refuses, and every
// member admission reads breaks one, so the refusal a merge names never depends
// on the order of its inputs.
func compareInputs(a, b Input) int {
	return cmp.Or(
		strings.Compare(a.Report.Analyzer.Name, b.Report.Analyzer.Name),
		strings.Compare(a.Report.Analyzer.Version, b.Report.Analyzer.Version),
		strings.Compare(a.Digest, b.Digest),
		strings.Compare(a.Report.SchemaVersion, b.Report.SchemaVersion),
		strings.Compare(string(a.Report.Analyzer.Conformance.Result), string(b.Report.Analyzer.Conformance.Result)),
		cmp.Compare(a.Report.Totals.Omitted, b.Report.Totals.Omitted),
		strings.Compare(string(a.Report.Target.Kind), string(b.Report.Target.Kind)),
		compareLanguageKinds(a.Report.Target.LanguageKinds, b.Report.Target.LanguageKinds),
		slices.Compare(a.Report.Analyzer.Languages, b.Report.Analyzer.Languages),
		strings.Compare(a.Report.Target.Root, b.Report.Target.Root),
		strings.Compare(a.Report.Target.Identity, b.Report.Target.Identity),
	)
}

// compareLanguageKinds orders two targets' language kinds language by
// language, a language a target names no kind for ordered first.
func compareLanguageKinds(a, b map[vocab.Language]report.TargetKind) int {
	for _, language := range vocab.Languages() {
		if order := strings.Compare(string(a[language]), string(b[language])); order != 0 {
			return order
		}
	}
	return 0
}
