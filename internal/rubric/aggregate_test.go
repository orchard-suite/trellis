package rubric

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// hygieneRubric reads lower is better: a repository without a README
// counts against it.
const hygieneRubric = `
rubric: hygiene
title: Repository hygiene
version: 1
better: lower
max: 10
subject: { kind: organization, key: acme }
document: acme/hygiene-rubric
categories:
  - id: docs
    title: Docs
    weight: 10
    criteria:
      - id: readme
        title: Repositories have a README
        why: A person reads it first.
        points: 10
        measure: { rules: { pack: build, rules: [build.readme], scope: live } }
        bands:
          met: { min: 100 }
          partial: { min: 50, earns: 0.4 }
        action: Add a README to each repository.
        effort: S
changes:
  - { version: 1, date: 2026-11-01, what: The first version. }
`

const opsRubric = `
rubric: ops
title: Operations
version: 1
better: higher
max: 20
subject: { kind: organization, key: acme }
categories:
  - id: apps
    title: Apps
    weight: 20
    criteria:
      - id: unseen
        title: No app goes unseen
        why: An unseen app is unwatched.
        points: 20
        measure: { query: { id: unseen-apps, value: count } }
        bands:
          met: { max: 0 }
        action: Retire or reconnect each unseen app.
        effort: M
changes:
  - { version: 1, date: 2026-11-01, what: The first version. }
`

const estateRubric = `
rubric: estate
title: The whole platform
about: One score of the platform, from each pillar's own.
version: 1
better: higher
max: 100
subject: { kind: organization, key: acme }
document: acme/estate-rubric
parts:
  - { rubric: platform, weight: 50, about: The build is half the platform. }
  - { rubric: hygiene, weight: 30 }
  - { rubric: ops, weight: 20 }
changes:
  - { version: 1, date: 2026-12-01, what: The first version. }
`

func folder(t *testing.T, docs ...string) []*Rubric {
	t.Helper()
	out := make([]*Rubric, 0, len(docs))
	for _, d := range docs {
		out = append(out, mustRubric(t, d))
	}
	return out
}

// bound is the estate aggregate bound over the three parts, with the
// rubrics scored those named in on (every one when none is named).
func bound(t *testing.T, agg string, on ...string) *Rubric {
	t.Helper()
	all := folder(t, platformRubric, hygieneRubric, opsRubric, agg)
	scored := all
	if len(on) > 0 {
		scored = nil
		for _, r := range all {
			for _, id := range append(on, "estate") {
				if r.ID == id {
					scored = append(scored, r)
				}
			}
		}
	}
	b, err := Bind(scored, all)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range b {
		if r.ID == "estate" {
			return r
		}
	}
	t.Fatal("no aggregate")
	return nil
}

func TestAggregateParseRefusesWhatDoesNotAddUp(t *testing.T) {
	cases := map[string]struct{ from, to, want string }{
		"weights":    {"weight: 50,", "weight: 40,", "the parts weigh 90 and max is 100"},
		"itself":     {"rubric: ops, weight: 20", "rubric: estate, weight: 20", "part estate is the rubric itself"},
		"twice":      {"rubric: ops, weight: 20", "rubric: hygiene, weight: 20", "two parts are rubric hygiene"},
		"no weight":  {"rubric: ops, weight: 20", "rubric: ops, weight: 0", "part ops: its weight"},
		"both":       {"parts:\n", "categories: [{ id: x, title: X, weight: 1, criteria: [] }]\nparts:\n", "categories or parts, never both"},
		"bad part":   {"rubric: ops, weight: 20", "rubric: Ops, weight: 20", "a part names a rubric by its id"},
		"no parts":   {"parts:\n  - { rubric: platform, weight: 50, about: The build is half the platform. }\n  - { rubric: hygiene, weight: 30 }\n  - { rubric: ops, weight: 20 }\n", "parts: []\n", "at least one category, or, as an aggregate, at least one part"},
		"part field": {"rubric: ops, weight: 20", "rubric: ops, weight: 20, version: 2", "version"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			doc := strings.Replace(estateRubric, c.from, c.to, 1)
			if doc == estateRubric {
				t.Fatalf("the case changes nothing: %q", c.from)
			}
			_, err := Parse([]byte(doc), "rubrics/estate.yaml")
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want an error naming %q", err, c.want)
			}
		})
	}
	if r := mustRubric(t, estateRubric); !r.Aggregate() || len(r.Criteria()) != 0 {
		t.Fatalf("an unbound aggregate has no criteria of its own: %+v", r)
	}
}

