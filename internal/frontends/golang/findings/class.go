package findings

import (
	"path"
	"slices"
	"strings"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/inventory"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/load"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/scope"
	"github.com/cplieger/deadset/v2/internal/report"
)

// mainPackageName is the name of a package nothing can import.
const mainPackageName = "main"

// unseen reports whether code the run does not analyze may name one
// declaration, which its `unseen` cap row tells the core: unread code beside it
// or a command every configuration declaring it leaves unread, an importable
// package of an application no build links in a run declaring no consumer, for a
// file, a module or code the run does not analyze that may import its package, and,
// for an exported production declaration that is no type parameter, a left-out
// package it reaches, a dropped module that may name it through what the
// published API does not hide, or the consumers a library run leaves undeclared.
func (in *pass) unseen(symbol *inventory.Symbol) bool {
	switch {
	case symbol.Kind == inventory.KindFile:
		return in.unanalysedImports(symbol)
	case in.unreadBeside(symbol), in.unlinkedApplicationPackage(symbol):
		return true
	case !symbol.Exported, in.typeParameterSubject(symbol), symbol.InTestFile:
		return false
	case in.leftOutReaches(symbol):
		return true
	case in.hiddenMember(symbol):
		return false
	}
	return in.unanalysedReaches(symbol) || in.surface(symbol)
}

// surface reports whether one declaration is on a library's published surface
// in a run that declares no consumer, so every consumer is unread: an export of
// an importable package that is no member the published API hides. The surface
// is wider than what a published-api root names, a member of an unexported type
// the API reaches and a concrete type's method included, and the core gives a
// node only a hypothetical root names G3's class. A Go run fails where a
// declared consumer does not load, so with one declared every consumer is read.
func (in *pass) surface(symbol *inventory.Symbol) bool {
	return len(in.Consumers.Declared) == 0 && in.publishedAPI(symbol)
}

// unreadBeside reports whether code the analysis does not read may name one
// symbol: code in its directory it does not see, or a command every configuration
// declaring it leaves unread.
func (in *pass) unreadBeside(symbol *inventory.Symbol) bool {
	return in.obscured[path.Dir(symbol.File)] || in.unlistedOnly(symbol)
}

// unlistedOnly reports whether every configuration declaring one symbol leaves a
// command unread ([load.Result.Unlisted]): such a command may name it, and no load
// that declares it reads what the command names ([matrix.1]).
func (in *pass) unlistedOnly(symbol *inventory.Symbol) bool {
	declaring := symbol.Configs
	if declaring == 0 {
		declaring = in.configurations
	}
	return in.unlisted != 0 && declaring&^in.unlisted == 0
}

// leftOutReaches reports whether a package the run leaves out may name one
// declaration: an export of a target package it reaches ([load.Result.LeftOut]).
// Every kind that decides from the references or callers it sees reads it,
// through the class, the narrowing kinds' closed world or the unused-result kind's
// unknown callers; TestEveryKindAnswersForTheCallersOfALeftOutPackage holds each
// kind to one.
func (in *pass) leftOutReaches(symbol *inventory.Symbol) bool {
	return symbol.Exported && !symbol.InTestFile && in.leftOutReached[in.packageOf(symbol)]
}

// Unseen is every production declaration of the inventory code the run
// does not analyze may name, and every file such code may import the package of
// ([pass.unseen]).
func Unseen(in *Input) (map[inventory.SymbolID]bool, error) {
	a, err := classesOf(in)
	if err != nil {
		return nil, err
	}
	unseen := make(map[inventory.SymbolID]bool)
	for i := range in.Merged.Symbols {
		symbol := &in.Merged.Symbols[i]
		if symbol.Kind != inventory.KindPackage && !symbol.InTestFile && !symbol.TestSupport && a.unseen(symbol) {
			unseen[symbol.ID] = true
		}
	}
	return unseen, nil
}

// unlinkedApplicationPackage reports whether an importable package of an
// application that no build links declares one symbol, in a run that declares no
// consumer: outside programs may import it, so every declaration of it is possible.
func (in *pass) unlinkedApplicationPackage(symbol *inventory.Symbol) bool {
	if in.Config == nil || in.Config.Target.Kind != report.TargetKindApplication ||
		len(in.Consumers.Declared) > 0 || symbol.InTestFile || !in.importable(symbol) {
		return false
	}
	return in.unlinked[in.packageOf(symbol)]
}

// unanalysedReaches reports whether a module the run did not analyze may name one
// declaration: an export of a production file of a package such a module may
// import ([pass.unanalysedImporters]) that the exports it may import do not hide
// from it ([pass.hiddenFrom]). Every kind that decides from the references or
// callers it sees reads it beside [pass.leftOutReaches].
func (in *pass) unanalysedReaches(symbol *inventory.Symbol) bool {
	if !symbol.Exported || symbol.InTestFile {
		return false
	}
	return slices.ContainsFunc(in.unanalysedImporters(symbol), func(from load.Importer) bool {
		return !in.hiddenFrom(symbol, in.exposedTo[from])
	})
}

