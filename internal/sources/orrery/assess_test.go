package orrery

import (
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/orchard-suite/trellis"
	"github.com/orchard-suite/trellis/internal/board"
	"github.com/orchard-suite/trellis/internal/estate"
	"github.com/orchard-suite/trellis/internal/judge"
	"github.com/orchard-suite/trellis/internal/meter"
	"github.com/orchard-suite/trellis/internal/rubric"
)

const assessed = `
rubric: platform
title: Platform build
version: 2
better: higher
max: 10
subject: { kind: organization, key: acme }
owner: { kind: team, key: platform }
document: acme/platform-rubric
report: https://catalog.example.test/reports/platform
categories:
  - id: catalog
    title: Catalog
    weight: 10
    criteria:
      - id: unseen
        title: No app goes unseen
        why: An unseen app is unwatched.
        points: 6
        measure: { query: { id: unseen-apps, value: count } }
        bands: { met: { max: 0 } }
        action: Retire or reconnect each unseen app.
        effort: S
        refs: [PLAT-0003]
      - id: stale
        title: No app is stale
        why: A stale app is forgotten.
        points: 4
        measure: { query: { id: stale-apps, value: count } }
        bands: { met: { max: 0 } }
        action: Review each stale app.
        effort: M
changes:
  - { version: 2, date: 2026-12-01, what: Stale apps count., record: PLAT-0002 }
  - { version: 1, date: 2026-11-01, what: The first version., record: PLAT-0001 }
`

func assessedSnapshot(t *testing.T) *board.Snapshot {
	t.Helper()
	r, err := rubric.Parse([]byte(assessed), "rubrics/platform.yaml")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	e := estate.New(at)
	_ = e.Writer("orrery").Subject(rubric.QueryKind, "unseen-apps", "unseen-apps").Set(rubric.QueryFact, map[string]any{"count": 3})
	ev := judge.Evaluation{At: at, Subjects: []judge.SubjectVerdict{
		{Kind: "organization", Key: "acme", Ref: &estate.Ref{Blueprint: "org", Key: "acme"}},
		{Kind: "team", Key: "platform", Ref: &estate.Ref{Blueprint: "team", Key: "platform"}},
	}}
	day := rubric.Today(r, rubric.Input{At: at, Estate: e, Evaluation: &ev}, nil)
	day.Document = "https://vantage.example.test/w/acme/platform-rubric"
	return &board.Snapshot{RefreshedAt: at, Evaluation: ev, Scores: []rubric.Day{day}, Rubrics: []*rubric.Rubric{r}}
}

