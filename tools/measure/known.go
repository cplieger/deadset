package main

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
)

// The known-failure list of the oracle and the metamorphic checks: one line
// per failure the measurement holds until its fix lands, tab-separated, the
// tool (oracle or metamorphic), the failure's key as the tool lists it, and
// the reason last. A '#' line is a comment. The oracle's key is its verdict,
// leg, target, component and refs; the metamorphic's its verdict, check,
// target and detail, so the target is the fourth field of either.
const (
	toolOracle      = "oracle"
	toolMetamorphic = "metamorphic"
)

// knownEntry is one line of the list, with the key it matches.
type knownEntry struct {
	key, target string
	line        int
}

func readKnown(path, tool string) ([]knownEntry, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("the known-failure list %s: %w", path, err)
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []knownEntry
	scanner := bufio.NewScanner(f)
	for n := 1; scanner.Scan(); n++ {
		text := scanner.Text()
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		fields := strings.Split(text, "\t")
		if why := unknownLine(fields); why != "" {
			return nil, fmt.Errorf("%s:%d: %s", path, n, why)
		}
		if fields[0] == tool {
			out = append(out, knownEntry{key: strings.Join(fields[1:len(fields)-1], "\t"), target: fields[3], line: n})
		}
	}
	return out, scanner.Err()
}

// unknownLine is why a line's fields are none the list holds, or nothing.
func unknownLine(fields []string) string {
	switch {
	case len(fields) < 6 || fields[len(fields)-1] == "":
		return "want the tool, the key and a reason, tab-separated"
	case fields[0] == toolOracle && fields[1] == verdictFalseDead:
		return "an oracle false dead blocks, and no line of the list holds one"
	case fields[0] != toolOracle && fields[0] != toolMetamorphic:
		return fmt.Sprintf("%q is neither tool", fields[0])
	}
	return ""
}

// reconcileKnown is every problem of failures against the entries of tool in
// the list at path: a failure no entry names, and an entry about one of
// checked whose failure the run did not give, stale or changed. An entry
// about a target the run did not check is no problem of this run.
func reconcileKnown(path, tool string, failures, checked []string) ([]string, error) {
	entries, err := readKnown(path, tool)
	if err != nil {
		return nil, err
	}
	var problems []string
	listed := map[string]bool{}
	for _, e := range entries {
		if listed[e.key] {
			problems = append(problems, fmt.Sprintf("%s:%d: listed twice", path, e.line))
		}
		listed[e.key] = true
		if slices.Contains(checked, e.target) && !slices.Contains(failures, e.key) {
			problems = append(problems, fmt.Sprintf("%s:%d: stale or changed, the run gave no such failure: %s", path, e.line, e.key))
		}
	}
	for _, f := range failures {
		if !listed[f] {
			problems = append(problems, "not in "+path+": "+f)
		}
	}
	return problems, nil
}

// printKnown prints the problems of a reconciliation and returns how many.
func printKnown(problems []string) int {
	for _, p := range problems {
		fmt.Println("known-failures: " + strings.ReplaceAll(p, "\t", " "))
	}
	return len(problems)
}
