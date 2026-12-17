package httpapi

import (
	"errors"
	"net/http"
	"sort"
	"strconv"
	"time"

	"localtask/internal/project"
	"localtask/internal/ticket"
)

var errInvalidWait = errors.New("wait must be a whole number of seconds")

// humanAnswerResponse is what a background watcher gets back from
// handleHumanAnswer.
type humanAnswerResponse struct {
	// Answered is false while the ticket still waits on the human.
	Answered    bool                 `json:"answered"`
	NeedsHuman  *ticket.HumanRequest `json:"needs_human,omitempty"`
	HumanAnswer *ticket.HumanAnswer  `json:"human_answer,omitempty"`
}

// maxHumanWait caps how long one request to handleHumanAnswer holds.
const maxHumanWait = time.Hour

// handleHumanAnswer reports whether a ticket still waits on the human.
// With ?wait=<seconds> it holds the request until the human answers or the
// wait runs out, so an agent can run it as a background command that
// wakes the agent by exiting.
func (s *Server) handleHumanAnswer(w http.ResponseWriter, r *http.Request) {
	p, ok := s.project(w, r)
	if !ok {
		return
	}
	wait := time.Duration(0)
	if v := r.URL.Query().Get("wait"); v != "" {
		secs, err := strconv.Atoi(v)
		if err != nil || secs < 0 {
			writeError(w, http.StatusBadRequest, errInvalidWait)
			return
		}
		wait = min(time.Duration(secs)*time.Second, maxHumanWait)
	}
	t, err := p.WaitForHuman(r.Context(), r.PathValue("ticket"), wait)
	if err != nil {
		if r.Context().Err() != nil {
			return // the client went away
		}
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, humanAnswerResponse{
		Answered:    t.NeedsHuman == nil,
		NeedsHuman:  t.NeedsHuman,
		HumanAnswer: t.HumanAnswer,
	})
}

type needsHumanItem struct {
	Project string        `json:"project"`
	Ticket  ticket.Ticket `json:"ticket"`
}

// handleNeedsHuman lists every ticket waiting on the human, across all
// projects, oldest request first. The web UI polls it to badge the tab
// and alert the human.
func (s *Server) handleNeedsHuman(w http.ResponseWriter, _ *http.Request) {
	yes := true
	out := []needsHumanItem{}
	for name, p := range s.registry.List() {
		for _, t := range p.ListTickets(project.TicketFilter{NeedsHuman: &yes}) {
			t.Activity = nil // not needed for alerts; keeps the poll small
			out = append(out, needsHumanItem{Project: name, Ticket: t})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Ticket.NeedsHuman.RequestedAt.Before(out[j].Ticket.NeedsHuman.RequestedAt)
	})
	writeJSON(w, http.StatusOK, out)
}
