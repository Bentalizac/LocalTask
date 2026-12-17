package mcpserver

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"localtask/internal/names"
	"localtask/internal/project"
	"localtask/internal/registry"
	"localtask/internal/ticket"
)

// newTestSession loads a fresh copy of testdata/sample-project as
// "DanceNote", connects an in-memory MCP client to the server, and returns
// the session plus the project's root dir (for reload-and-verify
// assertions). This exercises the real MCP wire protocol, not just Go
// function calls, per the spec's "test MCP independently from the browser".
func newTestSession(t *testing.T) (*mcp.ClientSession, string) {
	t.Helper()
	session, root, _ := newTestSessionWithProject(t)
	return session, root
}

// newTestSessionWithProject is newTestSession that also returns the loaded
// project, for tests that set up state the MCP tools can't, such as archiving.
func newTestSessionWithProject(t *testing.T) (*mcp.ClientSession, string, *project.Project) {
	t.Helper()
	src := filepath.Join("..", "..", "testdata", "sample-project")
	root := t.TempDir()

	data, err := os.ReadFile(filepath.Join(src, "taskboard.json"))
	if err != nil {
		t.Fatalf("reading fixture: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "taskboard.json"), data, 0o644); err != nil {
		t.Fatalf("writing fixture: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatalf("mkdir docs: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "docs", "video-processing.md"), []byte("# Video Processing\n"), 0o644); err != nil {
		t.Fatalf("writing doc: %v", err)
	}

	p, err := project.LoadProject("DanceNote", root, root)
	if err != nil {
		t.Fatalf("LoadProject: %v", err)
	}
	srv := New(registry.NewRegistry(nil, map[string]*project.Project{"DanceNote": p}, nil))

	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	ctx := context.Background()
	if _, err := srv.Connect(ctx, serverTransport, nil); err != nil {
		t.Fatalf("server connect: %v", err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.0"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { session.Close() })

	return session, root, p
}

func callTool[Out any](t *testing.T, session *mcp.ClientSession, name string, args any) (Out, *mcp.CallToolResult) {
	t.Helper()
	var zero Out
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool(%s): %v", name, err)
	}
	if res.IsError {
		return zero, res
	}
	data, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	var out Out
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("decode structured content: %v", err)
	}
	return out, res
}

func errorText(res *mcp.CallToolResult) string {
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			return tc.Text
		}
	}
	return ""
}

