package standard

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// Bundle is an installed edition kept whole: the edition and every file
// its install read, so the same install can be made again after a restart
// when the live edition will not install (TRL-5003). Files are by name in
// their folder.
type Bundle struct {
	Edition *Edition `json:"edition"`
	// Builtin are the built-in pack files, and BuiltinCases their fixtures.
	Builtin      map[string][]byte `json:"builtin"`
	BuiltinCases map[string][]byte `json:"builtin_cases"`
	// Estate are the files at the top of the estate's packs folder, its
	// tuning among them, and EstateCases those in its testdata.
	Estate      map[string][]byte `json:"estate"`
	EstateCases map[string][]byte `json:"estate_cases"`
	Sets        map[string][]byte `json:"sets"`
	KeptAt      time.Time         `json:"kept_at"`
}

// Ref names the kept edition, or the baseline set when it kept none.
func (b *Bundle) Ref() string {
	if b.Edition == nil {
		return "the baseline set"
	}
	return b.Edition.Ref()
}

// Bundle keeps ed as the library would install it now, with every file it
// reads.
func (l *Library) Bundle(ed *Edition, at time.Time) (*Bundle, error) {
	b := &Bundle{Edition: ed, Estate: map[string][]byte{}, EstateCases: l.localRaw, KeptAt: at}
	var err error
	if b.Builtin, err = yamlFiles(l.builtin); err != nil {
		return nil, err
	}
	if b.BuiltinCases, err = yamlFiles(l.fixtureFS); err != nil {
		return nil, err
	}
	if b.Sets, err = yamlFiles(l.setFS); err != nil {
		return nil, err
	}
	if l.dir != "" {
		if b.Estate, err = yamlFiles(os.DirFS(l.dir)); err != nil {
			return nil, err
		}
	}
	return b, nil
}

// Restore makes the kept install again, from the bundle's files alone, and
// holds every pack to its cases as any install does.
func Restore(b *Bundle) (*Installed, error) {
	root, err := os.MkdirTemp("", "trellis-kept-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(root)
	folders := map[string]map[string][]byte{
		"builtin": b.Builtin, "builtin/testdata": b.BuiltinCases, "sets": b.Sets,
		"estate": b.Estate, "estate/testdata": b.EstateCases,
	}
	for dir, files := range folders {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o700); err != nil {
			return nil, err
		}
		for name, data := range files {
			if name != path.Base(name) || strings.HasPrefix(name, ".") {
				return nil, fmt.Errorf("kept edition: %q is not a file name", name)
			}
			if err := os.WriteFile(filepath.Join(root, dir, name), data, 0o600); err != nil {
				return nil, err
			}
		}
	}
	estate := ""
	if len(b.Estate) > 0 {
		estate = filepath.Join(root, "estate")
	}
	lib, err := NewLibrary(os.DirFS(filepath.Join(root, "builtin")), os.DirFS(filepath.Join(root, "builtin/testdata")), os.DirFS(filepath.Join(root, "sets")), estate)
	if err != nil {
		return nil, fmt.Errorf("kept edition %s: %w", b.Ref(), err)
	}
	in, err := lib.Install(b.Edition)
	if err != nil {
		return nil, fmt.Errorf("kept edition %s: %w", b.Ref(), err)
	}
	for _, p := range in.Set.Packs {
		if rest, ok := strings.CutPrefix(p.Source, filepath.Join(root, "estate")+string(filepath.Separator)); ok {
			p.Source = "kept: " + rest
		}
	}
	return in, nil
}

// yamlFiles reads the .yaml files at the top of fsys, by name.
func yamlFiles(fsys fs.FS) (map[string][]byte, error) {
	names, err := fs.Glob(fsys, "*.yaml")
	if err != nil {
		return nil, err
	}
	out := map[string][]byte{}
	for _, n := range names {
		data, err := fs.ReadFile(fsys, n)
		if err != nil {
			return nil, err
		}
		out[n] = data
	}
	return out, nil
}
