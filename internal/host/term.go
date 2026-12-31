package host

import (
	"context"
	"errors"
	"image/color"
	"io"
	"os"
	"os/exec"
	"sync"
	"syscall"

	"charm.land/cvt"
	"github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/term"
	"github.com/creack/pty"
)

// Term shows one hosted session. It is a tmux client whose screen is kept in
// memory instead of being written to a terminal.
type Term struct {
	Name string

	server   *Server
	screen   *cvt.SafeEmulator
	pty      *os.File
	cmd      *exec.Cmd
	changed  chan struct{} // closed when the client ends
	copied   chan string
	scrolled bool
	stop     sync.Once
}

// Attach opens a view of a session. Closing the view leaves the session running.
func (s *Server) Attach(name string, w, h int, foreground, background color.Color) (*Term, error) {
	s.touch(name)
	cmd := s.command(context.Background(), "attach-session", "-t", "="+name)
	cmd.Env = append(cmd.Env, "TERM=xterm-256color", "COLORTERM=truecolor")
	f, err := pty.StartWithSize(cmd, size(w, h))
	if err != nil {
		return nil, err
	}
	// tmux does this too, but a key can come first. It would be changed or, for
	// Ctrl+C, end the client.
	if err := makeRaw(f); err != nil {
		_ = f.Close()
		return nil, err
	}
	t := &Term{Name: name, server: s, screen: cvt.NewSafeEmulator(w, h), pty: f, cmd: cmd,
		changed: make(chan struct{}, 1), copied: make(chan string, 1)}
	t.screen.SetScrollbackSize(0) // tmux keeps the history
	if background != nil {
		t.screen.SetDefaultBackgroundColor(background)
	}
	if foreground != nil {
		t.screen.SetDefaultForegroundColor(foreground)
	}
	t.screen.RegisterOscHandler(52, func(data []byte) bool {
		select {
		case t.copied <- string(data):
		default:
		}
		return true
	})
	go func() { _, _ = io.Copy(f, t.screen) }() // keys, and answers to questions from tmux
	go t.read()
	return t, nil
}

func (t *Term) read() {
	defer close(t.changed)
	buf := make([]byte, 64*1024)
	for {
		n, err := t.pty.Read(buf)
		if n > 0 {
			_, _ = t.screen.Write(buf[:n])
			select {
			case t.changed <- struct{}{}:
			default: // the screen is redrawn soon anyway
			}
		}
		if err != nil {
			_ = t.cmd.Wait()
			return
		}
	}
}

// Changed gets a value when the screen changed and is closed when the session ends.
func (t *Term) Changed() <-chan struct{} { return t.changed }

// Copied returns text the program put on the clipboard since the last call, as
// the data of an OSC 52 sequence.
func (t *Term) Copied() (string, bool) {
	select {
	case s := <-t.copied:
		return s, true
	default:
		return "", false
	}
}

// Screen returns the styled lines of the screen.
func (t *Term) Screen() string { return t.screen.Render() }

// Cursor returns where the cursor is, and false when it is hidden.
func (t *Term) Cursor() (x, y int, visible bool) {
	p := t.screen.CursorPosition()
	return p.X, p.Y, !t.screen.CursorHidden()
}

// Key sends a key press to the program.
func (t *Term) Key(k uv.Key) {
	t.live()
	t.screen.SendKey(uv.KeyPressEvent(k))
}

// Paste sends text as one paste.
func (t *Term) Paste(text string) {
	t.live()
	t.screen.Paste(text)
}

// Mouse sends a mouse event with a position inside the screen.
func (t *Term) Mouse(m uv.MouseEvent) {
	t.server.touch(t.Name)
	if _, ok := m.(uv.MouseWheelEvent); ok {
		t.scrolled = true
	}
	t.screen.SendMouse(m)
}

// live makes sure typing reaches the program, not the scrolled-back history.
func (t *Term) live() {
	t.server.touch(t.Name)
	if t.scrolled {
		t.scrolled = false
		t.server.leaveScroll(t.Name)
	}
}

// Resize changes the size of the screen and of the program.
func (t *Term) Resize(w, h int) {
	t.server.touch(t.Name)
	t.screen.Resize(w, h)
	_ = pty.Setsize(t.pty, size(w, h))
}

// Close ends the view. The client is ended first: closing only the terminal
// can leave it waiting.
func (t *Term) Close() {
	t.stop.Do(func() {
		_ = t.cmd.Process.Signal(syscall.SIGHUP)
		_ = t.pty.Close()
		_ = t.screen.Close()
	})
}

func size(w, h int) *pty.Winsize { return &pty.Winsize{Cols: uint16(w), Rows: uint16(h)} }

// makeRaw does not use f.Fd, which would make reads block a later Close.
func makeRaw(f *os.File) error {
	conn, err := f.SyscallConn()
	if err != nil {
		return err
	}
	var raw error
	err = conn.Control(func(fd uintptr) { _, raw = term.MakeRaw(fd) })
	return errors.Join(err, raw)
}
