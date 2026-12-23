package azurepolicy

import (
	"fmt"
	"testing"
	"time"

	"github.com/orchard-suite/trellis/internal/estate"
	"github.com/orchard-suite/trellis/internal/judge"
	"github.com/orchard-suite/trellis/internal/pack"
	"github.com/orchard-suite/trellis/internal/rubric"
)

const (
	sqlDef  = "/providers/microsoft.authorization/policydefinitions/sql-audit"
	sqlRule = "azure.sql-audit"
	// others is how many resources Azure Policy read and no policy judges.
	others = 1673
)

func judgedKey(i int) string {
	return fmt.Sprintf("/subscriptions/s/resourcegroups/rg/providers/microsoft.sql/servers/sql-%d", i)
}

func otherKey(i int) string {
	return fmt.Sprintf("/subscriptions/s/resourcegroups/rg/providers/microsoft.sql/servers/sql-%d/databases/master", i)
}

// policyRead is one policy that judges three resources, all compliant.
func policyRead() Read {
	var r Read
	for i := range 3 {
		r.States = append(r.States, State{Resource: judgedKey(i), State: Compliant, Assignment: asgA, Definition: sqlDef, Name: "sql-audit", ManagementGroups: "root"})
	}
	return r
}

// bring writes the resources no policy judges as another source brings
// them, such as Azure Advisor.
func bring(e *estate.Estate) {
	w := e.Writer("azure_advisor")
	for i := range others {
		_ = w.Subject("azure_resource", otherKey(i), "master").Set("azure_advisor", map[string]any{})
	}
}

// settle ends the pass as the board does, once every source has written,
// and judges it.
func settle(t *testing.T, e *estate.Estate, failed map[string]bool, shaped Shaped) (judge.Evaluation, *pack.Set) {
	t.Helper()
	e.Carry(nil, failed, func(string) time.Duration { return time.Hour })
	set, refused := (&pack.Set{}).With([]pack.Brought{{Source: "azure_policy", Pack: shaped.Pack}})
	if len(refused) != 0 {
		t.Fatal(refused)
	}
	return judge.Evaluate(e, set, judge.Options{Stage: pack.Board, Params: judge.Merge(set)}), set
}

func outside(t *testing.T, ev judge.Evaluation, key string) judge.SubjectVerdict {
	t.Helper()
	for _, sv := range ev.Subjects {
		if sv.Key == key {
			return sv
		}
	}
	t.Fatalf("no verdict on %s", key)
	return judge.SubjectVerdict{}
}

// TestAResourceNoPolicyJudgesIsOutsideWhicheverSourceBroughtIt holds a
// resource Azure Policy read and no policy judges to not applicable,
// whether a source brought it before Azure Policy wrote or after.
func TestAResourceNoPolicyJudgesIsOutsideWhicheverSourceBroughtIt(t *testing.T) {
	for _, after := range []bool{false, true} {
		t.Run(map[bool]string{false: "before", true: "after"}[after], func(t *testing.T) {
			shaped := shapeOf(t, policyRead())
			e := estate.New(time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC))
			if !after {
				bring(e)
			}
			Write(e.Writer("azure_policy"), Settings{Kind: "azure_resource", Fact: "azure_policy"}, shaped)
			if after {
				bring(e)
			}
			ev, _ := settle(t, e, nil, shaped)
			if sv := outside(t, ev, otherKey(0)); !sv.Outside || len(sv.Unchecked) != 0 {
				t.Errorf("a resource no policy judges is outside every rule: %+v", sv)
			}
			if sv := outside(t, ev, judgedKey(0)); sv.Outside || sv.Answers[sqlRule] != judge.CheckPass {
				t.Errorf("a judged resource passes: %+v", sv)
			}
		})
	}
}

// TestAFailedReadIsNoDataNeverOutside holds a resource to unknown when
// Azure Policy was not read this pass, with the rule's own reason.
func TestAFailedReadIsNoDataNeverOutside(t *testing.T) {
	shaped := shapeOf(t, policyRead())
	e := estate.New(time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC))
	bring(e)
	ev, _ := settle(t, e, map[string]bool{"azure_policy": true}, shaped)
	sv := outside(t, ev, otherKey(0))
	if sv.Outside || len(sv.Unchecked) != 1 || sv.Unchecked[0].Rule != sqlRule || sv.Unchecked[0].Reason != "Azure Policy was not read for it" {
		t.Errorf("a resource Azure Policy was not read for is no data: %+v", sv)
	}
}

// TestARubricOverAPolicyCountsOnlyWhatItJudges scores a criterion over
// one policy: the three resources it judges, never the ones it does not.
func TestARubricOverAPolicyCountsOnlyWhatItJudges(t *testing.T) {
	shaped := shapeOf(t, policyRead())
	at := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	e := estate.New(at)
	Write(e.Writer("azure_policy"), Settings{Kind: "azure_resource", Fact: "azure_policy"}, shaped)
	bring(e)
	ev, set := settle(t, e, nil, shaped)
	r, err := rubric.Parse([]byte(`
rubric: policy
title: Policy
version: 1
better: higher
max: 100
subject: { kind: organization, key: example }
owner: { kind: team, key: platform }
document: example/policy-rubric
categories:
  - id: data
    title: Data
    weight: 100
    criteria:
      - id: sql-audit
        title: SQL servers are audited
        why: An unaudited server hides who read the data.
        points: 100
        measure: { rules: { pack: azure-policy, rules: [`+sqlRule+`] } }
        bands:
          met: { min: 95 }
        action: Turn on auditing.
        effort: S
changes:
  - { version: 1, date: 2026-12-23, what: The first version., record: EX-0001 }
`), "rubrics/policy.yaml")
	if err != nil {
		t.Fatal(err)
	}
	got := rubric.Read(r, rubric.Input{At: at, Estate: e, Evaluation: &ev, Set: set})
	if len(got) != 1 || !got[0].Known || got[0].Pass != 3 || got[0].Fail != 0 || got[0].Unknown != 0 || got[0].Value != 100 {
		t.Errorf("the criterion reads 3 of 3: %+v", got)
	}
}
