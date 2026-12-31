package server

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/orchard-suite/platformkit/v3/pagetops"
	"github.com/orchard-suite/trellis"
	"github.com/orchard-suite/trellis/internal/estate"
	"github.com/orchard-suite/trellis/internal/meter"
	"github.com/orchard-suite/trellis/internal/pack"
	"github.com/orchard-suite/trellis/internal/relay"
	"github.com/orchard-suite/trellis/internal/sources"
)

// busySource is an estate as large as a real one, so the rows of filters at
// a page's top carry real counts.
type busySource struct{}

func (busySource) Collect(ctx context.Context, e *estate.Writer) error {
	for i := range 1200 {
		key := fmt.Sprintf("ghcr.io/example/app-%d:1.0", i)
		_ = e.Subject("image", key, key).Set("scan", map[string]any{"cve_kev": i % 40 / 39, "cve_critical": i % 3, "cve_fixable": i % 5, "epss_max": 0.01})
	}
	for _, kind := range []string{"access_grant", "access_hub", "host", "service", "workload"} {
		_ = e.Subject(kind, "example-"+kind, "example-"+kind)
	}
	return fixtureSource{}.Collect(ctx, e)
}

// What each page is for starts at its top, and stays there (ORC-4030).
// PAGE_TOPS=write saves page-tops.json, and PAGE_TOPS_SHOTS=<folder> keeps a
// picture of each page.
func TestPageTops(t *testing.T) {
	every, err := pack.Load(trellis.Packs(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	busy := sources.Named{Name: "busy", Type: "busy", Source: busySource{}, MaxAge: time.Hour}
	board, scores := newHarnessOn(t, every, relay.Config{Service: meter.Service, Version: "test"}, busy), (*harness)(nil)
	scores, _, _ = scoringHarness(t)
	one, two := httptest.NewServer(board.session), httptest.NewServer(scores.session)
	defer one.Close()
	defer two.Close()
	pagetops.Check(t, pagetops.Config{
		Base:    one.URL,
		Bases:   map[string]string{"scores": two.URL},
		File:    "page-tops.json",
		Headers: map[string]string{"X-Forwarded-Email": "person@example.com", "X-Forwarded-Groups": "Viewer"},
		Views:   pagetops.MustNames(t, "../web/static/app.js", `(?m)^  (\w+): \{ title: '`),
		Write:   os.Getenv("PAGE_TOPS") == "write",
		Shots:   os.Getenv("PAGE_TOPS_SHOTS"),
		Chrome:  os.Getenv("CHROME_PATH"),
	})
}
