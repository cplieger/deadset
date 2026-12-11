package main

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The deadset-ci.yaml steps ci-steps.sh ports, by their step names.
var portedSteps = []string{
	"Resolve target",
	"Install deadset",
	"Languages in scope (deadset)",
	"Install analyzers and dependencies",
	"Dead code (deadset)",
}

type substitution struct {
	step  string
	line  string
	lines []string
}

func TestCIStepsPortMatchesDeadsetCI(t *testing.T) {
	yaml, port, subs := readPortInputs(t)
	if err := comparePort(yaml, port, subs); err != nil {
		t.Fatal(err)
	}
}

func TestCIStepsPortRefusesAChangedRunLine(t *testing.T) {
	yaml, port, subs := readPortInputs(t)
	const from = `--formats=text,sarif --exit-code="$EXIT_CODE" || rc=$?`
	if !strings.Contains(yaml, from) {
		t.Fatalf("testdata/deadset-ci.yaml holds no %q to change", from)
	}
	changed := strings.Replace(yaml, from, `--formats=text --exit-code="$EXIT_CODE" || rc=$?`, 1)
	err := comparePort(changed, port, subs)
	if err == nil || !strings.Contains(err.Error(), "Dead code (deadset)") {
		t.Fatalf("comparePort on a changed run: line = %v, want a difference in Dead code (deadset)", err)
	}
}

func TestCIStepsPortRefusesAChangedPin(t *testing.T) {
	yaml, port, subs := readPortInputs(t)
	changed := strings.Replace(yaml, "DEADSET_GO_VERSION: v2.0.0-dev.70", "DEADSET_GO_VERSION: v2.0.0-dev.71", 1)
	if changed == yaml {
		t.Fatal("testdata/deadset-ci.yaml holds no deadset-go pin to change")
	}
	if err := comparePort(changed, port, subs); err == nil {
		t.Fatal("comparePort accepted a changed pin")
	}
}

func readPortInputs(t *testing.T) (yaml, port string, subs []substitution) {
	t.Helper()
	read := func(name string) string {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	subs, err := parseSubstitutions(read("testdata/ci-steps.subst"))
	if err != nil {
		t.Fatal(err)
	}
	return read("testdata/deadset-ci.yaml"), read("ci-steps.sh"), subs
}

// parseSubstitutions reads ci-steps.subst: tab-separated kind, step, id and
// line, where a "subst" row names the original line and the "with" rows of the
// same step and id, in order, replace it (none drops it).
func parseSubstitutions(text string) ([]substitution, error) {
	var subs []substitution
	index := map[string]int{}
	for n, row := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		fields := strings.SplitN(row, "\t", 4)
		if len(fields) != 4 {
			return nil, fmt.Errorf("ci-steps.subst line %d: want 4 tab-separated fields", n+1)
		}
		key := fields[1] + "\t" + fields[2]
		switch fields[0] {
		case "subst":
			if _, dup := index[key]; dup {
				return nil, fmt.Errorf("ci-steps.subst line %d: %s %s twice", n+1, fields[1], fields[2])
			}
			index[key] = len(subs)
			subs = append(subs, substitution{step: fields[1], line: fields[3]})
		case "with":
			i, ok := index[key]
			if !ok {
				return nil, fmt.Errorf("ci-steps.subst line %d: with before its subst", n+1)
			}
			subs[i].lines = append(subs[i].lines, fields[3])
		default:
			return nil, fmt.Errorf("ci-steps.subst line %d: unknown kind %q", n+1, fields[0])
		}
	}
	return subs, nil
}

