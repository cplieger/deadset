package corpus

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"strings"

	"github.com/cplieger/deadset/v2/internal/contract"
)

const rulePagesDir = "contract/grammar/analysis"

// errUnknownRule is a fixture citing a rule id no analysis page states.
var errUnknownRule = errors.New("fixture cites a rule id no analysis page states")

var ruleIDPattern = regexp.MustCompile(`\*\*([a-z][a-z-]*\.\d+)\*\*`)

// readRules reads the rule ids every analysis page of the Contract states.
func readRules() (map[string]bool, error) {
	fsys := contract.FS
	entries, err := fs.ReadDir(fsys, rulePagesDir)
	if err != nil {
		return nil, err
	}
	rules := map[string]bool{}
	for _, entry := range entries {
		page, isPage := strings.CutSuffix(entry.Name(), ".md")
		if !isPage {
			continue
		}
		data, err := fs.ReadFile(fsys, path.Join(rulePagesDir, entry.Name()))
		if err != nil {
			return nil, err
		}
		for _, match := range ruleIDPattern.FindAllStringSubmatch(string(data), -1) {
			if id := match[1]; strings.HasPrefix(id, page+".") {
				rules[id] = true
			}
		}
	}
	return rules, nil
}

// checkRules names each rule id a fixture cites that no analysis page states.
func checkRules(fixtures []Fixture, rules map[string]bool) []error {
	var errs []error
	for i := range fixtures {
		expect := &fixtures[i].Expect
		for _, id := range expect.Rules {
			if !rules[id] {
				errs = append(errs, fmt.Errorf("fixture %s: %w: %s", expect.Name, errUnknownRule, id))
			}
		}
	}
	return errs
}
