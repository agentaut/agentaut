package ui

import (
	"context"
	"encoding/base64"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/agentaut/agentaut/internal/claude"
	"github.com/agentaut/agentaut/internal/host"
	"github.com/agentaut/agentaut/internal/session"
)

// leaveKey takes the keyboard back from a session. Programs rarely use it.
const leaveKey = "ctrl+]"

// frameGap limits how often a busy session is drawn again.
const frameGap = 8 * time.Millisecond

type (
	termMsg struct {
		term *host.Term
		open bool
	}
	startedMsg struct {
		name string
		err  error
	}
	rect struct{ x, y, w, h int }
)

func (r rect) holds(x, y int) bool { return x >= r.x && x < r.x+r.w && y >= r.y && y < r.y+r.h }

func note(text string, bad bool) tea.Cmd {
	return func() tea.Msg { return noteMsg{text, bad} }
}

// showTerm keeps the view on the selected session, at the right size.
func (m *model) showTerm() tea.Cmd {
	s, _ := m.current()
	if m.width == 0 || m.host == nil {
		return nil
	}
	if s.Ended {
		m.stopTyping()
	}
	at := m.termRect()
	if m.term != nil && (s.Host != m.term.Name || at.w < 1 || at.h < 1) {
		m.term.Close()
		m.term = nil
		m.stopTyping()
	}
	if s.Host == "" || at.w < 1 || at.h < 1 {
		m.stopTyping()
		return nil
	}
	if m.term != nil {
		if at.w != m.termAt.w || at.h != m.termAt.h {
			m.term.Resize(at.w, at.h)
		}
		m.termAt = at
		return nil
	}
	term, err := m.host.Attach(s.Host, at.w, at.h, m.foreground, m.background)
	if err != nil {
		return note(session.Line(err.Error()), true)
	}
	m.term, m.termAt = term, at
	if s.Host == m.wanted {
		m.wanted = ""
		m.typeHere()
	}
	return watch(term)
}

// watch waits for the next change of a session's screen.
func watch(t *host.Term) tea.Cmd {
	return func() tea.Msg {
		_, open := <-t.Changed()
		time.Sleep(frameGap)
		return termMsg{t, open}
	}
}

func (m *model) termChanged(msg termMsg) tea.Cmd {
	if msg.term != m.term {
		return nil // an older view
	}
	if !msg.open {
		m.term.Close()
		m.term = nil
		m.stopTyping()
		m.newest[0] = m.reads.Load() + 1 // what is being read now still has it
		// The session ended. Do not attach to it again before the next refresh.
		m.lists[0] = slices.DeleteFunc(slices.Clone(m.lists[0]), func(s session.Session) bool { return s.Host == msg.term.Name })
		m.arrange()
		return m.readNow()
	}
	next := watch(msg.term)
	if text, ok := clipboard(msg.term); ok {
		return tea.Batch(next, tea.SetClipboard(text))
	}
	return next
}

// clipboard reads what a session copied: "52;c;" and the text in base64.
func clipboard(t *host.Term) (string, bool) {
	data, ok := t.Copied()
	if !ok {
		return "", false
	}
	text, err := base64.StdEncoding.DecodeString(data[strings.LastIndex(data, ";")+1:])
	return string(text), err == nil && len(text) > 0
}

// readNow reads the hosted sessions without waiting for the next refresh.
func (m *model) readNow() tea.Cmd {
	read := m.read(0)
	return func() tea.Msg {
		msg := read().(listMsg)
		msg.extra = true
		return msg
	}
}

// run starts a program in a new session and shows it.
func (m *model) run(spec host.Spec) tea.Cmd {
	at := m.termRect()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
		defer cancel()
		name, err := m.host.Start(ctx, spec, at.w, at.h)
		return startedMsg{name, err}
	}
}

// bring continues a Claude session from another window here.
func (m *model) bring(s session.Session) tea.Cmd {
	start := m.run(host.Spec{Tool: string(s.Tool), ID: s.ID, Dir: s.Dir, Args: []string{"claude", "--resume", s.ID}})
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
		defer cancel()
		if err := claude.Release(ctx, s); err != nil {
			return noteMsg{session.Line(err.Error()), true}
		}
		return start()
	}
}

func (m *model) started(msg startedMsg) tea.Cmd {
	if msg.err != nil {
		return note(session.Line(msg.err.Error()), true)
	}
	if !m.typing { // the user went on in another session meanwhile
		m.search.SetValue("")
		m.wanted = msg.name
	}
	return m.readNow()
}

func (m *model) stop(name string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
		defer cancel()
		if err := m.host.Stop(ctx, name); err != nil {
			return noteMsg{session.Line(err.Error()), true}
		}
		return m.readNow()()
	}
}

func (m *model) paste(msg tea.PasteMsg) tea.Cmd {
	if m.typing && m.term != nil {
		m.term.Paste(msg.Content)
		return nil
	}
	in := &m.search
	if m.start != nil {
		in = &m.start.dir
	}
	var cmd tea.Cmd
	*in, cmd = in.Update(msg)
	if in == &m.search {
		m.arrange()
	}
	return cmd
}

func (m *model) mouse(msg tea.MouseMsg) tea.Cmd {
	at := msg.Mouse()
	click, clicked := msg.(tea.MouseClickMsg)
	if clicked && (m.help || m.start != nil || m.asking != nil) {
		m.help, m.start, m.asking = false, nil, nil
		return nil
	}
	if m.term != nil && m.start == nil && m.termAt.holds(at.X, at.Y) {
		if clicked {
			m.typeHere()
		}
		in := uv.Mouse{X: at.X - m.termAt.x, Y: at.Y - m.termAt.y, Button: at.Button, Mod: at.Mod}
		switch msg.(type) {
		case tea.MouseClickMsg:
			m.term.Mouse(uv.MouseClickEvent(in))
		case tea.MouseReleaseMsg:
			m.term.Mouse(uv.MouseReleaseEvent(in))
		case tea.MouseMotionMsg:
			m.term.Mouse(uv.MouseMotionEvent(in))
		case tea.MouseWheelMsg:
			m.term.Mouse(uv.MouseWheelEvent(in))
		}
		return nil
	}
	if wheel, ok := msg.(tea.MouseWheelMsg); ok && !m.typing {
		switch wheel.Button {
		case tea.MouseWheelUp:
			m.move(-1)
		case tea.MouseWheelDown:
			m.move(1)
		}
	}
	if !clicked || click.Button != tea.MouseLeft {
		return nil
	}
	i := m.sessionAt(at.X, at.Y)
	if i < 0 {
		return nil
	}
	m.typing = false
	if key := m.shown[i].Key(); key != m.selected {
		m.selected = key
		return nil
	}
	return m.open() // a click on the selected session opens it
}
