// Package vantage reads the exceptions a Vantage hub holds, the estate's
// authoritative store of them, as waivers. An exception bends one line of
// the standard on the things it names; the judge sets it aside on the
// rules of the line it names, or on every rule that checks the line when
// it names none. The board makes this source from its
// standard settings, beside the sources it reads in order, and names it
// the authoritative store, so a waiver from any other store counts only
// with an exception behind it.
//
// It also reads the document each rubric in force names, and writes the
// version the document carries beside the rubric's, so the rubrics pack
// can say when the two differ.
package vantage

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/orchard-suite/trellis/internal/estate"
	"github.com/orchard-suite/trellis/internal/rubric"
	"github.com/orchard-suite/trellis/internal/standard"
)

// Name is the source's name, which the judge takes as the authoritative
// store of exceptions.
const Name = "vantage"

// Source reads the hub's exceptions in force. A read that fails keeps the
// last list while it is younger than MaxAge, so a hub that blinks does not
// open every finding an exception covers.
type Source struct {
	Client *standard.Client
	MaxAge time.Duration
	// Rubrics are the rubrics in force, whose documents it reads; nil
	// reads none.
	Rubrics func() []*rubric.Rubric

	mu   sync.Mutex
	last []estate.Waiver
	at   time.Time
}

// Kind is the kind of subject each rubric in force that names a document
// is, keyed by the rubric's id, and Fact the fact it carries.
const (
	Kind = "rubric"
	Fact = "rubric"
)

// Facts says the source writes the rubric fact, beside its waivers.
func (s *Source) Facts() []string { return []string{Fact} }

// Document is the rubric fact: the version installed, and the version the
// document it names carries, 0 when no page carries the rubric's marker.
type Document struct {
	ID              string `json:"id"`
	Version         int    `json:"version"`
	Document        string `json:"document"`
	DocumentVersion int    `json:"document_version"`
	// Page is the page whose marker gave the document's version.
	Page string `json:"page,omitempty"`
}

// Collect adds every exception in force as waivers, and each rubric's
// document version.
func (s *Source) Collect(ctx context.Context, w *estate.Writer) error {
	s.documents(ctx, w)
	exs, err := s.Client.Exceptions(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		if s.last != nil && time.Since(s.at) <= s.MaxAge {
			w.AddWaivers(s.last)
			return fmt.Errorf("exceptions unread, the last read's kept: %w", err)
		}
		return err
	}
	s.last, s.at = Waivers(exs), time.Now()
	w.AddWaivers(s.last)
	return nil
}

// Waivers shapes exceptions into waivers: one per thing each names, which
// is a subject's key on the board, or a key, #, and text the finding's
// detail holds, to bend the line on one finding only. An exception that
// names no thing gives a waiver with no subject, which the board shows as
// not counting, with why. Each ends as its last day ends, and its
// safeguard stands in for the line until then.
func Waivers(exs []standard.Exception) []estate.Waiver {
	var out []estate.Waiver
	for _, ex := range exs {
		base := estate.Waiver{Line: ex.Line.Ref, Rules: ex.Rules, Reason: ex.Reason, Owner: ex.GrantedBy, ID: ex.ID}
		if ex.Granted != nil {
			base.GrantedAt = *ex.Granted
		}
		if day, err := time.Parse(time.DateOnly, ex.Ends); err == nil {
			base.ExpiresAt = day.AddDate(0, 0, 1)
		}
		if ex.Safeguard != "" {
			base.Category, base.Control, base.ReviewAt = estate.Mitigated, ex.Safeguard, base.ExpiresAt
		}
		if len(ex.Covers.Things) == 0 {
			out = append(out, base)
			continue
		}
		for _, thing := range ex.Covers.Things {
			wv := base
			wv.Subject, wv.Match, _ = strings.Cut(thing, "#")
			out = append(out, wv)
		}
	}
	return out
}

// documents writes, for each rubric in force that names a document, the
// version the document's pages carry. A document that cannot be read is a
// miss on its rubric, never a version.
func (s *Source) documents(ctx context.Context, w *estate.Writer) {
	if s.Rubrics == nil {
		return
	}
	for _, r := range s.Rubrics() {
		if r.Document == "" {
			continue
		}
		h := w.Subject(Kind, r.ID, r.Title)
		doc, err := ReadDocument(ctx, s.Client, r)
		if err != nil {
			h.Miss(Fact, err.Error())
			continue
		}
		_ = h.Set(Fact, doc)
	}
}

// Pager reads a document's pages.
type Pager interface {
	Pages(ctx context.Context, doc string) ([]string, error)
	Page(ctx context.Context, doc, path string) (string, error)
}

// ReadDocument finds the version of r a document's pages carry: the
// marker trellis rubric render writes at the top of every page.
func ReadDocument(ctx context.Context, c Pager, r *rubric.Rubric) (Document, error) {
	out := Document{ID: r.ID, Version: r.Version, Document: r.Document}
	paths, err := c.Pages(ctx, r.Document)
	if err != nil {
		return out, err
	}
	// The index page carries the marker first, so it is read first.
	for i, p := range paths {
		if strings.HasSuffix(p, "index.md") {
			paths[0], paths[i] = paths[i], paths[0]
			break
		}
	}
	for _, p := range paths {
		text, err := c.Page(ctx, r.Document, p)
		if err != nil {
			return out, err
		}
		if v, ok := rubric.MarkedVersion(text, r.ID); ok {
			out.DocumentVersion, out.Page = v, p
			return out, nil
		}
	}
	return out, nil
}
