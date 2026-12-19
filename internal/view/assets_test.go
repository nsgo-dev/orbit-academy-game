package view

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"io/fs"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo-game/pkg/gameui"
	"github.com/nsgo-dev/nsgo-game/pkg/l10n"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// decodeResource decodes the image at uri, an "asset:" URI, from the project's resources/ into RGBA pixels.
func decodeResource(files fs.FS, uri string) (*image.RGBA, error) {
	data, err := fs.ReadFile(files, "resources/"+strings.TrimPrefix(uri, "asset:"))
	if err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", uri, err)
	}
	rgba := image.NewRGBA(image.Rect(0, 0, img.Bounds().Dx(), img.Bounds().Dy()))
	draw.Draw(rgba, rgba.Bounds(), img, img.Bounds().Min, draw.Src)
	return rgba, nil
}

// artImages returns the "asset:" URI of every image in a, found by walking its fields, so an image added to the art is found without listing it here.
func artImages(a *art) map[string]bool {
	out := map[string]bool{}
	srcType := reflect.TypeFor[core.ImageSource]()
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Pointer, reflect.Interface:
			if !v.IsNil() {
				walk(v.Elem())
			}
		case reflect.Struct:
			if v.Type() == srcType {
				if uri := v.FieldByName("URI").String(); strings.HasPrefix(uri, "asset:") {
					out[uri] = true
				}
				return
			}
			for i := range v.NumField() {
				walk(v.Field(i))
			}
		case reflect.Array, reflect.Slice:
			for i := range v.Len() {
				walk(v.Index(i))
			}
		case reflect.Map:
			for it := v.MapRange(); it.Next(); {
				walk(it.Value())
			}
		}
	}
	walk(reflect.ValueOf(a))
	return out
}

// TestEveryImageBelongsToASet checks that every image the art can draw belongs to the shared asset set or to chapters' sets, never both, but the portraits, which load when the result screen first draws them: an image in no set pops in the first time it is drawn on the web. The shared set, which the title loads at startup, holds no monster atlas; each chapter's set holds the atlases of every monster its runs can bring, its decorations and its ground, and no other chapter's ground.
func TestEveryImageBelongsToASet(t *testing.T) {
	_, g := startGame(t, phone)
	lazy := map[string]bool{}
	for _, img := range g.art.portraits {
		lazy[img.src.URI] = true
	}
	shared, chapters := map[string]bool{}, map[string][]string{}
	for _, uri := range g.load.shared.uris() {
		shared[uri] = true
	}
	for _, s := range g.load.chapters {
		for _, uri := range s.uris() {
			chapters[uri] = append(chapters[uri], s.name)
		}
	}
	images := artImages(g.art)
	for _, want := range []string{g.art.ground.asset[0].URI, g.art.decor["tree"][2].src.URI, g.art.monsters["blob"].src.URI, g.art.weapons[sim.WeaponStar].src.URI} {
		if !images[want] {
			t.Fatalf("the art's images do not include %s", want)
		}
	}
	for uri := range images {
		switch sets := chapters[uri]; {
		case lazy[uri] && (len(sets) > 0 || shared[uri]):
			t.Errorf("the portrait %s is in a set; portraits load lazily", uri)
		case lazy[uri]:
		case shared[uri] && len(sets) > 0:
			t.Errorf("%s is in the shared set and the %v sets", uri, sets)
		case !shared[uri] && len(sets) == 0:
			t.Errorf("%s is in no set", uri)
		}
	}
	for uri := range shared {
		if !images[uri] {
			t.Errorf("the shared set loads %s, which the art does not draw", uri)
		}
		if strings.HasPrefix(uri, "asset:sprites/monsters/") {
			t.Errorf("the shared set, loaded at startup, holds the monster atlas %s", uri)
		}
	}
	for ch, s := range g.load.chapters {
		uris := s.uris()
		for _, k := range g.data.ChapterKinds(ch) {
			if uri := g.art.monsters[g.data.Monster(k).ID].src.URI; !slices.Contains(uris, uri) {
				t.Errorf("the %s set lacks %s, the atlas of its %s", s.name, uri, g.data.Monster(k).ID)
			}
		}
		for other, gr := range g.art.ground.asset {
			if slices.Contains(uris, gr.URI) != (other == ch) {
				t.Errorf("the %s set holds %s: %v", s.name, gr.URI, other != ch)
			}
		}
		for _, uri := range uris {
			if !images[uri] {
				t.Errorf("the %s set loads %s, which the art does not draw", s.name, uri)
			}
			if strings.HasPrefix(uri, "asset:sprites/chars/") || strings.HasPrefix(uri, "asset:sprites/weapons/") {
				t.Errorf("the %s set holds %s, which the title and every run draw", s.name, uri)
			}
		}
	}
}

