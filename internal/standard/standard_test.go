package standard

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/orchard-suite/trellis"
	"github.com/orchard-suite/trellis/internal/pack"
)

func lib(t *testing.T, dir string) *Library {
	t.Helper()
	sets, err := ReadSets(trellis.Sets(), trellis.Packs())
	if err != nil {
		t.Fatal(err)
	}
	l, err := NewLibrary(trellis.Packs(), trellis.Fixtures(), dir, sets)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// pin is how an edition pins the built-in pack id.
func pin(t *testing.T, id string) Pin {
	t.Helper()
	all, err := pack.ReadAll(trellis.Packs(), "")
	if err != nil {
		t.Fatal(err)
	}
	p := all[id]
	return Pin{Pack: id, Version: p.Version, Hash: p.Hash, Origin: "starter", On: true}
}

func ids(s *pack.Set) []string {
	var out []string
	for _, p := range s.Packs {
		out = append(out, p.ID)
	}
	return out
}

func TestNoEditionJudgesTheBaselineSet(t *testing.T) {
	l := lib(t, "")
	in, err := l.Install(nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(ids(in.Set), ","), strings.Join(l.Baseline().Packs, ","); got != want {
		t.Fatalf("packs %s, want the baseline's %s", got, want)
	}
	ls := in.Set.Lines["api.breaking"]
	if len(ls) != 1 || ls[0].Ref != "baseline/interfaces.defined" || ls[0].From != "baseline set" {
		t.Fatalf("api.breaking names %+v, want the baseline set's interfaces line", ls)
	}
}

func TestAnEditionPinsTurnsOffAndTunes(t *testing.T) {
	interfaces := pin(t, "interfaces")
	security := pin(t, "security")
	security.On = false
	build := pin(t, "build")
	build.Parameters = map[string]any{}
	telemetry := pin(t, "telemetry")
	ed := &Edition{Scope: "organization:acme", Version: 3, Hash: "sha256:ed", Packs: []Pin{interfaces, security, build, telemetry},
		Lines: []Line{{Ref: "ACME-3001", Text: "No release breaks a caller.", Binding: "must", CheckedBy: []string{"interfaces.api.breaking"}}}}
	in, err := lib(t, "").Install(ed)
	if err != nil {
		t.Fatal(err)
	}
	if _, on := in.Set.Pack("security"); on {
		t.Fatal("security is pinned off but judged")
	}
	if _, on := in.Set.Pack("catalog"); !on {
		t.Fatal("catalog is the baseline's and the edition pins nothing of it, so it is judged")
	}
	if ls := in.Set.Lines["api.breaking"]; len(ls) != 1 || ls[0].Ref != "ACME-3001" || ls[0].From != "organization:acme@3" {
		t.Fatalf("api.breaking names %+v, want the edition's line alone", ls)
	}
	if ls := in.Set.Lines["api.definition"]; len(ls) != 1 || ls[0].Ref != "baseline/interfaces.defined" {
		t.Fatalf("api.definition names %+v, want the set's line until the estate adopts one", ls)
	}
	if in.Edition != "organization:acme@3" || in.Hash != "sha256:ed" {
		t.Fatalf("installed %s %s", in.Edition, in.Hash)
	}
}

func TestAnEditionsParametersAreLaidOver(t *testing.T) {
	sec := pin(t, "security")
	sec.Parameters = map[string]any{"epss_warn": 0.9}
	in, err := lib(t, "").Install(&Edition{Scope: "estate", Version: 1, Packs: []Pin{sec}})
	if err != nil {
		t.Fatal(err)
	}
	if got := in.Set.Params["security"]["epss_warn"]; got != 0.9 {
		t.Fatalf("epss_warn %v, want the edition's 0.9", got)
	}
	sec.Parameters = map[string]any{"epss_wran": 0.9}
	if _, err := lib(t, "").Install(&Edition{Scope: "estate", Version: 2, Packs: []Pin{sec}}); err == nil || !strings.Contains(err.Error(), "no such parameter") {
		t.Fatalf("a parameter the pack lacks installed: %v", err)
	}
}

func TestAPinNoPackMatchesIsRefused(t *testing.T) {
	p := pin(t, "build")
	p.Hash = "sha256:" + strings.Repeat("0", 64)
	if _, err := lib(t, "").Install(&Edition{Scope: "estate", Version: 1, Packs: []Pin{p}}); err == nil || !strings.Contains(err.Error(), "the edition pins build@") {
		t.Fatalf("a pin with another hash installed: %v", err)
	}
}

func TestALineNamingNothingIsRefused(t *testing.T) {
	ed := &Edition{Scope: "estate", Version: 1, Packs: []Pin{pin(t, "interfaces")}, Lines: []Line{{Ref: "ACME-3002", CheckedBy: []string{"interfaces.no-such-tier"}}}}
	if _, err := lib(t, "").Install(ed); err == nil || !strings.Contains(err.Error(), "ACME-3002") {
		t.Fatalf("a line whose checked_by names nothing installed: %v", err)
	}
}

// estatePack writes a pack of the estate's own, with fixtures whose
// passing case passes when ok.
func estatePack(t *testing.T, ok bool) (string, Pin) {
	t.Helper()
	dir := t.TempDir()
	body := []byte(`pack: clocks
title: Clocks
about: Every clock names what it is for
version: 1.0.0
family: platform
rules:
  - id: clock.unnamed
    title: Clock names nothing
    aim: Clock names what it is for
    kind: clock
    severity: low
    standard: clocks
    pillar: platform/operations
    needs: { clock.named: no labels read }
    check: clock.named
    detail: '"the clock names nothing"'
    fix: Label it.
`)
	if err := os.WriteFile(filepath.Join(dir, "clocks.yaml"), body, 0o644); err != nil {
		t.Fatal(err)
	}
	pass := "true"
	if !ok {
		pass = "false"
	}
	fx := "now: 2026-11-01T00:00:00Z\nrules:\n  clock.unnamed:\n    fail: { clock: { named: false } }\n    pass: { clock: { named: " + pass + " } }\n    nodata: {}\n"
	if err := os.MkdirAll(filepath.Join(dir, "testdata"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "testdata", "clocks.yaml"), []byte(fx), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, Pin{Pack: "clocks", Version: "1.0.0", Hash: pack.Hash(body), Origin: "estate", On: true}
}

func TestAPackWhoseCasesFailIsRefused(t *testing.T) {
	dir, p := estatePack(t, true)
	if _, err := lib(t, dir).Install(&Edition{Scope: "estate", Version: 1, Packs: []Pin{p}}); err != nil {
		t.Fatalf("a pack whose cases pass was refused: %v", err)
	}
	dir, p = estatePack(t, false)
	_, err := lib(t, dir).Install(&Edition{Scope: "estate", Version: 1, Packs: []Pin{p}})
	if err == nil || !strings.Contains(err.Error(), "clock.unnamed on its pass fixture") {
		t.Fatalf("a pack whose pass case fails installed: %v", err)
	}
}

type counter struct {
	mu  sync.Mutex
	got []string
}

func (c *counter) Installed(_ context.Context, outcome string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.got = append(c.got, outcome)
}

func TestTheInstallerKeepsWhatItHadWhenAnEditionIsRefused(t *testing.T) {
	good := pin(t, "interfaces")
	answer := map[string]any{"edition": map[string]any{"scope": "organization:acme", "version": 1, "state": "published", "hash": "sha256:one", "body": map[string]any{"packs": []Pin{good}, "lines": []any{}}}}
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" || r.URL.EscapedPath() != "/api/v1/standards/organization:acme" {
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		_ = json.NewEncoder(w).Encode(answer)
	}))
	defer srv.Close()
	c := &counter{}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	inst, err := NewInstaller(context.Background(), lib(t, ""), NewClient(srv.URL, "tok"), "organization:acme", c, log)
	if err != nil {
		t.Fatal(err)
	}
	bad := good
	bad.Version = "9.9.9"
	mu.Lock()
	answer = map[string]any{"edition": map[string]any{"scope": "organization:acme", "version": 2, "state": "published", "hash": "sha256:two", "body": map[string]any{"packs": []Pin{bad}}}}
	mu.Unlock()
	set := inst.Packs(context.Background())
	if _, ok := set.Pack("interfaces"); !ok {
		t.Fatal("the refused edition's set replaced the one in force")
	}
	st := inst.Status()
	if st.Edition != "organization:acme@1" || st.Refused == nil || st.Refused.Edition != "organization:acme@2" {
		t.Fatalf("status %+v, want edition 1 in force and 2 refused", st)
	}
	if strings.Join(c.got, ",") != "installed,refused" {
		t.Fatalf("counted %v", c.got)
	}
}

