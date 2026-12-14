// Package findings turns one run's liveness answers into the findings a report
// carries.
//
// One emitter per issue kind returns a draft about each subject of its own kind and
// says why in one sentence; the framework completes every draft with what the
// Contract requires of every finding, refuses one the Contract cannot carry, and
// applies the one confidence stage and the dials. A kind decides which code a
// subject is reported under and never re-decides liveness: the candidate set is the
// sweep's. A kind reads no severity and sets no class.
package findings

import (
	"errors"
	"fmt"
	"go/token"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/config"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/deps"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/exempt"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/facts"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/inventory"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/liveness"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/load"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/resolve"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/roots"
	"github.com/cplieger/deadset/v2/internal/segment"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// language is the language every finding this front end spells is about.
const language = vocab.Go

var (
	// errInput reports a findings pass with nothing to read: no input, or no
	// resolved configuration.
	errInput = errors.New("findings: incomplete input")

	// errEmitter reports a finding an emitter returned that the Contract cannot
	// carry: a message that is not one sentence, a code that is not the
	// emitter's own, a second finding about one declaration, or a finding about
	// a symbol an exemption retained. Each is a defect in an emitter rather than
	// a row of a report, so the pass fails instead of publishing it.
	errEmitter = errors.New("findings: emitter defect")
)

// Position is where a subject is, rendered the way a report carries it: a
// target-relative path with the solidus as separator, a column counting UTF-16
// code units, and the line the subject ends on.
type Position struct {
	Path    string
	Line    int
	Column  int
	EndLine int
}

// positionAt renders the position of one identifier, which begins and ends on the
// one line.
func positionAt(pos token.Position) Position {
	return Position{Path: pos.Filename, Line: pos.Line, Column: pos.Column, EndLine: pos.Line}
}

// Subject is what a finding is about: the reference that survives an edit above
// it, the vocabulary's word for the kind of subject, the name a text line renders,
// and the number of source lines it spans.
//
// Exported is the subject's visibility where a document read back names one, and
// nil where it names none; the findings pass leaves it nil.
type Subject struct {
	Exported  *bool
	Ref       string
	Kind      string
	Name      string
	SizeLines int
}

// positioned is one symbol a finding names beside its subject, with its position.
type positioned struct {
	Ref      string
	Name     string
	Position Position
}

// suppressionEntry is the suppression record a self-check finding reports, in the shape an
// entry of the ignore file and a row of the baseline share. A member is empty
// exactly where the record lacks it, which is what the reason-free and the
// unscoped kinds report.
type suppressionEntry struct {
	Code   vocab.Code // the code the record names, which is not the finding's own
	Symbol string     // the reference the record names, empty where it names none
	Path   string     // the file the record names, empty where it names none
	Reason string     // the reason the record carries, empty where it carries none
}

// Details carries the per-kind members of the Contract's details object. A kind
// sets only its own, and a reporter omits the members the kind left unset.
//
// The field order is the Contract's field order, which is the order a reporter
// writes them in. A kind whose subject is a suppression record sets Entry, which is
// a pointer so that a record carrying nothing but a code is told from a kind that
// reports no record at all.
type Details struct {
	NarrowerVisibility string            // the visibility the references support
	Implementations    []positioned      // the concrete implementations of an interface, empty and not nil where it has none
	WritePositions     []Position        // every position a subject is written at
	NameLiteral        *Position         // the literal spelling the subject's name, or a constant's type's, that lowered its class
	ExcludedBy         string            // the build constraint that excluded a file
	DependencyClass    string            // the section that declares a dependency
	Replacement        string            // the right-hand side of a module directive
	Mechanism          string            // where the suppression a finding reports lives
	Entry              *suppressionEntry // the suppression record a finding reports
	Overlap            []string          // the external rules that report the same kind
	RemovesLastUseOf   []string          // the dependencies whose last use a deletion removes
}

// draft is what an emitter returns about one subject: what its kind decides, and
// the facts of the subject [pass.complete] reads. An emitter sets Symbol.Kind only
// where the subject is a part of a declaration rather than the declaration itself.
type draft struct {
	Code     vocab.Code
	Message  string
	id       inventory.SymbolID // [Finding]'s
	decl     inventory.SymbolID // [Finding]'s
	record   string             // [Finding]'s
	Details  Details
	Symbol   Subject
	Position Position
	written  int // [Finding]'s
	TestOnly bool

	// unseen marks a subject a program the run does not load may name, whatever
	// consumers loaded, which caps its class at possible.
	unseen bool

	// testRead marks a write-only subject only test files read ([pass.capTestUsed]).
	testRead bool

	// blanked marks a constant deleting which replaces its name with `_`
	// ([inventory.BlankedNames]), which the message says.
	blanked bool

	// positional marks a local constant with a live dependent, a positional
	// member whose finding carries the manual fixability where its kind lists it.
	// A declaration of the inventory reads its component's instead.
	positional bool

	local  bool // [Finding]'s
	result int  // [Finding]'s
}

// Finding is one row of a report: the Contract's finding object, field for field,
// as [pass.complete] makes it from a draft.
//
//nolint:govet // fieldalignment: the field order is the Contract's field order
type Finding struct {
	Code       vocab.Code
	Kind       string
	Language   vocab.Language
	Position   Position
	Symbol     Subject
	Class      vocab.Class
	Confidence vocab.Class

	TestOnly       bool
	Configurations []string
	Message        string
	Details        Details

	// id is the declaration of the inventory the finding is about, and is empty on
	// a finding about anything else: a part of a declaration and a row of a
	// document are no declaration of the inventory, so neither carries one. It is
	// what the framework reads the sweep's answers about a declaration by, because
	// a report's own symbol reference is not one: a blank declaration shares the
	// reference of its container.
	id inventory.SymbolID

	// decl is the declaration of the inventory a part is of, the one the walk read the
	// part in, and is empty on any other finding. The part's reference does not name
	// it alone: every init function of a package shares one.
	decl inventory.SymbolID

	// written is the byte of decl's file a part's token is written at ([partKey]).
	written int

	// record is where a row's suppression record is written ([core.Site.Written]),
	// which tells apart two records a line directive renders at one site.
	record string

	// shared is the confidence the finding gives its component's cap and the dials:
	// its own, but for the possible [pass.capTestUsed] lowers it to alone.
	shared vocab.Class

	// local marks a finding about a declaration a function body makes, which the
	// inventory does not hold: the enclosing declaration's reference names it, as it
	// names a part, and reference counting inside the body decided it.
	local bool

	// result is one more than the index of the result an unused-result finding
	// is about, and zero on any other finding.
	result int
}

// shape is the shape of one finding's subject, a local declaration being shaped
// as the part of the enclosing declaration its reference makes it.
func (f *Finding) shape() shape {
	if f.local {
		return shapePart
	}
	return shapeOf(f.Symbol.Kind)
}

// DeclarationRef is the reference of the declaration a finding's subject is or is a
// part of. A parameter has a reference of its own, under its holder's.
func (f *Finding) DeclarationRef() string {
	if f.Symbol.Kind != parameterSubject {
		return f.Symbol.Ref
	}
	holder, _ := inventory.ParameterHolder(f.Symbol.Ref)
	return holder
}

// Consumers is what the run knows about the target's consumers: the ones the scope
// declared, the ones that loaded, and whether the configuration declares the set
// complete.
type Consumers struct {
	Declared []string
	Loaded   []string
	Complete bool
}

// Configured is one build configuration's load, with the declarations enumerated
// from it and the resolver over them, for a kind that reads syntax or types.
type Configured struct {
	Result  *load.Result
	Resolve *resolve.Resolver
	Facts   *facts.Index
	Symbols []inventory.Symbol
}

// ModuleFile is the module file of one unit of the target.
type ModuleFile struct {
	Dir  string // the unit's root, absolute
	Path string // the module path the file declares
	File deps.File
}

// Input is what every kind reads. A findings pass runs on one goroutine.
type Input struct {
	// Config is the resolved configuration, which decides which kinds report and
	// how loudly.
	Config *config.Config

	// Merged is the matrix inventory.
	Merged *liveness.Merged

	// Refs is the reference of every symbol of the inventory.
	Refs map[inventory.SymbolID]string

	// Exempt is every exemption the sweep was given, which is not what the sweep
	// held back: an exemption on a declaration no relation found dead is here and
	// is absent from Sweep.Retained, because nothing held that declaration back.
	//
	// A kind whose subject is a LIVE declaration reads it, because an exemption
	// is a use no reference names: a class fires where a mechanism the analysis
	// cannot see reaches the declaration, and for a variable or a field that use
	// is a read of its value.
	Exempt []exempt.Exemption

	// TestEvidence is the exemption evidence a test file carries, which a
	// production mode leaves out of Exempt. A conversion or a satisfaction a test
	// makes still fixes the signature it reaches, so the intra-function kinds read
	// it beside Exempt.
	TestEvidence []exempt.Exemption

	// Filled is every field the encoding-reflection class keeps only at the class
	// possible and nothing retains ([pass.capFilled]).
	Filled map[inventory.SymbolID]bool

	// Arriving is every enumerated member whose type's values may arise other
	// than by a member's name, a decoder's or outside code's among them, which the
	// finding about an unused member says.
	Arriving map[inventory.SymbolID]bool

	// RetainedLocals is where each constant a function body declares that an
	// exemption class retains is declared, with the class ([pass.localsOf]).
	RetainedLocals map[inventory.Offset]string

	// Generated reports whether one target-relative path is a generated file.
	Generated func(path string) bool

	// TypeErrorSkips is every declaration a type error skipped, about which
	// nothing is reported.
	TypeErrorSkips []roots.TypeErrorSkip

	// Root is the target root, which every position a kind reports is relative
	// to.
	Root string

	// Modules is every module file of the target as the toolchain reports it,
	// in unit order, which is what the dependency kinds read.
	Modules []ModuleFile

	// Matrix is the configuration identifiers in matrix order, and Per reads each
	// configuration's load in the same order.
	Matrix []string
	Per    Loads

	// Consumers is what the run knows about the target's consumers.
	Consumers Consumers

	// Mode is the run's reference mode, which a kind that counts reads needs and a
	// swept graph does not carry: under a production mode a read from a test file is
	// no read. It is the run's, not a constant, so no kind assumes it.
	Mode facts.Mode
}

// Emitter is one kind's rule: it returns the drafts of its own code.
type Emitter func(in *pass) ([]draft, error)

// Emitters is every kind whose findings the pass states as facts, mapped to its
// rule: the part codes, whose candidates the graph sends per part, and the
// artifact codes, whose subjects the graph sends as dead nodes. The core decides
// every other code.
var Emitters = map[vocab.Code]Emitter{
	vocab.FileNeverBuilt:        fileNeverBuilt,
	vocab.UnusedDependency:      unusedDependency,
	vocab.UnusedModuleDirective: unusedReplace,
	vocab.UnusedParameter:       unusedParameter,
	vocab.UnusedReceiver:        unusedReceiver,
	vocab.UnusedResult:          unusedResult,
	vocab.UnreachableStatement:  unreachableStatement,
	vocab.DeadStore:             deadStore,
	vocab.UnreachableCase:       unreachableCase,
}

// Result is what the graph the Go front end sends reads of one findings pass
// over the facts ([Facts]).
type Result struct {
	// Spellings is how each finding a declaration may be reported under
	// reads, by declaration and code, whatever its fate.
	Spellings map[inventory.SymbolID]map[vocab.Code]Spelling

	// Shapes is every declaration's [Shape].
	Shapes map[inventory.SymbolID]Shape

	// Discarded is every call that drops every result, and Dropped the
	// indexes of the results each call that reads its callee's others drops,
	// by its callee's rendered position ([SiteKey]), which the graph's call
	// edges read.
	Discarded map[string]bool
	Dropped   map[string][]uint32

	// Unimported is every file of a package no import, root or main reaches,
	// which falls when no declaration of its package is live (DS1602).
	Unimported map[inventory.SymbolID]bool

	// LastUses is, per declaration, the dependency modules whose last use in
	// the target it writes, which a deletion of it removes.
	LastUses map[inventory.SymbolID][]string

	// Parts is every part finding, and Artifacts every finding about a file
	// no configuration builds, a requirement or a directive, which the graph
	// sends as candidates and dead nodes.
	Parts     []Finding
	Artifacts []Finding

	// Locals is every constant and type a walked function body declares,
	// which the graph sends as nodes of their own.
	Locals []Local
}

// words is the reader's word for each kind of declaration, which a message spells
// out where the vocabulary hyphenates it.
var words = map[inventory.SymbolKind]string{
	inventory.KindFunc:            "function",
	inventory.KindMethod:          "method",
	inventory.KindType:            "type",
	inventory.KindInterface:       "interface",
	inventory.KindInterfaceMethod: "interface method",
	inventory.KindField:           "field",
	inventory.KindConst:           "constant",
	inventory.KindVar:             "variable",
	inventory.KindTypeParam:       "type parameter",
}

// symbolKinds maps a declaration's kind onto the Contract's subject vocabulary. A
// package is absent because the vocabulary has no word for one and nothing reports
// a package as a subject.
var symbolKinds = map[inventory.SymbolKind]string{
	inventory.KindFunc:            "function",
	inventory.KindMethod:          "method",
	inventory.KindType:            "type",
	inventory.KindInterface:       "interface",
	inventory.KindInterfaceMethod: "interface-method",
	inventory.KindField:           "field",
	inventory.KindConst:           "constant",
	inventory.KindVar:             "variable",
	inventory.KindTypeParam:       "type-parameter",
	inventory.KindFile:            fileSubject,
}

// vocabularyKinds is the vocabulary the framework runs the emitters in the order of.
// It is a variable so that a test can put a kind with a ceiling below certain in
// front of the framework: every shipped kind declares certain, so the arm that caps
// a finding's confidence is otherwise unreachable.
var vocabularyKinds = vocab.Kinds

// Facts is what the graph the Go front end sends reads of one run, from the
// facts alone: every declaration's shape and spellings, every part and
// artifact finding, the local declarations and the discarded results. It
// reads no sweep.
func Facts(in *Input) (Result, error) {
	if in == nil || in.Config == nil {
		return Result{}, fmt.Errorf("%w: no resolved configuration", errInput)
	}
	a, err := newPass(in)
	if err != nil {
		return Result{}, err
	}
	var kinds []vocab.Kind
	rows := vocabularyKinds()
	for i := range rows {
		if Emitters[rows[i].Code] != nil {
			kinds = append(kinds, rows[i])
		}
	}
	found, err := a.phase(kinds, Emitters)
	if err != nil {
		return Result{}, err
	}
	result := Result{
		Shapes: a.shapes(), Parts: partsOf(found), Discarded: a.intra.discarded, Dropped: a.intra.dropped, Locals: a.intra.locals,
		Unimported: a.unimportedFiles(), Artifacts: artifactsOf(found), LastUses: a.artifacts.last,
	}
	result.Spellings = a.spellings(result.Shapes, result.Unimported)
	return result, nil
}

// phase runs the emitters of the published kinds in the vocabulary's order, over
// every kind of the language this front end has an emitter for, and returns the
// findings, leaving out those a type error skips ([pass.skips]).
func (in *pass) phase(published []vocab.Kind, emitters map[vocab.Code]Emitter) ([]Finding, error) {
	var findings []Finding
	reported := make(map[string]string)
	for i := range published {
		row := &published[i]
		emit, runs := emitters[row.Code]
		if !runs || !row.AppliesTo(vocab.Go) {
			continue
		}
		produced, err := in.runKind(emit, row, reported)
		if err != nil {
			return nil, err
		}
		findings = append(findings, produced...)
	}
	return findings, nil
}

// runKind runs one kind's emitter and completes every draft it returned, in the
// order the emitter returned them, dropping each a type error skips.
func (in *pass) runKind(emit Emitter, row *vocab.Kind, reported map[string]string) ([]Finding, error) {
	produced, err := emit(in)
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", errEmitter, row.Code, err)
	}
	completed := make([]Finding, 0, len(produced))
	for i := range produced {
		found := in.complete(&produced[i], row)
		if refused := in.resolve(&found, row.Code, reported); refused != nil {
			return nil, refused
		}
		if !in.skips(&found) {
			completed = append(completed, found)
		}
	}
	return completed, nil
}

