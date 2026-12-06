package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// pairManifest records how one tag's executables were built and what
// each built file is, so a rebuild from the same commit can be checked
// against it.
type pairManifest struct {
	Tag         string            `json:"tag"`
	Commit      string            `json:"commit"`
	Names       map[string]string `json:"names"`
	Invocation  string            `json:"invocation"`
	Environment map[string]string `json:"environment"`
	Commands    []string          `json:"commands"`
	Files       []pairFile        `json:"files"`
}

// pairFile is one built file: its path below the pair directory, its SHA-256
// and its identity, the module lines of `go version -m` for an executable and
// each packed file's path and SHA-256 for the npm tarball.
type pairFile struct {
	Path     string   `json:"path"`
	SHA256   string   `json:"sha256"`
	Identity []string `json:"identity"`
}

// pairEnvironment is the build environment every pair executable is built
// under; with -trimpath two builds of one commit are byte-identical.
var pairEnvironment = map[string]string{"CGO_ENABLED": "0", "GOTOOLCHAIN": "go1.27.4"}

// The build commands of a pair, run in the tag's source tree with DEST naming
// the pair directory. The JS package's is run where it exists.
const (
	buildHost = `go build -trimpath -o "$DEST/bin/deadset" ./cmd/deadset`
	buildGo   = `go build -trimpath -o "$DEST/bin/deadset-go" ./cmd/deadset-go`
	buildJS   = `cd internal/frontends/js/npm && npm ci --ignore-scripts --no-audit --no-fund && ` +
		`npm pack --silent --pack-destination "$DEST" > "$DEST/.packed" && mv "$DEST/$(cat "$DEST/.packed")" "$DEST/deadset-ts.tgz" && rm "$DEST/.packed"`
)

func cmdPair(args []string) (int, error) {
	flags := flag.NewFlagSet("pair", flag.ContinueOnError)
	build := flags.String("build", "", "the tag to build a pair of")
	rebuild := flags.String("rebuild", "", "the tag to rebuild from its manifest")
	manifestFile := flags.String("manifest", "", "the manifest a rebuild is checked against")
	dir := flags.String("dir", "", "the pair directory")
	repo := flags.String("repo", ".", "the repository holding the tag's commit")
	if err := flags.Parse(args); err != nil {
		return 2, fmt.Errorf("%w: %v", errUsage, err)
	}
	if *dir == "" || (*build == "") == (*rebuild == "") || (*rebuild != "" && *manifestFile == "") {
		return 2, fmt.Errorf("%w: pair needs --dir and either --build TAG or --rebuild TAG --manifest FILE", errUsage)
	}
	if *build != "" {
		commit, err := gitOutput(*repo, "rev-parse", *build+"^{commit}")
		if err != nil {
			return 1, err
		}
		manifest := &pairManifest{
			Tag: *build, Commit: commit,
			Names:       map[string]string{"host": "deadset", "go": "deadset-go", "js": "deadset-ts"},
			Invocation:  "run-dir",
			Environment: pairEnvironment,
			Commands:    []string{buildHost, buildGo, buildJS},
		}
		if err := buildPair(*repo, manifest, *dir); err != nil {
			return 1, err
		}
		if manifest.Files, err = pairFiles(*dir); err != nil {
			return 1, err
		}
		data, err := json.MarshalIndent(manifest, "", "  ")
		if err != nil {
			return 1, err
		}
		return 0, os.WriteFile(filepath.Join(*dir, "manifest.json"), append(data, '\n'), 0o644)
	}
	data, err := os.ReadFile(*manifestFile)
	if err != nil {
		return 1, err
	}
	var manifest pairManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return 1, fmt.Errorf("%s: %w", *manifestFile, err)
	}
	if manifest.Tag != *rebuild {
		return 1, fmt.Errorf("%s records tag %s, not %s", *manifestFile, manifest.Tag, *rebuild)
	}
	if err := buildPair(*repo, &manifest, *dir); err != nil {
		return 1, err
	}
	files, err := pairFiles(*dir)
	if err != nil {
		return 1, err
	}
	if problems := comparePair(manifest.Files, files); len(problems) > 0 {
		return 1, fmt.Errorf("the rebuild of %s at %s differs from its manifest:\n%s", manifest.Tag, manifest.Commit, strings.Join(problems, "\n"))
	}
	return 0, nil
}

func gitOutput(repo string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(out)), nil
}

