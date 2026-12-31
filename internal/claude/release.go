package claude

import (
	"context"
	"errors"
	"slices"
	"syscall"
	"time"

	"github.com/agentaut/agentaut/internal/session"
)

// ErrBusy means a session in another window cannot be closed now.
var ErrBusy = errors.New("this session is busy in its window. Let it finish first, or type /bg there")

// Release closes an idle session in another window, so it can continue here.
// Two programs must never write to the same session, so it returns only after
// the other one is gone.
func Release(ctx context.Context, s session.Session) error {
	agents, err := ask(ctx) // the state on screen may be a few seconds old
	if err != nil {
		return err
	}
	if !releasable(agents, s) {
		return ErrBusy
	}
	if err := syscall.Kill(s.PID, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	for range 100 {
		if errors.Is(syscall.Kill(s.PID, 0), syscall.ESRCH) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	return errors.New("the other window did not close the session, close it there first")
}

func releasable(agents []agent, s session.Session) bool {
	return s.PID > 1 && slices.ContainsFunc(agents, func(a agent) bool {
		return a.SessionID == s.ID && a.PID == s.PID && a.Kind == "interactive" && a.Status == "idle"
	})
}
