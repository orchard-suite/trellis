package aprl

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

// fixture is testdata/aprl.json: a small library, and what Resource Graph
// answers for a fictional estate.
type fixture struct {
	Library   Library                     `json:"library"`
	Inventory []map[string]any            `json:"inventory"`
	Found     map[string][]map[string]any `json:"found"`
	Failing   []string                    `json:"failing"`
}

func load(t *testing.T) fixture {
	t.Helper()
	data, err := os.ReadFile("testdata/aprl.json")
	if err != nil {
		t.Fatal(err)
	}
	var f fixture
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

// aprlServer answers Resource Graph as Azure would for the fixture: the
// inventory, and each recommendation's query by its guid, refusing the
// failing ones. It keeps each query it was sent.
func aprlServer(f fixture, queries *[]string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Query string `json:"query"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		*queries = append(*queries, body.Query)
		if strings.HasPrefix(body.Query, "resources\n| union resourcecontainers") {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": f.Inventory})
			return
		}
		for _, g := range f.Failing {
			if strings.Contains(body.Query, g) {
				http.Error(w, `{"error":{"code":"InvalidQuery"}}`, http.StatusBadRequest)
				return
			}
		}
		rows := []map[string]any{}
		for g, found := range f.Found {
			if strings.Contains(body.Query, g) {
				rows = found
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": rows})
	}))
}

const (
	sub   = "/subscriptions/00000000-0000-0000-0000-000000000001"
	stweb = sub + "/resourcegroups/rg-web/providers/microsoft.storage/storageaccounts/stweb"
	logs  = sub + "/resourcegroups/rg-logs/providers/microsoft.storage/storageaccounts/stlogs"
	vault = sub + "/resourcegroups/rg-app/providers/microsoft.keyvault/vaults/kv-app"

	redundant = "aprl.bbbbbbbb-0000-0000-0000-000000000001"
	purge     = "aprl.bbbbbbbb-0000-0000-0000-000000000002"
	zones     = "aprl.bbbbbbbb-0000-0000-0000-000000000003"
	alert     = "aprl.bbbbbbbb-0000-0000-0000-000000000004"
)

func settings(t *testing.T, doc string) passthrough.Settings {
	t.Helper()
	var c Config
	if err := yaml.Unmarshal([]byte(doc), &c); err != nil {
		t.Fatal(err)
	}
	s, err := c.Settings("azure_aprl")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// TestAPRLPassesThrough reads the fixture as the board would and judges
// it: a resource a query returns fails, every other of its type passes,
// and a query that fails is no data.
func TestAPRLPassesThrough(t *testing.T) {
	f := load(t)
	var queries []string
	srv := aprlServer(f, &queries)
	defer srv.Close()
	api := azure.NewManagement(srv.URL, func(context.Context) (string, error) { return "tok", nil }, srv.Client())
	s := settings(t, `
tiers: [baseline, hardened]
tuning:
  default: { tier: baseline }
  levels:
    Low: { tier: hardened }
  rules:
    bbbbbbbb-0000-0000-0000-000000000001: { severity: critical }
`)
	src := New(api, azure.Scope{}, s, f.Library, slog.New(slog.NewTextHandler(io.Discard, nil)))
	e := estate.New(time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC))
	if err := src.Collect(context.Background(), e.Writer("azure_aprl")); err != nil {
		t.Fatal(err)
	}
	if len(queries) != 4 {
		t.Errorf("the inventory and one query per type the estate has, none for the cluster it lacks: %d", len(queries))
	}
	for _, q := range queries[1:] {
		if !strings.HasSuffix(q, "by trellisResource\n| order by trellisResource asc") {
			t.Errorf("a library query is read one row per resource, in order: %s", q)
		}
	}

	p := src.Packs()[0]
	rules := map[string]*pack.Rule{}
	for _, r := range p.Rules {
		rules[r.ID] = r
	}
	if len(rules) != 3 || rules[zones] != nil {
		t.Fatalf("a rule per recommendation over a type the estate has: %v", p.Rules)
	}
	if r := rules[redundant]; r.Severity != estate.Critical || r.Tier != "baseline" || r.Pillar != "platform/operations" || strings.Join(r.Controls, ",") != "aprl:HighAvailability,waf:Reliability" || r.Fix != "Redundancy keeps data through a zone's failure. See https://learn.example.test/storage-redundancy." {
		t.Errorf("a recommendation's own tuning, the resiliency pillar, and the library's words: %+v", r)
	}
	if r := rules[alert]; r.Severity != estate.Low || r.Tier != "hardened" || r.Fix != "Hear of Azure's incidents." {
		t.Errorf("the impact is the severity, and a level's tuning its tier: %+v", r)
	}
	if p.ID != "azure-aprl" || p.Source != "source azure_aprl" || len(p.Version) != 12 {
		t.Errorf("pack: %+v", p)
	}

	set, refused := (&pack.Set{}).With([]pack.Brought{{Source: "azure_aprl", Pack: p}})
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
	if f, ok := finding(redundant, stweb); !ok || f.State != judge.Open || f.Detail != "The Azure Proactive Resiliency Library finds it does not meet this: sku: Standard_LRS" || len(f.Evidence) != 1 || !strings.HasSuffix(f.Evidence[0].Query, "| where tolower(tostring(id)) == '"+stweb+"'") {
		t.Errorf("a resource the query returns is an open finding: %+v", f)
	}
	if _, ok := finding(redundant, logs); ok {
		t.Error("a resource of the type the query does not return passes")
	}
	if f, ok := finding(alert, sub); !ok || f.Detail != "The Azure Proactive Resiliency Library finds it does not meet this" {
		t.Errorf("a subscription a query returns by its bare id lands on the subscription: %+v", f)
	}
	for _, sv := range ev.Subjects {
		if sv.Key == vault && (len(sv.Unchecked) != 1 || sv.Unchecked[0].Rule != purge || !strings.HasPrefix(sv.Unchecked[0].Reason, "The library's query could not run")) {
			t.Errorf("a query that fails is no data, never a pass: %+v", sv.Unchecked)
		}
	}
}

// TestEveryQueryFailingFailsTheRead reads an estate where every query is
// refused: the board carries the last reading instead.
func TestEveryQueryFailingFailsTheRead(t *testing.T) {
	f := load(t)
	for _, r := range f.Library.Recommendations {
		f.Failing = append(f.Failing, r.GUID)
	}
	var queries []string
	srv := aprlServer(f, &queries)
	defer srv.Close()
	api := azure.NewManagement(srv.URL, func(context.Context) (string, error) { return "tok", nil }, srv.Client())
	src := New(api, azure.Scope{}, settings(t, `{}`), f.Library, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := src.Collect(context.Background(), estate.New(time.Now()).Writer("azure_aprl")); err == nil {
		t.Error("the read passed with every query refused")
	}
}

// TestTheCarriedLibraryIsPinned holds the library the source carries: one
// commit, and every recommendation whole, with nothing Advisor judges.
func TestTheCarriedLibraryIsPinned(t *testing.T) {
	lib, err := Carried()
	if err != nil {
		t.Fatal(err)
	}
	if lib.Upstream != Upstream || lib.License != "MIT" || len(lib.Recommendations) < 50 {
		t.Errorf("library: %s %s %d", lib.Upstream, lib.License, len(lib.Recommendations))
	}
	for _, r := range lib.Recommendations {
		if !strings.HasPrefix(r.Type, "microsoft.") || strings.Contains(r.Query, "under-development") {
			t.Errorf("a recommendation the source cannot run: %s %s", r.GUID, r.Type)
		}
	}
}

func TestTheSourceBuildsFromItsSettings(t *testing.T) {
	t.Setenv("AZURE_TENANT_ID", "t")
	t.Setenv("AZURE_CLIENT_ID", "c")
	t.Setenv("AZURE_FEDERATED_TOKEN_FILE", "/dev/null")
	doc := `
type: azure_aprl
management_groups: [mg-example]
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
	if src.settings.Fact != "azure_aprl" || src.settings.Pillar != "platform/operations" || len(src.lib.Recommendations) == 0 {
		t.Errorf("settings: %+v", src.settings)
	}
	if _, ok := n.Source.(sources.Brings); !ok {
		t.Error("the source does not bring its pack")
	}
	for name, bad := range map[string]string{
		"both scopes":      doc + "subscriptions: [s]\n",
		"unknown settings": doc + "colour: blue\n",
	} {
		var node yaml.Node
		if err := yaml.Unmarshal([]byte(bad), &node); err != nil {
			t.Fatal(err)
		}
		if _, err := sources.Build(node.Content[0], sources.Env{}); err == nil {
			t.Errorf("%s: built", name)
		}
	}
}
