package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/mod/modfile"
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

// The build commands of a pair, run in the tag's source tree with DEST naming
// the pair directory. The Go analyzer's and the JS package's are run where
// each exists.
const (
	buildHost = `go build -trimpath -o "$DEST/bin/deadset" ./cmd/deadset`
	buildGo   = `go build -trimpath -o "$DEST/bin/deadset-go" ./cmd/deadset-go`
	buildJS   = `cd internal/frontends/js/npm && npm ci --ignore-scripts --no-audit --no-fund && ` +
		`npm pack --silent --pack-destination "$DEST" > "$DEST/.packed" && mv "$DEST/$(cat "$DEST/.packed")" "$DEST/deadset-ts.tgz" && rm "$DEST/.packed"`
)

// pairCommands are the build commands every pair runs, in order. A manifest
// records them as provenance; a rebuild runs these, never a manifest's.
var pairCommands = []string{buildHost, buildGo, buildJS}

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
	ctx := context.Background()
	if *build != "" {
		return 0, buildManifest(ctx, *repo, *build, *dir)
	}
	return 0, rebuildManifest(ctx, *repo, *rebuild, *manifestFile, *dir)
}

// buildManifest builds the tag's pair into dir and writes its manifest there.
func buildManifest(ctx context.Context, repo, tag, dir string) error {
	commit, err := gitOutput(ctx, repo, "rev-parse", tag+"^{commit}")
	if err != nil {
		return err
	}
	env, err := pairEnvironment(ctx, repo, commit)
	if err != nil {
		return err
	}
	manifest := &pairManifest{
		Tag: tag, Commit: commit,
		Names:       map[string]string{"host": "deadset", "go": "deadset-go", "js": "deadset-ts"},
		Invocation:  "run-dir",
		Environment: env,
		Commands:    pairCommands,
	}
	err = buildPair(ctx, repo, tag, commit, env, dir)
	if err != nil {
		return err
	}
	// A tree with no Go analyzer of its own runs every front end inside the
	// host, which writes the report on standard output.
	if _, statErr := os.Stat(filepath.Join(dir, "bin", "deadset-go")); errors.Is(statErr, fs.ErrNotExist) {
		delete(manifest.Names, "go")
		manifest.Invocation = "stdout"
	}
	if manifest.Files, err = pairFiles(ctx, dir); err != nil {
		return err
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "manifest.json"), append(data, '\n'), 0o600)
}

// rebuildManifest rebuilds the tag's pair from the manifest's commit into dir
// and checks it against the manifest, which must record this program's
// commands, the commit origin's tag names and that commit's environment. A tag
// moved to legacy/deadset/ still rebuilds.
func rebuildManifest(ctx context.Context, repo, tag, manifestFile, dir string) error {
	data, err := os.ReadFile(manifestFile)
	if err != nil {
		return err
	}
	var manifest pairManifest
	if err = json.Unmarshal(data, &manifest); err != nil {
		return fmt.Errorf("%s: %w", manifestFile, err)
	}
	if manifest.Tag != tag {
		return fmt.Errorf("%s records tag %s, not %s", manifestFile, manifest.Tag, tag)
	}
	if !slices.Equal(manifest.Commands, pairCommands) {
		return fmt.Errorf("%s records other build commands than this program's", manifestFile)
	}
	commit, err := tagCommit(ctx, repo, tag)
	if err != nil {
		return err
	}
	if commit != manifest.Commit {
		return fmt.Errorf("tag %s names commit %s at origin, and %s records %s", tag, commit, manifestFile, manifest.Commit)
	}
	err = fetchCommit(ctx, repo, commit)
	if err != nil {
		return err
	}
	env, err := pairEnvironment(ctx, repo, commit)
	if err != nil {
		return err
	}
	if !maps.Equal(manifest.Environment, env) {
		return fmt.Errorf("%s records environment %v, and commit %s builds under %v", manifestFile, manifest.Environment, commit, env)
	}
	err = buildPair(ctx, repo, tag, commit, env, dir)
	if err != nil {
		return err
	}
	files, err := pairFiles(ctx, dir)
	if err != nil {
		return err
	}
	if problems := comparePair(manifest.Files, files); len(problems) > 0 {
		return fmt.Errorf("the rebuild of %s at %s differs from its manifest:\n%s", manifest.Tag, manifest.Commit, strings.Join(problems, "\n"))
	}
	return nil
}

