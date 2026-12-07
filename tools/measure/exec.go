package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

// cmdExec runs one side's command for one target, and records beside its
// outputs its wall time in seconds (<side>.time), its peak resident memory in
// KiB (<side>.rss: the larger of the process tree's sampled sum and the
// largest single process the kernel recorded), and, where it ran past the timeout, "timeout" as its exit
// record (<side>.exit), which a hang row reads. The command writes every other
// output, its own exit record among them.
func cmdExec(args []string) (int, error) {
	flags := flag.NewFlagSet("exec", flag.ContinueOnError)
	dir := flags.String("dir", "", "the target's output directory")
	sideName := flags.String("side", "", "the side's name")
	timeout := flags.Duration("timeout", hangFactor*hangSeconds*time.Second, "how long the command may run")
	if err := flags.Parse(args); err != nil {
		return 2, fmt.Errorf("%w: %v", errUsage, err)
	}
	command := flags.Args()
	if *dir == "" || *sideName == "" || len(command) == 0 {
		return 2, fmt.Errorf("%w: exec needs --dir, --side and a command", errUsage)
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, command[0], command[1:]...) //nolint:gosec // running the side command run.sh names is this verb's job
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, os.Stdout, os.Stderr
	killGroup(cmd)
	cmd.WaitDelay = 10 * time.Second
	start := time.Now()
	err := cmd.Start()
	var treePeak int64
	if err == nil {
		done := make(chan struct{})
		sampled := make(chan int64)
		go sampleTree(cmd.Process.Pid, done, sampled)
		err = cmd.Wait()
		close(done)
		treePeak = <-sampled
	}
	elapsed := time.Since(start).Seconds()
	record := func(ext, value string) error {
		return os.WriteFile(filepath.Join(*dir, *sideName+ext), []byte(value+"\n"), 0o600)
	}
	if werr := record(".time", strconv.FormatFloat(elapsed, 'f', 3, 64)); werr != nil {
		return 1, werr
	}
	rss, ok := peakRSS(cmd.ProcessState)
	if ok || treePeak > 0 {
		if werr := record(".rss", strconv.FormatInt(max(rss, treePeak), 10)); werr != nil {
			return 1, werr
		}
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return 0, record(".exit", "timeout")
	}
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return exitErr.ExitCode(), nil
	}
	return 0, err
}
