package passthrough

import (
	"testing"
	"time"

	"github.com/orchard-suite/trellis/internal/estate"
	"github.com/orchard-suite/trellis/internal/judge"
	"github.com/orchard-suite/trellis/internal/pack"
)

const (
	judged = "/subscriptions/s/resourcegroups/rg/providers/microsoft.web/sites/judged"
	quiet  = "/subscriptions/s/resourcegroups/rg/providers/microsoft.web/sites/quiet"
)

func settings(t *testing.T) Settings {
	t.Helper()
	s, err := Config{}.Settings("engine", Defaults{Pack: "engine", Title: "Engine", Family: "security", Fact: "engine", Pillar: "platform/security", Engine: "The engine", Prefix: "engine"})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// pass writes the engine's verdict on one resource, has another source
// bring a resource the engine does not judge before or after it, settles
// the pass as the board does, and judges it.
func pass(t *testing.T, after, failed bool) judge.SubjectVerdict {
	t.Helper()
	s := settings(t)
	p, ids, _, err := s.Build([]Rule{{ID: "r1", Title: "Bad"}})
	if err != nil {
		t.Fatal(err)
	}
	e := estate.New(time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC))
	bring := func() {
		_ = e.Writer("catalog").Subject(s.Kind, quiet, "quiet").Set("catalog", map[string]any{})
	}
	if !after {
		bring()
	}
	if !failed {
		vs := Verdicts{}
		vs.Put(judged, ids["r1"], Verdict{State: Pass})
		Write(e.Writer("engine"), s, vs, nil)
	}
	if after {
		bring()
	}
	e.Carry(nil, map[string]bool{"engine": failed}, func(string) time.Duration { return time.Hour })
	set, refused := (&pack.Set{}).With([]pack.Brought{{Source: "engine", Pack: p}})
	if len(refused) != 0 {
		t.Fatal(refused)
	}
	ev := judge.Evaluate(e, set, judge.Options{Stage: pack.Board, Params: judge.Merge(set)})
	for _, sv := range ev.Subjects {
		if sv.Key == quiet {
			return sv
		}
	}
	t.Fatal("no verdict on the quiet resource")
	return judge.SubjectVerdict{}
}

func TestAResourceTheEngineDoesNotJudgeIsOutsideInEitherOrder(t *testing.T) {
	for _, after := range []bool{false, true} {
		if sv := pass(t, after, false); !sv.Outside || len(sv.Unchecked) != 0 {
			t.Errorf("brought after the engine wrote %v: outside every rule, got %+v", after, sv)
		}
	}
}

func TestAFailedEngineIsNoData(t *testing.T) {
	sv := pass(t, true, true)
	if sv.Outside || len(sv.Unchecked) != 1 || sv.Unchecked[0].Reason != "The engine was not read for it" {
		t.Errorf("a resource the engine was not read for is no data: %+v", sv)
	}
}
