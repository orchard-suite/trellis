package standard

import (
	"bytes"
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/orchard-suite/trellis/internal/pack"
)

// Set is one of trellis's built-in sets: lines of best practice, each
// with the rules that check it, and the packs those rules are in. The
// baseline set is how a new estate is judged at its top scope until its
// standard pins its packs; every other set is offered.
type Set struct {
	ID    string `yaml:"set" json:"set"`
	Title string `yaml:"title" json:"title"`
	About string `yaml:"about" json:"about"`
	// Baseline says this is the set a new estate starts with. One set is.
	Baseline bool      `yaml:"baseline" json:"baseline,omitempty"`
	Packs    []string  `yaml:"packs" json:"-"`
	Lines    []SetLine `yaml:"lines" json:"lines"`
}

// SetLine is one line a set offers, written as a position the estate's
// standard can adopt.
type SetLine struct {
	ID        string   `yaml:"id" json:"id"`
	Area      string   `yaml:"area" json:"area"`
	Binding   string   `yaml:"binding" json:"binding"`
	Binds     []string `yaml:"binds" json:"binds"`
	Line      string   `yaml:"line" json:"line"`
	CheckedBy []string `yaml:"checked_by" json:"checked_by"`
}

// Ref names the line as a verdict does until the estate adopts it.
func (s *Set) Ref(l SetLine) string { return s.ID + "/" + l.ID }

// Published is a set as trellis publishes it for an estate to adopt: its
// lines, each pack pinned as an edition pins it, with the parameters the
// pack offers and their defaults.
type Published struct {
	Set
	Version string         `json:"version"`
	Pins    []PublishedPin `json:"packs"`
}

// PublishedPin is a pack of a set as a scope adopts it into its standard.
type PublishedPin struct {
	Pack       string         `json:"pack"`
	Version    string         `json:"version"`
	Hash       string         `json:"hash"`
	Origin     string         `json:"origin"`
	Parameters map[string]any `json:"parameters"`
	On         bool           `json:"on"`
}

// LineMax is the longest a line may be, as a standard's machine gate holds it.
const LineMax = 200

// Bindings and Binds are the words a set line may use: a standard's
// defaults, so a set adopts into any estate that keeps them.
var (
	Bindings = []string{"must", "should", "may"}
	Binds    = []string{"people", "agents", "systems"}
)

// ReadSets reads every set in sets and holds each to the built-in packs:
// every pack it names is built in, every line is checked by a rule of one,
// and exactly one set is the baseline.
func ReadSets(sets fs.FS, builtin fs.FS) ([]*Set, error) {
	all, err := pack.ReadAll(builtin, "")
	if err != nil {
		return nil, err
	}
	paths, err := fs.Glob(sets, "*.yaml")
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	var out []*Set
	baselines := 0
	for _, path := range paths {
		data, err := fs.ReadFile(sets, path)
		if err != nil {
			return nil, err
		}
		var s Set
		dec := yaml.NewDecoder(bytes.NewReader(data))
		dec.KnownFields(true)
		if err := dec.Decode(&s); err != nil {
			return nil, fmt.Errorf("set %s: %w", path, err)
		}
		if err := s.check(all); err != nil {
			return nil, fmt.Errorf("set %s: %w", path, err)
		}
		if s.Baseline {
			baselines++
		}
		out = append(out, &s)
	}
	if baselines != 1 {
		return nil, fmt.Errorf("sets: %d are the baseline; exactly one is", baselines)
	}
	return out, nil
}

func (s *Set) check(all map[string]*pack.Pack) error {
	if s.ID == "" || strings.ContainsAny(s.ID, "/. ") {
		return fmt.Errorf("a set's id is one word, not %q", s.ID)
	}
	set := &pack.Set{}
	for _, id := range s.Packs {
		p, ok := all[id]
		if !ok || p.Gate() {
			return fmt.Errorf("pack %s is not a built-in board pack", id)
		}
		set.Packs = append(set.Packs, p)
	}
	seen := map[string]bool{}
	for _, l := range s.Lines {
		switch {
		case l.ID == "" || seen[l.ID]:
			return fmt.Errorf("line %q: every line has an id of its own", l.ID)
		case l.Line == "" || len(l.Line) > LineMax:
			return fmt.Errorf("line %s: a line is 1 to %d characters", l.ID, LineMax)
		case !contains(Bindings, l.Binding):
			return fmt.Errorf("line %s: binding %q is not %s", l.ID, l.Binding, strings.Join(Bindings, ", "))
		case len(l.Binds) == 0:
			return fmt.Errorf("line %s: it binds no one", l.ID)
		case l.Area == "":
			return fmt.Errorf("line %s: it names no area", l.ID)
		case len(l.CheckedBy) == 0:
			return fmt.Errorf("line %s: no rule checks it", l.ID)
		}
		for _, b := range l.Binds {
			if !contains(Binds, b) {
				return fmt.Errorf("line %s: binds %q, not %s", l.ID, b, strings.Join(Binds, ", "))
			}
		}
		for _, c := range l.CheckedBy {
			rules, err := set.Checked(c)
			if err != nil {
				return fmt.Errorf("line %s: %w", l.ID, err)
			}
			if len(rules) == 0 {
				return fmt.Errorf("line %s: checked by %s, a pack the set does not hold", l.ID, c)
			}
		}
		seen[l.ID] = true
	}
	return nil
}

// Publish is every set as trellis publishes it, at version, its own.
func Publish(sets []*Set, builtin fs.FS, version string) ([]Published, error) {
	all, err := pack.ReadAll(builtin, "")
	if err != nil {
		return nil, err
	}
	out := make([]Published, 0, len(sets))
	for _, s := range sets {
		p := Published{Set: *s, Version: version}
		for _, id := range s.Packs {
			pk := all[id]
			params := pk.Params
			if params == nil {
				params = map[string]any{}
			}
			p.Pins = append(p.Pins, PublishedPin{Pack: id, Version: pk.Version, Hash: pk.Hash, Origin: "starter", Parameters: params, On: true})
		}
		out = append(out, p)
	}
	return out, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