func TestEverySetHoldsToThePacks(t *testing.T) {
	sets, err := ReadSets(trellis.Sets(), trellis.Packs())
	if err != nil {
		t.Fatal(err)
	}
	pub, err := Publish(sets, trellis.Packs(), "test")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range pub {
		for _, p := range s.Pins {
			if !strings.HasPrefix(p.Hash, "sha256:") || len(p.Hash) != 71 || p.Origin != "starter" {
				t.Fatalf("set %s pins %+v", s.ID, p)
			}
		}
	}
}

// brought is the pack a policy engine's source brings each pass: one rule
// that passes the engine's verdict through.
func brought(t *testing.T) *pack.Pack {
	t.Helper()
	p, err := pack.Parse([]byte(`pack: azure-policy
title: Azure Policy
about: Azure Policy's rules, passed through
version: 0123456789ab
family: security
rules:
  - id: azure.storage-private
    title: Storage is public
    aim: Storage is private
    kind: azure_resource
    severity: high
    standard: baseline-policies
    pillar: platform/security
    needs: { azure_resource.azure_policy: Azure Policy judged nothing }
    check: azure_resource.azure_policy.compliant
    detail: '"Azure Policy says it is public"'
    fix: Make it private.
`), "source azure_policy")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestALineCheckedByAFedPackNamesItsRulesWhenTheSourceBringsThem(t *testing.T) {
	ed := &Edition{Scope: "organization:acme", Version: 4, Hash: "sha256:ed",
		Packs: []Pin{pin(t, "interfaces"), {Pack: "azure-policy", Origin: FromSource, Source: "azure_policy", On: true}},
		Lines: []Line{{Ref: "ACME-3004", Text: "Storage is private.", Binding: "must", CheckedBy: []string{"azure-policy.azure.storage-private"}}}}
	in, err := lib(t, "").Install(ed)
	if err != nil {
		t.Fatal(err)
	}
	if _, has := in.Set.Pack("azure-policy"); has {
		t.Fatal("a fed pack has no body until its source brings one")
	}
	if len(in.Fed) != 1 || in.Fed[0] != "azure-policy@azure_policy" {
		t.Fatalf("fed %v", in.Fed)
	}
	set, refused := in.Set.With([]pack.Brought{{Source: "azure_policy", Pack: brought(t)}})
	if len(refused) != 0 {
		t.Fatal(refused)
	}
	if ls := set.Lines["azure.storage-private"]; len(ls) != 1 || ls[0].Ref != "ACME-3004" || ls[0].From != "organization:acme@4" {
		t.Fatalf("the brought rule names %+v, want ACME-3004", ls)
	}
	if got := set.LineRules("ACME-3004"); len(got) != 1 || got[0] != "azure.storage-private" {
		t.Fatalf("ACME-3004 is checked by %v", got)
	}
	if len(in.Set.Lines["azure.storage-private"]) != 0 {
		t.Fatal("With changed the installed set's lines")
	}
	if _, refused := in.Set.With([]pack.Brought{{Source: "other", Pack: brought(t)}}); len(refused) != 1 || !strings.Contains(refused[0].Error(), "feeds it from source azure_policy") {
		t.Fatalf("a pack fed from one source and brought by another: %v", refused)
	}
	off := *ed
	off.Packs = []Pin{pin(t, "interfaces"), {Pack: "azure-policy", Origin: FromSource, Source: "azure_policy", On: false}}
	in, err = lib(t, "").Install(&off)
	if err != nil {
		t.Fatal(err)
	}
	if set, _ := in.Set.With([]pack.Brought{{Source: "azure_policy", Pack: brought(t)}}); len(set.Packs) != len(in.Set.Packs) {
		t.Fatal("a fed pack the edition turns off is judged")
	}
}

func TestAFedPinNamesItsSource(t *testing.T) {
	ed := &Edition{Scope: "estate", Version: 1, Packs: []Pin{{Pack: "azure-policy", Origin: FromSource, On: true}}}
	if _, err := lib(t, "").Install(ed); err == nil || !strings.Contains(err.Error(), "names none") {
		t.Fatalf("a fed pin with no source installed: %v", err)
	}
}

func TestALineNamingAPackTheEditionDoesNotPinIsRefused(t *testing.T) {
	ed := &Edition{Scope: "estate", Version: 1, Packs: []Pin{pin(t, "interfaces")}, Lines: []Line{{Ref: "ACME-3005", CheckedBy: []string{"azure-policy.azure.storage-private"}}}}
	if _, err := lib(t, "").Install(ed); err == nil || !strings.Contains(err.Error(), "pins no pack azure-policy") {
		t.Fatalf("a line naming a pack nothing pins installed: %v", err)
	}
}
