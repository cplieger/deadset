package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// errOutwardLink is a tree holding a symbolic link that resolves outside it,
// which a copy would follow out of the scratch directory.
var errOutwardLink = errors.New("a symbolic link resolves outside the tree")

// copyTree copies the tree at from to the new directory to, regular files
// with their mode, directories, and each symbolic link that resolves inside
// the tree as the same link. A link that resolves outside the tree, or any
// other kind of file, refuses the copy, so nothing an edit or a command does
// in the copy reaches a file outside it.
func copyTree(ctx context.Context, from, to string) error {
	from, err := filepath.Abs(from)
	if err != nil {
		return err
	}
	if mkErr := os.Mkdir(to, 0o755); mkErr != nil {
		return mkErr
	}
	dest, err := os.OpenRoot(to)
	if err != nil {
		return err
	}
	defer dest.Close()
	return filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil || ctx.Err() != nil {
			return errors.Join(err, ctx.Err())
		}
		rel, err := filepath.Rel(from, p)
		if err != nil || rel == "." {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch mode := info.Mode(); {
		case mode.IsDir():
			return dest.Mkdir(rel, mode.Perm()|0o700)
		case mode&fs.ModeSymlink != 0:
			return copyLink(dest, from, p, rel)
		case mode.IsRegular():
			return copyFile(dest, p, rel, mode.Perm())
		default:
			return fmt.Errorf("%s: a %s is no file a copy holds", p, mode.Type())
		}
	})
}

// copyLink recreates the link at p, rel below the tree from, in dest, where
// its target resolves inside the tree.
func copyLink(dest *os.Root, from, p, rel string) error {
	target, err := os.Readlink(p)
	if err != nil {
		return err
	}
	resolved := target
	if !filepath.IsAbs(resolved) {
		resolved = filepath.Join(filepath.Dir(p), resolved)
	}
	inside, err := filepath.Rel(from, resolved)
	if err != nil || filepath.IsAbs(target) || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) {
		return fmt.Errorf("%w: %s -> %s", errOutwardLink, p, target)
	}
	return dest.Symlink(target, rel)
}

func copyFile(dest *os.Root, p, rel string, perm fs.FileMode) error {
	in, err := os.Open(p)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := dest.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm|0o600)
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// sandbox is the environment a check command runs under: the caller's PATH,
// NODE_PATH where set (where a consumer leg finds a TypeScript compiler) and
// module cache, which GOPROXY=off keeps the command from adding to, and
// every other directory a toolchain writes to inside scratch.
func sandbox(ctx context.Context, scratch string) ([]string, error) {
	env := make([]string, 0, 12)
	env = append(env, "PATH="+os.Getenv("PATH"), "LANG=C.UTF-8", "CI=true", "GOTOOLCHAIN=local", "GOPROXY=off")
	if nodePath, ok := os.LookupEnv("NODE_PATH"); ok {
		env = append(env, "NODE_PATH="+nodePath)
	}
	for _, dir := range []string{"home", "tmp", "gocache", "npm"} {
		if err := os.MkdirAll(filepath.Join(scratch, dir), 0o700); err != nil {
			return nil, err
		}
	}
	modcache, err := exec.CommandContext(ctx, "go", "env", "GOMODCACHE").Output()
	if err != nil {
		return nil, fmt.Errorf("go env GOMODCACHE: %w", err)
	}
	return append(env,
		"HOME="+filepath.Join(scratch, "home"), "TMPDIR="+filepath.Join(scratch, "tmp"),
		"GOCACHE="+filepath.Join(scratch, "gocache"), "GOMODCACHE="+strings.TrimSpace(string(modcache)),
		"npm_config_cache="+filepath.Join(scratch, "npm"), "npm_config_update_notifier=false",
	), nil
}
