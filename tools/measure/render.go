package main

import (
	"crypto/sha256"
	"encoding/hex"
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
	if _, err := contract.Root(); err != nil {
		return 1, err
	}
	fixtures, err := corpus.Load(contract.Corpus())
	if err != nil {
		return 1, err
	}
	var manifest strings.Builder
	for i := range fixtures {
		for _, language := range slices.Sorted(slices.Values(fixtures[i].Expect.Languages)) {
			var digest string
			if digest, err = renderOne(&fixtures[i], language, *out); err != nil {
				return 1, err
			}
			fmt.Fprintf(&manifest, "%s\t%s\t%s\n", fixtures[i].Name, language, digest)
		}
	}
	return 0, os.WriteFile(filepath.Join(*out, "manifest.tsv"), []byte(manifest.String()), 0o600)
}

// expectReport is the expect file of a fixture whose runs answer with a
// report.
const expectReport = "report"

// renderOne writes one fixture's rendering for language below out, with its
// options and expect files, and returns the rendering's digest.
func renderOne(fixture *corpus.Fixture, language, out string) (string, error) {
	dir, err := filepath.Abs(filepath.Join(out, fixture.Name, language))
	if err != nil {
		return "", err
	}
	err = os.MkdirAll(dir, 0o755)
	if err != nil {
		return "", err
	}
	options, err := corpus.Render(fixture, language, dir)
	if err != nil {
		return "", fmt.Errorf("fixture %s %s: %w", fixture.Name, language, err)
	}
	expect := expectReport
	if fixture.Expect.SetupFailure != nil {
		expect = fixture.Expect.SetupFailure.Class
	}
	digest, err := treeDigest(dir)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "options"), []byte(strings.Join(options, "\n")+"\n"), 0o600); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "expect"), []byte(expect+"\n"), 0o600); err != nil {
		return "", err
	}
	return digest, nil
}

// treeDigest is the SHA-256 of every file's slash path and SHA-256 below dir,
// in path order, read inside dir only.
func treeDigest(dir string) (string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	fsys := root.FS()
	h := sha256.New()
	err = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return walkErr
		}
		data, readErr := fs.ReadFile(fsys, p)
		if readErr != nil {
			return readErr
		}
		fmt.Fprintf(h, "%s %x\n", p, sha256.Sum256(data))
		return nil
	})
	return hex.EncodeToString(h.Sum(nil)), err
}
