package window

import (
	"os"
	"testing"
)

func TestBestPicksTheWindowThatNamesTheSession(t *testing.T) {
	list := []target{
		{address: "1", title: "zsh"},
		{address: "2", title: "[ . ] Action Required | Request approval to write file | work"},
		{address: "3", title: "✳ Rewrite the install gui…"},
		{address: "4", title: "Request approval | work"},
	}
	for _, c := range []struct {
		title, address string
		ok             bool
	}{
		{"Request approval to write file", "2", true},
		{"Request approval", "4", true},
		{"Request approval to write", "1", false}, // closed; a similar name is not enough
		{"Rewrite the install guide", "3", true},
		{"", "1", false},
	} {
		if got, ok := best(list, c.title); got.address != c.address || ok != c.ok {
			t.Errorf("best(%q) = %s, %v; want %s, %v", c.title, got.address, ok, c.address, c.ok)
		}
	}
}

func TestParent(t *testing.T) {
	if got := parent(os.Getpid()); got != os.Getppid() {
		t.Errorf("parent = %d, want %d", got, os.Getppid())
	}
	if got := parent(-1); got != 0 {
		t.Errorf("parent of a missing process = %d", got)
	}
}
