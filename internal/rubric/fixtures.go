package rubric

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Fixtures are one rubric's cases, as packs have theirs: for every
// criterion a failing, a passing, and a no-data reading, and, in a rubric
// that excludes what is unread, a not-applicable and a not-read one. A
// reading is the counts a share measures (pass, fail, unknown), each
// subject with its weight or its value (subjects), or the number a query
// gives (value); an empty one covers nothing. Scores are cases of the
// whole rubric: which case each criterion reads, and the total, evidence,
// provisional flag, and actions it must give.
//
// An aggregate's cases are its parts' totals instead, each with the total
// and evidence the aggregate must give from them.
type Fixtures struct {
	Source   string                       `yaml:"-"`
	Rubric   string                       `yaml:"rubric"`
	Criteria map[string]map[string]Sample `yaml:"criteria"`
	Scores   []ScoreCase                  `yaml:"scores"`
	Cases    []Case                       `yaml:"cases"`
}

// Case is one case of an aggregate: each part's total, in the part's own
// points and way, and what the aggregate must give. A part the case leaves
// out is not scored. Read gives a part's evidence, in percent, all of it
// when left out.
type Case struct {
	Name        string             `yaml:"name"`
	Parts       map[string]float64 `yaml:"parts"`
	Read        map[string]float64 `yaml:"read"`
	When        float64            `yaml:"when"`
	Total       float64            `yaml:"total"`
	Evidence    *float64           `yaml:"evidence"`
	Provisional *bool              `yaml:"provisional"`
}

// ScoreCase is one case of a whole rubric: the case each criterion reads,
// by name, its pass case when left out; what its provisional condition
// counts, When; and what the score must give. Fix and Measure, when
// given, are the action lists in rank order.
type ScoreCase struct {
	Name        string            `yaml:"name"`
	Criteria    map[string]string `yaml:"criteria"`
	When        float64           `yaml:"when"`
	Total       float64           `yaml:"total"`
	Evidence    *float64          `yaml:"evidence"`
	Provisional *bool             `yaml:"provisional"`
	Fix         *[]string         `yaml:"fix"`
	Measure     *[]string         `yaml:"measure"`
}

// Sample is one case's reading.
type Sample struct {
	Pass    int      `yaml:"pass"`
	Fail    int      `yaml:"fail"`
	Unknown int      `yaml:"unknown"`
	Value   *float64 `yaml:"value"`
	// Subjects are subjects one by one, for a weighted share or a value
	// measure.
	Subjects []SampleSubject `yaml:"subjects"`
}

// SampleSubject is one subject of a case: its state in a share (pass,
// fail, or unknown), or its number in a value measure, none for no data;
// and its weight, given as a number, or as the value of the weight's field
// ("" for none), or, with neither, as a subject of a kind without the
// field.
type SampleSubject struct {
	State  string   `yaml:"state"`
	Value  *float64 `yaml:"value"`
	Weight *float64 `yaml:"weight"`
	Field  *string  `yaml:"field"`
}

// The cases a criterion answers, and what each must give: missing or
// partial, met, unknown, not applicable (unknown in a rubric that counts
// what is unread), and unknown.
const (
	caseFail   = "fail"
	casePass   = "pass"
	caseNoData = "nodata"
	caseNA     = "na"
	caseUnread = "unread"
)

var cases = []string{caseFail, casePass, caseNoData, caseNA, caseUnread}

// required are the cases a criterion of the rubric must have: fail, pass,
// and nodata; and, in a rubric that excludes what is unread, unread, and
// na for a measure whose set can be empty.
func required(r *Rubric, c *Criterion) []string {
	out := []string{caseFail, casePass, caseNoData}
	if r.excludes() {
		if c.canBeEmpty() {
			out = append(out, caseNA)
		}
		out = append(out, caseUnread)
	}
	return out
}

// canBeEmpty says whether the measure can cover nothing: a query, and a
// coverage of named lines, always cover something.
func (c *Criterion) canBeEmpty() bool {
	m := c.Measure
	return m.Query == nil && (m.Coverage == nil || len(m.Coverage.Refs) == 0)
}

// ParseFixtures reads one fixtures file.
func ParseFixtures(data []byte, source string) (*Fixtures, error) {
	var f Fixtures
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("%s: %w", source, err)
	}
	f.Source = source
	if f.Rubric == "" {
		f.Rubric = strings.TrimSuffix(path.Base(source), path.Ext(source))
	}
	return &f, nil
}

