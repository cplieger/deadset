// Package graph is the format every front end writes its language in: the
// record types of contract/graph.schema.json and the builder that checks a
// transfer is complete. contract/grammar/graph.md states what each record means.
package graph

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"unicode/utf8"

	"github.com/cplieger/deadset/v2/internal/report"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// Form is how a string's value is held: well-formed Unicode, UTF-16 code units
// holding a lone surrogate, or raw bytes.
type Form uint8

const (
	// formText is well-formed Unicode, held as UTF-8.
	formText Form = iota
	// FormUTF16 is a JS string with a lone surrogate, held as its UTF-16 code
	// units, big-endian.
	FormUTF16
	// FormBytes is a name that is not UTF-8, held as its bytes.
	FormBytes
)

// Str is one string of the graph with its form, so two inputs that differ in
// form never decode to one key.
type Str struct {
	Value string
	Form  Form
}

// Text is the text form of s.
func Text(s string) Str { return Str{Value: s} }

// Bytes is s as UTF-8 text when it is valid UTF-8 and as raw bytes otherwise.
func Bytes(s string) Str {
	if utf8.ValidString(s) {
		return Text(s)
	}
	return Str{Value: s, Form: FormBytes}
}

func wellFormed(units []uint16) bool {
	for i := 0; i < len(units); i++ {
		switch u := units[i]; {
		case u >= 0xd800 && u < 0xdc00:
			if i+1 == len(units) || units[i+1] < 0xdc00 || units[i+1] >= 0xe000 {
				return false
			}
			i++
		case u >= 0xdc00 && u < 0xe000:
			return false
		}
	}
	return true
}

// Less orders strings by form, then by value bytewise.
func (s Str) Less(o Str) bool {
	if s.Form != o.Form {
		return s.Form < o.Form
	}
	return s.Value < o.Value
}

var errString = errors.New("graph: string form")

func (s Str) valid() error {
	switch s.Form {
	case formText:
		if !utf8.ValidString(s.Value) {
			return fmt.Errorf("%w: text is not valid UTF-8", errString)
		}
	case FormUTF16:
		if len(s.Value)%2 != 0 {
			return fmt.Errorf("%w: utf16 holds an odd number of bytes", errString)
		}
		units := make([]uint16, len(s.Value)/2)
		for i := range units {
			units[i] = uint16(s.Value[2*i])<<8 | uint16(s.Value[2*i+1])
		}
		if wellFormed(units) {
			return fmt.Errorf("%w: utf16 is well-formed and must be sent as text", errString)
		}
	case FormBytes:
		if utf8.ValidString(s.Value) {
			return fmt.Errorf("%w: bytes are valid UTF-8 and must be sent as text", errString)
		}
	default:
		return fmt.Errorf("%w: unknown form %d", errString, s.Form)
	}
	return nil
}

// MarshalJSON writes text as a JSON string and the other forms as
// {"utf16": base64} or {"bytes": base64}.
func (s Str) MarshalJSON() ([]byte, error) {
	if err := s.valid(); err != nil {
		return nil, err
	}
	switch s.Form {
	case FormUTF16:
		return json.Marshal(map[string]string{"utf16": base64.StdEncoding.EncodeToString([]byte(s.Value))})
	case FormBytes:
		return json.Marshal(map[string]string{"bytes": base64.StdEncoding.EncodeToString([]byte(s.Value))})
	default:
		return json.Marshal(s.Value)
	}
}

// UnmarshalJSON reads the three forms and refuses a JSON string that is not
// well-formed, which encoding/json would otherwise rewrite to U+FFFD.
func (s *Str) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		if !utf8.Valid(b) {
			return fmt.Errorf("%w: a JSON string is not valid UTF-8", errString)
		}
		if err := checkSurrogates(b); err != nil {
			return err
		}
		*s = Str{}
		return json.Unmarshal(b, &s.Value)
	}
	var obj map[string]string
	if err := json.Unmarshal(b, &obj); err != nil {
		return fmt.Errorf("%w: %w", errString, err)
	}
	if len(obj) != 1 {
		return fmt.Errorf("%w: an object form holds exactly one of utf16 and bytes", errString)
	}
	for k, v := range obj {
		raw, err := base64.StdEncoding.DecodeString(v)
		if err != nil {
			return fmt.Errorf("%w: %s: %w", errString, k, err)
		}
		switch k {
		case "utf16":
			*s = Str{Value: string(raw), Form: FormUTF16}
		case "bytes":
			*s = Str{Value: string(raw), Form: FormBytes}
		default:
			return fmt.Errorf("%w: unknown form %q", errString, k)
		}
	}
	return s.valid()
}

