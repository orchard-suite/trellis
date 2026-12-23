package azuredefender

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
)

// fixture is testdata/defender.json: what Resource Graph answers for a
// fictional estate.
type fixture struct {
	Assessments []map[string]any `json:"assessments"`
	States      []map[string]any `json:"states"`
	Exemptions  []map[string]any `json:"exemptions"`
}

func load(t *testing.T) fixture {
	t.Helper()
	data, err := os.ReadFile("testdata/defender.json")
	if err != nil {
		t.Fatal(err)
	}
	var f fixture
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

// defenderServer answers Resource Graph as Azure would for the fixture,
// and keeps each query it was sent.
func defenderServer(f fixture, queries *[]string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Query string `json:"query"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		*queries = append(*queries, body.Query)
		var rows []map[string]any
		switch {
		case strings.Contains(body.Query, "microsoft.security/assessments"):
			rows = f.Assessments
		case strings.Contains(body.Query, "policystates"):
			rows = f.States
		case strings.Contains(body.Query, "policyexemptions"):
			rows = f.Exemptions
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": rows})
	}))
}

func settings(t *testing.T, doc string) Settings {
	t.Helper()
	var c Config
	if err := yaml.Unmarshal([]byte(doc), &c); err != nil {
		t.Fatal(err)
	}
	s, err := c.Settings("azure_defender")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

const (
	sub     = "/subscriptions/00000000-0000-0000-0000-000000000001"
	stweb   = sub + "/resourcegroups/rg-web/providers/microsoft.storage/storageaccounts/stweb"
	vm      = sub + "/resourcegroups/rg-app/providers/microsoft.compute/virtualmachines/vm-app"
	vault   = sub + "/resourcegroups/rg-app/providers/microsoft.keyvault/vaults/kv-app"
	sqlData = sub + "/resourcegroups/rg-data/providers/microsoft.sql/servers/sql-data"
	aks     = sub + "/resourcegroups/rg-app/providers/microsoft.containerservice/managedclusters/aks-app"

	network  = "defender.11111111-aaaa-0000-0000-000000000001"
	endpoint = "defender.11111111-aaaa-0000-0000-000000000002"
	patched  = "defender.11111111-aaaa-0000-0000-000000000003"
)

// TestDefenderPassesThrough reads the fixture as the board would and
// judges it: every verdict is Defender's, and every exemption is weighed
// as a waiver.
func TestDefenderPassesThrough(t *testing.T) {
	var queries []string
	srv := defenderServer(load(t), &queries)
	defer srv.Close()
	api := azure.NewManagement(srv.URL, func(context.Context) (string, error) { return "tok", nil }, srv.Client())
	s := settings(t, `
management_groups: [mg-example]
tiers: [baseline, hardened]
tuning:
  default: { tier: baseline }
  levels:
    Low: { tier: hardened }
  categories:
    Compute: { severity: high }
exemptions: { owner: owner, control: control }
`)
	src := New(api, azure.Scope{ManagementGroups: []string{"mg-example"}}, s, slog.New(slog.NewTextHandler(io.Discard, nil)))

	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	e := estate.New(now)
	if err := src.Collect(context.Background(), e.Writer("azure_defender")); err != nil {
		t.Fatal(err)
	}
	if len(queries) != 3 {
		t.Errorf("an exempt assessment reads the exempt states and the exemptions: %d queries", len(queries))
	}

	p := src.Packs()[0]
	rules := map[string]*pack.Rule{}
	for _, r := range p.Rules {
		rules[r.ID] = r
	}
	if len(rules) != 3 {
		t.Fatalf("one rule per assessment: %v", p.Rules)
	}
	if r := rules[network]; r.Title != "Storage accounts should restrict network access" || r.Severity != estate.High || r.Tier != "baseline" || r.Pillar != "platform/security" || r.Fix != "Turn off public network access. Use a private endpoint. Or exempt it in Defender for Cloud with a reason, an owner, and an end." {
		t.Errorf("Defender's severity is the rule's: %+v", r)
	}
	if r := rules[endpoint]; r.Severity != estate.High {
		t.Errorf("a category's tuning lays over Defender's severity: %+v", r)
	}
	if r := rules[patched]; r.Severity != estate.High || r.Tier != "hardened" {
		t.Errorf("a level's tuning, then the category's: %+v", r)
	}
	if p.ID != "azure-defender" || p.Family != "security" || p.Source != "source azure_defender" {
		t.Errorf("pack: %+v", p)
	}

	set, refused := (&pack.Set{}).With([]pack.Brought{{Source: "azure_defender", Pack: p}})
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
	if f, ok := finding(network, stweb); !ok || f.State != judge.Open || f.Detail != "Defender for Cloud finds it unhealthy: Public network access is enabled" || len(f.Evidence) != 1 || f.Evidence[0].Got != "Unhealthy" {
		t.Errorf("an unhealthy resource is an open finding: %+v", f)
	}
	if f, ok := finding(network, vault); !ok || f.State != judge.Waived || f.Waiver.Owner != "platform-team" || f.Waiver.Category != estate.Accepted || !f.Waiver.ExpiresAt.Equal(time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC)) || !strings.Contains(f.Waiver.ID, "policyexemptions/kv-public") || f.Detail != "Defender for Cloud exempts it: Vault serves a public client" {
		t.Errorf("an exemption with a reason, an owner, and an end waives its finding: %+v", f)
	}
	if f, ok := finding(network, sqlData); !ok || f.State != judge.Open || f.Waiver != nil || !strings.Contains(f.Detail, "no exemption that covers it") {
		t.Errorf("an exemption trellis cannot find leaves the finding open: %+v", f)
	}
	if _, ok := finding(endpoint, vm); ok {
		t.Error("a healthy resource has no finding")
	}
	for _, sv := range ev.Subjects {
		switch sv.Key {
		case vm:
			if len(sv.Unchecked) != 1 || sv.Unchecked[0].Rule != patched || sv.Unchecked[0].Reason != "Defender for Cloud could not judge it: Pending" {
				t.Errorf("a verdict Defender does not give is no data, never a pass: %+v", sv.Unchecked)
			}
		case aks:
			t.Errorf("an assessment Defender finds not applicable judges nothing: %+v", sv)
		}
	}
}

// TestNoExemptionReadsNoPolicy reads assessments none of which is exempt:
// Azure Policy is not asked.
func TestNoExemptionReadsNoPolicy(t *testing.T) {
	f := load(t)
	f.Assessments = f.Assessments[:1]
	var queries []string
	srv := defenderServer(f, &queries)
	defer srv.Close()
	api := azure.NewManagement(srv.URL, func(context.Context) (string, error) { return "tok", nil }, srv.Client())
	src := New(api, azure.Scope{}, settings(t, `{}`), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := src.Collect(context.Background(), estate.New(time.Now()).Writer("azure_defender")); err != nil {
		t.Fatal(err)
	}
	if len(queries) != 1 {
		t.Errorf("queries: %v", queries)
	}
}

func TestTheSourceBuildsFromItsSettings(t *testing.T) {
	t.Setenv("AZURE_TENANT_ID", "t")
	t.Setenv("AZURE_CLIENT_ID", "c")
	t.Setenv("AZURE_FEDERATED_TOKEN_FILE", "/dev/null")
	doc := `
type: azure_defender
name: defender
management_groups: [mg-example]
exemptions: { owner: owner }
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
	if src.settings.Source != "defender" || src.settings.Fact != "azure_defender" || src.settings.Owner != "owner" || src.settings.Tuning.Default.Severity != estate.Medium {
		t.Errorf("settings: %+v", src.settings)
	}
	if _, ok := n.Source.(sources.Brings); !ok {
		t.Error("the source does not bring its pack")
	}
	for name, bad := range map[string]string{
		"both scopes":      doc + "subscriptions: [s]\n",
		"tiers, no tier":   doc + "tiers: [baseline]\n",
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

// TestADeletedAzureResourceHasNoVerdict shapes assessments whose resource
// Resource Graph does not list: an Azure one was deleted and judges
// nothing, and one outside Azure was never listed and still counts.
func TestADeletedAzureResourceHasNoVerdict(t *testing.T) {
	const aws = sub + "/resourcegroups/rg-aws/providers/microsoft.security/securityconnectors/aws-example/securityentitydata/aws-ec2-example"
	a := func(id, name, resource, source string, gone bool) Assessment {
		return Assessment{ID: id, Name: name, Resource: resource, Code: Unhealthy, Title: "Fix it", Severity: "High", Source: source, Gone: azure.Bool(gone)}
	}
	s := settings(t, `{}`)
	out, err := Shape(Read{Assessments: []Assessment{
		a(stweb+"/a1", "11111111-aaaa-0000-0000-000000000001", stweb, "Azure", false),
		a(vm+"/a2", "11111111-aaaa-0000-0000-000000000001", vm, "Azure", true),
		a(vm+"/a3", "11111111-aaaa-0000-0000-000000000002", vm, "Azure", true),
		a(aws+"/a4", "11111111-aaaa-0000-0000-000000000003", aws, "Aws", true),
	}}, s)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := out.Verdicts[vm]; ok || out.Gone != 2 {
		t.Errorf("a deleted resource has verdicts: %v, %d gone", out.Verdicts[vm], out.Gone)
	}
	if out.Verdicts[stweb][network].State != "fail" || out.Verdicts[aws][patched].State != "fail" {
		t.Errorf("a resource that exists, in Azure or outside it, lost its verdict: %v", out.Verdicts)
	}
	if len(out.Pack.Rules) != 2 {
		t.Errorf("an assessment only of a deleted resource is a rule: %v", out.Pack.Rules)
	}
	if !strings.Contains(assessmentsQuery, "join kind=leftouter (resources") || !strings.Contains(assessmentsQuery, "gone = isempty(") {
		t.Errorf("the query does not ask whether each resource still exists: %s", assessmentsQuery)
	}
}