// TestToolOutputSchemasAreObjectRooted guards against the whole bug class
// reported in production: a Go slice's inferred JSON Schema has type
// ["null","array"] at the root (nilable), which some MCP clients' output
// validation rejects even though the MCP spec itself allows it. Every tool
// here must return an object at the top level (see listProjectsResult /
// listTicketsResult for how list-shaped tools do this) — this test fails
// for any future tool that regresses to a bare array/slice Out type.
func TestToolOutputSchemasAreObjectRooted(t *testing.T) {
	session, _ := newTestSession(t)
	tools, err := session.ListTools(context.Background(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if len(tools.Tools) == 0 {
		t.Fatal("expected at least one tool")
	}
	for _, tool := range tools.Tools {
		if tool.OutputSchema == nil {
			continue
		}
		data, err := json.Marshal(tool.OutputSchema)
		if err != nil {
			t.Fatalf("%s: marshal output schema: %v", tool.Name, err)
		}
		var schema struct {
			Type any `json:"type"`
		}
		if err := json.Unmarshal(data, &schema); err != nil {
			t.Fatalf("%s: decode output schema: %v", tool.Name, err)
		}
		if typeStr, ok := schema.Type.(string); !ok || typeStr != "object" {
			t.Errorf("%s: output schema root type is %v (%T), want the plain string \"object\"", tool.Name, schema.Type, schema.Type)
		}
	}
}

func TestListProjectsTool(t *testing.T) {
	session, _ := newTestSession(t)
	out, res := callTool[listProjectsResult](t, session, "list_projects", map[string]any{})
	if res.IsError {
		t.Fatalf("unexpected error: %s", errorText(res))
	}
	if len(out.Projects) != 1 || out.Projects[0].Name != "DanceNote" || out.Projects[0].Metrics.Total != 4 {
		t.Fatalf("unexpected result: %+v", out)
	}
}

func TestGetProjectContextTool(t *testing.T) {
	session, _ := newTestSession(t)
	out, res := callTool[projectContext](t, session, "get_project_context", map[string]any{"project": "DanceNote"})
	if res.IsError {
		t.Fatalf("unexpected error: %s", errorText(res))
	}
	if len(out.ActiveTickets) != 2 {
		t.Fatalf("expected 2 active (in_progress) tickets, got %d: %+v", len(out.ActiveTickets), out.ActiveTickets)
	}
	if len(out.BlockedTickets) != 0 {
		t.Fatalf("expected 0 blocked tickets, got %d", len(out.BlockedTickets))
	}
	if len(out.Documentation) != 1 || out.Documentation[0] != "docs/video-processing.md" {
		t.Fatalf("unexpected documentation: %+v", out.Documentation)
	}
	if out.Metrics.Total != 4 || out.Metrics.CompletionPercent != 50 {
		t.Fatalf("unexpected metrics: %+v", out.Metrics)
	}
	if out.Git.IsRepo {
		t.Fatalf("expected is_repo=false for a plain temp dir, got %+v", out.Git)
	}
}

func TestGetProjectUnknown(t *testing.T) {
	session, _ := newTestSession(t)
	_, res := callTool[projectInfo](t, session, "get_project", map[string]any{"project": "Nope"})
	if !res.IsError {
		t.Fatal("expected error for unknown project")
	}
}

func TestListTicketsTool(t *testing.T) {
	session, _ := newTestSession(t)
	out, res := callTool[listTicketsResult](t, session, "list_tickets", map[string]any{
		"project": "DanceNote",
		"status":  "done",
	})
	if res.IsError {
		t.Fatalf("unexpected error: %s", errorText(res))
	}
	if len(out.Tickets) != 2 {
		t.Fatalf("expected 2 done tickets, got %d: %+v", len(out.Tickets), out.Tickets)
	}
}

func TestSearchTicketsTool(t *testing.T) {
	session, _ := newTestSession(t)
	out, res := callTool[listTicketsResult](t, session, "search_tickets", map[string]any{
		"project": "DanceNote",
		"query":   "worker",
	})
	if res.IsError {
		t.Fatalf("unexpected error: %s", errorText(res))
	}
	if len(out.Tickets) != 1 || out.Tickets[0].ID != "DN-42" {
		t.Fatalf("unexpected result: %+v", out)
	}
}

func TestCreateAndUpdateTicketToolsPersist(t *testing.T) {
	session, root := newTestSession(t)

	created, res := callTool[ticket.Ticket](t, session, "create_ticket", map[string]any{
		"project": "DanceNote",
		"title":   "Add retry handling",
	})
	if res.IsError {
		t.Fatalf("create_ticket: %s", errorText(res))
	}
	if created.ID != "DN-43" {
		t.Fatalf("expected generated id DN-43, got %s", created.ID)
	}

	updated, res := callTool[ticket.Ticket](t, session, "update_ticket", map[string]any{
		"project":   "DanceNote",
		"ticket_id": "DN-43",
		"status":    "ready",
	})
	if res.IsError {
		t.Fatalf("update_ticket: %s", errorText(res))
	}
	if updated.Status != ticket.StatusReady {
		t.Fatalf("expected status ready, got %s", updated.Status)
	}

	reloaded, err := project.LoadProject("DanceNote", root, root)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	got, err := reloaded.GetTicket("DN-43")
	if err != nil {
		t.Fatalf("GetTicket after reload: %v", err)
	}
	if got.Status != ticket.StatusReady {
		t.Fatalf("update not persisted: got status %s", got.Status)
	}
}

func TestUpdateTicketInvalidStatus(t *testing.T) {
	session, _ := newTestSession(t)
	_, res := callTool[ticket.Ticket](t, session, "update_ticket", map[string]any{
		"project":   "DanceNote",
		"ticket_id": "DN-42",
		"status":    "not-a-status",
	})
	if !res.IsError {
		t.Fatal("expected error for invalid status")
	}
}

func TestReadProjectResource(t *testing.T) {
	session, _ := newTestSession(t)
	res, err := session.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "project://DanceNote"})
	if err != nil {
		t.Fatalf("ReadResource: %v", err)
	}
	if len(res.Contents) != 1 {
		t.Fatalf("expected 1 content item, got %d", len(res.Contents))
	}
	var info projectInfo
	if err := json.Unmarshal([]byte(res.Contents[0].Text), &info); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if info.Name != "DanceNote" {
		t.Fatalf("unexpected project info: %+v", info)
	}
}

