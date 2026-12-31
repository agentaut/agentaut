package host

import (
	"testing"

	"github.com/charmbracelet/ultraviolet"
)

func TestKeysReachTheProgram(t *testing.T) {
	s := server(t)
	term := attach(t, s, start(t, s, "sh", "-c", "stty raw -echo; echo up; exec cat -v"))
	waitFor(t, term, "up")
	for _, k := range []struct {
		key  uv.Key
		want string
	}{
		{uv.Key{Code: uv.KeyEnter, Mod: uv.ModShift}, "^[[13;2u"},
		{uv.Key{Code: 'c', Mod: uv.ModCtrl}, "^C"},
		{uv.Key{Code: 'b', Mod: uv.ModCtrl}, "^B"},
		{uv.Key{Code: uv.KeyEscape}, "^["},
		{uv.Key{Code: uv.KeyUp}, "^[[A"},
		{uv.Key{Code: uv.KeyTab, Mod: uv.ModShift}, "^[[Z"},
		{uv.Key{Code: 'x', Mod: uv.ModAlt}, "^[x"},
	} {
		term.Key(k.key)
		waitFor(t, term, k.want)
	}
}

func TestKeysRightAfterAttaching(t *testing.T) {
	s := server(t)
	name := start(t, s, "sh", "-c", "stty raw -echo; echo up; exec cat -v")
	waitFor(t, attach(t, s, name), "up")
	for range 5 {
		term := attach(t, s, name)
		for _, r := range "dc" {
			term.Key(uv.Key{Code: r, Mod: uv.ModCtrl})
		}
		term.Key(uv.Key{Code: 'z', Text: "z"})
		waitFor(t, term, "^D^Cz")
		term.Key(uv.Key{Code: '\\', Text: "\\"})
		term.Close()
	}
}
