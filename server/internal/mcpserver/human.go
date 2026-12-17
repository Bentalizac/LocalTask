package mcpserver

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"localtask/internal/ticket"
)

// humanWaits tracks the needs_human requests this MCP server's session
// made, so the answers can reach the agent that asked. One MCP server
// process serves one agent session (plus its subagents), so this state is
// per session by construction.
type humanWaits struct {
	mu      sync.Mutex
	pending map[waitKey]time.Time // requested_at of the request we made
	notices []string              // text to attach to the next tool result
}

type waitKey struct{ project, ticket string }

func (w *humanWaits) track(project, id string, requestedAt time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.pending == nil {
		w.pending = make(map[waitKey]time.Time)
	}
	w.pending[waitKey{project, id}] = requestedAt
}

func (w *humanWaits) forget(project, id string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.pending, waitKey{project, id})
}

func (w *humanWaits) notify(text string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.notices = append(w.notices, text)
}

// localTaskURL is the web app's address as the agent's shell reaches it,
// e.g. http://taskboard.localhost:8420. Empty means unknown, and agents
// aren't offered the background watcher.
func localTaskURL() string {
	return strings.TrimRight(os.Getenv("LOCALTASK_URL"), "/")
}

// watcherCommand is a shell command that waits for the human to answer
// the ticket, then exits printing the answer.
func watcherCommand(project, id string) string {
	base := localTaskURL()
	if base == "" {
		return ""
	}
	return fmt.Sprintf("curl -sS --max-time 3660 '%s/api/projects/%s/tickets/%s/human-answer?wait=3600'",
		base, url.PathEscape(project), url.PathEscape(id))
}

// flaggedNotice tells an agent that just flagged a ticket how it will hear
// back.
func flaggedNotice(project, id string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s now shows on the board as waiting on the human. To get their answer:\n", id)
	if cmd := watcherCommand(project, id); cmd != "" {
		fmt.Fprintf(&b, "- Best, if you can run a background shell command that wakes you when it exits (e.g. Bash with run_in_background): run\n  %s\n  It exits with the answer as JSON once the human resolves the ticket, so you can end your turn or keep working meanwhile. If it prints \"answered\":false, it timed out: run it again.\n", cmd)
	}
	fmt.Fprintf(&b, "- If you have nothing else to do, call wait_for_human. It blocks until they answer.\n")
	fmt.Fprintf(&b, "- Otherwise keep working: the answer is attached to your next LocalTask call once it arrives.")
	return b.String()
}

func answerNotice(id string, a *ticket.HumanAnswer) string {
	if a == nil {
		return fmt.Sprintf("The human resolved your request on %s without an answer.", id)
	}
	if a.Answer == "" {
		return fmt.Sprintf("The human resolved your %s request on %s (%q) without a written answer. Check the ticket's activity log, or ask them.", a.Kind, id, a.Request)
	}
	return fmt.Sprintf("The human answered your %s request on %s.\nYou asked: %s\nThey answered: %s", a.Kind, id, a.Request, a.Answer)
}

// collectAnswers queues a notice for each tracked request the human has
// resolved since, and stops tracking it.
func (s *server) collectAnswers() {
	s.waits.mu.Lock()
	keys := make(map[waitKey]time.Time, len(s.waits.pending))
	for k, v := range s.waits.pending {
		keys[k] = v
	}
	s.waits.mu.Unlock()

	for k, requestedAt := range keys {
		p, ok := s.registry.Get(k.project)
		if !ok {
			s.waits.forget(k.project, k.ticket)
			continue
		}
		t, err := p.GetTicket(k.ticket)
		if err != nil {
			s.waits.forget(k.project, k.ticket)
			continue
		}
		if t.NeedsHuman != nil && t.NeedsHuman.RequestedAt.Equal(requestedAt) {
			continue // still waiting
		}
		s.waits.forget(k.project, k.ticket)
		if t.HumanAnswer != nil && t.HumanAnswer.RequestedAt.Equal(requestedAt) {
			s.waits.notify(answerNotice(t.ID, t.HumanAnswer))
		}
	}
}

// attachNotices is middleware that appends queued notices — answers from
// the human, and how to hear back after flagging — to every tool result.
// It's how an agent that moved on to other work still gets the answer.
func (s *server) attachNotices(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		res, err := next(ctx, method, req)
		if method != "tools/call" || err != nil {
			return res, err
		}
		result, ok := res.(*mcp.CallToolResult)
		if !ok || result == nil {
			return res, err
		}
		s.collectAnswers()
		s.waits.mu.Lock()
		notices := s.waits.notices
		s.waits.notices = nil
		s.waits.mu.Unlock()
		for _, n := range notices {
			result.Content = append(result.Content, &mcp.TextContent{Text: "LocalTask notice: " + n})
		}
		return result, nil
	}
}

// --- wait_for_human ---

type waitForHumanArgs struct {
	Project        string `json:"project" jsonschema:"the configured project name"`
	TicketID       string `json:"ticket_id" jsonschema:"the ticket you flagged with needs_human"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty" jsonschema:"how long to wait before returning answered=false; default 600, max 3600"`
}

type waitForHumanResult struct {
	Answered bool `json:"answered" jsonschema:"true once the human resolved the request; false if the wait timed out, so call again or move on"`
	// HumanAnswer is set when Answered is true.
	HumanAnswer *ticket.HumanAnswer  `json:"human_answer,omitempty"`
	NeedsHuman  *ticket.HumanRequest `json:"needs_human,omitempty" jsonschema:"the request still open, when the wait timed out"`
}

func (s *server) waitForHuman(ctx context.Context, _ *mcp.CallToolRequest, args waitForHumanArgs) (*mcp.CallToolResult, waitForHumanResult, error) {
	p, err := s.project(args.Project)
	if err != nil {
		return nil, waitForHumanResult{}, err
	}
	timeout := time.Duration(args.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	timeout = min(timeout, time.Hour)

	t, err := p.WaitForHuman(ctx, args.TicketID, timeout)
	if err != nil {
		return nil, waitForHumanResult{}, err
	}
	if t.NeedsHuman != nil {
		return nil, waitForHumanResult{NeedsHuman: t.NeedsHuman}, nil
	}
	// The answer comes back here; don't deliver it a second time.
	s.waits.forget(args.Project, args.TicketID)
	return nil, waitForHumanResult{Answered: true, HumanAnswer: t.HumanAnswer}, nil
}
