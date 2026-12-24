package rubric

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/orchard-suite/trellis/internal/estate"
	"github.com/orchard-suite/trellis/internal/judge"
	"github.com/orchard-suite/trellis/internal/pack"
)

// box is one cloud resource with what the outcome criteria read: its tier
// (none when "" and recorded is false), its error rate (nil: no number),
// and the engine's verdict (nil: the engine did not read it).
type box struct {
	key       string
	env       string
	tier      string
	encrypted bool
	engine    *bool
	errors    *float64
}

func f(v float64) *float64 { return &v }

// boxPass judges the boxes with the cloud pack and the engine's brought
// pack, and writes each box's tier and error rate, as a board pass does.
// A test of a kind with no tier at all passes tiers false.
func boxPass(t *testing.T, at time.Time, bs []box, tiers bool) Input {
	t.Helper()
	e := estate.New(at)
	w := e.Writer("cloud")
	en := e.Writer("engine")
	slo := e.Writer("slo")
	for _, b := range bs {
		res := map[string]any{"env": b.env, "owner": "team-a", "data": true, "encrypted": b.encrypted}
		_ = w.Subject("cloud_resource", b.key, b.key).Set("res", res)
		if tiers {
			cat := map[string]any{}
			if b.tier != "" {
				cat["tier"] = b.tier
			}
			_ = w.Subject("cloud_resource", b.key, b.key).Set("catalog", cat)
		}
		h := en.Subject("cloud_resource", b.key, b.key)
		if b.engine != nil {
			_ = h.Set("engine", map[string]any{"ok": *b.engine})
		} else {
			h.Miss("engine.ok", "the engine did not answer")
		}
		s := slo.Subject("cloud_resource", b.key, b.key)
		if b.errors != nil {
			_ = s.Set("slo", map[string]any{"error_rate": *b.errors})
		} else {
			s.Miss("slo.error_rate", "the store did not answer")
		}
	}
	cloud, err := pack.Parse([]byte(cloudPack), "cloud")
	if err != nil {
		t.Fatal(err)
	}
	engine, err := pack.Parse([]byte(enginePack), "engine")
	if err != nil {
		t.Fatal(err)
	}
	set, errs := (&pack.Set{Packs: []*pack.Pack{cloud}}).With([]pack.Brought{{Source: "engine", Pack: engine}})
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	ev := judge.Evaluate(e, set, judge.Options{Stage: pack.Board, Params: judge.Merge(set)})
	return Input{At: at, Estate: e, Evaluation: &ev, Set: set}
}

// outcomesRubric excludes what is unread and uses every new field: a
// graded criterion, a weighted count across packs, a value measure, a
// criterion of a pack nobody judges with, and a provisional rule.
const outcomesRubric = `
rubric: outcomes
title: Outcomes
version: 1
better: higher
max: 100
subject: { kind: organization, key: acme }
unread: excluded
flag_below: 60
provisional:
  evidence_below: 80
  when: { subjects: { kind: cloud_resource, in: { pack: cloud, scope: untiered } } }
categories:
  - id: built
    title: Built right
    weight: 40
    criteria:
      - id: weighted-across
        title: Production resources pass the estate's rule and the engine's
        why: A resource counts once, across every pack that judges it.
        points: 20
        measure:
          rules:
            rules: [cloud.encrypted, engine.verdict]
            in: { pack: cloud, scope: production }
            weight: { field: catalog.tier, values: { Critical: 4, Low: 1 }, default: 3 }
        credit: { floor: 50, target: 100 }
        action: Fix what fails on each production resource.
        effort: M
      - id: errors
        title: Resources keep their errors low
        why: An error rate is graded, not passed.
        points: 20
        measure:
          value:
            kind: cloud_resource
            fact: slo.error_rate
            in: { pack: cloud, scope: production }
            credit: { floor: 10, target: 1 }
        action: Bring each resource's error rate to 1 or under.
        effort: L
  - id: later
    title: Later
    weight: 60
    criteria:
      - id: lead-time
        title: Lead time is short
        why: Lower is better, graded.
        points: 30
        measure: { query: { id: lead-time, value: days } }
        credit: { floor: 14, target: 1 }
        action: Shorten the lead time.
        effort: M
      - id: unbuilt
        title: Read by a pack nobody judges with yet
        why: Its pack is not installed.
        points: 30
        measure: { rules: { pack: absent, rules: [absent.rule] } }
        bands:
          met: { min: 100 }
        action: Install the pack.
        effort: S
changes:
  - { version: 1, date: 2026-12-01, what: The first version. }
`