// tagCommit is the commit origin names for tag under refs/tags/<tag> or
// refs/tags/legacy/deadset/<tag>, peeled where annotated, and refuses when
// neither is present or the two disagree. It reads the remote so a shallow or
// tagless checkout answers too.
func tagCommit(ctx context.Context, repo, tag string) (string, error) {
	refs := []string{"refs/tags/" + tag, "refs/tags/legacy/deadset/" + tag}
	out, err := gitOutput(ctx, repo, "ls-remote", "origin", refs[0], refs[0]+"^{}", refs[1], refs[1]+"^{}")
	if err != nil {
		return "", err
	}
	named := map[string]string{}
	for line := range strings.SplitSeq(out, "\n") {
		if sha, ref, ok := strings.Cut(line, "\t"); ok {
			named[ref] = sha
		}
	}
	commit := ""
	for _, ref := range refs {
		sha, ok := named[ref+"^{}"]
		if !ok {
			sha, ok = named[ref]
		}
		switch {
		case !ok:
		case commit == "":
			commit = sha
		case sha != commit:
			return "", fmt.Errorf("origin of %s names commit %s for %s and %s for %s", repo, commit, refs[0], sha, refs[1])
		}
	}
	if commit == "" {
		return "", fmt.Errorf("origin of %s holds no tag %s under refs/tags or refs/tags/legacy/deadset", repo, tag)
	}
	return commit, nil
}

func gitOutput(ctx context.Context, repo string, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, "git", append([]string{"-C", repo}, args...)...).Output() //nolint:gosec // git with this program's own arguments
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(out)), nil
}

// pairEnvironment is the environment commit's pair builds under: cgo off and
// the toolchain its go.mod names, the toolchain directive else the go
// directive. With -trimpath two builds of one commit are byte-identical. The
// parse is strict because modfile.ParseLax drops the toolchain directive.
func pairEnvironment(ctx context.Context, repo, commit string) (map[string]string, error) {
	data, err := gitOutput(ctx, repo, "show", commit+":go.mod")
	if err != nil {
		return nil, err
	}
	parsed, err := modfile.Parse("go.mod", []byte(data), nil)
	if err != nil {
		return nil, fmt.Errorf("go.mod at %s: %w", commit, err)
	}
	var toolchain string
	switch {
	case parsed.Toolchain != nil:
		toolchain = parsed.Toolchain.Name
	case parsed.Go != nil:
		toolchain = "go" + parsed.Go.Version
	default:
		return nil, fmt.Errorf("go.mod at %s names no go or toolchain directive", commit)
	}
	return map[string]string{"CGO_ENABLED": "0", "GOTOOLCHAIN": toolchain}, nil
}

// buildPair builds tag's commit from repo with pairCommands under env, into
// dir. A tree whose JS package carries the placeholder version is built as the
// release builds it: from a clean checkout of the tag, so Go stamps the tag on
// each executable, with the package given the tag's version only after the Go
// builds, and the host's identity must equal the one the pack writes. Any
// other tree is built from its archive, which keeps the pairs of tags before
// the placeholder byte for byte.
func buildPair(ctx context.Context, repo, tag, commit string, env map[string]string, dir string) error {
	dest, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	err = os.MkdirAll(filepath.Join(dest, "bin"), 0o755)
	if err != nil {
		return err
	}
	src, err := os.MkdirTemp("", "measure-pair-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(src)
	placeholder, err := carriesPlaceholder(ctx, repo, commit)
	if err != nil {
		return err
	}
	if placeholder {
		err = checkoutTag(ctx, repo, tag, commit, src)
	} else {
		err = extractCommit(ctx, repo, commit, src)
	}
	if err != nil {
		return err
	}
	environ := append(os.Environ(), "DEST="+dest)
	for _, k := range slices.Sorted(maps.Keys(env)) {
		environ = append(environ, k+"="+env[k])
	}
	release := ""
	if placeholder {
		release = tag
	}
	if err := runPairCommands(ctx, src, release, environ); err != nil {
		return err
	}
	if placeholder {
		return sameIdentity(dest)
	}
	return nil
}

// runPairCommands runs pairCommands in src under environ, the JS package's
// only where src has one, after giving it release's version when release is
// set.
func runPairCommands(ctx context.Context, src, release string, environ []string) error {
	npmDir := filepath.Join(src, "internal", "frontends", "js", "npm")
	for _, command := range pairCommands {
		if !treeHolds(src, command) {
			continue
		}
		if command == buildJS && release != "" {
			if err := releaseVersion(ctx, npmDir, release); err != nil {
				return err
			}
		}
		cmd := exec.CommandContext(ctx, "sh", "-c", command)
		cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = src, environ, os.Stderr, os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("%s: %w", command, err)
		}
	}
	return nil
}

// treeHolds reports whether src holds what command builds: the Go analyzer's
// command and the JS package exist only in some trees.
func treeHolds(src, command string) bool {
	var path string
	switch command {
	case buildGo:
		path = filepath.Join(src, "cmd", "deadset-go")
	case buildJS:
		path = filepath.Join(src, "internal", "frontends", "js", "npm", "package.json")
	default:
		return true
	}
	_, err := os.Stat(path)
	return err == nil
}

// placeholderVersion is the JS package's in-tree version, which names no release.
const placeholderVersion = "0.0.0-devel"

// packagePath is the JS package's manifest below a tree's root.
const packagePath = "internal/frontends/js/npm/package.json"

