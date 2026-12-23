package standard

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"testing/fstest"
	"time"

	"github.com/orchard-suite/trellis/internal/pack"
	"github.com/orchard-suite/trellis/internal/rubric"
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
	// Rubrics are the files in the packs folder's rubrics folder, and
	// RubricCases those in its testdata.
	Rubrics     map[string][]byte `json:"rubrics,omitempty"`
	RubricCases map[string][]byte `json:"rubric_cases,omitempty"`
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
	if l.folder.FS != nil {
		if b.Estate, err = yamlFiles(l.folder.FS); err != nil {
			return nil, err
		}
		if b.Rubrics, err = yamlIn(l.folder.FS, rubric.Dir); err != nil {
			return nil, err
		}
		if b.RubricCases, err = yamlIn(l.folder.FS, path.Join(rubric.Dir, "testdata")); err != nil {
			return nil, err
		}
	}
	return b, nil
}

// Restore makes the kept install again, from the bundle's files alone and
// in memory, since a board's disk may be read only, and holds every pack to
// its cases as any install does. Its own packs are named kept/<file>.
func Restore(b *Bundle) (*Installed, error) {
	held := func(files map[string][]byte, under string) (fstest.MapFS, error) {
		out := fstest.MapFS{}
		for name, data := range files {
			if name != path.Base(name) || strings.HasPrefix(name, ".") {
				return nil, fmt.Errorf("kept edition %s: %q is not a file name", b.Ref(), name)
			}
			out[path.Join(under, name)] = &fstest.MapFile{Data: data, Mode: 0o444}
		}
		return out, nil
	}
	builtin, err := held(b.Builtin, ".")
	if err != nil {
		return nil, err
	}
	cases, err := held(b.BuiltinCases, ".")
	if err != nil {
		return nil, err
	}
	sets, err := held(b.Sets, ".")
	if err != nil {
		return nil, err
	}
	folder := pack.Folder{}
	if len(b.Estate) > 0 || len(b.EstateCases) > 0 || len(b.Rubrics) > 0 {
		estate, err := held(b.Estate, ".")
		if err != nil {
			return nil, err
		}
		own, err := held(b.EstateCases, "testdata")
		if err != nil {
			return nil, err
		}
		rubrics, err := held(b.Rubrics, rubric.Dir)
		if err != nil {
			return nil, err
		}
		rubricCases, err := held(b.RubricCases, path.Join(rubric.Dir, "testdata"))
		if err != nil {
			return nil, err
		}
		for _, more := range []fstest.MapFS{own, rubrics, rubricCases} {
			for k, v := range more {
				estate[k] = v
			}
		}
		folder = pack.Folder{FS: estate, Path: "kept"}
	}
	lib, err := NewLibraryFrom(builtin, cases, sets, folder)
	if err != nil {
		return nil, fmt.Errorf("kept edition %s: %w", b.Ref(), err)
	}
	in, err := lib.Install(b.Edition)
	if err != nil {
		return nil, fmt.Errorf("kept edition %s: %w", b.Ref(), err)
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

// yamlIn reads the .yaml files in dir of fsys, by name; none when dir is
// not there.
func yamlIn(fsys fs.FS, dir string) (map[string][]byte, error) {
	sub, err := fs.Sub(fsys, dir)
	if err != nil {
		return nil, err
	}
	if _, err := fs.Stat(fsys, dir); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return map[string][]byte{}, nil
		}
		return nil, err
	}
	return yamlFiles(sub)
}
