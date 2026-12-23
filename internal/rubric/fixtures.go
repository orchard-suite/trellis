package rubric

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Fixtures are one rubric's cases, as packs have theirs: for every
// criterion a failing, a passing, and a no-data reading. A reading is the
// counts a share measures (pass, fail, unknown) or the number a query
// gives (value); an empty one is a measure no source could read.
//
// An aggregate's cases are its parts' totals instead, each with the total
// and evidence the aggregate must give from them.
type Fixtures struct {
	Source   string                       `yaml:"-"`
	Rubric   string                       `yaml:"rubric"`
	Criteria map[string]map[string]Sample `yaml:"criteria"`
	Cases    []Case                       `yaml:"cases"`
}

// Case is one case of an aggregate: each part's total, in the part's own
// points and way, and what the aggregate must give. A part the case leaves
// out is not scored.
type Case struct {
	Name     string             `yaml:"name"`
	Parts    map[string]float64 `yaml:"parts"`
	Total    float64            `yaml:"total"`
	Evidence *float64           `yaml:"evidence"`
}

// Sample is one case's reading.
type Sample struct {
	Pass    int      `yaml:"pass"`
	Fail    int      `yaml:"fail"`
	Unknown int      `yaml:"unknown"`
	Value   *float64 `yaml:"value"`
}

// The three cases a criterion answers, and what each must give: missing
// or partial, met, and unknown.
var cases = []string{"fail", "pass", "nodata"}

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

func (s Sample) reading() Reading {
	if s.Value != nil {
		return Reading{Known: true, Value: round(*s.Value)}
	}
	r := Reading{Pass: s.Pass, Fail: s.Fail, Unknown: s.Unknown}
	return share(r, "the case covers nothing")
}

// Check holds a rubric to its fixtures: every criterion has its three
// cases, the failing one is missing or partial, the passing one met, and
// the no-data one unknown, through the same bands a score uses. It names
// every problem; none means the rubric may be installed.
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
	for _, c := range r.Criteria() {
		got := f.Criteria[c.ID]
		for _, name := range cases {
			s, ok := got[name]
			if !ok {
				problems = append(problems, fmt.Sprintf("%s: criterion %s has no %s case", r.ID, c.ID, name))
				continue
			}
			state, _ := earns(c, s.reading())
			ok = false
			switch name {
			case "fail":
				ok = state == Missing || state == Partial
			case "pass":
				ok = state == Met
			case "nodata":
				ok = state == Unknown
			}
			if !ok {
				problems = append(problems, fmt.Sprintf("%s: criterion %s's %s case is %s", r.ID, c.ID, name, state))
			}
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
	if len(f.Criteria) > 0 {
		problems = append(problems, fmt.Sprintf("%s: the fixtures name criteria, and an aggregate's cases are its parts' totals", r.ID))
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
		if !ok {
			continue
		}
		total, evidence := Weigh(r, c.Parts)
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
