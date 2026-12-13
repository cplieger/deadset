package js

import (
	"strings"
	"testing"
)

// TestInstallNamesHowEachBuildGetsItsWorker pins the install text by the
// host's build identity: a checkout packs the worker from its own tree, a dev
// tag from that tag, and a stable release installs the published package.
func TestInstallNamesHowEachBuildGetsItsWorker(t *testing.T) {
	for _, tc := range []struct{ identity, want string }{
		{"devel+0123456789ab", "pack the worker from the checkout deadset was built from"},
		{"2.0.0-dev.64", "pack the worker from the tag v2.0.0-dev.64"},
		{"2.0.0", `"@cplieger/deadset-ts@2.0.0"`},
	} {
		if got := Install(tc.identity); !strings.Contains(got, tc.want) {
			t.Errorf("Install(%q) = %q, want it to hold %q", tc.identity, got, tc.want)
		}
	}
	if w := New("2.0.0"); w.Command != Command || w.Identity != "2.0.0" || w.Install != Install("2.0.0") {
		t.Errorf("New(2.0.0) = %+v, want the worker %s of that identity with its install text", w, Command)
	}
}
