package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/orchard-suite/trellis"
	"github.com/orchard-suite/trellis/internal/board"
	"github.com/orchard-suite/trellis/internal/config"
	"github.com/orchard-suite/trellis/internal/history"
	"github.com/orchard-suite/trellis/internal/pack"
	"github.com/orchard-suite/trellis/internal/rubric"
	"github.com/orchard-suite/trellis/internal/sources"
	"github.com/orchard-suite/trellis/internal/sources/vantage"
	"github.com/orchard-suite/trellis/internal/standard"
)

// estatePlan is what the board judges and scores with.
type estatePlan struct {
	packs board.Packs
	// exceptions is the standard's source, nil with no standard.
	exceptions *sources.Named
	// rubrics are the rubrics in force, and document where a person reads
	// one's document.
	rubrics  func() []*rubric.Rubric
	document func(*rubric.Rubric) string
}

// estatePacks is what the board judges with: the standard's edition as
// installed, with the hub's exceptions as a source, when the settings name
// a standard; else packs.on. A folder of trial packs is laid over either.
// The rubrics scored are the edition's, or, with no standard, every rubric
// in the packs folder, held to its fixtures at start.
func estatePacks(ctx context.Context, cfg *config.Config, extra string, count standard.Counter, keeper standard.Keeper, log *slog.Logger) (*estatePlan, error) {
	var trial *pack.Set
	if extra != "" {
		t, err := pack.Load(os.DirFS(extra), "", nil)
		if err != nil {
			return nil, err
		}
		trial = t
	}
	lib, err := library(cfg.Packs.Dir)
	if err != nil {
		return nil, err
	}
	if cfg.Standard == nil {
		set, err := pack.Load(trellis.Packs(), cfg.Packs.Dir, cfg.Packs.On)
		if err != nil {
			return nil, err
		}
		set.Standard = lib.StandardLines(nil)
		if trial != nil {
			set.Add(trial)
		}
		all, cases, err := lib.Rubrics()
		if err != nil {
			return nil, err
		}
		rubrics, err := scored(all, cfg.Packs.Rubrics)
		if err != nil {
			return nil, err
		}
		// An aggregate's parts come from the folder; a part the run does
		// not score reads unknown.
		if rubrics, err = rubric.Bind(rubrics, all); err != nil {
			return nil, fmt.Errorf("rubrics refused: %w", err)
		}
		var problems []string
		for _, r := range rubrics {
			problems = append(problems, rubric.Check(r, cases[r.ID])...)
			problems = append(problems, rubric.Refer(r, set)...)
		}
		if len(problems) > 0 {
			return nil, fmt.Errorf("rubrics refused: %s", strings.Join(problems, "; "))
		}
		return &estatePlan{packs: board.Fixed{Set: set}, rubrics: func() []*rubric.Rubric { return rubrics }}, nil
	}
	client := standard.NewClient(cfg.Standard.URL, cfg.Standard.Token)
	inst, err := standard.NewInstaller(ctx, lib, client, cfg.Standard.Scope, count, keeper, log)
	if err != nil {
		return nil, err
	}
	src := &sources.Named{Name: vantage.Name, Type: vantage.Name, MaxAge: sources.DefaultMaxAge, Source: &vantage.Source{Client: client, MaxAge: sources.DefaultMaxAge, Rubrics: inst.Rubrics}}
	plan := &estatePlan{packs: inst, exceptions: src, rubrics: inst.Rubrics, document: func(r *rubric.Rubric) string {
		if r.Document == "" {
			return ""
		}
		return client.DocumentURL(r.Document)
	}}
	if trial != nil {
		plan.packs = withTrial{inst, trial}
	}
	return plan, nil
}

// scored are the folder's rubrics that packs.rubrics names, in its order:
// every one when it is left out. A name the folder lacks refuses the run.
func scored(all []*rubric.Rubric, names *[]string) ([]*rubric.Rubric, error) {
	if names == nil {
		return all, nil
	}
	byID := make(map[string]*rubric.Rubric, len(all))
	for _, r := range all {
		byID[r.ID] = r
	}
	out := make([]*rubric.Rubric, 0, len(*names))
	for _, id := range *names {
		r, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("packs.rubrics: the packs folder has no rubric %s", id)
		}
		out = append(out, r)
	}
	return out, nil
}

// kept keeps the installed edition in the board's history database.
type kept struct{ db *history.Postgres }

func (k kept) Keep(ctx context.Context, scope string, b *standard.Bundle) error {
	data, err := json.Marshal(b)
	if err != nil {
		return err
	}
	return k.db.KeepEdition(ctx, scope, data)
}

func (k kept) Kept(ctx context.Context, scope string) (*standard.Bundle, error) {
	data, err := k.db.KeptEdition(ctx, scope)
	if err != nil || data == nil {
		return nil, err
	}
	var b standard.Bundle
	if err := json.Unmarshal(data, &b); err != nil {
		return nil, fmt.Errorf("the kept edition: %w", err)
	}
	return &b, nil
}

// library is every pack trellis can install, with the built-in sets.
func library(dir string) (*standard.Library, error) {
	return standard.NewLibrary(trellis.Packs(), trellis.Fixtures(), trellis.Sets(), dir)
}

// withTrial lays a folder of trial packs over the installed edition.
type withTrial struct {
	*standard.Installer
	trial *pack.Set
}

func (w withTrial) Packs(ctx context.Context) *pack.Set { return w.lay(w.Installer.Packs(ctx)) }
func (w withTrial) Current() *pack.Set                  { return w.lay(w.Installer.Current()) }

func (w withTrial) lay(s *pack.Set) *pack.Set {
	out := &pack.Set{Packs: append([]*pack.Pack{}, s.Packs...), Params: s.Params, Lines: s.Lines, Fed: s.Fed, Standard: s.Standard}
	out.Add(w.trial)
	return out
}

// runSets prints trellis's built-in sets: each line with the rules that
// check it, and each pack pinned by version and hash with the parameters
// it offers, as an estate adopts them into its standard.
func runSets(args []string) error {
	fs := flag.NewFlagSet("sets", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print the sets as JSON, as an estate adopts them")
	if err := fs.Parse(args); err != nil {
		return err
	}
	sets, err := standard.ReadSets(trellis.Sets(), trellis.Packs())
	if err != nil {
		return err
	}
	pub, err := standard.Publish(sets, trellis.Packs(), version)
	if err != nil {
		return err
	}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string]any{"sets": pub})
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	for _, s := range pub {
		mark := ""
		if s.Baseline {
			mark = " (baseline: a new estate starts with it)"
		}
		fmt.Fprintf(tw, "set %s%s: %s\n", s.ID, mark, s.About)
		for _, p := range s.Pins {
			fmt.Fprintf(tw, "  pack\t%s@%s\t%s\n", p.Pack, p.Version, p.Hash)
		}
		for _, l := range s.Lines {
			fmt.Fprintf(tw, "  line\t%s\t%s %s: %s\t%s\n", s.Ref(l), l.Binding, strings.Join(l.Binds, ", "), l.Line, strings.Join(l.CheckedBy, ", "))
		}
	}
	return tw.Flush()
}
