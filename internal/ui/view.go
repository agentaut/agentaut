package ui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/agentaut/agentaut/internal/session"
)

const (
	minWidth, minHeight = 44, 12
	wideFrom            = 90 // columns needed to show the details beside the list
	bodyTop             = 3  // lines above the body: border, header, rule
	bodyChrome          = 6  // lines around the body
)

func (m *model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.WindowTitle = "agentaut"
	if n := m.count(session.NeedsYou); n > 0 {
		v.WindowTitle = "agentaut · " + counted(session.NeedsYou, n)
	}
	return v
}

func (m *model) count(st session.State) (n int) {
	for _, s := range m.all {
		if s.State == st {
			n++
		}
	}
	return n
}

func counted(st session.State, n int) string {
	if st == session.NeedsYou && n > 1 {
		return fmt.Sprintf("%d need you", n)
	}
	return fmt.Sprintf("%d %s", n, st)
}

// layout splits the body. In a narrow window the details go below the list.
type layout struct {
	listW, listH, detailW, detailH int
	wide                           bool
}

func (m *model) layout() layout {
	w, h := m.width-2, m.height-bodyChrome
	if m.width >= wideFrom {
		left := min(w/2, 76)
		return layout{left, h, w - left - 1, h, true}
	}
	if h >= 18 {
		return layout{w, h - h/2 - 1, w, h / 2, false}
	}
	return layout{listW: w, listH: h}
}

func (m *model) render() string {
	if m.width == 0 {
		return ""
	}
	if m.width < minWidth || m.height < minHeight {
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, ansi.Truncate("Make the window bigger", m.width, ""))
	}
	t, w := m.theme, m.width-2
	line := fg(t.line)
	rule := func(left, mid, right string, at int) string {
		if at < 0 {
			return line.Render(left + strings.Repeat("─", w) + right)
		}
		return line.Render(left + strings.Repeat("─", at) + mid + strings.Repeat("─", w-at-1) + right)
	}
	side := line.Render("│")
	l := m.layout()
	split := -1
	if l.wide && len(m.shown) > 0 {
		split = l.listW
	}

	out := []string{rule("╭", "", "╮", -1), side + fit(m.header(w), w) + side, rule("├", "┬", "┤", split)}
	switch {
	case len(m.shown) == 0:
		for _, s := range strings.Split(m.empty(w, m.height-bodyChrome), "\n") {
			out = append(out, side+fit(s, w)+side)
		}
	case l.wide:
		list, detail := m.list(l), m.detail(l.detailW, l.detailH)
		for i := range l.listH {
			out = append(out, side+list[i]+side+detail[i]+side)
		}
	default:
		for _, s := range m.list(l) {
			out = append(out, side+s+side)
		}
		if l.detailH > 0 {
			out = append(out, rule("├", "", "┤", -1))
			for _, s := range m.detail(l.detailW, l.detailH) {
				out = append(out, side+s+side)
			}
		}
	}
	out = append(out, rule("├", "┴", "┤", split), side+fit(m.footer(w), w)+side, rule("╰", "", "╯", -1))
	screen := strings.Join(out, "\n")
	if m.help {
		box := m.helpBox()
		screen = lipgloss.NewCompositor(
			lipgloss.NewLayer(screen),
			lipgloss.NewLayer(box).X((m.width-lipgloss.Width(box))/2).Y(max(0, (m.height-lipgloss.Height(box))/2)).Z(1),
		).Render()
	}
	return screen
}

func (m *model) header(w int) string {
	left := "  " + m.theme.logoText()
	var parts []string
	for _, st := range session.States {
		if n := m.count(st); n > 0 {
			parts = append(parts, fg(m.theme.state(st)).Render(icon(st, m.frame)+" "+counted(st, n)))
		}
	}
	right := strings.Join(parts, "   ") + "  "
	if lipgloss.Width(left)+lipgloss.Width(right)+2 > w { // icons and numbers only
		parts = nil
		for _, st := range session.States {
			if n := m.count(st); n > 0 {
				parts = append(parts, fg(m.theme.state(st)).Render(fmt.Sprintf("%s %d", icon(st, m.frame), n)))
			}
		}
		right = strings.Join(parts, "  ") + " "
	}
	return left + strings.Repeat(" ", max(1, w-lipgloss.Width(left)-lipgloss.Width(right))) + right
}

// row is one line of the list. session is -1 for headings and gaps.
type row struct {
	text    string
	session int
}

