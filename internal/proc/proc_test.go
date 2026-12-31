package proc

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestIsWindow(t *testing.T) {
	for _, c := range []struct {
		args []string
		want bool
	}{
		{[]string{"/usr/bin/codex", ""}, true},
		{[]string{"codex", "resume", "1", ""}, true},
		{[]string{"codex", "-c", "a=b", "app-server", ""}, false},
		{[]string{"node", "/usr/bin/codex", ""}, false},
		{[]string{""}, false},
	} {
		if got := isWindow(c.args, "codex", []string{"app-server"}); got != c.want {
			t.Errorf("%q: got %v", c.args, got)
		}
	}
}

func TestWindowsFindsThisProcess(t *testing.T) {
	dir, _ := os.Getwd()
	found := Windows(filepath.Base(os.Args[0]))[dir]
	if len(found) != 1 || found[0].PID != os.Getpid() {
		t.Fatalf("got %v", found)
	}
	if age := time.Since(found[0].Started); age < -2*time.Second || age > 10*time.Minute {
		t.Errorf("started %v ago", age)
	}
}
