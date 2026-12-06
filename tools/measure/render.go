package main

import (
	"crypto/sha256"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/cplieger/deadset/v2/internal/contract"
	"github.com/cplieger/deadset/v2/internal/corpus"
)

// cmdRenderCorpus writes every corpus fixture's rendering per language it
// lists into DIR/<fixture>/<language>/ as the corpus runner writes it, with
// beside it the file options (the options the runner passes every verb, one
// per line) and the file expect (the setup failure class the fixture names,
// or "report"), and DIR/manifest.tsv: fixture, language and the SHA-256 of
// the rendered directory's file list and contents.
func cmdRenderCorpus(args []string) (int, error) {
	flags := flag.NewFlagSet("render-corpus", flag.ContinueOnError)
	out := flags.String("out", "", "the directory the renderings are written into")
	if err := flags.Parse(args); err != nil {
		return 2, fmt.Errorf("%w: %v", errUsage, err)
	}
	if *out == "" {
		return 2, fmt.Errorf("%w: render-corpus needs --out", errUsage)
	}
	fixtures, err := corpus.Load(contract.Corpus())
	if err != nil {
		return 1, err
	}
	var manifest strings.Builder
	for i := range fixtures {
		fixture := &fixtures[i]
		for _, language := range slices.Sorted(slices.Values(fixture.Expect.Languages)) {
			dir, err := filepath.Abs(filepath.Join(*out, fixture.Name, language))
			if err != nil {
				return 1, err
			}
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return 1, err
			}
			options, err := corpus.Render(fixture, language, dir)
			if err != nil {
				return 1, fmt.Errorf("fixture %s %s: %w", fixture.Name, language, err)
			}
			expect := "report"
			if fixture.Expect.SetupFailure != nil {
				expect = fixture.Expect.SetupFailure.Class
			}
			digest, err := treeDigest(dir)
			if err != nil {
				return 1, err
			}
			if err := os.WriteFile(filepath.Join(dir, "options"), []byte(strings.Join(options, "\n")+"\n"), 0o644); err != nil {
				return 1, err
			}
			if err := os.WriteFile(filepath.Join(dir, "expect"), []byte(expect+"\n"), 0o644); err != nil {
				return 1, err
			}
			fmt.Fprintf(&manifest, "%s\t%s\t%s\n", fixture.Name, language, digest)
		}
	}
	return 0, os.WriteFile(filepath.Join(*out, "manifest.tsv"), []byte(manifest.String()), 0o644)
}

// treeDigest is the SHA-256 of every file's slash path and SHA-256 below dir,
// in path order.
func treeDigest(dir string) (string, error) {
	h := sha256.New()
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%s %x\n", filepath.ToSlash(rel), sha256.Sum256(data))
		return nil
	})
	return fmt.Sprintf("%x", h.Sum(nil)), err
}
