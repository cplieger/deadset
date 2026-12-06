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
	"syscall"
	"time"
)

// cmdExec runs one side's command for one target, and records beside its
// outputs its wall time in seconds (<side>.time), its peak resident memory in
// KiB (<side>.rss), and, where it ran past the timeout, "timeout" as its exit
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
	cmd := exec.CommandContext(ctx, command[0], command[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, os.Stdout, os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 10 * time.Second
	start := time.Now()
	err := cmd.Run()
	elapsed := time.Since(start).Seconds()
	record := func(ext, value string) error {
		return os.WriteFile(filepath.Join(*dir, *sideName+ext), []byte(value+"\n"), 0o644)
	}
	if werr := record(".time", strconv.FormatFloat(elapsed, 'f', 3, 64)); werr != nil {
		return 1, werr
	}
	if cmd.ProcessState != nil {
		if usage, ok := cmd.ProcessState.SysUsage().(*syscall.Rusage); ok {
			if werr := record(".rss", strconv.FormatInt(usage.Maxrss, 10)); werr != nil {
				return 1, werr
			}
		}
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return 0, record(".exit", "timeout")
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), nil
	}
	return 0, err
}