// unanalysedImports reports whether a module the run did not analyze may import
// the package declaring one symbol ([pass.unanalysedImporters]).
func (in *pass) unanalysedImports(symbol *inventory.Symbol) bool {
	return len(in.unanalysedImporters(symbol)) > 0
}

// unanalysedImporters is every importer the run did not analyze that may import
// the package declaring one symbol: each module the innermost unit holding it
// reads from [load.Unit.Unanalysed], and the code the analysis does not see in
// each other package directory ([pass.obscuredElsewhere]), that Go's import rules
// let import it ([load.ImportableFrom]), internal packages included.
func (in *pass) unanalysedImporters(symbol *inventory.Symbol) []load.Importer {
	depth, modules := -1, []string(nil)
	for unit, importers := range in.unanalysed {
		length := len(unit)
		if unit == "." {
			length = 0
		} else if _, below := scope.UnderName(unit, symbol.File); !below || symbol.File == unit {
			continue
		}
		if length > depth {
			depth, modules = length, importers
		}
	}
	candidates := in.obscuredElsewhere(path.Dir(symbol.File))
	for _, module := range modules {
		candidates = append(candidates, load.Importer{Path: module})
	}
	closed := in.unimportable(symbol)
	var importers []load.Importer
	for _, from := range candidates {
		if load.ImportableFrom(symbol.PkgPath, from, closed) && !slices.Contains(importers, from) {
			importers = append(importers, from)
		}
	}
	return importers
}

// obscuredElsewhere is the importer of the code the analysis does not see in
// each package directory other than the target-relative dir: it may import that
// directory's package, which code of the package itself cannot.
func (in *pass) obscuredElsewhere(dir string) []load.Importer {
	var importers []load.Importer
	for _, obscured := range in.obscuredFrom {
		if obscured.outside || !scope.SameName(obscured.dir, dir) {
			importers = append(importers, obscured.from)
		}
	}
	return importers
}

// publishedAPI reports whether one declaration is published API of a library: an
// exported production declaration of a package outside programs can import.
func (in *pass) publishedAPI(symbol *inventory.Symbol) bool {
	return in.Config != nil && in.Config.Target.Kind == report.TargetKindLibrary && symbol.Exported &&
		!symbol.InTestFile && in.importable(symbol)
}

// importable reports whether anything outside the target module can import the
// package declaring symbol: not a main package, not an external test package, and
// not under an internal tree, which for a target analyzed alone is every internal
// package.
func (in *pass) importable(symbol *inventory.Symbol) bool {
	return load.Published(symbol.PkgPath, in.unimportable(symbol))
}

// unimportable reports whether nothing imports the package declaring symbol: a main
// package or an external test package.
func (in *pass) unimportable(symbol *inventory.Symbol) bool {
	return in.mains[in.packageOf(symbol)] || symbol.InTestFile && strings.HasSuffix(symbol.PkgPath, "_test")
}

// consumersLoaded reports whether the configuration declares the consumer set
// complete and the load resolved every consumer the run declared, which is the
// closed world the narrowing kinds need: narrowing a published declaration says
// no consumer outside the set exists, and only the declaration supplies that.
func (in *pass) consumersLoaded() bool {
	if !in.Consumers.Complete {
		return false
	}
	for _, declared := range in.Consumers.Declared {
		if !slices.Contains(in.Consumers.Loaded, declared) {
			return false
		}
	}
	return true
}

// hiddenMember reports whether one declaration of an importable package is a
// member the published API hides ([pass.hiddenFrom]), so no code outside the
// module holds a value to select it on.
func (in *pass) hiddenMember(symbol *inventory.Symbol) bool {
	return in.importable(symbol) && in.hiddenFrom(symbol, in.exposed)
}

// hiddenFrom reports whether one declaration is a field of an unexported type, or
// a method of an unexported interface, that no type of exposed is, so code that
// reaches only those types holds no value to select it on. A
// concrete type's method is never hidden: a value converted to an interface carries
// it out, where an assertion calls it. A field of an anonymous struct belongs to
// the type that holds the struct.
func (in *pass) hiddenFrom(symbol *inventory.Symbol, exposed map[inventory.SymbolID]bool) bool {
	switch symbol.Kind {
	case inventory.KindField, inventory.KindInterfaceMethod:
	default:
		return false
	}
	owner := in.container(symbol)
	for owner != nil && owner.Kind == inventory.KindField {
		owner = in.container(owner)
	}
	if owner == nil || owner.Exported || (owner.Kind != inventory.KindType && owner.Kind != inventory.KindInterface) {
		return false
	}
	return !exposed[owner.ID]
}