// rows lays out the list. When everything fits in h lines with room to spare,
// each session gets a line of space around it.
func (m *model) rows(w, h int) []row {
	groups := 0
	for i, s := range m.shown {
		if i == 0 || m.shown[i-1].State != s.State {
			groups++
		}
	}
	airy := 3*len(m.shown)+2*groups <= h
	var rows []row
	if airy {
		rows = append(rows, row{"", -1})
	}
	for i, s := range m.shown {
		if i == 0 || m.shown[i-1].State != s.State {
			if i > 0 {
				rows = append(rows, row{"", -1})
			}
			rows = append(rows, row{"  " + fg(m.theme.dim).Render(strings.ToUpper(s.State.String())), -1})
		} else if airy {
			rows = append(rows, row{"", -1})
		}
		first, second := m.sessionRows(s, w)
		rows = append(rows, row{first, i}, row{second, i})
	}
	return rows
}

func (m *model) sessionRows(s session.Session, w int) (string, string) {
	t := m.theme
	base := lipgloss.NewStyle()
	bar, title := " ", base
	if s.Key() == m.selected {
		base = base.Background(t.selected)
		bar, title = "▌", base.Bold(true)
	}
	dim := base.Foreground(t.dim)
	color := base
	if c := t.state(s.State); c != nil {
		color = base.Foreground(c)
	}
	tool := base.Foreground(t.tool(s.Tool)).Render(fmt.Sprintf("  %-6s", s.Tool))
	right := tool + dim.Render(fmt.Sprintf(" %4s ", age(m.now().Sub(s.Since))))
	name := fit(s.Title, w-4-lipgloss.Width(right))
	first := base.Foreground(t.pink).Render(bar) + base.Render(" ") + color.Render(icon(s.State, m.frame)) + base.Render(" ") + title.Render(name) + right
	second := base.Foreground(t.pink).Render(bar) + base.Render("   ") + dim.Render(fit(s.Activity, w-5)+" ")
	return first, second
}

// scroll is the first visible line of the list. It keeps the selected session
// and, when it leads its group, the heading in view.
func (m *model) scroll(rows []row, h int) int {
	if len(rows) <= h {
		return 0
	}
	sel := m.index()
	for i, r := range rows {
		if r.session == sel {
			return min(max(0, i-h/2), len(rows)-h)
		}
	}
	return 0
}

func (m *model) list(l layout) []string {
	rows := m.rows(l.listW, l.listH)
	top := m.scroll(rows, l.listH)
	out := make([]string, l.listH)
	for i := range out {
		if top+i < len(rows) {
			out[i] = rows[top+i].text
		}
		out[i] = fit(out[i], l.listW)
	}
	return out
}

// sessionAt returns the session drawn at a screen position, or -1.
func (m *model) sessionAt(x, y int) int {
	l := m.layout()
	i := y - bodyTop
	if len(m.shown) == 0 || i < 0 || i >= l.listH || x < 1 || x > l.listW {
		return -1
	}
	rows := m.rows(l.listW, l.listH)
	if i += m.scroll(rows, l.listH); i >= len(rows) {
		return -1
	}
	return rows[i].session
}

func (m *model) detail(w, h int) []string {
	t := m.theme
	dim := fg(t.dim)
	const pad = 2
	inner := w - 2*pad
	s, ok := m.current()
	var out []string
	if h >= 20 {
		out = append(out, "")
	}
	if ok {
		out = append(out, wrap(s.Title, inner, 2, lipgloss.NewStyle().Bold(true))...)
		out = append(out, fg(t.tool(s.Tool)).Render(string(s.Tool))+dim.Render(fmt.Sprintf(" · %s · open for %s", session.ShortDir(s.Dir), age(m.now().Sub(s.Started)))), "")
		if s.Ask != nil {
			out = append(out, m.askCard(*s.Ask, inner)...)
			out = append(out, "")
		} else {
			label := strings.ToUpper(s.State.String()[:1]) + s.State.String()[1:]
			out = append(out, fg(t.state(s.State)).Render(icon(s.State, m.frame)+" "+label))
			if s.State == session.Working || s.State == session.Failed {
				out = append(out, wrap(s.Activity, inner, 3, lipgloss.NewStyle())...)
			}
			out = append(out, "")
		}
		if s.LastPrompt != "" {
			out = append(out, dim.Render("YOUR LAST PROMPT"))
			out = append(out, wrap(s.LastPrompt, inner, 3, lipgloss.NewStyle())...)
			out = append(out, "")
		}
		if room := h - len(out) - 3; s.LastMessage != "" && room > 0 { // the label, a gap and the hint
			out = append(out, dim.Render("LAST MESSAGE"))
			out = append(out, wrap(plain(s.LastMessage), inner, room, lipgloss.NewStyle())...)
		}
	}
	lines := make([]string, h)
	for i := range lines {
		if i < len(out) {
			lines[i] = out[i]
		}
	}
	if ok && h > 4 {
		hint := "opens this session"
		if s.State == session.NeedsYou {
			hint = "opens this session so you can answer"
		}
		lines[h-2], lines[h-1] = "", fg(t.pink).Render("Enter")+" "+dim.Render(hint)
	}
	for i := range lines {
		lines[i] = strings.Repeat(" ", pad) + fit(lines[i], w-pad)
	}
	return lines
}

