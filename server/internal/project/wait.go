package project

import (
	"context"
	"time"

	"localtask/internal/ticket"
)

// waitPollInterval is how often WaitForHuman re-reads the board; tests
// shorten it.
var waitPollInterval = time.Second

// WaitForHuman blocks until the ticket no longer needs the human, ctx is
// done, or timeout passes, and returns the ticket as it then stands. It
// re-reads taskboard.json on each check, because the answer usually comes
// from another process: the web server, or another agent's MCP server.
// The ticket's NeedsHuman is nil when the wait ended with an answer.
func (p *Project) WaitForHuman(ctx context.Context, id string, timeout time.Duration) (*ticket.Ticket, error) {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	tick := time.NewTicker(waitPollInterval)
	defer tick.Stop()
	for {
		// A failed reload (e.g. a half-written file from a non-atomic
		// writer) keeps the last good state; the next tick retries.
		_ = p.Reload()
		t, err := p.GetTicket(id)
		if err != nil {
			return nil, err
		}
		if t.NeedsHuman == nil {
			return t, nil
		}
		select {
		case <-ctx.Done():
			return t, ctx.Err()
		case <-deadline.C:
			return t, nil
		case <-tick.C:
		}
	}
}