// ReadFixtures reads every .yaml file in dir of fsys, by rubric.
func ReadFixtures(fsys fs.FS, dir string) (map[string]*Fixtures, error) {
	out := map[string]*Fixtures{}
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return out, nil
		}
		return nil, err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") {
			continue
		}
		name := path.Join(dir, e.Name())
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, err
		}
		f, err := ParseFixtures(data, name)
		if err != nil {
			return nil, err
		}
		out[f.Rubric] = f
	}
	return out, nil
}

// reading is the sample as the criterion's measure reads it, through the
// same settling a pass uses; the unread case is a measure nothing reads.
func (s Sample) reading(c *Criterion, name string) (Reading, error) {
	if name == caseUnread {
		return unknown(NeedsSource, "the case reads nothing"), nil
	}
	if s.Value != nil && len(s.Subjects) == 0 {
		return Reading{Known: true, Value: round(*s.Value)}, nil
	}
	m := c.Measure
	var w *Weight
	switch {
	case m.Rules != nil:
		w = m.Rules.Weight
	case m.Subjects != nil:
		w = m.Subjects.Weight
	case m.Value != nil:
		w = m.Value.Weight
	}
	weighted := w != nil || m.Value != nil
	r := Reading{Pass: s.Pass, Fail: s.Fail, Unknown: s.Unknown}
	if weighted {
		r.Weights = &Weights{Pass: float64(s.Pass), Fail: float64(s.Fail), Unknown: float64(s.Unknown)}
	}
	for i, sub := range s.Subjects {
		weight := 1.0
		switch {
		case sub.Weight != nil:
			weight = *sub.Weight
		case sub.Field != nil && w != nil:
			weight = w.Of(*sub.Field, *sub.Field != "")
		}
		if (sub.Weight != nil || sub.Field != nil) && !weighted {
			return Reading{}, fmt.Errorf("subject %d gives a weight, and the measure weighs nothing", i+1)
		}
		thing := Thing{Kind: "case", Key: fmt.Sprintf("subject-%d", i+1)}
		if m.Value != nil {
			if sub.State != "" {
				return Reading{}, fmt.Errorf("subject %d gives a state, and a value measure grades its value", i+1)
			}
			if sub.Value == nil {
				r.Unknown++
				r.Unread = append(r.Unread, thing)
				r.Weights.Unknown += weight
				continue
			}
			grade := m.Value.Credit.Share(*sub.Value)
			r.Weights.Pass += weight * grade
			r.Weights.Fail += weight * (1 - grade)
			if grade >= 1 {
				r.Pass++
			} else {
				r.Fail++
				r.Failing = append(r.Failing, thing)
			}
			continue
		}
		if sub.Value != nil {
			return Reading{}, fmt.Errorf("subject %d gives a value, and only a value measure grades one", i+1)
		}
		var add *float64
		switch sub.State {
		case "pass":
			r.Pass++
			if weighted {
				add = &r.Weights.Pass
			}
		case "fail":
			r.Fail++
			r.Failing = append(r.Failing, thing)
			if weighted {
				add = &r.Weights.Fail
			}
		case "unknown":
			r.Unknown++
			r.Unread = append(r.Unread, thing)
			if weighted {
				add = &r.Weights.Unknown
			}
		default:
			return Reading{}, fmt.Errorf("subject %d's state is pass, fail, or unknown, not %q", i+1, sub.State)
		}
		if add != nil {
			*add += weight
		}
	}
	out := share(r, "the case covers nothing")
	if out.Empty && !c.canBeEmpty() {
		// A query, or a coverage of named lines, never covers nothing:
		// an empty case is one nothing gave a number for.
		return unknown(NeedsSource, "the case gives no number"), nil
	}
	return out, nil
}

// expect is the state a case must give a criterion of the rubric, and
// whether the state holds.
func expect(r *Rubric, name string, st State) bool {
	switch name {
	case caseFail:
		return st == Missing || st == Partial
	case casePass:
		return st == Met
	case caseNA:
		if r.excludes() {
			return st == NotApplicable
		}
		return st == Unknown
	}
	return st == Unknown
}