func TestBindRefusesMissingPartsAndCycles(t *testing.T) {
	agg := mustRubric(t, estateRubric)
	if _, err := Bind([]*Rubric{agg}, folder(t, platformRubric, hygieneRubric)); err == nil || !strings.Contains(err.Error(), "names part ops, which the folder does not hold") {
		t.Fatalf("got %v", err)
	}
	// ops names estate back: estate > ops > estate.
	loop := strings.Replace(estateRubric, "rubric: estate\n", "rubric: loop\n", 1)
	loop = strings.Replace(loop, "rubric: ops, weight: 20", "rubric: ring, weight: 20", 1)
	ring := strings.NewReplacer("rubric: estate\n", "rubric: ring\n", "rubric: platform, weight: 50, about: The build is half the platform.", "rubric: loop, weight: 50", "rubric: ops, weight: 20", "rubric: ops2, weight: 20").Replace(estateRubric)
	all := folder(t, platformRubric, hygieneRubric, opsRubric, loop, ring)
	if _, err := Bind(all, all); err == nil || !strings.Contains(err.Error(), "its parts come back to it") {
		t.Fatalf("got %v", err)
	}
	if p := strings.Join(Test(all, nil), "\n"); !strings.Contains(p, "come back to it") {
		t.Fatalf("trellis test must name the cycle: %s", p)
	}
}

func TestAggregateWeighsPartsInProportion(t *testing.T) {
	r := bound(t, estateRubric)
	repos := append([]repo{{key: "acme/docs", files: []string{"README.md"}}, {key: "acme/bare", files: []string{"AGENTS.md"}}}, healthy...)
	in := pass(t, now, repos, n(0))
	s := Scored(r, in)
	parts := folder(t, platformRubric, hygieneRubric, opsRubric)
	pl, hy, op := Scored(parts[0], in), Scored(parts[1], in), Scored(parts[2], in)
	// Each part earns its weight times its score over its max; hygiene's
	// lower is better, so it earns its weight times what it did not lose.
	want := round(round(50*pl.Total/100) + round(30*(10-hy.Total)/10) + round(20*op.Total/20))
	if s.Total != want {
		t.Fatalf("total %v, want %v (platform %v, hygiene %v, ops %v)", s.Total, want, pl.Total, hy.Total, op.Total)
	}
	if hy.Total == 0 || pl.Total == 100 {
		t.Fatalf("the pass must leave room in both ways: platform %v hygiene %v", pl.Total, hy.Total)
	}
	if len(s.Categories) != 3 || s.Categories[1].ID != "hygiene" || s.Categories[1].Title != "Repository hygiene" || s.Categories[1].Max != 30 {
		t.Fatalf("the categories are the parts: %+v", s.Categories)
	}
	h := s.Categories[1]
	if h.Points != round(30*(10-hy.Total)/10) || h.Part == nil || h.Part.Total != hy.Total || h.Part.Better != Lower || !h.Part.Scored || h.Worst != "hygiene/readme" {
		t.Fatalf("hygiene: %+v %+v", h, h.Part)
	}
	// The criteria are the parts', named part/criterion, scaled in.
	c := criterion(s, "platform/agents-md")
	pc := criterion(pl, "agents-md")
	if c.Category != "platform" || c.Part != "platform@v1" || c.State != pc.State || c.Points != round(pc.Points*0.5) || c.Max != 15 {
		t.Fatalf("platform/agents-md: %+v, from %+v", c, pc)
	}
	// readme is partial (3 of 4 live repositories): it keeps 40% of its
	// points, so hygiene loses 6 of 10 and earns 30 * 4/10 = 12.
	if rc := criterion(s, "hygiene/readme"); rc.State != Partial || rc.Points != 12 || rc.Lost != 18 || rc.Max != 30 {
		t.Fatalf("hygiene/readme: %+v", rc)
	}
	if s.Evidence != 100 || len(s.Criteria) != 6 {
		t.Fatalf("evidence %v, %d criteria", s.Evidence, len(s.Criteria))
	}
	// One part at 63 of 100 worth 40 earns 25.2, never a band.
	if total, _ := Weigh(&Rubric{Better: Higher, Max: 40, Parts: []*Part{{Rubric: "p", Weight: 40, of: &Rubric{Better: Higher, Max: 100}}}}, map[string]float64{"p": 63}, nil); total != 25.2 {
		t.Fatalf("63 of 100 at 40 weighs %v", total)
	}
}