// TestLoadWeightsMatchFiles checks that loadKiB lists every file of every asset set within a quarter of its size, and logs each set's size.
func TestLoadWeightsMatchFiles(t *testing.T) {
	files := projectFS(t)
	_, g := startGame(t, desktopDev)
	for _, s := range g.load.sets() {
		total := 0
		for _, uri := range s.uris() {
			p := strings.TrimPrefix(uri, "asset:")
			info, err := fs.Stat(files, "resources/"+p)
			if err != nil {
				t.Error(err)
				continue
			}
			total += int(info.Size())
			kib, ok := loadKiB[p]
			want := int((info.Size() + 512) / 1024)
			switch {
			case !ok:
				t.Errorf("loadKiB does not list %s, %d KiB", p, want)
			case kib < want*3/4 || kib > want*5/4:
				t.Errorf("loadKiB lists %s at %d KiB; the file is %d KiB", p, kib, want)
			}
		}
		t.Logf("the %s set: %d files, %d KiB", s.name, len(s.uris()), (total+512)/1024)
	}
}

// TestGroundAveragesMatchFiles checks each chapter's average colour, which its ground shows until the texture has loaded, against the texture.
func TestGroundAveragesMatchFiles(t *testing.T) {
	files := projectFS(t)
	d := sim.DefaultData()
	gr := newGround(d)
	for ch, src := range gr.asset {
		id := d.ChapterIDs[ch]
		img, err := decodeResource(files, src.URI)
		if err != nil {
			t.Fatal(err)
		}
		if b := img.Bounds(); b.Dx() != groundTexels || b.Dy() != groundTexels {
			t.Errorf("the %s ground is %dx%d, not %d square", id, b.Dx(), b.Dy(), groundTexels)
		}
		var sum [3]int
		for i := 0; i < len(img.Pix); i += 4 {
			for c := range 3 {
				sum[c] += int(img.Pix[i+c])
			}
		}
		n := len(img.Pix) / 4
		want := uint32(0)
		for c := range 3 {
			want = want<<8 | uint32((sum[c]+n/2)/n)
		}
		got, ok := groundAverage[id]
		for shift := 0; shift < 24; shift += 8 {
			if d := int(got>>shift&0xff) - int(want>>shift&0xff); !ok || d < -2 || d > 2 {
				t.Errorf("groundAverage lists %s as %#06x; its average is %#06x", id, got, want)
				break
			}
		}
		if px := gr.tile(ch).Pixels; px == nil || px.Pix[0] != uint8(got>>16) || px.Pix[1] != uint8(got>>8) || px.Pix[2] != uint8(got) {
			t.Errorf("before its texture loads the %s ground does not draw its average colour", id)
		}
		if _, ok := glowLight[id]; !ok {
			t.Errorf("glowLight has no entry for %s", id)
		}
		gr.loaded(ch)
		if gr.tile(ch).URI != src.URI {
			t.Errorf("once loaded the %s ground does not draw its texture", id)
		}
		gr.unload(ch)
		if gr.tile(ch).Pixels == nil {
			t.Errorf("unloaded, the %s ground does not draw its average colour again", id)
		}
	}
}