func TestTheSinkWritesEachScoreIntoTheFourRoles(t *testing.T) {
	metrics, _ := meter.New()
	write := Write{Assessment: "plat_assessment", AssessmentCategory: "plat_assessment_category", AssessmentCriterion: "plat_assessment_criterion", Rubric: "plat_rubric"}
	sink, err := NewSink(nil, "https://trellis.test", trellis.Blueprints, write, nil, func() []string { return []string{"org", "team"} }, metrics, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	sink.UseRubricCards(&RubricCards{Link: "https://catalog.example.test/scorecards/{id}"})
	offered := map[string]map[string]any{}
	for _, bp := range sink.blueprints {
		offered[bp["id"].(string)] = bp
	}
	for _, id := range []string{"plat_assessment", "plat_assessment_category", "plat_assessment_criterion", "plat_rubric"} {
		if offered[id] == nil {
			t.Fatalf("%s is not offered: %v", id, offered)
		}
	}
	rels := offered["plat_assessment_criterion"]["relations"].(map[string]any)
	if rels["category"].(map[string]any)["target"] != "plat_assessment_category" || rels["assessment"].(map[string]any)["target"] != "plat_assessment" {
		t.Fatalf("criterion relations %v", rels)
	}
	if offered["plat_assessment"]["relations"].(map[string]any)["org"] == nil {
		t.Fatal("an assessment links to the subjects the estate maps")
	}
	fields := offered["plat_assessment"]["fields"].(map[string]any)
	if h := fields["history"].(map[string]any); h["calculation"] != "score" || h["history"].(map[string]any)["keep"] != "730d" {
		t.Fatalf("history %v", h)
	}
	if tr := fields["trend"].(map[string]any)["history"].(map[string]any); tr["of"] != "history" || tr["last"] != "104w" || tr["every"] != "1w" {
		t.Fatalf("trend %v", tr)
	}
	if tr := fields["version_trend"].(map[string]any)["history"].(map[string]any); tr["of"] != "version_history" {
		t.Fatalf("a version change is marked on its own trend: %v", tr)
	}

	byKey := map[string]Entity{}
	for _, e := range sink.Assessments(assessedSnapshot(t)) {
		byKey[e.Blueprint+" "+e.Key] = e
	}
	a, ok := byKey["plat_assessment platform/organization/acme"]
	if !ok {
		t.Fatalf("no assessment: %v", byKey)
	}
	// unseen: 3 apps, missing. stale: no source reads it, unknown.
	want := map[string]any{"score": 0.0, "max": 10.0, "better": "higher", "weakest": "catalog", "evidence": 60.0, "rubric_version": 2, "owner": "platform",
		"document": "https://vantage.example.test/w/acme/platform-rubric", "scorecard": "https://catalog.example.test/scorecards/trellis_rubric_platform",
		"report": "https://catalog.example.test/reports/platform", "board": "https://trellis.test/?view=scores&rubric=platform", "last_scored": "2026-12-02T09:00:00Z"}
	for k, v := range want {
		if a.Fields[k] != v {
			t.Errorf("assessment %s: %v, want %v", k, a.Fields[k], v)
		}
	}
	checks := a.Fields["checks"].(map[string]any)
	if checks["unseen"] != "fail" || checks["stale"] != "unknown" {
		t.Fatalf("checks %v", checks)
	}
	if a.Relations["org"] != "org:acme" || a.Relations["team"] != "team:platform" || a.Relations["rubric"] != "plat_rubric:platform@v2" {
		t.Fatalf("relations %v", a.Relations)
	}
	c := byKey["plat_assessment_category platform/organization/acme/catalog"]
	if c.Fields["points"] != 0.0 || c.Fields["worst"] != "unseen" || c.Relations["assessment"] != "plat_assessment:platform/organization/acme" {
		t.Fatalf("category %+v", c)
	}
	k := byKey["plat_assessment_criterion platform/organization/acme/catalog/unseen"]
	if k.Fields["state"] != "missing" || k.Fields["lost"] != 6.0 || k.Fields["gain"] != 6.0 || k.Fields["effort"] != "S" || k.Fields["measure"] != 3.0 || k.Relations["category"] != "plat_assessment_category:platform/organization/acme/catalog" {
		t.Fatalf("criterion %+v", k)
	}
	if u := byKey["plat_assessment_criterion platform/organization/acme/catalog/stale"]; u.Fields["state"] != "unknown" || u.Fields["measure"] != nil || u.Fields["reason"] == nil {
		t.Fatalf("an unknown criterion has no measure and says why: %+v", u)
	}
	v2, v1 := byKey["plat_rubric platform@v2"], byKey["plat_rubric platform@v1"]
	if v2.Fields["current"] != true || v2.Fields["hash"] == nil || v2.Fields["record"] != "PLAT-0002" || v2.Fields["released"] != "2026-12-01T00:00:00Z" {
		t.Fatalf("v2 %+v", v2)
	}
	if v1.Fields["current"] != false || v1.Fields["hash"] != nil {
		t.Fatalf("an older version carries no hash: %+v", v1)
	}
}

func TestEachRubricGetsAScorecard(t *testing.T) {
	cards := BuildRubricCards(&RubricCards{}, "plat_assessment", assessedSnapshot(t))
	c, ok := cards["trellis_rubric_platform"]
	if !ok {
		t.Fatalf("cards %v", cards)
	}
	part := c.Blueprints["plat_assessment"]
	if part.Where.Field != "rubric" || part.Where.Op != "eq" || part.Where.Value != "platform" {
		t.Fatalf("where %+v", part.Where)
	}
	rules := part.Rules["Met"]
	if len(rules) != 2 || rules[0].Judged != (Judged{Field: "checks", Check: "unseen"}) || rules[0].Fix != "Retire or reconnect each unseen app." {
		t.Fatalf("rules %+v", rules)
	}
	if len(BuildRubricCards(&RubricCards{}, "", assessedSnapshot(t))) != 0 {
		t.Fatal("no assessment blueprint, no scorecard")
	}
}

func TestNoRubricRoleNamedWritesNone(t *testing.T) {
	metrics, _ := meter.New()
	sink, err := NewSink(nil, "https://trellis.test", trellis.Blueprints, Write{}, nil, nil, metrics, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if sink.writesRubrics() || len(sink.Assessments(assessedSnapshot(t))) != 0 {
		t.Fatal("rubric roles are written only when named")
	}
}

const assessedOps = `
rubric: ops
title: Operations
version: 1
better: lower
max: 5
subject: { kind: organization, key: acme }
categories:
  - id: apps
    title: Apps
    weight: 5
    criteria:
      - id: unseen
        title: No app goes unseen
        why: An unseen app is unwatched.
        points: 5
        measure: { query: { id: unseen-apps, value: count } }
        bands: { met: { max: 0 } }
        action: Retire or reconnect each unseen app.
        effort: S
changes:
  - { version: 1, date: 2026-11-01, what: The first version. }
`

const assessedWhole = `
rubric: whole
title: The whole platform
version: 1
better: higher
max: 100
subject: { kind: organization, key: acme }
parts:
  - { rubric: platform, weight: 60 }
  - { rubric: ops, weight: 40 }
changes:
  - { version: 1, date: 2026-12-01, what: The first version. }
`

// aggregateSnapshot scores the aggregate whole over platform and ops,
// with only platform scored on its own when opsScored is false.
func aggregateSnapshot(t *testing.T, opsScored bool) *board.Snapshot {
	t.Helper()
	var all []*rubric.Rubric
	for _, doc := range []string{assessed, assessedOps, assessedWhole} {
		r, err := rubric.Parse([]byte(doc), "rubrics/x.yaml")
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, r)
	}
	scored := all
	if !opsScored {
		scored = []*rubric.Rubric{all[0], all[2]}
	}
	bound, err := rubric.Bind(scored, all)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	e := estate.New(at)
	_ = e.Writer("orrery").Subject(rubric.QueryKind, "unseen-apps", "unseen-apps").Set(rubric.QueryFact, map[string]any{"count": 0})
	ev := judge.Evaluation{At: at, Subjects: []judge.SubjectVerdict{{Kind: "organization", Key: "acme", Ref: &estate.Ref{Blueprint: "org", Key: "acme"}}}}
	snap := &board.Snapshot{RefreshedAt: at, Evaluation: ev, Rubrics: bound}
	for _, r := range bound {
		snap.Scores = append(snap.Scores, rubric.Today(r, rubric.Input{At: at, Estate: e, Evaluation: &ev}, nil))
	}
	return snap
}

func TestTheSinkWritesAnAggregatesPartsAsItsCategories(t *testing.T) {
	metrics, _ := meter.New()
	write := Write{Assessment: "plat_assessment", AssessmentCategory: "plat_assessment_category", AssessmentCriterion: "plat_assessment_criterion"}
	sink, err := NewSink(nil, "https://trellis.test", trellis.Blueprints, write, nil, func() []string { return []string{"org"} }, metrics, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	offered := map[string]map[string]any{}
	for _, bp := range sink.blueprints {
		offered[bp["id"].(string)] = bp
	}
	if rel := offered["plat_assessment_category"]["relations"].(map[string]any)["part"].(map[string]any); rel["target"] != "plat_assessment" {
		t.Fatalf("a category links to its part's assessment: %v", rel)
	}
	byKey := map[string]Entity{}
	for _, e := range sink.Assessments(aggregateSnapshot(t, true)) {
		byKey[e.Blueprint+" "+e.Key] = e
	}
	// platform: unseen met (6 of 10), stale unknown: 6 of 10, so 36 of
	// 60. ops: lower is better and met, so it lost nothing: 40 of 40.
	a := byKey["plat_assessment whole/organization/acme"]
	if a.Fields["score"] != 76.0 || a.Fields["evidence"] != 76.0 {
		t.Fatalf("aggregate %+v", a.Fields)
	}
	checks := a.Fields["checks"].(map[string]any)
	if checks["platform/unseen"] != "pass" || checks["platform/stale"] != "unknown" || checks["ops/unseen"] != "pass" {
		t.Fatalf("checks %v", checks)
	}
	c := byKey["plat_assessment_category whole/organization/acme/platform"]
	if c.Fields["points"] != 36.0 || c.Fields["max"] != 60.0 || c.Fields["part"] != "platform" || c.Fields["part_score"] != 6.0 || c.Fields["part_max"] != 10.0 || c.Fields["part_version"] != 2 || c.Fields["part_scored"] != true {
		t.Fatalf("category %+v", c.Fields)
	}
	if c.Relations["part"] != "plat_assessment:platform/organization/acme" || c.Relations["assessment"] != "plat_assessment:whole/organization/acme" {
		t.Fatalf("category relations %v", c.Relations)
	}
	k, ok := byKey["plat_assessment_criterion whole/organization/acme/platform/unseen"]
	if !ok {
		t.Fatalf("no criterion keyed under its part: %v", byKey)
	}
	if k.Fields["criterion"] != "platform/unseen" || k.Fields["part"] != "platform@v2" || k.Fields["points"] != 36.0 || k.Fields["max"] != 36.0 || k.Fields["action"] != "Retire or reconnect each unseen app." || k.Relations["category"] != "plat_assessment_category:whole/organization/acme/platform" {
		t.Fatalf("criterion %+v", k)
	}

	// A part not scored on its own has no assessment to link to.
	byKey = map[string]Entity{}
	for _, e := range sink.Assessments(aggregateSnapshot(t, false)) {
		byKey[e.Blueprint+" "+e.Key] = e
	}
	o := byKey["plat_assessment_category whole/organization/acme/ops"]
	if o.Relations["part"] != nil || o.Fields["part_scored"] != false || o.Fields["points"] != 0.0 {
		t.Fatalf("an unscored part: %+v", o)
	}

	cards := BuildRubricCards(&RubricCards{}, "plat_assessment", aggregateSnapshot(t, true))
	rules := cards["trellis_rubric_whole"].Blueprints["plat_assessment"].Rules["Met"]
	if len(rules) != 3 || rules[0].ID != "platform_unseen" || rules[0].Judged != (Judged{Field: "checks", Check: "platform/unseen"}) {
		t.Fatalf("the aggregate's scorecard has a rule per part criterion: %+v", rules)
	}
}

const statesCounted = `
rubric: counted
title: Counted
version: 1
better: higher
max: 40
subject: { kind: organization, key: acme }
categories:
  - id: all
    title: All
    weight: 40
    criteria:
      - { id: met, title: Met, why: w, points: 10, measure: { query: { id: q-met, value: count } }, bands: { met: { max: 0 } }, action: a, effort: S }
      - { id: partial, title: Partial, why: w, points: 10, measure: { query: { id: q-partial, value: count } }, bands: { met: { max: 0 }, partial: { max: 5, earns: 0.5 } }, action: a, effort: S }
      - { id: missing, title: Missing, why: w, points: 10, measure: { query: { id: q-missing, value: count } }, bands: { met: { max: 0 } }, action: a, effort: S }
      - { id: nodata, title: No data, why: w, points: 10, measure: { query: { id: q-nodata, value: count } }, bands: { met: { max: 0 } }, action: a, effort: S }
changes:
  - { version: 1, date: 2026-12-01, what: The first version. }
`

const statesExcluded = `
rubric: excluded
title: Excluded
version: 1
better: higher
max: 30
unread: excluded
subject: { kind: organization, key: acme }
categories:
  - id: all
    title: All
    weight: 30
    criteria:
      - { id: met, title: Met, why: w, points: 10, measure: { query: { id: q-met, value: count } }, bands: { met: { max: 0 } }, action: a, effort: S }
      - { id: unread, title: Unread, why: w, points: 10, measure: { query: { id: q-unread, value: count } }, bands: { met: { max: 0 } }, action: a, effort: S }
      - { id: na, title: Not applicable, why: w, points: 10, measure: { query: { id: q-na, value: count } }, bands: { met: { max: 0 } }, action: a, effort: S }
changes:
  - { version: 1, date: 2026-12-01, what: The first version. }
`

const statesWhole = `
rubric: whole
title: Whole
version: 1
better: higher
max: 100
subject: { kind: organization, key: acme }
parts:
  - { rubric: counted, weight: 50 }
  - { rubric: excluded, weight: 50 }
changes:
  - { version: 1, date: 2026-12-01, what: The first version. }
`

// statesSnapshot scores a rubric that counts what is unread, one that
// excludes it, and an aggregate over both, from readings that give every
// state; wholeUnread is the aggregate's own unread setting.
func statesSnapshot(t *testing.T, wholeUnread string) *board.Snapshot {
	t.Helper()
	whole := statesWhole
	if wholeUnread != "" {
		whole = strings.Replace(whole, "max: 100\n", "max: 100\nunread: "+wholeUnread+"\n", 1)
	}
	var all []*rubric.Rubric
	for _, doc := range []string{statesCounted, statesExcluded, whole} {
		r, err := rubric.Parse([]byte(doc), "rubrics/x.yaml")
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, r)
	}
	bound, err := rubric.Bind(all, all)
	if err != nil {
		t.Fatal(err)
	}
	known := func(v float64) rubric.Reading { return rubric.Reading{Known: true, Value: v} }
	counted := []rubric.Reading{known(0), known(3), known(9), {Reason: "no source read it"}}
	excluded := []rubric.Reading{known(0), {Reason: "the pack does not run yet"}, {Empty: true, Reason: "none of the pack's subjects is one the rules apply to"}}
	readings := map[string][]rubric.Reading{"counted": counted, "excluded": excluded, "whole": append(append([]rubric.Reading{}, counted...), excluded...)}
	at := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	snap := &board.Snapshot{RefreshedAt: at, Rubrics: bound}
	for _, r := range bound {
		snap.Scores = append(snap.Scores, rubric.Day{Score: rubric.Settle(r, readings[r.ID], at)})
	}
	return snap
}

// TestTheChecksMapHoldsEachCriterionsOwnState: pass, fail (partial or
// missing), unknown, not_read, and not_applicable, alike in the checks map
// and the criterion's own state, for a rubric and for an aggregate.
func TestTheChecksMapHoldsEachCriterionsOwnState(t *testing.T) {
	metrics, _ := meter.New()
	write := Write{Assessment: "plat_assessment", AssessmentCriterion: "plat_assessment_criterion"}
	sink, err := NewSink(nil, "https://trellis.test", trellis.Blueprints, write, nil, func() []string { return nil }, metrics, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, wholeUnread, rubric string
		checks, states            map[string]string
	}{
		{name: "counted", rubric: "counted",
			checks: map[string]string{"met": "pass", "partial": "fail", "missing": "fail", "nodata": "unknown"},
			states: map[string]string{"met": "met", "partial": "partial", "missing": "missing", "nodata": "unknown"}},
		{name: "excluded", rubric: "excluded",
			checks: map[string]string{"met": "pass", "unread": "not_read", "na": "not_applicable"},
			states: map[string]string{"met": "met", "unread": "not_read", "na": "not_applicable"}},
		{name: "aggregate that counts", rubric: "whole",
			checks: map[string]string{"counted/met": "pass", "counted/partial": "fail", "counted/missing": "fail", "counted/nodata": "unknown", "excluded/met": "pass", "excluded/unread": "not_read", "excluded/na": "not_applicable"},
			states: map[string]string{"counted/met": "met", "counted/partial": "partial", "counted/missing": "missing", "counted/nodata": "unknown", "excluded/met": "met", "excluded/unread": "not_read", "excluded/na": "not_applicable"}},
		{name: "aggregate that excludes", wholeUnread: "excluded", rubric: "whole",
			checks: map[string]string{"counted/met": "pass", "counted/partial": "fail", "counted/missing": "fail", "counted/nodata": "not_read", "excluded/met": "pass", "excluded/unread": "not_read", "excluded/na": "not_applicable"},
			states: map[string]string{"counted/met": "met", "counted/partial": "partial", "counted/missing": "missing", "counted/nodata": "not_read", "excluded/met": "met", "excluded/unread": "not_read", "excluded/na": "not_applicable"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entities := sink.Assessments(statesSnapshot(t, tc.wholeUnread))
			key := tc.rubric + "/organization/acme"
			var checks map[string]any
			states := map[string]string{}
			for _, e := range entities {
				switch {
				case e.Blueprint == "plat_assessment" && e.Key == key:
					checks = e.Fields["checks"].(map[string]any)
				case e.Blueprint == "plat_assessment_criterion" && e.Fields["rubric"] == tc.rubric:
					states[e.Fields["criterion"].(string)] = e.Fields["state"].(string)
				}
			}
			if len(checks) != len(tc.checks) {
				t.Fatalf("checks %v, want %v", checks, tc.checks)
			}
			for id, want := range tc.checks {
				if checks[id] != want {
					t.Errorf("checks[%s] = %v, want %s", id, checks[id], want)
				}
			}
			for id, want := range tc.states {
				if states[id] != want {
					t.Errorf("criterion %s state %q, want %q", id, states[id], want)
				}
			}
		})
	}
}
