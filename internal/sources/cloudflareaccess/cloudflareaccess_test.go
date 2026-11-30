package cloudflareaccess

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/orchard-suite/trellis/internal/estate"
)

func source(t *testing.T, token string) *Source {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer reader" {
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"success":false,"errors":[{"message":"Unauthorized to access requested resource"}]}`)
			return
		}
		if r.URL.Query().Get("page") == "2" {
			_, _ = io.WriteString(w, `{"success":true,"result":[{"id":"t3","name":"analytics","status":"active","policies":[{"effect":"allow","permission_groups":[{"name":"Analytics Read"}]}]}],"result_info":{"total_pages":2}}`)
			return
		}
		_, _ = io.WriteString(w, `{"success":true,"result":[
		 {"id":"t2","name":"dns","status":"active","policies":[{"effect":"allow","permission_groups":[{"name":"DNS Write"},{"name":"Zone Read"}]},{"effect":"deny","permission_groups":[{"name":"Cache Purge"}]}]},
		 {"id":"t1","name":"purge","status":"disabled","policies":[{"effect":"allow","permission_groups":[{"name":"Cache Purge"}]}]}
		],"result_info":{"total_pages":2}}`)
	}))
	t.Cleanup(srv.Close)
	s, err := New(srv.URL, "acct", token, srv.Client(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func edge(t *testing.T, e *estate.Estate, key string) Principal {
	t.Helper()
	s, ok := e.Find("principal", key)
	if !ok {
		t.Fatalf("no principal %s", key)
	}
	raw, _ := json.Marshal(s.Facts["edge_access"].Value)
	var p Principal
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCollect(t *testing.T) {
	e := estate.New(time.Now())
	if err := source(t, "reader").Collect(context.Background(), e.Writer("test")); err != nil {
		t.Fatal(err)
	}
	if n := len(e.Of("principal")); n != 3 {
		t.Fatalf("every page is read: %d tokens", n)
	}
	if d := edge(t, e, "cloudflare/t2"); len(d.Writes) != 1 || d.Writes[0] != "DNS Write" || len(d.Groups) != 2 {
		t.Errorf("dns writes DNS, a read and a denied group do not count: %+v", d)
	}
	if p := edge(t, e, "cloudflare/t1"); p.Status != "disabled" || len(p.Writes) != 1 {
		t.Errorf("purge: %+v", p)
	}
	if a := edge(t, e, "cloudflare/t3"); len(a.Writes) != 0 {
		t.Errorf("analytics only reads: %+v", a)
	}
}

func TestRefusedIsAGap(t *testing.T) {
	e := estate.New(time.Now())
	if err := source(t, "").Collect(context.Background(), e.Writer("test")); err != nil {
		t.Fatalf("a token that cannot list tokens must not fail the run: %v", err)
	}
	if g := e.Gaps(); len(g) != 1 || g[0].Fact != "edge_access" || len(e.Of("principal")) != 0 {
		t.Errorf("gaps %+v", g)
	}
}
