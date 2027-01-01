// Package release_test holds the installed pairs of the host and the JS
// worker to the hello check: each way a user gets the host is paired with a
// worker packed from the same commit, installed outside the checkout and run
// on one JS target.
package release_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/mod/module"
	modzip "golang.org/x/mod/zip"
)

// modulePath is the host's module, which the pseudo-version case installs.
const modulePath = "github.com/cplieger/deadset/v2"

// releaseTag is the dev tag the release-shaped case stamps on a scratch
// clone, never pushed.
const releaseTag = "v2.0.0-dev.999"

// workerDir is the JS package, relative to the repository root.
var workerDir = filepath.Join("internal", "frontends", "js", "npm")

// pair is one host executable and the bin directory of the worker installed
// beside it.
type pair struct {
	host string
	bin  string
}

// finding is the part of a report's finding the pairs read.
type finding struct {
	Symbol struct {
		Name string `json:"name"`
	} `json:"symbol"`
}

// TestInstalledPairs builds the three pairs a user can hold, a checkout's,
// a go install of a pseudo-version's and a release's, each from a scratch
// clone of HEAD, and holds each to one JS target, and a host paired with
// another build's worker to frontend-version.
func TestInstalledPairs(t *testing.T) {
	for _, tool := range []string{"git", "go", "node", "npm"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("the installed pairs need %s on PATH", tool)
		}
	}
	ctx := t.Context()
	work := t.TempDir()
	src := cloneHead(ctx, t, work)
	pkg := filepath.Join(src, workerDir)
	run(ctx, t, pkg, nil, "npm", "ci", "--ignore-scripts", "--no-audit", "--no-fund", "--prefer-offline")

	checkout := pair{host: filepath.Join(work, "checkout", "deadset")}
	run(ctx, t, src, nil, "go", "build", "-o", checkout.host, "./cmd/deadset")
	checkout.bin = installWorker(ctx, t, pkg, filepath.Join(work, "checkout"), nil)

	pseudo := pair{host: installPseudoVersion(ctx, t, src, filepath.Join(work, "pseudo"))}
	pseudo.bin = installWorker(ctx, t, pkg, filepath.Join(work, "pseudo"), []string{"BUILD_ID_DIGITS=12"})

	run(ctx, t, src, nil, "git", "tag", "--no-sign", releaseTag)
	release := pair{host: filepath.Join(work, "release", "deadset")}
	run(ctx, t, src, nil, "go", "build", "-o", release.host, "./cmd/deadset")
	release.bin = installNumbered(ctx, t, pkg, filepath.Join(work, "release"), strings.TrimPrefix(releaseTag, "v"))

	target := writeTarget(t)
	for _, c := range []struct {
		name string
		pair pair
	}{
		{"checkout", checkout},
		{"pseudo-version", pseudo},
		{"release", release},
	} {
		t.Run(c.name, func(t *testing.T) {
			code, stdout, stderr := analyze(ctx, t, c.pair, target)
			if code != 0 {
				t.Fatalf("analyze exited %d, want 0: %s", code, stderr)
			}
			var report struct {
				Findings []finding `json:"findings"`
			}
			if err := json.Unmarshal(stdout, &report); err != nil {
				t.Fatalf("the report is no JSON document: %v: %s", err, stdout)
			}
			if !slices.ContainsFunc(report.Findings, func(f finding) bool { return f.Symbol.Name == "unused" }) {
				t.Errorf("the report names no finding about unused: %s", stdout)
			}
		})
	}
	t.Run("mismatched", func(t *testing.T) {
		code, _, stderr := analyze(ctx, t, pair{host: release.host, bin: checkout.bin}, target)
		if code != 3 || !strings.Contains(stderr, "frontend-version") {
			t.Errorf("analyze exited %d with %q, want 3 and frontend-version", code, stderr)
		}
	})
}

// cloneHead clones the repository's HEAD commit into work, so what the
// worktree holds uncommitted is in no pair, and without its tags: Go names a
// build after a tag at the commit, which the release may have set by now.
func cloneHead(ctx context.Context, t *testing.T, work string) string {
	t.Helper()
	root := strings.TrimSpace(output(ctx, t, ".", nil, "git", "rev-parse", "--show-toplevel"))
	head := strings.TrimSpace(output(ctx, t, root, nil, "git", "rev-parse", "HEAD"))
	src := filepath.Join(work, "src")
	run(ctx, t, work, nil, "git", "clone", "--quiet", "--no-tags", "--no-checkout", root, src)
	run(ctx, t, src, nil, "git", "checkout", "--quiet", "--detach", head)
	return src
}

