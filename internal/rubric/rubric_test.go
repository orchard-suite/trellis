package rubric

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/orchard-suite/trellis/internal/estate"
	"github.com/orchard-suite/trellis/internal/judge"
	"github.com/orchard-suite/trellis/internal/pack"
)

var now = time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)

const buildPack = `
pack: build
title: Build
version: 1.0.0
family: platform
tiers: [conformant]
scopes:
  live: '!repo.archived'
rules:
  - id: build.agents-md
    title: No AGENTS.md
    aim: Has an AGENTS.md
    kind: repository
    severity: medium
    tier: conformant
    standard: s
    pillar: platform/agents
    scope: live
    needs: { forge.files: the tree was not read }
    check: '"AGENTS.md" in forge.files'
    detail: '"no AGENTS.md"'
    fix: Add one.
  - id: build.readme
    title: No README
    aim: Has a README
    kind: repository
    severity: low
    tier: conformant
    standard: s
    pillar: platform/agents
    scope: live
    needs: { forge.files: the tree was not read }
    check: '"README.md" in forge.files'
    detail: '"no README"'
    fix: Add one.
`

const platformRubric = `
rubric: platform
title: Platform build
version: 1
better: higher
max: 100
subject: { kind: organization, key: acme }
owner: { kind: team, key: platform }
document: acme/platform-rubric
categories:
  - id: delivery
    title: Delivery
    weight: 60
    criteria:
      - id: agents-md
        title: Repositories carry their instructions
        why: An agent reads it first.
        points: 30
        measure: { rules: { pack: build, rules: [build.agents-md], scope: live } }
        bands:
          met: { min: 95 }
          partial: { min: 50, earns: 0.5 }
        action: Add an AGENTS.md to each repository.
        effort: S
        refs: [baseline/build]
      - id: conformant
        title: Repositories are conformant
        why: Every rule of the pack passes.
        points: 30
        measure: { tier: { pack: build, at_least: conformant } }
        bands:
          met: { min: 90 }
        action: Fix every build finding.
        effort: M
  - id: catalog
    title: Catalog
    weight: 40
    criteria:
      - id: lines
        title: Lines are checked
        why: A line nobody checks is prose.
        points: 20
        measure: { coverage: { lines: baseline } }
        bands:
          met: { min: 100 }
          partial: { min: 50, earns: 0.25 }
        action: Turn on a pack for every line.
        effort: L
      - id: unseen
        title: No app goes unseen
        why: An unseen app is unwatched.
        points: 20
        measure: { query: { id: unseen-apps, value: count } }
        bands:
          met: { max: 0 }
        action: Retire or reconnect each unseen app.
        effort: S
changes:
  - { version: 1, date: 2026-11-01, what: The first version., record: PLAT-0001 }
`

