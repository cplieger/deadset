// Package firstparty classifies a module or import path as first party by its
// leading path segments.
package firstparty

import "strings"

// Module reports whether a module or import path is first party: one under
// github.com/cplieger or under the go.escarcelle.dev host. Each prefix matches
// only whole path segments, so github.com/cpliegerx and go.escarcelle.dev.evil
// are not first party.
func Module(path string) bool {
	host, rest, _ := strings.Cut(path, "/")
	switch host {
	case "go.escarcelle.dev":
		return true
	case "github.com":
		owner, _, below := strings.Cut(rest, "/")
		return below && owner == "cplieger"
	}
	return false
}
