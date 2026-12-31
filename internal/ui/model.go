// Package ui draws the terminal screen.
package ui

import (
	"context"
	"image/color"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/agentaut/agentaut/internal/agent"
	"github.com/agentaut/agentaut/internal/claude"
	"github.com/agentaut/agentaut/internal/host"
	"github.com/agentaut/agentaut/internal/session"
)

const (
	refreshEvery = time.Second
	frameEvery   = 100 * time.Millisecond
	noteFor      = 6 * time.Second
	listTimeout  = 10 * time.Second
	typedOn      = time.Second // a pause this long ends the typing for a session
)

// Source is one place sessions come from.
type Source interface {
	List(context.Context) ([]session.Session, error)
}

// Run shows the screen until the user quits. Sessions run in srv, which may be
// nil when there is no way to run any.
func Run(sources []Source, srv *host.Server, agents []agent.Agent) error {
	if srv != nil {
		sources = append([]Source{host.NewSource(srv)}, sources...)
	}
	m := newModel(sources)
	m.host = srv
	for _, a := range agents {
		m.agents = append(m.agents, choice{Agent: a, checking: true})
	}
	_, err := tea.NewProgram(m).Run()
	if m.term != nil {
		m.term.Close()
	}
	return err
}

type (
	refreshMsg int // index of the source to read again
	listMsg    struct {
		source int
		list   []session.Session
		err    error
		extra  bool  // read between two refreshes
		number int64 // reads that began later have a higher one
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
	reads   atomic.Int64
	newest  []int64 // number of the read behind each list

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

	host   *host.Server
	agents []choice
	start  *starter   // the box that starts a session, when open
	term   *host.Term // the screen of the selected session, when it runs here
	termAt rect
	typing bool      // keys go to the session
	lost   time.Time // when a session ended under the user's fingers
	asking *question
	wanted string // session that just started, to show as soon as it is listed

	foreground, background color.Color // of the terminal Agentaut runs in
	now                    func() time.Time
}

func newModel(sources []Source) *model {
	in := textinput.New()
	in.Prompt = "/ "
	in.Placeholder = "name, folder, agent…"
	return &model{
		sources: sources,
		lists:   make([][]session.Session, len(sources)),
		errs:    make([]error, len(sources)),
		loaded:  make([]bool, len(sources)),
		newest:  make([]int64, len(sources)),
		theme:   newTheme(true),
		search:  in,
		now:     time.Now,
	}
}

func (m *model) Init() tea.Cmd {
	cmds := []tea.Cmd{tea.RequestBackgroundColor, tea.RequestForegroundColor}
	for i := range m.sources {
		cmds = append(cmds, m.read(i))
	}
	for i := range m.agents {
		cmds = append(cmds, m.check(i))
	}
	return tea.Batch(cmds...)
}

func (m *model) read(i int) tea.Cmd {
	src := m.sources[i]
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
		defer cancel()
		number := m.reads.Add(1)
		list, err := src.List(ctx)
		return listMsg{source: i, list: list, err: err, number: number}
	}
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	cmd := m.update(msg)
	return m, tea.Batch(cmd, m.showTerm())
}