const untieredScope = `
  untiered: '!has(catalog.tier)'
`

// outcomesSet adds the untiered scope to the cloud pack.
func outcomesInput(t *testing.T, at time.Time, bs []box, leadDays *float64) Input {
	t.Helper()
	in := boxPass(t, at, bs, true)
	cloud, err := pack.Parse([]byte(strings.Replace(cloudPack, "scopes:\n", "scopes:"+untieredScope, 1)), "cloud")
	if err != nil {
		t.Fatal(err)
	}
	engine, _ := in.Set.Pack("engine")
	set, errs := (&pack.Set{Packs: []*pack.Pack{cloud}}).With([]pack.Brought{{Source: "engine", Pack: engine}})
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	q := in.Estate.Writer("orrery").Subject(QueryKind, "lead-time", "lead-time")
	if leadDays != nil {
		_ = q.Set(QueryFact, map[string]any{"count": 1, "first": map[string]any{"days": *leadDays}})
	} else {
		q.Miss(QueryFact, "the hub did not answer")
	}
	ev := judge.Evaluate(in.Estate, set, judge.Options{Stage: pack.Board, Params: judge.Merge(set)})
	return Input{At: at, Estate: in.Estate, Evaluation: &ev, Set: set}
}

func TestCreditEarnsInProportion(t *testing.T) {
	r := mustRubric(t, outcomesRubric)
	lead, _ := r.Criterion("lead-time")
	for _, tc := range []struct {
		days  float64
		state State
		share float64
	}{{1, Met, 1}, {0, Met, 1}, {14, Missing, 0}, {20, Missing, 0}, {7.5, Partial, 0.5}} {
		state, share := earns(lead, Reading{Known: true, Value: tc.days}, true)
		if state != tc.state || !same(share, tc.share) {
			t.Errorf("%v days: got %s earning %v, want %s earning %v", tc.days, state, share, tc.state, tc.share)
		}
	}
	across, _ := r.Criterion("weighted-across")
	if state, share := earns(across, Reading{Known: true, Value: 75}, true); state != Partial || share != 0.5 {
		t.Errorf("75%% between 50 and 100: got %s earning %v", state, share)
	}
}

func TestParseHoldsTheNewFields(t *testing.T) {
	for name, tc := range map[string]struct{ from, to, want string }{
		"bands and credit":   {"        credit: { floor: 14, target: 1 }", "        credit: { floor: 14, target: 1 }\n        bands: { met: { max: 1 } }", "by bands or by credit, never both"},
		"one bound":          {"credit: { floor: 14, target: 1 }", "credit: { floor: 14, target: 14 }", "two numbers, not one"},
		"no target":          {"credit: { floor: 14, target: 1 }", "credit: { floor: 14 }", "names its floor and its target"},
		"unread":             {"unread: excluded", "unread: sometimes", "unread is counted or excluded"},
		"weight":             {"values: { Critical: 4, Low: 1 }", "values: { Critical: 0 }", "weighs above 0"},
		"scope with no pack": {"            in: { pack: cloud, scope: production }\n            weight", "            scope: production\n            weight", "with no pack, name a pack's scope with in"},
		"provisional":        {"  evidence_below: 80\n  when: { subjects: { kind: cloud_resource, in: { pack: cloud, scope: untiered } } }", "  when: {}", "exactly one of query or subjects"},
		"flag":               {"flag_below: 60", "flag_below: 160", "from 0 to 100"},
	} {
		t.Run(name, func(t *testing.T) {
			doc := strings.Replace(outcomesRubric, tc.from, tc.to, 1)
			if doc == outcomesRubric {
				t.Fatalf("the case changed nothing")
			}
			_, err := Parse([]byte(doc), "rubrics/outcomes.yaml")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want an error naming %q", err, tc.want)
			}
		})
	}
}

