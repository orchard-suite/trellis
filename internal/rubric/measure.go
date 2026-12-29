package rubric

import (
	"fmt"
	"sort"
	"strconv"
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

// Needs is what an unknown measure waits for, so a reader says it
// without parsing the reason.
type Needs string

const (
	// NeedsCheck: no rule, pack, scope, tier, or set the board judges
	// with reads it; a check must be written or turned on.
	NeedsCheck Needs = "check"
	// NeedsSource: what it reads was not read; a source must read it.
	NeedsSource Needs = "source"
	// NeedsPart: an aggregate's part that the rubrics in force do not
	// score.
	NeedsPart Needs = "part"
)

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
	// Reason says why the measure is unknown, and Needs what would read
	// it.
	Reason string `json:"reason,omitempty"`
	Needs  Needs  `json:"needs,omitempty"`
	// Rules are the rules the measure reads, and Findings their open
	// findings this pass. A subjects measure reads every rule of its kind,
	// so it names only those that hold a subject it covers back, and
	// counts only the open findings on the subjects it covers.
	Rules    []string `json:"rules,omitempty"`
	Findings int      `json:"findings"`
	// Unheld counts the lines a coverage measure names that the set does
	// not hold: each fails, as a line no rule checks.
	Unheld int `json:"unheld,omitempty"`
	// Empty says the measure covers nothing: no subject or line is in it.
	// A rubric that excludes what is unread reads it as not applicable.
	Empty bool `json:"empty,omitempty"`
	// Weights are the weights behind a weighted share, or a value
	// measure's grades: what passed, what did not, and what had no data.
	Weights *Weights `json:"weights,omitempty"`
	// Weighed is each subject's weight in a weighted share, so a weight
	// that moved is told from the estate.
	Weighed []Weighed `json:"weighed,omitempty"`
}

// Weights are a share's weights. In a value measure, Pass is the weight
// of the grades earned and Fail of the grades not earned.
type Weights struct {
	Pass    float64 `json:"pass"`
	Fail    float64 `json:"fail"`
	Unknown float64 `json:"unknown"`
}

// Weighed is one subject's weight in a weighted share.
type Weighed struct {
	Kind   string  `json:"kind"`
	Key    string  `json:"key"`
	Weight float64 `json:"weight"`
}

