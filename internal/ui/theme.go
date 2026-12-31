package ui

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/agentaut/agentaut/internal/session"
)

// theme holds the colours for a dark or a light terminal. The terminal's own
// background and text colour are kept, so transparent windows still work.
type theme struct {
	pink, amber, green, red   color.Color
	dim, line, selected, card color.Color
	tools                     map[session.Tool]color.Color
	logo                      []color.Color
}

func newTheme(dark bool) theme {
	pick := lipgloss.LightDark(dark)
	c := func(light, dark string) color.Color { return pick(lipgloss.Color(light), lipgloss.Color(dark)) }
	return theme{
		pink:     c("#C81E63", "#FF4F9A"),
		amber:    c("#8A5A00", "#FFC857"),
		green:    c("#0B7A55", "#4CD6A0"),
		red:      c("#C62828", "#FF6B6B"),
		dim:      c("#5F5F5F", "#9A9A9A"),
		line:     c("#CFCFCF", "#3D3D3D"),
		selected: c("#FFE1EC", "#2E1822"),
		card:     c("#F3F3F3", "#1F1F1F"),
		tools: map[session.Tool]color.Color{
			session.Claude:      c("#A6492B", "#E8956F"),
			session.Codex:       c("#17705F", "#8ED6C6"),
			session.OpenCode:    c("#6B5A00", "#E6D27A"),
			session.Antigravity: c("#1F5FAF", "#8FBDF0"),
			session.Gemini:      c("#7A4A9E", "#CDA8E8"),
		},
		logo: lipgloss.Blend1D(11, c("#C81E63", "#FF4F9A"), c("#C2410C", "#FFA06B")),
	}
}

func fg(c color.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }

func (t theme) state(s session.State) color.Color {
	switch s {
	case session.NeedsYou:
		return t.amber
	case session.Working:
		return t.green
	case session.Failed:
		return t.red
	case session.Ready:
		return t.dim
	}
	return nil // the terminal's own text colour
}

func (t theme) tool(tool session.Tool) color.Color {
	if c, ok := t.tools[tool]; ok {
		return c
	}
	return t.dim
}

var spinner = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func icon(s session.State, frame int) string {
	switch s {
	case session.NeedsYou:
		return "●"
	case session.Working:
		return spinner[frame%len(spinner)]
	case session.Finished:
		return "✓"
	case session.Failed:
		return "✗"
	}
	return "○"
}

func (t theme) logoText() string {
	var b strings.Builder
	for i, r := range ">_ agentaut" {
		b.WriteString(fg(t.logo[i]).Bold(true).Render(string(r)))
	}
	return b.String()
}

// helmet is the logo, two rows of dots per line of text.
var helmet = strings.Fields(`
.............PPPPPP...........
..........PPPPPPPPPPPP........
........PPPPPPPPPWWWWWW.......
.......PPPPPPPWWWWWWWWWW......
......PPPPPPWWWWWKKKKKKKK.....
.....PPPPPPWWWWKKKKKKKKKKK....
....PPPPPPWWWKKKKKKKKKKKKKK...
....PPPPPWWWKKKKKKKKKKKKKKKK..
...PPPPPWWWKKKKKKKKKKKKKKKKK..
...PPPPPWWKKKWWKKKKKKKKKKKKKK.
..PPPPPWWKKKKWWWWKKKKKKKKKKKK.
..PPPPPWWKKKKKWWWWKKKKKKKKKKK.
..PPPPPWWKKKKKKWWWWKKKKKKWWKKK
..WWWWWWWKKKKKKKWWWKKKWWWWWKKK
..PPPWWWWKKKKKKWWWKKWWWWWWKKKK
.PPPPPWWWKKKKKWWWKKKWWWKKKKKKK
PPPPPPWWWKKKKKWWWKKKKKKKKKKKKK
PPPPPPWWWKKKKKWWKKKKKKKKKKKKKW
PPPPPPPWWWKKKKKKKKKKKKKKKKKKWW
PPPPPPWWWWKKKKKKKKKKKKKKKKWWW.
.PPPPPWWPWWKKKKKKKKKKKKKWWWWP.
.PPPPPWWPPWWKKKKKKKKKWWWWWPP..
..PPWWWPPPWWWWKKWWWWWWWWPPPP..
....WWPPPPPPWWWWWWWWWPPPPPP...
.....PPPPPPPPPWWWPPPPPPPP.....
.....PPPPPPPPPPPPPPPPPPP......
.......PPPPPPPPPPPPPPPWWPP....
......WWWPPPPPPPPPPWWWWPPPP....
.....PPPWWWWWWWWWWWPPPPPPP....
.....PPPPPPPPPPPPPPPPPPP......
......PPPPPPPPPPPPPPPP........
........PPPPPPPPPP............`)

func helmetArt() string {
	colors := map[byte]color.Color{'P': lipgloss.Color("#FF4F9A"), 'W': lipgloss.Color("#FFFFFF"), 'K': lipgloss.Color("#141414")}
	var b strings.Builder
	for y := 0; y+1 < len(helmet); y += 2 {
		if y > 0 {
			b.WriteByte('\n')
		}
		for x := range 30 {
			top, bottom := colors[helmet[y][x]], colors[helmet[y+1][x]]
			switch {
			case top == nil && bottom == nil:
				b.WriteByte(' ')
			case top == nil:
				b.WriteString(fg(bottom).Render("▄"))
			case bottom == nil:
				b.WriteString(fg(top).Render("▀"))
			default:
				b.WriteString(fg(top).Background(bottom).Render("▀"))
			}
		}
	}
	return b.String()
}
