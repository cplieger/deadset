// Package js is the launch settings of the JavaScript and TypeScript front
// end, which runs as the worker process deadset-ts built from the npm package
// beside this file.
package js

import (
	"strings"

	"github.com/cplieger/deadset/v2/internal/frontend"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// Command is the worker's executable, looked up on PATH.
const Command = "deadset-ts"

// New is the front end, for a host whose build identity is identity.
func New(identity string) *frontend.Worker {
	return &frontend.Worker{Lang: vocab.TS, Command: Command, Identity: identity, Install: Install(identity)}
}

// Install says how to install the worker of the build identity: a dev tag's
// and a checkout's worker are packed from the same commit as the host, and
// only a stable release's is installed by name.
func Install(identity string) string {
	switch {
	case strings.HasPrefix(identity, "devel+"):
		return "pack the worker from the checkout deadset was built from, as docs/install-dev.md shows, and install it"
	case strings.Contains(identity, "-"):
		return "pack the worker from the tag v" + identity + " and install it, as docs/install-dev.md shows"
	}
	return `install it with npm install --global --ignore-scripts --no-audit --no-fund "@cplieger/deadset-ts@` + identity + `"`
}