func mustRubric(t *testing.T, doc string) *Rubric {
	t.Helper()
	r, err := Parse([]byte(doc), "rubrics/platform.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func buildSet(t *testing.T) *pack.Set {
	t.Helper()
	p, err := pack.Parse([]byte(buildPack), "test")
	if err != nil {
		t.Fatal(err)
	}
	return &pack.Set{Packs: []*pack.Pack{p}, Standard: map[string][]pack.StandardLine{
		"baseline": {{Ref: "baseline/build", Area: "Delivery", CheckedBy: []string{"build"}}, {Ref: "baseline/telemetry", Area: "Operations", CheckedBy: []string{"telemetry"}}},
	}}
}

// repo is one repository's tree: nil files is a tree not read.
type repo struct {
	key      string
	files    []string
	archived bool
}

// pass judges the repositories and the unseen-apps answer (nil: not
// read) with the build pack, as a board pass does.
func pass(t *testing.T, at time.Time, repos []repo, unseen *int) Input {
	t.Helper()
	e := estate.New(at)
	w := e.Writer("forge")
	for _, r := range repos {
		h := w.Subject("repository", r.key, r.key)
		_ = h.Set("repo", map[string]any{"archived": r.archived})
		if r.files != nil {
			_ = h.Set("forge", map[string]any{"files": r.files})
		} else {
			h.Miss("forge.files", "the forge did not answer")
		}
	}
	q := e.Writer("orrery").Subject(QueryKind, "unseen-apps", "unseen-apps")
	if unseen != nil {
		_ = q.Set(QueryFact, map[string]any{"count": *unseen, "first": map[string]any{}})
	} else {
		q.Miss(QueryFact, "the hub did not answer")
	}
	set := buildSet(t)
	ev := judge.Evaluate(e, set, judge.Options{Stage: pack.Board, Params: judge.Merge(set)})
	return Input{At: at, Estate: e, Evaluation: &ev, Set: set}
}

func n(v int) *int { return &v }

var healthy = []repo{
	{key: "acme/api", files: []string{"AGENTS.md", "README.md"}},
	{key: "acme/web", files: []string{"AGENTS.md", "README.md"}},
	{key: "acme/old", archived: true, files: []string{}},
}

func criterion(s Score, id string) CriterionScore {
	for _, c := range s.Criteria {
		if c.ID == id {
			return c
		}
	}
	return CriterionScore{}
}

func TestParseRefusesWhatDoesNotAddUp(t *testing.T) {
	cases := map[string]struct{ from, to, want string }{
		"weights":        {"weight: 60", "weight: 50", "the categories weigh 90 and max is 100"},
		"points":         {"points: 30\n        measure: { rules", "points: 25\n        measure: { rules", "criteria's points add up to 55"},
		"two measures":   {"measure: { tier: { pack: build, at_least: conformant } }", "measure: { tier: { pack: build, at_least: conformant }, coverage: { lines: baseline } }", "exactly one of rules, tier, coverage, query, subjects, or value"},
		"no measure":     {"measure: { tier: { pack: build, at_least: conformant } }", "measure: {}", "exactly one of rules, tier, coverage, query, subjects, or value"},
		"effort":         {"effort: M", "effort: XL", "effort"},
		"earns":          {"earns: 0.5", "earns: 1.5", "earns"},
		"met band":       {"met: { max: 0 }", "met: {}", "met band"},
		"change log":     {"changes:\n  - { version: 1", "changes:\n  - { version: 2", "change log"},
		"version":        {"version: 1\n", "version: 0\n", "version"},
		"unknown field":  {"better: higher", "better: higher\nscore: 5", "score"},
		"document":       {"document: acme/platform-rubric", "document: platform-rubric", "workspace/document"},
		"no action":      {"action: Fix every build finding.", "action: ''", "action"},
		"duplicate id":   {"id: unseen", "id: lines", "lines"},
		"better":         {"better: higher", "better: sideways", "better"},
		"subject":        {"subject: { kind: organization, key: acme }", "subject: { kind: organization }", "subject"},
		"partial at met": {"partial: { min: 50, earns: 0.5 }", "partial: { min: 50 }", "earns"},
		"refs and area":  {"lines: baseline }", "lines: baseline, area: Delivery, refs: [baseline/build] }", "refs or by area, not both"},
		"no refs":        {"lines: baseline }", "lines: baseline, refs: [] }", "at least one line"},
		"empty ref":      {"lines: baseline }", "lines: baseline, refs: [baseline/build, ''] }", "never empty"},
		"ref twice":      {"lines: baseline }", "lines: baseline, refs: [baseline/build, baseline/build] }", "baseline/build twice"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			doc := strings.Replace(platformRubric, c.from, c.to, 1)
			if doc == platformRubric {
				t.Fatalf("the case changes nothing: %q", c.from)
			}
			_, err := Parse([]byte(doc), "rubrics/platform.yaml")
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want an error naming %q", err, c.want)
			}
		})
	}
	r := mustRubric(t, platformRubric)
	if r.Hash != Hash([]byte(platformRubric)) || !strings.HasPrefix(r.Hash, "sha256:") {
		t.Fatalf("hash %s is not over the file's bytes", r.Hash)
	}
	if r.Ref() != "platform@v1" || len(r.Criteria()) != 4 {
		t.Fatalf("got %s with %d criteria", r.Ref(), len(r.Criteria()))
	}
}