func (m *model) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.search.SetWidth(max(10, msg.Width-8))
	case tea.BackgroundColorMsg:
		m.theme, m.background = newTheme(msg.IsDark()), msg.Color
	case tea.ForegroundColorMsg:
		m.foreground = msg.Color
	case refreshMsg:
		return m.read(int(msg))
	case listMsg:
		if msg.number >= m.newest[msg.source] { // two reads can overlap
			m.newest[msg.source] = msg.number
			m.loaded[msg.source], m.errs[msg.source] = true, msg.err
			if msg.err == nil {
				m.lists[msg.source] = msg.list
			}
			m.arrange()
		}
		if msg.extra {
			return m.animate()
		}
		again := tea.Tick(refreshEvery, func(time.Time) tea.Msg { return refreshMsg(msg.source) })
		return tea.Batch(again, m.animate())
	case frameMsg:
		m.frame++
		m.animating = false
		return m.animate()
	case noteMsg:
		m.note = msg
		m.noteID++
		id := m.noteID
		return tea.Tick(noteFor, func(time.Time) tea.Msg { return clearNoteMsg(id) })
	case clearNoteMsg:
		if int(msg) == m.noteID {
			m.note = noteMsg{}
		}
	case termMsg:
		return m.termChanged(msg)
	case startedMsg:
		return m.started(msg)
	case checkedMsg:
		m.agents[msg.agent].status, m.agents[msg.agent].checking = msg.status, false
	case tea.KeyPressMsg:
		return m.key(msg)
	case tea.PasteMsg:
		return m.paste(msg)
	case tea.MouseMsg:
		return m.mouse(msg)
	default:
		var cmd tea.Cmd
		if m.start != nil {
			m.start.dir, cmd = m.start.dir.Update(msg)
		} else {
			m.search, cmd = m.search.Update(msg)
		}
		return cmd
	}
	return nil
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
	if m.typing && m.term != nil {
		if k == leaveKey {
			m.typing = false
			return nil
		}
		m.term.Key(uv.Key(msg))
		return nil
	}
	if now := m.now(); now.Sub(m.lost) < typedOn {
		m.lost = now // still the text meant for the session, not commands
		return nil
	}
	if k == "ctrl+c" {
		return tea.Quit
	}
	if m.start != nil {
		return m.startKey(msg)
	}
	if q := m.asking; q != nil {
		m.asking = nil
		if k == "y" {
			return q.do
		}
		return nil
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
	case "enter", "right", leaveKey:
		return m.open()
	case "n":
		return m.newSession(false)
	case "r":
		return m.newSession(true)
	case "x":
		s, _ := m.current()
		if s.Ended {
			return m.stop(s.Host)
		}
		if s.Host != "" {
			m.asking = &question{"End this session and the program in it?", "end it", m.stop(s.Host)}
		}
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

// arrange rebuilds the visible list after new data or a new search.
func (m *model) arrange() {
	before := m.index()
	m.all = session.Merge(slices.Concat(m.lists...))
	session.Sort(m.all)
	words := strings.Fields(strings.ToLower(m.search.Value()))
	m.shown = nil
	for _, s := range m.all {
		text := strings.ToLower(strings.Join([]string{s.Title, session.ShortDir(s.Dir), string(s.Tool), s.State.String(), s.Activity}, " "))
		if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) }) {
			m.shown = append(m.shown, s)
		}
	}
	if m.wanted != "" && slices.ContainsFunc(m.shown, func(s session.Session) bool { return s.Host == m.wanted }) {
		m.selected = "host:" + m.wanted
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

// open moves the keyboard into the session.
func (m *model) open() tea.Cmd {
	s, ok := m.current()
	switch {
	case !ok:
		return nil
	case m.host == nil:
		return m.cannotRun()
	case s.Host != "":
		m.typeHere()
		return nil
	case s.JobID != "":
		return m.run(host.Spec{Tool: string(s.Tool), ID: s.ID, Dir: s.Dir, Args: []string{"claude", "attach", s.JobID}})
	case s.Tool == session.Codex: // its windows share one service, so both show the same session
		return m.run(host.Spec{Tool: string(s.Tool), ID: s.ID, Dir: s.Dir, Args: []string{"codex", "resume", s.ID}})
	case s.Tool == session.OpenCode: // the same
		return m.run(host.Spec{Tool: string(s.Tool), ID: s.ID, Dir: s.Dir, Args: []string{"opencode", "--session", s.ID}})
	case s.LastPrompt == "":
		return note("Nothing was said in that session yet. Press n to start one here.", true)
	case s.State == session.Working || s.State == session.NeedsYou:
		return note(claude.ErrBusy.Error(), true)
	}
	m.asking = &question{"Move it here? It closes in the other window. Unsent text and commands still running there are lost.", "move it", m.bring(s)}
	return nil
}

// typeHere gives the keyboard to the selected session. It also ends the search:
// a session that no longer matches would leave the list, and the rest of the
// text would be taken as commands.
func (m *model) typeHere() {
	if s, _ := m.current(); m.term == nil || s.Ended {
		return
	}
	m.typing = true
	m.search.SetValue("")
	m.arrange()
}

// stopTyping takes the keyboard back when the user did not ask for it.
func (m *model) stopTyping() {
	if m.typing {
		m.typing, m.lost = false, m.now()
	}
}

// question is asked in the footer. Only "y" does it.
type question struct {
	text, yes string
	do        tea.Cmd
}