// openChapterMenu opens the chapter menu from the title, on the app's graph.
func openChapterMenu(t *testing.T, app *nsgotest.App, g *orbitGame) {
	t.Helper()
	app.Post(g.startFromTitle)
	app.Settle()
	if !g.chapterOpen {
		t.Fatal("the title's start did not open the chapter menu")
	}
}

// TestChapterWaitsForItsSet starts where the courtyard's set fails, a monster atlas missing: the chapter menu's start offers to try again, then, with the atlas there, waits for the set with the button showing its progress, and starts the run once it is in. A second chapter, open once the courtyard is cleared, loads as it is chosen, and starting it lets go of the courtyard's set but what the two share.
func TestChapterWaitsForItsSet(t *testing.T) {
	files := projectFS(t)
	app, g := startGame(t, desktopDev, func(a *nsgotest.App) {
		imagesLoad(t, files)(a)
		delete(a.ImageSizes, "asset:sprites/monsters/blob.png")
	})
	courtyard := &g.load.chapters[0]
	if g.load.shared.state != loadReady || courtyard.state != loadFailed || g.load.chapters[1].state != loadIdle {
		t.Fatalf("without a monster atlas the shared set is %v, the courtyard's %v and the forest's %v", g.load.shared.state, courtyard.state, g.load.chapters[1].state)
	}
	openChapterMenu(t, app, g)
	gob := func() *gameui.Button { return button(g.ui.chapters, "chapter_go") }
	if gob().Text != g.ui.t("title.retry") || gob().Disabled {
		t.Fatalf("with the courtyard's set failed the start button reads %q, disabled %v", gob().Text, gob().Disabled)
	}
	if len(courtyard.failed) != 1 {
		t.Errorf("the courtyard's set lists %v as failed", courtyard.failed)
	}
	for _, src := range g.load.shared.images {
		if !app.KeptImage(src) {
			t.Errorf("the shared set's %s is not kept", src.URI)
		}
	}
	if g.art.monsters["jelly"].white.Pixels == nil || g.art.chars["hero"].white.Pixels == nil || g.art.monsters["blob"].white.Pixels != nil {
		t.Error("the hit flashes are not baked for the atlases that loaded, and only those")
	}

	// Trying again with the atlas there, the button shows the set's progress, the files already in counted, and the run starts once it is in.
	imagesLoad(t, files)(app)
	var text, want string
	var disabled, waiting bool
	app.Post(func() {
		g.goChapter()
		text, disabled, waiting = gob().Text, gob().Disabled, g.load.waitWorld
		want = g.ui.t("title.loading", l10n.Param("percent", setPercent(courtyard)))
	})
	app.Settle()
	if text != want || !disabled || !waiting || courtyard.done == 0 {
		t.Errorf("while the courtyard loads again the start button reads %q (want %q), disabled %v, waiting %v, from %d KiB", text, want, disabled, waiting, courtyard.done)
	}
	waitBaked(t, app, g)
	app.Advance(stepTime)
	if courtyard.state != loadReady || g.run == nil || g.screen != screenPlay || g.run.world.Chapter() != 0 {
		t.Fatalf("once the courtyard came in its set is %v and its run did not start", courtyard.state)
	}
	if g.art.monsters["blob"].white.Pixels == nil || !g.art.ground.in[0] {
		t.Error("the atlas that came in late has no hit flash, or the ground no texture")
	}
	for _, src := range courtyard.images {
		if !app.KeptImage(src) {
			t.Errorf("the courtyard set's %s is not kept", src.URI)
		}
	}

	// With the courtyard cleared the forest opens; choosing it loads its set, and starting it lets the courtyard's go but for what the forest draws too and the courtyard's ground, which the chapter menu's cards keep.
	app.Post(func() {
		g.prof.clear("courtyard")
		g.showTitle()
		g.startFromTitle()
		g.chooseChapter(1)
	})
	app.Settle()
	waitBaked(t, app, g)
	app.Advance(stepTime)
	if g.pick != 1 || g.load.chapters[1].state != loadReady || g.prof.Chapter != "forest" {
		t.Fatalf("choosing the forest picked %d, its set is %v, the profile keeps %q", g.pick, g.load.chapters[1].state, g.prof.Chapter)
	}
	tap(t, app, g.ui.chapters, "chapter_go")
	if g.run == nil || g.run.world.Chapter() != 1 || g.loadout.Chapter != 1 {
		t.Fatal("the forest's start did not start a run of the forest")
	}
	if courtyard.state != loadIdle || !g.art.ground.in[0] || !g.art.ground.in[1] {
		t.Error("starting the forest kept the courtyard's set, or let go of the grounds the chapter cards draw")
	}
	for _, src := range courtyard.images {
		held := func(o core.ImageSource) bool { return o.URI == src.URI }
		if app.KeptImage(src) && !slices.ContainsFunc(g.load.chapters[1].images, held) && !slices.ContainsFunc(g.load.cards.lead, held) {
			t.Errorf("the released courtyard set still keeps %s", src.URI)
		}
	}
	if g.art.monsters["blob"].white.Pixels != nil || g.art.monsters["shroom"].white.Pixels == nil || g.art.chars["hero"].white.Pixels == nil {
		t.Error("releasing the courtyard keeps the blob's silhouette, or drops the shroom's, which the forest shares, or the shared set's")
	}
	// Retry plays the forest again.
	app.Post(func() { g.run.world.Step(nil); g.finishRun(); g.retry() })
	app.Settle()
	if g.run == nil || g.run.world.Chapter() != 1 {
		t.Fatal("retry did not play the forest again")
	}
}

