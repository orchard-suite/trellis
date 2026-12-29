package rubric

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Cause is why a criterion moved.
type Cause string

const (
	// ByEstate: what the measure covers changed, such as a subject that
	// now fails or a line a rule now checks.
	ByEstate Cause = "estate"
	// ByEvidence: what could be read changed: a source went unknown, or
	// came back.
	ByEvidence Cause = "evidence"
	// ByRubric: the rubric's new version measures it another way, adds
	// it, or drops it.
	ByRubric Cause = "rubric"
	// ByRecord: only the weights of its subjects moved: a field a share
	// weighs by, such as a subject's tier, was recorded or changed.
	ByRecord Cause = "record"
)

// Diff is what moved between the score kept before and this one.
type Diff struct {
	Rubric string `json:"rubric"`
	// From is the day of the score compared with, "" when there is none.
	From        string  `json:"from"`
	To          string  `json:"to"`
	FromVersion int     `json:"from_version,omitempty"`
	ToVersion   int     `json:"to_version"`
	FromTotal   float64 `json:"from_total"`
	ToTotal     float64 `json:"to_total"`
	// Change is the total's move the better way: above 0 is better.
	Change float64 `json:"change"`
	Moves  []Move  `json:"moves"`
}

// Move is one criterion that moved, and why.
type Move struct {
	Criterion string `json:"criterion"`
	Category  string `json:"category"`
	// Part is the part rubric an aggregate's move comes from, as the
	// score kept today names it.
	Part  string `json:"part,omitempty"`
	Title string `json:"title"`
	Cause Cause  `json:"cause"`
	// From and To are where it stood; nil when the version added or
	// dropped it.
	From *Side `json:"from"`
	To   *Side `json:"to"`
	// Change is its points' move the better way.
	Change float64 `json:"change"`
	// Better now pass, Worse now fail, Unread could not be judged now,
	// and Read could be judged again.
	Better []Thing `json:"better,omitempty"`
	Worse  []Thing `json:"worse,omitempty"`
	Unread []Thing `json:"unread,omitempty"`
	Read   []Thing `json:"read,omitempty"`
	// Reweighed are subjects whose weight moved: the field the share
	// weighs by was recorded or changed.
	Reweighed []Thing `json:"reweighed,omitempty"`
	Why       string  `json:"why"`
}

// Side is where a criterion stood on one day.
type Side struct {
	State   State    `json:"state"`
	Measure *float64 `json:"measure"`
	Points  float64  `json:"points"`
}

func sideOf(c CriterionScore) *Side {
	return &Side{State: c.State, Measure: c.Measure, Points: c.Points}
}

// Compare says what moved from prev to cur, criterion by criterion, by id
// across versions. A criterion the new version added, dropped, or measures
// another way moved because of the rubric; otherwise it moved because of
// the estate, or, when what moved is only what could be read, the
// evidence. Each move names the subjects behind it.
//
// An aggregate's criteria are its parts', so its moves are theirs, by the
// same causes, with their points scaled into it; a new version of a part,
// or a new weight of the aggregate, measures or weighs them another way,
// and so moves them because of the rubric.
func Compare(prev *Score, cur Score) Diff {
	d := Diff{Rubric: cur.Rubric, To: cur.Day, ToVersion: cur.Version, ToTotal: cur.Total, Moves: []Move{}}
	if prev == nil {
		return d
	}
	d.From, d.FromVersion, d.FromTotal = prev.Day, prev.Version, prev.Total
	d.Change = gain(cur.Better, prev.Total, cur.Total)
	versioned := prev.Version != cur.Version || prev.Hash != cur.Hash
	before := map[string]CriterionScore{}
	for _, c := range prev.Criteria {
		before[c.ID] = c
	}
	parts := func(s *Score) map[string]bool {
		out := map[string]bool{}
		for _, c := range s.Categories {
			if c.Part != nil {
				out[c.ID] = true
			}
		}
		return out
	}
	hadPart, hasPart := parts(prev), parts(&cur)
	// by says which version adds or drops a criterion: the part's, when
	// the aggregate held the part on both days, else the rubric's own.
	by := func(c CriterionScore, held bool) string {
		if c.Part != "" && held {
			return c.Part
		}
		return fmt.Sprintf("v%d", cur.Version)
	}
	seen := map[string]bool{}
	for _, c := range cur.Criteria {
		seen[c.ID] = true
		was, ok := before[c.ID]
		if !ok {
			d.Moves = append(d.Moves, Move{Criterion: c.ID, Category: c.Category, Part: c.Part, Title: c.Title, Cause: ByRubric, To: sideOf(c), Change: gain(cur.Better, 0, c.Points), Why: by(c, hadPart[c.Category]) + " adds it"})
			continue
		}
		if m, moved := move(was, c, cur.Better, versioned || was.Part != c.Part, cur.Version); moved {
			d.Moves = append(d.Moves, m)
		}
	}
	for _, c := range prev.Criteria {
		if !seen[c.ID] {
			d.Moves = append(d.Moves, Move{Criterion: c.ID, Category: c.Category, Part: c.Part, Title: c.Title, Cause: ByRubric, From: sideOf(c), Change: gain(cur.Better, c.Points, 0), Why: by(c, hasPart[c.Category]) + " drops it"})
		}
	}
	return d
}