func TestBandsEarnPoints(t *testing.T) {
	r := mustRubric(t, platformRubric)
	c, _ := r.Criterion("agents-md")
	for _, tc := range []struct {
		value float64
		state State
		share float64
	}{{100, Met, 1}, {95, Met, 1}, {94.99, Partial, 0.5}, {50, Partial, 0.5}, {49, Missing, 0}} {
		state, share := earns(c, Reading{Known: true, Value: tc.value}, false)
		if state != tc.state || share != tc.share {
			t.Errorf("%v%%: got %s earning %v, want %s earning %v", tc.value, state, share, tc.state, tc.share)
		}
	}
	if state, share := earns(c, Reading{}, false); state != Unknown || share != 0 {
		t.Errorf("an unread measure: got %s earning %v", state, share)
	}
}

func TestScoreReadsEachMeasure(t *testing.T) {
	r := mustRubric(t, platformRubric)
	repos := append([]repo{{key: "acme/docs", files: []string{"README.md"}}}, healthy...)
	s := Scored(r, pass(t, now, repos, n(0)))
	// agents-md: 2 of the 3 live repositories pass; the archived one is
	// outside the scope: 66.67%, partial, 15 points.
	a := criterion(s, "agents-md")
	if a.State != Partial || a.Points != 15 || *a.Measure != 66.67 || len(a.Reading.Failing) != 1 || a.Reading.Failing[0].Key != "acme/docs" {
		t.Fatalf("agents-md: %+v", a)
	}
	if a.Reading.Findings != 1 {
		t.Fatalf("agents-md reads %d open findings, want 1", a.Reading.Findings)
	}
	// conformant: 2 of 3 judged repositories reach the tier: missing.
	if c := criterion(s, "conformant"); c.State != Missing || c.Points != 0 {
		t.Fatalf("conformant: %+v", c)
	}
	// lines: 1 of 2 baseline lines is checked by a running rule: 50%, partial.
	if c := criterion(s, "lines"); c.State != Partial || c.Points != 5 || c.Reading.Failing[0].Key != "baseline/telemetry" {
		t.Fatalf("lines: %+v", c)
	}
	if c := criterion(s, "unseen"); c.State != Met || c.Points != 20 {
		t.Fatalf("unseen: %+v", c)
	}
	if s.Total != 40 || s.Evidence != 100 || s.Weakest != "delivery" {
		t.Fatalf("total %v evidence %v weakest %s", s.Total, s.Evidence, s.Weakest)
	}
	if s.Rubric != "platform" || s.Version != 1 || s.Hash != r.Hash || s.Day != "2026-12-02" {
		t.Fatalf("the score does not record its rubric: %+v", s)
	}
}

func TestUnknownIsNeverZero(t *testing.T) {
	r := mustRubric(t, platformRubric)
	unread := []repo{{key: "acme/api"}, {key: "acme/web"}}
	s := Scored(r, pass(t, now, unread, nil))
	for _, id := range []string{"agents-md", "conformant", "unseen"} {
		c := criterion(s, id)
		if c.State != Unknown || c.Measure != nil || c.Points != 0 || c.Evidence != 0 || c.Reading.Reason == "" {
			t.Fatalf("%s: %+v", id, c)
		}
	}
	// Only the lines (20 of 100 points) were read.
	if s.Evidence != 20 {
		t.Fatalf("evidence %v, want 20", s.Evidence)
	}
	j, _ := json.Marshal(criterion(s, "unseen"))
	if !strings.Contains(string(j), `"measure":null`) {
		t.Fatalf("an unknown measure must be null, never 0: %s", j)
	}
	// A half-read share: one repository read and passing, one not read.
	half := Scored(r, pass(t, now, []repo{{key: "acme/api", files: []string{"AGENTS.md"}}, {key: "acme/web"}}, n(0)))
	if c := criterion(half, "agents-md"); c.State != Partial || *c.Measure != 50 || c.Evidence != 50 || len(c.Reading.Unread) != 1 {
		t.Fatalf("half read: %+v", c)
	}
}