func (m *model) askCard(a session.Ask, w int) []string {
	card := lipgloss.NewStyle().Background(m.theme.card)
	bar := card.Foreground(m.theme.amber).Render("▌ ")
	lines := []string{card.Foreground(m.theme.amber).Bold(true).Render("Waiting for you")}
	lines = append(lines, wrap(a.Text, w-3, 6, card)...)
	for i, o := range a.Options {
		lines = append(lines, wrap(fmt.Sprintf("%d  %s", i+1, o), w-3, 1, card.Foreground(m.theme.dim))...)
	}
	for i, l := range lines {
		lines[i] = bar + l + card.Render(strings.Repeat(" ", max(0, w-2-lipgloss.Width(l))))
	}
	return lines
}

func (m *model) footer(w int) string {
	t := m.theme
	if m.search.Focused() {
		return "  " + m.search.View()
	}
	if m.note.text != "" {
		c := t.green
		if m.note.bad {
			c = t.amber
		}
		return "  " + fg(c).Render(m.note.text)
	}
	for _, err := range m.errs {
		if err != nil {
			return "  " + fg(t.red).Render(session.Line(err.Error()))
		}
	}
	keys := [][2]string{{"↑↓", "move"}, {"enter", "open"}, {"tab", "next that needs you"}, {"/", "search"}, {"?", "help"}, {"q", "quit"}}
	if q := m.search.Value(); q != "" {
		keys = [][2]string{{"esc", "clear search: " + q}, {"↑↓", "move"}, {"enter", "open"}}
	}
	out := " "
	for _, k := range keys {
		next := " " + fg(t.pink).Bold(true).Render(k[0]) + " " + fg(t.dim).Render(k[1]) + "  "
		if lipgloss.Width(out)+lipgloss.Width(next) > w {
			break
		}
		out += next
	}
	return out
}

func (m *model) empty(w, h int) string {
	t := m.theme
	title, text := "No agents running", "Start claude or codex in any terminal and it appears here."
	loading := false
	for _, ok := range m.loaded {
		loading = loading || !ok
	}
	switch {
	case len(m.all) > 0:
		title, text = "Nothing matches your search", "Press esc to clear it."
	case loading:
		title, text = "Looking for sessions…", ""
	}
	center := lipgloss.NewStyle().Width(min(w, 60)).Align(lipgloss.Center)
	block := center.Bold(true).Render(title) + "\n" + center.Foreground(t.dim).Render(text)
	if h >= lipgloss.Height(block)+18 && len(m.all) == 0 {
		block = lipgloss.JoinVertical(lipgloss.Center, helmetArt(), "", block)
	}
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, block)
}

func (m *model) helpBox() string {
	t := m.theme
	var b strings.Builder
	b.WriteString(lipgloss.NewStyle().Bold(true).Render("Keys") + "\n\n")
	for _, k := range [][2]string{
		{"↑ ↓", "move through the list"},
		{"enter", "open the selected session"},
		{"tab", "next session that needs you"},
		{"/", "search"},
		{"g G", "first, last"},
		{"esc", "clear the search"},
		{"q", "quit"},
	} {
		b.WriteString(fg(t.pink).Bold(true).Render(fmt.Sprintf("%-7s", k[0])) + k[1] + "\n")
	}
	b.WriteString("\n" + fg(t.dim).Render("Press any key to close"))
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(t.pink).Padding(0, 2).Render(b.String())
}

// fit makes s exactly w cells wide.
func fit(s string, w int) string {
	s = ansi.Truncate(s, max(0, w), "…")
	return s + strings.Repeat(" ", max(0, w-ansi.StringWidth(s)))
}

// wrap breaks text into at most limit styled lines of at most w cells.
func wrap(s string, w, limit int, st lipgloss.Style) []string {
	if w < 1 {
		return nil
	}
	lines := strings.Split(ansi.Wrap(s, w, " "), "\n")
	if len(lines) > limit {
		lines = lines[:limit]
		lines[limit-1] = ansi.Truncate(strings.TrimRight(lines[limit-1], " "), w-1, "") + "…"
	}
	for i, l := range lines {
		lines[i] = st.Render(strings.TrimRight(l, " "))
	}
	return lines
}

// plain drops the Markdown marks that only add noise in plain text.
func plain(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "**", ""), "\n")
	for i, l := range lines {
		if trimmed := strings.TrimLeft(l, "#"); trimmed != l && strings.HasPrefix(trimmed, " ") {
			lines[i] = strings.TrimSpace(trimmed)
		}
	}
	return strings.Join(lines, "\n")
}

func age(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", max(0, int(d.Seconds())))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}
