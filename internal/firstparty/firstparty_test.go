package firstparty

import "testing"

func TestModuleMatchesWholeSegmentsOnly(t *testing.T) {
	t.Parallel()
	cases := []struct {
		path string
		want bool
	}{
		{"github.com/cplieger/deadset/v2", true},
		{"github.com/cplieger/go/filesafe", true},
		{"go.escarcelle.dev/ssrf", true},
		{"go.escarcelle.dev", true},
		{"go.escarcelle.dev.evil/x", false},
		{"github.com/cpliegerx/y", false},
		{"github.com/cplieger", false},
		{"github.com/other/cplieger", false},
		{"golang.org/x/tools", false},
		{"example.com/go.escarcelle.dev/x", false},
	}
	for _, c := range cases {
		if got := Module(c.path); got != c.want {
			t.Errorf("Module(%q) = %v, want %v", c.path, got, c.want)
		}
	}
}