// checkSurrogates refuses a \u escape of a surrogate that is not a high one
// followed by a low one.
func checkSurrogates(b []byte) error {
	lone := fmt.Errorf("%w: a JSON string holds a lone surrogate; send it as utf16", errString)
	for i := 0; i < len(b); i++ {
		if b[i] != '\\' {
			continue
		}
		r, ok := escapeAt(b, i)
		switch {
		case !ok:
			i++
		case r >= 0xd800 && r < 0xdc00:
			low, ok := escapeAt(b, i+6)
			if !ok || low < 0xdc00 || low >= 0xe000 {
				return lone
			}
			i += 11
		case r >= 0xdc00 && r < 0xe000:
			return lone
		default:
			i += 5
		}
	}
	return nil
}

// escapeAt reads the \uXXXX escape at b[i], if one is there.
func escapeAt(b []byte, i int) (rune, bool) {
	if i+6 > len(b) || b[i] != '\\' || b[i+1] != 'u' {
		return 0, false
	}
	v, err := strconv.ParseUint(string(b[i+2:i+6]), 16, 16)
	return rune(v), err == nil
}

// Name is an index into the fragment's string table.
type Name uint32

// Fact is one reason a node is live.
type Fact string

// The facts, in the order contract/grammar/graph.md lists them.
const (
	FactReached   Fact = "reached"
	FactTest      Fact = "test"
	FactEvaluated Fact = "evaluated"
	factEscaped   Fact = "escaped"
	FactWhole     Fact = "whole"
	FactTestWhole Fact = "test-whole"
	factPassed    Fact = "passed"
	FactUsed      Fact = "used"
	FactGenerated Fact = "generated"
)

// allFacts lists every fact.
var allFacts = []Fact{FactReached, FactTest, FactEvaluated, factEscaped, FactWhole, FactTestWhole, factPassed, FactUsed, FactGenerated}

// Facts is every fact in graph.md's order, the order a reader numbers them in.
func Facts() []Fact { return slices.Clone(allFacts) }

// Tier is how strongly a fact is held, strongest first.
type Tier string

// The tiers, strongest first.
const (
	TierCaller    Tier = "caller"
	TierExemption Tier = "exemption"
	// TierQuestion is what only an answer the analysis does not have could give.
	TierQuestion Tier = "question"
	TierMark     Tier = "mark"
)

// allTiers lists every tier, strongest first.
var allTiers = []Tier{TierCaller, TierExemption, TierQuestion, TierMark}

// Tiers is every tier, strongest first.
func Tiers() []Tier { return slices.Clone(allTiers) }

// EdgeKind is what an edge stands for: an executed reference, a compile-time
// requirement, or two declarations removed in one edit.
type EdgeKind string

// The edge kinds.
const (
	EdgeRuntime  EdgeKind = "runtime"
	EdgeRequires EdgeKind = "requires"
	EdgeTogether EdgeKind = "together"
)

// allEdgeKinds lists every edge kind.
var allEdgeKinds = []EdgeKind{EdgeRuntime, EdgeRequires, EdgeTogether}

// Use is how a reference uses its target.
type Use string

// The uses.
const (
	UseCall          Use = "call"
	UseRead          Use = "read"
	UseWrite         Use = "write"
	UseType          Use = "type"
	UseAssert        Use = "assert"
	UseDiscardResult Use = "discard-result"
	UseOther         Use = "other"
)

// allUses lists every use.
var allUses = []Use{UseCall, UseRead, UseWrite, UseType, UseAssert, UseDiscardResult, UseOther}