func TestAggregateLowerIsBetter(t *testing.T) {
	r := bound(t, strings.Replace(estateRubric, "better: higher", "better: lower", 1))
	in := pass(t, now, healthy, n(3))
	s := Scored(r, in)
	pl := Scored(mustRubric(t, platformRubric), in)
	// Points count what each part did not earn: platform loses 50 times
	// what it lacks, hygiene nothing, ops all 20.
	if want := round(round(50-round(50*pl.Total/100)) + 0 + 20); s.Total != want {
		t.Fatalf("total %v, want %v", s.Total, want)
	}
	if s.Weakest != "ops" {
		t.Fatalf("weakest %s", s.Weakest)
	}
}

func TestAggregateEvidenceAndUnscoredParts(t *testing.T) {
	// The forge was not read: platform's two rule measures and hygiene's
	// one are unknown; ops reads.
	in := pass(t, now, []repo{{key: "acme/api"}, {key: "acme/web"}}, n(0))
	r := bound(t, estateRubric)
	s := Scored(r, in)
	pl := Scored(mustRubric(t, platformRubric), in)
	hy := Scored(mustRubric(t, hygieneRubric), in)
	want := round((50*pl.Evidence + 30*hy.Evidence + 20*100) / 100)
	if s.Evidence != want || s.Categories[1].Evidence != hy.Evidence {
		t.Fatalf("evidence %v, want %v; hygiene %v", s.Evidence, want, s.Categories[1].Evidence)
	}
	// hygiene is lower is better and unread: in the aggregate it earns
	// nothing, never its whole weight.
	if s.Categories[1].Points != 0 {
		t.Fatalf("an unknown lower-is-better part earns %v", s.Categories[1].Points)
	}
	// A part the rubrics in force do not score is unknown and earns
	// nothing.
	off := Scored(bound(t, estateRubric, "platform", "hygiene"), pass(t, now, healthy, n(0)))
	o := off.Categories[2]
	if o.Points != 0 || o.Evidence != 0 || o.Part.Scored {
		t.Fatalf("ops not scored: %+v", o)
	}
	if c := criterion(off, "ops/unseen"); c.State != Unknown || !strings.Contains(c.Reading.Reason, "part ops is not scored") {
		t.Fatalf("ops/unseen: %+v", c)
	}
	if off.Evidence != 80 {
		t.Fatalf("evidence %v, want 80", off.Evidence)
	}
}

