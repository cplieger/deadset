package main

import (
	"context"
	"debug/buildinfo"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// git runs git in dir with a fixed identity, failing t on an error.
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(context.Background(), "git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// A rebuild refuses a manifest whose commit is not the one origin's tag names,
// whether the tag is lightweight or annotated and whether it sits under
// refs/tags or refs/tags/legacy/deadset, before it builds anything.
func TestRebuildRefusesAManifestNamingAnotherCommitThanTheTag(t *testing.T) {
	base := t.TempDir()
	origin, clone := filepath.Join(base, "origin"), filepath.Join(base, "clone")
	if err := os.MkdirAll(origin, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, origin, "init", "-q")
	git(t, origin, "commit", "-q", "--allow-empty", "-m", "first")
	first := git(t, origin, "rev-parse", "HEAD")
	git(t, origin, "commit", "-q", "--allow-empty", "-m", "second")
	second := git(t, origin, "rev-parse", "HEAD")
	git(t, origin, "tag", "light", first)
	git(t, origin, "tag", "-a", "-m", "annotated", "annotated", first)
	git(t, origin, "tag", "legacy/deadset/moved", first)
	git(t, origin, "tag", "-a", "-m", "moved", "legacy/deadset/moved-annotated", first)
	git(t, origin, "tag", "both", first)
	git(t, origin, "tag", "legacy/deadset/both", first)
	git(t, origin, "tag", "split", first)
	git(t, origin, "tag", "legacy/deadset/split", second)
	git(t, base, "clone", "-q", "--depth=1", "--no-tags", "file://"+origin, clone)

	for _, tag := range []string{"light", "annotated", "moved", "moved-annotated", "both"} {
		got, err := tagCommit(context.Background(), clone, tag)
		if err != nil || got != first {
			t.Fatalf("tagCommit(%s) = %s, %v, want %s", tag, got, err, first)
		}
		data, err := json.Marshal(pairManifest{Tag: tag, Commit: second, Environment: map[string]string{"CGO_ENABLED": "0", "GOTOOLCHAIN": "go1.27.4"}, Commands: pairCommands})
		if err != nil {
			t.Fatal(err)
		}
		manifest := filepath.Join(base, tag+".json")
		write(t, manifest, string(data))
		dir := filepath.Join(base, "pair-"+tag)
		err = rebuildManifest(context.Background(), clone, tag, manifest, dir)
		if err == nil || !strings.Contains(err.Error(), "names commit "+first) || !strings.Contains(err.Error(), second) {
			t.Errorf("rebuildManifest(%s naming %s) = %v, want a refusal naming both commits", tag, second, err)
		}
		if _, statErr := os.Stat(dir); !os.IsNotExist(statErr) {
			t.Errorf("rebuildManifest(%s) made %s, want nothing built", tag, dir)
		}
	}
	if _, err := tagCommit(context.Background(), clone, "absent"); err == nil || !strings.Contains(err.Error(), "no tag absent") {
		t.Errorf("tagCommit(absent) = %v, want a refusal naming the tag", err)
	}
	if _, err := tagCommit(context.Background(), clone, "split"); err == nil || !strings.Contains(err.Error(), first) || !strings.Contains(err.Error(), second) {
		t.Errorf("tagCommit(split) = %v, want a refusal naming both commits", err)
	}
}

// pairTree is a repository tree a pair builds: two commands and a JS package
// of the version given, whose prepack writes the identity writer returns.
func pairTree(version, writer string) map[string]string {
	return map[string]string{
		"go.mod":                 "module example.com/pair\n\ngo " + strings.TrimPrefix(runtime.Version(), "go") + "\n",
		"cmd/deadset/main.go":    "package main\n\nfunc main() {}\n",
		"cmd/deadset-go/main.go": "package main\n\nfunc main() {}\n",
		"internal/frontends/js/npm/package.json": `{"name":"p","version":"` + version + `","files":["src"],` +
			`"scripts":{"prepack":"node write.js"}}` + "\n",
		"internal/frontends/js/npm/package-lock.json": `{"name":"p","version":"` + version + `","lockfileVersion":3,` +
			`"requires":true,"packages":{"":{"name":"p","version":"` + version + `"}}}` + "\n",
		"internal/frontends/js/npm/write.js": "const fs = require('fs');\n" +
			"const version = JSON.parse(fs.readFileSync('package.json', 'utf8')).version;\n" +
			"fs.mkdirSync('src', { recursive: true });\n" +
			"fs.writeFileSync('src/build-id.json', JSON.stringify({ build: " + writer + " }) + '\\n');\n",
	}
}

// A pair of a tag whose JS package carries the placeholder is built as the
// release builds it: its host carries the tag, its pack the tag's version, and
// a rebuild from a clone gives the same bytes. A pack writing another identity
// than the host's is refused, and a tree whose package names a version is
// built from its archive as before, its host unstamped. A tree with no Go
// analyzer of its own is a pair whose host writes the report on stdout.
func TestAPairOfAPlaceholderTagCarriesTheTagOnBothHalves(t *testing.T) {
	base := t.TempDir()
	origin := filepath.Join(base, "origin")
	git(t, base, "init", "-q", origin)
	for _, c := range []struct{ tag, version, writer string }{
		{"v1.2.3", placeholderVersion, "version"},
		{"v1.2.4", placeholderVersion, "'devel+unknown'"},
		{"v1.2.5", "0.1.0", "version"},
	} {
		for name, text := range pairTree(c.version, c.writer) {
			if err := os.MkdirAll(filepath.Dir(filepath.Join(origin, name)), 0o755); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(origin, name), text)
			git(t, origin, "add", name)
		}
		if c.tag == "v1.2.5" {
			git(t, origin, "rm", "-q", "cmd/deadset-go/main.go")
		}
		git(t, origin, "commit", "-q", "-m", c.tag)
		git(t, origin, "tag", c.tag)
	}
	ctx := context.Background()

	dir := filepath.Join(base, "pair-v1.2.3")
	if err := buildManifest(ctx, origin, "v1.2.3", dir); err != nil {
		t.Fatalf("buildManifest(v1.2.3) = %v", err)
	}
	info, err := buildinfo.ReadFile(filepath.Join(dir, "bin", "deadset"))
	if err != nil || info.Main.Version != "v1.2.3" {
		t.Fatalf("the v1.2.3 host is stamped %v, %v, want v1.2.3", info, err)
	}
	lines, err := tarballIdentity(filepath.Join(dir, "deadset-ts.tgz"))
	if err != nil || !slices.Contains(lines, `build-id {"build":"1.2.3"}`) {
		t.Fatalf("the v1.2.3 pack identity is %v, %v, want build 1.2.3", lines, err)
	}
	clone := filepath.Join(base, "clone")
	git(t, base, "clone", "-q", "--no-tags", "file://"+origin, clone)
	if err = rebuildManifest(ctx, clone, "v1.2.3", filepath.Join(dir, "manifest.json"), filepath.Join(base, "again")); err != nil {
		t.Errorf("rebuildManifest(v1.2.3) = %v, want the same pair", err)
	}

	err = buildManifest(ctx, origin, "v1.2.4", filepath.Join(base, "pair-v1.2.4"))
	if err == nil || !strings.Contains(err.Error(), `host is "1.2.4" and its pack writes "devel+unknown"`) {
		t.Errorf("buildManifest(v1.2.4, a pack writing devel+unknown) = %v, want a refusal naming both", err)
	}

	dir = filepath.Join(base, "pair-v1.2.5")
	if err = buildManifest(ctx, origin, "v1.2.5", dir); err != nil {
		t.Fatalf("buildManifest(v1.2.5) = %v", err)
	}
	if info, err = buildinfo.ReadFile(filepath.Join(dir, "bin", "deadset")); err != nil || info.Main.Version != "(devel)" {
		t.Errorf("the v1.2.5 host is stamped %v, %v, want (devel) from its archive", info, err)
	}
	for tag, want := range map[string]string{"v1.2.3": "run-dir", "v1.2.5": "stdout"} {
		var manifest pairManifest
		data, err := os.ReadFile(filepath.Join(base, "pair-"+tag, "manifest.json"))
		if err == nil {
			err = json.Unmarshal(data, &manifest)
		}
		_, hasGo := manifest.Names["go"]
		if err != nil || manifest.Invocation != want || hasGo != (want == "run-dir") {
			t.Errorf("the %s pair records invocation %q and names %v (%v), want %s with a Go analyzer only for run-dir",
				tag, manifest.Invocation, manifest.Names, err, want)
		}
	}
}

// A pair builds under the toolchain its own commit's go.mod names, its
// toolchain directive else its go directive, and a rebuild refuses a manifest
// recording another environment before it builds anything.
func TestAPairBuildsUnderTheToolchainItsCommitNames(t *testing.T) {
	base := t.TempDir()
	origin, clone := filepath.Join(base, "origin"), filepath.Join(base, "clone")
	if err := os.MkdirAll(origin, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, origin, "init", "-q")
	commits := map[string]string{}
	for _, c := range []struct{ tag, gomod string }{
		{"older", "module example.com/m\n\ngo 1.27.4\n"},
		{"newer", "module example.com/m\n\ngo 1.27.5\n"},
		{"pinned", "module example.com/m\n\ngo 1.27.4\n\ntoolchain go1.27.6\n"},
		{"bare", "module example.com/m\n"},
	} {
		write(t, filepath.Join(origin, "go.mod"), c.gomod)
		git(t, origin, "add", "go.mod")
		git(t, origin, "commit", "-q", "-m", c.tag)
		git(t, origin, "tag", c.tag)
		commits[c.tag] = git(t, origin, "rev-parse", "HEAD")
	}
	git(t, base, "clone", "-q", "--no-tags", "file://"+origin, clone)

	for tag, want := range map[string]string{"older": "go1.27.4", "newer": "go1.27.5", "pinned": "go1.27.6"} {
		env, err := pairEnvironment(context.Background(), clone, commits[tag])
		if err != nil || len(env) != 2 || env["CGO_ENABLED"] != "0" || env["GOTOOLCHAIN"] != want {
			t.Errorf("pairEnvironment(%s) = %v, %v, want CGO_ENABLED=0 GOTOOLCHAIN=%s", tag, env, err, want)
		}
	}
	if _, err := pairEnvironment(context.Background(), clone, commits["bare"]); err == nil || !strings.Contains(err.Error(), "no go or toolchain directive") {
		t.Errorf("pairEnvironment(bare) = %v, want a refusal", err)
	}

	data, err := json.Marshal(pairManifest{Tag: "newer", Commit: commits["newer"], Environment: map[string]string{"CGO_ENABLED": "0", "GOTOOLCHAIN": "go1.27.4"}, Commands: pairCommands})
	if err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(base, "newer.json")
	write(t, manifest, string(data))
	dir := filepath.Join(base, "pair-newer")
	err = rebuildManifest(context.Background(), clone, "newer", manifest, dir)
	if err == nil || !strings.Contains(err.Error(), "builds under") || !strings.Contains(err.Error(), "GOTOOLCHAIN:go1.27.5") {
		t.Errorf("rebuildManifest(newer recording go1.27.4) = %v, want a refusal naming go1.27.5", err)
	}
	if _, statErr := os.Stat(dir); !os.IsNotExist(statErr) {
		t.Errorf("rebuildManifest(newer) made %s, want nothing built", dir)
	}
}
