package main

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/cplieger/deadset/v2/internal/core/shadow"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// shadowWrapper stands in for an analyzer on the host's PATH: it runs the
// real one with the graph transfer beside the report the host asks for, and
// keeps the configuration the host passed and the language beside it.
const shadowWrapper = `#!/bin/sh
report="" config=""
for a in "$@"; do
  case "$a" in
    --report=*) report="${a#--report=}" ;;
    --config=*) config="${a#--config=}" ;;
  esac
done
if [ "$1" = analyze ] && [ -n "$report" ]; then
  [ -n "$config" ] && cp "$config" "$report.config"
  printf '%%s\n' %s >"$report.language"
  exec %s "$@" "--graph-transfer=$report.graph"
fi
exec %s "$@"
`

// shadowTarget is the part of targets.json the shadow reads.
type shadowTarget struct {
	Name   string `json:"name"`
	Source string `json:"source"`
	SHA    string `json:"sha"`
}

// cmdShadow runs the host over every target of targets.json with every
// finding asked for, each analyzer also writing its graph, and compares
// each analyzer's report with the core's findings over that graph. It
// writes shadow.tsv in the output directory: the corpus's rows, read from
// shadow-corpus.tsv there when the corpus run wrote it, then the targets'.
// It exits 1 while a row is unclassified.
func cmdShadow(args []string) (int, error) {
	flags := flag.NewFlagSet("shadow", flag.ContinueOnError)
	targets := flags.String("targets", "", "targets.json")
	out := flags.String("out", "", "the output directory")
	host := flags.String("deadset", "deadset", "the host executable")
	goAnalyzer := flags.String("deadset-go", "deadset-go", "the Go analyzer executable")
	tsAnalyzer := flags.String("deadset-ts", os.Getenv("DEADSET_TS"), "the TypeScript analyzer executable")
	timeout := flags.Duration("timeout", hangFactor*hangSeconds*time.Second, "how long one target may run")
	checkouts := flags.String("checkouts", cmp.Or(os.Getenv("MEASURE_TARGETS_DIR"), "/data/deadset/wt/one-repo/_targets"), "run.sh's checkouts of each target at its sha")
	if err := flags.Parse(args); err != nil {
		return 2, fmt.Errorf("%w: %v", errUsage, err)
	}
	if *targets == "" || *out == "" || *tsAnalyzer == "" {
		return 2, fmt.Errorf("%w: shadow needs --targets, --out and --deadset-ts", errUsage)
	}
	list, err := readShadowTargets(*targets, *checkouts)
	if err != nil {
		return 1, err
	}
	wrap := filepath.Join(*out, "shadow", "bin")
	if werr := writeWrappers(wrap, map[string]string{"go": *goAnalyzer, "ts": *tsAnalyzer}); werr != nil {
		return 1, werr
	}
	rows, err := readRows(filepath.Join(*out, "shadow-corpus.tsv"))
	if err != nil {
		return 1, err
	}
	for _, t := range list {
		got, terr := shadowOne(t, filepath.Join(*out, "shadow", t.Name), *host, wrap, *timeout)
		if terr != nil {
			return 1, fmt.Errorf("%s: %w", t.Name, terr)
		}
		rows = append(rows, got...)
	}
	if werr := writeShadow(filepath.Join(*out, "shadow.tsv"), rows); werr != nil {
		return 1, werr
	}
	if unclassified(rows) > 0 {
		return 1, nil
	}
	return 0, nil
}

// writeShadow writes rows to path as TSV.
func writeShadow(path string, rows []shadow.Row) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := shadow.Write(f, rows); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// unclassified prints each unclassified row and the totals, and counts them.
func unclassified(rows []shadow.Row) int {
	n := 0
	for i := range rows {
		if r := &rows[i]; r.Class == shadow.Unclassified {
			n++
			fmt.Fprintf(os.Stderr, "unclassified: %s %s %s %s %s: old %s, core %s\n", r.Target, r.Language, r.Code, r.Ref, r.Field, r.Old, r.Core)
		}
	}
	fmt.Printf("shadow: %d rows, %d unclassified\n", len(rows), n)
	return n
}

