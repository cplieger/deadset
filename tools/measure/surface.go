package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// The consumer leg of a library target: what a caller outside the tree can
// name. A Go module's surface is every exported name of each package another
// module may import, with the exported methods and fields of its types; an
// npm package's is every export of each entry its package.json names, with
// the public members of its classes and interfaces. An edit that loses a name
// of the control's surface breaks some consumer, so it is a false dead.

// The kinds a report gives its target or a language.
const kindLibrary = "library"

// libraryLanguages is each language of report whose target kind is library.
func libraryLanguages(report map[string]any) map[string]bool {
	target := asObject(report["target"])
	out := map[string]bool{}
	if kinds := asObject(target["language_kinds"]); len(kinds) > 0 {
		for lang, kind := range kinds {
			out[lang] = kind == kindLibrary
		}
		return out
	}
	if target["kind"] == kindLibrary {
		for _, lang := range []string{"go", "ts", "js"} {
			out[lang] = true
		}
	}
	return out
}

// goSurface is the surface of the Go module at dir, one name per line in
// order: each package below it outside internal, testdata and nested
// modules, named by its directory, that is no main package.
func goSurface(ctx context.Context, dir string) ([]byte, error) {
	names := map[string]bool{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || ctx.Err() != nil {
			return errors.Join(err, ctx.Err())
		}
		if !d.IsDir() {
			return nil
		}
		if p != dir && outsideSurface(p, d.Name()) {
			return filepath.SkipDir
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		return packageSurface(p, filepath.ToSlash(rel), names)
	})
	if err != nil {
		return nil, err
	}
	return []byte(strings.Join(slices.Sorted(maps.Keys(names)), "\n") + "\n"), nil
}

// outsideSurface reports whether the directory p, named name, holds no
// package another module may import: one the go tool ignores, an internal
// tree, or a nested module.
func outsideSurface(p, name string) bool {
	if slices.Contains(skippedDirs, name) || name == "internal" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
		return true
	}
	_, err := os.Stat(filepath.Join(p, "go.mod"))
	return err == nil
}

// packageSurface adds the exported names of the package in dir, every
// build configuration's files together, to names, each prefixed by rel.
func packageSurface(dir, rel string, names map[string]bool) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	fset := token.NewFileSet()
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(dir, e.Name()), nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		if file.Name.Name == "main" {
			return nil
		}
		for _, d := range file.Decls {
			declSurface(d, func(parts ...string) { names[rel+"#"+strings.Join(parts, ".")] = true })
		}
	}
	return nil
}

// declSurface adds each exported name d declares, with the exported members
// of a type it declares.
func declSurface(d ast.Decl, add func(parts ...string)) {
	switch d := d.(type) {
	case *ast.FuncDecl:
		switch {
		case !d.Name.IsExported():
		case d.Recv == nil || len(d.Recv.List) == 0:
			add(d.Name.Name)
		default:
			add(receiverName(d.Recv.List[0].Type), d.Name.Name)
		}
	case *ast.GenDecl:
		for _, spec := range d.Specs {
			specSurface(spec, add)
		}
	}
}

func specSurface(spec ast.Spec, add func(parts ...string)) {
	switch s := spec.(type) {
	case *ast.TypeSpec:
		if s.Name.IsExported() {
			add(s.Name.Name)
		}
		for _, member := range memberNames(s.Type) {
			add(s.Name.Name, member)
		}
	case *ast.ValueSpec:
		for _, n := range s.Names {
			if n.IsExported() {
				add(n.Name)
			}
		}
	}
}

// receiverName is the type a method's receiver names, its pointer and type
// parameters left out.
func receiverName(e ast.Expr) string {
	for {
		switch t := e.(type) {
		case *ast.StarExpr:
			e = t.X
		case *ast.IndexExpr:
			e = t.X
		case *ast.IndexListExpr:
			e = t.X
		case *ast.ParenExpr:
			e = t.X
		case *ast.Ident:
			return t.Name
		default:
			return fmt.Sprint(t)
		}
	}
}