var outcomeBoxes = []box{
	{key: "db", env: "production", tier: "Critical", encrypted: true, engine: yes(), errors: f(0.5)},
	{key: "cache", env: "production", tier: "Low", encrypted: false, engine: yes(), errors: f(5.5)},
	{key: "queue", env: "production", tier: "Standard", encrypted: true, engine: nil, errors: nil},
	{key: "dev", env: "development", tier: "Low", encrypted: false, engine: no(), errors: f(50)},
}

func TestOneWeightedCountAcrossPacks(t *testing.T) {
	r := mustRubric(t, outcomesRubric)
	rd := Read(r, outcomesInput(t, now, outcomeBoxes, f(3)))[0]
	// db passes both (4); cache fails the estate's rule (1); queue has no
	// engine verdict, so does not pass (default 3); dev is out of scope.
	if rd.Pass != 1 || rd.Fail != 1 || rd.Unknown != 1 {
		t.Fatalf("got %d pass, %d fail, %d unknown", rd.Pass, rd.Fail, rd.Unknown)
	}
	if w := rd.Weights; w == nil || w.Pass != 4 || w.Fail != 1 || w.Unknown != 3 {
		t.Fatalf("weights: %+v", rd.Weights)
	}
	if rd.Value != 50 {
		t.Fatalf("got %v%%, want 4 of 8 = 50%%", rd.Value)
	}
	if len(rd.Weighed) != 3 {
		t.Fatalf("weighed: %+v", rd.Weighed)
	}
}

func TestAKindWithoutTheFieldWeighsOne(t *testing.T) {
	r := mustRubric(t, outcomesRubric)
	in := boxPass(t, now, outcomeBoxes, false)
	cloud, _ := pack.Parse([]byte(strings.Replace(cloudPack, "scopes:\n", "scopes:"+untieredScope, 1)), "cloud")
	engine, _ := in.Set.Pack("engine")
	set, _ := (&pack.Set{Packs: []*pack.Pack{cloud}}).With([]pack.Brought{{Source: "engine", Pack: engine}})
	in.Set = set
	rd := Read(r, in)[0]
	if w := rd.Weights; w == nil || w.Pass != 1 || w.Fail != 1 || w.Unknown != 1 {
		t.Fatalf("weights: %+v", rd.Weights)
	}
}

func TestAValueMeasureGradesEachSubject(t *testing.T) {
	r := mustRubric(t, outcomesRubric)
	rd := Read(r, outcomesInput(t, now, outcomeBoxes, f(3)))[1]
	// db at 0.5 earns 1, cache at 5.5 earns 0.5, queue has no number.
	if !rd.Known || rd.Value != 50 {
		t.Fatalf("got %+v, want (1 + 0.5 + 0) / 3 = 50%%", rd)
	}
	if rd.Evidence() != 66.67 {
		t.Fatalf("evidence %v, want 2 of 3 read", rd.Evidence())
	}
	if len(rd.Failing) != 1 || rd.Failing[0].Key != "cache" || len(rd.Unread) != 1 || rd.Unread[0].Key != "queue" {
		t.Fatalf("failing %v, unread %v", rd.Failing, rd.Unread)
	}
	none := Read(r, outcomesInput(t, now, []box{{key: "dev", env: "development", errors: f(1)}}, f(3)))[1]
	if !none.Empty || none.Known {
		t.Fatalf("no subject in scope should be empty: %+v", none)
	}
}