func TestReadTicketResource(t *testing.T) {
	session, _ := newTestSession(t)
	res, err := session.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "project://DanceNote/ticket/DN-42"})
	if err != nil {
		t.Fatalf("ReadResource: %v", err)
	}
	var tk ticket.Ticket
	if err := json.Unmarshal([]byte(res.Contents[0].Text), &tk); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if tk.ID != "DN-42" {
		t.Fatalf("unexpected ticket: %+v", tk)
	}
}

func TestReadDocResource(t *testing.T) {
	session, _ := newTestSession(t)
	res, err := session.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "project://DanceNote/doc/docs/video-processing.md"})
	if err != nil {
		t.Fatalf("ReadResource: %v", err)
	}
	if res.Contents[0].MIMEType != "text/markdown" {
		t.Fatalf("expected text/markdown, got %s", res.Contents[0].MIMEType)
	}
	if res.Contents[0].Text == "" {
		t.Fatal("expected non-empty doc content")
	}
}

func TestReadResourceUnknownProject(t *testing.T) {
	session, _ := newTestSession(t)
	_, err := session.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "project://Nope"})
	if err == nil {
		t.Fatal("expected error for unknown project")
	}
}

func TestClaimAndNoteWorkflow(t *testing.T) {
	session, _ := newTestSession(t)
	created, res := callTool[ticket.Ticket](t, session, "create_ticket", map[string]any{
		"project": "DanceNote", "title": "agent work", "status": "ready", "agent": "planner",
	})
	if res.IsError {
		t.Fatalf("create_ticket: %s", errorText(res))
	}

	ready, res := callTool[listTicketsResult](t, session, "next_ready_tickets", map[string]any{"project": "DanceNote"})
	if res.IsError || len(ready.Tickets) == 0 || ready.Tickets[0].ID != created.ID {
		t.Fatalf("next_ready_tickets: %+v %s", ready, errorText(res))
	}

	claimed, res := callTool[ticket.Ticket](t, session, "claim_ticket", map[string]any{
		"project": "DanceNote", "ticket_id": created.ID, "agent": "worker-1",
	})
	if res.IsError || claimed.Assignee != "worker-1" || claimed.Status != ticket.StatusInProgress {
		t.Fatalf("claim_ticket: %+v %s", claimed, errorText(res))
	}

	_, res = callTool[ticket.Ticket](t, session, "claim_ticket", map[string]any{
		"project": "DanceNote", "ticket_id": created.ID, "agent": "worker-2",
	})
	if !res.IsError || !strings.Contains(errorText(res), "worker-1") {
		t.Fatalf("second claim should fail naming the holder, got %q", errorText(res))
	}

	noted, res := callTool[ticket.Ticket](t, session, "update_ticket", map[string]any{
		"project": "DanceNote", "ticket_id": created.ID, "agent": "worker-1", "note": "halfway there",
	})
	if res.IsError {
		t.Fatalf("update_ticket: %s", errorText(res))
	}
	last := noted.Activity[len(noted.Activity)-1]
	if last.Kind != ticket.ActivityNote || last.Author != "worker-1" || last.Text != "halfway there" {
		t.Fatalf("unexpected last activity: %+v", last)
	}
}

func TestJiraKeysCreateSearchAndValidate(t *testing.T) {
	session, _ := newTestSession(t)

	created, res := callTool[ticket.Ticket](t, session, "create_ticket", map[string]any{
		"project": "DanceNote",
		"title":   "Part of a Jira story",
		"jira":    []string{"PROJ-123"},
	})
	if res.IsError {
		t.Fatalf("create_ticket: %s", errorText(res))
	}
	if len(created.Jira) != 1 || created.Jira[0] != "PROJ-123" {
		t.Fatalf("expected jira key on created ticket, got %+v", created.Jira)
	}

	out, res := callTool[listTicketsResult](t, session, "search_tickets", map[string]any{
		"project": "DanceNote",
		"query":   "proj-123",
	})
	if res.IsError || len(out.Tickets) != 1 || out.Tickets[0].ID != created.ID {
		t.Fatalf("expected search by jira key to find %s, got %+v", created.ID, out)
	}

	_, res = callTool[ticket.Ticket](t, session, "update_ticket", map[string]any{
		"project":   "DanceNote",
		"ticket_id": created.ID,
		"jira":      []string{"not a key"},
	})
	if !res.IsError {
		t.Fatal("expected an invalid jira key to be rejected")
	}
}

