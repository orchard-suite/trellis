package server

import (
	"net/http/httptest"
	"os"
	"testing"

	"github.com/orchard-suite/platformkit/v3/pagetops"
)

// What each page is for starts at its top, and stays there (ORC-4030).
// PAGE_TOPS=write saves page-tops.json, and PAGE_TOPS_SHOTS=<folder> keeps a
// picture of each page.
func TestPageTops(t *testing.T) {
	board, scores := newHarness(t, fixture), (*harness)(nil)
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