// shape is what one finding carries, which the Contract decides by the kind of the
// subject: a declaration of the inventory, a part of a declaration, or a row of a
// document.
type shape uint8

const (
	// shapeDeclaration is a symbol of the inventory, which the sweep judged, so the
	// finding carries the liveness relation that decided it, the reachability class
	// its visibility gives it, the dead component it falls with and the
	// configurations it holds under.
	shapeDeclaration shape = iota

	// shapePart is a part of a declaration: a parameter, a receiver, a result, a
	// statement, a case or a store. The declaration stays and the part is the
	// subject, so no relation over declarations answers for it.
	shapePart

	// shapeRow is a row of a document: a file no configuration compiled, a
	// suppression record, a configured root. The analysis enumerates no
	// declaration for it at all, and no suppression record binds to it.
	shapeRow

	// shapeDependency is a row of a document a suppression record binds to by its
	// reference and path: a requirement or a directive of the module file. It is a
	// row in every other respect.
	shapeDependency
)

// shapes is the shape a finding takes for each subject the vocabulary names: an
// import binding is a part of its file, a file and a record are rows.
var shapes = map[vocab.Subject]shape{
	vocab.SubjectDeclaration: shapeDeclaration,
	vocab.SubjectBinding:     shapePart,
	vocab.SubjectPart:        shapePart,
	vocab.SubjectDependency:  shapeDependency,
	vocab.SubjectFile:        shapeRow,
	vocab.SubjectRecord:      shapeRow,
}