// buildPair extracts the manifest's commit from repo, fetching it from origin
// where repo lacks it, and runs the manifest's commands in it under its
// environment, into dir.
func buildPair(repo string, manifest *pairManifest, dir string) error {
	if err := exec.Command("git", "-C", repo, "cat-file", "-e", manifest.Commit+"^{commit}").Run(); err != nil {
		if out, err := exec.Command("git", "-C", repo, "fetch", "--no-tags", "origin", manifest.Commit).CombinedOutput(); err != nil {
			return fmt.Errorf("git fetch origin %s: %w: %s", manifest.Commit, err, out)
		}
	}
	dest, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(dest, "bin"), 0o755); err != nil {
		return err
	}
	src, err := os.MkdirTemp("", "measure-pair-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(src)
	archive := exec.Command("git", "-C", repo, "archive", manifest.Commit)
	extract := exec.Command("tar", "-x", "-C", src)
	if extract.Stdin, err = archive.StdoutPipe(); err != nil {
		return err
	}
	if err := extract.Start(); err != nil {
		return err
	}
	if err := archive.Run(); err != nil {
		return fmt.Errorf("git archive %s: %w", manifest.Commit, err)
	}
	if err := extract.Wait(); err != nil {
		return fmt.Errorf("tar -x: %w", err)
	}
	env := append(os.Environ(), "DEST="+dest)
	for _, k := range slices.Sorted(func(yield func(string) bool) {
		for k := range manifest.Environment {
			if !yield(k) {
				return
			}
		}
	}) {
		env = append(env, k+"="+manifest.Environment[k])
	}
	for _, command := range manifest.Commands {
		if command == buildJS {
			if _, err := os.Stat(filepath.Join(src, "internal/frontends/js/npm/package.json")); err != nil {
				continue
			}
		}
		cmd := exec.Command("sh", "-c", command)
		cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = src, env, os.Stderr, os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("%s: %w", command, err)
		}
	}
	return nil
}

// pairFiles is every built file of a pair directory with its identity.
func pairFiles(dir string) ([]pairFile, error) {
	var files []pairFile
	executables, err := filepath.Glob(filepath.Join(dir, "bin", "*"))
	if err != nil {
		return nil, err
	}
	for _, name := range executables {
		out, err := exec.Command("go", "version", "-m", name).Output()
		if err != nil {
			return nil, fmt.Errorf("go version -m %s: %w", name, err)
		}
		f, err := fileOf(dir, name, moduleLines(string(out)))
		if err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	tarball := filepath.Join(dir, "deadset-ts.tgz")
	if _, err := os.Stat(tarball); err == nil {
		identity, err := tarballIdentity(tarball)
		if err != nil {
			return nil, err
		}
		f, err := fileOf(dir, tarball, identity)
		if err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	return files, nil
}

func fileOf(dir, name string, identity []string) (pairFile, error) {
	data, err := os.ReadFile(name)
	if err != nil {
		return pairFile{}, err
	}
	rel, err := filepath.Rel(dir, name)
	if err != nil {
		return pairFile{}, err
	}
	return pairFile{Path: filepath.ToSlash(rel), SHA256: fmt.Sprintf("%x", sha256.Sum256(data)), Identity: identity}, nil
}

// moduleLines are the path, mod, dep and => lines of `go version -m`, its
// toolchain and build lines left out.
func moduleLines(out string) []string {
	var lines []string
	for line := range strings.SplitSeq(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && slices.Contains([]string{"path", "mod", "dep", "=>"}, fields[0]) {
			lines = append(lines, strings.Join(fields, " "))
		}
	}
	return lines
}

// tarballIdentity is the tarball's build-id.json where it packs one, and the
// path and SHA-256 of each file it packs.
func tarballIdentity(name string) ([]string, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	var lines []string
	reader := tar.NewReader(gz)
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		var buf bytes.Buffer
		if _, err := io.Copy(&buf, reader); err != nil {
			return nil, err
		}
		if strings.HasSuffix(header.Name, "/build-id.json") {
			lines = append(lines, "build-id "+strings.TrimSpace(buf.String()))
		}
		lines = append(lines, fmt.Sprintf("%s %x", header.Name, sha256.Sum256(buf.Bytes())))
	}
	slices.Sort(lines)
	return lines, nil
}

// comparePair names every file a rebuild lacks, adds, or builds otherwise.
func comparePair(want, got []pairFile) []string {
	var problems []string
	byPath := func(files []pairFile) map[string]pairFile {
		out := map[string]pairFile{}
		for _, f := range files {
			out[f.Path] = f
		}
		return out
	}
	w, g := byPath(want), byPath(got)
	for _, path := range unionKeys(toAny(w), toAny(g)) {
		wf, inWant := w[path]
		gf, inGot := g[path]
		switch {
		case !inGot:
			problems = append(problems, path+": not rebuilt")
		case !inWant:
			problems = append(problems, path+": rebuilt, and the manifest names no such file")
		case wf.SHA256 != gf.SHA256:
			problems = append(problems, fmt.Sprintf("%s: sha256 %s, the manifest's %s", path, gf.SHA256, wf.SHA256))
		case !slices.Equal(wf.Identity, gf.Identity):
			problems = append(problems, path+": its identity differs from the manifest's")
		}
	}
	return problems
}