// TestReleaseTicketTool covers LT-12: an agent must be able to release a
// ticket without sending an empty assignee string, which some MCP clients
// can't do.
func TestReleaseTicketTool(t *testing.T) {
	session, _ := newTestSession(t)

	created, res := callTool[ticket.Ticket](t, session, "create_ticket", map[string]any{
		"project": "DanceNote",
		"title":   "Release me",
		"status":  "ready",
	})
	if res.IsError {
		t.Fatalf("create_ticket: %s", errorText(res))
	}
	if _, res := callTool[ticket.Ticket](t, session, "claim_ticket", map[string]any{
		"project": "DanceNote", "ticket_id": created.ID, "agent": "agent-a",
	}); res.IsError {
		t.Fatalf("claim_ticket: %s", errorText(res))
	}

	released, res := callTool[ticket.Ticket](t, session, "release_ticket", map[string]any{
		"project": "DanceNote", "ticket_id": created.ID, "agent": "agent-a", "note": "left off at tests",
	})
	if res.IsError {
		t.Fatalf("release_ticket: %s", errorText(res))
	}
	if released.Assignee != "" || released.Status != ticket.StatusReady {
		t.Fatalf("expected unassigned/ready, got %q/%s", released.Assignee, released.Status)
	}
}

func TestInstructionsCoverOrchestratedAgents(t *testing.T) {
	session, _ := newTestSession(t)

	got := session.InitializeResult().Instructions
	for _, want := range []string{
		"If your prompt already names your ticket",
		"Don't call get_project_context or next_ready_tickets",
		"Don't call create_ticket for follow-up work, unless your prompt says to",
		"don't touch the board at all",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("instructions lack %q", want)
		}
	}
}

func TestPickAgentNameAvoidsAssignees(t *testing.T) {
	session, _ := newTestSession(t)

	held := map[string]bool{}
	for _, name := range names.All[:3] {
		_, res := callTool[ticket.Ticket](t, session, "create_ticket", map[string]any{
			"project":  "DanceNote",
			"title":    "Held by " + name,
			"assignee": name,
		})
		if res.IsError {
			t.Fatalf("create_ticket: %s", errorText(res))
		}
		held[name] = true
	}

	known := map[string]bool{}
	for _, name := range names.All {
		known[name] = true
	}
	for i := 0; i < 20; i++ {
		got, res := callTool[pickAgentNameResult](t, session, "pick_agent_name", map[string]any{"project": "DanceNote"})
		if res.IsError {
			t.Fatalf("pick_agent_name: %s", errorText(res))
		}
		if held[got.Name] || !known[got.Name] {
			t.Fatalf("expected a bundled name nobody holds, got %q", got.Name)
		}
	}
}

func TestArchivedTicketsStayOutOfListings(t *testing.T) {
	session, _, p := newTestSessionWithProject(t)
	if n, err := p.ArchiveDone("test"); err != nil || n != 2 {
		t.Fatalf("ArchiveDone: archived %d, err %v; the fixture has two done tickets", n, err)
	}
	ids := func(ts []ticket.Ticket) []string {
		var out []string
		for _, tk := range ts {
			out = append(out, tk.ID)
		}
		return out
	}

	listed, res := callTool[listTicketsResult](t, session, "list_tickets", map[string]any{"project": "DanceNote"})
	if res.IsError || slices.Contains(ids(listed.Tickets), "DN-38") || slices.Contains(ids(listed.Tickets), "DN-40") {
		t.Fatalf("list_tickets should leave out archived tickets, got %v", ids(listed.Tickets))
	}
	done, res := callTool[listTicketsResult](t, session, "list_tickets", map[string]any{"project": "DanceNote", "status": "done"})
	if res.IsError || len(done.Tickets) != 0 {
		t.Fatalf("filtering by done should still leave out archived tickets, got %v", ids(done.Tickets))
	}
	found, res := callTool[listTicketsResult](t, session, "search_tickets", map[string]any{"project": "DanceNote", "query": "schema"})
	if res.IsError || slices.Contains(ids(found.Tickets), "DN-38") {
		t.Fatalf("search_tickets should leave out archived tickets, got %v", ids(found.Tickets))
	}

	archived, res := callTool[listTicketsResult](t, session, "list_archived_tickets", map[string]any{"project": "DanceNote"})
	if res.IsError {
		t.Fatalf("list_archived_tickets: %s", errorText(res))
	}
	got := ids(archived.Tickets)
	slices.Sort(got)
	if !slices.Equal(got, []string{"DN-38", "DN-40"}) {
		t.Fatalf("expected only the archived tickets, got %v", got)
	}

	one, res := callTool[ticket.Ticket](t, session, "get_ticket", map[string]any{"project": "DanceNote", "ticket_id": "DN-38"})
	if res.IsError || one.ID != "DN-38" || one.ArchivedAt.IsZero() {
		t.Fatalf("get_ticket should still return an archived ticket by id, got %+v", one)
	}
}