func comparePort(yaml, port string, subs []substitution) error {
	yamlLines := strings.Split(yaml, "\n")
	portLines := strings.Split(port, "\n")
	for _, pin := range []string{"DEADSET_VERSION", "DEADSET_GO_VERSION", "DEADSET_TS_VERSION"} {
		want, err := yamlPin(yamlLines, pin)
		if err != nil {
			return err
		}
		if !slices.Contains(portLines, pin+"="+want) {
			return fmt.Errorf("ci-steps.sh does not set %s=%s as deadset-ci.yaml does", pin, want)
		}
	}
	for _, step := range portedSteps {
		ci, err := yamlRun(yamlLines, step)
		if err != nil {
			return err
		}
		for _, s := range subs {
			if s.step != step {
				continue
			}
			if ci, err = substitute(ci, s); err != nil {
				return err
			}
		}
		ported, err := portBody(portLines, step)
		if err != nil {
			return err
		}
		if err := sameLines(step, ci, ported); err != nil {
			return err
		}
	}
	for _, s := range subs {
		if !slices.Contains(portedSteps, s.step) {
			return fmt.Errorf("ci-steps.subst names %q, which ci-steps.sh does not port", s.step)
		}
	}
	return nil
}

var pinLine = regexp.MustCompile(`^\s+([A-Z_]+): (\S+)$`)

func yamlPin(lines []string, name string) (string, error) {
	for _, l := range lines {
		if m := pinLine.FindStringSubmatch(l); m != nil && m[1] == name {
			return m[2], nil
		}
	}
	return "", fmt.Errorf("deadset-ci.yaml sets no %s", name)
}

// yamlRun returns the `run: |` block of the step with this name.
func yamlRun(lines []string, step string) ([]string, error) {
	start := slices.IndexFunc(lines, func(l string) bool {
		return strings.TrimSpace(l) == "- name: "+step
	})
	if start < 0 {
		return nil, fmt.Errorf("deadset-ci.yaml has no step %q", step)
	}
	for i := start + 1; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if strings.HasPrefix(trimmed, "- name: ") {
			break
		}
		if trimmed != "run: |" {
			continue
		}
		indent := len(lines[i]) - len(strings.TrimLeft(lines[i], " "))
		var block []string
		for _, l := range lines[i+1:] {
			if strings.TrimSpace(l) != "" && len(l)-len(strings.TrimLeft(l, " ")) <= indent {
				break
			}
			block = append(block, l)
		}
		for len(block) > 0 && strings.TrimSpace(block[len(block)-1]) == "" {
			block = block[:len(block)-1]
		}
		return block, nil
	}
	return nil, fmt.Errorf("deadset-ci.yaml step %q has no run block", step)
}

func portBody(lines []string, step string) ([]string, error) {
	start := slices.Index(lines, "  # ci-step: "+step)
	if start < 0 {
		return nil, fmt.Errorf("ci-steps.sh has no ci-step marker for %q", step)
	}
	end := slices.Index(lines[start:], "  # ci-step-end")
	if end < 0 {
		return nil, fmt.Errorf("ci-steps.sh step %q has no end marker", step)
	}
	return lines[start+1 : start+end], nil
}

func substitute(block []string, s substitution) ([]string, error) {
	var at []int
	for i, l := range block {
		if normalize(l) == normalize(s.line) {
			at = append(at, i)
		}
	}
	if len(at) != 1 {
		return nil, fmt.Errorf("ci-steps.subst line %q matches %d lines of %q, want 1", s.line, len(at), s.step)
	}
	return slices.Concat(block[:at[0]], s.lines, block[at[0]+1:]), nil
}

// redirectSpace is the space shfmt removes after a redirection operator.
var redirectSpace = regexp.MustCompile(`(>>?|<<<) +`)

// normalize drops what shfmt -i 2 -ci -bn changes when it formats a ci run
// block as a function body: the indentation and the space after >, >> and <<<.
func normalize(l string) string {
	return redirectSpace.ReplaceAllString(strings.TrimSpace(l), "$1")
}

func sameLines(step string, want, got []string) error {
	for i := range max(len(want), len(got)) {
		var w, g string
		if i < len(want) {
			w = normalize(want[i])
		}
		if i < len(got) {
			g = normalize(got[i])
		}
		if w != g {
			return fmt.Errorf("ci-steps.sh step %q line %d is %q, deadset-ci.yaml with the substitutions has %q", step, i+1, g, w)
		}
	}
	return nil
}
