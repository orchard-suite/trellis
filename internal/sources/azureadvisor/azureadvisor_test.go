package azureadvisor

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/orchard-suite/trellis/internal/azure"
	"github.com/orchard-suite/trellis/internal/estate"
	"github.com/orchard-suite/trellis/internal/judge"
	"github.com/orchard-suite/trellis/internal/pack"
	"github.com/orchard-suite/trellis/internal/sources"
	"github.com/orchard-suite/trellis/internal/sources/passthrough"
)

// fixture is testdata/advisor.json: what Resource Graph answers for a
// fictional estate.
type fixture struct {
	Recommendations []map[string]any `json:"recommendations"`
	Suppressions    []map[string]any `json:"suppressions"`
}

func load(t *testing.T) fixture {
	t.Helper()
	data, err := os.ReadFile("testdata/advisor.json")
	if err != nil {
		t.Fatal(err)
	}
	var f fixture
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

// advisorServer answers Resource Graph as Azure would for the fixture,
// recommendations over two pages, and keeps each query it was sent.
func advisorServer(f fixture, queries *[]string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Query   string         `json:"query"`
			Options map[string]any `json:"options"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		*queries = append(*queries, body.Query)
		var rows []map[string]any
		skip := ""
		switch {
		case strings.Contains(body.Query, "microsoft.advisor/recommendations"):
			half := len(f.Recommendations) / 2
			rows, skip = f.Recommendations[:half], "page2"
			if body.Options["$skipToken"] == "page2" {
				rows, skip = f.Recommendations[half:], ""
			}
		case strings.Contains(body.Query, "microsoft.advisor/suppressions"):
			rows = f.Suppressions
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": rows, "$skipToken": skip})
	}))
}

func settings(t *testing.T, doc string) (passthrough.Settings, []string) {
	t.Helper()
	var c Config
	if err := yaml.Unmarshal([]byte(doc), &c); err != nil {
		t.Fatal(err)
	}
	s, cats, err := c.Settings("azure_advisor")
	if err != nil {
		t.Fatal(err)
	}
	return s, cats
}

const (
	sub     = "/subscriptions/00000000-0000-0000-0000-000000000001"
	stweb   = sub + "/resourcegroups/rg-web/providers/microsoft.storage/storageaccounts/stweb"
	vm      = sub + "/resourcegroups/rg-app/providers/microsoft.compute/virtualmachines/vm-app"
	vault   = sub + "/resourcegroups/rg-app/providers/microsoft.keyvault/vaults/kv-app"
	sqlData = sub + "/resourcegroups/rg-data/providers/microsoft.sql/servers/sql-data"
	quiet   = sub + "/resourcegroups/rg-web/providers/microsoft.web/sites/app-quiet"

	zones     = "advisor.aaaaaaaa-0000-0000-0000-000000000001"
	snapshots = "advisor.aaaaaaaa-0000-0000-0000-000000000002"
	resize    = "advisor.aaaaaaaa-0000-0000-0000-000000000003"
	health    = "advisor.aaaaaaaa-0000-0000-0000-000000000004"
)

// TestAdvisorPassesThrough reads the fixture as the board would and judges
// it: every verdict is Advisor's, and every postponement is weighed as a
// waiver.
func TestAdvisorPassesThrough(t *testing.T) {
	var queries []string
	srv := advisorServer(load(t), &queries)
	defer srv.Close()
	api := azure.NewManagement(srv.URL, func(context.Context) (string, error) { return "tok", nil }, srv.Client())
	s, cats := settings(t, `
management_groups: [mg-example]
tiers: [baseline, hardened]
tuning:
  default: { tier: baseline }
  categories:
    Cost: { severity: low }
  rules:
    aaaaaaaa-0000-0000-0000-000000000003: { severity: critical, tier: hardened }
`)
	src := New(api, azure.Scope{ManagementGroups: []string{"mg-example"}}, s, cats, slog.New(slog.NewTextHandler(io.Discard, nil)))

	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	e := estate.New(now)
	e.Writer("orrery").Subject("azure_resource", quiet, "app-quiet")
	if err := src.Collect(context.Background(), e.Writer("azure_advisor")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(queries[0], "in~ ('Cost', 'HighAvailability', 'OperationalExcellence', 'Performance')") {
		t.Errorf("Security is read through Defender, never here: %s", queries[0])
	}

	packs := src.Packs()
	if len(packs) != 1 {
		t.Fatalf("packs: %d", len(packs))
	}
	p := packs[0]
	rules := map[string]*pack.Rule{}
	for _, r := range p.Rules {
		rules[r.ID] = r
	}
	if len(rules) != 4 {
		t.Fatalf("one rule per recommendation type: %v", p.Rules)
	}
	if r := rules[zones]; r.Title != "Use zone redundant storage" || r.Fix != "Move the account to zone redundant storage." || r.Severity != estate.High || r.Tier != "baseline" || r.Pillar != "platform/operations" || len(r.Controls) != 1 || r.Controls[0] != "waf:Reliability" {
		t.Errorf("the impact is the severity, the category the pillar and the framework: %+v", r)
	}
	if r := rules[snapshots]; r.Severity != estate.Low || r.Pillar != "platform/cost" || r.Controls[0] != "waf:CostOptimization" {
		t.Errorf("a category's tuning lays over the impact: %+v", r)
	}
	if r := rules[resize]; r.Severity != estate.Critical || r.Tier != "hardened" || !strings.Contains(r.Fix, "Azure Advisor") {
		t.Errorf("a recommendation type's own tuning wins: %+v", r)
	}
	if p.ID != "azure-advisor" || p.Family != "platform" || p.Source != "source azure_advisor" || len(p.Version) != 12 {
		t.Errorf("pack: %+v", p)
	}

	set, refused := (&pack.Set{}).With([]pack.Brought{{Source: "azure_advisor", Pack: p}})
	if len(refused) != 0 {
		t.Fatal(refused)
	}
	e.Carry(nil, nil, func(string) time.Duration { return time.Hour })
	ev := judge.Evaluate(e, set, judge.Options{Stage: pack.Board, Params: judge.Merge(set)})
	finding := func(rule, subject string) (judge.Finding, bool) {
		for _, f := range ev.Findings {
			if f.Rule == rule && f.Subject == subject {
				return f, true
			}
		}
		return judge.Finding{}, false
	}

	if f, ok := finding(zones, stweb); !ok || f.State != judge.Open || f.Detail != "Azure Advisor recommends: Use zone redundant storage" || f.Kind != "azure_resource" {
		t.Errorf("an active recommendation is an open finding on the resource: %+v", f)
	}
	if f, _ := finding(zones, stweb); len(f.Evidence) != 1 || f.Evidence[0].Got != "New" || !strings.Contains(f.Evidence[0].Query, "== '"+stweb+"'") {
		t.Errorf("the evidence is the query that shows Advisor's verdict: %+v", f.Evidence)
	}
	if _, ok := finding(snapshots, stweb); ok {
		t.Error("a recommendation Advisor verified done has no finding")
	}
	if f, ok := finding(zones, vm); !ok || f.State != judge.Open || !strings.Contains(f.Detail, "postponed") {
		t.Errorf("a postponement records no owner, so its finding stays open: %+v", f)
	}
	if f, ok := finding(resize, vm); !ok || f.State != judge.Open || !strings.Contains(f.Detail, "dismissed") {
		t.Errorf("a dismissal stays open: %+v", f)
	}
	if f, ok := finding(health, sub); !ok || f.State != judge.Open {
		t.Errorf("a recommendation on a subscription lands on the subscription's subject: %+v", f)
	}
	if f, ok := finding(zones, vault); !ok || f.State != judge.Open || f.Waiver != nil || f.Detail != "Azure Advisor recommends: Use zone redundant storage" {
		t.Errorf("one active recommendation outweighs a postponed one of the same type: %+v", f)
	}

	shown := map[string]judge.WaiverView{}
	for _, w := range ev.Waivers {
		shown[w.Rule+" "+w.Subject] = w
	}
	if w, ok := shown[zones+" "+vm]; !ok || w.Status != judge.WaiverRejected || w.From != "azure_advisor" || w.Reason != "Postponed in Azure Advisor" || !w.ExpiresAt.Equal(time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)) || !strings.HasSuffix(w.ID, "/suppressions/later") {
		t.Errorf("the board shows the postponement, until its end, and why it does not count: %+v", w)
	}
	if w, ok := shown[resize+" "+vm]; !ok || !w.ExpiresAt.IsZero() || w.Reason != "Dismissed in Azure Advisor" {
		t.Errorf("a dismissal never ends: %+v", w)
	}
	if _, ok := shown[zones+" "+vault]; ok {
		t.Error("a postponement under an active recommendation makes no waiver")
	}

	for _, sv := range ev.Subjects {
		switch sv.Key {
		case sqlData:
			if len(sv.Unchecked) != 1 || sv.Unchecked[0].Rule != snapshots || !strings.Contains(sv.Unchecked[0].Reason, "not verified") {
				t.Errorf("a recommendation a person marked done is no data until Advisor verifies it: %+v", sv.Unchecked)
			}
		case quiet:
			if !sv.Outside {
				t.Errorf("a resource Advisor does not judge is outside every rule: %+v", sv)
			}
		}
	}
}

// TestNoRecommendationBringsNoPack reads an estate Advisor has nothing to
// say about: no pack, and every resource outside.
func TestNoRecommendationBringsNoPack(t *testing.T) {
	var queries []string
	srv := advisorServer(fixture{Recommendations: []map[string]any{}}, &queries)
	defer srv.Close()
	api := azure.NewManagement(srv.URL, func(context.Context) (string, error) { return "tok", nil }, srv.Client())
	s, cats := settings(t, `{}`)
	src := New(api, azure.Scope{}, s, cats, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := src.Collect(context.Background(), estate.New(time.Now()).Writer("azure_advisor")); err != nil {
		t.Fatal(err)
	}
	if len(src.Packs()) != 0 {
		t.Errorf("a pack with no rules: %+v", src.Packs())
	}
}

func TestTheSourceBuildsFromItsSettings(t *testing.T) {
	t.Setenv("AZURE_TENANT_ID", "t")
	t.Setenv("AZURE_CLIENT_ID", "c")
	t.Setenv("AZURE_FEDERATED_TOKEN_FILE", "/dev/null")
	doc := `
type: azure_advisor
name: advisor
max_age: 48h
management_groups: [mg-example]
tiers: [baseline]
tuning: { default: { tier: baseline } }
`
	var node yaml.Node
	if err := yaml.Unmarshal([]byte(doc), &node); err != nil {
		t.Fatal(err)
	}
	n, err := sources.Build(node.Content[0], sources.Env{Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	src := n.Source.(*Source)
	if src.settings.Source != "advisor" || src.settings.Kind != "azure_resource" || src.settings.Fact != "azure_advisor" || n.MaxAge != 48*time.Hour || len(src.categories) != 4 {
		t.Errorf("settings: %+v", src.settings)
	}
	if _, ok := n.Source.(sources.Brings); !ok {
		t.Error("the source does not bring its pack")
	}
	for name, bad := range map[string]string{
		"both scopes":      doc + "subscriptions: [s]\n",
		"no default tier":  strings.Replace(doc, "tuning: { default: { tier: baseline } }", "tuning: {}", 1),
		"unknown tier":     strings.Replace(doc, "tier: baseline }", "tier: gold }", 1),
		"bad severity":     strings.Replace(doc, "{ tier: baseline } }", "{ tier: baseline, severity: dire } }", 1),
		"bad category":     doc + "categories: [\"Cost') or 1==1 //\"]\n",
		"unknown settings": doc + "colour: blue\n",
	} {
		var node yaml.Node
		if err := yaml.Unmarshal([]byte(bad), &node); err != nil {
			t.Fatal(name, err)
		}
		if _, err := sources.Build(node.Content[0], sources.Env{}); err == nil {
			t.Errorf("%s: built", name)
		}
	}
}

// TestADeletedResourceHasNoFinding reads a recommendation Advisor still
// holds on a resource Resource Graph no longer lists: it judges nothing,
// and a type raised only on deleted resources is no rule.
func TestADeletedResourceHasNoFinding(t *testing.T) {
	rec := func(id, typ, resource string, gone bool) map[string]any {
		return map[string]any{"id": id, "name": id, "recommendation": typ, "resource": resource, "category": "HighAvailability", "impact": "High", "problem": "Fix it", "status": "New", "gone": map[bool]int{true: 1, false: 0}[gone]}
	}
	f := fixture{Recommendations: []map[string]any{
		rec(stweb+"/providers/microsoft.advisor/recommendations/r1", zones[len("advisor."):], stweb, false),
		rec(vm+"/providers/microsoft.advisor/recommendations/r2", zones[len("advisor."):], vm, true),
		rec(vm+"/providers/microsoft.advisor/recommendations/r3", resize[len("advisor."):], vm, true),
	}}
	var queries []string
	srv := advisorServer(f, &queries)
	defer srv.Close()
	api := azure.NewManagement(srv.URL, func(context.Context) (string, error) { return "tok", nil }, srv.Client())
	s, cats := settings(t, `{}`)
	src := New(api, azure.Scope{}, s, cats, slog.New(slog.NewTextHandler(io.Discard, nil)))
	e := estate.New(time.Now())
	if err := src.Collect(context.Background(), e.Writer("azure_advisor")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(queries[0], "join kind=leftouter (resources") || !strings.Contains(queries[0], "union (resourcecontainers") || !strings.Contains(queries[0], "gone = isempty(") {
		t.Errorf("the query does not ask whether each resource still exists: %s", queries[0])
	}
	p := src.Packs()[0]
	if len(p.Rules) != 1 || p.Rules[0].ID != zones {
		t.Errorf("a type raised only on a deleted resource is a rule: %v", p.Rules)
	}
	set, _ := (&pack.Set{}).With([]pack.Brought{{Source: "azure_advisor", Pack: p}})
	e.Carry(nil, nil, func(string) time.Duration { return time.Hour })
	ev := judge.Evaluate(e, set, judge.Options{Stage: pack.Board, Params: judge.Merge(set)})
	if len(ev.Findings) != 1 || ev.Findings[0].Subject != stweb {
		t.Errorf("only the resource that exists has a finding: %+v", ev.Findings)
	}
}