// Uses is every use, in graph.md's order.
func Uses() []Use { return slices.Clone(allUses) }

// Role is what an edges-file entry's link is to the entry.
type Role string

// RoleEdgeSide is a link between the two sides of an edges-file entry, which
// the host makes.
const RoleEdgeSide Role = "edge-side"

// Hazard is an edit hazard that vetoes deletable for a node's component.
type Hazard string

// The hazards.
const (
	HazardInitializer    Hazard = "initializer"
	hazardPositional     Hazard = "positional"
	hazardExternalResult Hazard = "external-result"
	hazardSignature      Hazard = "signature"
)

// allHazards lists every hazard.
var allHazards = []Hazard{HazardInitializer, hazardPositional, hazardExternalResult, hazardSignature}

// Hazards is every hazard, in graph.md's order.
func Hazards() []Hazard { return slices.Clone(allHazards) }

// Caller is whether a root's caller is seen or is a library's hypothetical one.
type Caller string

// The callers.
const (
	CallerObserved     Caller = "observed"
	CallerHypothetical Caller = "hypothetical"
)

// allCallers lists every caller.
var allCallers = []Caller{CallerObserved, CallerHypothetical}

// Scope is how far a question or an unread entry reaches.
type Scope string

// The scopes. ScopeNodes names the nodes a question lists.
const (
	ScopeNodes   Scope = "nodes"
	ScopePackage Scope = "package"
	ScopeTarget  Scope = "target"
	ScopeRun     Scope = "run"
)

// Op is one predicate of a candidate's condition.
type Op string

// The predicates of contract/grammar/graph.md "Conditions".
const (
	OpDead             Op = "dead"
	OpTestOnly         Op = "test-only"
	OpNoUse            Op = "no-use"
	OpHasUse           Op = "has-use"
	OpNoOutsideUse     Op = "no-outside-use"
	OpResultsDiscarded Op = "results-discarded"
	OpCallersComplete  Op = "callers-complete"
	OpAlways           Op = "always"
)

// State is what a front end did with one expected reading.
type State string

// The coverage states.
const (
	StateLoaded  State = "loaded"
	StateEmpty   State = "empty"
	StateMissing State = "missing"
	StateFailed  State = "failed"
)

// allStates lists every coverage state.
var allStates = []State{StateLoaded, StateEmpty, StateMissing, StateFailed}

// FragmentKey names one package instance under one reading.
type FragmentKey struct {
	Language Str `json:"language"`
	Package  Str `json:"package"`
	Reading  Str `json:"reading"`
}

// Less orders keys by language, package, then reading.
func (k FragmentKey) Less(o FragmentKey) bool {
	switch {
	case k.Language != o.Language:
		return k.Language.Less(o.Language)
	case k.Package != o.Package:
		return k.Package.Less(o.Package)
	}
	return k.Reading.Less(o.Reading)
}

// Fragment opens a fragment. Its own strings are inline, because the string
// table belongs to the fragment it opens.
type Fragment struct {
	Key FragmentKey `json:"key"`
	// Module is the module the package belongs to, empty for a language
	// with none.
	Module         Str    `json:"module,omitzero"`
	Configurations []Str  `json:"configurations"`
	Inputs         Inputs `json:"inputs"`
}

// Inputs is how a fragment was produced (graph.md "Inputs").
type Inputs struct {
	FrontEnd    Str   `json:"front_end"`
	Conventions Str   `json:"conventions"`
	Rows        []Str `json:"rows"`
	InputsPart
	Reusable bool `json:"reusable"`
}

// InputsPart is the input lists an inputs-part record appends to.
type InputsPart struct {
	Files        []FileDigest `json:"files"`
	Settings     []Setting    `json:"settings"`
	Dependencies []FileDigest `json:"dependencies"`
	Lookups      []Lookup     `json:"lookups"`
}

// FileDigest is a source file, or a consumed dependency by its key, with the
// hex sha256 of its bytes.
type FileDigest struct {
	SHA256 string `json:"sha256"`
	Path   Str    `json:"path"`
}

