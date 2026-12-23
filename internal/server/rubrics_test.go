package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/orchard-suite/trellis/internal/board"
	"github.com/orchard-suite/trellis/internal/door"
	"github.com/orchard-suite/trellis/internal/estate"
	"github.com/orchard-suite/trellis/internal/judge"
	"github.com/orchard-suite/trellis/internal/meter"
	"github.com/orchard-suite/trellis/internal/relay"
	"github.com/orchard-suite/trellis/internal/rubric"
	"github.com/orchard-suite/trellis/internal/sources"
)

const serverRubric = `
rubric: platform
title: Platform build
version: 1
better: higher
max: 10
subject: { kind: organization, key: acme }
categories:
  - id: catalog
    title: Catalog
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
  - { version: 1, date: 2026-11-01, what: The first version. }
`

// unseenSource answers the unseen-apps query with how many it holds.
type unseenSource struct{ n *int }

func (u unseenSource) Collect(_ context.Context, e *estate.Writer) error {
	return e.Subject(rubric.QueryKind, "unseen-apps", "unseen-apps").Set(rubric.QueryFact, map[string]any{"count": *u.n})
}

func scoringHarness(t *testing.T) (*harness, *int, *rubric.Memory) {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	metrics, _ := meter.New()
	rel, _ := relay.NewRelay(relay.Config{Service: meter.Service, Version: "test"}, log)
	r, err := rubric.Parse([]byte(serverRubric), "rubrics/platform.yaml")
	if err != nil {
		t.Fatal(err)
	}
	count := 2
	set := testPacks(t)
	src := sources.Named{Name: "orrery", Type: "orrery", Source: unseenSource{&count}, MaxAge: time.Hour}
	b := board.New([]sources.Named{src}, board.Fixed{Set: set}, judge.Options{Params: judge.Merge(set)}, metrics, log)
	keep := &rubric.Memory{}
	b.Score(board.Scoring{Rubrics: func() []*rubric.Rubric { return []*rubric.Rubric{r} }, Keeper: keep, Document: func(*rubric.Rubric) string { return "https://vantage.example.test/w/acme/platform-rubric" }})
	h := &harness{t: t}
	srv, err := New(Config{PublicURL: publicURL, Estate: "test", SignIn: door.Config{Roles: []string{"Viewer"}}, Version: "test", Callers: map[string][]byte{"orrery": []byte(orreryToken)}}, b, rel, log, b.Check, nil)
	if err != nil {
		t.Fatal(err)
	}
	h.srv, h.session, h.machine, h.control = srv, srv.Session(), srv.Machine(), srv.Control()
	// Yesterday none was unseen.
	yesterday := rubric.Today(r, rubric.Input{At: time.Now().UTC().AddDate(0, 0, -1), Estate: estate.New(time.Now())}, nil).Score
	yesterday.Criteria[0].State, yesterday.Criteria[0].Points, yesterday.Total = rubric.Met, 10, 10
	_ = keep.Keep(context.Background(), yesterday)
	b.Refresh(context.Background())
	return h, &count, keep
}

func machineGet(h *harness, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Authorization", "Bearer "+orreryToken)
	return h.do(h.machine, req)
}

func TestTheMachineDoorAnswersTheDaysScore(t *testing.T) {
	h, _, _ := scoringHarness(t)
	var day RubricDay
	rec := machineGet(h, "/v1/rubrics/platform")
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &day); err != nil {
		t.Fatal(err)
	}
	if day.Score.Total != 0 || day.Score.Criteria[0].State != rubric.Missing || day.Document == "" {
		t.Fatalf("score %+v", day.Score)
	}
	if len(day.Diff.Moves) != 1 || day.Diff.Moves[0].Cause != rubric.ByEstate || day.Diff.Change != -10 {
		t.Fatalf("diff %+v", day.Diff)
	}
	if len(day.Actions.Actions) != 1 || day.Actions.Actions[0].WhatIf != 10 {
		t.Fatalf("actions %+v", day.Actions)
	}
	if day.History.Days != 7 || len(day.History.Scores) != 2 {
		t.Fatalf("history %+v", day.History)
	}
	for path, want := range map[string]string{"/v1/rubrics/platform/score": `"total":0`, "/v1/rubrics/platform/diff": `"moves":[`, "/v1/rubrics/platform/actions": `"what_if":10`, "/v1/rubrics/platform/history?days=1": `"days":1`, "/v1/rubrics": `"rubrics":[`} {
		rec := machineGet(h, path)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
	if rec := machineGet(h, "/v1/rubrics/other"); rec.Code != http.StatusNotFound {
		t.Errorf("an unknown rubric: %d", rec.Code)
	}
	if rec := machineGet(h, "/v1/rubrics/platform/history?days=0"); rec.Code != http.StatusBadRequest {
		t.Errorf("days 0: %d", rec.Code)
	}
}

