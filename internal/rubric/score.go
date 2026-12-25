package rubric

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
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
	// NotApplicable is a measure whose subject set is empty, in a rubric
	// that excludes what is unread: it is out of the score and the
	// evidence alike.
	NotApplicable State = "not_applicable"
)

// NotRead is the word a reader is shown for an unknown criterion that its
// rubric leaves out of the score (unread: excluded): it is not read, where
// an unknown criterion of a rubric that counts what is unread had no data
// and earns nothing. The score keeps the state unknown either way, with
// CriterionScore.NotRead beside it.
const NotRead = "not_read"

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
	// share of the points whose measure was judged, in percent; with
	// unread excluded, the read points over the applicable points.
	Evidence float64 `json:"evidence"`
	// Unread is excluded when the rubric leaves unread criteria out of
	// the score, so the total is earned over read points.
	Unread Unread `json:"unread,omitempty"`
	// Earned, Read, and Applicable are points: what the criteria earned,
	// the points of those that were read, and the points of those that
	// apply. With unread excluded, the total is Earned over Read, scaled
	// to max, and the evidence Read over Applicable.
	Earned     float64 `json:"earned"`
	Read       float64 `json:"read"`
	Applicable float64 `json:"applicable"`
	// FlagBelow is the evidence under which a category is flagged.
	FlagBelow float64 `json:"flag_below"`
	// Provisional is set while a condition of the rubric's provisional
	// holds; ProvisionalWhy says which.
	Provisional    bool     `json:"provisional,omitempty"`
	ProvisionalWhy []string `json:"provisional_why,omitempty"`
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
	// Earned, Read, and Applicable are the category's points, as the
	// score's are.
	Earned     float64 `json:"earned"`
	Read       float64 `json:"read"`
	Applicable float64 `json:"applicable"`
	// Flagged is set when it applies and its evidence is under the
	// rubric's flag_below.
	Flagged bool `json:"flagged,omitempty"`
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
	// Provisional is set while a condition of the part's own provisional
	// holds.
	Provisional bool `json:"provisional,omitempty"`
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
	// NotRead is set on an unknown criterion that is out of the score: its
	// rubric, or the part it comes from, excludes what is unread.
	NotRead bool `json:"not_read,omitempty"`
	// Part is set on an aggregate's criterion: the part rubric it comes
	// from, as rubric@vN, with the parts between when parts nest.
	Part string `json:"part,omitempty"`
}

// Shown is the criterion's state as every reader shows it: its state, or
// not_read for one out of the score.
func (c CriterionScore) Shown() string {
	if c.NotRead {
		return NotRead
	}
	return string(c.State)
}