// Setting is one compiler or resolver setting the reading depended on.
type Setting struct {
	Key   Str `json:"key"`
	Value Str `json:"value"`
}

// Lookup is a directory listing, symlink resolution or failed lookup whose
// outcome could change if a file were added.
type Lookup struct {
	Kind    Str `json:"kind"`
	Path    Str `json:"path"`
	Outcome Str `json:"outcome"`
}

// Span is one source range of a node: byte offsets, and lines and column from 1.
type Span struct {
	Path    Name   `json:"path"`
	Start   uint32 `json:"start"`
	End     uint32 `json:"end"`
	Line    uint32 `json:"line"`
	EndLine uint32 `json:"end_line"`
	Column  uint32 `json:"column"`
}

// Site is a source position: a path, and line and column from 1.
type Site struct {
	Path   Name   `json:"path"`
	Line   uint32 `json:"line"`
	Column uint32 `json:"column"`
}

// Cap is an evidence row that caps a node's confidence at a class.
type Cap struct {
	Class Name `json:"class"`
	Row   Name `json:"row"`
}

// Node is one declaration, file, import binding or dependency.
type Node struct {
	Owner      *uint32  `json:"owner,omitempty"`
	Spans      []Span   `json:"spans"`
	Caps       []Cap    `json:"caps,omitempty"`
	Hazards    []Hazard `json:"hazards,omitempty"`
	Dependents []uint32 `json:"dependents,omitempty"`
	ID         uint32   `json:"id"`
	Ref        Name     `json:"ref"`
	Kind       Name     `json:"kind"`
	Reportable bool     `json:"reportable"`
	Generated  bool     `json:"generated"`
	Test       bool     `json:"test"`
	// TestNamed is whether a test file names the node though that keeps nothing of
	// its kind, such as a TypeScript interface.
	TestNamed bool `json:"test_named,omitempty"`
}

// Remote names a node of another fragment by its public ref.
type Remote struct {
	Language Name `json:"language"`
	Package  Name `json:"package"`
	Reading  Name `json:"reading"`
	Ref      Name `json:"ref"`
}

// Endpoint is one end of an edge: exactly one of a local node and a node of
// another fragment.
type Endpoint struct {
	Node   *uint32 `json:"node,omitempty"`
	Remote *Remote `json:"remote,omitempty"`
}

// Local is the endpoint of the local node id.
func Local(id uint32) Endpoint { return Endpoint{Node: &id} }

// Edge is a reference, requirement or joint deletion.
type Edge struct {
	Site  *Site    `json:"site,omitempty"`
	From  Endpoint `json:"from"`
	To    Endpoint `json:"to"`
	Kind  EdgeKind `json:"kind"`
	Use   Use      `json:"use,omitempty"`
	Tier  Tier     `json:"tier"`
	When  []Fact   `json:"when,omitempty"`
	Gives []Fact   `json:"gives,omitempty"`
	// With is the further declarations that must each be live for the edge to
	// fire.
	With []Endpoint `json:"with,omitempty"`
	// Discards is, for a call whose results are assigned, the indexes of those
	// the blank identifier takes, in increasing order.
	Discards []uint32 `json:"discards,omitempty"`
	Reason   Name     `json:"reason"`
	Test     bool     `json:"test"`
}

// Root gives facts to a node with no caller in the graph.
type Root struct {
	Tier   Tier   `json:"tier"`
	Caller Caller `json:"caller"`
	Gives  []Fact `json:"gives,omitempty"`
	// Use is how the root's caller uses the node, where a loaded consumer
	// references it.
	Use    Use    `json:"use,omitempty"`
	Node   uint32 `json:"node"`
	Reason Name   `json:"reason"`
}

// Detail is one detail of a candidate.
type Detail struct {
	Key   Name `json:"key"`
	Value Name `json:"value"`
}

