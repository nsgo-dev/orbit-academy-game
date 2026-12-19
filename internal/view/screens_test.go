package view

import (
	"bytes"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io/fs"
	"os"
	"path"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo-game/pkg/gameui"
	"github.com/nsgo-dev/nsgo-game/pkg/input"
	"github.com/nsgo-dev/nsgo-game/pkg/l10n"
	"github.com/nsgo-dev/nsgo/core"
)

// TestScreensAreCanonical checks that every screen file is in the form gameui.EncodeScreen writes, as game check expects; with UPDATE_SCREENS=1 it rewrites them so.
func TestScreensAreCanonical(t *testing.T) {
	fsys := projectFS(t)
	for _, name := range screenFiles {
		file := "ui/" + name + ".screen.yaml"
		data, err := fs.ReadFile(fsys, file)
		if err != nil {
			t.Fatal(err)
		}
		doc, err := gameui.ParseScreen(data)
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		canonical, err := gameui.EncodeScreen(doc)
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		if bytes.Equal(canonical, data) {
			continue
		}
		if os.Getenv("UPDATE_SCREENS") != "" {
			if err := os.WriteFile(path.Join(projectDir, file), canonical, 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		t.Errorf("%s is not canonical; run the test with UPDATE_SCREENS=1", file)
	}
	for _, l := range languages {
		file := stringsFile(l.tag)
		data, err := fs.ReadFile(fsys, file)
		if err != nil {
			t.Fatal(err)
		}
		table, err := l10n.ParseYAML(data)
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		canonical, err := l10n.EncodeYAML(table)
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		if bytes.Equal(canonical, data) {
			continue
		}
		if os.Getenv("UPDATE_SCREENS") != "" {
			if err := os.WriteFile(path.Join(projectDir, file), canonical, 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		t.Errorf("%s is not canonical; run the test with UPDATE_SCREENS=1", file)
	}
}

// TestScreensPassTheLayoutCheck runs gameui's reference-size layout check on the HUD and every menu, with every language's strings and the game's theme: touch targets of at least 44 pt, no text overflowing its box or the safe area at the phone (with notch), tablet, desktop and ultrawide reference sizes, no missing strings, and readable contrast.
func TestScreensPassTheLayoutCheck(t *testing.T) {
	fsys := projectFS(t)
	cat, err := loadCatalog(fsys)
	if err != nil {
		t.Fatal(err)
	}
	locales := map[string]map[string]string{}
	plurals := map[string]map[string]l10n.PluralForms{}
	for _, l := range languages {
		table, _ := cat.StringTable(l.tag)
		locales[l.tag], plurals[l.tag] = table.Strings, table.Plurals
	}
	th := uiTheme()
	for _, name := range screenFiles {
		doc, err := loadScreenDoc(fsys, name)
		if err != nil {
			t.Fatal(err)
		}
		issues := gameui.CheckScreen(doc, gameui.ScreenCheckOptions{
			Locales: locales,
			Plurals: plurals,
			Theme:   &th,
		})
		for _, is := range issues {
			t.Errorf("%s: %s", name, is.Message)
		}
	}
}

// TestScreensBuildForEveryDevice builds every screen for each device class and checks that the HUD shows one set of its per-device nodes, inside the safe area of the reference devices.
func TestScreensBuildForEveryDevice(t *testing.T) {
	fsys := projectFS(t)
	for _, dev := range gameui.ReferenceDevices() {
		s, err := buildScreens(fsys, dev.Class, sourceLocale, nil)
		if err != nil {
			t.Fatal(err)
		}
		bounds := core.Bounds{Size: core.Size{Width: core.Points(dev.Width), Height: core.Points(dev.Height)}}
		s.hud.SetSafeArea(dev.SafeArea)
		s.hud.Layout(bounds)
		safe := core.Bounds{
			Origin: core.Point{X: dev.SafeArea.Left, Y: dev.SafeArea.Top},
			Size:   core.Size{Width: core.Points(dev.Width) - dev.SafeArea.Left - dev.SafeArea.Right, Height: core.Points(dev.Height) - dev.SafeArea.Top - dev.SafeArea.Bottom},
		}
		for _, id := range []string{"timer", "kills", "slot_1", "slot_6", "row_1"} {
			w := s.hud.Widget(s.hudID(id))
			if w == nil {
				t.Fatalf("%s: no HUD node %s", dev.Name, s.hudID(id))
			}
			b := w.Bounds()
			if b.Size.Width <= 0 || !contains2(safe, b) {
				t.Errorf("%s: %s at %v is not inside the safe area %v", dev.Name, s.hudID(id), b, safe)
			}
		}
		for id, w := range s.hud.Nodes {
			b := w.Bounds()
			if b.Size.Width > 0 && !strings.Contains(id, string(s.hudID(""))[1:]) && !strings.HasPrefix(id, "hint") {
				t.Errorf("%s: node %s of another device shows at %v", dev.Name, id, b)
			}
		}
	}
}

// TestScreensFitTheSafeArea lays the HUD and every menu out as the game shows them on phones either way up, in every language, and checks that every node they show lies inside the safe area: the landscape phone of DESIGN.md's Tests, the same phone held upright, its upright view in a mobile browser with the toolbars showing, and a small upright Android phone. gameui's layout check measures text against its box at landscape reference sizes only, so a panel wider than an upright phone, as the offer's three cards side by side once were, passed it.
func TestScreensFitTheSafeArea(t *testing.T) {
	fsys := projectFS(t)
	views := []struct {
		name string
		size core.Size
		safe core.Edges
	}{
		{"phone", core.Size{Width: 844, Height: 390}, core.Edges{Left: 47, Bottom: 21}},
		{"phone upright", core.Size{Width: 390, Height: 844}, core.Edges{Top: 47, Bottom: 34}},
		{"phone upright in a browser", core.Size{Width: 390, Height: 664}, core.Edges{}},
		{"small phone upright", core.Size{Width: 360, Height: 640}, core.Edges{Top: 24}},
	}
	overflowed := map[string]bool{}
	for _, l := range languages {
		for _, v := range views {
			class := classify(core.PointerCoarse, v.size)
			s, err := buildScreens(fsys, class, l.tag, nil)
			if err != nil {
				t.Fatal(err)
			}
			g := &orbitGame{ui: s, class: class}
			g.pickResult(v.size, v.safe)
			g.pickOffer(v.size, v.safe)
			g.pickMenus(v.size, v.safe)
			g.fitHUD(v.size, v.safe, core.Bounds{})
			safe := core.Bounds{Origin: core.Point{X: v.safe.Left, Y: v.safe.Top}, Size: core.Size{Width: v.size.Width - v.safe.Left - v.safe.Right, Height: v.size.Height - v.safe.Top - v.safe.Bottom}}
			for _, m := range []struct {
				name   string
				screen *gameui.BuiltScreen
			}{{"hud", s.hud}, {"title", s.title}, {"pause", s.pause}, {"confirm", s.confirm}, {"settings", s.settings}, {"language", s.language}, {"result", s.result}, {"offer", s.offer}, {"name", s.name}, {"board", s.board}, {"chapters", s.chapters}, {"shop", s.shop}} {
				if m.screen == s.result {
					g.layoutResult(v.size, v.safe)
				} else {
					m.screen.SetSafeArea(v.safe)
					m.screen.Layout(core.Bounds{Size: v.size})
				}
				upright := v.size.Height > v.size.Width
				for id, w := range m.screen.Nodes {
					b := onScreen(m.screen, w.Bounds())
					if b.Size.Width <= 0 || b.Size.Height <= 0 || contains2(safe, b) {
						continue
					}
					if key := m.name + "/" + id; upright && (tooWideUpright[m.name] || tooWideUpright[key]) {
						overflowed[m.name], overflowed[key] = true, true
						continue
					}
					t.Errorf("%s on the %s in %s: %s at %v is not inside the safe area %v", m.name, v.name, l.tag, id, b, safe)
				}
			}
		}
	}
	// What comes to fit every upright phone leaves the list, so the check holds it there from then on.
	for name := range tooWideUpright {
		if !overflowed[name] {
			t.Errorf("%s now fits the upright phones: take it off tooWideUpright", name)
		}
	}
}

// tooWideUpright are what TestScreensFitTheSafeArea leaves out on the upright phones, by screen or by screen/node, until each gets a layout of its own as the result card, the offer and the menus have. Nothing is left out now.
var tooWideUpright = map[string]bool{}

// contains2 reports whether b lies inside a.
func contains2(a, b core.Bounds) bool {
	return b.Origin.X >= a.Origin.X-0.5 && b.Origin.Y >= a.Origin.Y-0.5 &&
		b.Origin.X+b.Size.Width <= a.Origin.X+a.Size.Width+0.5 && b.Origin.Y+b.Size.Height <= a.Origin.Y+a.Size.Height+0.5
}

// TestJoystickCoversTheLeftOfTheScreen checks that the floating joystick takes thumbs over about the left 45% of a phone and a tablet, inside the safe area.
func TestJoystickCoversTheLeftOfTheScreen(t *testing.T) {
	touchYAML, err := fs.ReadFile(projectFS(t), touchFile)
	if err != nil {
		t.Fatal(err)
	}
	layout, err := input.ParseTouchLayout(touchYAML)
	if err != nil {
		t.Fatal(err)
	}
	for _, dev := range []struct {
		name string
		size core.Size
		safe core.Edges
	}{
		{"phone", core.Size{Width: 844, Height: 390}, core.Edges{Left: 47, Bottom: 21}},
		{"tablet", core.Size{Width: 1180, Height: 820}, core.Edges{Top: 24, Bottom: 20}},
	} {
		frame := touchFrame(t, layout, dev.size, dev.safe)
		right := float64(frame.Origin.X + frame.Size.Width)
		share := right / float64(dev.size.Width)
		if share < 0.40 || share > 0.52 || frame.Origin.X < dev.safe.Left {
			t.Errorf("%s: the joystick takes thumbs from x %v to %v (%.0f%% of the width)", dev.name, frame.Origin.X, right, share*100)
		}
		if frame.Size.Height < dev.size.Height*0.6 {
			t.Errorf("%s: the joystick zone is only %v points tall", dev.name, frame.Size.Height)
		}
	}
}

// touchFrame places the layout's stick as TouchControls would, through a headless app.
func touchFrame(t *testing.T, layout input.TouchLayout, size core.Size, safe core.Edges) core.Bounds {
	t.Helper()
	var frame core.Bounds
	startWith(t, func(cx *core.Scope) core.Node {
		tc, err := input.NewTouchControls(cx, layout)
		if err != nil {
			t.Fatal(err)
		}
		tc.Resize(size, safe)
		for _, c := range tc.Controls() {
			if c.ID == "move" {
				frame = c.Frame
			}
		}
		return core.View{}
	})
	return frame
}

// TestStaticSizesMatchFiles checks staticSizes against the images in resources/.
func TestStaticSizesMatchFiles(t *testing.T) {
	fsys := projectFS(t)
	for p, size := range staticSizes {
		f, err := fsys.Open(path.Join("resources", p))
		if err != nil {
			t.Error(err)
			continue
		}
		cfg, _, err := image.DecodeConfig(f)
		f.Close()
		if err != nil {
			t.Errorf("%s: %v", p, err)
			continue
		}
		if float32(cfg.Width) != size[0] || float32(cfg.Height) != size[1] {
			t.Errorf("%s is %dx%d, staticSizes says %vx%v", p, cfg.Width, cfg.Height, size[0], size[1])
		}
	}
}
