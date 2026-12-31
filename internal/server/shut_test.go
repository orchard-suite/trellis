package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/orchard-suite/platformkit/v3/guard/guardtest"

	"github.com/orchard-suite/trellis/internal/door"
)

func TestEveryPortIsShut(t *testing.T) {
	h := newHarness(t, fixture)
	guardtest.Shut(t, h.srv.Session())
	guardtest.Shut(t, h.srv.Machine())
}

func TestTheBoardBelievesOnlyTheHeaderItsProxySets(t *testing.T) {
	h := newHarness(t, fixture)
	gate, err := door.New(door.Config{EmailHeader: "X-Auth-Email", GroupsHeader: "X-Auth-Roles", Roles: []string{"Viewer"}}, h.srv.log)
	if err != nil {
		t.Fatal(err)
	}
	h.srv.gate = gate
	for header, want := range map[string]int{"X-Auth-Email": http.StatusOK, "X-Forwarded-Email": http.StatusUnauthorized} {
		r := httptest.NewRequest("GET", "/v1/board", nil)
		r.Header.Set(header, "person@example.com")
		r.Header.Set("X-Auth-Roles", "Viewer")
		if got := h.do(h.srv.Session(), r).Code; got != want {
			t.Errorf("%s: %d, want %d", header, got, want)
		}
	}
}