// memberNames is each exported field or method a struct or interface type
// declares, an embedded one by its type's name.
func memberNames(e ast.Expr) []string {
	var list *ast.FieldList
	switch t := e.(type) {
	case *ast.StructType:
		list = t.Fields
	case *ast.InterfaceType:
		list = t.Methods
	default:
		return nil
	}
	var out []string
	for _, f := range list.List {
		if len(f.Names) == 0 {
			if name := receiverName(f.Type); ast.IsExported(name) {
				out = append(out, name)
			}
			continue
		}
		for _, n := range f.Names {
			if n.IsExported() {
				out = append(out, n.Name)
			}
		}
	}
	return out
}

// npmSurfaceScript prints the surface of the npm package in its working
// directory through the TypeScript compiler the package's own install
// resolves, or NODE_PATH names. It exits non-zero where it cannot read an
// entry, so the package's consumer leg judges nothing.
const npmSurfaceScript = `
const { createRequire } = require("node:module");
const fs = require("node:fs");
const path = require("node:path");
const dir = process.cwd();
const ts = createRequire(path.join(dir, "package.json"))("typescript");
const pkg = JSON.parse(fs.readFileSync(path.join(dir, "package.json"), "utf8"));
const targets = (v) => typeof v === "string" ? [v] : Array.isArray(v) ? v.flatMap(targets) : v && typeof v === "object" ? Object.values(v).flatMap(targets) : [];
const entries = {};
const ex = pkg.exports;
if (ex && typeof ex === "object" && !Array.isArray(ex) && Object.keys(ex).some((k) => k.startsWith("."))) {
  for (const [k, v] of Object.entries(ex)) entries[k] = targets(v);
} else if (ex !== undefined) {
  entries["."] = targets(ex);
} else {
  entries["."] = [pkg.types, pkg.typings, pkg.module, pkg.main].filter(Boolean);
  if (entries["."].length === 0) entries["."] = ["index.ts", "index.js"];
}
const files = {};
for (const [sub, list] of Object.entries(entries)) {
  if (sub.includes("*")) throw new Error("entry " + sub + " is a pattern");
  const found = list.map((f) => path.resolve(dir, f)).filter((f) => fs.existsSync(f));
  if (found.length === 0) throw new Error("entry " + sub + " names no file in the tree");
  files[sub] = found;
}
const program = ts.createProgram(Object.values(files).flat(), { allowJs: true, noEmit: true, skipLibCheck: true, module: ts.ModuleKind.ESNext, moduleResolution: ts.ModuleResolutionKind.Bundler, target: ts.ScriptTarget.ESNext });
const checker = program.getTypeChecker();
const names = new Set();
const isPublic = (d) => !(ts.getCombinedModifierFlags(d) & (ts.ModifierFlags.Private | ts.ModifierFlags.Protected)) && !(d.name && ts.isPrivateIdentifier(d.name));
const members = (prefix, sym) => {
  const add = (props) => { for (const p of props) if ((p.declarations ?? []).every(isPublic) && p.name !== "prototype") names.add(prefix + "." + p.name); };
  if (sym.flags & (ts.SymbolFlags.Class | ts.SymbolFlags.Interface)) add(checker.getPropertiesOfType(checker.getDeclaredTypeOfSymbol(sym)));
  if (sym.flags & (ts.SymbolFlags.Class | ts.SymbolFlags.Enum | ts.SymbolFlags.Namespace)) add(checker.getPropertiesOfType(checker.getTypeOfSymbol(sym)));
};
for (const [sub, list] of Object.entries(files)) {
  for (const f of list) {
    const sf = program.getSourceFile(f);
    const mod = sf && checker.getSymbolAtLocation(sf);
    if (!mod) continue;
    for (const exp of checker.getExportsOfModule(mod)) {
      const key = sub + "#" + exp.name;
      names.add(key);
      members(key, exp.flags & ts.SymbolFlags.Alias ? checker.getAliasedSymbol(exp) : exp);
    }
  }
}
process.stdout.write([...names].sort().join("\n") + "\n");
`

