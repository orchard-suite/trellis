package standard

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/orchard-suite/trellis/internal/pack"
)

// Counter counts each install by outcome: installed, refused, or unread.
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
	log    *slog.Logger

	mu     sync.Mutex
	cur    *Installed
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
	// Refused is the last edition refused, while it is the newest.
	Refused *Refusal `json:"refused,omitempty"`
	// ReadError is why the last read of the hub failed, "" when it did not.
	ReadError string    `json:"read_error,omitempty"`
	ReadAt    time.Time `json:"read_at"`
}

// Refusal is an edition trellis would not install, and why.
type Refusal struct {
	Edition string    `json:"edition"`
	Hash    string    `json:"hash"`
	Reason  string    `json:"reason"`
	At      time.Time `json:"at"`
}

// NewInstaller reads and installs scope's edition once, and fails when it
// cannot: a board that cannot read its standard does not know what to
// judge.
func NewInstaller(ctx context.Context, lib *Library, client *Client, scope string, count Counter, log *slog.Logger) (*Installer, error) {
	i := &Installer{lib: lib, client: client, scope: scope, count: count, log: log, status: Status{Scope: scope}}
	ed, err := client.Edition(ctx, scope)
	if err != nil {
		count.Installed(ctx, "unread")
		return nil, fmt.Errorf("standard %s: %w", scope, err)
	}
	in, err := lib.Install(ed)
	if err != nil {
		count.Installed(ctx, "refused")
		return nil, fmt.Errorf("standard %s: %w", scope, err)
	}
	i.take(ctx, in, time.Now().UTC())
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
	cur := i.cur
	i.mu.Unlock()
	if err != nil {
		i.count.Installed(ctx, "unread")
		i.log.WarnContext(ctx, "the standard could not be read; the installed edition stays", "scope", i.scope, "edition", cur.Edition, "error", err)
		i.mu.Lock()
		i.status.ReadError = err.Error()
		i.mu.Unlock()
		return cur.Set
	}
	if hashOf(ed) == cur.Hash {
		i.mu.Lock()
		i.status.Refused = nil
		i.mu.Unlock()
		return cur.Set
	}
	in, err := i.lib.Install(ed)
	if err != nil {
		i.count.Installed(ctx, "refused")
		i.log.ErrorContext(ctx, "edition refused; the installed edition stays", "scope", i.scope, "refused", refOf(ed), "edition", cur.Edition, "error", err)
		i.mu.Lock()
		i.status.Refused = &Refusal{Edition: refOf(ed), Hash: hashOf(ed), Reason: err.Error(), At: now}
		i.mu.Unlock()
		return cur.Set
	}
	i.take(ctx, in, now)
	return in.Set
}

func (i *Installer) take(ctx context.Context, in *Installed, now time.Time) {
	i.count.Installed(ctx, "installed")
	packs := make([]string, 0, len(in.Set.Packs))
	for _, p := range in.Set.Packs {
		packs = append(packs, p.Ref())
	}
	i.log.InfoContext(ctx, "edition installed", "scope", i.scope, "edition", in.Edition, "hash", in.Hash, "packs", packs, "baseline", in.Baseline, "fed", in.Fed)
	i.mu.Lock()
	defer i.mu.Unlock()
	i.cur = in
	i.status.Edition, i.status.Hash, i.status.Baseline, i.status.Fed, i.status.InstalledAt, i.status.Refused = in.Edition, in.Hash, in.Baseline, in.Fed, now, nil
	i.status.ReadAt = now
}

// Current is the set in force, without reading the hub.
func (i *Installer) Current() *pack.Set {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.cur.Set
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
