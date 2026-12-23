package rubric

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
)

// Dir is the folder of an estate's packs folder that holds its rubrics,
// with their fixtures in Dir/testdata.
const Dir = "rubrics"

// Load reads every rubric in dir of fsys and the fixtures beside them, in
// dir/testdata; a folder that is not there holds none. Two files of one
// rubric are refused. under names the files, such as the packs folder's
// path.
func Load(fsys fs.FS, dir, under string) ([]*Rubric, map[string]*Fixtures, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, map[string]*Fixtures{}, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var out []*Rubric
	seen := map[string]string{}
	for _, e := range entries {
		if e.IsDir() || !(strings.HasSuffix(e.Name(), ".yaml") || strings.HasSuffix(e.Name(), ".yml")) {
			continue
		}
		name := path.Join(dir, e.Name())
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, nil, err
		}
		r, err := Parse(data, path.Join(under, name))
		if err != nil {
			return nil, nil, err
		}
		if other, dup := seen[r.ID]; dup {
			return nil, nil, fmt.Errorf("rubric %s is in both %s and %s", r.ID, other, r.Source)
		}
		seen[r.ID] = r.Source
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	fx, err := ReadFixtures(fsys, path.Join(dir, "testdata"))
	if err != nil {
		return nil, nil, err
	}
	return out, fx, nil
}

// Test holds every rubric to its fixtures, and names every problem. The
// rubrics are a folder's: each aggregate is bound to its parts among them,
// all scored, so a part the folder lacks, or parts that come back, are
// problems too.
func Test(rubrics []*Rubric, fx map[string]*Fixtures) []string {
	bound, err := Bind(rubrics, rubrics)
	if err != nil {
		return strings.Split(err.Error(), "\n")
	}
	var problems []string
	for _, r := range bound {
		problems = append(problems, Check(r, fx[r.ID])...)
	}
	return problems
}
