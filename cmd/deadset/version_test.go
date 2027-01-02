package main

import (
	"bytes"
	"encoding/json"
	"regexp"
	"runtime/debug"
	"testing"

	"github.com/cplieger/deadset/v2/internal/contract"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// TestTheVersionIsTheModuleVersionTheBuildStamped pins what each shape the
// toolchain stamps becomes, and that every one of them is a version the report
// schema accepts in analyzer.version.
func TestTheVersionIsTheModuleVersionTheBuildStamped(t *testing.T) {
	t.Parallel()

	pattern := analyzerVersionPattern(t)
	for name, one := range map[string]struct {
		stamped string
		want    string
	}{
		"the tag under go install": {
			stamped: "v1.2.3", want: "1.2.3",
		},
		"the pseudo-version under go build in a checkout": {
			stamped: "v0.1.1-0.20261001120000-abcdef123456", want: "0.1.1-0.20261001120000-abcdef123456",
		},
		"a build of a tree holding uncommitted changes": {
			stamped: "v1.2.3+dirty", want: "1.2.3+dirty",
		},
		"a build the toolchain records no version for": {
			stamped: "(devel)", want: develVersion,
		},
		"a build carrying no module version at all": {
			stamped: "", want: develVersion,
		},
		"a bare v": {
			stamped: "v", want: develVersion,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := versionOf(one.stamped)
			if got != one.want {
				t.Errorf("versionOf(%q) = %q, want %q", one.stamped, got, one.want)
			}
			if !pattern.MatchString(got) {
				t.Errorf("versionOf(%q) = %q, which analyzer.version of the report schema refuses", one.stamped, got)
			}
		})
	}
}

// TestTheVersionVerbPrintsTheDevelVersionUnderTest pins the exact output of the
// version verb in a test binary, which the toolchain stamps with no module
// version.
func TestTheVersionVerbPrintsTheDevelVersionUnderTest(t *testing.T) {
	t.Parallel()

	var stdout, stderr bytes.Buffer
	if got := invoke([]string{"version"}, &stdout, &stderr); got != vocab.ExitClean {
		t.Fatalf("run([version]) = %d, want %d; stderr: %q", got, vocab.ExitClean, stderr.String())
	}
	const want = "deadset 0.0.0-devel\ncontract 8.32.0\n"
	if stdout.String() != want {
		t.Errorf("run([version]) stdout = %q, want %q", stdout.String(), want)
	}
	if stderr.Len() != 0 {
		t.Errorf("run([version]) stderr = %q, want empty", stderr.String())
	}
}

// analyzerVersionPattern is the pattern contract/report.schema.json gives
// analyzer.version, which is where a merged report names this command's
// version.
func analyzerVersionPattern(t *testing.T) *regexp.Regexp {
	t.Helper()

	body, err := contract.FS.ReadFile("contract/report.schema.json")
	if err != nil {
		t.Fatalf("Setup: read contract/report.schema.json: %v", err)
	}
	var schema struct {
		Properties struct {
			Analyzer struct {
				Properties struct {
					Version struct {
						Pattern string `json:"pattern"`
					} `json:"version"`
				} `json:"properties"`
			} `json:"analyzer"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(body, &schema); err != nil {
		t.Fatalf("Setup: decode contract/report.schema.json: %v", err)
	}
	if schema.Properties.Analyzer.Properties.Version.Pattern == "" {
		t.Fatal("Setup: contract/report.schema.json declares no pattern for analyzer.version")
	}
	return regexp.MustCompile(schema.Properties.Analyzer.Properties.Version.Pattern)
}

// TestTheBuildIdentityFollowsHowTheBuildWasMade pins the identity rule over the
// build information each way of building the host records.
func TestTheBuildIdentityFollowsHowTheBuildWasMade(t *testing.T) {
	t.Parallel()
	const sha = "0123456789abcdef0123456789abcdef01234567"
	vcs := func(modified string) []debug.BuildSetting {
		return []debug.BuildSetting{{Key: "vcs", Value: "git"}, {Key: "vcs.revision", Value: sha}, {Key: "vcs.modified", Value: modified}}
	}
	for name, one := range map[string]struct {
		info debug.BuildInfo
		want string
	}{
		"go install of a release tag": {
			info: debug.BuildInfo{Main: debug.Module{Version: "v2.0.0-dev.63"}}, want: "2.0.0-dev.63",
		},
		"go install of a pseudo-version": {
			info: debug.BuildInfo{Main: debug.Module{Version: "v2.0.0-dev.62.0.20261210010203-0123456789ab"}}, want: "devel+0123456789ab",
		},
		"go build in a clean checkout": {
			info: debug.BuildInfo{Main: debug.Module{Version: "v2.0.0-dev.62.0.20261210010203-0123456789ab"}, Settings: vcs("false")}, want: "devel+" + sha,
		},
		"go build in a clean checkout at a tag": {
			info: debug.BuildInfo{Main: debug.Module{Version: "v2.0.0-dev.63"}, Settings: vcs("false")}, want: "2.0.0-dev.63",
		},
		"go build in a dirty checkout at a tag": {
			info: debug.BuildInfo{Main: debug.Module{Version: "v2.0.0-dev.63+dirty"}, Settings: vcs("true")}, want: "devel+" + sha + "+dirty",
		},
		"go build in a dirty checkout": {
			info: debug.BuildInfo{Main: debug.Module{Version: "v2.0.0-dev.62.0.20261210010203-0123456789ab+dirty"}, Settings: vcs("true")}, want: "devel+" + sha + "+dirty",
		},
		"a build that records neither": {
			info: debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, want: "devel+unknown",
		},
		"a build with no version at all": {
			info: debug.BuildInfo{}, want: "devel+unknown",
		},
		"a version with build metadata and no VCS stamp": {
			info: debug.BuildInfo{Main: debug.Module{Version: "v1.2.3+dirty"}}, want: "devel+unknown",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := buildIdentity(&one.info); got != one.want {
				t.Errorf("buildIdentity(%+v) = %q, want %q", one.info, got, one.want)
			}
		})
	}
}
