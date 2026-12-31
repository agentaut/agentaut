package codex

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// OpenWindows returns the processes that show Codex in a terminal, by the
// folder they work in.
func OpenWindows() map[string][]int {
	open := map[string][]int{}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return open
	}
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		cmdline, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err != nil || !isWindow(strings.Split(string(cmdline), "\x00")) {
			continue
		}
		if dir, err := os.Readlink(filepath.Join("/proc", e.Name(), "cwd")); err == nil {
			open[dir] = append(open[dir], pid)
		}
	}
	return open
}

// isWindow accepts the native program only. The npm launcher is its parent in
// the same window.
func isWindow(args []string) bool {
	return filepath.Base(args[0]) == "codex" && !slices.ContainsFunc(args[1:], func(a string) bool {
		return a == "app-server" || a == "exec" || a == "mcp-server"
	})
}