// Predicate is one conjunct of a candidate's condition.
type Predicate struct {
	// Result is the index of the one result results-discarded reads; nil
	// reads every result.
	Result *uint32 `json:"result,omitempty"`
	Op     Op      `json:"op"`
	Uses   []Use   `json:"uses,omitempty"`
	// Module makes no-outside-use read module scope: no use from another
	// module, and some use from another package of the node's module.
	Module bool `json:"module,omitempty"`
	// References makes a use predicate count references rather than the uses
	// of live code: reference counting, a language's own rule.
	References bool `json:"references,omitempty"`
}

// Subject is a node, or a part of a node: its owner node and the part's span.
type Subject struct {
	Part *Span  `json:"part,omitempty"`
	Node uint32 `json:"node"`
}

// Candidate is one possible finding.
type Candidate struct {
	Subject   Subject     `json:"subject"`
	Details   []Detail    `json:"details,omitempty"`
	Condition []Predicate `json:"condition"`
	Finding   Spelling    `json:"finding"`
	Site      Site        `json:"site"`
	ID        uint32      `json:"id"`
	Code      Name        `json:"code"`
}

// Spelling is what the report shows of a candidate's finding that only its
// front end can spell (graph.md "Findings").
type Spelling struct {
	Parent   *Name `json:"parent,omitempty"`
	Exported *bool `json:"exported,omitempty"`
	// Referenced is, where the sentence differs from Message, the finding's
	// sentence about a subject only dead code or tests reference, and
	// Message the one about a subject nothing references.
	Referenced *Name          `json:"referenced,omitempty"`
	Kind       string         `json:"kind"`
	Details    FindingDetails `json:"details,omitzero"`
	Name       Name           `json:"name"`
	EndLine    uint32         `json:"end_line"`
	Message    Name           `json:"message"`
}

// FindingDetails is the part of a finding's details the front end states.
type FindingDetails struct {
	NameLiteral        *report.Position    `json:"name_literal,omitempty"`
	NarrowerVisibility string              `json:"narrower_visibility,omitzero"`
	ExcludedBy         string              `json:"excluded_by,omitzero"`
	DependencyClass    string              `json:"dependency_class,omitzero"`
	Replacement        string              `json:"replacement,omitzero"`
	Implementations    []report.Positioned `json:"implementations,omitempty"`
	WritePositions     []report.Position   `json:"write_positions,omitempty"`
	RemovesLastUseOf   []string            `json:"removes_last_use_of,omitempty"`
}

// Question is an unanswered semantic question holding what it could reach.
type Question struct {
	Scope  Scope    `json:"scope"`
	Nodes  []uint32 `json:"nodes,omitempty"`
	Site   Site     `json:"site"`
	Reason Name     `json:"reason"`
}

// Unread is an entry the front end did not read; it caps its scope's confidence.
type Unread struct {
	Scope Scope  `json:"scope"`
	Paths []Name `json:"paths"`
	Class Name   `json:"class"`
}

// Mark is an inline suppression directive and what it binds.
type Mark struct {
	// Written names where the directive is written, in a spelling that
	// tells apart two directives a line directive renders at one Record; a
	// front end with no line directives leaves it nil.
	Written    *Name    `json:"written,omitempty"`
	Codes      []Name   `json:"codes"`
	Nodes      []uint32 `json:"nodes,omitempty"`
	Candidates []uint32 `json:"candidates,omitempty"`
	Record     Site     `json:"record"`
	Text       Name     `json:"text"`
	Mechanism  Name     `json:"mechanism"`
	Reason     Name     `json:"reason"`
	Exact      bool     `json:"exact"`
}

// Note is a note the front end attaches to the run.
type Note struct {
	Code Name `json:"code"`
	Path Name `json:"path"`
	Text Name `json:"text"`
}

