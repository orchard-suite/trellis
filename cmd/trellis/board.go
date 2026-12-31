package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/orchard-suite/platformkit/v3/annals"

	"github.com/orchard-suite/trellis"
	"github.com/orchard-suite/trellis/internal/azure"
	"github.com/orchard-suite/trellis/internal/board"
	"github.com/orchard-suite/trellis/internal/config"
	"github.com/orchard-suite/trellis/internal/gate"
	"github.com/orchard-suite/trellis/internal/history"
	"github.com/orchard-suite/trellis/internal/judge"
	"github.com/orchard-suite/trellis/internal/meter"
	"github.com/orchard-suite/trellis/internal/obs"
	"github.com/orchard-suite/trellis/internal/pack"
	"github.com/orchard-suite/trellis/internal/relay"
	"github.com/orchard-suite/trellis/internal/rubric"
	"github.com/orchard-suite/trellis/internal/server"
	"github.com/orchard-suite/trellis/internal/sinks/webhook"
	"github.com/orchard-suite/trellis/internal/sources"
	_ "github.com/orchard-suite/trellis/internal/sources/all"
	"github.com/orchard-suite/trellis/internal/sources/orrery"
	"github.com/orchard-suite/trellis/internal/standard"
)

func configPath(fs *flag.FlagSet) *string {
	return fs.String("config", env("TRELLIS_CONFIG", "/etc/trellis/config.yaml"), "the board's settings file")
}

func runServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	path := configPath(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	return runBoard(*path, "", false)
}

func runOnce(args []string) error {
	fs := flag.NewFlagSet("once", flag.ContinueOnError)
	path := configPath(fs)
	drafts := fs.String("packs-dir", "", "a folder of packs to try on the estate, beside the configured ones")
	if err := fs.Parse(args); err != nil {
		return err
	}
	return runBoard(*path, *drafts, true)
}