// Check holds a rubric to its fixtures: every criterion has its cases,
// the failing one is missing or partial, the passing one met, the no-data
// and not-read ones unknown, and the not-applicable one not applicable,
// through the same bands, credit, and weights a score uses; and every
// score case gives the total, evidence, provisional flag, and actions it
// says. It names every problem; none means the rubric may be installed.
func Check(r *Rubric, f *Fixtures) []string {
	var problems []string
	if r.Aggregate() {
		return checkCases(r, f)
	}
	if f == nil {
		return []string{fmt.Sprintf("rubric %s has no fixtures: a testdata/%s.yaml beside it with a failing, a passing, and a no-data case for every criterion", r.ID, r.ID)}
	}
	if len(f.Cases) > 0 {
		problems = append(problems, fmt.Sprintf("%s: the fixtures have cases, which only an aggregate has; a rubric of categories has criteria", r.ID))
	}
	ex := r.excludes()
	for _, c := range r.Criteria() {
		got := f.Criteria[c.ID]
		for _, name := range required(r, c) {
			if _, ok := got[name]; !ok {
				problems = append(problems, fmt.Sprintf("%s: criterion %s has no %s case", r.ID, c.ID, name))
			}
		}
		for _, name := range cases {
			s, ok := got[name]
			if !ok {
				continue
			}
			if name == caseNA && !c.canBeEmpty() {
				problems = append(problems, fmt.Sprintf("%s: criterion %s has an na case, and its measure always covers something", r.ID, c.ID))
				continue
			}
			rd, err := s.reading(c, name)
			if err != nil {
				problems = append(problems, fmt.Sprintf("%s: criterion %s's %s case: %v", r.ID, c.ID, name, err))
				continue
			}
			state, _ := earns(c, rd, ex)
			if !expect(r, name, state) {
				hint := ""
				if name == caseNoData && state == NotApplicable {
					hint = ": a no-data case covers subjects no source judged, such as { unknown: 3 }; an empty one is na"
				}
				problems = append(problems, fmt.Sprintf("%s: criterion %s's %s case is %s%s", r.ID, c.ID, name, state, hint))
			}
		}
		var odd []string
		for name := range got {
			if !slices.Contains(cases, name) {
				odd = append(odd, name)
			}
		}
		sort.Strings(odd)
		for _, name := range odd {
			problems = append(problems, fmt.Sprintf("%s: criterion %s has a case %s; the cases are fail, pass, nodata, na, and unread", r.ID, c.ID, name))
		}
	}
	var extra []string
	for id := range f.Criteria {
		if _, ok := r.Criterion(id); !ok {
			extra = append(extra, id)
		}
	}
	sort.Strings(extra)
	for _, id := range extra {
		problems = append(problems, fmt.Sprintf("%s: the fixtures name criterion %s, which the rubric does not have", r.ID, id))
	}
	for i, sc := range f.Scores {
		problems = append(problems, checkScore(r, f, i, sc)...)
	}
	return problems
}

// checkScore holds a rubric to one of its score cases, scored and ranked
// by the code a pass uses.
func checkScore(r *Rubric, f *Fixtures, i int, sc ScoreCase) []string {
	name := sc.Name
	if name == "" {
		name = fmt.Sprintf("score case %d", i+1)
	}
	var problems []string
	bad := func(format string, a ...any) {
		problems = append(problems, fmt.Sprintf("%s: %s %s", r.ID, name, fmt.Sprintf(format, a...)))
	}
	for id := range sc.Criteria {
		if _, ok := r.Criterion(id); !ok {
			bad("names criterion %s, which the rubric does not have", id)
		}
	}
	if len(problems) > 0 {
		return problems
	}
	var readings []Reading
	for _, c := range r.Criteria() {
		caseName := casePass
		if n, ok := sc.Criteria[c.ID]; ok {
			caseName = n
		}
		s, ok := f.Criteria[c.ID][caseName]
		if !ok && caseName != caseUnread {
			bad("reads criterion %s's %s case, which it does not have", c.ID, caseName)
			return problems
		}
		rd, err := s.reading(c, caseName)
		if err != nil {
			bad("reads criterion %s's %s case: %v", c.ID, caseName, err)
			return problems
		}
		readings = append(readings, rd)
	}
	s := Settle(r, readings, time.Time{})
	when := &Reading{Known: true, Value: sc.When}
	Mark(r, &s, func(*Rubric) *Reading { return when })
	if !same(s.Total, sc.Total) {
		bad("gives a total of %g, and the rubric scores %g", sc.Total, s.Total)
	}
	if sc.Evidence != nil && !same(s.Evidence, *sc.Evidence) {
		bad("gives evidence of %g, and the rubric scores %g", *sc.Evidence, s.Evidence)
	}
	if sc.Provisional != nil && s.Provisional != *sc.Provisional {
		bad("says provisional is %t, and the rubric gives %t", *sc.Provisional, s.Provisional)
	}
	a := Rank(r, readings, s)
	ids := func(as []Action) []string {
		out := []string{}
		for _, x := range as {
			out = append(out, x.Criterion)
		}
		return out
	}
	if sc.Fix != nil && !slices.Equal(*sc.Fix, ids(a.Actions)) {
		bad("gives the fix actions %v, and the rubric ranks %v", *sc.Fix, ids(a.Actions))
	}
	if sc.Measure != nil && !slices.Equal(*sc.Measure, ids(a.Measure)) {
		bad("gives the measure actions %v, and the rubric ranks %v", *sc.Measure, ids(a.Measure))
	}
	return problems
}

