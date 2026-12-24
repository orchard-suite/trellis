package rubric

import (
	"strings"
	"testing"

	"github.com/orchard-suite/trellis/internal/estate"
	"github.com/orchard-suite/trellis/internal/judge"
	"github.com/orchard-suite/trellis/internal/pack"
)

// cloudPack is an estate's own pack over cloud resources: production is
// its scope, and its encryption rule skips a resource that holds no data.
const cloudPack = `
pack: cloud
title: Cloud
version: 1.0.0
family: platform
scopes:
  production: 'res.env == "production"'
rules:
  - id: cloud.owner
    title: No owner tag
    aim: Carries an owner tag
    kind: cloud_resource
    severity: medium
    standard: s
    pillar: platform/catalog
    needs: { res.owner: the tags were not read }
    check: res.owner != ""
    detail: '"no owner"'
    fix: Tag it.
  - id: cloud.encrypted
    title: Not encrypted
    aim: Encrypted at rest
    kind: cloud_resource
    severity: high
    standard: s
    pillar: platform/security
    skip: [{ if: '!res.data', because: it holds no data }]
    check: res.encrypted
    detail: '"not encrypted"'
    fix: Encrypt it.
`

// enginePack is a pack a source brings: the engine's verdict, passed
// through.
const enginePack = `
pack: engine
title: Engine
version: 1.0.0
family: platform
rules:
  - id: engine.verdict
    title: The engine fails it
    aim: The engine passes it
    kind: cloud_resource
    severity: medium
    standard: s
    pillar: platform/reliability
    needs: { engine.ok: the engine did not read it }
    check: engine.ok
    detail: '"the engine fails it"'
    fix: Do what the engine says.
`

const subjectsRubric = `
rubric: built-right
title: Built right
version: 1
better: higher
max: 10
subject: { kind: organization, key: acme }
categories:
  - id: build
    title: Build
    weight: 10
    criteria:
      - id: built-right
        title: Production resources pass everything
        why: A production resource counts only when nothing anywhere fails on it.
        points: 10
        measure: { subjects: { kind: cloud_resource, in: { pack: cloud, scope: production } } }
        bands:
          met: { min: 100 }
        action: Fix every finding on each production resource.
        effort: L
changes:
  - { version: 1, date: 2026-11-01, what: The first version. }
`

// resource is one cloud resource; a nil engine is one the engine did not
// read.
type resource struct {
	key       string
	env       string
	owner     string
	data      bool
	encrypted bool
	engine    *bool
}

func yes() *bool { v := true; return &v }
func no() *bool  { v := false; return &v }

