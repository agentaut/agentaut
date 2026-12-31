// Package ui draws the terminal screen.
package ui

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/agentaut/agentaut/internal/session"
	"github.com/agentaut/agentaut/internal/window"
)

const (
	refreshEvery = time.Second
	frameEvery   = 100 * time.Millisecond
	noteFor      = 6 * time.Second
	listTimeout  = 10 * time.Second
)

// Source is one place sessions come from.
type Source interface {
	List(context.Context) ([]session.Session, error)
}

// Run shows the screen until the user quits.
func Run(sources []Source) error {
	_, err := tea.NewProgram(newModel(sources)).Run()
	return err
}

type (
	refreshMsg int // index of the source to read again
	listMsg    struct {
		source int
		list   []session.Session
		err    error
	}
	frameMsg struct{}
	noteMsg  struct {
		text string
		bad  bool
	}
	clearNoteMsg int
)

type model struct {
	sources []Source
	lists   [][]session.Session // last good answer of each source
	errs    []error
	loaded  []bool

	all      []session.Session // every session, sorted
	shown    []session.Session // the ones that match the search
	selected string            // key, so the choice survives a new order

	width, height int
	theme         theme
	frame         int
	animating     bool
	search        textinput.Model
	help          bool
	note          noteMsg
	noteID        int
	now           func() time.Time
}

func newModel(sources []Source) *model {
	in := textinput.New()
	in.Prompt = "/ "
	in.Placeholder = "name, folder, claude, codex…"
	return &model{
		sources: sources,
		lists:   make([][]session.Session, len(sources)),
		errs:    make([]error, len(sources)),
		loaded:  make([]bool, len(sources)),
		theme:   newTheme(true),
		search:  in,
		now:     time.Now,
	}
}

func (m *model) Init() tea.Cmd {
	cmds := []tea.Cmd{tea.RequestBackgroundColor}
	for i := range m.sources {
		cmds = append(cmds, m.read(i))
	}
	return tea.Batch(cmds...)
}

func (m *model) read(i int) tea.Cmd {
	src := m.sources[i]
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
		defer cancel()
		list, err := src.List(ctx)
		return listMsg{i, list, err}
	}
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.search.SetWidth(max(10, msg.Width-8))
	case tea.BackgroundColorMsg:
		m.theme = newTheme(msg.IsDark())
	case refreshMsg:
		return m, m.read(int(msg))
	case listMsg:
		m.loaded[msg.source], m.errs[msg.source] = true, msg.err
		if msg.err == nil {
			m.lists[msg.source] = msg.list
		}
		m.arrange()
		again := tea.Tick(refreshEvery, func(time.Time) tea.Msg { return refreshMsg(msg.source) })
		return m, tea.Batch(again, m.animate())
	case frameMsg:
		m.frame++
		m.animating = false
		return m, m.animate()
	case noteMsg:
		m.note = msg
		m.noteID++
		id := m.noteID
		return m, tea.Tick(noteFor, func(time.Time) tea.Msg { return clearNoteMsg(id) })
	case clearNoteMsg:
		if int(msg) == m.noteID {
			m.note = noteMsg{}
		}
	case tea.KeyPressMsg:
		return m, m.key(msg)
	case tea.MouseWheelMsg:
		if msg.Button == tea.MouseWheelUp {
			m.move(-1)
		} else if msg.Button == tea.MouseWheelDown {
			m.move(1)
		}
	case tea.MouseClickMsg:
		return m, m.click(msg)
	default:
		var cmd tea.Cmd
		m.search, cmd = m.search.Update(msg)
		return m, cmd
	}
	return m, nil
}

// animate keeps the spinner turning only while something is working.
func (m *model) animate() tea.Cmd {
	working := slices.ContainsFunc(m.all, func(s session.Session) bool { return s.State == session.Working })
	if m.animating || !working {
		return nil
	}
	m.animating = true
	return tea.Tick(frameEvery, func(time.Time) tea.Msg { return frameMsg{} })
}