func TestReplayGivesTheSameBytes(t *testing.T) {
	r := mustRubric(t, platformRubric)
	repos := append([]repo{{key: "acme/docs", files: []string{"README.md"}}}, healthy...)
	prev := Scored(r, pass(t, now.AddDate(0, 0, -1), healthy, n(2)))
	first, err := json.Marshal(Today(r, pass(t, now, repos, n(0)), &prev))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		again, _ := json.Marshal(Today(mustRubric(t, platformRubric), pass(t, now, repos, n(0)), &prev))
		if !bytes.Equal(first, again) {
			t.Fatalf("pass %d gave other bytes:\n%s\n%s", i, first, again)
		}
	}
}

// TestWhyIsPlain holds each move's words to what moved: no count of none,
// and a gain beside more subjects failing said by the share that passes.
func TestWhyIsPlain(t *testing.T) {
	share := func(v float64, pass, fail int, failing ...string) CriterionScore {
		r := Reading{Known: true, Value: v, Pass: pass, Fail: fail}
		for _, k := range failing {
			r.Failing = append(r.Failing, Thing{Kind: "repository", Key: k})
		}
		return CriterionScore{ID: "c", State: Partial, Measure: &v, Unit: "%", Points: v / 10, Reading: r}
	}
	for _, tc := range []struct {
		name     string
		was, now CriterionScore
		want     string
	}{
		{"a gain beside more failing", share(50, 1, 1, "acme/a"), share(80, 8, 2, "acme/a", "acme/b"), "1 now fail; the share that passes went from 50% to 80%"},
		{"a loss beside fewer failing", share(80, 8, 2, "acme/a", "acme/b"), share(50, 1, 1, "acme/a"), "1 no longer fail; the share that passes went from 80% to 50%"},
		{"both ways", share(50, 1, 1, "acme/a"), share(50, 1, 1, "acme/b"), "1 now fail and 1 no longer fail"},
		{"only the measure", share(50, 5, 5), share(62.5, 5, 3), "the share that passes went from 50% to 62.5%"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, ok := move(tc.was, tc.now, Higher, false, 1)
			if !ok || m.Why != tc.want {
				t.Fatalf("why %q, want %q", m.Why, tc.want)
			}
		})
	}
	unread := func(keys ...string) CriterionScore {
		c := share(50, 1, 1)
		for _, k := range keys {
			c.Reading.Unread = append(c.Reading.Unread, Thing{Kind: "repository", Key: k})
		}
		return c
	}
	if m, _ := move(unread("acme/a", "acme/b"), unread(), Higher, false, 1); m.Why != "2 could be judged again" {
		t.Fatalf("why %q", m.Why)
	}
}