// carriesPlaceholder reports whether commit's JS package carries the
// placeholder version; a commit with no package carries none.
func carriesPlaceholder(ctx context.Context, repo, commit string) (bool, error) {
	if exec.CommandContext(ctx, "git", "-C", repo, "cat-file", "-e", commit+":"+packagePath).Run() != nil {
		return false, nil
	}
	data, err := gitOutput(ctx, repo, "show", commit+":"+packagePath)
	if err != nil {
		return false, err
	}
	var manifest struct {
		Version string `json:"version"`
	}
	if err = json.Unmarshal([]byte(data), &manifest); err != nil {
		return false, fmt.Errorf("%s at %s: %w", packagePath, commit, err)
	}
	return manifest.Version == placeholderVersion, nil
}

// checkoutTag checks commit out into src, a clone sharing repo's objects,
// with tag on it there: the tag may sit under another name in repo, or only
// at origin, and Go stamps a build's version only from a tag on HEAD.
func checkoutTag(ctx context.Context, repo, tag, commit, src string) error {
	for _, args := range [][]string{
		{"clone", "--quiet", "--shared", "--no-checkout", "--no-tags", repo, src},
		{"-C", src, "checkout", "--quiet", "--detach", commit},
		{"-C", src, "update-ref", "refs/tags/" + tag, commit},
	} {
		if out, err := exec.CommandContext(ctx, "git", args...).CombinedOutput(); err != nil {
			return fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, out)
		}
	}
	return nil
}

// releaseVersion sets the JS package at dir to tag without its v, as the
// release's version edit does before it packs.
func releaseVersion(ctx context.Context, dir, tag string) error {
	cmd := exec.CommandContext(ctx, "npm", "version", "--no-git-tag-version", "--allow-same-version", "--ignore-scripts", strings.TrimPrefix(tag, "v")) //nolint:gosec // npm version with a tag git resolved to the pair's commit
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("npm version %s: %w", tag, err)
	}
	return nil
}

// sameIdentity refuses a pair in dest whose host does not carry the identity
// its pack writes, the check the host makes of the worker's hello: the host's
// stamped version without its v, the identity of a build of a release tag.
func sameIdentity(dest string) error {
	info, err := buildinfo.ReadFile(filepath.Join(dest, "bin", "deadset"))
	if err != nil {
		return err
	}
	host := strings.TrimPrefix(info.Main.Version, "v")
	lines, err := tarballIdentity(filepath.Join(dest, "deadset-ts.tgz"))
	if err != nil {
		return err
	}
	packed := ""
	for _, line := range lines {
		if id, isID := strings.CutPrefix(line, "build-id "); isID {
			var written struct {
				Build string `json:"build"`
			}
			if err = json.Unmarshal([]byte(id), &written); err != nil {
				return fmt.Errorf("the packed build-id.json: %w", err)
			}
			packed = written.Build
		}
	}
	if packed == "" || packed != host {
		return fmt.Errorf("the pair's host is %q and its pack writes %q, which must be one identity", host, packed)
	}
	return nil
}

// fetchCommit fetches commit from origin where repo lacks it.
func fetchCommit(ctx context.Context, repo, commit string) error {
	if exec.CommandContext(ctx, "git", "-C", repo, "cat-file", "-e", commit+"^{commit}").Run() == nil {
		return nil
	}
	if out, err := exec.CommandContext(ctx, "git", "-C", repo, "fetch", "--no-tags", "origin", commit).CombinedOutput(); err != nil {
		return fmt.Errorf("git fetch origin %s: %w: %s", commit, err, out)
	}
	return nil
}

// extractCommit writes commit's tree, which repo holds, into src.
func extractCommit(ctx context.Context, repo, commit, src string) error {
	archive := exec.CommandContext(ctx, "git", "-C", repo, "archive", commit)
	extract := exec.CommandContext(ctx, "tar", "-x", "-C", src)
	var err error
	if extract.Stdin, err = archive.StdoutPipe(); err != nil {
		return err
	}
	err = extract.Start()
	if err != nil {
		return err
	}
	if err = archive.Run(); err != nil {
		return fmt.Errorf("git archive %s: %w", commit, err)
	}
	if err = extract.Wait(); err != nil {
		return fmt.Errorf("tar -x: %w", err)
	}
	return nil
}

// pairFiles is every built file of a pair directory with its identity.
func pairFiles(ctx context.Context, dir string) ([]pairFile, error) {
	var files []pairFile
	executables, err := filepath.Glob(filepath.Join(dir, "bin", "*"))
	if err != nil {
		return nil, err
	}
	for _, name := range executables {
		out, err := exec.CommandContext(ctx, "go", "version", "-m", name).Output()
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

// maxPackedFile bounds what tarballIdentity reads of one packed file; the
// package's largest file is a few MiB.
const maxPackedFile = 256 << 20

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
		if _, err := io.Copy(&buf, io.LimitReader(reader, maxPackedFile)); err != nil {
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