// ReportItem is one entry of a run section of the report that its front end
// states (graph.md "Report"); exactly one member is set.
type ReportItem struct {
	Target        *ReportTarget                 `json:"target,omitempty"`
	Configuration *report.Configuration         `json:"configuration,omitempty"`
	NotBuilt      *report.ConfigurationNotBuilt `json:"configuration_not_built,omitempty"`
	Loaded        *report.LoadedConsumer        `json:"consumer_loaded,omitempty"`
	Unavailable   *report.UnavailableConsumer   `json:"consumer_unavailable,omitempty"`
	ExcludedByCgo *string                       `json:"excluded_by_cgo,omitempty"`
	TestFileRule  *report.TestFileRule          `json:"test_file_rule,omitempty"`
	TypeErrorSkip *report.TypeErrorSkip         `json:"type_error_skip,omitempty"`
	Note          *report.Note                  `json:"note,omitempty"`
	Question      *report.UnansweredQuestion    `json:"unanswered_question,omitempty"`
	Convention    *report.ConventionApplied     `json:"convention_applied,omitempty"`
	Unmatched     *UnmatchedDeclaration         `json:"unmatched_declaration,omitempty"`
	Evidence      *Evidence                     `json:"evidence,omitempty"`
}

// UnmatchedDeclaration is a configured declaration that named no declaration
// the front end read: the host reports it under DS9006, at the document that
// declared its key.
type UnmatchedDeclaration struct {
	Ref  string    `json:"ref"`
	Name string    `json:"name"`
	Key  vocab.Key `json:"key"`
}

// Evidence is one declaration an exemption class speaks for and what it was found by,
// which a front end states only where its input asks for it.
type Evidence struct {
	Ref   string `json:"ref"`
	Kind  string `json:"kind"`
	Class string `json:"class"`
	// Detail is one clause naming the evidence.
	Detail string `json:"detail"`
	At     Place  `json:"at"`
	// Site is where the evidence is written, nil where the class has no such place.
	Site *Place     `json:"site,omitempty"`
	As   EvidenceAs `json:"as"`
	// While is the public refs the exemption holds only beside: each is live, or the
	// exemption keeps nothing.
	While []string `json:"while,omitempty"`
}

// EvidenceAs is what an exemption does with a declaration.
type EvidenceAs string

// An exemption keeps its declaration, or would but that only a test file writes the
// evidence, which counts as a test reference, or withholds what is found of it.
const (
	EvidenceKept     EvidenceAs = "kept"
	EvidenceTested   EvidenceAs = "tested"
	evidenceWithheld EvidenceAs = "withheld"
)

// allEvidence lists everything an exemption does.
var allEvidence = []EvidenceAs{EvidenceKept, EvidenceTested, evidenceWithheld}

// Place is one place of a file, its path relative to the target root.
type Place struct {
	Path   string `json:"path"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
}

// ReportTarget is what a front end states of the target: the name it
// publishes itself under, and the kind of a language that takes one.
type ReportTarget struct {
	Kind     report.TargetKind `json:"kind,omitzero"`
	Identity string            `json:"identity"`
}

// members is how many members of the item are set.
func (r *ReportItem) members() int {
	n := 0
	for _, set := range []bool{
		r.Target != nil, r.Configuration != nil, r.NotBuilt != nil, r.Loaded != nil, r.Unavailable != nil, r.ExcludedByCgo != nil,
		r.TestFileRule != nil, r.TypeErrorSkip != nil, r.Note != nil, r.Question != nil, r.Convention != nil, r.Unmatched != nil, r.Evidence != nil,
	} {
		if set {
			n++
		}
	}
	return n
}

// Counts is the number of records of each type a fragment holds; the complete
// record carries it.
type Counts struct {
	Names       uint32 `json:"names"`
	InputsParts uint32 `json:"inputs_parts"`
	Nodes       uint32 `json:"nodes"`
	Edges       uint32 `json:"edges"`
	Roots       uint32 `json:"roots"`
	Candidates  uint32 `json:"candidates"`
	Questions   uint32 `json:"questions"`
	Unread      uint32 `json:"unread"`
	Marks       uint32 `json:"marks"`
	Notes       uint32 `json:"notes"`
}

// CoverageEntry is the state of one reading the front end was asked for: a
// target package, or a declared consumer, under one configuration.
type CoverageEntry struct {
	Subject       Str   `json:"subject"`
	Configuration Str   `json:"configuration"`
	State         State `json:"state"`
	Class         Str   `json:"class,omitzero"`
	Paths         []Str `json:"paths,omitempty"`
	Consumer      bool  `json:"consumer,omitzero"`
}