// readShadowTargets is every own and fleet target, in the file's order,
// each read from run.sh's checkout of it at its sha where one exists, and
// the head from this repository.
func readShadowTargets(path, checkouts string) ([]shadowTarget, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Own   []shadowTarget `json:"own"`
		Fleet []shadowTarget `json:"fleet"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	dir := filepath.Dir(filepath.Dir(filepath.Dir(path)))
	list := slices.Concat(doc.Own, doc.Fleet)
	for i := range list {
		t := &list[i]
		if !filepath.IsAbs(t.Source) {
			t.Source = filepath.Join(dir, t.Source)
		}
		if len(t.SHA) >= 12 {
			if at := filepath.Join(checkouts, t.Name+"-"+t.SHA[:12]); isDir(at) {
				t.Source = at
			}
		}
	}
	return list, nil
}

// isDir reports whether path is a directory.
func isDir(path string) bool {
	info, err := os.Stat(path) //nolint:gosec // the checkouts directory and a targets.json name are this verb's inputs
	return err == nil && info.IsDir()
}

// writeWrappers writes one wrapper per analyzer name into dir.
func writeWrappers(dir string, analyzers map[string]string) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	for language, name := range map[string]string{"go": "deadset-go", "ts": "deadset-ts"} {
		path, err := exec.LookPath(analyzers[language])
		if err != nil {
			return err
		}
		if path, err = filepath.Abs(path); err != nil {
			return err
		}
		quoted := "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
		body := fmt.Sprintf(shadowWrapper, language, quoted, quoted)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o700); err != nil { //nolint:gosec // the wrapper is an executable script
			return err
		}
	}
	return nil
}

// shadowOne runs the host over one target into dir and compares every
// analyzer report it left with the core's answer over its graph.
func shadowOne(t shadowTarget, dir, host, wrap string, timeout time.Duration) ([]shadow.Row, error) {
	if err := os.RemoveAll(dir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	central, err := writeShadowCentral(t.Source, dir)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, host, "analyze", "--target=.", "--central="+central, "--run-dir="+filepath.Join(dir, "run"), "--exit-code=off") //nolint:gosec // the host executable is this verb's input
	cmd.Dir = t.Source
	cmd.Env = append(os.Environ(), "PATH="+wrap+string(os.PathListSeparator)+os.Getenv("PATH"))
	log, err := os.Create(filepath.Join(dir, "host.log"))
	if err != nil {
		return nil, err
	}
	defer func() { _ = log.Close() }()
	cmd.Stdout, cmd.Stderr = log, log
	if err = cmd.Run(); err != nil {
		return nil, fmt.Errorf("the host run failed, see %s: %w", log.Name(), err)
	}
	var rows []shadow.Row
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".graph") {
			return err
		}
		got, err := compareOne(t, strings.TrimSuffix(path, ".graph"))
		rows = append(rows, got...)
		return err
	})
	return rows, err
}

// writeShadowCentral writes the central file ci's check writes for a
// target, its kind read the same way, with every finding asked for.
func writeShadowCentral(source, dir string) (string, error) {
	kind := "library"
	if _, err := os.Stat(filepath.Join(source, "Dockerfile")); err == nil {
		kind = "application"
	}
	doc := map[string]any{"target": map[string]any{"kind": kind}, "analysis": map[string]any{"min_confidence": string(vocab.Possible)}}
	data, err := json.Marshal(doc)
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "central.json")
	return path, os.WriteFile(path, data, 0o600)
}

// compareOne compares the analyzer report at report with the core's answer
// over the graph the analyzer wrote beside it.
func compareOne(t shadowTarget, report string) ([]shadow.Row, error) {
	language, err := os.ReadFile(report + ".language")
	if err != nil {
		return nil, err
	}
	lang := strings.TrimSpace(string(language))
	r, err := shadow.Solve(lang, report+".graph", t.Source, report+".config")
	if err != nil {
		return nil, fmt.Errorf("solve %s: %w", report, err)
	}
	data, err := os.ReadFile(report)
	if err != nil {
		return nil, err
	}
	off, err := shadow.Off(report + ".config")
	if err != nil {
		return nil, err
	}
	decls, err := shadow.Declarations(report + ".graph")
	if err != nil {
		return nil, err
	}
	return shadow.Compare(t.Name, lang, data, decls, r, off)
}

// readRows reads the rows of a TSV Write wrote, and none from a file that
// does not exist.
func readRows(path string) ([]shadow.Row, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	var rows []shadow.Row
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for first := true; sc.Scan(); first = false {
		if first {
			continue
		}
		c := strings.Split(sc.Text(), "\t")
		if len(c) != 10 {
			return nil, fmt.Errorf("%s: a row of %d columns", path, len(c))
		}
		rows = append(rows, shadow.Row{Target: c[0], Language: c[1], Code: c[2], Ref: c[3], Site: c[4], Field: c[5], Old: c[6], Core: c[7], Class: c[8], Reason: c[9]})
	}
	return rows, sc.Err()
}
