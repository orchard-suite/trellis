package rubric

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/orchard-suite/trellis/internal/estate"
	"github.com/orchard-suite/trellis/internal/judge"
	"github.com/orchard-suite/trellis/internal/pack"
)

// Input is what a pass hands a rubric: the estate it read, the verdicts
// the judge gave with the exceptions it applied, and the packs it judged
// with. A score reads nothing else.
type Input struct {
	At         time.Time
	Estate     *estate.Estate
	Evaluation *judge.Evaluation
	Set        *pack.Set
}

// Thing is one subject or line behind a measure.
type Thing struct {
	Kind string `json:"kind"`
	Key  string `json:"key"`
}

func (t Thing) String() string { return t.Kind + " " + t.Key }

// Reading is one criterion's measure, before the bands: the counts behind
// a share, or the number a query gave, and what holds it back.
type Reading struct {
	// Known is false when no source could read the measure.
	Known bool `json:"known"`
	// Value is the measure: a share in percent, or a query's number.
	Value float64 `json:"value"`
	// Pass, Fail, and Unknown count the subjects or lines behind a share.
	Pass    int `json:"pass"`
	Fail    int `json:"fail"`
	Unknown int `json:"unknown"`
	// Failing and Unread are what fail, and what could not be judged.
	Failing []Thing `json:"failing,omitempty"`
	Unread  []Thing `json:"unread,omitempty"`
	// Reason says why the measure is unknown.
	Reason string `json:"reason,omitempty"`
	// Rules are the rules the measure reads, and Findings their open
	// findings this pass. A subjects measure reads every rule of its kind,
	// so it names only those that hold a subject it covers back, and
	// counts only the open findings on the subjects it covers.
	Rules    []string `json:"rules,omitempty"`
	Findings int      `json:"findings"`
	// Unheld counts the lines a coverage measure names that the set does
	// not hold: each fails, as a line no rule checks.
	Unheld int `json:"unheld,omitempty"`
}

// Evidence is the share of what the measure covers that was judged, in
// percent: 0 when it is unknown, 100 for a number that was read.
func (r Reading) Evidence() float64 {
	if !r.Known {
		return 0
	}
	all := r.Pass + r.Fail + r.Unknown
	if all == 0 {
		return 100
	}
	return round(float64(r.Pass+r.Fail) * 100 / float64(all))
}

// Read measures every criterion of the rubric over one pass, in order.
// An aggregate reads its parts' measures, each as its part reads it.
func Read(r *Rubric, in Input) []Reading {
	return readAll(r, newIndex(in))
}

func readAll(r *Rubric, idx *index) []Reading {
	if r.Aggregate() {
		return readParts(r, idx)
	}
	out := make([]Reading, 0, len(r.Criteria()))
	for _, c := range r.Criteria() {
		out = append(out, idx.read(c.Measure))
	}
	return out
}

// index is the pass, looked up by what a measure asks.
type index struct {
	in       Input
	open     map[string]int
	subjects []judge.SubjectVerdict
}

func newIndex(in Input) *index {
	idx := &index{in: in, open: map[string]int{}}
	if in.Evaluation != nil {
		idx.subjects = in.Evaluation.Subjects
		for _, f := range in.Evaluation.Open() {
			idx.open[f.Rule]++
		}
	}
	return idx
}

func unknown(why string, a ...any) Reading {
	return Reading{Reason: fmt.Sprintf(why, a...)}
}

func (idx *index) read(m Measure) Reading {
	switch {
	case m.Rules != nil:
		return idx.rules(m.Rules)
	case m.Tier != nil:
		return idx.tier(m.Tier)
	case m.Coverage != nil:
		return idx.coverage(m.Coverage)
	case m.Query != nil:
		return idx.query(m.Query)
	case m.Subjects != nil:
		return idx.kind(m.Subjects)
	}
	return unknown("the measure names nothing to read")
}