func TestDiffSaysWhy(t *testing.T) {
	r := mustRubric(t, platformRubric)
	yesterday := now.AddDate(0, 0, -1)
	prev := Scored(r, pass(t, yesterday, healthy, n(0)))

	t.Run("estate", func(t *testing.T) {
		repos := append([]repo{{key: "acme/docs", files: []string{"README.md"}}}, healthy...)
		d := Compare(&prev, Scored(r, pass(t, now, repos, n(0))))
		m := moved(t, d, "agents-md")
		if m.Cause != ByEstate || len(m.Worse) != 1 || m.Worse[0].Key != "acme/docs" || m.Change != -15 || m.Why != "1 now fail" {
			t.Fatalf("%+v", m)
		}
		if d.From != "2026-12-01" || d.To != "2026-12-02" || d.Change != -45 {
			t.Fatalf("%+v", d)
		}
	})
	t.Run("evidence", func(t *testing.T) {
		d := Compare(&prev, Scored(r, pass(t, now, healthy, nil)))
		m := moved(t, d, "unseen")
		if m.Cause != ByEvidence || m.To.State != Unknown || m.Change != -20 || !strings.Contains(m.Why, "could not be read") {
			t.Fatalf("%+v", m)
		}
		for _, c := range Scored(r, pass(t, now, healthy, nil)).Criteria {
			if c.State == Unknown && c.Reading.Needs == "" {
				t.Fatalf("%s is unknown and says nothing of what it needs: %q", c.ID, c.Reading.Reason)
			}
		}
		unread := []repo{{key: "acme/api", files: []string{"AGENTS.md", "README.md"}}, {key: "acme/web"}}
		d = Compare(&prev, Scored(r, pass(t, now, unread, n(0))))
		if m := moved(t, d, "agents-md"); m.Cause != ByEvidence || len(m.Unread) != 1 || m.Unread[0].Key != "acme/web" || m.Why != "1 could not be judged" {
			t.Fatalf("%+v", m)
		}
	})
	t.Run("rubric", func(t *testing.T) {
		v2doc := strings.NewReplacer(
			"version: 1\n", "version: 2\n",
			"met: { min: 95 }", "met: { min: 99 }",
			"changes:\n", "changes:\n  - { version: 2, date: 2026-12-02, what: AGENTS.md must be on 99% of repositories. }\n",
		).Replace(platformRubric)
		v2 := mustRubric(t, v2doc)
		d := Compare(&prev, Scored(v2, pass(t, now, healthy, n(0))))
		if len(d.Moves) != 1 {
			t.Fatalf("only the criterion measured another way moves: %+v", d.Moves)
		}
		if m := d.Moves[0]; m.Criterion != "agents-md" || m.Cause != ByRubric || d.FromVersion != 1 || d.ToVersion != 2 {
			t.Fatalf("%+v", d)
		}
		// A criterion the new version adds or drops is the rubric's too,
		// compared by id across versions.
		dropped := strings.Replace(strings.Replace(v2doc, "id: unseen", "id: unwatched", 1), "rubric: platform", "rubric: platform", 1)
		d = Compare(&prev, Scored(mustRubric(t, dropped), pass(t, now, healthy, n(0))))
		if m := moved(t, d, "unwatched"); m.Cause != ByRubric || m.From != nil {
			t.Fatalf("added: %+v", m)
		}
		if m := moved(t, d, "unseen"); m.Cause != ByRubric || m.To != nil {
			t.Fatalf("dropped: %+v", m)
		}
	})
	t.Run("nothing moved", func(t *testing.T) {
		if d := Compare(&prev, Scored(r, pass(t, now, healthy, n(0)))); len(d.Moves) != 0 || d.Change != 0 {
			t.Fatalf("%+v", d)
		}
		if d := Compare(nil, prev); d.From != "" || len(d.Moves) != 0 {
			t.Fatalf("a first day has nothing to compare: %+v", d)
		}
	})
}

func moved(t *testing.T, d Diff, id string) Move {
	t.Helper()
	for _, m := range d.Moves {
		if m.Criterion == id {
			return m
		}
	}
	t.Fatalf("criterion %s did not move: %+v", id, d.Moves)
	return Move{}
}

