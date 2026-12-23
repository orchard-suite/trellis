package server

import (
	"net/http"
	"strconv"
	"time"

	"github.com/orchard-suite/trellis/internal/rubric"
)

// Rubrics is what GET /v1/rubrics answers: the day's score of every
// rubric the board scores, each with what moved and the ranked actions.
type Rubrics struct {
	RefreshedAt *time.Time   `json:"refreshed_at"`
	Rubrics     []rubric.Day `json:"rubrics"`
}

// RubricDay is what GET /v1/rubrics/{id} answers: the day's score, what
// moved since the day before, the ranked actions, and the kept scores of
// the days asked for, oldest first.
type RubricDay struct {
	RefreshedAt time.Time `json:"refreshed_at"`
	rubric.Day
	History RubricHistory `json:"history"`
}

// RubricHistory is the scores kept for a rubric from Since, one a day.
type RubricHistory struct {
	Since  string         `json:"since"`
	Days   int            `json:"days"`
	Scores []rubric.Score `json:"scores"`
}

// rubricRoutes are the rubric routes, served on both ports: behind the
// sign-in gate on the session port, and by bearer token on the machine
// door.
func (s *Server) rubricRoutes(handle func(pattern string, h http.Handler)) {
	handle("GET /v1/rubrics", http.HandlerFunc(s.rubricsJSON))
	handle("GET /v1/rubrics/{id}", http.HandlerFunc(s.rubricJSON))
	handle("GET /v1/rubrics/{id}/score", http.HandlerFunc(s.rubricPart))
	handle("GET /v1/rubrics/{id}/diff", http.HandlerFunc(s.rubricPart))
	handle("GET /v1/rubrics/{id}/actions", http.HandlerFunc(s.rubricPart))
	handle("GET /v1/rubrics/{id}/history", http.HandlerFunc(s.rubricHistory))
}

func (s *Server) rubricsJSON(w http.ResponseWriter, _ *http.Request) {
	out := Rubrics{Rubrics: []rubric.Day{}}
	if snap := s.board.Latest(); snap != nil {
		t := snap.RefreshedAt
		out.RefreshedAt = &t
		if snap.Scores != nil {
			out.Rubrics = snap.Scores
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

// day is the latest pass's day of the rubric the route names, or false
// after answering 404.
func (s *Server) day(w http.ResponseWriter, r *http.Request) (rubric.Day, time.Time, bool) {
	id := r.PathValue("id")
	if snap := s.board.Latest(); snap != nil {
		for _, d := range snap.Scores {
			if d.Score.Rubric == id {
				return d, snap.RefreshedAt, true
			}
		}
	}
	writeJSON(w, http.StatusNotFound, map[string]string{"error": "the board scores no rubric " + id})
	return rubric.Day{}, time.Time{}, false
}

func (s *Server) rubricJSON(w http.ResponseWriter, r *http.Request) {
	d, at, ok := s.day(w, r)
	if !ok {
		return
	}
	h, ok := s.keptDays(w, r, d.Score.Rubric, at)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, RubricDay{RefreshedAt: at, Day: d, History: h})
}

// rubricPart answers one part of the day: the score, the diff, or the
// actions, by the route's last segment.
func (s *Server) rubricPart(w http.ResponseWriter, r *http.Request) {
	d, _, ok := s.day(w, r)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	switch r.Pattern[len("GET /v1/rubrics/{id}/"):] {
	case "score":
		writeJSON(w, http.StatusOK, d.Score)
	case "diff":
		writeJSON(w, http.StatusOK, d.Diff)
	default:
		writeJSON(w, http.StatusOK, d.Actions)
	}
}

func (s *Server) rubricHistory(w http.ResponseWriter, r *http.Request) {
	d, at, ok := s.day(w, r)
	if !ok {
		return
	}
	h, ok := s.keptDays(w, r, d.Score.Rubric, at)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, h)
}

// keptDays reads the scores kept for the rubric over ?days= days, 7 when
// not asked, counting the pass's own day.
func (s *Server) keptDays(w http.ResponseWriter, r *http.Request, id string, at time.Time) (RubricHistory, bool) {
	days := 7
	if v := r.URL.Query().Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 731 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "days is a whole number from 1 to 731"})
			return RubricHistory{}, false
		}
		days = n
	}
	since := at.UTC().AddDate(0, 0, 1-days).Format(time.DateOnly)
	scores, err := s.board.ScoreDays(r.Context(), id, since)
	if err != nil {
		s.log.ErrorContext(r.Context(), "kept scores could not be read", "rubric", id, "error", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the kept scores could not be read"})
		return RubricHistory{}, false
	}
	return RubricHistory{Since: since, Days: days, Scores: scores}, true
}
