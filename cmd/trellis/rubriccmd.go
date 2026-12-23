package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/orchard-suite/trellis/internal/config"
	"github.com/orchard-suite/trellis/internal/pack"
	"github.com/orchard-suite/trellis/internal/rubric"
	"github.com/orchard-suite/trellis/internal/standard"
)

// runRubric is trellis rubric: render a rubric's document, or print the
// pin an edition takes for it.
func runRubric(args []string) error {
	if len(args) == 0 {
		return errors.New("trellis rubric render|pin file.yaml")
	}
	switch args[0] {
	case "render":
		return runRubricRender(args[1:])
	case "pin":
		return runRubricPin(args[1:])
	}
	return fmt.Errorf("trellis rubric: unknown command %q: render or pin", args[0])
}

func readRubric(fs *flag.FlagSet) (*rubric.Rubric, string, error) {
	if fs.NArg() != 1 {
		return nil, "", errors.New("name one rubric file")
	}
	file := fs.Arg(0)
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, "", err
	}
	r, err := rubric.Parse(data, file)
	return r, file, err
}

// runRubricRender writes the rubric's document as Markdown pages into
// -out: how scoring works, a page per category, and the change log. Each
// coverage criterion lists its lines, as the built-in sets hold them and,
// with -config naming a standard, as the scope's edition does.
func runRubricRender(args []string) error {
	fs := flag.NewFlagSet("rubric render", flag.ContinueOnError)
	out := fs.String("out", ".", "the folder the pages are written into")
	cfgPath := fs.String("config", "", "the settings file whose standard's edition gives the lines; the built-in sets alone when left out")
	if err := fs.Parse(args); err != nil {
		return err
	}
	r, file, err := readRubric(fs)
	if err != nil {
		return err
	}
	if r.Aggregate() {
		if r, err = bindFolder(r, file); err != nil {
			return err
		}
	}
	lines, err := renderLines(*cfgPath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		return err
	}
	for _, p := range rubric.Render(r, filepath.ToSlash(file), lines) {
		path := filepath.Join(*out, p.Path)
		if err := os.WriteFile(path, []byte(p.Text), 0o644); err != nil {
			return err
		}
		fmt.Println(path)
	}
	return nil
}

// bindFolder binds an aggregate to its parts, the rubrics in the folder
// beside its file, as the parts' own titles and documents are rendered.
func bindFolder(r *rubric.Rubric, file string) (*rubric.Rubric, error) {
	dir := filepath.Dir(file)
	all, _, err := rubric.Load(os.DirFS(dir), ".", dir)
	if err != nil {
		return nil, err
	}
	bound, err := rubric.Bind([]*rubric.Rubric{r}, all)
	if err != nil {
		return nil, err
	}
	return bound[0], nil
}

// renderLines are the lines a rendered page lists: the built-in sets', and
// the edition's when the settings file names a standard.
func renderLines(cfgPath string) (map[string][]pack.StandardLine, error) {
	dir := ""
	var cfg *config.Config
	if cfgPath != "" {
		c, err := config.Load(cfgPath)
		if err != nil {
			return nil, err
		}
		cfg, dir = c, c.Packs.Dir
	}
	lib, err := library(dir)
	if err != nil {
		return nil, err
	}
	if cfg == nil || cfg.Standard == nil {
		return lib.StandardLines(nil), nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	ed, err := standard.NewClient(cfg.Standard.URL, cfg.Standard.Token).Edition(ctx, cfg.Standard.Scope)
	if err != nil {
		return nil, fmt.Errorf("the standard's edition: %w", err)
	}
	return lib.StandardLines(ed), nil
}

// runRubricPin prints the pin an edition of the standard takes for the
// rubric, as JSON.
func runRubricPin(args []string) error {
	fs := flag.NewFlagSet("rubric pin", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	r, _, err := readRubric(fs)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(map[string]any{"pack": r.ID, "version": fmt.Sprint(r.Version), "hash": r.Hash, "origin": "estate", "on": true})
}
