package view

import (
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// recordFS records the name of every file read through it.
type recordFS struct {
	fs.FS
	opened []string
}

func (r *recordFS) Open(name string) (fs.File, error) {
	r.opened = append(r.opened, name)
	return r.FS.Open(name)
}

// TestEveryReferencedResourceExists collects every file under resources/ the view refers to, the files loadArt reads and every "asset:" URI it names (atlases, weapons and their evolved forms, pickups, effects, decorations, the ground textures, the title art and the portrait), the sound effects and the theme, and checks that each is a non-empty file in resources/.
func TestEveryReferencedResourceExists(t *testing.T) {
	fsys := projectFS(t)
	rec := &recordFS{FS: fsys}
	a, err := loadArt(rec, sim.DefaultData())
	if err != nil {
		t.Fatal(err)
	}
	refs := map[string]string{}
	add := func(what, name string) { refs[name] = what }
	asset := func(what, uri string) {
		if !strings.HasPrefix(uri, "asset:") {
			t.Errorf("%s is not an asset URI: %q", what, uri)
			return
		}
		add(what, "resources/"+strings.TrimPrefix(uri, "asset:"))
	}
	for _, name := range rec.opened {
		add("read by loadArt", name)
	}
	for _, set := range [...]map[string]*animated{a.chars, a.monsters} {
		for id, an := range set {
			asset("atlas "+id, an.src.URI)
			asset("baked atlas "+id, an.uri)
		}
	}
	for k, w := range a.weapons {
		asset("weapon "+sim.WeaponKind(k).String(), w.src.URI)
	}
	for k, w := range a.evolved {
		if w.src.URI != "" {
			asset("evolved weapon "+sim.WeaponKind(k).String(), w.src.URI)
		}
	}
	for k, p := range a.pickups {
		if sim.PickupKind(k) != sim.PickupWeapon {
			asset("pickup "+sim.PickupKind(k).String(), p.src.URI)
		}
	}
	for _, fx := range []imageRef{a.spark, a.mote, a.ring} {
		asset("effect", fx.src.URI)
	}
	for id, set := range a.decor {
		for _, d := range set {
			asset("decoration "+id, d.src.URI)
		}
	}
	for i, src := range a.ground.asset {
		asset("ground "+sim.DefaultData().ChapterIDs[i], src.URI)
	}
	asset("title art", a.title.src.URI)
	asset("portrait", a.portrait.src.URI)
	for skin, img := range a.portraits {
		asset("portrait "+skin, img.src.URI)
	}
	for _, spec := range effectSpecs {
		// A synthesized effect has no file.
		if spec.synth == nil {
			add("sound effect", "resources/"+spec.file)
		}
	}
	add("theme", "resources/"+themeFile)

	// Every kind of reference is there, so a refactor that stops collecting one does not pass by checking nothing.
	for _, dir := range []string{"sprites/chars", "sprites/monsters", "sprites/weapons", "sprites/pickups", "sprites/fx", "sprites/decor", "ground", "ui", "audio"} {
		if !slices.ContainsFunc(slices.Collect(maps.Keys(refs)), func(n string) bool { return strings.HasPrefix(n, "resources/"+dir+"/") }) {
			t.Errorf("no reference under resources/%s/", dir)
		}
	}
	for name, what := range refs {
		if path.Clean(name) != name || !strings.HasPrefix(name, "resources/") {
			t.Errorf("%s refers to %q, outside resources/", what, name)
			continue
		}
		info, err := fs.Stat(fsys, name)
		switch {
		case err != nil:
			t.Errorf("%s: %v", what, err)
		case !info.Mode().IsRegular() || info.Size() == 0:
			t.Errorf("%s: %s is not a non-empty file", what, name)
		}
	}
}
