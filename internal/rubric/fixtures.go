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
type Fixtures struct {
	Source   string                       `yaml:"-"`
	Rubric   string                       `yaml:"rubric"`
	Criteria map[string]map[string]Sample `yaml:"criteria"`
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
	if f == nil {
		return []string{fmt.Sprintf("rubric %s has no fixtures: a testdata/%s.yaml beside it with a failing, a passing, and a no-data case for every criterion", r.ID, r.ID)}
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