// runBoard judges the estate: once, printing the pass, or on a schedule
// behind the board's two ports.
func runBoard(path, extraPacks string, once bool) error {
	log := obs.NewLogger(os.Stdout, meter.Service, version, obs.ParseLevel(os.Getenv("LOG_LEVEL")))
	if limit := fitMemory(); limit > 0 {
		log.Info("heap fitted to the container", "limit_bytes", limit)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	shutdown, err := obs.Setup(ctx, meter.Service, version)
	if err != nil {
		return err
	}
	fail := func(err error) error { return errors.Join(err, shutdown(context.Background())) }
	metrics, err := meter.New()
	if err != nil {
		return fail(err)
	}
	// History opens first: it keeps the last edition that installed, which
	// the standard serves when the live one will not install at start.
	var hist *history.Postgres
	var keeper standard.Keeper
	if h := cfg.History; h != nil && !once {
		if hist, err = openHistory(ctx, h); err != nil {
			return fail(err)
		}
		defer hist.Close()
		keeper = kept{hist}
	}
	plan, err := estatePacks(ctx, cfg, extraPacks, metrics, keeper, log)
	if err != nil {
		return fail(err)
	}
	packs, exceptions := plan.packs, plan.exceptions
	set := packs.Current()
	opts, err := cfg.Options(judge.Merge(set))
	if err != nil {
		return fail(err)
	}
	srcs, err := buildSources(cfg, log)
	if err != nil {
		return fail(err)
	}
	if exceptions != nil {
		for _, s := range srcs {
			if s.Name == exceptions.Name {
				return fail(fmt.Errorf("a source is named %s, the name the standard's exceptions take; give it another", s.Name))
			}
		}
		srcs = append(srcs, *exceptions)
		opts.Exceptions = exceptions.Name
		log.Info("the standard is read from vantage", "url", cfg.Standard.URL, "scope", cfg.Standard.Scope)
	}

	var sinks []board.Sink
	var hub *orrery.Client
	if o := cfg.Sinks.Orrery; o != nil && !once {
		hub = orrery.NewClient(o.URL, o.Token, log)
		sink, err := orrery.NewSink(hub, cfg.PublicURL, trellis.Blueprints, o.Write, o.Scorecards, func() []string { return linked(srcs) }, metrics, log)
		if err != nil {
			return fail(err)
		}
		sink.UseRubricCards(o.RubricScorecards)
		sinks = append(sinks, board.Sink{Name: "orrery", Push: sink.Push})
		log.Info("findings will be written to orrery", "url", o.URL)
	}
	if w := cfg.Sinks.Webhook; w != nil && !once {
		if w.URL == "" {
			return fail(errors.New("the webhook sink needs url"))
		}
		sinks = append(sinks, board.Sink{Name: "webhook", Push: webhook.New(w.URL, w.Token, cfg.Estate, metrics, log).Push})
	}
	b := board.New(srcs, packs, opts, metrics, log, sinks...)
	for _, u := range board.Unwritten(set, board.Written(srcs)) {
		log.Warn("rule reads facts no source writes; it can only answer no data", "rule", u.Rule, "facts", strings.Join(u.Facts, ","))
	}
	scores := rubric.Keeper(&rubric.Memory{})
	if hist != nil {
		scores = hist
	}
	b.Score(board.Scoring{Rubrics: plan.rubrics, Keeper: scores, Document: plan.document})
	if hist != nil {
		b.Record(history.Recorder(hist, history.Window), hist.Opened)
		go keepPruned(ctx, hist, cfg.History.RetentionDays, log)
		log.Info("history is kept", "sign_in", cfg.History.SignIn, "retention_days", cfg.History.RetentionDays)
	}

	if once {
		printOnce(os.Stdout, b.Refresh(ctx))
		return shutdown(context.Background())
	}

	rel, err := relay.NewRelay(relay.Config{Service: meter.Service, Version: version, URL: cfg.BrowserTelemetry.URL, Key: cfg.BrowserTelemetry.Key}, log)
	if err != nil {
		return fail(err)
	}
	var past server.History
	if hist != nil {
		past = hist
	}
	callers, err := cfg.Machine.Tokens(cfg.Dir)
	if err != nil {
		return fail(err)
	}
	srv, err := server.New(server.Config{PublicURL: cfg.PublicURL, Estate: cfg.Estate, SignIn: cfg.SignIn, Version: version, Callers: callers, AddressHeader: os.Getenv("CLIENT_ADDRESS_HEADER")}, b, rel, log, b.Check, past)
	if err != nil {
		return fail(err)
	}
	if cfg.Gate != nil {
		j, err := newJudge(cfg, "", log)
		if err != nil {
			return fail(err)
		}
		b.Then(j.catalog.Update)
		srv.UseJudge(j.Judge, metrics)
		log.Info("the judge is on", "packs", j.Pack(), "annals", cfg.Gate.Annals != nil, "safe_paths", cfg.Gate.SafePaths, "limit", gate.Limit.String())
	} else {
		log.Info("the judge is off: the settings have no gate")
	}
	go b.Run(ctx, time.Duration(cfg.Refresh))

	listeners := []struct {
		addr    string
		handler http.Handler
	}{
		{cfg.Listen.Session, obs.Handler(srv.Session(), "session")},
		{cfg.Listen.Machine, obs.Handler(srv.Machine(), "machine")},
		{cfg.Listen.Control, srv.Control()},
	}
	if cfg.Listen.Profile != "" {
		listeners = append(listeners, struct {
			addr    string
			handler http.Handler
		}{cfg.Listen.Profile, obs.Profiler()})
		log.Info("profiles are served", "listen", cfg.Listen.Profile)
	}
	errs := make(chan error, len(listeners))
	servers := make([]*http.Server, 0, len(listeners))
	for _, l := range listeners {
		hs := &http.Server{Addr: l.addr, Handler: l.handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
		servers = append(servers, hs)
		go func() {
			if err := hs.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errs <- err
			}
		}()
	}
	names := make([]string, 0, len(srcs))
	for _, s := range srcs {
		names = append(names, s.Name)
	}
	on := make([]string, 0, len(set.Packs))
	for _, p := range set.Packs {
		on = append(on, p.Ref())
	}
	log.Info("trellis started", "estate", cfg.Estate, "public_url", cfg.PublicURL, "sources", strings.Join(names, ","), "packs", strings.Join(on, ","), "refresh_interval", time.Duration(cfg.Refresh).String(), "machine", cfg.Listen.Machine, "callers", len(callers), "control", cfg.Listen.Control)

	select {
	case <-ctx.Done():
	case err = <-errs:
	}
	log.Info("trellis stopping")
	done, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	for _, hs := range servers {
		_ = hs.Shutdown(done)
	}
	return errors.Join(err, shutdown(done))
}

// openHistory connects to the history database, signing in as the pod's
// workload identity when it says azure.
func openHistory(ctx context.Context, h *config.History) (*history.Postgres, error) {
	var token history.TokenFunc
	if h.SignIn == "azure" {
		id, err := azure.IdentityFromEnv()
		if err != nil {
			return nil, fmt.Errorf("history: %w", err)
		}
		token = func(ctx context.Context) (string, error) { return azure.SignIn(ctx, id, azure.PostgresScope) }
	}
	return history.Open(ctx, h.URL, token)
}

// keepPruned drops history older than the retention once a day.
func keepPruned(ctx context.Context, h *history.Postgres, days int, log *slog.Logger) {
	t := time.NewTicker(24 * time.Hour)
	defer t.Stop()
	for {
		cutoff := time.Now().UTC().AddDate(0, 0, -days)
		if err := h.Prune(ctx, cutoff); err != nil {
			log.ErrorContext(ctx, "history prune failed", "error", err)
		} else {
			log.InfoContext(ctx, "history pruned", "older_than", cutoff.Format(time.DateOnly))
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// judgeOf is a judge from the settings, with the catalog it reads things
// from, which the board fills after each pass.
type judgeOf struct {
	*gate.Judge
	catalog *gate.Catalog
	annals  *annals.Client
}

// newJudge makes the judge the settings' gate describes: the base gate pack
// and the estate's gate packs in packs.dir, and for a trial the gate packs
// of a folder more, beside them.
func newJudge(cfg *config.Config, extra string, log *slog.Logger) (*judgeOf, error) {
	g := cfg.Gate
	set, err := pack.LoadGate(trellis.Packs(), cfg.Packs.Dir, g.Packs)
	if err != nil {
		return nil, err
	}
	if extra != "" {
		trial, err := pack.ReadAll(os.DirFS(extra), "")
		if err != nil {
			return nil, err
		}
		more := &pack.Set{}
		for _, p := range trial {
			if p.ID == pack.BaseGate {
				return nil, fmt.Errorf("%s: no pack replaces the base gate pack %s", extra, pack.BaseGate)
			}
			if p.Gate() {
				more.Packs = append(more.Packs, p)
			}
		}
		sort.Slice(more.Packs, func(i, k int) bool { return more.Packs[i].ID < more.Packs[k].ID })
		set.Add(more)
	}
	out := &judgeOf{catalog: gate.NewCatalog(g.SafePaths)}
	s := gate.Settings{Approvers: g.DefaultApprovers, Catalog: out.catalog, Version: version, Log: log}
	if a := g.Annals; a != nil {
		out.annals = annals.New(a.URL, a.Token, meter.Service)
		s.Proofs = out.annals
	}
	if out.Judge, err = gate.New(set, s); err != nil {
		return nil, err
	}
	return out, nil
}

// linked is every list a catalog source maps that its hub has now, which a
// finding may link to.
func linked(srcs []sources.Named) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range srcs {
		l, ok := s.Source.(interface{ Linked() []string })
		if !ok {
			continue
		}
		for _, bp := range l.Linked() {
			if !seen[bp] {
				seen[bp] = true
				out = append(out, bp)
			}
		}
	}
	sort.Strings(out)
	return out
}

// buildSources makes each configured source, in order, through the
// registry. Two sources may not share a name: facts are stamped with it.
func buildSources(cfg *config.Config, log *slog.Logger) ([]sources.Named, error) {
	var out []sources.Named
	seen := map[string]bool{}
	for i := range cfg.Sources {
		n, err := sources.Build(&cfg.Sources[i], sources.Env{Log: log, Dir: cfg.Dir})
		if err != nil {
			return nil, err
		}
		if seen[n.Name] {
			return nil, fmt.Errorf("two sources are named %s; give one a name", n.Name)
		}
		seen[n.Name] = true
		out = append(out, n)
	}
	return out, nil
}

// printOnce writes a one-pass summary.
func printOnce(w io.Writer, snap *board.Snapshot) {
	ev := snap.Evaluation
	share := "n/a"
	if c := ev.Estate.Conformant; c != nil {
		share = fmt.Sprintf("%.1f%%", *c)
	}
	byState := map[judge.State]int{}
	for _, f := range ev.Findings {
		byState[f.State]++
	}
	fmt.Fprintf(w, "estate: %s, %s conformant (%d open, %d overdue, %d waived, %d announced, %d draft, %d unchecked, %d subjects, %s)\n", ev.Estate.Level, share, byState[judge.Open], ev.Estate.Overdue, byState[judge.Waived], byState[judge.Announced], byState[judge.Draft], ev.Estate.Unchecked, len(ev.Subjects), snap.Took.Round(time.Millisecond))
	for _, r := range snap.Runs {
		fmt.Fprintf(w, "source %-12s %-6s %8s missed=%d carried=%d %s\n", r.Source, r.Outcome, r.Duration.Round(time.Millisecond), r.Missed, r.Carried, r.Error)
		for _, g := range r.Gaps {
			fmt.Fprintf(w, "source %-12s unread %s.%s: %s\n", r.Source, g.Kind, g.Fact, g.Reason)
		}
	}
	for _, p := range ev.Packs {
		fmt.Fprintf(w, "pack %-11s %-6s %-5s subjects=%d red=%d amber=%d green=%d grey=%d findings=%d overdue=%d waived=%d unchecked=%d\n", p.Pack, p.State, p.Level, p.Subjects, p.Red, p.Amber, p.Green, p.Grey, p.Findings, p.Overdue, p.Waived, p.Unchecked)
	}
	for _, k := range ev.Kinds {
		fmt.Fprintf(w, "kind %-11s %-5s subjects=%d red=%d amber=%d green=%d grey=%d findings=%d\n", k.Kind, k.Level, k.Subjects, k.Red, k.Amber, k.Green, k.Grey, k.Findings)
	}
	for _, p := range ev.Pillars {
		fmt.Fprintf(w, "pillar %-26s %-5s subjects=%d findings=%d waived=%d\n", p.Pillar, p.Level, p.Subjects, p.Findings, p.Waived)
	}
	for _, o := range ev.Owners {
		owner := o.Owner
		if owner == "" {
			owner = "(no owner)"
		}
		fmt.Fprintf(w, "owner %-20s %-5s subjects=%d findings=%d overdue=%d\n", owner, o.Level, o.Subjects, o.Findings, o.Overdue)
	}
	for _, r := range ev.Rules {
		if r.Fail+r.NoData+r.Waived == 0 && len(r.Unwritten) == 0 {
			continue
		}
		fmt.Fprintf(w, "rule %-30s %-9s pass=%d fail=%d nodata=%d na=%d waived=%d carried=%d %s\n", r.Rule, r.Phase, r.Pass, r.Fail, r.NoData, r.NA, r.Waived, r.Carried, strings.Join(r.Unwritten, ","))
	}
	for _, f := range ev.Findings {
		if f.State == judge.Draft || f.State == judge.Announced {
			fmt.Fprintf(w, "%-9s %-29s %s: %s\n", f.State, f.Rule, f.Subject, f.Detail)
		}
	}
	for _, wv := range ev.Waivers {
		if wv.Status == judge.WaiverRejected {
			fmt.Fprintf(w, "waiver ignored %s: %s\n", wv.Key(), wv.Problem)
		}
	}
	for _, d := range snap.Scores {
		s := d.Score
		fmt.Fprintf(w, "rubric %s v%d %s/%s (better %s) evidence=%s%% weakest=%s", s.Rubric, s.Version, num(s.Total), num(s.Max), s.Better, num(s.Evidence), s.Weakest)
		if s.Provisional {
			fmt.Fprintf(w, " provisional: %s", strings.Join(s.ProvisionalWhy, "; "))
		}
		fmt.Fprintln(w)
		for _, c := range s.Categories {
			if c.Flagged {
				fmt.Fprintf(w, "flagged %s evidence=%s%% under %s%%\n", c.ID, num(c.Evidence), num(s.FlagBelow))
			}
		}
		for _, c := range s.Criteria {
			measure := "unknown"
			if c.Measure != nil {
				measure = num(*c.Measure) + c.Unit
			}
			fmt.Fprintf(w, "criterion %-28s %-8s %s/%s measure=%s %s\n", c.ID, c.Shown(), num(c.Points), num(c.Max), measure, c.Reading.Reason)
		}
		for i, a := range d.Actions.Actions {
			fmt.Fprintf(w, "action %d %-28s gain=%s what_if=%s effort=%s: %s\n", i+1, a.Criterion, num(a.Gain), num(a.WhatIf), a.Effort, a.Action)
		}
		for i, a := range d.Actions.Measure {
			fmt.Fprintf(w, "measure %d %-27s evidence_gain=%s what_if=%s effort=%s: %s\n", i+1, a.Criterion, num(a.EvidenceGain), num(a.WhatIf), a.Effort, a.Action)
		}
	}
}

func num(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
