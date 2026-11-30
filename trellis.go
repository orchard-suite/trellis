// Package trellis holds what lives at the repository root: the built-in
// packs with their fixtures, the built-in sets, and the blueprints it
// offers a catalog.
package trellis

import (
	"embed"
	"io/fs"
)

// Blueprints is the blueprints.yaml at the repository root: the finding and
// waiver lists trellis writes and reads.
//
//go:embed blueprints.yaml
var Blueprints []byte

//go:embed packs/*.yaml packs/testdata/*.yaml
var packs embed.FS

//go:embed sets/*.yaml
var sets embed.FS

// Packs are the built-in packs, one file each.
func Packs() fs.FS {
	sub, err := fs.Sub(packs, "packs")
	if err != nil {
		panic(err)
	}
	return sub
}

// Fixtures are the built-in packs' fixtures, one file per pack, which an
// install runs before it switches a pack on.
func Fixtures() fs.FS {
	sub, err := fs.Sub(packs, "packs/testdata")
	if err != nil {
		panic(err)
	}
	return sub
}

// Sets are the built-in sets, one file each.
func Sets() fs.FS {
	sub, err := fs.Sub(sets, "sets")
	if err != nil {
		panic(err)
	}
	return sub
}