// Evidence is the share of what the measure covers that was judged, in
// percent: 0 when it is unknown, 100 for a number that was read.
func (r Reading) Evidence() float64 {
	if !r.Known {
		return 0
	}
	if w := r.Weights; w != nil && w.Pass+w.Fail+w.Unknown > 0 {
		return round((w.Pass + w.Fail) * 100 / (w.Pass + w.Fail + w.Unknown))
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

func unknown(needs Needs, why string, a ...any) Reading {
	return Reading{Reason: fmt.Sprintf(why, a...), Needs: needs}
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
	case m.Value != nil:
		return idx.value(m.Value)
	}
	return unknown(NeedsCheck, "the measure names nothing to read")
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
	sort.Slice(r.Weighed, func(i, j int) bool {
		return less(Thing{r.Weighed[i].Kind, r.Weighed[i].Key}, Thing{r.Weighed[j].Kind, r.Weighed[j].Key})
	})
	all := r.Pass + r.Fail + r.Unknown
	switch {
	case all == 0:
		r.Reason = nothing
		r.Empty = true
		r.Weights, r.Weighed = nil, nil
	case r.Pass+r.Fail == 0:
		r.Reason, r.Needs = fmt.Sprintf("no source could judge any of the %d it covers", all), NeedsSource
	case r.Weights != nil:
		r.Known = true
		w := r.Weights
		w.Pass, w.Fail, w.Unknown = round(w.Pass), round(w.Fail), round(w.Unknown)
		r.Value = round(w.Pass * 100 / (w.Pass + w.Fail + w.Unknown))
	default:
		r.Known = true
		r.Value = round(float64(r.Pass) * 100 / float64(all))
	}
	return r
}

// weigher weighs subjects by a weight's field, or every subject 1 when
// there is no weight. A kind none of whose subjects carries the field, or
// missed it, weighs 1.
type weigher struct {
	w     *Weight
	e     *estate.Estate
	kinds map[string]bool
}

func (idx *index) weigher(w *Weight) *weigher {
	return &weigher{w: w, e: idx.in.Estate, kinds: map[string]bool{}}
}

// of is the subject's weight, and whether the share is weighted at all.
func (g *weigher) of(kind, key string) (float64, bool) {
	if g.w == nil {
		return 1, false
	}
	if g.e == nil {
		return 1, true
	}
	has, seen := g.kinds[kind]
	if !seen {
		for _, s := range g.e.Of(kind) {
			if _, ok := field(s, g.w.Field); ok || missed(s, g.w.Field) {
				has = true
				break
			}
		}
		g.kinds[kind] = has
	}
	if !has {
		return 1, true
	}
	s, ok := g.e.Find(kind, key)
	if !ok {
		return g.w.Of("", false), true
	}
	v, ok := field(s, g.w.Field)
	if !ok {
		return g.w.Of("", false), true
	}
	return g.w.Of(text(v), true), true
}

// count adds one subject to a reading, as pass, fail, or unread, with its
// weight when the share is weighted.
func (g *weigher) count(out *Reading, t Thing, st judge.CheckState) {
	w, weighted := g.of(t.Kind, t.Key)
	if weighted {
		if out.Weights == nil {
			out.Weights = &Weights{}
		}
		out.Weighed = append(out.Weighed, Weighed{Kind: t.Kind, Key: t.Key, Weight: w})
	}
	switch st {
	case judge.CheckFail:
		out.Fail++
		out.Failing = append(out.Failing, t)
		if weighted {
			out.Weights.Fail += w
		}
	case judge.CheckUnknown:
		out.Unknown++
		out.Unread = append(out.Unread, t)
		if weighted {
			out.Weights.Unknown += w
		}
	default:
		out.Pass++
		if weighted {
			out.Weights.Pass += w
		}
	}
}

// field is the value at a dotted path into a subject's facts: the fact,
// then the keys inside it.
func field(s *estate.Subject, path string) (any, bool) {
	parts := strings.Split(path, ".")
	v, ok := s.Value(parts[0])
	if !ok {
		return nil, false
	}
	for _, p := range parts[1:] {
		m, isMap := v.(map[string]any)
		if !isMap {
			return nil, false
		}
		if v, ok = m[p]; !ok {
			return nil, false
		}
	}
	return v, v != nil
}

// missed says whether a source failed to read the path, or the fact it
// sits in, this pass.
func missed(s *estate.Subject, path string) bool {
	if _, ok := s.Missed[path]; ok {
		return true
	}
	fact, _, _ := strings.Cut(path, ".")
	_, ok := s.Missed[fact]
	return ok
}

// text is a field's value as the weight's values name it.
func text(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case bool:
		if t {
			return "true"
		}
		return "false"
	}
	if n, ok := number(v); ok {
		return strconv.FormatFloat(n, 'f', -1, 64)
	}
	return fmt.Sprint(v)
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
		return unknown(NeedsCheck, "the pass judged with no packs")
	}
	var p *pack.Pack
	if m.Pack != "" {
		var ok bool
		if p, ok = set.Pack(m.Pack); !ok {
			return unknown(NeedsCheck, "the board does not judge with the %s pack", m.Pack)
		}
	}
	kinds := map[string]bool{}
	for _, id := range m.Rules {
		r, ok := set.Rule(id)
		switch {
		case p != nil && (!ok || r.Pack != m.Pack):
			return unknown(NeedsCheck, "the %s pack the board judges with has no rule %s", m.Pack, id)
		case !ok:
			return unknown(NeedsCheck, "no pack the board judges with has rule %s", id)
		}
		if r.PhaseAt(idx.in.At) != pack.Counted || !r.RunsIn(pack.Board) {
			return unknown(NeedsCheck, "rule %s does not count on the board yet", id)
		}
		kinds[r.Kind] = true
	}
	var inScope func(kind, key string) (bool, error)
	switch {
	case m.Scope != "":
		if !p.HasScope(m.Scope) {
			return unknown(NeedsCheck, "the %s pack has no scope %s", m.Pack, m.Scope)
		}
		inScope = idx.scope(p, m.Scope)
	case m.In != nil:
		sp, ok := set.Pack(m.In.Pack)
		if !ok {
			return unknown(NeedsCheck, "the board does not judge with the %s pack", m.In.Pack)
		}
		if !sp.HasScope(m.In.Scope) {
			return unknown(NeedsCheck, "the %s pack has no scope %s", m.In.Pack, m.In.Scope)
		}
		inScope = idx.scope(sp, m.In.Scope)
	}
	out := Reading{Rules: append([]string{}, m.Rules...)}
	for _, id := range m.Rules {
		out.Findings += idx.open[id]
	}
	g := idx.weigher(m.Weight)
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
				g.count(&out, thing, judge.CheckUnknown)
				continue
			}
			if !in {
				continue
			}
		}
		switch {
		case failed:
			g.count(&out, thing, judge.CheckFail)
		case unread:
			g.count(&out, thing, judge.CheckUnknown)
		default:
			g.count(&out, thing, judge.CheckPass)
		}
	}
	whose := "the subjects"
	if m.Pack != "" {
		whose = "the " + m.Pack + " pack's subjects"
	}
	return share(out, fmt.Sprintf("none of %s is one %s applies to", whose, strings.Join(m.Rules, ", ")))
}