// Check is the criterion's state as a catalog's checks map holds it: pass
// when met; fail when partial or missing; unknown when it had no data;
// not_read when its rubric leaves it out of the score; and not_applicable
// when nothing is in its scope. A scorecard holds an entity below a level
// for unknown and not_read alike, and leaves out a criterion that does not
// apply: neither ever reads as a pass.
func (c CriterionScore) Check() string {
	switch {
	case c.State == Met:
		return "pass"
	case c.State == NotApplicable:
		return string(NotApplicable)
	case c.NotRead:
		return NotRead
	case c.State == Unknown:
		return string(Unknown)
	}
	return "fail"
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
// state: by its credit, in proportion, or by its bands. A rubric that
// excludes what is unread reads an empty measure as not applicable.
func earns(c *Criterion, r Reading, excluded bool) (State, float64) {
	if r.Empty && excluded {
		return NotApplicable, 0
	}
	if !r.Known {
		return Unknown, 0
	}
	if cr := c.credit(); cr != nil {
		share := cr.Share(r.Value)
		switch {
		case share >= 1:
			return Met, 1
		case share <= 0:
			return Missing, 0
		}
		return Partial, share
	}
	if c.Bands.Met.holds(r.Value) {
		return Met, 1
	}
	if p := c.Bands.Partial; p != nil && p.holds(r.Value) {
		return Partial, p.Earns
	}
	return Missing, 0
}

// over is a total from points earned over points read, scaled to max:
// what an excluding rubric and an excluding aggregate score. With nothing
// read it earns nothing.
func over(b Better, earned, read, max float64) float64 {
	share := 0.0
	if read > 0 {
		share = earned / read
	}
	if b == Lower {
		return round(max * (1 - share))
	}
	return round(max * share)
}

// share100 is part over all in percent, 0 when all is 0.
func share100(part, all float64) float64 {
	if all <= 0 {
		return 0
	}
	return round(part * 100 / all)
}

// Settle scores a rubric from its readings, in its criteria's order. Each
// criterion named in met is scored as met, whatever it read: that is how
// a what-if is scored, by the same code as the score itself.
//
// A rubric that excludes what is unread scores the points earned over the
// points read, and gives the read over the applicable as its evidence.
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
	ex := r.excludes()
	s := header(r, at)
	i := 0
	known := 0.0
	var earnedAll, readAll, applicable float64
	for _, cat := range r.Categories {
		cs := CategoryScore{ID: cat.ID, Title: cat.Title, Max: cat.Weight}
		worst, worstLost := "", -1.0
		var catKnown, catEarned, catRead, catApp float64
		for _, c := range cat.Criteria {
			rd := readings[i]
			i++
			state, share := earns(c, rd, ex)
			if forced[c.ID] && state != NotApplicable {
				state, share = Met, 1
			}
			earned := round(c.Points * share)
			lost := round(c.Points - earned)
			if state == NotApplicable {
				lost = 0
			}
			points := earned
			if r.Better == Lower {
				points = lost
			}
			if ex && state == Unknown {
				points = 0
			}
			ev := rd.Evidence()
			if forced[c.ID] {
				ev = 100
			}
			if state == NotApplicable {
				ev = 0
			}
			digest := c.Digest()
			if ex {
				digest = excludedDigest(digest)
			}
			cr := CriterionScore{ID: c.ID, Category: cat.ID, Title: c.Title, State: state, NotRead: ex && state == Unknown, Unit: c.Measure.Unit(), Max: c.Points, Points: points, Lost: lost, Evidence: ev, Reading: rd, Digest: digest}
			if rd.Known {
				v := rd.Value
				cr.Measure = &v
			}
			s.Criteria = append(s.Criteria, cr)
			cs.Points = round(cs.Points + points)
			catKnown += c.Points * ev / 100
			if state != NotApplicable {
				catApp += c.Points
			}
			if state != NotApplicable && state != Unknown {
				catRead += c.Points
				catEarned += earned
			}
			counts := state != NotApplicable && !(ex && state == Unknown)
			if counts && lost > worstLost {
				worst, worstLost = c.ID, lost
			}
		}
		cs.Worst = worst
		cs.Earned, cs.Read, cs.Applicable = round(catEarned), round(catRead), round(catApp)
		if ex {
			cs.Evidence = share100(catRead, catApp)
		} else {
			cs.Evidence = round(catKnown * 100 / cat.Weight)
		}
		cs.Flagged = catApp > 0 && cs.Evidence < s.FlagBelow
		known += catKnown
		earnedAll += catEarned
		readAll += catRead
		applicable += catApp
		s.Total = round(s.Total + cs.Points)
		s.Categories = append(s.Categories, cs)
	}
	s.Earned, s.Read, s.Applicable = round(earnedAll), round(readAll), round(applicable)
	if ex {
		s.Total = over(r.Better, earnedAll, readAll, r.Max)
		s.Evidence = share100(readAll, applicable)
	} else {
		s.Evidence = round(known * 100 / r.Max)
	}
	s.Weakest = weakest(s.Categories, r.Better, ex)
	return s
}

// excludedDigest is a criterion's fingerprint in a rubric that excludes
// what is unread, so a version that switches the way is the rubric's move.
func excludedDigest(digest string) string {
	sum := sha256.Sum256([]byte(digest + "@excluded"))
	return hex.EncodeToString(sum[:8])
}

func header(r *Rubric, at time.Time) Score {
	s := Score{Rubric: r.ID, Title: r.Title, Version: r.Version, Hash: r.Hash, Better: r.Better, Max: r.Max, Subject: r.Subject, At: at.UTC(), Day: at.UTC().Format(time.DateOnly), FlagBelow: r.flagBelow(), Categories: []CategoryScore{}, Criteria: []CriterionScore{}}
	if r.excludes() {
		s.Unread = Excluded
	}
	return s
}

// weakest is the category with the least of its weight earned: the lowest
// share of points, or, when lower is better, the highest. With unread
// excluded it is the least earned of what was read, among categories read.
func weakest(cats []CategoryScore, b Better, ex bool) string {
	out, worstShare := "", math.Inf(1)
	for _, c := range cats {
		earned := c.Points / c.Max
		if b == Lower {
			earned = 1 - earned
		}
		if ex {
			if c.Read <= 0 {
				continue
			}
			earned = c.Earned / c.Read
		}
		if earned < worstShare {
			out, worstShare = c.ID, earned
		}
	}
	return out
}

// Scored scores a rubric over one pass.
func Scored(r *Rubric, in Input) Score {
	idx := newIndex(in)
	s := Settle(r, readAll(r, idx), in.At)
	Mark(r, &s, idx.when)
	return s
}

// Mark sets whether the score, and each part of an aggregate, is
// provisional, by the rubric's provisional rule: while its evidence is
// under evidence_below, or while its when counts any subject. count reads
// a rubric's when, nil for a rubric with none; a when that cannot be read
// holds, since it cannot say the score is settled.
func Mark(r *Rubric, s *Score, count func(*Rubric) *Reading) {
	s.Provisional, s.ProvisionalWhy = provisional(r, s.Evidence, count(r))
	for i := range s.Categories {
		c := &s.Categories[i]
		if c.Part == nil {
			continue
		}
		for _, p := range r.Parts {
			if p.Rubric == c.ID && p.of != nil && p.Scored() {
				c.Part.Provisional, _ = provisional(p.of, c.Evidence, count(p.of))
			}
		}
	}
}