// installPseudoVersion installs the host by go install of a pseudo-version
// of src's HEAD, served from a file proxy, into dir, and returns its path.
func installPseudoVersion(ctx context.Context, t *testing.T, src, dir string) string {
	t.Helper()
	head := strings.TrimSpace(output(ctx, t, src, nil, "git", "rev-parse", "HEAD"))
	stamp, err := strconv.ParseInt(strings.TrimSpace(output(ctx, t, src, nil, "git", "show", "-s", "--format=%ct", head)), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	committed := time.Unix(stamp, 0).UTC()
	version := module.PseudoVersion("v2", "", committed, head[:12])
	at := filepath.Join(dir, "proxy", filepath.FromSlash(modulePath), "@v")
	if err := os.MkdirAll(at, 0o750); err != nil {
		t.Fatal(err)
	}
	zipped, err := os.Create(filepath.Join(at, version+".zip"))
	if err != nil {
		t.Fatal(err)
	}
	err = modzip.CreateFromVCS(zipped, module.Version{Path: modulePath, Version: version}, src, head, "")
	if err := errors.Join(err, zipped.Close()); err != nil {
		t.Fatal(err)
	}
	mod, err := os.ReadFile(filepath.Join(src, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	info, err := json.Marshal(map[string]string{"Version": version, "Time": committed.Format(time.RFC3339)})
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{version + ".mod": mod, version + ".info": info, "list": []byte(version + "\n")} {
		if err := os.WriteFile(filepath.Join(at, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gobin := filepath.Join(dir, "gobin")
	env := []string{
		"GOBIN=" + gobin,
		"GOPROXY=file://" + filepath.ToSlash(filepath.Join(dir, "proxy")) + ",https://proxy.golang.org",
		"GONOSUMDB=" + modulePath,
		"GOFLAGS=",
	}
	run(ctx, t, dir, env, "go", "install", modulePath+"/cmd/deadset@"+version)
	return filepath.Join(gobin, "deadset")
}

// installWorker packs the worker at pkg with env and installs the tarball
// into a prefix under dir, and returns the prefix's bin directory.
func installWorker(ctx context.Context, t *testing.T, pkg, dir string, env []string) string {
	t.Helper()
	return install(ctx, t, pack(ctx, t, pkg, dir, env), dir)
}

// installNumbered packs the worker at pkg, gives the package version only
// then, as a release does, and installs it as installWorker does.
func installNumbered(ctx context.Context, t *testing.T, pkg, dir, version string) string {
	t.Helper()
	run(ctx, t, dir, nil, "tar", "-xzf", pack(ctx, t, pkg, dir, nil))
	packed := filepath.Join(dir, "package")
	run(ctx, t, packed, nil, "npm", "version", "--no-git-tag-version", version)
	return install(ctx, t, pack(ctx, t, packed, dir, nil, "--ignore-scripts"), dir)
}

// pack packs the npm package at pkg with env into dir, and returns the path
// of the tarball.
func pack(ctx context.Context, t *testing.T, pkg, dir string, env []string, args ...string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	packed := strings.TrimSpace(output(ctx, t, pkg, env, "npm", append([]string{"pack", "--silent", "--pack-destination", dir}, args...)...))
	lines := strings.Split(packed, "\n")
	return filepath.Join(dir, lines[len(lines)-1])
}

// install installs the tarball into a prefix under dir, and returns the
// prefix's bin directory.
func install(ctx context.Context, t *testing.T, tarball, dir string) string {
	t.Helper()
	prefix := filepath.Join(dir, "prefix")
	run(ctx, t, dir, nil, "npm", "install", "--global", "--prefix", prefix, "--ignore-scripts", "--no-audit", "--no-fund", tarball)
	return filepath.Join(prefix, "bin")
}

// writeTarget writes a JS application outside the checkout: an entry file
// that calls one function of a module and leaves another uncalled.
func writeTarget(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"deadset.json":  `{"target":{"kind":"application"}}` + "\n",
		"package.json":  `{"name":"pair-target","version":"1.0.0","private":true,"type":"module","main":"main.js"}` + "\n",
		"jsconfig.json": `{"compilerOptions":{"module":"nodenext","checkJs":true},"include":["*.js"]}` + "\n",
		"main.js":       "import { used } from \"./lib.js\";\n\nconsole.log(used());\n",
		"lib.js":        "export function used() {\n  return 1;\n}\n\nexport function unused() {\n  return 2;\n}\n",
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// analyze runs the pair's host on target from target, with only the worker's
// bin directory, node's and the system's on PATH, and returns the exit code,
// standard output and standard error.
func analyze(ctx context.Context, t *testing.T, p pair, target string) (int, []byte, string) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, p.host, "analyze", "--languages=ts", "--formats=json", "--exit-code=off")
	cmd.Dir = target
	cmd.Env = []string{"PATH=" + strings.Join([]string{p.bin, filepath.Dir(node), "/usr/bin", "/bin"}, string(os.PathListSeparator)), "HOME=" + t.TempDir(), "LANG=C.UTF-8"}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0, stdout.Bytes(), stderr.String()
	case errors.As(err, &exit):
		return exit.ExitCode(), stdout.Bytes(), stderr.String()
	}
	t.Fatalf("%s analyze: %v", p.host, err)
	return 0, nil, ""
}

// run runs name with args in dir, env added to this process's environment,
// and fails the test on any error.
func run(ctx context.Context, t *testing.T, dir string, env []string, name string, args ...string) {
	t.Helper()
	output(ctx, t, dir, env, name, args...)
}

// output is run's standard output.
func output(ctx context.Context, t *testing.T, dir string, env []string, name string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("%s %s in %s: %v\n%s", name, strings.Join(args, " "), dir, err, stderr.String())
	}
	return stdout.String()
}
