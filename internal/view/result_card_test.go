package view

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/gameui"
	"github.com/nsgo-dev/nsgo-game/pkg/sound"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// upright is a phone held upright, as a mobile browser leaves it outside full screen.
var upright = device{"phone_portrait", phone.h, phone.w, core.IdiomPhone, core.Edges{Top: 47, Bottom: 34}}

// toTheResult starts a run on app and lets a rival fell the hero, leaving the result just shown.
func toTheResult(t *testing.T, app *nsgotest.App, g *orbitGame) {
	t.Helper()
	playFromTitle(app)
	app.Advance(2 * time.Second)
	playToTheEnd(t, app, g, overwhelm(g))
}

// TestResultCardFitsEveryView checks that the result card shows whole inside the safe area on a phone either way up, a tablet and a desktop: the stacked card on the upright phone and the wide one elsewhere, enlarged on the larger views, with every node named for screen readers inside the view.
func TestResultCardFitsEveryView(t *testing.T) {
	for _, dev := range append(slices.Clone(devices), upright) {
		t.Run(dev.name, func(t *testing.T) {
			app, g := startGame(t, dev)
			toTheResult(t, app, g)
			settleResult(app)
			want := g.ui.resultWide
			if dev == upright {
				want = g.ui.resultTall
			}
			if g.ui.result != want {
				t.Fatalf("the result shows the %s card", map[bool]string{true: "wide", false: "tall"}[g.ui.result == g.ui.resultWide])
			}
			p := onScreen(g.ui.result, g.ui.result.Widget("result_panel").Bounds())
			left, top := dev.safe.Left, dev.safe.Top
			right, bottom := dev.w-dev.safe.Right, dev.h-dev.safe.Bottom
			if p.Origin.X < left || p.Origin.Y < top || p.Origin.X+p.Size.Width > right || p.Origin.Y+p.Size.Height > bottom {
				t.Errorf("the card at %+v is not inside the safe area (%v, %v)-(%v, %v)", p, left, top, right, bottom)
			}
			if dev == desktopDev || dev == tablet {
				if z := p.Size.Width / g.ui.result.Widget("result_panel").Bounds().Size.Width; z < 1.2 {
					t.Errorf("the card is drawn at %.2f its laid-out size on a large view", z)
				}
			}
			for _, n := range canvasNodes(t, app) {
				if len(n.ID) > 7 && n.ID[:7] == "result_" && (n.Bounds.Origin.X < 0 || n.Bounds.Origin.Y < 0 || n.Bounds.Origin.X+n.Bounds.Size.Width > dev.w || n.Bounds.Origin.Y+n.Bounds.Size.Height > dev.h) {
					t.Errorf("node %s at %+v is outside the view", n.ID, n.Bounds)
				}
			}
		})
	}
}

// TestResultCardFollowsTheDeviceTurning turns a phone on the result and checks the card swaps, keeping the run's numbers and the focus.
func TestResultCardFollowsTheDeviceTurning(t *testing.T) {
	app, g := startGame(t, phone)
	toTheResult(t, app, g)
	settleResult(app)
	app.Key("right")
	app.Advance(stepTime)
	focused := g.ui.result.Navigator.Focused()
	if focused == nil {
		t.Fatal("the arrow key focused nothing")
	}
	app.Resize(upright.w, upright.h)
	app.Advance(stepTime)
	if g.ui.result != g.ui.resultTall {
		t.Fatal("the upright phone does not show the stacked card")
	}
	for _, id := range []string{"result_score", "result_time", "result_rank", "result_best"} {
		if a, b := label(g.ui.resultWide, id).Text, label(g.ui.resultTall, id).Text; a != b {
			t.Errorf("%s reads %q on the wide card and %q on the tall", id, a, b)
		}
	}
	if f := g.ui.resultTall.Navigator.Focused(); f == nil || f != button(g.ui.resultTall, idOf(g.ui.resultWide, focused)) {
		t.Errorf("the focus did not follow the card: %v", f)
	}
	app.Resize(phone.w, phone.h)
	app.Advance(stepTime)
	if g.ui.result != g.ui.resultWide {
		t.Fatal("the phone back on its side does not show the wide card")
	}
}

