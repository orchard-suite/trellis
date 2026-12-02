package kubernetes

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestAClientInTheClusterReadsItsTokenFileBeforeEachRequest(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Header.Get("Authorization"))
		w.Write([]byte(`{"items":[]}`))
	}))
	defer srv.Close()

	file := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(file, []byte("first\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := &Client{base: srv.URL, tokenFile: file, http: srv.Client()}

	var out []map[string]any
	if err := c.List(context.Background(), "/api/v1/pods", &out); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("second\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := c.List(context.Background(), "/api/v1/pods", &out); err != nil {
		t.Fatal(err)
	}

	want := []string{"Bearer first", "Bearer second"}
	if len(seen) != 2 || seen[0] != want[0] || seen[1] != want[1] {
		t.Fatalf("authorization headers = %v, want %v", seen, want)
	}
}

func TestAClientGivenATokenKeepsIt(t *testing.T) {
	var seen string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Header.Get("Authorization")
		w.Write([]byte(`{"items":[]}`))
	}))
	defer srv.Close()

	c := &Client{base: srv.URL, token: "given", http: srv.Client()}
	var out []map[string]any
	if err := c.List(context.Background(), "/api/v1/pods", &out); err != nil {
		t.Fatal(err)
	}
	if seen != "Bearer given" {
		t.Fatalf("authorization = %q", seen)
	}
}