// share settles a reading's counts into its value: what passes over all it
// covers, unknown ones included, since no data is never a pass. It is
// unknown when nothing it covers could be judged.
func share(r Reading, nothing string) Reading {
	sort.Slice(r.Failing, func(i, j int) bool { return less(r.Failing[i], r.Failing[j]) })
	return settle(r, nothing)
}

// settle is share for a reading whose failing things keep the order its
// measure named them in.
func settle(r Reading, nothing string) Reading {
	sort.Slice(r.Unread, func(i, j int) bool { return less(r.Unread[i], r.Unread[j]) })
	all := r.Pass + r.Fail + r.Unknown
	switch {
	case all == 0:
		r.Reason = nothing
	case r.Pass+r.Fail == 0:
		r.Reason = fmt.Sprintf("no source could judge any of the %d it covers", all)
	default:
		r.Known = true
		r.Value = round(float64(r.Pass) * 100 / float64(all))
	}
	return r
}

func less(a, b Thing) bool {
	if a.Kind != b.Kind {
		return a.Kind < b.Kind
	}
	return a.Key < b.Key
}

func (idx *index) rules(m *RulesMeasure) Reading {
	set := idx.in.Set
	if set == nil {
		return unknown("the pass judged with no packs")
	}
	p, ok := set.Pack(m.Pack)
	if !ok {
		return unknown("the board does not judge with the %s pack", m.Pack)
	}
	kinds := map[string]bool{}
	for _, id := range m.Rules {
		r, ok := set.Rule(id)
		if !ok || r.Pack != m.Pack {
			return unknown("the %s pack the board judges with has no rule %s", m.Pack, id)
		}
		if r.PhaseAt(idx.in.At) != pack.Counted || !r.RunsIn(pack.Board) {
			return unknown("rule %s does not count on the board yet", id)
		}
		kinds[r.Kind] = true
	}
	if m.Scope != "" && !p.HasScope(m.Scope) {
		return unknown("the %s pack has no scope %s", m.Pack, m.Scope)
	}
	out := Reading{Rules: append([]string{}, m.Rules...)}
	for _, id := range m.Rules {
		out.Findings += idx.open[id]
	}
	var inScope func(kind, key string) (bool, error)
	if m.Scope != "" {
		inScope = idx.scope(p, m.Scope)
	}
	for _, sv := range idx.subjects {
		if !kinds[sv.Kind] || sv.Answers == nil {
			continue
		}
		applied, failed, unread := false, false, false
		for _, id := range m.Rules {
			st, ok := sv.Answers[id]
			if !ok {
				continue
			}
			applied = true
			switch st {
			case judge.CheckFail:
				failed = true
			case judge.CheckUnknown:
				unread = true
			}
		}
		if !applied {
			continue
		}
		thing := Thing{Kind: sv.Kind, Key: sv.Key}
		if inScope != nil {
			in, err := inScope(sv.Kind, sv.Key)
			if err != nil {
				out.Unknown++
				out.Unread = append(out.Unread, thing)
				continue
			}
			if !in {
				continue
			}
		}
		switch {
		case failed:
			out.Fail++
			out.Failing = append(out.Failing, thing)
		case unread:
			out.Unknown++
			out.Unread = append(out.Unread, thing)
		default:
			out.Pass++
		}
	}
	return share(out, fmt.Sprintf("none of the %s pack's subjects is one %s applies to", m.Pack, strings.Join(m.Rules, ", ")))
}

