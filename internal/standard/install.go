package standard

import (
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/orchard-suite/trellis/internal/pack"
	"github.com/orchard-suite/trellis/internal/packtest"
	"github.com/orchard-suite/trellis/internal/rubric"
)

// Library is every pack trellis can install: the built-in packs with their
// fixtures, the estate's packs folder with its tuning and its fixtures in
// testdata, and the built-in sets. It keeps the files it read, so an
// install can be kept whole (Bundle) and made again after a restart.
type Library struct {
	builtin, fixtureFS, setFS fs.FS
	folder                    pack.Folder
	sets                      []*Set
	// fixtures are the built-in packs' cases, and local the folder's.
	fixtures, local []*packtest.Fixtures
	// localRaw are the folder's fixture files as read, by name.
	localRaw map[string][]byte
}

// Rubrics reads the rubrics in the packs folder's rubrics folder, with
// their fixtures, as they are now.
func (l *Library) Rubrics() ([]*rubric.Rubric, map[string]*rubric.Fixtures, error) {
	if l.folder.FS == nil {
		return nil, map[string]*rubric.Fixtures{}, nil
	}
	return rubric.Load(l.folder.FS, rubric.Dir, l.folder.Path)
}

// NewLibrary reads the sets and the fixtures once; the packs are read at
// each install, so an install takes the folder as it is then. dir is the
// estate's packs folder on disk, "" for none.
func NewLibrary(builtin, fixtures, sets fs.FS, dir string) (*Library, error) {
	return NewLibraryFrom(builtin, fixtures, sets, pack.Dir(dir))
}

// NewLibraryFrom is NewLibrary over a packs folder held anywhere, on disk
// or in memory.
func NewLibraryFrom(builtin, fixtures, sets fs.FS, folder pack.Folder) (*Library, error) {
	parsed, err := ReadSets(sets, builtin)
	if err != nil {
		return nil, err
	}
	l := &Library{builtin: builtin, fixtureFS: fixtures, setFS: sets, folder: folder, sets: parsed, localRaw: map[string][]byte{}}
	paths, err := fs.Glob(fixtures, "*.yaml")
	if err != nil {
		return nil, err
	}
	for _, path := range paths {
		raw, err := fs.ReadFile(fixtures, path)
		if err != nil {
			return nil, err
		}
		f, err := packtest.Parse(raw, "built in: "+path)
		if err != nil {
			return nil, err
		}
		l.fixtures = append(l.fixtures, f)
	}
	if folder.FS != nil {
		local, err := fs.Glob(folder.FS, "testdata/*.yaml")
		if err != nil {
			return nil, err
		}
		sort.Strings(local)
		for _, name := range local {
			raw, err := fs.ReadFile(folder.FS, name)
			if err != nil {
				return nil, err
			}
			f, err := packtest.Parse(raw, filepath.Join(folder.Path, name))
			if err != nil {
				return nil, err
			}
			l.local = append(l.local, f)
			l.localRaw[path.Base(name)] = raw
		}
	}
	return l, nil
}

// Sets are the built-in sets.
func (l *Library) Sets() []*Set { return l.sets }

// Baseline is the set a new estate starts with.
func (l *Library) Baseline() *Set {
	for _, s := range l.sets {
		if s.Baseline {
			return s
		}
	}
	return &Set{}
}

// Installed is the pack set an edition made.
type Installed struct {
	Set *pack.Set
	// Edition is the edition installed, as scope@version; "" when the
	// scope has none and the baseline set alone is judged.
	Edition string
	Hash    string
	// Baseline are the baseline set's packs judged because the edition
	// pins none of them: the set adopted at the top scope by default.
	Baseline []string
	// Fed are the packs the edition names as brought by a source, as
	// pack@source.
	Fed []string
	// Rubrics are the rubrics the edition pins, each held to its
	// fixtures.
	Rubrics []*rubric.Rubric
}

