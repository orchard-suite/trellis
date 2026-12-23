package rubric

import (
	"math"
	"sort"
	"time"
)

// State is where a criterion stands.
type State string

const (
	Met     State = "met"
	Partial State = "partial"
	Missing State = "missing"
	// Unknown is a measure no source could read: it earns no points, and
	// it is never zero.
	Unknown State = "unknown"
)

// Check is the state as a catalog scorecard reads it: pass, fail, or
// unknown.
func (s State) Check() string {
	switch s {
	case Met:
		return "pass"
	case Unknown:
		return "unknown"
	}
	return "fail"
}

// Score is one rubric scored over one pass.
type Score struct {
	Rubric  string    `json:"rubric"`
	Title   string    `json:"title"`
	Version int       `json:"version"`
	Hash    string    `json:"hash"`
	Better  Better    `json:"better"`
	Max     float64   `json:"max"`
	Subject Ref       `json:"subject"`
	Day     string    `json:"day"`
	At      time.Time `json:"at"`
	// Total is the score: the points earned, or, when lower is better,
	// the points lost.
	Total float64 `json:"total"`
	// Evidence is how complete the evidence behind the total was: the
	// share of the points whose measure was judged, in percent.
	Evidence float64 `json:"evidence"`
	// Weakest is the category furthest from its best.
	Weakest    string           `json:"weakest"`
	Categories []CategoryScore  `json:"categories"`
	Criteria   []CriterionScore `json:"criteria"`
}

// CategoryScore is one category's part of the score.
type CategoryScore struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Max      float64 `json:"max"`
	Points   float64 `json:"points"`
	Evidence float64 `json:"evidence"`
	// Worst is the criterion that loses the most.
	Worst string `json:"worst"`
	// Part is set on an aggregate's category: the rubric it scores and
	// its own score.
	Part *PartScore `json:"part,omitempty"`
}

// PartScore is the rubric an aggregate's category scores, as it was
// scored: its version, its way, its max, and its own total.
type PartScore struct {
	Rubric  string  `json:"rubric"`
	Version int     `json:"version"`
	Hash    string  `json:"hash"`
	Better  Better  `json:"better"`
	Max     float64 `json:"max"`
	Subject Ref     `json:"subject"`
	Total   float64 `json:"total"`
	// Scored is false when the rubrics in force do not score the part:
	// its criteria are unknown and it earns nothing.
	Scored bool `json:"scored"`
}

// CriterionScore is one criterion's state and the points it holds.
type CriterionScore struct {
	ID       string `json:"id"`
	Category string `json:"category"`
	Title    string `json:"title"`
	State    State  `json:"state"`
	// Measure is nil when it is unknown.
	Measure *float64 `json:"measure"`
	Unit    string   `json:"unit,omitempty"`
	Max     float64  `json:"max"`
	// Points is its part of the total, as the total reads; Lost is what
	// it lacks of being met.
	Points   float64 `json:"points"`
	Lost     float64 `json:"lost"`
	Evidence float64 `json:"evidence"`
	Reading  Reading `json:"reading"`
	// Digest is what the criterion asks, so two versions are compared by
	// what they measure.
	Digest string `json:"digest"`
	// Part is set on an aggregate's criterion: the part rubric it comes
	// from, as rubric@vN, with the parts between when parts nest.
	Part string `json:"part,omitempty"`
}

// Day is a rubric's day: its score, what moved since the day before, and
// what to do next, with the links people follow.
type Day struct {
	Score   Score   `json:"score"`
	Diff    Diff    `json:"diff"`
	Actions Actions `json:"actions"`
	// Document is where people read the rubric, when it names one.
	Document string `json:"document,omitempty"`
}

func round(v float64) float64 { return math.Round(v*100) / 100 }

// earns is the share of a criterion's points its reading earns, and its
// state.
func earns(c *Criterion, r Reading) (State, float64) {
	if !r.Known {
		return Unknown, 0
	}
	if c.Bands.Met.holds(r.Value) {
		return Met, 1
	}
	if p := c.Bands.Partial; p != nil && p.holds(r.Value) {
		return Partial, p.Earns
	}
	return Missing, 0
}

// Settle scores a rubric from its readings, in its criteria's order. Each
// criterion named in met is scored as met, whatever it read: that is how
// a what-if is scored, by the same code as the score itself.
//
// An aggregate settles each part as its own rubric and weighs it in.
func Settle(r *Rubric, readings []Reading, at time.Time, met ...string) Score {
	if r.Aggregate() {
		return settleParts(r, readings, at, met)
	}
	forced := map[string]bool{}
	for _, id := range met {
		forced[id] = true
	}
	s := header(r, at)
	i := 0
	known := 0.0
	for _, cat := range r.Categories {
		cs := CategoryScore{ID: cat.ID, Title: cat.Title, Max: cat.Weight}
		worst, worstLost := "", -1.0
		catKnown := 0.0
		for _, c := range cat.Criteria {
			rd := readings[i]
			i++
			state, share := earns(c, rd)
			if forced[c.ID] {
				state, share = Met, 1
			}
			earned := round(c.Points * share)
			lost := round(c.Points - earned)
			points := earned
			if r.Better == Lower {
				points = lost
			}
			ev := rd.Evidence()
			if forced[c.ID] {
				ev = 100
			}
			cr := CriterionScore{ID: c.ID, Category: cat.ID, Title: c.Title, State: state, Unit: c.Measure.Unit(), Max: c.Points, Points: points, Lost: lost, Evidence: ev, Reading: rd, Digest: c.Digest()}
			if rd.Known {
				v := rd.Value
				cr.Measure = &v
			}
			s.Criteria = append(s.Criteria, cr)
			cs.Points = round(cs.Points + points)
			catKnown += c.Points * ev / 100
			if lost > worstLost {
				worst, worstLost = c.ID, lost
			}
		}
		cs.Worst = worst
		cs.Evidence = round(catKnown * 100 / cat.Weight)
		known += catKnown
		s.Total = round(s.Total + cs.Points)
		s.Categories = append(s.Categories, cs)
	}
	s.Evidence = round(known * 100 / r.Max)
	s.Weakest = weakest(s.Categories, r.Better)
	return s
}

