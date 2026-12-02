// Package vantage reads the exceptions a Vantage hub holds, the estate's
// authoritative store of them, as waivers. An exception bends one line of
// the standard on the things it names; the judge sets it aside on the
// rules of the line it names, or on every rule that checks the line when
// it names none. The board makes this source from its
// standard settings, beside the sources it reads in order, and names it
// the authoritative store, so a waiver from any other store counts only
// with an exception behind it.
package vantage

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/orchard-suite/trellis/internal/estate"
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

	mu   sync.Mutex
	last []estate.Waiver
	at   time.Time
}

// Facts says the source writes no facts: only waivers.
func (s *Source) Facts() []string { return []string{} }

// Collect adds every exception in force as waivers.
func (s *Source) Collect(ctx context.Context, w *estate.Writer) error {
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