// checkCases holds a bound aggregate to its cases: at least one, every
// part named by one, each total within its part's points, and the total
// and evidence each gives are the aggregate's, weighed as a score is.
func checkCases(r *Rubric, f *Fixtures) []string {
	if f == nil || len(f.Cases) == 0 {
		return []string{fmt.Sprintf("aggregate %s has no cases: a testdata/%s.yaml beside it with cases of its parts' totals and the total each gives", r.ID, r.ID)}
	}
	var problems []string
	if len(f.Criteria) > 0 || len(f.Scores) > 0 {
		problems = append(problems, fmt.Sprintf("%s: the fixtures name criteria or scores, and an aggregate's cases are its parts' totals", r.ID))
	}
	parts := map[string]*Part{}
	for _, p := range r.Parts {
		parts[p.Rubric] = p
	}
	named := map[string]bool{}
	for i, c := range f.Cases {
		name := c.Name
		if name == "" {
			name = fmt.Sprintf("case %d", i+1)
		}
		ok := true
		ids := make([]string, 0, len(c.Parts))
		for id := range c.Parts {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			p, has := parts[id]
			switch {
			case !has:
				problems = append(problems, fmt.Sprintf("%s: %s names part %s, which the aggregate does not have", r.ID, name, id))
				ok = false
			case p.of == nil:
				ok = false
			case c.Parts[id] < 0 || c.Parts[id] > p.of.Max:
				problems = append(problems, fmt.Sprintf("%s: %s gives part %s a total of %g, outside 0 to its max, %g", r.ID, name, id, c.Parts[id], p.of.Max))
				ok = false
			}
			named[id] = true
		}
		for id, v := range c.Read {
			if _, has := c.Parts[id]; !has {
				problems = append(problems, fmt.Sprintf("%s: %s gives part %s a read share, and no total", r.ID, name, id))
				ok = false
			}
			if v < 0 || v > 100 {
				problems = append(problems, fmt.Sprintf("%s: %s gives part %s a read share of %g, outside 0 to 100", r.ID, name, id, v))
				ok = false
			}
		}
		if !ok {
			continue
		}
		total, evidence := Weigh(r, c.Parts, c.Read)
		if c.Provisional != nil {
			when := &Reading{Known: true, Value: c.When}
			got, _ := provisional(r, evidence, when)
			if got != *c.Provisional {
				problems = append(problems, fmt.Sprintf("%s: %s says provisional is %t, and the aggregate gives %t", r.ID, name, *c.Provisional, got))
			}
		}
		if !same(total, c.Total) {
			problems = append(problems, fmt.Sprintf("%s: %s gives a total of %g, and the aggregate weighs it %g", r.ID, name, c.Total, total))
		}
		if c.Evidence != nil && !same(evidence, *c.Evidence) {
			problems = append(problems, fmt.Sprintf("%s: %s gives evidence of %g, and the aggregate weighs it %g", r.ID, name, *c.Evidence, evidence))
		}
	}
	for _, p := range r.Parts {
		if !named[p.Rubric] {
			problems = append(problems, fmt.Sprintf("%s: no case names part %s", r.ID, p.Rubric))
		}
	}
	return problems
}
