// Command measure compares what two builds of deadset publish for the same
// targets in run.sh's output layout: diff writes the TSV rows between the head
// and one other side and exits 1 on a blocking row; shared writes the rows
// report-diff.py --shared also computes; verdict exits 1 unless every output is
// present, no row blocks, both comparators agree and every run measured the
// head; render-corpus writes the corpus renderings; exec runs and times one
// side's command; pair builds a tag's executables or checks a rebuild of them;
// oracle deletes each changed unit the head advertises and builds and tests
// what is left; metamorphic reruns the head over transformed targets.
package main

import (
	"errors"
	"fmt"
	"os"
)

// errUsage is a command line the program cannot act on.
var errUsage = errors.New("usage")

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: measure diff|shared|verdict|render-corpus|exec|pair|oracle|metamorphic [options]")
		return 2
	}
	commands := map[string]func([]string) (int, error){
		"diff":          cmdDiff,
		"shared":        cmdShared,
		"verdict":       cmdVerdict,
		"render-corpus": cmdRenderCorpus,
		"exec":          cmdExec,
		"pair":          cmdPair,
		"oracle":        cmdOracle,
		"metamorphic":   cmdMetamorphic,
	}
	command, ok := commands[args[0]]
	if !ok {
		fmt.Fprintf(os.Stderr, "measure: unknown command %q\n", args[0])
		return 2
	}
	code, err := command(args[1:])
	if err != nil {
		fmt.Fprintf(os.Stderr, "measure %s: %v\n", args[0], err)
		if errors.Is(err, errUsage) {
			return 2
		}
		return max(code, 1)
	}
	return code
}
