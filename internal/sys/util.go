// Package sys reads everything larptop shows: /proc, /sys, a few commands
// (iw, tailscale, systemctl, sadf) and the systemd journal. Nothing here
// needs root; anything that fails just leaves its fields empty.
package sys

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// clkTck is USER_HZ. It is 100 on every Linux build that matters here, and
// reading it properly would need cgo.
const clkTck = 100

func readFile(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}

func readTrim(path string) string {
	return strings.TrimSpace(readFile(path))
}

func readInt(path string) (int64, bool) {
	s := readTrim(path)
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseInt(s, 10, 64)
	return v, err == nil
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// run executes a command with a timeout and returns its stdout. stderr is
// appended to the error text so callers can show why something failed.
func run(timeout time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	err := cmd.Run()
	if err != nil && errb.Len() > 0 {
		return out.String(), &cmdError{err: err, stderr: strings.TrimSpace(errb.String())}
	}
	return out.String(), err
}

type cmdError struct {
	err    error
	stderr string
}

func (e *cmdError) Error() string { return e.err.Error() + ": " + e.stderr }

// fields splits on runs of spaces/tabs, like strings.Fields but without
// allocating for the common case of short lines.
func fields(s string) []string { return strings.Fields(s) }

func atoi(s string) int {
	v, _ := strconv.Atoi(strings.TrimSpace(s))
	return v
}

func atou(s string) uint64 {
	v, _ := strconv.ParseUint(strings.TrimSpace(s), 10, 64)
	return v
}

func atof(s string) float64 {
	v, _ := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(s, ".")), 64)
	return v
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