// kind reads every subject of one kind, inside the named pack scope when
// there is one, against every counted rule of the pass's set that judges
// the kind: a subject passes only when each rule that applies to it
// passes, a waived failure counting as a pass, as the judge counts it. A
// subject no counted rule applies to is in no count, as the judge's.
func (idx *index) kind(m *SubjectsMeasure) Reading {
	set := idx.in.Set
	if set == nil {
		return unknown("the pass judged with no packs")
	}
	counted := map[string]bool{}
	for _, r := range set.Rules() {
		if r.Kind == m.Kind && r.RunsIn(pack.Board) && r.PhaseAt(idx.in.At) == pack.Counted {
			counted[r.ID] = true
		}
	}
	if len(counted) == 0 {
		return unknown("no counted rule of any pack the board judges with judges %s subjects", m.Kind)
	}
	var inScope func(kind, key string) (bool, error)
	where := ""
	if m.In != nil {
		p, ok := set.Pack(m.In.Pack)
		if !ok {
			return unknown("the board does not judge with the %s pack", m.In.Pack)
		}
		if !p.HasScope(m.In.Scope) {
			return unknown("the %s pack has no scope %s", m.In.Pack, m.In.Scope)
		}
		inScope = idx.scope(p, m.In.Scope)
		where = fmt.Sprintf(" in the %s pack's %s scope", m.In.Pack, m.In.Scope)
	}
	out := Reading{}
	holding := map[string]bool{}
	for _, sv := range idx.subjects {
		if sv.Kind != m.Kind {
			continue
		}
		applied := false
		var failing, unread []string
		for id, st := range sv.Answers {
			if !counted[id] {
				continue
			}
			applied = true
			switch st {
			case judge.CheckFail:
				failing = append(failing, id)
			case judge.CheckUnknown:
				unread = append(unread, id)
			}
		}
		if !applied {
			continue
		}
		thing := Thing{Kind: sv.Kind, Key: sv.Key}
		if inScope != nil {
			in, err := inScope(sv.Kind, sv.Key)
			if err != nil {
				out.Unknown++
				out.Unread = append(out.Unread, thing)
				continue
			}
			if !in {
				continue
			}
		}
		for _, f := range sv.Findings {
			if f.State == judge.Open && counted[f.Rule] {
				out.Findings++
			}
		}
		switch {
		case len(failing) > 0:
			out.Fail++
			out.Failing = append(out.Failing, thing)
		case len(unread) > 0:
			out.Unknown++
			out.Unread = append(out.Unread, thing)
		default:
			out.Pass++
		}
		for _, id := range append(failing, unread...) {
			holding[id] = true
		}
	}
	for id := range holding {
		out.Rules = append(out.Rules, id)
	}
	sort.Strings(out.Rules)
	return share(out, fmt.Sprintf("no %s subject%s is one a counted rule applies to", m.Kind, where))
}

// scope answers whether a subject of the estate is inside a pack scope,
// with the pack's parameters as the pass judged with them.
func (idx *index) scope(p *pack.Pack, name string) func(kind, key string) (bool, error) {
	e := idx.in.Estate
	if e == nil {
		return func(string, string) (bool, error) { return false, fmt.Errorf("the pass kept no estate") }
	}
	back := e.Backlinks()
	params := judge.Merge(idx.in.Set)[p.ID]
	return func(kind, key string) (bool, error) {
		s, ok := e.Find(kind, key)
		if !ok {
			return false, fmt.Errorf("no subject %s %s", kind, key)
		}
		return p.InScope(name, pack.Prepare(s, idx.in.At, e.Linked(s, back)), params)
	}
}

