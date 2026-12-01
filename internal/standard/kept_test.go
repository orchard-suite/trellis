package standard

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/orchard-suite/trellis/internal/pack"
)

// memKeeper keeps bundles in memory, as JSON, the way the board's history
// does.
type memKeeper struct {
	mu   sync.Mutex
	kept map[string][]byte
}

func (k *memKeeper) Keep(_ context.Context, scope string, b *Bundle) error {
	data, err := json.Marshal(b)
	if err != nil {
		return err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.kept[scope] = data
	return nil
}

func (k *memKeeper) Kept(_ context.Context, scope string) (*Bundle, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	data, ok := k.kept[scope]
	if !ok {
		return nil, nil
	}
	var b Bundle
	return &b, json.Unmarshal(data, &b)
}

// hub answers one scope's edition, which the test changes as it goes.
type hub struct {
	mu  sync.Mutex
	ed  map[string]any
	srv *httptest.Server
}

func newHub(t *testing.T) *hub {
	h := &hub{}
	h.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		h.mu.Lock()
		defer h.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"edition": h.ed})
	}))
	t.Cleanup(h.srv.Close)
	return h
}

func (h *hub) publish(version int, hash string, pins ...Pin) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ed = map[string]any{"scope": "organization:acme", "version": version, "state": "published", "hash": hash, "body": map[string]any{"packs": pins, "lines": []map[string]any{{"ref": "ACME-3001", "position": map[string]any{"line": "Every clock says what it is for.", "binding": "must", "checked_by": []string{"clocks"}}}}}}
}

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func TestAKeptEditionIsMadeAgainWithoutItsFolder(t *testing.T) {
	dir, p := estatePack(t, true)
	sec := pin(t, "security")
	sec.Parameters = map[string]any{"epss_warn": 0.9}
	ed := &Edition{Scope: "estate", Version: 4, Hash: "sha256:four", Packs: []Pin{p, sec}, Lines: []Line{{Ref: "ACME-3001", Text: "Every clock says what it is for.", CheckedBy: []string{"clocks"}}}}
	l := lib(t, dir)
	want, err := l.Install(ed)
	if err != nil {
		t.Fatal(err)
	}
	b, err := l.Bundle(ed, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	// A board's disk may be read only: the restore writes nothing.
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "no-such-folder"))
	got, err := Restore(b)
	if err != nil {
		t.Fatalf("the kept edition was not made again: %v", err)
	}
	if strings.Join(ids(got.Set), ",") != strings.Join(ids(want.Set), ",") || got.Edition != "estate@4" {
		t.Fatalf("restored %v %s, want %v", ids(got.Set), got.Edition, ids(want.Set))
	}
	if got.Set.Params["security"]["epss_warn"] != 0.9 || got.Set.Lines["clock.unnamed"][0].Ref != "ACME-3001" {
		t.Fatalf("restored params %v lines %v", got.Set.Params["security"], got.Set.Lines["clock.unnamed"])
	}
	c, _ := got.Set.Pack("clocks")
	if c.Source != "kept/clocks.yaml" || c.Hash != p.Hash {
		t.Fatalf("restored clocks from %q at %s", c.Source, c.Hash)
	}
}

func TestARefusedStartServesTheKeptEdition(t *testing.T) {
	dir, good := estatePack(t, true)
	h := newHub(t)
	h.publish(1, "sha256:one", good)
	keeper := &memKeeper{kept: map[string][]byte{}}
	c := &counter{}
	if _, err := NewInstaller(context.Background(), lib(t, dir), NewClient(h.srv.URL, "tok"), "organization:acme", c, keeper, quiet()); err != nil {
		t.Fatal(err)
	}
	// The hub pins a hash the folder does not have yet, and the board
	// restarts.
	ahead := good
	ahead.Hash = "sha256:" + strings.Repeat("a", 64)
	h.publish(2, "sha256:two", ahead)
	if _, err := NewInstaller(context.Background(), lib(t, dir), NewClient(h.srv.URL, "tok"), "organization:acme", c, nil, quiet()); err == nil {
		t.Fatal("with nothing kept, a refused start must stop the board")
	}
	inst, err := NewInstaller(context.Background(), lib(t, dir), NewClient(h.srv.URL, "tok"), "organization:acme", c, keeper, quiet())
	if err != nil {
		t.Fatalf("a refused start with an edition kept did not serve it: %v", err)
	}
	st := inst.Status()
	if st.Edition != "organization:acme@1" || st.Refused == nil || st.Refused.Edition != "organization:acme@2" || !strings.Contains(st.Degraded, "kept edition organization:acme@1") {
		t.Fatalf("status %+v, want edition 1 kept, 2 refused, and the board degraded", st)
	}
	if _, ok := inst.Current().Pack("clocks"); !ok {
		t.Fatal("the kept edition's packs are not judged")
	}
	// The file lands: the next pass installs the live edition.
	body, err := os.ReadFile(filepath.Join(dir, "clocks.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	body = append(body, []byte("# landed\n")...)
	if err := os.WriteFile(filepath.Join(dir, "clocks.yaml"), body, 0o644); err != nil {
		t.Fatal(err)
	}
	landed := good
	landed.Hash = pack.Hash(body)
	h.publish(3, "sha256:three", landed)
	inst.Packs(context.Background())
	if st := inst.Status(); st.Edition != "organization:acme@3" || st.Degraded != "" || st.Refused != nil {
		t.Fatalf("status %+v, want edition 3 in force and the board whole", st)
	}
	if b, _ := keeper.Kept(context.Background(), "organization:acme"); b == nil || b.Ref() != "organization:acme@3" {
		t.Fatalf("kept %v, want edition 3", b)
	}
	if strings.Join(c.got, ",") != "installed,refused,refused,kept,installed" {
		t.Fatalf("counted %v", c.got)
	}
}

func TestAKeptEditionIsTriedAgainWhenOnlyTheFolderChanged(t *testing.T) {
	dir, good := estatePack(t, true)
	h := newHub(t)
	h.publish(1, "sha256:one", good)
	keeper := &memKeeper{kept: map[string][]byte{}}
	c := &counter{}
	if _, err := NewInstaller(context.Background(), lib(t, dir), NewClient(h.srv.URL, "tok"), "organization:acme", c, keeper, quiet()); err != nil {
		t.Fatal(err)
	}
	// The file changes before its pin, and the board restarts on it.
	path := filepath.Join(dir, "clocks.yaml")
	body, _ := os.ReadFile(path)
	if err := os.WriteFile(path, append(body, []byte("# early\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	inst, err := NewInstaller(context.Background(), lib(t, dir), NewClient(h.srv.URL, "tok"), "organization:acme", c, keeper, quiet())
	if err != nil {
		t.Fatal(err)
	}
	inst.Packs(context.Background())
	if st := inst.Status(); st.Degraded == "" {
		t.Fatal("the same edition's hash must not clear a board that serves its kept copy while the folder still disagrees")
	}
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
	inst.Packs(context.Background())
	if st := inst.Status(); st.Degraded != "" {
		t.Fatalf("status %+v, want the board whole once the folder agrees", st)
	}
}