func header(r *Rubric, at time.Time) Score {
	return Score{Rubric: r.ID, Title: r.Title, Version: r.Version, Hash: r.Hash, Better: r.Better, Max: r.Max, Subject: r.Subject, At: at.UTC(), Day: at.UTC().Format(time.DateOnly), Categories: []CategoryScore{}, Criteria: []CriterionScore{}}
}

// weakest is the category with the least of its weight earned: the lowest
// share of points, or, when lower is better, the highest.
func weakest(cats []CategoryScore, b Better) string {
	out, worstShare := "", math.Inf(1)
	for _, c := range cats {
		earned := c.Points / c.Max
		if b == Lower {
			earned = 1 - earned
		}
		if earned < worstShare {
			out, worstShare = c.ID, earned
		}
	}
	return out
}

// Scored scores a rubric over one pass.
func Scored(r *Rubric, in Input) Score {
	return Settle(r, Read(r, in), in.At)
}

// gain is how far a what-if moves the total the better way.
func gain(b Better, from, to float64) float64 {
	if b == Lower {
		return round(from - to)
	}
	return round(to - from)
}

// Actions are what to do next: every criterion not met, the largest gain
// first, each with the score it would bring.
type Actions struct {
	Rubric  string   `json:"rubric"`
	Version int      `json:"version"`
	Total   float64  `json:"total"`
	Actions []Action `json:"actions"`
	// Top is the score if the first five were done.
	Top *TopActions `json:"top,omitempty"`
}

// Action is one criterion not met and the one sentence that meets it.
type Action struct {
	Criterion string `json:"criterion"`
	Category  string `json:"category"`
	// Part is the part rubric an aggregate's action comes from.
	Part     string   `json:"part,omitempty"`
	Title    string   `json:"title"`
	State    State    `json:"state"`
	Action   string   `json:"action"`
	Effort   Effort   `json:"effort"`
	Refs     []string `json:"refs,omitempty"`
	Rules    []string `json:"rules,omitempty"`
	Findings int      `json:"findings"`
	// Gain is the points it wins back; WhatIf is the total scored again
	// with it met.
	Gain   float64 `json:"gain"`
	WhatIf float64 `json:"what_if"`
}

// TopActions is the score scored again with the first actions met.
type TopActions struct {
	Criteria []string `json:"criteria"`
	Gain     float64  `json:"gain"`
	WhatIf   float64  `json:"what_if"`
}

// TopCount is how many of the ranked actions the top what-if meets.
const TopCount = 5

// Rank orders every criterion not met by the points it would win back,
// then by effort, smallest first, then by id; each what-if is the rubric
// scored again from the same readings with that criterion met.
func Rank(r *Rubric, readings []Reading, s Score) Actions {
	out := Actions{Rubric: r.ID, Version: r.Version, Total: s.Total, Actions: []Action{}}
	for i, c := range r.Criteria() {
		if s.Criteria[i].State == Met {
			continue
		}
		what := Settle(r, readings, s.At, c.ID)
		rd := readings[i]
		out.Actions = append(out.Actions, Action{Criterion: c.ID, Category: c.Category, Part: s.Criteria[i].Part, Title: c.Title, State: s.Criteria[i].State, Action: c.Action, Effort: c.Effort, Refs: c.Refs, Rules: rd.Rules, Findings: rd.Findings, Gain: gain(r.Better, s.Total, what.Total), WhatIf: what.Total})
	}
	sort.SliceStable(out.Actions, func(i, j int) bool {
		a, b := out.Actions[i], out.Actions[j]
		if a.Gain != b.Gain {
			return a.Gain > b.Gain
		}
		if a.Effort.rank() != b.Effort.rank() {
			return a.Effort.rank() < b.Effort.rank()
		}
		return a.Criterion < b.Criterion
	})
	if len(out.Actions) > 0 {
		n := min(TopCount, len(out.Actions))
		ids := make([]string, 0, n)
		for _, a := range out.Actions[:n] {
			ids = append(ids, a.Criterion)
		}
		what := Settle(r, readings, s.At, ids...)
		out.Top = &TopActions{Criteria: ids, Gain: gain(r.Better, s.Total, what.Total), WhatIf: what.Total}
	}
	return out
}

// Today scores a rubric over one pass and says what moved since the score
// kept before it, prev, which may be nil. It is a pure function: the same
// rubric, pass, and prev give the same bytes.
func Today(r *Rubric, in Input, prev *Score) Day {
	readings := Read(r, in)
	s := Settle(r, readings, in.At)
	return Day{Score: s, Diff: Compare(prev, s), Actions: Rank(r, readings, s)}
}