// subjectsPass judges the resources with the estate's pack and the pack a
// source brought, as a board pass does.
func subjectsPass(t *testing.T, rs []resource) Input {
	t.Helper()
	e := estate.New(now)
	w := e.Writer("cloud")
	en := e.Writer("engine")
	for _, r := range rs {
		_ = w.Subject("cloud_resource", r.key, r.key).Set("res", map[string]any{"env": r.env, "owner": r.owner, "data": r.data, "encrypted": r.encrypted})
		h := en.Subject("cloud_resource", r.key, r.key)
		if r.engine != nil {
			_ = h.Set("engine", map[string]any{"ok": *r.engine})
		} else {
			h.Miss("engine.ok", "the engine did not answer")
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
	return Input{At: now, Estate: e, Evaluation: &ev, Set: set}
}

func readSubjects(t *testing.T, rs []resource) Reading {
	t.Helper()
	return Read(mustRubric(t, subjectsRubric), subjectsPass(t, rs))[0]
}

func good(key string) resource {
	return resource{key: key, env: "production", owner: "team-a", data: true, encrypted: true, engine: yes()}
}

func TestSubjectsAllPass(t *testing.T) {
	got := readSubjects(t, []resource{good("db"), good("web")})
	if !got.Known || got.Value != 100 || got.Pass != 2 || got.Fail+got.Unknown != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestSubjectsOneFailInAnotherPack(t *testing.T) {
	bad := good("web")
	bad.encrypted = false
	got := readSubjects(t, []resource{good("db"), bad})
	if !got.Known || got.Value != 50 || got.Fail != 1 {
		t.Fatalf("%+v", got)
	}
	if len(got.Failing) != 1 || got.Failing[0] != (Thing{Kind: "cloud_resource", Key: "web"}) {
		t.Fatalf("failing %v", got.Failing)
	}
	if strings.Join(got.Rules, ",") != "cloud.encrypted" || got.Findings != 1 {
		t.Fatalf("rules %v, findings %d", got.Rules, got.Findings)
	}
}

func TestSubjectsNoDataInABroughtPackDoesNotPass(t *testing.T) {
	unread := good("web")
	unread.engine = nil
	failed := good("api")
	failed.engine = no()
	got := readSubjects(t, []resource{good("db"), unread, failed})
	if !got.Known || got.Pass != 1 || got.Fail != 1 || got.Unknown != 1 || got.Value != 33.33 {
		t.Fatalf("%+v", got)
	}
	if len(got.Unread) != 1 || got.Unread[0].Key != "web" || got.Evidence() != 66.67 {
		t.Fatalf("unread %v, evidence %v", got.Unread, got.Evidence())
	}
	if strings.Join(got.Rules, ",") != "engine.verdict" {
		t.Fatalf("rules %v", got.Rules)
	}
}

func TestSubjectsSkippedRuleDoesNotCount(t *testing.T) {
	cache := good("cache")
	cache.data, cache.encrypted = false, false
	got := readSubjects(t, []resource{cache})
	if !got.Known || got.Value != 100 || got.Pass != 1 {
		t.Fatalf("%+v", got)
	}
}

func TestSubjectsScopeLeavesOthersOut(t *testing.T) {
	test := good("scratch")
	test.env, test.owner = "test", ""
	got := readSubjects(t, []resource{good("db"), test})
	if !got.Known || got.Value != 100 || got.Pass != 1 || got.Fail != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestSubjectsNoneInScopeIsUnknown(t *testing.T) {
	test := good("scratch")
	test.env = "test"
	got := readSubjects(t, []resource{test})
	if got.Known || !strings.Contains(got.Reason, "production scope") {
		t.Fatalf("%+v", got)
	}
	s := Settle(mustRubric(t, subjectsRubric), []Reading{got}, now)
	if s.Criteria[0].State != Unknown || s.Evidence != 0 {
		t.Fatalf("%+v", s.Criteria[0])
	}
}

func TestSubjectsUnjudgedKindIsUnknown(t *testing.T) {
	r := mustRubric(t, strings.Replace(subjectsRubric, "kind: cloud_resource, in: { pack: cloud, scope: production }", "kind: database", 1))
	got := Read(r, subjectsPass(t, []resource{good("db")}))[0]
	if got.Known || !strings.Contains(got.Reason, "judges database subjects") {
		t.Fatalf("%+v", got)
	}
}

func TestSubjectsReferHoldsKindPackAndScope(t *testing.T) {
	set := subjectsPass(t, nil).Set
	if p := Refer(mustRubric(t, subjectsRubric), set); len(p) != 0 {
		t.Fatalf("%v", p)
	}
	wrong := mustRubric(t, strings.NewReplacer("kind: cloud_resource", "kind: database", "scope: production", "scope: live").Replace(subjectsRubric))
	p := strings.Join(Refer(wrong, set), "\n")
	for _, want := range []string{"reads database subjects", "scope live"} {
		if !strings.Contains(p, want) {
			t.Errorf("%q lacks %q", p, want)
		}
	}
	// Offline, what sources bring is unknown: the kind is left to the
	// install, never refused.
	problems, left := ReferOffline(wrong, set)
	if strings.Contains(strings.Join(problems, "\n"), "database") || len(left) != 1 {
		t.Fatalf("problems %v, left %v", problems, left)
	}
}

func TestSubjectsParseAndWords(t *testing.T) {
	if _, err := Parse([]byte(strings.Replace(subjectsRubric, "in: { pack: cloud, scope: production }", "in: { pack: cloud }", 1)), "x"); err == nil || !strings.Contains(err.Error(), "names a pack and one of its scopes") {
		t.Fatalf("%v", err)
	}
	if _, err := Parse([]byte(strings.Replace(subjectsRubric, "kind: cloud_resource, ", "", 1)), "x"); err == nil || !strings.Contains(err.Error(), "names the kind") {
		t.Fatalf("%v", err)
	}
	c := mustRubric(t, subjectsRubric).Criteria()[0]
	if w := c.Measure.Words(); !strings.Contains(w, "cloud_resource subjects in the cloud pack's production scope") {
		t.Fatal(w)
	}
	if c.Measure.Pack() != "cloud" || c.Measure.Unit() != "%" {
		t.Fatal(c.Measure.Pack(), c.Measure.Unit())
	}
}