func (idx *index) tier(m *TierMeasure) Reading {
	set := idx.in.Set
	if set == nil {
		return unknown("the pass judged with no packs")
	}
	p, ok := set.Pack(m.Pack)
	if !ok {
		return unknown("the board does not judge with the %s pack", m.Pack)
	}
	want := -1
	for i, t := range p.Tiers {
		if t == m.AtLeast {
			want = i
		}
	}
	if want < 0 {
		return unknown("the %s pack has no tier %s", m.Pack, m.AtLeast)
	}
	rank := map[string]int{}
	for i, t := range p.Tiers {
		rank[t] = i
	}
	out := Reading{}
	for _, r := range p.Rules {
		if r.Tier != "" && rank[r.Tier] <= want && r.RunsIn(pack.Board) && r.PhaseAt(idx.in.At) == pack.Counted {
			out.Rules = append(out.Rules, r.ID)
			out.Findings += idx.open[r.ID]
		}
	}
	for _, sv := range idx.subjects {
		reached, ok := sv.Tiers[m.Pack]
		if !ok {
			continue
		}
		thing := Thing{Kind: sv.Kind, Key: sv.Key}
		if reached != "" && rank[reached] >= want {
			out.Pass++
			continue
		}
		// Below the tier: a failing rule at or under it is a fail; only
		// rules without data is unknown.
		failed := false
		for id, st := range sv.Checks[m.Pack] {
			r, ok := set.Rule(id)
			if ok && rank[r.Tier] <= want && st == judge.CheckFail {
				failed = true
			}
		}
		if failed {
			out.Fail++
			out.Failing = append(out.Failing, thing)
		} else {
			out.Unknown++
			out.Unread = append(out.Unread, thing)
		}
	}
	return share(out, fmt.Sprintf("the %s pack judged no subject", m.Pack))
}

func (idx *index) coverage(m *CoverageMeasure) Reading {
	set := idx.in.Set
	if set == nil {
		return unknown("the pass judged with no packs")
	}
	lines, ok := set.Standard[m.Lines]
	if !ok {
		if m.Lines == pack.Edition {
			return unknown("the board reads no edition of a standard")
		}
		return unknown("there is no built-in set %s", m.Lines)
	}
	covered := func(l pack.StandardLine) bool {
		for _, entry := range l.CheckedBy {
			ids, err := set.Checked(entry)
			if err != nil {
				continue
			}
			for _, id := range ids {
				r, ok := set.Rule(id)
				if ok && r.RunsIn(pack.Board) && r.PhaseAt(idx.in.At) == pack.Counted {
					return true
				}
			}
		}
		return false
	}
	out := Reading{}
	count := func(ref string, ok bool) {
		if ok {
			out.Pass++
			return
		}
		out.Fail++
		out.Failing = append(out.Failing, Thing{Kind: "line", Key: ref})
	}
	if len(m.Refs) > 0 {
		held := make(map[string]pack.StandardLine, len(lines))
		for _, l := range lines {
			held[l.Ref] = l
		}
		for _, ref := range m.Refs {
			l, ok := held[ref]
			if !ok {
				out.Unheld++
			}
			count(ref, ok && covered(l))
		}
		return settle(out, "")
	}
	for _, l := range lines {
		if m.Area != "" && !strings.EqualFold(l.Area, m.Area) {
			continue
		}
		count(l.Ref, covered(l))
	}
	what := "the " + m.Lines + " lines"
	if m.Area != "" {
		what += " in " + m.Area
	}
	return share(out, what+" are none")
}

func (idx *index) query(m *QueryMeasure) Reading {
	e := idx.in.Estate
	if e == nil {
		return unknown("the pass kept no estate")
	}
	s, ok := e.Find(QueryKind, m.ID)
	if !ok {
		return unknown("no source reads the catalog's saved query %s", m.ID)
	}
	if miss, ok := s.Missed[QueryFact]; ok {
		return unknown("saved query %s was not read: %s", m.ID, miss.Reason)
	}
	f, ok := s.Facts[QueryFact]
	if !ok {
		return unknown("saved query %s was not read", m.ID)
	}
	ans, _ := f.Value.(map[string]any)
	var v any
	if m.Value == Count {
		v = ans["count"]
	} else if first, ok := ans["first"].(map[string]any); ok {
		v = first[m.Value]
	}
	n, ok := number(v)
	if !ok {
		return unknown("saved query %s gave no number for %s", m.ID, m.Value)
	}
	return Reading{Known: true, Value: round(n)}
}

func number(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	}
	return 0, false
}
