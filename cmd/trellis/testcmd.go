package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/orchard-suite/trellis"

	"github.com/orchard-suite/trellis/internal/pack"
	"github.com/orchard-suite/trellis/internal/packtest"
	"github.com/orchard-suite/trellis/internal/rubric"
)

// runTest holds an estate's packs to their fixtures before they are
// switched on: every rule needs a failing, a passing, and a no-data case.
func runTest(args []string) error {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	dir := fs.String("packs-dir", ".", "the folder of packs to test")
	fixtures := fs.String("fixtures", "", "the folder of fixture files, one per pack; testdata in -packs-dir unless set")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *fixtures == "" {
		*fixtures = filepath.Join(*dir, "testdata")
	}
	// Every pack with the estate's tuning, as the board and the judge load
	// them; only the estate's own are held to its fixtures.
	board, err := pack.Load(trellis.Packs(), *dir, nil)
	if err != nil {
		return err
	}
	read, err := pack.ReadAll(trellis.Packs(), *dir)
	if err != nil {
		return err
	}
	var gates []string
	for id, p := range read {
		if p.Gate() && id != pack.BaseGate {
			gates = append(gates, id)
		}
	}
	sort.Strings(gates)
	gate, err := pack.LoadGate(trellis.Packs(), *dir, gates)
	if err != nil {
		return err
	}
	set := &pack.Set{Params: map[string]map[string]any{}}
	for _, side := range []*pack.Set{board, gate} {
		for id, v := range side.Params {
			set.Params[id] = v
		}
		for _, p := range side.Packs {
			if !strings.HasPrefix(p.Source, "built in:") {
				set.Packs = append(set.Packs, p)
			}
		}
	}
	fx, err := packtest.ReadDir(*fixtures)
	if err != nil {
		return err
	}
	problems := packtest.Run(set, fx)
	rubrics, cases, err := rubric.Load(os.DirFS(*dir), rubric.Dir, *dir)
	if err != nil {
		return err
	}
	problems = append(problems, rubric.Test(rubrics, cases)...)
	// A rubric's measures name packs, rules, scopes, tiers, and lines: held
	// to every pack the estate could switch on, and the built-in sets. What
	// only an install knows is left to it: the edition's lines, and the
	// packs sources bring.
	lib, err := library(*dir)
	if err != nil {
		return err
	}
	left := offline(board, lib.StandardLines(nil), rubrics)
	for _, r := range rubrics {
		bad, later := rubric.ReferOffline(r, board)
		problems = append(problems, bad...)
		left = append(left, later...)
	}
	for _, p := range problems {
		fmt.Println(p)
	}
	for _, l := range left {
		fmt.Println("left to install: " + l)
	}
	rules := len(set.Rules())
	criteria := 0
	for _, r := range rubrics {
		criteria += len(r.Criteria())
	}
	fmt.Printf("%d packs, %d rules, %d rubrics, %d criteria, %d problems\n", len(set.Packs), rules, len(rubrics), criteria, len(problems))
	if len(problems) > 0 {
		return &failure{n: len(problems), floor: "fixture"}
	}
	return nil
}

// offline readies the set an offline test holds rubrics to: the built-in
// sets' lines, the edition as a set whose lines an install reads, and each
// pack a rubric names that no pack file holds as one a source brings,
// which the install holds the measure to when it is brought. It says what
// it left to the install.
func offline(set *pack.Set, lines map[string][]pack.StandardLine, rubrics []*rubric.Rubric) []string {
	var left []string
	set.Standard = lines
	if _, ok := set.Standard[pack.Edition]; !ok {
		set.Standard[pack.Edition] = nil
		for _, r := range rubrics {
			for _, c := range r.Criteria() {
				if m := c.Measure.Coverage; m != nil && m.Lines == pack.Edition {
					left = append(left, fmt.Sprintf("%s: criterion %s reads the edition's lines", r.ID, c.ID))
				}
			}
		}
	}
	if set.Fed == nil {
		set.Fed = map[string]pack.Fed{}
	}
	bring := func(id, what string) {
		if id == "" {
			return
		}
		if _, ok := set.Pack(id); ok {
			return
		}
		if _, ok := set.Fed[id]; !ok {
			set.Fed[id] = pack.Fed{}
		}
		left = append(left, fmt.Sprintf("%s reads pack %s, which no pack file holds: a source must bring it", what, id))
	}
	for _, r := range rubrics {
		for _, c := range r.Criteria() {
			what := fmt.Sprintf("%s: criterion %s", r.ID, c.ID)
			bring(c.Measure.Pack(), what)
			if m := c.Measure.Rules; m != nil && m.In != nil {
				bring(m.In.Pack, what)
			}
		}
		if p := r.Provisional; p != nil && p.When != nil && p.When.Subjects != nil && p.When.Subjects.In != nil {
			bring(p.When.Subjects.In.Pack, r.ID+": provisional")
		}
	}
	return left
}