// aboutRow reports whether one finding's subject is a row of any document, a
// dependency row included.
func aboutRow(found *Finding) bool {
	held := shapeOf(found.Symbol.Kind)
	return held == shapeRow || held == shapeDependency
}

// shapeOf is the shape of a finding about one kind of subject.
func shapeOf(subjectKind string) shape {
	subject, _ := vocab.SubjectOf(subjectKind)
	return shapes[subject]
}

// key is one finding's identity, and two findings of one key is a defect: a part's
// is its [partKey], a declaration's its identifier, and anything else's the rendered
// position of the thing it names. A row of a document adds where its record is
// written, the rule it breaks and the record (reference and code): an entry lacking
// both its reason and its path is one finding per rule at one position, a
// reasonless directive one per code, two directives a line directive renders at one
// site are two, and every unmatched configured root renders at its document's first
// position.
func key(found *Finding) string {
	switch {
	case found.decl != "":
		return string(found.decl) + "@" + strconv.Itoa(found.written)
	case found.id != "":
		return string(found.id)
	}
	at := found.Position.Path + ":" + strconv.Itoa(found.Position.Line) +
		":" + strconv.Itoa(found.Position.Column)
	if !aboutRow(found) {
		return at
	}
	record := at + "@" + found.record + " " + string(found.Code) + " " + found.Symbol.Ref
	if found.Details.Entry != nil {
		record += " " + string(found.Details.Entry.Code)
	}
	return record
}

