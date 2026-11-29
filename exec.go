package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// killGrace is how long a cancelled subprocess gets to exit (and release its
// output pipes) before Wait gives up on it.
const killGrace = 5 * time.Second

// newCmd builds a subprocess that is killed, together with its children,
// when ctx is cancelled.
func newCmd(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Cancel = func() error { return killTree(cmd.Process) }
	cmd.WaitDelay = killGrace
	return cmd
}

// killTree kills p and its descendants. Process.Kill only ends the direct
// child, which for `uv run demucs` would leave the Python process running.
func killTree(p *os.Process) error {
	if runtime.GOOS == "windows" {
		if exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(p.Pid)).Run() == nil {
			return nil
		}
	}
	return p.Kill()
}

// run runs a command with its output going to the terminal.
func run(ctx context.Context, name string, args ...string) error {
	return runCmd(ctx, newCmd(ctx, name, args...))
}

func runCmd(ctx context.Context, cmd *exec.Cmd) error {
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmdErr(ctx, cmd, cmd.Run(), "")
}

// output runs a command and returns its stdout. On failure the error
// includes what the command wrote to stderr.
func output(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := newCmd(ctx, name, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	return out, cmdErr(ctx, cmd, err, stderr.String())
}

func cmdErr(ctx context.Context, cmd *exec.Cmd, err error, stderr string) error {
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	name := filepath.Base(cmd.Path)
	if s := strings.TrimSpace(stderr); s != "" {
		return fmt.Errorf("%s: %w: %s", name, err, s)
	}
	return fmt.Errorf("%s: %w", name, err)
}

// ff formats a time in seconds for ffmpeg.
func ff(f float64) string { return strconv.FormatFloat(f, 'f', 4, 64) }

// exists reports whether path exists. Errors other than "not found" are returned.
func exists(path string) (bool, error) {
	_, err := os.Stat(path)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return false, err
}

// partPath is the temporary name a file is written under before it is
// renamed into place. It keeps the extension so ffmpeg can pick the format.
func partPath(final string) string {
	ext := filepath.Ext(final)
	return strings.TrimSuffix(final, ext) + ".part" + ext
}

// writeAtomic calls write with a temporary path and renames the result to
// final only if write succeeds, so an interrupted run never leaves a
// truncated file under the final name.
func writeAtomic(final string, write func(tmp string) error) error {
	tmp := partPath(final)
	if err := write(tmp); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, final)
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	return writeAtomic(path, func(tmp string) error {
		return os.WriteFile(tmp, data, perm)
	})
}