// idOf returns the node id of w in b, or "" when it is not one of b's.
func idOf(b *gameui.BuiltScreen, w gameui.Widget) string {
	for id, n := range b.Nodes {
		if n == w {
			return id
		}
	}
	return ""
}

// TestGitHubButtonOpensTheRepository opens the game's repository from the result card by a tap, the keyboard and a screen reader's activation, and checks the button is named as a link.
func TestGitHubButtonOpensTheRepository(t *testing.T) {
	app, g := startGame(t, desktopDev)
	toTheResult(t, app, g)
	settleResult(app)
	tap(t, app, g.ui.result, "result_github")
	if !slices.Equal(app.OpenedURLs, []string{repoURL}) {
		t.Fatalf("a tap opened %v, want %s", app.OpenedURLs, repoURL)
	}
	if g.screen != screenResult {
		t.Fatal("opening the repository left the result")
	}

	gh := button(g.ui.result, "result_github")
	for range 4 {
		if g.ui.result.Navigator.Focused() == gh {
			break
		}
		app.Key("right")
		app.Advance(stepTime)
	}
	if g.ui.result.Navigator.Focused() != gh {
		t.Fatal("the arrow keys do not reach the GitHub button")
	}
	app.Key("enter")
	app.Advance(stepTime)
	if len(app.OpenedURLs) != 2 || app.OpenedURLs[1] != repoURL {
		t.Fatalf("Enter on the GitHub button opened %v", app.OpenedURLs)
	}

	n := nodeByID(canvasNodes(t, app), "result_github")
	if n == nil || n.Role != core.RoleLink || n.Label != g.ui.t("result.github") {
		t.Fatalf("the GitHub button reads %+v, want a link named %q", n, g.ui.t("result.github"))
	}
	app.AccessibilityAction("result_github", core.ActionActivate)
	app.Advance(stepTime)
	if len(app.OpenedURLs) != 3 {
		t.Fatalf("a screen reader's activation opened %v", app.OpenedURLs)
	}

	// Retry stays the main button: Enter with nothing in focus starts a run, not the repository.
	g.ui.result.Root.ClearFocus()
	app.Key("enter")
	app.Advance(stepTime)
	if len(app.OpenedURLs) != 3 || g.screen != screenPlay {
		t.Errorf("Enter with nothing in focus opened %v and left screen %d", app.OpenedURLs, g.screen)
	}
}

// TestResultCardComesInInStages checks the card's entrance: nothing of the tiles, the badge or the tip right as it shows, the tiles in before the score lands, everything in once it has settled, and all of it at once with reduced motion.
func TestResultCardComesInInStages(t *testing.T) {
	app, g := startGame(t, desktopDev)
	toTheResult(t, app, g)
	g.run.resultSteps, g.alpha = 0, 0
	if g.cardShare(tileAt, tileSteps) != 0 || g.cardShare(badgeAt, badgeSteps) != 0 || g.cardShare(tipAt, tipSteps) != 0 {
		t.Error("parts of the card are in as it shows")
	}
	g.run.resultSteps = countEnd
	if k := g.cardShare(tileAt+tileGap*(len(resultTiles)-1), tileSteps); k != 1 {
		t.Errorf("the last tile is %.2f in when the score lands", k)
	}
	g.run.resultSteps = resultSettleSteps
	for _, at := range []int{0, titleAt, tileAt, sideAt, buildAt, badgeAt, tipAt} {
		if k := g.cardShare(at, badgeSteps); k != 1 {
			t.Errorf("the part coming in at step %d is %.2f in once the card has settled", at, k)
		}
	}
	on := true
	g.prof.ReduceMotion = &on
	g.run.resultSteps = 0
	if g.cardShare(badgeAt, badgeSteps) != 1 || g.shine(badgeAt) >= 0 {
		t.Error("with reduced motion the card does not show whole and still at once")
	}
}