// resolve identifies one finding and refuses what the Contract cannot carry: a code
// that is not the emitter's own, a message that is not one sentence a consumer can
// extend, a second finding of one [key], which is two kinds disagreeing about which
// reports the subject when each kind's precedence should settle it, and a subject
// the inventory cannot answer for ([pass.admit]).
func (in *pass) resolve(found *Finding, code vocab.Code, reported map[string]string) error {
	if found.Code != code {
		return fmt.Errorf("%w: the %s emitter returned a %s finding", errEmitter, code, found.Code)
	}
	if err := checkMessage(found); err != nil {
		return err
	}
	at := key(found)
	if first, twice := reported[at]; twice {
		return fmt.Errorf("%w: %s reports %s at %s, which %s already reports",
			errEmitter, found.Code, found.Symbol.Ref, at, first)
	}
	if err := in.admit(found); err != nil {
		return err
	}
	reported[at] = string(found.Code)
	return nil
}

// admit refuses a finding whose subject the inventory cannot answer for, by shape: a
// declaration it does not hold, a part of a declaration it
// does not hold, and a row naming no record, whose position names only the document.
// A part answers to no exemption: one over its declaration is no claim about it.
func (in *pass) admit(found *Finding) error {
	switch found.shape() {
	case shapeRow, shapeDependency:
		if found.Symbol.Ref == "" {
			return fmt.Errorf("%w: %s reports a %s and names no reference",
				errEmitter, found.Code, found.Symbol.Kind)
		}
	case shapePart:
		if in.byRef[found.DeclarationRef()] == "" {
			return fmt.Errorf("%w: %s reports a %s of %q, which names no declaration of the inventory",
				errEmitter, found.Code, found.Symbol.Kind, found.Symbol.Ref)
		}
	default:
		if found.id == "" {
			return fmt.Errorf("%w: %s names no declaration of the inventory: %q",
				errEmitter, found.Code, found.Symbol.Ref)
		}
	}
	return nil
}