func move(was, now CriterionScore, b Better, versioned bool, version int) (Move, bool) {
	m := Move{Criterion: now.ID, Category: now.Category, Part: now.Part, Title: now.Title, From: sideOf(was), To: sideOf(now), Change: gain(b, was.Points, now.Points)}
	failed, unread := set(was.Reading.Failing), set(was.Reading.Unread)
	fails, unreads := set(now.Reading.Failing), set(now.Reading.Unread)
	for _, t := range now.Reading.Failing {
		if !failed[t] && !unread[t] {
			m.Worse = append(m.Worse, t)
		}
	}
	for _, t := range was.Reading.Failing {
		if !fails[t] && !unreads[t] {
			m.Better = append(m.Better, t)
		}
	}
	for _, t := range now.Reading.Unread {
		if !unread[t] {
			m.Unread = append(m.Unread, t)
		}
	}
	for _, t := range was.Reading.Unread {
		if !unreads[t] {
			m.Read = append(m.Read, t)
		}
	}
	m.Reweighed = reweighed(was.Reading.Weighed, now.Reading.Weighed)
	measured := !sameMeasure(was.Measure, now.Measure)
	moved := was.State != now.State || was.Points != now.Points || measured || was.Digest != now.Digest ||
		len(m.Worse)+len(m.Better)+len(m.Unread)+len(m.Read)+len(m.Reweighed) > 0
	if !moved {
		return m, false
	}
	switch {
	case versioned && was.Digest != now.Digest:
		m.Cause, m.Why = ByRubric, fmt.Sprintf("v%d measures it another way", version)
		switch {
		case now.Part != "" && was.Part != now.Part:
			m.Why = now.Part + " measures or weighs it another way"
		case now.Part != "":
			m.Why = fmt.Sprintf("v%d weighs it another way", version)
		}
	case was.State == Unknown && now.State != Unknown && now.State != NotApplicable:
		m.Cause, m.Why = ByEvidence, "its measure was read, where it was not the day before"
	case now.State == Unknown:
		m.Cause, m.Why = ByEvidence, "its measure could not be read: "+now.Reading.Reason
	case was.State == NotApplicable:
		m.Cause, m.Why = ByEstate, "subjects came into its scope"
	case now.State == NotApplicable:
		m.Cause, m.Why = ByEstate, "no subject is in its scope now"
	case len(m.Worse)+len(m.Better) > 0:
		m.Cause, m.Why = ByEstate, said(counted(len(m.Worse), "now fail"), counted(len(m.Better), "no longer fail"))
		// Counts that point against the change, such as more subjects
		// failing beside a gain, are explained by the share that passes.
		if (m.Change > 0 && len(m.Better) == 0) || (m.Change < 0 && len(m.Worse) == 0) {
			if w := movedWords(was, now); w != "" {
				m.Why += "; " + w
			}
		}
		if len(m.Reweighed) > 0 {
			m.Why += fmt.Sprintf("; %d were weighed anew", len(m.Reweighed))
		}
	case len(m.Reweighed) > 0:
		m.Cause, m.Why = ByRecord, fmt.Sprintf("%d were weighed anew: the field the share weighs by was recorded or changed", len(m.Reweighed))
	case len(m.Unread)+len(m.Read) > 0:
		m.Cause, m.Why = ByEvidence, said(counted(len(m.Unread), "could not be judged"), counted(len(m.Read), "could be judged again"))
	default:
		m.Cause, m.Why = ByEstate, "what it measures changed"
		if w := movedWords(was, now); w != "" {
			m.Why = w
		}
	}
	return m, true
}

// counted says how many did what, and nothing for none.
func counted(n int, did string) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("%d %s", n, did)
}

// said joins what was said, leaving out what was not.
func said(parts ...string) string {
	kept := parts[:0:0]
	for _, p := range parts {
		if p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, " and ")
}

// movedWords say how the measure moved, from and to: the share that
// passes for a share, the measure for a number, and nothing when it did
// not move or either side is unknown.
func movedWords(was, now CriterionScore) string {
	if was.Measure == nil || now.Measure == nil || sameMeasure(was.Measure, now.Measure) {
		return ""
	}
	if now.Unit == "%" {
		return fmt.Sprintf("the share that passes went from %s%% to %s%%", figure(*was.Measure), figure(*now.Measure))
	}
	return fmt.Sprintf("its measure went from %s to %s%s", figure(*was.Measure), figure(*now.Measure), now.Unit)
}

// figure says a number to two places at most: 80, 82.5.
func figure(v float64) string { return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64) }

// reweighed are the subjects weighed on both days whose weight moved.
func reweighed(was, now []Weighed) []Thing {
	if len(was) == 0 || len(now) == 0 {
		return nil
	}
	before := make(map[Thing]float64, len(was))
	for _, w := range was {
		before[Thing{w.Kind, w.Key}] = w.Weight
	}
	var out []Thing
	for _, w := range now {
		t := Thing{w.Kind, w.Key}
		if old, ok := before[t]; ok && old != w.Weight {
			out = append(out, t)
		}
	}
	return out
}

func sameMeasure(a, b *float64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func set(ts []Thing) map[Thing]bool {
	out := make(map[Thing]bool, len(ts))
	for _, t := range ts {
		out[t] = true
	}
	return out
}