func TestAggregateDiffCarriesThePartsMoves(t *testing.T) {
	yesterday := now.AddDate(0, 0, -1)
	r := bound(t, estateRubric)
	prev := Scored(r, pass(t, yesterday, healthy, n(0)))

	t.Run("estate", func(t *testing.T) {
		repos := append([]repo{{key: "acme/docs", files: []string{"README.md"}}}, healthy...)
		d := Compare(&prev, Scored(r, pass(t, now, repos, n(0))))
		m := moved(t, d, "platform/agents-md")
		// In platform it drops 15 (met to partial); half of that here.
		if m.Cause != ByEstate || m.Category != "platform" || m.Part != "platform@v1" || m.Change != -7.5 || len(m.Worse) != 1 || m.Worse[0].Key != "acme/docs" {
			t.Fatalf("%+v", m)
		}
	})
	t.Run("evidence", func(t *testing.T) {
		d := Compare(&prev, Scored(r, pass(t, now, healthy, nil)))
		if m := moved(t, d, "ops/unseen"); m.Cause != ByEvidence || m.Change != -20 {
			t.Fatalf("%+v", m)
		}
	})
	t.Run("a part's new version", func(t *testing.T) {
		v2 := strings.NewReplacer("version: 1\n", "version: 2\n", "        points: 10\n", "        points: 10\n", "met: { min: 100 }", "met: { min: 90 }", "changes:\n", "changes:\n  - { version: 2, date: 2026-12-02, what: Met from 90. }\n").Replace(hygieneRubric)
		all := folder(t, platformRubric, v2, opsRubric, estateRubric)
		b, err := Bind(all, all)
		if err != nil {
			t.Fatal(err)
		}
		d := Compare(&prev, Scored(b[3], pass(t, now, healthy, n(0))))
		m := moved(t, d, "hygiene/readme")
		if m.Cause != ByRubric || m.Part != "hygiene@v2" || m.Why != "hygiene@v2 measures or weighs it another way" {
			t.Fatalf("%+v", m)
		}
		// A part's new version that leaves a criterion be leaves it be.
		for _, x := range d.Moves {
			if x.Category != "hygiene" {
				t.Fatalf("only hygiene moved: %+v", x)
			}
		}
	})
	t.Run("the aggregate's new weights", func(t *testing.T) {
		v2 := strings.NewReplacer("version: 1\n", "version: 2\n", "rubric: platform, weight: 50", "rubric: platform, weight: 40", "rubric: ops, weight: 20", "rubric: ops, weight: 30", "changes:\n", "changes:\n  - { version: 2, date: 2026-12-02, what: Ops weighs 30. }\n").Replace(estateRubric)
		cur := Scored(bound(t, v2), pass(t, now, healthy, n(0)))
		d := Compare(&prev, cur)
		m := moved(t, d, "ops/unseen")
		if m.Cause != ByRubric || m.Why != "v2 weighs it another way" || m.Change != 10 {
			t.Fatalf("%+v", m)
		}
		for _, x := range d.Moves {
			if x.Category == "hygiene" {
				t.Fatalf("hygiene's weight did not move: %+v", x)
			}
		}
	})
	t.Run("a part added", func(t *testing.T) {
		two := strings.NewReplacer("version: 1\n", "version: 2\n", "  - { rubric: hygiene, weight: 30 }\n", "", "rubric: ops, weight: 20", "rubric: ops, weight: 50", "changes:\n", "changes:\n  - { version: 2, date: 2026-12-02, what: No hygiene. }\n").Replace(estateRubric)
		d := Compare(&prev, Scored(bound(t, two), pass(t, now, healthy, n(0))))
		if m := moved(t, d, "hygiene/readme"); m.Cause != ByRubric || m.Why != "v2 drops it" {
			t.Fatalf("%+v", m)
		}
	})
}

func TestAggregateActionsRankAcrossParts(t *testing.T) {
	r := bound(t, estateRubric)
	repos := []repo{{key: "acme/api", files: []string{}}, {key: "acme/web", files: []string{}}}
	in := pass(t, now, repos, n(4))
	day := Today(r, in, nil)
	a := day.Actions
	readings := Read(r, in)
	for _, x := range a.Actions {
		what := Settle(r, readings, now, x.Criterion)
		if x.WhatIf != what.Total || x.Gain != round(what.Total-a.Total) {
			t.Fatalf("%s: what-if %v gain %v, scored again %v", x.Criterion, x.WhatIf, x.Gain, what.Total)
		}
		if x.Part == "" || !strings.HasPrefix(x.Criterion, x.Category+"/") {
			t.Fatalf("an aggregate's action names its part: %+v", x)
		}
	}
	// hygiene/readme wins back 30, platform/agents-md 15 (S), then
	// platform/conformant 15 (M), then ops/unseen 20... ranked by gain.
	var order []string
	for _, x := range a.Actions {
		order = append(order, x.Criterion)
	}
	if strings.Join(order, ",") != "hygiene/readme,ops/unseen,platform/agents-md,platform/conformant,platform/unseen,platform/lines" {
		t.Fatalf("order %v", order)
	}
	if a.Top == nil || len(a.Top.Criteria) != TopCount {
		t.Fatalf("top: %+v", a.Top)
	}
	top := Settle(r, readings, now, a.Top.Criteria...)
	if a.Top.WhatIf != top.Total {
		t.Fatalf("top what-if %v, scored again %v", a.Top.WhatIf, top.Total)
	}
}