// checkMessage refuses a message a text line, a SARIF result and an annotation
// cannot carry: an empty one, one that does not name its subject, which an
// annotation or a SARIF result shows with no other name, one holding a line break,
// and one ending in a full stop, which is what lets a consumer append a clause to
// the same sentence. It refuses a name holding a line break or a colon and a space
// too, which [pass.spelled] has spelled away for every kind.
func checkMessage(found *Finding) error {
	switch {
	case displayText(found.Symbol.Name) != found.Symbol.Name:
		return fmt.Errorf("%w: %s names %q, which holds a line break or a colon and a space",
			errEmitter, found.Code, found.Symbol.Name)
	case found.Message == "":
		return fmt.Errorf("%w: %s reports %s with no message",
			errEmitter, found.Code, found.Symbol.Ref)
	case !namesSubject(found.Message, found.Symbol.Name):
		return fmt.Errorf("%w: %s does not name %q in its message: %q",
			errEmitter, found.Code, found.Symbol.Name, found.Message)
	case strings.ContainsAny(found.Message, "\r\n"):
		return fmt.Errorf("%w: %s holds a line break in its message: %q",
			errEmitter, found.Code, found.Message)
	case strings.HasSuffix(found.Message, "."):
		return fmt.Errorf("%w: %s ends its message in a full stop: %q",
			errEmitter, found.Code, found.Message)
	}
	return nil
}