// surfaceCommands is the consumer leg of the tree at root for the library
// languages of report: one surface command per Go module, and per npm package
// its package.json does not mark private.
func surfaceCommands(root string, libraries map[string]bool) ([]checkCommand, error) {
	var out []checkCommand
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != root && slices.Contains(skippedDirs, d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, filepath.Dir(p))
		if err != nil {
			return err
		}
		leg, err := consumerLeg(p, rel, libraries)
		if leg != nil {
			out = append(out, *leg)
		}
		return err
	})
	return out, err
}

// consumerLeg is the surface command of the manifest at p, in the directory
// rel, nil where p is no manifest of a library language or names a private
// package.
func consumerLeg(p, rel string, libraries map[string]bool) (*checkCommand, error) {
	switch filepath.Base(p) {
	case "go.mod":
		if libraries["go"] {
			return &checkCommand{rel: rel, name: "go consumer surface", surface: true, fn: goSurface}, nil
		}
	case "package.json":
		if !libraries["ts"] && !libraries["js"] {
			return nil, nil
		}
		published, err := publishedPackage(p)
		if err != nil || !published {
			return nil, err
		}
		return &checkCommand{rel: rel, name: "npm consumer surface", surface: true, argv: []string{"node", "-e", npmSurfaceScript}}, nil
	}
	return nil, nil
}

func publishedPackage(manifest string) (bool, error) {
	data, err := os.ReadFile(manifest)
	if err != nil {
		return false, err
	}
	var pkg struct {
		Private bool `json:"private"`
	}
	if err := json.Unmarshal(data, &pkg); err != nil {
		return false, fmt.Errorf("%s: %w", manifest, err)
	}
	return !pkg.Private, nil
}

// lostNames is each line of control that edited does not hold.
func lostNames(control, edited []byte) []string {
	held := map[string]bool{}
	for line := range bytes.Lines(edited) {
		held[string(bytes.TrimRight(line, "\n"))] = true
	}
	var lost []string
	for line := range bytes.Lines(control) {
		if name := string(bytes.TrimRight(line, "\n")); name != "" && !held[name] {
			lost = append(lost, name)
		}
	}
	return lost
}

// The regeneration of a schema's bindings: a unit that edits a file of
// schemaExts is judged only after the tree's own go generate has rewritten
// what the schema generates, since the bindings committed beside it still
// hold what the edit removed.
var schemaExts = []string{".proto"}

func editsSchema(u *unit) bool {
	for _, f := range u.findings {
		file, _ := field(asObject(f["position"]), "path").(string)
		if slices.Contains(schemaExts, path.Ext(file)) {
			return true
		}
	}
	return false
}

const goGenerate = "go generate"

// generateCommand is the go generate of the module at rel, nil where no Go
// file of it holds a go:generate directive.
func generateCommand(root, rel string) (*checkCommand, error) {
	module, err := os.OpenRoot(filepath.Join(root, rel))
	if err != nil {
		return nil, err
	}
	defer module.Close()
	found := false
	err = fs.WalkDir(module.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil || found:
			return err
		case d.IsDir() && p != "." && slices.Contains(skippedDirs, d.Name()):
			return fs.SkipDir
		case d.IsDir() || !strings.HasSuffix(p, ".go"):
			return nil
		}
		data, err := fs.ReadFile(module.FS(), p)
		found = hasGenerate(data)
		return err
	})
	if err != nil || !found {
		return nil, err
	}
	return &checkCommand{rel: rel, name: goGenerate, argv: []string{"go", "generate", allPackages}}, nil
}

// hasGenerate reports whether a Go file holds a go:generate directive.
func hasGenerate(data []byte) bool {
	return bytes.HasPrefix(data, []byte("//go:generate ")) || bytes.Contains(data, []byte("\n//go:generate "))
}