func provisional(r *Rubric, evidence float64, when *Reading) (bool, []string) {
	rule := r.Provisional
	if rule == nil {
		return false, nil
	}
	var why []string
	if b := rule.EvidenceBelow; b != nil && evidence < *b {
		why = append(why, fmt.Sprintf("its evidence, %s%%, is under %s%%", num(evidence), num(*b)))
	}
	if rule.When != nil {
		switch {
		case when == nil || !when.Known:
			reason := "nothing read it"
			if when != nil && when.Reason != "" {
				reason = when.Reason
			}
			why = append(why, "its condition could not be read: "+reason)
		case when.Value > 0:
			why = append(why, fmt.Sprintf("its condition counts %s", num(when.Value)))
		}
	}
	return len(why) > 0, why
}

// gain is how far a what-if moves the total the better way.
func gain(b Better, from, to float64) float64 {
	if b == Lower {
		return round(from - to)
	}
	return round(to - from)
}

// Kind is what an action does: fix makes failing subjects pass, and
// measure starts reading a criterion nothing reads.
type ActionKind string

const (
	FixAction     ActionKind = "fix"
	MeasureAction ActionKind = "measure"
)

// Actions are what to do next, in two lists ranked apart: every criterion
// read and not met, the largest gain first, and every criterion not read,
// the most evidence first; each with the score it would bring.
type Actions struct {
	Rubric  string  `json:"rubric"`
	Version int     `json:"version"`
	Total   float64 `json:"total"`
	// Actions are the fix actions.
	Actions []Action `json:"actions"`
	// Measure are the measure actions.
	Measure []Action `json:"measure"`
	// Top is the score if the first five fix actions were done.
	Top *TopActions `json:"top,omitempty"`
}

// Action is one criterion not met and the one sentence that meets it.
type Action struct {
	Criterion string `json:"criterion"`
	Category  string `json:"category"`
	// Part is the part rubric an aggregate's action comes from.
	Part  string     `json:"part,omitempty"`
	Kind  ActionKind `json:"kind"`
	Title string     `json:"title"`
	State State      `json:"state"`
	// NotRead is set when the criterion is out of the score, as its
	// score's NotRead is.
	NotRead  bool     `json:"not_read,omitempty"`
	Action   string   `json:"action"`
	Effort   Effort   `json:"effort"`
	Refs     []string `json:"refs,omitempty"`
	Rules    []string `json:"rules,omitempty"`
	Findings int      `json:"findings"`
	// Gain is the points it wins back; WhatIf is the total scored again
	// with it met.
	Gain   float64 `json:"gain"`
	WhatIf float64 `json:"what_if"`
	// EvidenceGain is how far a measure action raises the evidence, read
	// and met.
	EvidenceGain float64 `json:"evidence_gain,omitempty"`
}

// TopActions is the score scored again with the first actions met.
type TopActions struct {
	Criteria []string `json:"criteria"`
	Gain     float64  `json:"gain"`
	WhatIf   float64  `json:"what_if"`
}

// TopCount is how many of the ranked actions the top what-if meets.
const TopCount = 5

// Rank orders every criterion not met into its list: one read and not met
// is a fix, ranked by the points it would win back, then by effort,
// smallest first, then by id; one not read is a measure, ranked by the
// evidence it would bring, then by effort, then by id. Each what-if is the
// rubric scored again from the same readings with that criterion met. A
// criterion that does not apply is in neither.
func Rank(r *Rubric, readings []Reading, s Score) Actions {
	out := Actions{Rubric: r.ID, Version: r.Version, Total: s.Total, Actions: []Action{}, Measure: []Action{}}
	for i, c := range r.Criteria() {
		st := s.Criteria[i].State
		if st == Met || st == NotApplicable {
			continue
		}
		what := Settle(r, readings, s.At, c.ID)
		rd := readings[i]
		a := Action{Criterion: c.ID, Category: c.Category, Part: s.Criteria[i].Part, Kind: FixAction, Title: c.Title, State: st, NotRead: s.Criteria[i].NotRead, Action: c.Action, Effort: c.Effort, Refs: c.Refs, Rules: rd.Rules, Findings: rd.Findings, Gain: gain(r.Better, s.Total, what.Total), WhatIf: what.Total}
		if st == Unknown {
			a.Kind, a.EvidenceGain = MeasureAction, round(what.Evidence-s.Evidence)
			out.Measure = append(out.Measure, a)
			continue
		}
		out.Actions = append(out.Actions, a)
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
	sort.SliceStable(out.Measure, func(i, j int) bool {
		a, b := out.Measure[i], out.Measure[j]
		if a.EvidenceGain != b.EvidenceGain {
			return a.EvidenceGain > b.EvidenceGain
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
	idx := newIndex(in)
	readings := readAll(r, idx)
	s := Settle(r, readings, in.At)
	Mark(r, &s, idx.when)
	return Day{Score: s, Diff: Compare(prev, s), Actions: Rank(r, readings, s)}
}