func TestTheRubricRoutesTakeATokenOrASession(t *testing.T) {
	h, _, _ := scoringHarness(t)
	for _, path := range []string{"/v1/rubrics", "/v1/rubrics/platform", "/v1/rubrics/platform/actions"} {
		if rec := h.do(h.machine, httptest.NewRequest(http.MethodGet, path, nil)); rec.Code != http.StatusUnauthorized {
			t.Errorf("machine %s with no token: %d", path, rec.Code)
		}
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("X-Forwarded-Email", "ada@example.com")
		req.Header.Set("X-Forwarded-Groups", "Viewer")
		if rec := h.do(h.machine, req); rec.Code != http.StatusUnauthorized {
			t.Errorf("machine %s with an identity header: %d", path, rec.Code)
		}
		if rec := h.do(h.session, httptest.NewRequest(http.MethodGet, path, nil)); rec.Code != http.StatusUnauthorized {
			t.Errorf("session %s signed out: %d", path, rec.Code)
		}
		if rec := h.do(h.session, signedIn(httptest.NewRequest(http.MethodGet, path, nil))); rec.Code != http.StatusOK {
			t.Errorf("session %s signed in: %d", path, rec.Code)
		}
	}
}

const serverWhole = `
rubric: whole
title: The whole platform
version: 1
better: higher
max: 50
subject: { kind: organization, key: acme }
parts:
  - { rubric: platform, weight: 50 }
changes:
  - { version: 1, date: 2026-12-01, what: The first version. }
`

func TestAnAggregateIsServedAsAnyRubric(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	metrics, _ := meter.New()
	rel, _ := relay.NewRelay(relay.Config{Service: meter.Service, Version: "test"}, log)
	var all []*rubric.Rubric
	for _, doc := range []string{serverRubric, serverWhole} {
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
	count := 2
	set := testPacks(t)
	src := sources.Named{Name: "orrery", Type: "orrery", Source: unseenSource{&count}, MaxAge: time.Hour}
	b := board.New([]sources.Named{src}, board.Fixed{Set: set}, judge.Options{Params: judge.Merge(set)}, metrics, log)
	keep := &rubric.Memory{}
	b.Score(board.Scoring{Rubrics: func() []*rubric.Rubric { return bound }, Keeper: keep})
	h := &harness{t: t}
	srv, err := New(Config{PublicURL: publicURL, Estate: "test", SignIn: door.Config{Roles: []string{"Viewer"}}, Version: "test", Callers: map[string][]byte{"orrery": []byte(orreryToken)}}, b, rel, log, b.Check, nil)
	if err != nil {
		t.Fatal(err)
	}
	h.srv, h.session, h.machine, h.control = srv, srv.Session(), srv.Machine(), srv.Control()
	// Yesterday none was unseen: the aggregate held all 50.
	yesterday := rubric.Today(bound[1], rubric.Input{At: time.Now().UTC().AddDate(0, 0, -1), Estate: estate.New(time.Now())}, nil).Score
	yesterday.Criteria[0].State, yesterday.Criteria[0].Points, yesterday.Criteria[0].Lost, yesterday.Total = rubric.Met, 50, 0, 50
	_ = keep.Keep(context.Background(), yesterday)
	b.Refresh(context.Background())

	var day RubricDay
	rec := machineGet(h, "/v1/rubrics/whole")
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &day); err != nil {
		t.Fatal(err)
	}
	c := day.Score.Categories[0]
	if day.Score.Total != 0 || c.ID != "platform" || c.Title != "Platform build" || c.Max != 50 || c.Worst != "platform/unseen" || c.Part == nil || c.Part.Version != 1 {
		t.Fatalf("score %+v", day.Score)
	}
	if len(day.Diff.Moves) != 1 || day.Diff.Moves[0].Criterion != "platform/unseen" || day.Diff.Moves[0].Change != -50 || day.Diff.Moves[0].Cause != rubric.ByEstate {
		t.Fatalf("diff %+v", day.Diff)
	}
	if len(day.Actions.Actions) != 1 || day.Actions.Actions[0].WhatIf != 50 || day.Actions.Actions[0].Part != "platform@v1" {
		t.Fatalf("actions %+v", day.Actions)
	}
	if len(day.History.Scores) != 2 {
		t.Fatalf("history %+v", day.History)
	}
	for path, want := range map[string]string{"/v1/rubrics/whole/score": `"part":{"rubric":"platform"`, "/v1/rubrics/whole/diff": `"criterion":"platform/unseen"`, "/v1/rubrics/whole/actions": `"what_if":50`, "/v1/rubrics/whole/history?days=2": `"days":2`} {
		rec := machineGet(h, path)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
}