// lineBreak and colonSpaces are what [displayText] respells.
var (
	lineBreak   = regexp.MustCompile(`\s*[\r\n]\s*`)
	colonSpaces = regexp.MustCompile(`: +`)
)

// DisplayName is a declaration's name as a finding spells it. A file's name is
// spelled as a source-path segment (symbol-ref.md, Path segments): every byte the
// segment does not keep, `%` and whitespace among them, is `%` and two hexadecimal
// digits, so two files never share a spelling and none holds a line break or a
// colon and a space. Any other name is source text, spelled by [displayText].
func DisplayName(kind inventory.SymbolKind, name string) string {
	if kind == inventory.KindFile {
		return segment.Spell(segment.SourcePath, name)
	}
	return displayText(name)
}

// displayText is source text as a text line can carry it: a line break and the
// blanks around it as one space, and no space after a colon, because a text line
// ends the name at a colon and a space (finding.schema.json, symbol.name).
func displayText(text string) string {
	return colonSpaces.ReplaceAllString(lineBreak.ReplaceAllString(text, " "), ":")
}

// namesSubject reports whether message holds name as a subject phrase does: a whole
// token, inside no longer identifier and selected from nothing, after no article,
// since a name the sentence's own nouns spell, as "the target", names nothing. A
// message opens with a word for its subject's kind, never its name, so an article
// opening it is the article whatever the subject is called.
func namesSubject(message, name string) bool {
	for from := 0; from <= len(message); from++ {
		at := strings.Index(message[from:], name)
		if at < 0 {
			return false
		}
		at += from
		before, _ := utf8.DecodeLastRuneInString(message[:at])
		after, _ := utf8.DecodeRuneInString(message[at+len(name):])
		opening := at == 0 && after == ' ' && slices.Contains([]string{"a", "an", "the"}, name)
		if !identifierRune(before) && before != '.' && !identifierRune(after) && !afterArticle(message[:at]) && !opening {
			return true
		}
		from = at
	}
	return false
}