// kind reads every subject of one kind, inside the named pack scope when
// there is one, against every counted rule of the pass's set that judges
// the kind: a subject passes only when each rule that applies to it
// passes, a waived failure counting as a pass, as the judge counts it. A
// subject no counted rule applies to is in no count, as the judge's.
func (idx *index) kind(m *SubjectsMeasure) Reading {
	set := idx.in.Set
	if set == nil {
		return unknown(NeedsCheck, "the pass judged with no packs")
	}
	counted := map[string]bool{}
	for _, r := range set.Rules() {
		if r.Kind == m.Kind && r.RunsIn(pack.Board) && r.PhaseAt(idx.in.At) == pack.Counted {
			counted[r.ID] = true
		}
	}
	if len(counted) == 0 {
		return unknown(NeedsCheck, "no counted rule of any pack the board judges with judges %s subjects", m.Kind)
	}
	var inScope func(kind, key string) (bool, error)
	where := ""
	if m.In != nil {
		p, ok := set.Pack(m.In.Pack)
		if !ok {
			return unknown(NeedsCheck, "the board does not judge with the %s pack", m.In.Pack)
		}
		if !p.HasScope(m.In.Scope) {
			return unknown(NeedsCheck, "the %s pack has no scope %s", m.In.Pack, m.In.Scope)
		}
		inScope = idx.scope(p, m.In.Scope)
		where = fmt.Sprintf(" in the %s pack's %s scope", m.In.Pack, m.In.Scope)
	}
	out := Reading{}
	g := idx.weigher(m.Weight)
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
				g.count(&out, thing, judge.CheckUnknown)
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
			g.count(&out, thing, judge.CheckFail)
		case len(unread) > 0:
			g.count(&out, thing, judge.CheckUnknown)
		default:
			g.count(&out, thing, judge.CheckPass)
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

// value grades every subject of one kind, inside the named pack scope
// when there is one, on the number its fact holds, between the credit's
// bounds, and averages the grades by weight. A subject with no number
// earns nothing and lowers the evidence; a subject whose grade is below
// full is failing.
func (idx *index) value(m *ValueMeasure) Reading {
	e := idx.in.Estate
	if e == nil {
		return unknown(NeedsSource, "the pass kept no estate")
	}
	subjects := e.Of(m.Kind)
	var inScope func(kind, key string) (bool, error)
	where := ""
	if m.In != nil {
		if idx.in.Set == nil {
			return unknown(NeedsCheck, "the pass judged with no packs")
		}
		p, ok := idx.in.Set.Pack(m.In.Pack)
		if !ok {
			return unknown(NeedsCheck, "the board does not judge with the %s pack", m.In.Pack)
		}
		if !p.HasScope(m.In.Scope) {
			return unknown(NeedsCheck, "the %s pack has no scope %s", m.In.Pack, m.In.Scope)
		}
		inScope = idx.scope(p, m.In.Scope)
		where = fmt.Sprintf(" in the %s pack's %s scope", m.In.Pack, m.In.Scope)
	}
	read := false
	for _, s := range subjects {
		if _, ok := field(s, m.Fact); ok || missed(s, m.Fact) {
			read = true
			break
		}
	}
	if len(subjects) > 0 && !read {
		return unknown(NeedsSource, "no source writes %s on %s subjects", m.Fact, m.Kind)
	}
	out := Reading{Weights: &Weights{}}
	g := idx.weigher(m.Weight)
	for _, s := range subjects {
		thing := Thing{Kind: s.Kind, Key: s.Key}
		w, weighted := g.of(s.Kind, s.Key)
		if weighted {
			out.Weighed = append(out.Weighed, Weighed{Kind: s.Kind, Key: s.Key, Weight: w})
		}
		if inScope != nil {
			in, err := inScope(s.Kind, s.Key)
			if err != nil {
				out.Unknown++
				out.Unread = append(out.Unread, thing)
				out.Weights.Unknown += w
				continue
			}
			if !in {
				if weighted {
					out.Weighed = out.Weighed[:len(out.Weighed)-1]
				}
				continue
			}
		}
		v, ok := field(s, m.Fact)
		n, isNum := number(v)
		if !ok || !isNum {
			out.Unknown++
			out.Unread = append(out.Unread, thing)
			out.Weights.Unknown += w
			continue
		}
		grade := m.Credit.Share(n)
		out.Weights.Pass += w * grade
		out.Weights.Fail += w * (1 - grade)
		if grade >= 1 {
			out.Pass++
		} else {
			out.Fail++
			out.Failing = append(out.Failing, thing)
		}
	}
	return share(out, fmt.Sprintf("no %s subject%s is there to grade", m.Kind, where))
}

// when reads a rubric's provisional condition: how many subjects it
// counts. It is nil for a rubric with none.
func (idx *index) when(r *Rubric) *Reading {
	if r.Provisional == nil || r.Provisional.When == nil {
		return nil
	}
	w := r.Provisional.When
	if w.Query != nil {
		rd := idx.query(w.Query)
		return &rd
	}
	m := w.Subjects
	var inScope func(kind, key string) (bool, error)
	if m.In != nil {
		if idx.in.Set == nil {
			rd := unknown(NeedsCheck, "the pass judged with no packs")
			return &rd
		}
		p, ok := idx.in.Set.Pack(m.In.Pack)
		if !ok {
			rd := unknown(NeedsCheck, "the board does not judge with the %s pack", m.In.Pack)
			return &rd
		}
		if !p.HasScope(m.In.Scope) {
			rd := unknown(NeedsCheck, "the %s pack has no scope %s", m.In.Pack, m.In.Scope)
			return &rd
		}
		inScope = idx.scope(p, m.In.Scope)
	}
	if idx.in.Estate == nil {
		rd := unknown(NeedsSource, "the pass kept no estate")
		return &rd
	}
	n := 0
	for _, s := range idx.in.Estate.Of(m.Kind) {
		if inScope != nil {
			in, err := inScope(s.Kind, s.Key)
			if err != nil {
				rd := unknown(NeedsCheck, "%s %s could not be held to the scope: %v", s.Kind, s.Key, err)
				return &rd
			}
			if !in {
				continue
			}
		}
		n++
	}
	return &Reading{Known: true, Value: float64(n)}
}

func (idx *index) tier(m *TierMeasure) Reading {
	set := idx.in.Set
	if set == nil {
		return unknown(NeedsCheck, "the pass judged with no packs")
	}
	p, ok := set.Pack(m.Pack)
	if !ok {
		return unknown(NeedsCheck, "the board does not judge with the %s pack", m.Pack)
	}
	want := -1
	for i, t := range p.Tiers {
		if t == m.AtLeast {
			want = i
		}
	}
	if want < 0 {
		return unknown(NeedsCheck, "the %s pack has no tier %s", m.Pack, m.AtLeast)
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
		return unknown(NeedsCheck, "the pass judged with no packs")
	}
	lines, ok := set.Standard[m.Lines]
	if !ok {
		if m.Lines == pack.Edition {
			return unknown(NeedsCheck, "the board reads no edition of a standard")
		}
		return unknown(NeedsCheck, "there is no built-in set %s", m.Lines)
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
		return unknown(NeedsSource, "the pass kept no estate")
	}
	s, ok := e.Find(QueryKind, m.ID)
	if !ok {
		return unknown(NeedsSource, "no source reads the catalog's saved query %s", m.ID)
	}
	if miss, ok := s.Missed[QueryFact]; ok {
		return unknown(NeedsSource, "saved query %s was not read: %s", m.ID, miss.Reason)
	}
	f, ok := s.Facts[QueryFact]
	if !ok {
		return unknown(NeedsSource, "saved query %s was not read", m.ID)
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
		return unknown(NeedsSource, "saved query %s gave no number for %s", m.ID, m.Value)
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