func TestActionsRankByGainThenEffort(t *testing.T) {
	r := mustRubric(t, platformRubric)
	repos := []repo{{key: "acme/api", files: []string{}}, {key: "acme/web", files: []string{}}}
	day := Today(r, pass(t, now, repos, n(4)), nil)
	a := day.Actions
	// Nothing is met but the half-checked lines (partial): agents-md 30 (S),
	// conformant 30 (M), unseen 20 (S), lines 15 to win back (L).
	var order []string
	for _, x := range a.Actions {
		order = append(order, x.Criterion)
	}
	if strings.Join(order, ",") != "agents-md,conformant,unseen,lines" {
		t.Fatalf("order %v", order)
	}
	if a.Total != 5 {
		t.Fatalf("total %v", a.Total)
	}
	for _, x := range a.Actions {
		what := Settle(r, Read(r, pass(t, now, repos, n(4))), now, x.Criterion)
		if x.WhatIf != what.Total || x.Gain != what.Total-a.Total {
			t.Fatalf("%s: what-if %v gain %v, scored again %v", x.Criterion, x.WhatIf, x.Gain, what.Total)
		}
	}
	if got := a.Actions[3]; got.Gain != 15 || got.WhatIf != 20 {
		t.Fatalf("lines: %+v", got)
	}
	if a.Top == nil || a.Top.WhatIf != 100 || a.Top.Gain != 95 || len(a.Top.Criteria) != 4 {
		t.Fatalf("top: %+v", a.Top)
	}
	// A met criterion is never an action.
	all := Today(r, pass(t, now, healthy, n(0)), nil)
	for _, x := range all.Actions.Actions {
		if x.Criterion == "agents-md" || x.Criterion == "unseen" {
			t.Fatalf("a met criterion is ranked: %+v", x)
		}
	}
}

func TestLowerIsBetter(t *testing.T) {
	doc := strings.Replace(platformRubric, "better: higher", "better: lower", 1)
	r := mustRubric(t, doc)
	repos := []repo{{key: "acme/api", files: []string{}}, {key: "acme/web", files: []string{}}}
	d := Today(r, pass(t, now, repos, n(4)), nil)
	// Points count what is lost: 30 + 30 + 20 + 15.
	if d.Score.Total != 95 {
		t.Fatalf("total %v", d.Score.Total)
	}
	if x := d.Actions.Actions[0]; x.Criterion != "agents-md" || x.Gain != 30 || x.WhatIf != 65 {
		t.Fatalf("%+v", x)
	}
}

func TestFixturesHoldEveryCriterion(t *testing.T) {
	r := mustRubric(t, platformRubric)
	good := `
criteria:
  agents-md: { fail: { pass: 1, fail: 9 }, pass: { pass: 10 }, nodata: {} }
  conformant: { fail: { pass: 1, fail: 1 }, pass: { pass: 10 }, nodata: { unknown: 3 } }
  lines: { fail: { fail: 1 }, pass: { pass: 2 }, nodata: {} }
  unseen: { fail: { value: 3 }, pass: { value: 0 }, nodata: {} }
`
	f, err := ParseFixtures([]byte(good), "rubrics/testdata/platform.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if f.Rubric != "platform" {
		t.Fatalf("rubric %q", f.Rubric)
	}
	if p := Check(r, f); len(p) != 0 {
		t.Fatalf("%v", p)
	}
	bad := strings.NewReplacer("pass: { pass: 10 }, nodata: {} }", "pass: { pass: 5, fail: 5 }, nodata: {} }", "  unseen: { fail: { value: 3 }, pass: { value: 0 }, nodata: {} }\n", "  other: { pass: {} }\n").Replace(good)
	f, _ = ParseFixtures([]byte(bad), "rubrics/testdata/platform.yaml")
	p := strings.Join(Check(r, f), "\n")
	for _, want := range []string{"agents-md's pass case is partial", "unseen has no fail case", "criterion other, which the rubric does not have"} {
		if !strings.Contains(p, want) {
			t.Errorf("problems %q lack %q", p, want)
		}
	}
	if p := Check(r, nil); len(p) != 1 || !strings.Contains(p[0], "no fixtures") {
		t.Fatalf("%v", p)
	}
}

