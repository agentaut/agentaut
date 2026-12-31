package ui

import (
	"context"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/agentaut/agentaut/internal/agent"
	"github.com/agentaut/agentaut/internal/host"
	"github.com/agentaut/agentaut/internal/session"
)

// choice is an agent the user can start.
type choice struct {
	agent.Agent
	status   agent.Status
	checking bool
}

type checkedMsg struct {
	agent  int
	status agent.Status
}

func (m *model) check(i int) tea.Cmd {
	a := m.agents[i].Agent
	return func() tea.Msg { return checkedMsg{i, a.Check(context.Background())} }
}

// starter is the box that starts a session: first the agent, then the folder.
type starter struct {
	earlier bool // continue an earlier session instead of a new one
	agent   int
	folder  bool // choosing the folder
	dir     textinput.Model
	recent  []string
	picked  int // in the matching recent folders, -1 for the typed one
	problem string
}

const recentShown = 6

func (m *model) newSession(earlier bool) tea.Cmd {
	if m.host == nil {
		return m.cannotRun()
	}
	in := textinput.New()
	in.Prompt = ""
	st := &starter{earlier: earlier, dir: in, picked: -1}
	if s, ok := m.current(); ok {
		st.recent = append(st.recent, s.Dir)
	}
	if wd, err := os.Getwd(); err == nil {
		st.recent = append(st.recent, wd)
	}
	for _, s := range m.all {
		st.recent = append(st.recent, s.Dir)
	}
	seen := map[string]bool{"": true}
	st.recent = slices.DeleteFunc(st.recent, func(d string) bool {
		known := seen[d]
		seen[d] = true
		return known
	})
	m.start = st
	return nil
}

func (m *model) cannotRun() tea.Cmd {
	if len(m.agents) == 0 {
		return note("These are examples. Start agentaut without --demo to run agents.", true)
	}
	return note(host.ErrNoTmux.Error(), true)
}

// matches returns the recent folders that contain what was typed.
func (st *starter) matches() []string {
	typed := strings.ToLower(st.dir.Value())
	var out []string
	for _, d := range st.recent {
		if short := session.ShortDir(d); strings.Contains(strings.ToLower(short), typed) || strings.Contains(strings.ToLower(d), typed) {
			out = append(out, d)
		}
	}
	return out[:min(len(out), recentShown)]
}

func (m *model) startKey(msg tea.KeyPressMsg) tea.Cmd {
	st, k := m.start, msg.String()
	if !st.folder {
		switch k {
		case "esc", "q":
			m.start = nil
		case "up", "k":
			st.agent = max(0, st.agent-1)
		case "down", "j":
			st.agent = min(len(m.agents)-1, st.agent+1)
		case "enter", "right":
			st.folder = true
			if len(st.recent) > 0 {
				st.picked = 0
			}
			return st.dir.Focus()
		default:
			if n := int(k[0] - '1'); len(k) == 1 && n >= 0 && n < len(m.agents) {
				st.agent = n
			}
		}
		return nil
	}
	switch k {
	case "esc":
		st.folder, st.problem = false, ""
		st.dir.SetValue("")
		return nil
	case "up":
		st.picked = max(-1, st.picked-1)
	case "down":
		st.picked = min(len(st.matches())-1, st.picked+1)
	case "enter":
		dir := st.typed()
		if list := st.matches(); st.picked >= 0 && st.picked < len(list) {
			dir = list[st.picked]
		}
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			st.problem = "There is no folder " + session.ShortDir(dir)
			return nil
		}
		a := m.agents[st.agent]
		id, args := "", a.Earlier()
		if !st.earlier || args == nil {
			id, args = a.New()
		}
		m.start = nil
		return m.run(host.Spec{Tool: string(a.Tool), ID: id, Dir: dir, Args: args})
	default:
		var cmd tea.Cmd
		before := st.dir.Value()
		st.dir, cmd = st.dir.Update(msg)
		if typed := st.dir.Value(); typed != before {
			st.problem, st.picked = "", 0
			// A path is meant as typed; other text picks from the list.
			if strings.HasPrefix(typed, "/") || strings.HasPrefix(typed, "~") || len(st.matches()) == 0 {
				st.picked = -1
			}
		}
		return cmd
	}
	return nil
}

// typed is the typed folder as a full path.
func (st *starter) typed() string {
	dir := strings.TrimSpace(st.dir.Value())
	home, _ := os.UserHomeDir()
	if dir == "~" || strings.HasPrefix(dir, "~/") {
		return filepath.Join(home, dir[1:])
	}
	if !filepath.IsAbs(dir) {
		return filepath.Join(home, dir)
	}
	return filepath.Clean(dir)
}

func (m *model) startBox() string {
	t, st := m.theme, m.start
	w := min(62, m.width-8)
	dim, bold := fg(t.dim), lipgloss.NewStyle().Bold(true)
	var lines []string
	if !st.folder {
		title := "New session"
		if st.earlier {
			title = "Continue an earlier session"
		}
		lines = append(lines, bold.Render(title), "")
		lines = append(lines, m.agentRows(w, st.agent)...)
		lines = append(lines, "", keys(t, [][2]string{{"↑↓", "choose"}, {"enter", "next"}, {"esc", "close"}}))
	} else {
		a := m.agents[st.agent]
		st.dir.SetWidth(w - 4)
		lines = append(lines, bold.Render("Folder for ")+fg(t.tool(a.Tool)).Bold(true).Render(a.Name), "", fg(t.pink).Render("› ")+st.dir.View(), "")
		for i, d := range st.matches() {
			lines = append(lines, choiceRow(t, w, i == st.picked, session.ShortDir(d), "", nil))
		}
		if st.problem != "" {
			lines = append(lines, "", fg(t.amber).Render(fit(st.problem, w)))
		} else if st.dir.Value() == "" {
			lines = append(lines, "", dim.Render(fit("Type to search, or write a path such as ~/code/shop", w)))
		}
		lines = append(lines, "", keys(t, [][2]string{{"↑↓", "choose"}, {"enter", "start"}, {"esc", "back"}}))
	}
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(t.pink).Padding(1, 2).Render(strings.Join(lines, "\n"))
}

// agentRows lists the agents found on this computer. selected is -1 for none.
func (m *model) agentRows(w, selected int) []string {
	t := m.theme
	var out []string
	for i, a := range m.agents {
		state, c := "ready", t.green
		switch {
		case a.checking:
			state, c = "checking…", t.dim
		case a.status == agent.NeedsLogin:
			state, c = "needs login", t.amber
		case a.Note != "":
			state, c = a.Note, t.dim
		case a.status == agent.Unknown:
			state, c = "installed", t.dim
		}
		out = append(out, choiceRow(t, w, i == selected, a.Name, state, c))
	}
	return out
}

func choiceRow(t theme, w int, selected bool, left, right string, c color.Color) string {
	base := lipgloss.NewStyle()
	mark := base.Render("  ")
	if selected {
		base = base.Background(t.selected)
		mark = base.Foreground(t.pink).Render("▌ ")
	}
	room := w - 3 - lipgloss.Width(right)
	return mark + base.Bold(selected).Render(fit(left, room)) + base.Foreground(c).Render(right) + base.Render(" ")
}