func TestExcludedScoresEarnedOverRead(t *testing.T) {
	r := mustRubric(t, outcomesRubric)
	s := Scored(r, outcomesInput(t, now, outcomeBoxes, f(3)))
	// weighted-across: 50% in 50..100 earns 0 of 20. errors: 50% earns 10
	// of 20. lead-time: 3 days in 14..1 earns 30 x 11/13. unbuilt: not
	// read. Earned over read (70), scaled to 100.
	lead := round(30.0 * 11 / 13)
	want := round((0 + 10 + lead) / 70 * 100)
	if s.Total != want {
		t.Fatalf("total %v, want %v", s.Total, want)
	}
	if s.Read != 70 || s.Applicable != 100 || s.Evidence != 70 {
		t.Fatalf("read %v of %v, evidence %v", s.Read, s.Applicable, s.Evidence)
	}
	if c := criterion(s, "unbuilt"); c.State != Unknown || c.Points != 0 {
		t.Fatalf("unbuilt: %+v", c)
	}
	if s.Categories[1].Flagged != true || s.Categories[0].Flagged {
		t.Fatalf("flags: %+v", s.Categories)
	}
	if !s.Provisional || len(s.ProvisionalWhy) != 1 || !strings.Contains(s.ProvisionalWhy[0], "evidence") {
		t.Fatalf("provisional %v %v", s.Provisional, s.ProvisionalWhy)
	}
}

func TestNotApplicableIsOutOfTheScoreAndTheEvidence(t *testing.T) {
	r := mustRubric(t, outcomesRubric)
	// Nothing in production: both built criteria apply to nothing.
	s := Scored(r, outcomesInput(t, now, []box{{key: "dev", env: "development", tier: "Low", errors: f(1), engine: yes()}}, f(1)))
	if c := criterion(s, "weighted-across"); c.State != NotApplicable || c.Lost != 0 {
		t.Fatalf("weighted-across: %+v", c)
	}
	if s.Applicable != 60 || s.Read != 30 || s.Evidence != 50 || s.Total != 100 {
		t.Fatalf("applicable %v, read %v, evidence %v, total %v", s.Applicable, s.Read, s.Evidence, s.Total)
	}
	if s.Categories[0].Flagged {
		t.Fatal("a category nothing applies to is not flagged")
	}
}

func TestCountedRubricsScoreAsBefore(t *testing.T) {
	// The same rubric, counting what is unread: unknown earns nothing out
	// of max, and an empty measure reads unknown, as before.
	r := mustRubric(t, strings.Replace(outcomesRubric, "unread: excluded\n", "", 1))
	s := Scored(r, outcomesInput(t, now, outcomeBoxes, f(3)))
	lead := round(30.0 * 11 / 13)
	if s.Total != round(10+lead) || s.Unread != "" {
		t.Fatalf("total %v, want earned of max %v", s.Total, round(10+lead))
	}
	e := Scored(r, outcomesInput(t, now, []box{{key: "dev", env: "development", errors: f(1), engine: yes()}}, f(1)))
	if c := criterion(e, "weighted-across"); c.State != Unknown {
		t.Fatalf("an empty measure in a counted rubric is unknown: %s", c.State)
	}
}

func TestProvisionalWhileItsConditionCounts(t *testing.T) {
	r := mustRubric(t, strings.Replace(outcomesRubric, "  evidence_below: 80\n", "", 1))
	tiered := Scored(r, outcomesInput(t, now, outcomeBoxes, f(3)))
	if tiered.Provisional {
		t.Fatalf("every box has a tier: %v", tiered.ProvisionalWhy)
	}
	untiered := append(slices.Clone(outcomeBoxes), box{key: "new", env: "production", encrypted: true, engine: yes(), errors: f(1)})
	s := Scored(r, outcomesInput(t, now, untiered, f(3)))
	if !s.Provisional || !strings.Contains(s.ProvisionalWhy[0], "counts 1") {
		t.Fatalf("one box has no tier: %v %v", s.Provisional, s.ProvisionalWhy)
	}
}