func TestRenderWritesTheDocument(t *testing.T) {
	r := mustRubric(t, platformRubric)
	pages := Render(r, "packs/rubrics/platform.yaml", buildSet(t).Standard)
	var paths []string
	for _, p := range pages {
		paths = append(paths, p.Path)
		if !strings.HasPrefix(p.Text, Marker(r)+"\n") {
			t.Fatalf("%s does not start with the marker", p.Path)
		}
		if !strings.Contains(p.Text, "Generated by `trellis rubric render` from `packs/rubrics/platform.yaml`") {
			t.Fatalf("%s does not say it is generated, or from what", p.Path)
		}
		if strings.ContainsAny(p.Text, "\u2013\u2014") {
			t.Fatalf("%s holds a dash", p.Path)
		}
		if v, ok := MarkedVersion(p.Text, "platform"); !ok || v != 1 {
			t.Fatalf("%s marks v%d", p.Path, v)
		}
	}
	if strings.Join(paths, ",") != "index.md,delivery.md,catalog.md,changes.md" {
		t.Fatalf("pages %v", paths)
	}
	delivery := pages[1].Text
	for _, want := range []string{"## Repositories carry their instructions", "**Why.** An agent reads it first.", "**Measure.** The share of the build pack's subjects", "Met: 95% or more, 30 points. Partial: 50% or more, 15 points.", "**Action.** Add an AGENTS.md", "effort S", "baseline/build"} {
		if !strings.Contains(delivery, want) {
			t.Errorf("the delivery page lacks %q:\n%s", want, delivery)
		}
	}
	if !strings.Contains(pages[3].Text, "## v1, 2026-11-01\n\nThe first version.\n\nAdopted by PLAT-0001.") {
		t.Fatalf("change log:\n%s", pages[3].Text)
	}
	if _, ok := MarkedVersion("# A page by hand", "platform"); ok {
		t.Fatal("a page with no marker carries no version")
	}
	if _, ok := MarkedVersion(pages[0].Text, "other"); ok {
		t.Fatal("a marker of another rubric is not this one's")
	}
}

func TestReferNamesWhatTheSetLacks(t *testing.T) {
	r := mustRubric(t, strings.NewReplacer("scope: live", "scope: alive", "at_least: conformant", "at_least: gold", "lines: baseline", "lines: edition").Replace(platformRubric))
	p := strings.Join(Refer(r, buildSet(t)), "\n")
	for _, want := range []string{"scope alive", "tier gold", "lines of edition"} {
		if !strings.Contains(p, want) {
			t.Errorf("%q lacks %q", p, want)
		}
	}
	if p := Refer(mustRubric(t, platformRubric), buildSet(t)); len(p) != 0 {
		t.Fatalf("%v", p)
	}
}

func TestMemoryKeepsOneADay(t *testing.T) {
	m := &Memory{}
	r := mustRubric(t, platformRubric)
	ctx := t.Context()
	for _, at := range []time.Time{now.AddDate(0, 0, -2), now.AddDate(0, 0, -1), now.AddDate(0, 0, -1).Add(time.Hour), now} {
		_ = m.Keep(ctx, Scored(r, pass(t, at, healthy, n(0))))
	}
	days, _ := m.Days(ctx, "platform", "2026-11-30")
	if len(days) != 3 {
		t.Fatalf("%d days", len(days))
	}
	prev, _ := m.Before(ctx, "platform", "2026-12-02")
	if prev == nil || prev.Day != "2026-12-01" || !prev.At.Equal(now.AddDate(0, 0, -1).Add(time.Hour)) {
		t.Fatalf("%+v", prev)
	}
}

// withRefs is the platform rubric whose lines criterion names its lines:
// one the set holds and a rule checks, one it holds and none checks, and
// one it does not hold.
func withRefs(t *testing.T, refs string) *Rubric {
	t.Helper()
	return mustRubric(t, strings.Replace(platformRubric, "lines: baseline }", "lines: baseline, refs: "+refs+" }", 1))
}

