// Package protocorpus answers the conformance corpus through the proto reader in
// process, for the tests that run the corpus.
package protocorpus

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/cplieger/deadset/v2/internal/facts"
	"github.com/cplieger/deadset/v2/internal/frontend"
	schema "github.com/cplieger/deadset/v2/internal/frontends/proto"
	"github.com/cplieger/deadset/v2/internal/host/suppress"
	"github.com/cplieger/deadset/v2/internal/report"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// Version is the version the reader answers the corpus at, so the results
// document is the same at every build.
const Version = "0.0.0-devel"

// Answer is the proto reader's command line as the corpus runner drives it:
// analyze and print-retained, answered in process.
func Answer(ctx context.Context, dir string, args []string) (stdout []byte, stderr string, code int) {
	if len(args) == 0 {
		return nil, "no verb", vocab.ExitUsage
	}
	switch args[0] {
	case "print-retained":
		return nil, "", vocab.ExitClean
	case "analyze":
		var diagnostics bytes.Buffer
		exit := analyze(ctx, dir, args[1:], &diagnostics)
		return nil, diagnostics.String(), exit
	}
	return nil, "unknown verb " + args[0], vocab.ExitUsage
}

func analyze(ctx context.Context, dir string, args []string, stderr io.Writer) int {
	set := flag.NewFlagSet("analyze", flag.ContinueOnError)
	target, config, reportPath, factsPath := set.String("target", ".", ""), set.String("config", "", ""), set.String("report", "", ""), set.String("facts", "", "")
	set.String("scope", "", "")
	transfer := set.String("graph-transfer", "", "")
	if err := set.Parse(args); err != nil {
		return vocab.ExitUsage
	}
	data, err := os.ReadFile(*config)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return vocab.ExitFailure
	}
	settings, err := schema.ParseSettings(data)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return vocab.ExitUsage
	}
	result, err := schema.Read(ctx, &schema.Input{Target: filepath.Join(dir, *target), Root: *target, Version: Version, Settings: settings})
	var setup *schema.SetupError
	switch {
	case errors.As(err, &setup):
		fmt.Fprintf(stderr, "%s%s\n", vocab.SetupFailurePrefix, setup.Error())
		return vocab.ExitFailure
	case errors.Is(err, suppress.ErrMalformed):
		fmt.Fprintln(stderr, err)
		return vocab.ExitUsage
	case err != nil:
		fmt.Fprintln(stderr, err)
		return vocab.ExitFailure
	}
	if err := write(*reportPath, func(w io.Writer) error { return report.Encode(w, result.Report) }); err != nil {
		fmt.Fprintln(stderr, err)
		return vocab.ExitFailure
	}
	if *factsPath != "" {
		if err := write(*factsPath, func(w io.Writer) error { return facts.Encode(w, result.Facts) }); err != nil {
			fmt.Fprintln(stderr, err)
			return vocab.ExitFailure
		}
	}
	if *transfer != "" {
		if err := writeGraph(*transfer, result); err != nil {
			fmt.Fprintln(stderr, err)
			return vocab.ExitFailure
		}
	}
	if len(result.Report.Findings) > 0 {
		return vocab.ExitFindings
	}
	return vocab.ExitClean
}

func write(path string, encode func(io.Writer) error) error {
	var b bytes.Buffer
	if err := encode(&b); err != nil {
		return err
	}
	return os.WriteFile(path, b.Bytes(), 0o600)
}

// writeGraph writes the reading's graph transfer to path as frames, and the
// readings the plan expects to path.plan, one JSON array.
func writeGraph(path string, result *schema.Result) error {
	var frames bytes.Buffer
	expected, err := result.Emit(frontend.NewWriter(&frames))
	if err != nil {
		return err
	}
	plan, err := json.Marshal(expected)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, frames.Bytes(), 0o600); err != nil {
		return err
	}
	return os.WriteFile(path+".plan", plan, 0o600)
}