func (m *model) key(msg tea.KeyPressMsg) tea.Cmd {
	k := msg.String()
	if k == "ctrl+c" {
		return tea.Quit
	}
	if m.help {
		m.help = false
		return nil
	}
	if m.search.Focused() {
		switch k {
		case "enter":
			m.search.Blur()
			return nil
		case "esc":
			m.search.Blur()
			m.search.SetValue("")
			m.arrange()
			return nil
		case "up", "down":
		default:
			var cmd tea.Cmd
			before := m.search.Value()
			m.search, cmd = m.search.Update(msg)
			m.arrange()
			if m.search.Value() != before {
				m.move(-len(m.shown)) // to the first match
			}
			return cmd
		}
	}
	switch k {
	case "q":
		return tea.Quit
	case "up", "k":
		m.move(-1)
	case "down", "j":
		m.move(1)
	case "home", "g":
		m.move(-len(m.shown))
	case "end", "G":
		m.move(len(m.shown))
	case "tab":
		m.nextAsk(1)
	case "shift+tab":
		m.nextAsk(-1)
	case "enter":
		return m.open()
	case "/":
		return m.search.Focus()
	case "esc":
		m.search.SetValue("")
		m.arrange()
	case "?":
		m.help = true
	}
	return nil
}

func (m *model) click(msg tea.MouseClickMsg) tea.Cmd {
	if m.help {
		m.help = false
		return nil
	}
	if msg.Button != tea.MouseLeft {
		return nil
	}
	i := m.sessionAt(msg.X, msg.Y)
	if i < 0 {
		return nil
	}
	if key := m.shown[i].Key(); key != m.selected {
		m.selected = key
		return nil
	}
	return m.open() // a click on the selected session opens it
}

// arrange rebuilds the visible list after new data or a new search.
func (m *model) arrange() {
	before := m.index()
	m.all = slices.Concat(m.lists...)
	session.Sort(m.all)
	words := strings.Fields(strings.ToLower(m.search.Value()))
	m.shown = nil
	for _, s := range m.all {
		text := strings.ToLower(strings.Join([]string{s.Title, session.ShortDir(s.Dir), string(s.Tool), s.State.String(), s.Activity}, " "))
		if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) }) {
			m.shown = append(m.shown, s)
		}
	}
	if len(m.shown) > 0 && m.index() < 0 { // the selected session is gone
		m.selected = m.shown[min(max(before, 0), len(m.shown)-1)].Key()
	}
}

// index is the position of the selected session, or -1.
func (m *model) index() int {
	return slices.IndexFunc(m.shown, func(s session.Session) bool { return s.Key() == m.selected })
}

func (m *model) current() (session.Session, bool) {
	if i := m.index(); i >= 0 {
		return m.shown[i], true
	}
	return session.Session{}, false
}

func (m *model) move(by int) {
	if len(m.shown) > 0 {
		m.selected = m.shown[min(max(m.index()+by, 0), len(m.shown)-1)].Key()
	}
}

// nextAsk selects the next session that needs you, wrapping around.
func (m *model) nextAsk(step int) {
	n := len(m.shown)
	for i := 1; i <= n; i++ {
		s := m.shown[((m.index()+i*step)%n+n)%n]
		if s.State == session.NeedsYou {
			m.selected = s.Key()
			return
		}
	}
}

// open shows the window that runs the session. A background session has no
// window, so it opens here instead.
func (m *model) open() tea.Cmd {
	s, ok := m.current()
	if !ok {
		return nil
	}
	if s.JobID != "" {
		return tea.ExecProcess(exec.Command("claude", "attach", s.JobID), func(err error) tea.Msg {
			if err != nil {
				return noteMsg{"Could not open the session: " + err.Error(), true}
			}
			return noteMsg{}
		})
	}
	return func() tea.Msg {
		err := window.Focus(context.Background(), s)
		switch {
		case err == nil:
			return noteMsg{fmt.Sprintf("Opened %s", s.Title), false}
		case errors.Is(err, window.ErrNotFound) && s.Tool == session.Codex:
			return noteMsg{"No open window. Continue it with: codex resume " + s.ID, true}
		}
		return noteMsg{session.Line(err.Error()), true}
	}
}
