package vantage

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/orchard-suite/trellis"
	"github.com/orchard-suite/trellis/internal/estate"
	"github.com/orchard-suite/trellis/internal/judge"
	"github.com/orchard-suite/trellis/internal/pack"
	"github.com/orchard-suite/trellis/internal/rubric"
)

const rubricDoc = `
rubric: platform
title: Platform build
version: %d
better: higher
max: 10
subject: { kind: organization, key: acme }
document: acme/platform-rubric
categories:
  - id: delivery
    title: Delivery
    weight: 10
    criteria:
      - id: unseen
        title: No app goes unseen
        why: An unseen app is unwatched.
        points: 10
        measure: { query: { id: unseen-apps, value: count } }
        bands: { met: { max: 0 } }
        action: Retire or reconnect each unseen app.
        effort: S
changes:
`

func version(t *testing.T, v int) *rubric.Rubric {
	t.Helper()
	doc := strings.Replace(rubricDoc, "%d", string(rune('0'+v)), 1)
	for i := v; i >= 1; i-- {
		doc += "  - { version: " + string(rune('0'+i)) + ", date: 2026-11-0" + string(rune('0'+i)) + ", what: v" + string(rune('0'+i)) + ". }\n"
	}
	r, err := rubric.Parse([]byte(doc), "rubrics/platform.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// pages is a document's pages, by path.
type pages map[string]string

func (p pages) Pages(context.Context, string) ([]string, error) {
	if p == nil {
		return nil, errors.New("GET pages: 404 Not Found")
	}
	var out []string
	for k := range p {
		out = append(out, k)
	}
	return out, nil
}

func (p pages) Page(_ context.Context, _, path string) (string, error) { return p[path], nil }

func rendered(r *rubric.Rubric) pages {
	out := pages{}
	for _, pg := range rubric.Render(r, "rubrics/platform.yaml", nil) {
		out["rubric/"+pg.Path] = pg.Text
	}
	return out
}

// TestTheDocumentSyncRule reads a document the way the source does and
// judges it with the built-in rubrics pack: a document rendered from the
// installed version passes, one from an older version or with no marker
// fails, and one that cannot be read is no data.
func TestTheDocumentSyncRule(t *testing.T) {
	installed := version(t, 3)
	set, err := pack.Load(trellis.Packs(), "", []string{"rubrics"})
	if err != nil {
		t.Fatal(err)
	}
	judgeDoc := func(p pages) judge.CheckState {
		e := estate.New(time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC))
		h := e.Writer(Name).Subject(Kind, installed.ID, installed.Title)
		doc, err := ReadDocument(context.Background(), p, installed)
		if err != nil {
			h.Miss(Fact, err.Error())
		} else {
			_ = h.Set(Fact, doc)
		}
		ev := judge.Evaluate(e, set, judge.Options{Stage: pack.Board, Params: judge.Merge(set)})
		for _, sv := range ev.Subjects {
			if sv.Kind == Kind {
				return sv.Answers["rubric.document"]
			}
		}
		t.Fatal("no rubric subject judged")
		return ""
	}
	if got := judgeDoc(rendered(installed)); got != judge.CheckPass {
		t.Errorf("the installed version's document: %s", got)
	}
	if got := judgeDoc(rendered(version(t, 2))); got != judge.CheckFail {
		t.Errorf("an older version's document: %s", got)
	}
	if got := judgeDoc(pages{"index.md": "# Written by hand"}); got != judge.CheckFail {
		t.Errorf("a document with no marker: %s", got)
	}
	if got := judgeDoc(nil); got != judge.CheckUnknown {
		t.Errorf("a document that cannot be read: %s", got)
	}
	doc, _ := ReadDocument(context.Background(), rendered(version(t, 2)), installed)
	if doc.Version != 3 || doc.DocumentVersion != 2 || doc.Page != "rubric/index.md" || doc.Document != "acme/platform-rubric" {
		t.Fatalf("%+v", doc)
	}
}

// TestTheDocumentSyncRuleReadsAnAggregate holds an aggregate's document
// to its version as any rubric's.
func TestTheDocumentSyncRuleReadsAnAggregate(t *testing.T) {
	agg := func(v int) *rubric.Rubric {
		doc := strings.NewReplacer("%d", string(rune('0'+v))).Replace(`
rubric: whole
title: The whole platform
version: %d
better: higher
max: 10
subject: { kind: organization, key: acme }
document: acme/whole-rubric
parts:
  - { rubric: platform, weight: 10 }
changes:
  - { version: 2, date: 2026-12-02, what: v2. }
  - { version: 1, date: 2026-12-01, what: v1. }
`)
		if v == 1 {
			doc = strings.Replace(doc, "  - { version: 2, date: 2026-12-02, what: v2. }\n", "", 1)
		}
		r, err := rubric.Parse([]byte(doc), "rubrics/whole.yaml")
		if err != nil {
			t.Fatal(err)
		}
		b, err := rubric.Bind([]*rubric.Rubric{r}, []*rubric.Rubric{version(t, 3), r})
		if err != nil {
			t.Fatal(err)
		}
		return b[0]
	}
	installed := agg(2)
	set, err := pack.Load(trellis.Packs(), "", []string{"rubrics"})
	if err != nil {
		t.Fatal(err)
	}
	judgeDoc := func(p pages) judge.CheckState {
		e := estate.New(time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC))
		h := e.Writer(Name).Subject(Kind, installed.ID, installed.Title)
		doc, err := ReadDocument(context.Background(), p, installed)
		if err != nil {
			h.Miss(Fact, err.Error())
		} else {
			_ = h.Set(Fact, doc)
		}
		ev := judge.Evaluate(e, set, judge.Options{Stage: pack.Board, Params: judge.Merge(set)})
		for _, sv := range ev.Subjects {
			if sv.Kind == Kind {
				return sv.Answers["rubric.document"]
			}
		}
		t.Fatal("no rubric subject judged")
		return ""
	}
	if got := judgeDoc(rendered(installed)); got != judge.CheckPass {
		t.Errorf("the installed aggregate's document: %s", got)
	}
	if got := judgeDoc(rendered(agg(1))); got != judge.CheckFail {
		t.Errorf("an older aggregate's document: %s", got)
	}
	// The part's own document is not the aggregate's.
	if got := judgeDoc(rendered(version(t, 3))); got != judge.CheckFail {
		t.Errorf("the part's document: %s", got)
	}
}
