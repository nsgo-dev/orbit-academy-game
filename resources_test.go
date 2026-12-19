package main

import (
	"bytes"
	"encoding/json"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo-game/pkg/sprite"
	"github.com/nsgo-dev/nsgo/core"
)

// atlasTags are the frame tags each atlas folder's clips must carry, which the game plays by name.
var atlasTags = map[string][]string{
	"resources/sprites/chars":    {"walk", "idle"},
	"resources/sprites/monsters": {"move"},
}

// projectFS returns the project directory, skipping the test where it is not readable, as on a phone, a simulator or the web under nsgo test -target.
func projectFS(t *testing.T) fs.FS {
	t.Helper()
	if _, err := os.Stat("resources"); err != nil {
		t.Skipf("the project directory is not readable here: %v", err)
	}
	return os.DirFS(".")
}

// TestResourcesAtlasesLoad loads every atlas in resources/ through sprite.LoadAtlas with its image, and checks that every frame lies inside the image, every frame plays for a positive duration in some tag, and the tags the game plays exist.
func TestResourcesAtlasesLoad(t *testing.T) {
	fsys := projectFS(t)
	jsons, err := fs.Glob(fsys, "resources/sprites/*/*.json")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	for _, name := range jsons {
		dir := path.Dir(name)
		seen[dir]++
		t.Run(strings.TrimPrefix(name, "resources/sprites/"), func(t *testing.T) {
			data, err := fs.ReadFile(fsys, name)
			if err != nil {
				t.Fatal(err)
			}
			pngName := strings.TrimSuffix(name, ".json") + ".png"
			img, err := fs.ReadFile(fsys, pngName)
			if err != nil {
				t.Fatalf("atlas image: %v", err)
			}
			// Decode the whole image, not just its header: the character atlases are palette PNGs with a tRNS chunk.
			decoded, format, err := image.Decode(bytes.NewReader(img))
			if err != nil || format != "png" {
				t.Fatalf("%s does not decode as PNG (format %q): %v", pngName, format, err)
			}
			bounds := decoded.Bounds()

			var meta struct {
				Meta struct {
					Image string `json:"image"`
				} `json:"meta"`
			}
			if err := json.Unmarshal(data, &meta); err != nil {
				t.Fatal(err)
			}
			if meta.Meta.Image != path.Base(pngName) {
				t.Errorf("meta.image = %q, want %q", meta.Meta.Image, path.Base(pngName))
			}

			atlas, err := sprite.LoadAtlas(core.ImageSource{Data: img}, data)
			if err != nil {
				t.Fatal(err)
			}
			if len(atlas.Frames) == 0 {
				t.Fatal("the atlas has no frames")
			}
			var frameW, frameH float32
			for fname, f := range atlas.Frames {
				if f.W <= 0 || f.H <= 0 || f.X < 0 || f.Y < 0 || int(f.X+f.W) > bounds.Dx() || int(f.Y+f.H) > bounds.Dy() {
					t.Errorf("frame %q at (%v,%v) %vx%v is not inside the %dx%d image", fname, f.X, f.Y, f.W, f.H, bounds.Dx(), bounds.Dy())
				}
				if f.PivotX <= 0 || f.PivotX >= f.Width || f.PivotY <= 0 || f.PivotY > f.Height {
					t.Errorf("frame %q pivot (%v,%v) is outside its %vx%v picture", fname, f.PivotX, f.PivotY, f.Width, f.Height)
				}
				// Clips of one atlas share one crop, so a sprite does not jump when it switches clips.
				if frameW == 0 {
					frameW, frameH = f.Width, f.Height
				} else if f.Width != frameW || f.Height != frameH {
					t.Errorf("frame %q is %vx%v, other frames are %vx%v", fname, f.Width, f.Height, frameW, frameH)
				}
			}

			played := map[string]bool{}
			for tag, anim := range atlas.Animations {
				if len(anim.Frames) == 0 || !anim.Loop {
					t.Errorf("tag %q has %d frames, loop %v; want a looping clip", tag, len(anim.Frames), anim.Loop)
				}
				for i, af := range anim.Frames {
					if af.Duration <= 0 {
						t.Errorf("tag %q frame %d plays for %v", tag, i, af.Duration)
					}
					played[af.Frame.Name] = true
				}
			}
			for fname := range atlas.Frames {
				if !played[fname] {
					t.Errorf("frame %q is in no tag", fname)
				}
			}
			want, ok := atlasTags[dir]
			if !ok {
				t.Fatalf("no expected tags for atlases in %s; add them to atlasTags", dir)
			}
			for _, tag := range want {
				if _, ok := atlas.Animations[tag]; !ok {
					t.Errorf("tag %q is missing; the atlas has %v", tag, mapKeys(atlas.Animations))
				}
			}
		})
	}
	for dir := range atlasTags {
		if seen[dir] == 0 {
			t.Errorf("no atlases in %s", dir)
		}
	}
}

// designPath matches a file path in backticks in DESIGN.md.
var designPath = regexp.MustCompile("`((?:resources|assets)/[^`*{}<> ]+\\.[a-z0-9]+)`")

// TestResourcesMatchDesign checks that DESIGN.md's Resources section names every file in resources/ and assets/, and that every file it names exists.
func TestResourcesMatchDesign(t *testing.T) {
	fsys := projectFS(t)
	design, err := fs.ReadFile(fsys, "DESIGN.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(design), "\n## Resources")
	if !ok {
		t.Fatal("DESIGN.md has no Resources section")
	}
	if end := strings.Index(section, "\n## "); end >= 0 {
		section = section[:end]
	}
	named := map[string]bool{}
	for _, m := range designPath.FindAllStringSubmatch(section, -1) {
		named[m[1]] = true
		if _, err := fs.Stat(fsys, m[1]); err != nil {
			t.Errorf("DESIGN.md names %s, which does not exist", m[1])
		}
	}
	for _, root := range []string{"resources", "assets"} {
		err := fs.WalkDir(fsys, root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || strings.HasPrefix(d.Name(), ".") {
				return nil
			}
			if !named[p] {
				t.Errorf("%s is not listed in DESIGN.md's Resources section", p)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// designBudget matches the size budget of resources/ in DESIGN.md, in MB of 2^20 bytes, as its breakdown of the folder counts them.
var designBudget = regexp.MustCompile("Budget: `resources/` under ([0-9]+) MB")

// TestResourcesStayUnderBudget checks that the files in resources/ add up to less than the budget DESIGN.md sets.
func TestResourcesStayUnderBudget(t *testing.T) {
	fsys := projectFS(t)
	design, err := fs.ReadFile(fsys, "DESIGN.md")
	if err != nil {
		t.Fatal(err)
	}
	m := designBudget.FindSubmatch(design)
	if m == nil {
		t.Fatalf("DESIGN.md does not state the budget as %q", designBudget)
	}
	budget, err := strconv.ParseInt(string(m[1]), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	budget <<= 20
	var total int64
	err = fs.WalkDir(fsys, "resources", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		total += info.Size()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("resources/ holds %d bytes (%.1f MB) of a %d MB budget", total, float64(total)/(1<<20), budget>>20)
	if total >= budget {
		t.Errorf("resources/ holds %d bytes, over its budget of %d", total, budget)
	}
}

func mapKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