func TestTwoActionLists(t *testing.T) {
	r := mustRubric(t, outcomesRubric)
	d := Today(r, outcomesInput(t, now, outcomeBoxes, f(3)), nil)
	var fix []string
	for _, a := range d.Actions.Actions {
		if a.Kind != FixAction {
			t.Errorf("%s in the fix list is %s", a.Criterion, a.Kind)
		}
		fix = append(fix, a.Criterion)
	}
	if !slices.Equal(fix, []string{"weighted-across", "errors", "lead-time"}) {
		t.Fatalf("fix: %v", fix)
	}
	if len(d.Actions.Measure) != 1 {
		t.Fatalf("measure: %+v", d.Actions.Measure)
	}
	m := d.Actions.Measure[0]
	if m.Criterion != "unbuilt" || m.Kind != MeasureAction || m.EvidenceGain != 30 {
		t.Fatalf("measure: %+v", m)
	}
	if d.Actions.Top == nil || slices.Contains(d.Actions.Top.Criteria, "unbuilt") {
		t.Fatalf("top is the fix list's: %+v", d.Actions.Top)
	}
}

func TestMovesOfRecordAndFirstReading(t *testing.T) {
	r := mustRubric(t, outcomesRubric)
	day1 := now.AddDate(0, 0, -1)
	before := Scored(r, outcomesInput(t, day1, outcomeBoxes, nil))
	// The cache's tier is recorded as Critical, and the lead time is read
	// for the first time.
	bs := slices.Clone(outcomeBoxes)
	bs[1].tier = "Critical"
	d := Today(r, outcomesInput(t, now, bs, f(3)), &before)
	across := moved(t, d.Diff, "weighted-across")
	if across.Cause != ByRecord || len(across.Reweighed) != 1 || across.Reweighed[0].Key != "cache" || len(across.Worse)+len(across.Better) != 0 {
		t.Fatalf("weighted-across: %+v", across)
	}
	if lead := moved(t, d.Diff, "lead-time"); lead.Cause != ByEvidence {
		t.Fatalf("a first reading is evidence: %+v", lead)
	}
	// A subject that now fails beside a weight that moved is the estate's.
	bs[0].encrypted = false
	mixed := moved(t, Today(r, outcomesInput(t, now, bs, f(3)), &before).Diff, "weighted-across")
	if mixed.Cause != ByEstate || len(mixed.Reweighed) != 1 || !strings.Contains(mixed.Why, "weighed anew") {
		t.Fatalf("mixed: %+v", mixed)
	}
}

func TestExcludedAggregateWeighsReadShares(t *testing.T) {
	agg := `
rubric: whole
title: Whole
version: 1
better: higher
max: 100
subject: { kind: organization, key: acme }
unread: excluded
provisional: { evidence_below: 80 }
parts:
  - { rubric: outcomes, weight: 60 }
  - { rubric: other, weight: 40 }
changes:
  - { version: 1, date: 2026-12-01, what: The first version. }
`
	other := strings.NewReplacer("rubric: outcomes", "rubric: other", "title: Outcomes", "title: Other").Replace(outcomesRubric)
	rs := folder(t, agg, outcomesRubric, other)
	b, err := Bind(rs[:2], rs)
	if err != nil {
		t.Fatal(err)
	}
	var whole *Rubric
	for _, r := range b {
		if r.ID == "whole" {
			whole = r
		}
	}
	in := outcomesInput(t, now, outcomeBoxes, f(3))
	s := Scored(whole, in)
	part := Scored(mustRubric(t, outcomesRubric), in)
	es, rs2 := part.Earned/part.Applicable, part.Read/part.Applicable
	// other is not scored: it reads nothing, so it is out of the score
	// and lowers the evidence.
	want := round(60 * es / (60 * rs2) * 100)
	if s.Total != want {
		t.Fatalf("total %v, want %v", s.Total, want)
	}
	if wantEv := round(60 * rs2 * 100 / 100); s.Evidence != wantEv {
		t.Fatalf("evidence %v, want %v", s.Evidence, wantEv)
	}
	if !s.Provisional || !s.Categories[0].Part.Provisional {
		t.Fatalf("provisional: %v, part %v", s.Provisional, s.Categories[0].Part.Provisional)
	}
	if total, ev := Weigh(whole, map[string]float64{"outcomes": 80, "other": 50}, map[string]float64{"outcomes": 50}); total != round((60*0.4+40*0.5)/(60*0.5+40)*100) || ev != round((30+40.0)) {
		t.Fatalf("weigh: %v %v", total, ev)
	}
}