// Install makes the pack set ed says: each pack it pins and switches on,
// matched by id, version, and hash to a pack trellis has, with the
// parameters the pin sets laid over the folder's tuning; and every pack of
// the baseline set the edition does not pin. Each pack is held to its
// fixtures first: its failing, passing, and no-data cases. A pin no pack matches, a line whose checked_by names
// nothing, or a pack whose cases fail refuses the whole edition, so the
// caller keeps the set it had. ed may be nil: a scope with no edition yet
// is judged by the baseline set. A pin of origin source is installed as
// fed: the source brings its body each pass, and the lines that name it
// wait in the set until it does (pack.Set.With).
func (l *Library) Install(ed *Edition) (*Installed, error) {
	var pins []Pin
	out := &Installed{}
	if ed != nil {
		pins = ed.Packs
		out.Edition, out.Hash = ed.Ref(), ed.Hash
	}
	rubrics, rubricCases, err := l.Rubrics()
	if err != nil {
		return nil, err
	}
	byID := map[string]*rubric.Rubric{}
	for _, r := range rubrics {
		byID[r.ID] = r
	}
	// A pin that names a rubric of the folder pins the rubric, by version
	// and hash, as a pack is pinned; the rest are packs.
	var packPins []Pin
	for _, p := range pins {
		r, isRubric := byID[p.Pack]
		if !isRubric {
			packPins = append(packPins, p)
			continue
		}
		if p.Origin == FromSource || len(p.Parameters) > 0 {
			return nil, fmt.Errorf("the edition pins rubric %s as a pack of origin %s or with parameters; a rubric is pinned by version and hash alone", p.Pack, p.Origin)
		}
		if !p.On {
			continue
		}
		if p.Version != fmt.Sprint(r.Version) || p.Hash != r.Hash {
			return nil, fmt.Errorf("the edition pins rubric %s v%s %s, and trellis has %s %s (%s)", p.Pack, p.Version, p.Hash, r.Ref(), r.Hash, r.Source)
		}
		out.Rubrics = append(out.Rubrics, r)
	}
	// An aggregate's parts are pinned beside it, on or off: one switched
	// off reads unknown, and one the edition does not pin refuses it.
	rubricPins := map[string]bool{}
	for _, p := range pins {
		if _, isRubric := byID[p.Pack]; isRubric {
			rubricPins[p.Pack] = true
		}
	}
	for _, p := range pins {
		r, isRubric := byID[p.Pack]
		if !isRubric {
			continue
		}
		for _, part := range r.Parts {
			if !rubricPins[part.Rubric] {
				return nil, fmt.Errorf("the edition pins aggregate rubric %s and not its part %s: pin every part, on or off", r.ID, part.Rubric)
			}
		}
	}
	if out.Rubrics, err = rubric.Bind(out.Rubrics, rubrics); err != nil {
		return nil, fmt.Errorf("the edition's rubrics: %w", err)
	}
	pins = packPins
	pinned := map[string]Pin{}
	var ids []string
	for _, p := range pins {
		if _, dup := pinned[p.Pack]; dup {
			return nil, fmt.Errorf("the edition pins pack %s twice", p.Pack)
		}
		pinned[p.Pack] = p
		if p.Origin == FromSource {
			if p.Source == "" {
				return nil, fmt.Errorf("the edition feeds pack %s from a source and names none", p.Pack)
			}
			if len(p.Parameters) > 0 {
				return nil, fmt.Errorf("the edition sets parameters of pack %s, which source %s brings with its own", p.Pack, p.Source)
			}
			out.Fed = append(out.Fed, p.Pack+"@"+p.Source)
			continue
		}
		if p.On {
			ids = append(ids, p.Pack)
		}
	}
	for _, id := range l.Baseline().Packs {
		if _, ok := pinned[id]; !ok {
			ids = append(ids, id)
			out.Baseline = append(out.Baseline, id)
		}
	}
	set := &pack.Set{Params: map[string]map[string]any{}}
	if len(ids) > 0 {
		var err error
		if set, err = pack.LoadFrom(l.builtin, l.folder, ids); err != nil {
			return nil, err
		}
		if set.Params == nil {
			set.Params = map[string]map[string]any{}
		}
	}
	for _, pin := range pins {
		if !pin.On || pin.Origin == FromSource {
			continue
		}
		p, _ := set.Pack(pin.Pack)
		if p.Version != pin.Version || p.Hash != pin.Hash {
			return nil, fmt.Errorf("the edition pins %s@%s %s, and trellis has %s@%s %s (%s)", pin.Pack, pin.Version, pin.Hash, p.ID, p.Version, p.Hash, p.Source)
		}
		if len(pin.Parameters) > 0 {
			merged := map[string]any{}
			for k, v := range set.Params[pin.Pack] {
				merged[k] = v
			}
			for k, v := range pin.Parameters {
				if _, known := p.Params[k]; !known {
					return nil, fmt.Errorf("the edition sets parameter %s of pack %s, which has no such parameter", k, pin.Pack)
				}
				merged[k] = v
			}
			set.Params[pin.Pack] = merged
		}
	}
	// A built-in pack's cases are written to its defaults, as trellis's own
	// tests hold them; the estate's own packs' cases to the estate's
	// tuning, as trellis test holds them.
	var problems []string
	for _, p := range set.Packs {
		files := l.local
		one := &pack.Set{Packs: []*pack.Pack{p}, Params: map[string]map[string]any{p.ID: set.Params[p.ID]}}
		if strings.HasPrefix(p.Source, "built in") {
			files = l.fixtures
			one.Params = nil
		}
		for _, problem := range packtest.Run(one, packtest.Of(p, files)) {
			problems = append(problems, p.ID+": "+problem)
		}
	}
	for _, r := range out.Rubrics {
		if _, clash := set.Pack(r.ID); clash {
			return nil, fmt.Errorf("rubric %s has the id of a pack the edition judges by; a pin could name either", r.ID)
		}
		for _, problem := range rubric.Check(r, rubricCases[r.ID]) {
			problems = append(problems, "rubric "+problem)
		}
	}
	if len(problems) > 0 {
		const most = 5
		more := ""
		if len(problems) > most {
			more = fmt.Sprintf("; and %d more", len(problems)-most)
			problems = problems[:most]
		}
		return nil, fmt.Errorf("cases fail: %s%s", strings.Join(problems, "; "), more)
	}
	lines, err := l.lines(set, ed, pinned, out.Baseline)
	if err != nil {
		return nil, err
	}
	set.Lines = lines
	set.Fed = fed(pins, ed)
	set.Standard = l.StandardLines(ed)
	for _, r := range out.Rubrics {
		if problems := rubric.Refer(r, set); len(problems) > 0 {
			return nil, fmt.Errorf("rubric %s does not fit the edition: %s", r.Ref(), strings.Join(problems, "; "))
		}
	}
	out.Set = set
	return out, nil
}

