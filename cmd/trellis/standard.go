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
	"github.com/orchard-suite/trellis/internal/pack"
	"github.com/orchard-suite/trellis/internal/sources"
	"github.com/orchard-suite/trellis/internal/sources/vantage"
	"github.com/orchard-suite/trellis/internal/standard"
)

// estatePacks is what the board judges with: the standard's edition as
// installed, with the hub's exceptions as a source, when the settings name
// a standard; else packs.on. A folder of trial packs is laid over either.
func estatePacks(ctx context.Context, cfg *config.Config, extra string, count standard.Counter, log *slog.Logger) (board.Packs, *sources.Named, error) {
	var trial *pack.Set
	if extra != "" {
		t, err := pack.Load(os.DirFS(extra), "", nil)
		if err != nil {
			return nil, nil, err
		}
		trial = t
	}
	if cfg.Standard == nil {
		set, err := pack.Load(trellis.Packs(), cfg.Packs.Dir, cfg.Packs.On)
		if err != nil {
			return nil, nil, err
		}
		if trial != nil {
			set.Add(trial)
		}
		return board.Fixed{Set: set}, nil, nil
	}
	lib, err := library(cfg.Packs.Dir)
	if err != nil {
		return nil, nil, err
	}
	client := standard.NewClient(cfg.Standard.URL, cfg.Standard.Token)
	inst, err := standard.NewInstaller(ctx, lib, client, cfg.Standard.Scope, count, log)
	if err != nil {
		return nil, nil, err
	}
	src := &sources.Named{Name: vantage.Name, Type: vantage.Name, MaxAge: sources.DefaultMaxAge, Source: &vantage.Source{Client: client, MaxAge: sources.DefaultMaxAge}}
	if trial != nil {
		return withTrial{inst, trial}, src, nil
	}
	return inst, src, nil
}

// library is every pack trellis can install, with the built-in sets.
func library(dir string) (*standard.Library, error) {
	sets, err := standard.ReadSets(trellis.Sets(), trellis.Packs())
	if err != nil {
		return nil, err
	}
	return standard.NewLibrary(trellis.Packs(), trellis.Fixtures(), dir, sets)
}

// withTrial lays a folder of trial packs over the installed edition.
type withTrial struct {
	*standard.Installer
	trial *pack.Set
}

func (w withTrial) Packs(ctx context.Context) *pack.Set { return w.lay(w.Installer.Packs(ctx)) }
func (w withTrial) Current() *pack.Set                  { return w.lay(w.Installer.Current()) }

func (w withTrial) lay(s *pack.Set) *pack.Set {
	out := &pack.Set{Packs: append([]*pack.Pack{}, s.Packs...), Params: s.Params, Lines: s.Lines, Fed: s.Fed}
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
