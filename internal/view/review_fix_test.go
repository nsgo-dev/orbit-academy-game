package view

import (
	"image"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/gameui"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// TestGroundTileScale checks that a ground tile is drawn at a scale where its texture's details read smaller than a student: a tile spans well under four student heights.
func TestGroundTileScale(t *testing.T) {
	if groundTile > 4*charHeight {
		t.Errorf("a ground tile spans %d world units, %.1f student heights", groundTile, float64(groundTile)/charHeight)
	}
}

// TestPipsFitTheSlot checks that a slot's row of level pips lies inside its frame at every device class's slot size.
func TestPipsFitTheSlot(t *testing.T) {
	for _, sz := range []float32{40, 52, 56} {
		first, r, step := pipRow(sz)
		left, right := first-r, first+float32(sim.MaxLevel-1)*step+r
		if left < pipInset-0.01 || right > sz-pipInset+0.01 || r < 1.2 || step <= 2*r {
			t.Errorf("slot %v: pips from %.2f to %.2f, radius %.2f, step %.2f", sz, left, right, r, step)
		}
	}
}

// TestPauseFreezesPlayTimers pauses a run for longer than the boss banner shows and checks the banner, a slot's glow and a tooltip are still due when play resumes.
func TestPauseFreezesPlayTimers(t *testing.T) {
	app, g := startGame(t, desktopDev)
	playFromTitle(app)
	app.Advance(time.Second)
	now := g.playClock.Seconds()
	g.banner, g.bannerUntil = "boss", now+3
	g.slotPulse[0] = now + slotPulseTime
	g.tooltipSlot, g.tooltipUntil = 0, now+tooltipTime
	g.setPaused(true)
	app.Advance(5 * time.Second)
	if g.playClock.Seconds() != now {
		t.Fatalf("the play clock moved from %.2f to %.2f while paused", now, g.playClock.Seconds())
	}
	g.setPaused(false)
	app.Advance(stepTime)
	if p := g.playClock.Seconds(); p >= g.bannerUntil || p >= g.slotPulse[0] || p >= g.tooltipUntil {
		t.Errorf("after the pause the play clock is %.2f, past the banner %.2f, glow %.2f or tooltip %.2f", p, g.bannerUntil, g.slotPulse[0], g.tooltipUntil)
	}
}

// TestResizeWhilePausedFillsHUD pauses a run and narrows the window into the tablet layout, and checks the tablet HUD shows the run at once rather than its templates, and that the settings still hide the haptics switch on a mouse-driven machine.
func TestResizeWhilePausedFillsHUD(t *testing.T) {
	app, g := startGame(t, desktopDev)
	playFromTitle(app)
	app.Advance(3 * time.Second)
	g.setPaused(true)
	app.Resize(1000, 800)
	app.Advance(500 * time.Millisecond)
	if g.ui.class != gameui.DeviceTablet {
		t.Fatalf("a 1000x800 window is %v", g.ui.class)
	}
	checkHUD(t, g)
	for i := range boardRows {
		l := label(g.ui.hud, g.ui.ids.rows[i])
		if !l.Hidden && strings.Contains(l.Text, "{") {
			t.Errorf("row %d reads %q", i+1, l.Text)
		}
	}
	if l := label(g.ui.hud, g.ui.ids.rowYou); !l.Hidden && strings.Contains(l.Text, "{") {
		t.Errorf("the hero's own row reads %q", l.Text)
	}
	g.openSettings()
	if !button(g.ui.settings, "haptics").Hidden {
		t.Error("a desktop window in the tablet layout shows the haptics switch")
	}
}

// TestClassChangeKeepsHiddenNodes opens the settings on a mouse-driven machine and narrows the window into the tablet layout and back, and checks that a device-class change keeps what the game hid or showed: the haptics switch stays hidden and the title's list of other runs stays shown.
func TestClassChangeKeepsHiddenNodes(t *testing.T) {
	app, g := startGame(t, desktopDev)
	g.prof.Best = []score{{Ticks: 200 * stepRate, Chapter: "courtyard"}, {Ticks: 130 * stepRate, Chapter: "courtyard"}}
	g.fillBest()
	g.openSettings()
	for _, want := range []gameui.DeviceClass{gameui.DeviceTablet, gameui.DeviceDesktop} {
		if want == gameui.DeviceTablet {
			app.Resize(1000, 800)
		} else {
			app.Resize(desktopDev.w, desktopDev.h)
		}
		app.Advance(stepTime)
		if g.ui.class != want {
			t.Fatalf("the window is %v, not %v", g.ui.class, want)
		}
		if !button(g.ui.settings, "haptics").Hidden {
			t.Errorf("the %v layout shows the haptics switch", want)
		}
		if label(g.ui.title, "best_more").Hidden {
			t.Errorf("the %v layout hides the other runs", want)
		}
	}
}

// TestTitleListsSavedRuns checks that the title shows every saved run: the best in full and the others' scores.
func TestTitleListsSavedRuns(t *testing.T) {
	_, g := startGame(t, desktopDev)
	if !label(g.ui.title, "best_more").Hidden {
		t.Error("the title lists other runs before any run")
	}
	g.prof.Best = []score{{Ticks: 200 * stepRate, Points: 2000, Chapter: "courtyard"}, {Ticks: 130 * stepRate, Points: 1300, Chapter: "courtyard"}, {Ticks: 75 * stepRate, Points: 750, Chapter: "courtyard"}}
	g.fillBest()
	more := label(g.ui.title, "best_more")
	if more.Hidden || !strings.Contains(more.Text, g.ui.num(1300)) || !strings.Contains(more.Text, "750") {
		t.Errorf("the other runs read %q (hidden %v)", more.Text, more.Hidden)
	}
}

// TestLandmarksStaySparse thins many generated chunks and checks no chunk shows a landmark kind twice or two landmarks on top of each other, that most chunks show no magic circle, and that nothing stands on the run's star altars and sealed vaults while filler elsewhere always shows.
func TestLandmarksStaySparse(t *testing.T) {
	app, g := startGame(t, desktopDev)
	playFromTitle(app)
	app.Advance(stepTime)
	kinds := g.data.Chunks.Kinds
	index := map[string]int{}
	for i, k := range kinds {
		index[k.ID] = i
	}
	circles, chunks := 0, 0
	for cy := int32(-20); cy < 20; cy++ {
		for cx := int32(-20); cx < 20; cx++ {
			// A crowded chunk: every landmark kind several times over, some close together.
			c := sim.ChunkState{Key: sim.ChunkKey{X: cx, Y: cy}}
			for j, id := range []string{"puddle", "rock", "flowers", "puddle", "mushroom", "rock", "mushroom", "tree", "puddle", "rock"} {
				c.Decorations[j] = sim.Decoration{Kind: index[id], Pos: sim.Vec{X: float64(cx)*512 + float64(j%4)*120, Y: float64(cy)*512 + float64(j/4)*150}}
				c.NumDecorations++
			}
			hidden := g.hiddenLandmarks(&c)
			seen := map[string]bool{}
			var kept []sim.Vec
			for j, dec := range c.DecorationList() {
				id := kinds[dec.Kind].ID
				// Nothing stands on a star altar or a sealed vault: whatever lies near one of the run's landmarks is hidden, filler included.
				if g.nearLandmark(dec.Pos) {
					if hidden&(1<<j) == 0 {
						t.Fatalf("chunk %v shows %s on a landmark", c.Key, id)
					}
					continue
				}
				if hidden&(1<<j) != 0 || !landmarkKinds[id] {
					if !landmarkKinds[id] && hidden&(1<<j) != 0 {
						t.Fatalf("chunk %v hides filler %s", c.Key, id)
					}
					continue
				}
				if seen[id] {
					t.Fatalf("chunk %v shows %s twice", c.Key, id)
				}
				seen[id] = true
				for _, p := range kept {
					if p.Sub(dec.Pos).LenSq() < landmarkGap*landmarkGap {
						t.Fatalf("chunk %v shows two landmarks %.0f apart", c.Key, math.Sqrt(p.Sub(dec.Pos).LenSq()))
					}
				}
				kept = append(kept, dec.Pos)
				if id == "puddle" {
					circles++
				}
			}
			chunks++
		}
	}
	if share := float64(circles) / float64(chunks); share > 0.5 || share < 0.1 {
		t.Errorf("%.0f%% of chunks show a magic circle", share*100)
	}
}

// TestHitFlashIsWhite checks that every student and monster has a baked white silhouette for its hit flash, white where the atlas is covered and clear where it is not, and that the flash fades over the hit-flash time.
func TestHitFlashIsWhite(t *testing.T) {
	app, g := startGame(t, devices[0])
	imgs, _ := loadResourceImages(t)
	// The art belongs to the app's graph: take the baked images there and check them here.
	type baked struct {
		uri   string
		white *image.RGBA
	}
	all := map[string]baked{}
	app.Post(func() {
		for _, set := range []map[string]*animated{g.art.chars, g.art.monsters} {
			for id, a := range set {
				all[id] = baked{a.uri, a.white.Pixels}
			}
		}
	})
	app.Settle()
	for id, a := range all {
		white := a.white
		if white == nil {
			t.Errorf("%s has no hit-flash silhouette", id)
			continue
		}
		src := imgs[a.uri]
		b := src.Bounds()
		if white.Rect.Dx() != (b.Dx()+silhouetteDiv-1)/silhouetteDiv || white.Rect.Dy() != (b.Dy()+silhouetteDiv-1)/silhouetteDiv {
			t.Errorf("%s: silhouette is %v for a %v atlas", id, white.Rect, b)
		}
		covered := 0
		for i := 0; i < len(white.Pix); i += 4 {
			p := white.Pix[i : i+4]
			if p[0] != p[3] || p[1] != p[3] || p[2] != p[3] {
				t.Fatalf("%s: silhouette pixel %v is not white", id, p)
			}
			if p[3] == 0xff {
				covered++
			}
		}
		if covered == 0 {
			t.Errorf("%s: silhouette is empty", id)
		}
		// A covered pixel of the atlas is covered in the silhouette too.
		x, y := b.Min.X+b.Dx()/2, b.Min.Y+b.Dy()/2
		for ; y < b.Max.Y; y++ {
			if _, _, _, a := src.At(x, y).RGBA(); a == 0xffff {
				break
			}
		}
		if y < b.Max.Y && white.Pix[(y/silhouetteDiv)*white.Stride+(x/silhouetteDiv)*4+3] == 0 {
			t.Errorf("%s: silhouette is clear at (%d, %d) where the atlas is covered", id, x, y)
		}
	}
	total := int(math.Round(g.data.Player.HitFlashSeconds * float64(g.data.World.TickRate)))
	if ms := float64(total) * 1000 / float64(g.data.World.TickRate); ms < 80 || ms > 120 {
		t.Errorf("the hit flash lasts %.0f ms", ms)
	}
	if g.flashAlpha(total) < 0.85 || g.flashAlpha(total/2) >= g.flashAlpha(total) || g.flashAlpha(0) != 0 {
		t.Errorf("the flash does not fade: %v, %v, %v", g.flashAlpha(total), g.flashAlpha(total/2), g.flashAlpha(0))
	}
}

// TestResultPortraitFadesAtItsCutEdges checks that the result screen's portrait is clear along its left and bottom edges, where the square picture cuts through the hair and coat, and keeps the face untouched.
func TestResultPortraitFadesAtItsCutEdges(t *testing.T) {
	app, g := startGame(t, devices[0])
	var px *image.RGBA
	app.Post(func() { px = g.art.portraitFaded.Pixels })
	app.Settle()
	if px == nil {
		t.Fatal("the faded portrait was not baked")
	}
	w, h := px.Rect.Dx(), px.Rect.Dy()
	alpha := func(x, y int) uint8 { return px.Pix[y*px.Stride+x*4+3] }
	for y := range h {
		if a := alpha(0, y); a > 8 {
			t.Fatalf("the left edge shows at row %d (alpha %d)", y, a)
		}
	}
	for x := range w {
		if a := alpha(x, h-1); a > 8 {
			t.Fatalf("the bottom edge shows at column %d (alpha %d)", x, a)
		}
	}
	// The face, in the upper middle of the picture, is as opaque as in the source.
	maxA := uint8(0)
	for y := h / 4; y < h/2; y++ {
		for x := w / 2; x < 3*w/4; x++ {
			maxA = max(maxA, alpha(x, y))
		}
	}
	if maxA < 0xf0 {
		t.Errorf("the face is faded too: alpha at most %d", maxA)
	}
}