func allText(res *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
			b.WriteString("\n")
		}
	}
	return b.String()
}

func TestHumanAnswerReachesTheAgent(t *testing.T) {
	t.Setenv("LOCALTASK_URL", "http://taskboard.localhost:8420/")
	session, _, p := newTestSessionWithProject(t)

	_, res := callTool[ticket.Ticket](t, session, "update_ticket", map[string]any{
		"project": "DanceNote", "ticket_id": "DN-42", "agent": "Rand",
		"needs_human": map[string]any{"kind": "question", "request": "Which codec?"},
	})
	text := allText(res)
	if !strings.Contains(text, "waiting on the human") ||
		!strings.Contains(text, "http://taskboard.localhost:8420/api/projects/DanceNote/tickets/DN-42/human-answer?wait=3600") {
		t.Fatalf("expected how-to-hear-back notice with watcher command, got:\n%s", text)
	}

	answer := "H.264"
	if _, err := p.UpdateTicket("DN-42", project.TicketPatch{Note: &answer, NoteAnswersHuman: true, Author: "web"}); err != nil {
		t.Fatalf("UpdateTicket: %v", err)
	}

	_, res = callTool[map[string]any](t, session, "list_projects", map[string]any{})
	if text := allText(res); !strings.Contains(text, "They answered: H.264") {
		t.Fatalf("expected the answer attached to the next call, got:\n%s", text)
	}
	_, res = callTool[map[string]any](t, session, "list_projects", map[string]any{})
	if text := allText(res); strings.Contains(text, "LocalTask notice") {
		t.Fatalf("expected the answer delivered only once, got:\n%s", text)
	}
}

func TestWaitForHuman(t *testing.T) {
	session, _, p := newTestSessionWithProject(t)
	callTool[ticket.Ticket](t, session, "update_ticket", map[string]any{
		"project": "DanceNote", "ticket_id": "DN-42", "agent": "Rand",
		"needs_human": map[string]any{"kind": "decision", "request": "A or B?"},
	})

	timedOut, _ := callTool[waitForHumanResult](t, session, "wait_for_human", map[string]any{
		"project": "DanceNote", "ticket_id": "DN-42", "timeout_seconds": 1,
	})
	if timedOut.Answered || timedOut.NeedsHuman == nil {
		t.Fatalf("expected a timeout with the request still open, got %+v", timedOut)
	}

	go func() {
		time.Sleep(200 * time.Millisecond)
		b := "B"
		p.UpdateTicket("DN-42", project.TicketPatch{Note: &b, NoteAnswersHuman: true, Author: "web"})
	}()
	got, res := callTool[waitForHumanResult](t, session, "wait_for_human", map[string]any{
		"project": "DanceNote", "ticket_id": "DN-42", "timeout_seconds": 30,
	})
	if !got.Answered || got.HumanAnswer == nil || got.HumanAnswer.Answer != "B" || got.HumanAnswer.Request != "A or B?" {
		t.Fatalf("expected the answer B, got %+v", got)
	}
	if strings.Contains(allText(res), "LocalTask notice: The human answered") {
		t.Fatal("wait_for_human already returned the answer; it shouldn't be attached again")
	}
}
