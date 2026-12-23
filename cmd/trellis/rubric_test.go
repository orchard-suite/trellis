package main

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/orchard-suite/trellis"
	"github.com/orchard-suite/trellis/internal/config"
	"github.com/orchard-suite/trellis/internal/pack"
	"github.com/orchard-suite/trellis/internal/rubric"
)

const offlineRubric = `
rubric: platform
title: Platform
version: 1
subject: { kind: organization, key: acme }
better: higher
max: 100
categories:
  - id: policy
    title: Policy
    weight: 100
    criteria:
      - id: lines
        title: The edition's lines are checked
        why: A line nobody checks is prose.
        points: 50
        measure: { coverage: { lines: edition, refs: [ACME-2001] } }
        bands: { met: { min: 100 } }
        action: Turn on a pack for every line.
        effort: L
      - id: policy
        title: The cloud's policy passes
        why: The engine judges it.
        points: 50
        measure: { rules: { pack: azure-policy, rules: [azure-policy.allowed-locations] } }
        bands: { met: { min: 100 } }
        action: Fix every policy finding.
        effort: M
changes:
  - { version: 1, date: 2026-12-01, what: The first version. }
`

func TestOfflineTestLeavesToInstallWhatOnlyItKnows(t *testing.T) {
	r, err := rubric.Parse([]byte(offlineRubric), "rubrics/platform.yaml")
	if err != nil {
		t.Fatal(err)
	}
	set, err := pack.Load(trellis.Packs(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if p := rubric.Refer(r, set); len(p) != 2 {
		t.Fatalf("held to the bare set, the rubric is refused twice: %v", p)
	}
	lib, err := library("")
	if err != nil {
		t.Fatal(err)
	}
	left := offline(set, lib.StandardLines(nil), []*rubric.Rubric{r})
	if p := rubric.Refer(r, set); len(p) != 0 {
		t.Fatalf("offline, the rubric is refused: %v", p)
	}
	all := strings.Join(left, "\n")
	for _, want := range []string{"criterion lines reads the edition's lines", "criterion policy reads pack azure-policy"} {
		if !strings.Contains(all, want) {
			t.Errorf("left %q lacks %q", all, want)
		}
	}
	if len(set.Standard["baseline"]) == 0 {
		t.Fatal("the built-in sets' lines are still held")
	}
	// A rule a built-in pack lacks is still refused offline.
	bad, _ := rubric.Parse([]byte(strings.Replace(offlineRubric, "pack: azure-policy, rules: [azure-policy.allowed-locations]", "pack: build, rules: [build.nothing]", 1)), "rubrics/platform.yaml")
	if p := rubric.Refer(bad, set); len(p) != 1 || !strings.Contains(p[0], "build.nothing") {
		t.Fatalf("%v", p)
	}
}

func TestPacksRubricsPicksTheScoredRubrics(t *testing.T) {
	a := &rubric.Rubric{ID: "a"}
	b := &rubric.Rubric{ID: "b"}
	all := []*rubric.Rubric{a, b}
	if got, _ := scored(all, nil); len(got) != 2 {
		t.Fatalf("left out scores every rubric: %v", got)
	}
	if got, _ := scored(all, &[]string{}); len(got) != 0 {
		t.Fatalf("empty scores none: %v", got)
	}
	if got, _ := scored(all, &[]string{"b"}); len(got) != 1 || got[0] != b {
		t.Fatalf("%v", got)
	}
	if _, err := scored(all, &[]string{"c"}); err == nil || !strings.Contains(err.Error(), "no rubric c") {
		t.Fatalf("a name the folder lacks: %v", err)
	}
}

func TestARunWithNoStandardScoresTheRubricsItNames(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "rubrics"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rubrics", "platform.yaml"), []byte(offlineRubric), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{Packs: config.Packs{Dir: dir}}
	if _, err := estatePacks(t.Context(), cfg, "", nil, nil, slog.Default()); err == nil || !strings.Contains(err.Error(), "rubrics refused") {
		t.Fatalf("every rubric is scored when packs.rubrics is left out: %v", err)
	}
	cfg.Packs.Rubrics = &[]string{}
	plan, err := estatePacks(t.Context(), cfg, "", nil, nil, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	if got := plan.rubrics(); len(got) != 0 {
		t.Fatalf("scores %d rubrics, want none", len(got))
	}
}

// TestAnAggregateRunsOnTheExamplePacks scores the example aggregate with
// no standard, its parts from the folder: named alone, its parts read
// unknown; and renders its document with each part's link.
func TestAnAggregateRunsOnTheExamplePacks(t *testing.T) {
	dir := filepath.Join("..", "..", "deploy", "kubernetes", "packs")
	cfg := &config.Config{Packs: config.Packs{Dir: dir, On: []string{"security", "build", "interfaces", "catalog", "example"}, Rubrics: &[]string{"estate"}}}
	plan, err := estatePacks(t.Context(), cfg, "", nil, nil, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	got := plan.rubrics()
	if len(got) != 1 || !got[0].Aggregate() || len(got[0].Categories) != 3 {
		t.Fatalf("scores %v", got)
	}
	for _, p := range got[0].Parts {
		if p.Scored() {
			t.Fatalf("part %s is scored, and the run names only the aggregate", p.Rubric)
		}
	}

	out := t.TempDir()
	if err := runRubricRender([]string{"-out", out, filepath.Join(dir, "rubrics", "estate.yaml")}); err != nil {
		t.Fatal(err)
	}
	index, err := os.ReadFile(filepath.Join(out, "index.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(index), "| Platform build (`platform`) | 50 | 100 | higher | [acme/platform-rubric](/w/acme/platform-rubric) |") {
		t.Fatalf("index:\n%s", index)
	}
	if _, err := os.Stat(filepath.Join(out, "changes.md")); err != nil {
		t.Fatal(err)
	}
}
