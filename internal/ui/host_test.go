package ui

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/agentaut/agentaut/internal/agent"
	"github.com/agentaut/agentaut/internal/host"
	"github.com/agentaut/agentaut/internal/session"
)

// drive runs the program as Bubble Tea would, without a terminal.
type drive struct {
	t    *testing.T
	m    *model
	msgs chan tea.Msg
}

func newDrive(t *testing.T) *drive {
	t.Helper()
	t.Setenv("AGENTAUT_TMUX", "agentaut-test-ui")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("SHELL", "/bin/cat") // a "terminal" that repeats what is typed
	t.Setenv("PATH", "/usr/local/bin:/usr/bin:/bin")
	srv, err := host.New()
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", "agentaut-test-ui", "kill-server").Run() })
	m := newModel([]Source{host.NewSource(srv)})
	m.host = srv
	all := agent.Installed()
	m.agents = []choice{{Agent: all[len(all)-1], status: agent.Ready}}
	d := &drive{t, m, make(chan tea.Msg, 100)}
	d.do(m.Init())
	d.send(tea.WindowSizeMsg{Width: 120, Height: 30})
	return d
}

func (d *drive) do(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() {
		switch msg := cmd().(type) {
		case nil:
		case tea.BatchMsg:
			for _, c := range msg {
				d.do(c)
			}
		default:
			select {
			case d.msgs <- msg:
			case <-time.After(5 * time.Second): // the test is over
			}
		}
	}()
}

func (d *drive) send(msg tea.Msg) {
	_, cmd := d.m.Update(msg)
	d.do(cmd)
}

func (d *drive) until(text string) {
	d.t.Helper()
	deadline := time.After(8 * time.Second)
	for !strings.Contains(ansi.Strip(d.m.render()), text) {
		select {
		case msg := <-d.msgs:
			d.send(msg)
		case <-deadline:
			d.t.Fatalf("no %q on screen:\n%s", text, ansi.Strip(d.m.render()))
		}
	}
}

func (d *drive) keys(keys ...rune) {
	for _, r := range keys {
		k := tea.KeyPressMsg{Code: r}
		if r >= ' ' && r < tea.KeyUp {
			k.Text = string(r)
		}
		d.send(k)
	}
}

func TestStartTypeLeaveAndEnd(t *testing.T) {
	d := newDrive(t)
	d.until("Press n to start one")
	d.keys('n')
	d.until("New session")
	d.keys(tea.KeyEnter)
	d.until("Folder for Terminal")
	d.keys([]rune("/no/such/folder")...)
	d.keys(tea.KeyEnter)
	d.until("There is no folder")
	d.keys(tea.KeyEscape, tea.KeyEnter)
	d.keys([]rune(t.TempDir())...)
	d.keys(tea.KeyEnter)
	d.until("back to the list")

	d.keys([]rune("q? hello")...) // q and ? are text here, not commands
	d.until("q? hello")
	d.send(tea.PasteMsg{Content: "pasted ✳"})
	d.until("q? hellopasted ✳")
	d.send(tea.WindowSizeMsg{Width: 60, Height: 24})
	d.until("hellopasted")
	d.send(tea.WindowSizeMsg{Width: 120, Height: 30})

	d.send(tea.KeyPressMsg{Code: ']', Mod: tea.ModCtrl})
	d.until("enter to type")
	d.keys('x')
	d.until("End this session")
	d.keys('n') // anything but y keeps it
	d.until("enter to type")
	d.keys('x', 'y')
	d.until("Press n to start one")
}

func TestTypingStaysInTheSession(t *testing.T) {
	d := newDrive(t)
	d.until("Press n to start one")
	d.keys('n')
	d.keys(tea.KeyEnter)
	d.keys([]rune(t.TempDir())...)
	d.keys(tea.KeyEnter)
	d.until("back to the list")
	d.send(tea.KeyPressMsg{Code: ']', Mod: tea.ModCtrl})
	mine := d.m.selected

	// Another session, so that the selection has somewhere to go.
	d.m.sources = append(d.m.sources, nil)
	d.m.lists = append(d.m.lists, []session.Session{{ID: "other", Tool: session.Claude, Title: "Other", State: session.NeedsYou}})
	d.m.newest = append(d.m.newest, 0)
	d.m.arrange()
	d.m.selected = mine
	d.keys('/')
	d.keys([]rune("ready")...)
	d.keys(tea.KeyEnter, tea.KeyEnter)
	d.until("back to the list")
	d.m.lists[0] = slices.Clone(d.m.lists[0])
	d.m.lists[0][0].State = session.NeedsYou // it no longer matches the search
	d.m.arrange()
	d.keys([]rune("xyq")...)
	d.until("xyq")
	if !d.m.typing || d.m.selected != mine {
		t.Fatalf("typing %v, selected %s", d.m.typing, d.m.selected)
	}

	// The program ends in the middle of a word: the rest is not a command.
	d.keys(tea.KeyEnter)
	d.send(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	for start := time.Now(); d.m.typing && time.Since(start) < 5*time.Second; {
		d.send(<-d.msgs)
	}
	d.keys('?', 'n')
	if d.m.typing || d.m.help || d.m.start != nil {
		t.Errorf("text was taken as commands: typing %v, help %v, start %v\n%s", d.m.typing, d.m.help, d.m.start != nil, ansi.Strip(d.m.render()))
	}
	d.m.lost = time.Time{}
	d.keys('?')
	if !d.m.help {
		t.Error("keys do not work again")
	}
}

func TestAnOlderReadIsDropped(t *testing.T) {
	m := newModel([]Source{Demo{}})
	now := []session.Session{{ID: "new"}}
	m.update(listMsg{number: 2, list: now})
	m.update(listMsg{number: 1, list: nil})
	if len(m.all) != 1 {
		t.Error("the older list won")
	}
}
