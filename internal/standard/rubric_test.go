package standard

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/orchard-suite/trellis/internal/pack"
	"github.com/orchard-suite/trellis/internal/rubric"
)

// rubricFolder is a packs folder holding the example rubric and its
// cases, with edit applied to the rubric, and the pin an edition takes
// for it.
func rubricFolder(t *testing.T, edit func(string) string) (string, Pin) {
	t.Helper()
	src := filepath.Join("..", "..", "deploy", "kubernetes", "packs", "rubrics")
	body, err := os.ReadFile(filepath.Join(src, "platform.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	cases, err := os.ReadFile(filepath.Join(src, "testdata", "platform.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if edit != nil {
		body = []byte(edit(string(body)))
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, rubric.Dir, "testdata"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, rubric.Dir, "platform.yaml"), body, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, rubric.Dir, "testdata", "platform.yaml"), cases, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, Pin{Pack: "platform", Version: "2", Hash: rubric.Hash(body), Origin: "estate", On: true}
}

func TestAnEditionPinsARubricByVersionAndHash(t *testing.T) {
	dir, p := rubricFolder(t, nil)
	l := lib(t, dir)
	in, err := l.Install(&Edition{Scope: "estate", Version: 1, Packs: []Pin{p}})
	if err != nil {
		t.Fatal(err)
	}
	if len(in.Rubrics) != 1 || in.Rubrics[0].Ref() != "platform@v2" {
		t.Fatalf("rubrics %v", in.Rubrics)
	}
	if _, isPack := in.Set.Pack("platform"); isPack {
		t.Fatal("a rubric pin is not a pack")
	}
	if len(in.Set.Standard["baseline"]) == 0 || in.Set.Standard[pack.Edition] == nil {
		t.Fatalf("the set holds no standard lines for coverage: %v", in.Set.Standard)
	}

	// With no pin, the rubric in the folder is not scored.
	if in, err := l.Install(&Edition{Scope: "estate", Version: 2}); err != nil || len(in.Rubrics) != 0 {
		t.Fatalf("an unpinned rubric: %v %v", in.Rubrics, err)
	}
	// A pin switched off is not scored either.
	off := p
	off.On = false
	if in, err := l.Install(&Edition{Scope: "estate", Version: 3, Packs: []Pin{off}}); err != nil || len(in.Rubrics) != 0 {
		t.Fatalf("a rubric switched off: %v %v", in.Rubrics, err)
	}
}

func TestARubricPinThatDoesNotMatchIsRefused(t *testing.T) {
	dir, p := rubricFolder(t, nil)
	l := lib(t, dir)
	for name, bad := range map[string]Pin{
		"hash":      {Pack: p.Pack, Version: p.Version, Hash: "sha256:other", Origin: "estate", On: true},
		"version":   {Pack: p.Pack, Version: "1", Hash: p.Hash, Origin: "estate", On: true},
		"parameter": {Pack: p.Pack, Version: p.Version, Hash: p.Hash, Origin: "estate", On: true, Parameters: map[string]any{"x": 1}},
	} {
		if _, err := l.Install(&Edition{Scope: "estate", Version: 1, Packs: []Pin{bad}}); err == nil || !strings.Contains(err.Error(), "rubric platform") {
			t.Errorf("%s: installed: %v", name, err)
		}
	}
}

func TestARubricWhoseCasesFailIsRefused(t *testing.T) {
	// Met from 50%: the failing case of 70% now meets it.
	dir, p := rubricFolder(t, func(s string) string { return strings.Replace(s, "met: { min: 95 }", "met: { min: 50 }", 1) })
	_, err := lib(t, dir).Install(&Edition{Scope: "estate", Version: 1, Packs: []Pin{p}})
	if err == nil || !strings.Contains(err.Error(), "agents-md's fail case is met") {
		t.Fatalf("a rubric whose fail case is met installed: %v", err)
	}
}

func TestARubricNamingARuleTheEditionLacksIsRefused(t *testing.T) {
	dir, p := rubricFolder(t, func(s string) string { return strings.Replace(s, "build.self-describing", "build.self-described", 1) })
	_, err := lib(t, dir).Install(&Edition{Scope: "estate", Version: 1, Packs: []Pin{p}})
	if err == nil || !strings.Contains(err.Error(), "names rule build.self-described") {
		t.Fatalf("a rubric naming no rule installed: %v", err)
	}
}

func TestAKeptEditionKeepsItsRubric(t *testing.T) {
	dir, p := rubricFolder(t, nil)
	ed := &Edition{Scope: "estate", Version: 5, Hash: "sha256:five", Packs: []Pin{p}}
	l := lib(t, dir)
	if _, err := l.Install(ed); err != nil {
		t.Fatal(err)
	}
	b, err := l.Bundle(ed, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	got, err := Restore(b)
	if err != nil {
		t.Fatalf("the kept edition was not made again: %v", err)
	}
	if len(got.Rubrics) != 1 || got.Rubrics[0].Hash != p.Hash {
		t.Fatalf("restored rubrics %v", got.Rubrics)
	}
}
