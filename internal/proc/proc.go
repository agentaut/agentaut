// Package proc finds the agents that are open in a terminal.
package proc

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Process is a running program.
type Process struct {
	PID     int
	Started time.Time
}

// Windows returns the processes that show a program in a terminal, by the
// folder they work in. background holds the subcommands that show nothing.
func Windows(program string, background ...string) map[string][]Process {
	open := map[string][]Process{}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return open
	}
	boot := bootTime()
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		at := filepath.Join("/proc", e.Name())
		cmdline, err := os.ReadFile(filepath.Join(at, "cmdline"))
		if err != nil || !isWindow(strings.Split(string(cmdline), "\x00"), program, background) {
			continue
		}
		if dir, err := os.Readlink(filepath.Join(at, "cwd")); err == nil {
			stat, _ := os.ReadFile(filepath.Join(at, "stat"))
			open[dir] = append(open[dir], Process{pid, boot.Add(sinceBoot(stat))})
		}
	}
	return open
}

// isWindow accepts the native program only. The npm launcher is its parent in
// the same window.
func isWindow(args []string, program string, background []string) bool {
	return filepath.Base(args[0]) == program && !slices.ContainsFunc(args[1:], func(a string) bool {
		return slices.Contains(background, a)
	})
}

func bootTime() time.Time {
	data, _ := os.ReadFile("/proc/stat")
	for line := range strings.Lines(string(data)) {
		if sec, ok := strings.CutPrefix(line, "btime "); ok {
			n, _ := strconv.ParseInt(strings.TrimSpace(sec), 10, 64)
			return time.Unix(n, 0)
		}
	}
	return time.Time{}
}

// sinceBoot reads the start time from /proc/PID/stat: field 22, in hundredths
// of a second. The name in field 2 may contain spaces.
func sinceBoot(stat []byte) time.Duration {
	fields := bytes.Fields(stat[bytes.LastIndexByte(stat, ')')+1:])
	if len(fields) < 20 {
		return 0
	}
	n, _ := strconv.ParseInt(string(fields[19]), 10, 64)
	return time.Duration(n) * 10 * time.Millisecond
}