func TestFixturesHoldTheFiveCases(t *testing.T) {
	r := mustRubric(t, outcomesRubric)
	good := mustFixtures(t, outcomesFixtures)
	if problems := Check(r, good); len(problems) > 0 {
		t.Fatalf("problems: %v", problems)
	}
	bad := mustFixtures(t, strings.Replace(outcomesFixtures, "    nodata: { unknown: 3 }\n    na: {}", "    nodata: {}", 1))
	got := strings.Join(Check(r, bad), "\n")
	for _, want := range []string{"weighted-across has no na case", "weighted-across's nodata case is not_applicable: a no-data case covers"} {
		if !strings.Contains(got, want) {
			t.Errorf("problems lack %q:\n%s", want, got)
		}
	}
	wrong := mustFixtures(t, strings.Replace(outcomesFixtures, "total: 100", "total: 90", 1))
	if got := strings.Join(Check(r, wrong), "\n"); !strings.Contains(got, "gives a total of 90, and the rubric scores 100") {
		t.Fatalf("problems: %s", got)
	}
}

const outcomesFixtures = `
criteria:
  weighted-across:
    fail:
      subjects:
        - { state: pass, field: Critical }
        - { state: fail, field: "" }
        - { state: fail }
    pass: { subjects: [{ state: pass, field: Critical }, { state: pass, field: Low }] }
    nodata: { unknown: 3 }
    na: {}
    unread: {}
  errors:
    fail: { subjects: [{ value: 0.5 }, { value: 10 }] }
    pass: { subjects: [{ value: 1, weight: 4 }, { value: 0.2 }] }
    nodata: { subjects: [{}, {}] }
    na: {}
    unread: {}
  lead-time:
    fail: { value: 9 }
    pass: { value: 1 }
    nodata: {}
    unread: {}
  unbuilt:
    fail: { pass: 1, fail: 1 }
    pass: { pass: 3 }
    nodata: { unknown: 1 }
    na: {}
    unread: {}
scores:
  - name: everything met and read
    total: 100
    evidence: 100
    provisional: false
    fix: []
    measure: []
  - name: the pack is not installed and a resource has no tier
    criteria: { unbuilt: unread }
    when: 1
    total: 100
    evidence: 70
    provisional: true
    measure: [unbuilt]
  - name: the built category applies to nothing
    criteria: { weighted-across: na, errors: na, lead-time: fail }
    total: 69.23
    evidence: 100
    fix: [lead-time]
`

func TestReferLeavesAPackNotInstalledToAnExcludingRubric(t *testing.T) {
	set := outcomesInput(t, now, outcomeBoxes, f(3)).Set
	if problems := Refer(mustRubric(t, outcomesRubric), set); len(problems) > 0 {
		t.Fatalf("an excluding rubric reads a pack not installed as not read: %v", problems)
	}
	counted := mustRubric(t, strings.Replace(outcomesRubric, "unread: excluded\n", "", 1))
	got := strings.Join(Refer(counted, set), "\n")
	if !strings.Contains(got, "names pack absent, which the set does not judge") {
		t.Fatalf("a counting rubric refuses it: %s", got)
	}
	typo := mustRubric(t, strings.Replace(outcomesRubric, "scope: production }\n            credit", "scope: prod }\n            credit", 1))
	if got := strings.Join(Refer(typo, set), "\n"); !strings.Contains(got, "names scope prod, which pack cloud does not have") {
		t.Fatalf("a scope written wrong is refused: %s", got)
	}
}