// resultSounds returns the result card's synthesized effects as a platform decodes them, by effect.
func resultSounds() map[sfx][]byte {
	out := map[sfx][]byte{}
	for _, e := range []sfx{sfxTick, sfxChime, sfxSparkle, sfxWhoosh} {
		data, err := sound.EncodeWAV(effectSpecs[e].synth(), synthRate, 1)
		if err != nil {
			panic(err)
		}
		out[e] = data
	}
	return out
}

// plays counts the plays of each result effect on app.
func plays(app *nsgotest.App, fx map[sfx][]byte) map[sfx]int {
	n := map[sfx]int{}
	for _, s := range app.Sounds {
		for e, data := range fx {
			if bytes.Equal(s.Source.Data, data) {
				n[e] += len(s.Plays)
			}
		}
	}
	return n
}

// TestResultCardSounds checks the card's sounds on a first run, a new record: the whoosh as it shows, ticks while the score counts up, the chime as it lands and the sparkle for the record; with reduced motion, no whoosh nor ticks, the chime and the sparkle at once.
func TestResultCardSounds(t *testing.T) {
	for _, still := range []bool{false, true} {
		fx := resultSounds()
		durations := map[string]time.Duration{}
		for _, data := range fx {
			durations[string(data)] = time.Second
		}
		withAudio := func(a *nsgotest.App) { a.AudioDurations = durations }
		app, g := startGame(t, desktopDev, nsgotest.Environment(core.Environment{SafeArea: desktopDev.safe, Locale: testLocale, Audio: true}), withAudio)
		app.Advance(time.Second)
		if still {
			on := true
			g.prof.ReduceMotion = &on
		}
		toTheResult(t, app, g)
		if !g.run.newBest {
			t.Fatal("the first run is not a new record")
		}
		settleResult(app)
		// Nothing else plays these, so every play is the card's.
		got := plays(app, fx)
		if still {
			if got[sfxWhoosh] != 0 || got[sfxTick] != 0 || got[sfxChime] != 1 || got[sfxSparkle] < 1 {
				t.Errorf("with reduced motion the card played %v", got)
			}
			continue
		}
		if got[sfxWhoosh] != 1 || got[sfxTick] < 3 || got[sfxChime] != 1 || got[sfxSparkle] < 1 {
			t.Errorf("the card played %v: want a whoosh, ticks, a chime and a sparkle", got)
		}
	}
}

// TestSynthesizedSoundsAreSound checks the synthesized effects: about as long as meant, peaking at -1 dBFS as the shipped effects do, silent at their ends, and the same on every call. With SYNTH_DUMP set to a directory, it writes them there as WAV files, for listening and for measuring their loudness.
func TestSynthesizedSoundsAreSound(t *testing.T) {
	dir := os.Getenv("SYNTH_DUMP")
	for name, s := range map[string]func() []float64{"tick": synthTick, "chime": synthChime, "sparkle": synthSparkle, "whoosh": synthWhoosh, "shatter": synthShatter} {
		a, b := s(), s()
		if !slices.Equal(a, b) {
			t.Errorf("%s differs between calls", name)
		}
		if len(a) < synthRate/50 || len(a) > 2*synthRate {
			t.Errorf("%s is %d samples long", name, len(a))
		}
		peak := 0.0
		for _, v := range a {
			peak = max(peak, math.Abs(v))
		}
		if want := math.Pow(10, -1.0/20); math.Abs(peak-want) > 1e-9 {
			t.Errorf("%s peaks at %.4f, want %.4f (-1 dBFS)", name, peak, want)
		}
		if math.Abs(a[0]) > 0.05 || a[len(a)-1] != 0 {
			t.Errorf("%s starts at %.3f and ends at %.3f, want near silence", name, a[0], a[len(a)-1])
		}
		if dir == "" {
			continue
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		data, err := sound.EncodeWAV(a, synthRate, 1)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name+".wav"), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