func identifierRune(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// afterArticle reports whether text ends in an article and the space after it.
func afterArticle(text string) bool {
	for _, article := range [...]string{"a ", "an ", "the "} {
		if rest, ends := strings.CutSuffix(text, article); ends {
			if last, _ := utf8.DecodeLastRuneInString(rest); !identifierRune(last) {
				return true
			}
		}
	}
	return false
}

// spelled is the draft's subject and message as a finding carries them: the
// inventory's word for the declaration where the emitter left the kind empty,
// and the name, wherever the message holds it, as [DisplayName] spells it. Every
// kind's finding passes through here, so no emitter spells a name itself and the
// message names the subject as its name field does.
func (in *pass) spelled(d *draft) (subject Subject, message string) {
	subject = d.Symbol
	if subject.Kind == "" {
		subject.Kind = symbolKinds[in.kindOf(d.id)]
	}
	message = d.Message
	kind := in.kindOf(d.id)
	if subject.Kind == fileSubject {
		kind = inventory.KindFile // a file no configuration builds is in no inventory
	}
	if name := DisplayName(kind, subject.Name); name != subject.Name {
		message = strings.ReplaceAll(message, subject.Name, name)
		subject.Name = name
	}
	return subject, message
}

// complete makes the finding of one draft, filling everything the Contract requires
// of a finding whatever its kind, so no emitter decides any of it. A declaration
// carries the relation that decided it (none where the sweep judged it live or the
// kind holds its subject live) and its dead component; a part or a document row
// carries no relation and a component of its own. A finding in a generated file
// carries no fixability. One about a declaration of a held component, or about a
// local constant with a live dependent, carries the manual one where its kind
// lists it, and one deleting a constant that leaves `_` says so.
func (in *pass) complete(d *draft, row *vocab.Kind) Finding {
	found := Finding{
		Code:     d.Code,
		Kind:     row.Name,
		Language: language,
		Position: d.Position,
		TestOnly: d.TestOnly,
		Details:  d.Details,
		id:       d.id,
		decl:     d.decl,
		written:  d.written,
		record:   d.record,
		local:    d.local,
		result:   d.result,
	}
	found.Symbol, found.Message = in.spelled(d)
	if d.blanked && !row.HoldsLive {
		found.Message += blankedHint
	}
	in.classify(&found, d, row)
	found.Configurations = in.configurationsOf(&found)
	found.Details.Overlap = row.Overlap[vocab.Go]
	return found
}

// configurationsOf names the build configurations one finding holds under, by the
// shape of its subject: a declaration's candidate's, or where the sweep judged it
// live every one it exists in; a part's declaration's; and for a row every
// configuration of the matrix, since a document is read once and a row is reported
// only where every configuration agrees.
func (in *pass) configurationsOf(found *Finding) []string {
	var id inventory.SymbolID
	switch found.shape() {
	case shapeRow, shapeDependency:
		return append(make([]string, 0, len(in.Matrix)), in.Matrix...)
	case shapePart:
		id = found.decl
	default:
		id = found.id
	}
	set := inventory.ConfigSet(0)
	if symbol := in.symbols[id]; symbol != nil {
		set = symbol.Configs
	}
	named := make([]string, 0, len(in.Matrix))
	for _, at := range set.Indexes() {
		if at < len(in.Matrix) {
			named = append(named, in.Matrix[at])
		}
	}
	return named
}

// finding starts the draft about one declaration of the inventory, named by its
// identifier, and answers false for an identifier the inventory does not hold, so a
// kind that reports one reports nothing. A part or a row is started by [findingAt],
// by position, since the inventory holds no declaration for either.
func (in *pass) finding(id inventory.SymbolID, code vocab.Code, message string) (draft, bool) {
	symbol := in.symbol(id)
	if symbol == nil {
		return draft{}, false
	}
	position := Position{
		Path:    symbol.Pos.Filename,
		Line:    symbol.Pos.Line,
		Column:  symbol.Pos.Column,
		EndLine: max(symbol.Pos.Line, symbol.EndLine),
	}
	return draft{
		Code:     code,
		Position: position,
		Symbol: Subject{
			Ref:       symbol.Ref,
			Name:      symbol.Name,
			SizeLines: position.EndLine - position.Line + 1,
		},
		Message: message,
		id:      id,
		blanked: symbol.Blanked,
	}, true
}

// blankedHint is what a message about a constant deleting which replaces its
// name with `_` adds: the edit that keeps every later constant's value. A
// group deleted whole needs no blank name, so the edit is the one alone.
const blankedHint = "; to delete it alone, replace the name with _, since the next specification repeats its list"

// findingAt starts a finding about something the inventory holds no declaration for:
// a part of a declaration, whose subject names that declaration by reference, and a
// row of a document, whose subject names the record it reports. The position is the
// subject's own, which is what identifies the finding, and the framework fills
// everything else.
func findingAt(code vocab.Code, subject Subject, at Position, message string) draft {
	return draft{
		Code:     code,
		Position: at,
		Symbol:   subject,
		Message:  message,
	}
}

// named is how a message names one declaration ([namedSymbol]).
func (in *pass) named(id inventory.SymbolID) string {
	if symbol := in.symbol(id); symbol != nil {
		return namedSymbol(symbol)
	}
	return in.word(id)
}

// namedSymbol is how a message names one declaration, its subject or the one a part
// belongs to: the reader's word for its kind and its name.
func namedSymbol(symbol *inventory.Symbol) string {
	word, held := words[symbol.Kind]
	if !held {
		word = symbol.Kind.String()
	}
	return word + " " + DisplayName(symbol.Kind, symbol.Name)
}

// word is the reader's word for the kind of one declaration, and the vocabulary's
// own spelling for a kind no message has a word for.
func (in *pass) word(id inventory.SymbolID) string {
	kind := in.kindOf(id)
	if word, held := words[kind]; held {
		return word
	}
	return kind.String()
}

// kindOf is the kind of one declaration of the inventory.
func (in *pass) kindOf(id inventory.SymbolID) inventory.SymbolKind {
	if symbol := in.symbols[id]; symbol != nil {
		return symbol.Kind
	}
	return inventory.KindPackage
}