// StandardLines are the lines a rubric's coverage reads: the edition's,
// when there is one, and every built-in set's, by its id.
func (l *Library) StandardLines(ed *Edition) map[string][]pack.StandardLine {
	out := map[string][]pack.StandardLine{}
	for _, s := range l.sets {
		lines := make([]pack.StandardLine, 0, len(s.Lines))
		for _, sl := range s.Lines {
			lines = append(lines, pack.StandardLine{Ref: s.Ref(sl), Area: sl.Area, CheckedBy: sl.CheckedBy})
		}
		out[s.ID] = lines
	}
	if ed != nil {
		lines := make([]pack.StandardLine, 0, len(ed.Lines))
		for _, ln := range ed.Lines {
			lines = append(lines, pack.StandardLine{Ref: ln.Ref, Area: ln.Area, CheckedBy: ln.CheckedBy})
		}
		out[pack.Edition] = lines
	}
	return out
}

// lines are the lines each rule checks: the edition's, and, for a rule of
// a pack a built-in set brought that no edition line checks, the set's own
// line, until the estate adopts it.
func (l *Library) lines(set *pack.Set, ed *Edition, pinned map[string]Pin, baseline []string) (map[string][]pack.Line, error) {
	out := map[string][]pack.Line{}
	add := func(rule string, ln pack.Line) {
		for _, have := range out[rule] {
			if have.Ref == ln.Ref {
				return
			}
		}
		out[rule] = append(out[rule], ln)
	}
	if ed != nil {
		for _, ln := range ed.Lines {
			for _, c := range ln.CheckedBy {
				id, _, _ := strings.Cut(c, ".")
				pin, isPinned := pinned[id]
				if isPinned && pin.Origin == FromSource {
					continue
				}
				if _, has := set.Pack(id); !has && !isPinned {
					return nil, fmt.Errorf("line %s: checked by %s, and the edition pins no pack %s", ln.Ref, c, id)
				}
				rules, err := set.Checked(c)
				if err != nil {
					return nil, fmt.Errorf("line %s: %w", ln.Ref, err)
				}
				for _, r := range rules {
					add(r, pack.Line{Ref: ln.Ref, Text: ln.Text, Binding: ln.Binding, From: ed.Ref()})
				}
			}
		}
	}
	fromSet := map[string]bool{}
	for _, id := range baseline {
		fromSet[id] = true
	}
	for id, pin := range pinned {
		if pin.On && pin.Origin == "starter" {
			fromSet[id] = true
		}
	}
	adopted := map[string]bool{}
	for r := range out {
		adopted[r] = true
	}
	for _, s := range l.sets {
		for _, sl := range s.Lines {
			for _, c := range sl.CheckedBy {
				id, _, _ := strings.Cut(c, ".")
				if !fromSet[id] || !contains(s.Packs, id) {
					continue
				}
				rules, err := set.Checked(c)
				if err != nil {
					return nil, fmt.Errorf("set %s line %s: %w", s.ID, sl.ID, err)
				}
				for _, r := range rules {
					if !adopted[r] {
						add(r, pack.Line{Ref: s.Ref(sl), Text: sl.Line, Binding: sl.Binding, From: s.ID + " set"})
					}
				}
			}
		}
	}
	return out, nil
}

// fed are the packs the edition names as brought by a source, each with
// the lines that name it, for pack.Set.With to name once the source brings
// the pack's rules.
func fed(pins []Pin, ed *Edition) map[string]pack.Fed {
	out := map[string]pack.Fed{}
	for _, p := range pins {
		if p.Origin == FromSource {
			out[p.Pack] = pack.Fed{Source: p.Source, On: p.On}
		}
	}
	if ed == nil || len(out) == 0 {
		return out
	}
	for _, ln := range ed.Lines {
		for _, c := range ln.CheckedBy {
			id, _, _ := strings.Cut(c, ".")
			if f, ok := out[id]; ok {
				f.Lines = append(f.Lines, pack.FedLine{Entry: c, Line: pack.Line{Ref: ln.Ref, Text: ln.Text, Binding: ln.Binding, From: ed.Ref()}})
				out[id] = f
			}
		}
	}
	return out
}
