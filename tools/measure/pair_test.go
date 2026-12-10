package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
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

// A pair builds under the toolchain its own commit's go.mod names, its
// toolchain directive else its go directive, and a rebuild refuses a manifest
// recording another environment before it builds anything.
// TestAPairGivesAPlaceholderPackageItsTagsVersion runs the release's version
// edit on a placeholder package, and on no other.
func TestAPairGivesAPlaceholderPackageItsTagsVersion(t *testing.T) {
	for in, want := range map[string]string{placeholderVersion: "2.0.0-dev.63", "0.1.0": "0.1.0"} {
		dir := t.TempDir()
		write(t, filepath.Join(dir, "package.json"), `{"name":"p","version":"`+in+`"}`+"\n")
		if err := releaseVersion(context.Background(), dir, "v2.0.0-dev.63"); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(dir, "package.json"))
		if err != nil {
			t.Fatal(err)
		}
		var got struct{ Version string }
		if err := json.Unmarshal(data, &got); err != nil || got.Version != want {
			t.Errorf("version %s became %s, %v, want %s", in, got.Version, err, want)
		}
	}
	if err := releaseVersion(context.Background(), t.TempDir(), "v1.0.0"); err != nil {
		t.Errorf("a tree with no package: %v", err)
	}
}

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
