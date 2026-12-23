package standard

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/orchard-suite/trellis/internal/pack"
	"github.com/orchard-suite/trellis/internal/rubric"
)

// Counter counts each install by outcome: installed, refused, unread, or
// kept (a start that serves the kept edition).
type Counter interface {
	Installed(ctx context.Context, outcome string)
}

// Installer keeps the edition trellis judges with. Each pass it reads the
// scope's newest edition and installs it when its hash differs from the
// one installed; an edition it refuses, or a read that fails, leaves the
// installed one in force.
type Installer struct {
	lib    *Library
	client *Client
	scope  string
	count  Counter
	keeper Keeper
	log    *slog.Logger

	mu  sync.Mutex
	cur *Installed
	// kept says cur is the kept edition, served since the live one failed
	// at start; it is tried again each pass, even with the same hash, since
	// the folder may be what changed.
	kept   bool
	status Status
}

// Status is where the standard stands, for the board's page and API.
type Status struct {
	Scope string `json:"scope"`
	// Edition and Hash are the edition in force, "" when the scope has
	// none and the baseline set alone is judged.
	Edition     string    `json:"edition,omitempty"`
	Hash        string    `json:"hash,omitempty"`
	InstalledAt time.Time `json:"installed_at"`
	// Baseline are the baseline set's packs judged because the edition
	// pins none of them.
	Baseline []string `json:"baseline,omitempty"`
	// Fed are the packs the edition names as brought by a source, as
	// pack@source.
	Fed []string `json:"fed,omitempty"`
	// Rubrics are the rubrics the edition pins, as id@vN.
	Rubrics []string `json:"rubrics,omitempty"`
	// Refused is the last edition refused, while it is the newest.
	Refused *Refusal `json:"refused,omitempty"`
	// ReadError is why the last read of the hub failed, "" when it did not.
	ReadError string    `json:"read_error,omitempty"`
	ReadAt    time.Time `json:"read_at"`
	// Degraded says why the board judges by an edition other than the
	// newest one, "" while it judges by the newest: the newest was
	// refused or could not be read, and the one in force is the last that
	// installed, kept across restarts when the board keeps history.
	Degraded string `json:"degraded,omitempty"`
}

// Keeper keeps the last edition that installed, so a restart can serve
// it when the live one will not install. Kept is nil when none is kept.
type Keeper interface {
	Keep(ctx context.Context, scope string, b *Bundle) error
	Kept(ctx context.Context, scope string) (*Bundle, error)
}

// Refusal is an edition trellis would not install, and why.
type Refusal struct {
	Edition string    `json:"edition"`
	Hash    string    `json:"hash"`
	Reason  string    `json:"reason"`
	At      time.Time `json:"at"`
}

// NewInstaller reads and installs scope's edition once. When it cannot,
// it serves the edition keeper kept from the last install that worked,
// marks the board degraded, and keeps trying the live one each pass.
// With nothing kept, it fails: a board that cannot read its standard does
// not know what to judge. keeper may be nil when the board keeps no
// history.
func NewInstaller(ctx context.Context, lib *Library, client *Client, scope string, count Counter, keeper Keeper, log *slog.Logger) (*Installer, error) {
	i := &Installer{lib: lib, client: client, scope: scope, count: count, keeper: keeper, log: log, status: Status{Scope: scope}}
	now := time.Now().UTC()
	ed, err := client.Edition(ctx, scope)
	if err != nil {
		count.Installed(ctx, "unread")
		return i.fallBack(ctx, fmt.Errorf("standard %s: %w", scope, err), func(st *Status) { st.ReadError, st.ReadAt = err.Error(), now })
	}
	in, err := lib.Install(ed)
	if err != nil {
		count.Installed(ctx, "refused")
		refusal := &Refusal{Edition: refOf(ed), Hash: hashOf(ed), Reason: err.Error(), At: now}
		return i.fallBack(ctx, fmt.Errorf("standard %s: %w", scope, err), func(st *Status) { st.Refused, st.ReadAt = refusal, now })
	}
	i.take(ctx, in, ed, now)
	return i, nil
}

// fallBack serves the kept edition after the live one failed at start
// with cause, or fails with it when nothing is kept.
func (i *Installer) fallBack(ctx context.Context, cause error, note func(*Status)) (*Installer, error) {
	if i.keeper == nil {
		return nil, cause
	}
	b, err := i.keeper.Kept(ctx, i.scope)
	if err != nil {
		return nil, fmt.Errorf("%w; and the kept edition could not be read: %v", cause, err)
	}
	if b == nil {
		return nil, fmt.Errorf("%w; and no edition is kept", cause)
	}
	in, err := Restore(b)
	if err != nil {
		return nil, fmt.Errorf("%w; and %v", cause, err)
	}
	i.count.Installed(ctx, "kept")
	i.mu.Lock()
	i.cur, i.kept = in, true
	i.status.Edition, i.status.Hash, i.status.Baseline, i.status.Fed, i.status.InstalledAt = in.Edition, in.Hash, in.Baseline, in.Fed, b.KeptAt
	i.status.Rubrics = rubricRefs(in.Rubrics)
	note(&i.status)
	i.status.Degraded = fmt.Sprintf("judging by the kept edition %s: %v", b.Ref(), cause)
	i.mu.Unlock()
	i.log.ErrorContext(ctx, "the live edition would not install at start; serving the kept edition", "scope", i.scope, "kept", b.Ref(), "kept_at", b.KeptAt, "error", cause)
	return i, nil
}

