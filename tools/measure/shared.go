package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// sharedLines are the rows of the fields report-diff.py --shared also
// computes, one tab-separated line each: leg, target, kind, key, before,
// after, sorted. The kinds are missing (key: the side without a report), new,
// gone, raised, lowered, root, component_size and severity.
func sharedLines(out, against string) ([]string, error) {
	var lines []string
	for _, leg := range legs {
		dirs, err := targetDirs(filepath.Join(out, leg))
		if err != nil {
			return nil, err
		}
		for _, target := range dirs {
			dir := filepath.Join(out, leg, filepath.FromSlash(target))
			add := func(kind, key, b, a string) {
				lines = append(lines, strings.Join([]string{leg, target, kind, key, b, a}, "\t"))
			}
			sharedTarget(add, against, sharedReport(filepath.Join(dir, against+".json")), sharedReport(filepath.Join(dir, "head.json")))
		}
	}
	slices.Sort(lines)
	return lines, nil
}

// sharedTarget adds one target's shared lines.
func sharedTarget(add func(kind, key, before, after string), against string, before, after map[string]any) {
	switch {
	case before == nil && after == nil:
		return
	case before == nil:
		add(classMissing, against, "", "")
		return
	case after == nil:
		add(classMissing, headSide, "", "")
		return
	}
	for _, section := range findingSections {
		for _, p := range pairFindings(objects(before[section]), objects(after[section]), sharedCanon, sharedOrder) {
			sharedPairing(add, section+" "+p.key, &p)
		}
	}
}

// sharedPairing adds the shared lines of one finding key.
func sharedPairing(add func(kind, key, before, after string), key string, p *pairing) {
	for _, pair := range p.pairs {
		b, a := sharedAttrs(pair[0]), sharedAttrs(pair[1])
		if rb, ra := confidenceRank(b["confidence"]), confidenceRank(a["confidence"]); ra > rb {
			add("raised", key, canon(b["confidence"]), canon(a["confidence"]))
		} else if ra < rb {
			add("lowered", key, canon(b["confidence"]), canon(a["confidence"]))
		}
		for _, name := range []string{"root", "component_size", "severity"} {
			if canon(b[name]) != canon(a[name]) {
				add(name, key, canon(b[name]), canon(a[name]))
			}
		}
	}
	for _, f := range p.onlyAfter {
		add("new", key, "", canon(f["confidence"]))
	}
	for _, f := range p.onlyBefore {
		add("gone", key, canon(f["confidence"]), "")
	}
}

// sharedReport is a report as report-diff.py reads one: nil where it is absent
// or malformed.
func sharedReport(name string) map[string]any {
	data, err := os.ReadFile(name)
	if err != nil {
		return nil
	}
	doc, err := decodeObject(data)
	if err != nil {
		return nil
	}
	return doc
}

func cmdShared(args []string) (int, error) {
	flags := flag.NewFlagSet("shared", flag.ContinueOnError)
	out := flags.String("out", "", "the measurement directory")
	against := flags.String("against", trioSide, "the side the head is compared with: trio or prev")
	if err := flags.Parse(args); err != nil {
		return 2, fmt.Errorf("%w: %v", errUsage, err)
	}
	if *out == "" {
		return 2, fmt.Errorf("%w: shared needs --out", errUsage)
	}
	lines, err := sharedLines(*out, *against)
	if err != nil {
		return 1, err
	}
	w := bufio.NewWriter(os.Stdout)
	for _, line := range lines {
		fmt.Fprintln(w, line)
	}
	return 0, w.Flush()
}