// TestWaitedStartNeedsAnIdleMenu checks the run a chapter's start press waits for: it waits for the hit flashes to bake as well as for the chapter's set, and leaving the menu or a menu opened over it ends the wait rather than letting the run start under it.
func TestWaitedStartNeedsAnIdleMenu(t *testing.T) {
	app, g := startGame(t, desktopDev, imagesLoad(t, projectFS(t)))
	waitBaked(t, app, g)
	openChapterMenu(t, app, g)
	// state reads, on the app's graph, whether the start waits, the button's text and whether it is disabled.
	state := func(f func()) (waiting bool, text string, disabled bool) {
		app.Post(func() {
			if f != nil {
				f()
			}
			b := button(g.ui.chapters, "chapter_go")
			waiting, text, disabled = g.load.waitWorld, b.Text, b.Disabled
		})
		app.Settle()
		return
	}
	// A bake still running stands in for the chapter's atlases being baked as the set comes in.
	if waiting, text, disabled := state(func() { g.art.baking++; g.goChapter() }); !waiting || !disabled || text == g.ui.t("title.start") {
		t.Fatalf("a start pressed while the hit flashes bake: waiting %v, the button reads %q, disabled %v", waiting, text, disabled)
	}
	app.Advance(4 * stepTime)
	if g.run != nil || g.screen != screenTitle {
		t.Fatal("the run started before the hit flashes were baked")
	}
	state(func() { g.art.baking-- })
	app.Advance(stepTime)
	if g.run == nil || g.screen != screenPlay || g.load.waitWorld || g.chapterOpen {
		t.Fatal("the run did not start once the hit flashes were baked")
	}

	for _, menu := range []struct {
		name string
		open func()
	}{
		{"title", g.closeChapters},
		{"settings", g.openSettings},
		{"leaderboard", g.openBoard},
		{"name prompt", func() { g.online.prompt.open = true }},
	} {
		state(func() {
			g.online.prompt.open = false
			g.showTitle()
			g.openChapters()
			g.art.baking++
			g.goChapter()
			menu.open()
		})
		app.Advance(stepTime)
		state(func() { g.art.baking-- })
		app.Advance(4 * stepTime)
		waiting, text, disabled := state(nil)
		if g.screen != screenTitle || waiting || text != g.ui.t("title.start") || disabled {
			t.Errorf("with the %s opened over a waiting chapter menu the screen is %v, waiting %v, and the button reads %q, disabled %v", menu.name, g.screen, waiting, text, disabled)
		}
	}
}
