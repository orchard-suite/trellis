package vantage

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/orchard-suite/trellis/internal/estate"
	"github.com/orchard-suite/trellis/internal/standard"
)

func TestAnExceptionIsAWaiverPerThingItNames(t *testing.T) {
	granted := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	var ex standard.Exception
	ex.ID, ex.Reason, ex.Safeguard, ex.Ends, ex.GrantedBy, ex.Granted = "exception:01J", "the callers ship with it", "the callers ship in the same release", "2026-12-13", "steward@example.com", &granted
	ex.Line.Ref = "ACME-3001"
	ex.Covers.Things = []string{"github/acme/app/v1#GET /v1/builds is gone", "github/acme/app/v2"}
	got := Waivers([]standard.Exception{ex})
	if len(got) != 2 {
		t.Fatalf("%d waivers, want one per thing", len(got))
	}
	end := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	want := estate.Waiver{Line: "ACME-3001", Subject: "github/acme/app/v1", Match: "GET /v1/builds is gone", Reason: ex.Reason, Owner: ex.GrantedBy, Category: estate.Mitigated, Control: ex.Safeguard, GrantedAt: granted, ExpiresAt: end, ReviewAt: end, ID: ex.ID}
	if !reflect.DeepEqual(got[0], want) {
		t.Errorf("waiver %+v\nwant   %+v", got[0], want)
	}
	if got[1].Subject != "github/acme/app/v2" || got[1].Match != "" {
		t.Errorf("a thing with no # bends the line on every finding of the subject: %+v", got[1])
	}
	var none standard.Exception
	none.Line.Ref, none.Ends = "ACME-3001", "2026-12-13"
	if w := Waivers([]standard.Exception{none}); len(w) != 1 || w[0].Subject != "" || w[0].Problem() == "" {
		t.Errorf("an exception that names no thing must not count: %+v", w)
	}
}

func TestAnExceptionThatNamesRulesBendsTheLineOnThoseRulesOnly(t *testing.T) {
	var ex standard.Exception
	body := `{"id":"exception:01K","line":{"ref":"ACME-3001","checkedBy":["security.image.kev","security.image.fresh"]},"rules":["security.image.kev"],"covers":{"things":["a"]},"reason":"r","ends":"2026-12-13","grantedBy":"steward@example.com"}`
	if err := json.Unmarshal([]byte(body), &ex); err != nil {
		t.Fatal(err)
	}
	got := Waivers([]standard.Exception{ex})
	if len(got) != 1 || got[0].Line != "ACME-3001" || !reflect.DeepEqual(got[0].Rules, []string{"security.image.kev"}) {
		t.Errorf("waivers %+v, want one on ACME-3001 narrowed to security.image.kev", got)
	}
}
