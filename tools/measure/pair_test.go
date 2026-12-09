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
		data, err := json.Marshal(pairManifest{Tag: tag, Commit: second, Environment: pairEnvironment, Commands: pairCommands})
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