func TestAggregateReplaysAndKeeps(t *testing.T) {
	r := bound(t, estateRubric)
	prev := Scored(r, pass(t, now.AddDate(0, 0, -1), healthy, n(2)))
	first, _ := json.Marshal(Today(r, pass(t, now, healthy, n(0)), &prev))
	again, _ := json.Marshal(Today(bound(t, estateRubric), pass(t, now, healthy, n(0)), &prev))
	if !bytes.Equal(first, again) {
		t.Fatalf("other bytes:\n%s\n%s", first, again)
	}
	var m Memory
	s := Scored(r, pass(t, now, healthy, n(0)))
	if err := m.Keep(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	later := s
	later.At, later.Total = s.At.Add(time.Hour), 1
	_ = m.Keep(t.Context(), later)
	days, _ := m.Days(t.Context(), "estate", "2026-12-01")
	if len(days) != 1 || days[0].Total != 1 || days[0].Categories[0].Part == nil {
		t.Fatalf("one aggregate score a day: %+v", days)
	}
}

func TestAggregateCases(t *testing.T) {
	r := bound(t, estateRubric)
	good := `
cases:
  - name: every part at its best
    parts: { platform: 100, hygiene: 0, ops: 20 }
    total: 100
    evidence: 100
  - name: platform lags and ops is not scored
    parts: { platform: 63, hygiene: 4 }
    total: 49.5
    evidence: 80
`
	f, err := ParseFixtures([]byte(good), "rubrics/testdata/estate.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if p := Check(r, f); len(p) != 0 {
		t.Fatalf("%v", p)
	}
	bad := strings.NewReplacer("total: 49.5", "total: 50", "hygiene: 4 }", "hygiene: 11, other: 1 }", "ops: 20 }", "}").Replace(good)
	f, _ = ParseFixtures([]byte(bad), "rubrics/testdata/estate.yaml")
	p := strings.Join(Check(r, f), "\n")
	for _, want := range []string{"names part other", "a total of 11, outside 0 to its max, 10", "no case names part ops", "gives a total of 100, and the aggregate weighs it 80"} {
		if !strings.Contains(p, want) {
			t.Errorf("problems %q lack %q", p, want)
		}
	}
	if p := Check(r, nil); len(p) != 1 || !strings.Contains(p[0], "has no cases") {
		t.Fatalf("%v", p)
	}
	crit, _ := ParseFixtures([]byte("criteria: { x: {} }\ncases: [{ parts: { platform: 1, hygiene: 1, ops: 1 }, total: 22.5 }]\n"), "rubrics/testdata/estate.yaml")
	if p := strings.Join(Check(r, crit), "\n"); !strings.Contains(p, "an aggregate's cases are its parts' totals") {
		t.Fatalf("%s", p)
	}
	// A folder's test binds the aggregate to its parts there.
	all := folder(t, platformRubric, hygieneRubric, opsRubric, estateRubric)
	fx := map[string]*Fixtures{"estate": mustFixtures(t, good)}
	for _, p := range Test(all, fx) {
		if strings.HasPrefix(p, "estate") || strings.Contains(p, "aggregate estate") {
			t.Fatalf("%s", p)
		}
	}
}

func mustFixtures(t *testing.T, doc string) *Fixtures {
	t.Helper()
	f, err := ParseFixtures([]byte(doc), "rubrics/testdata/x.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestRenderWritesTheAggregatesDocument(t *testing.T) {
	r := bound(t, estateRubric)
	pages := Render(r, "packs/rubrics/estate.yaml", nil)
	if len(pages) != 2 || pages[0].Path != "index.md" || pages[1].Path != "changes.md" {
		t.Fatalf("pages %+v", pages)
	}
	index := pages[0].Text
	for _, want := range []string{
		Marker(r),
		"# The whole platform: how scoring works",
		"out of 100 points from the scores of 3 other rubrics",
		"| Platform build (`platform`) | 50 | 100 | higher | [acme/platform-rubric](/w/acme/platform-rubric) |",
		"| Repository hygiene (`hygiene`) | 30 | 10 | lower | [acme/hygiene-rubric](/w/acme/hygiene-rubric) |",
		"| Operations (`ops`) | 20 | 20 | higher | none |",
		"**Platform build.** The build is half the platform.",
		"never banded",
	} {
		if !strings.Contains(index, want) {
			t.Errorf("index lacks %q:\n%s", want, index)
		}
	}
	if v, ok := MarkedVersion(pages[1].Text, "estate"); !ok || v != 1 || !strings.Contains(pages[1].Text, "## v1, 2026-12-01") {
		t.Fatalf("change log: %s", pages[1].Text)
	}
}

func TestReferLeavesAnAggregateToItsParts(t *testing.T) {
	if p := Refer(bound(t, estateRubric), buildSet(t)); len(p) != 0 {
		t.Fatalf("%v", p)
	}
}