// Packs reads the scope's edition and installs it when it changed, then
// gives the set in force.
func (i *Installer) Packs(ctx context.Context) *pack.Set {
	now := time.Now().UTC()
	ed, err := i.client.Edition(ctx, i.scope)
	i.mu.Lock()
	i.status.ReadAt = now
	i.status.ReadError = ""
	cur, kept := i.cur, i.kept
	i.mu.Unlock()
	if err != nil {
		i.count.Installed(ctx, "unread")
		i.log.WarnContext(ctx, "the standard could not be read; the installed edition stays", "scope", i.scope, "edition", cur.Edition, "error", err)
		i.mu.Lock()
		i.status.ReadError = err.Error()
		i.status.Degraded = fmt.Sprintf("judging by %s: the standard could not be read: %v", orBaseline(cur.Edition), err)
		i.mu.Unlock()
		return cur.Set
	}
	if hashOf(ed) == cur.Hash && !kept {
		i.mu.Lock()
		i.status.Refused, i.status.Degraded = nil, ""
		i.mu.Unlock()
		return cur.Set
	}
	in, err := i.lib.Install(ed)
	if err != nil {
		i.count.Installed(ctx, "refused")
		i.log.ErrorContext(ctx, "edition refused; the installed edition stays", "scope", i.scope, "refused", refOf(ed), "edition", cur.Edition, "error", err)
		i.mu.Lock()
		i.status.Refused = &Refusal{Edition: refOf(ed), Hash: hashOf(ed), Reason: err.Error(), At: now}
		i.status.Degraded = fmt.Sprintf("judging by %s: %s was refused: %v", orBaseline(cur.Edition), orBaseline(refOf(ed)), err)
		i.mu.Unlock()
		return cur.Set
	}
	i.take(ctx, in, ed, now)
	return in.Set
}

func (i *Installer) take(ctx context.Context, in *Installed, ed *Edition, now time.Time) {
	i.count.Installed(ctx, "installed")
	packs := make([]string, 0, len(in.Set.Packs))
	for _, p := range in.Set.Packs {
		packs = append(packs, p.Ref())
	}
	i.log.InfoContext(ctx, "edition installed", "scope", i.scope, "edition", in.Edition, "hash", in.Hash, "packs", packs, "baseline", in.Baseline, "fed", in.Fed)
	i.mu.Lock()
	i.cur, i.kept = in, false
	i.status.Edition, i.status.Hash, i.status.Baseline, i.status.Fed, i.status.InstalledAt, i.status.Refused = in.Edition, in.Hash, in.Baseline, in.Fed, now, nil
	i.status.Rubrics = rubricRefs(in.Rubrics)
	i.status.ReadAt = now
	i.status.Degraded = ""
	i.mu.Unlock()
	i.keep(ctx, ed, now)
}

// keep stores the edition just installed, so a restart can serve it. A
// failure to keep is logged and changes nothing in force.
func (i *Installer) keep(ctx context.Context, ed *Edition, now time.Time) {
	if i.keeper == nil {
		return
	}
	b, err := i.lib.Bundle(ed, now)
	if err == nil {
		err = i.keeper.Keep(ctx, i.scope, b)
	}
	if err != nil {
		i.log.ErrorContext(ctx, "the installed edition could not be kept; a restart could not serve it", "scope", i.scope, "error", err)
		return
	}
	i.log.InfoContext(ctx, "edition kept", "scope", i.scope, "edition", b.Ref())
}

func orBaseline(ref string) string {
	if ref == "" {
		return "the baseline set"
	}
	return ref
}

// Current is the set in force, without reading the hub.
func (i *Installer) Current() *pack.Set {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.cur.Set
}

// Rubrics are the rubrics the edition in force pins.
func (i *Installer) Rubrics() []*rubric.Rubric {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.cur.Rubrics
}

func rubricRefs(rs []*rubric.Rubric) []string {
	out := make([]string, 0, len(rs))
	for _, r := range rs {
		out = append(out, r.Ref())
	}
	return out
}

// Status is where the standard stands now.
func (i *Installer) Status() Status {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.status
}

func hashOf(ed *Edition) string {
	if ed == nil {
		return ""
	}
	return ed.Hash
}

func refOf(ed *Edition) string {
	if ed == nil {
		return ""
	}
	return ed.Ref()
}