func TestCoverageReadsTheLinesItNames(t *testing.T) {
	r := withRefs(t, "[PLAT-2048, baseline/telemetry, baseline/build]")
	s := Scored(r, pass(t, now, healthy, n(0)))
	c := criterion(s, "lines")
	rd := c.Reading
	if !rd.Known || rd.Pass != 1 || rd.Fail != 2 || rd.Unheld != 1 || *c.Measure != 33.33 || c.State != Missing {
		t.Fatalf("lines: %+v", c)
	}
	want := []Thing{{Kind: "line", Key: "PLAT-2048"}, {Kind: "line", Key: "baseline/telemetry"}}
	if len(rd.Failing) != 2 || rd.Failing[0] != want[0] || rd.Failing[1] != want[1] {
		t.Fatalf("failing %v, want %v in the order named", rd.Failing, want)
	}
	b, _ := json.Marshal(rd)
	if !strings.Contains(string(b), `"unheld":1`) || !strings.Contains(string(b), `{"kind":"line","key":"PLAT-2048"}`) {
		t.Fatalf("the reading %s", b)
	}
	// Every named line held and checked meets it.
	if c := criterion(Scored(withRefs(t, "[baseline/build]"), pass(t, now, healthy, n(0))), "lines"); c.State != Met || c.Reading.Unheld != 0 {
		t.Fatalf("%+v", c)
	}
	if w := r.Categories[1].Criteria[0].Measure.Words(); !strings.Contains(w, "the 3 lines it names, as the baseline set holds them,") {
		t.Fatalf("words %q", w)
	}
}

func TestChangingRefsIsTheRubricsMove(t *testing.T) {
	v1 := withRefs(t, "[baseline/build]")
	prev := Scored(v1, pass(t, now.AddDate(0, 0, -1), healthy, n(0)))
	doc := strings.NewReplacer(
		"version: 1\n", "version: 2\n",
		"lines: baseline }", "lines: baseline, refs: [baseline/build, PLAT-2048] }",
		"changes:\n", "changes:\n  - { version: 2, date: 2026-12-02, what: Names a line the edition lacks. }\n",
	).Replace(platformRubric)
	v2 := mustRubric(t, doc)
	a, _ := v1.Criterion("lines")
	b, _ := v2.Criterion("lines")
	if a.Digest() == b.Digest() {
		t.Fatal("the fingerprint does not hold the refs")
	}
	d := Compare(&prev, Scored(v2, pass(t, now, healthy, n(0))))
	if m := moved(t, d, "lines"); m.Cause != ByRubric {
		t.Fatalf("%+v", m)
	}
}

func TestRenderListsTheLinesOfCoverage(t *testing.T) {
	r := withRefs(t, "[PLAT-2048, baseline/build]")
	catalog := func(lines map[string][]pack.StandardLine) string {
		for _, p := range Render(r, "packs/rubrics/platform.yaml", lines) {
			if p.Path == "catalog.md" {
				return p.Text
			}
		}
		t.Fatal("no catalog page")
		return ""
	}
	page := catalog(buildSet(t).Standard)
	if !strings.Contains(page, "**Lines.**\n\n- PLAT-2048: not in the baseline set, so no rule checks it\n- baseline/build\n\n") {
		t.Fatalf("catalog page:\n%s", page)
	}
	if page := catalog(nil); !strings.Contains(page, "- PLAT-2048\n- baseline/build\n\nThe baseline set was not read") {
		t.Fatalf("unread lines:\n%s", page)
	}
	all := mustRubric(t, strings.Replace(platformRubric, "lines: baseline }", "lines: baseline, area: Delivery }", 1))
	for _, p := range Render(all, "x.yaml", buildSet(t).Standard) {
		if p.Path == "catalog.md" && !strings.Contains(p.Text, "**Lines.**\n\n- baseline/build\n\n") {
			t.Fatalf("area lines:\n%s", p.Text)
		}
	}
}
