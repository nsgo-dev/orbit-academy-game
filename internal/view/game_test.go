package view

import (
	"fmt"
	"image"
	"io/fs"
	"math"
	"os"
	"path"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/gameui"
	"github.com/nsgo-dev/nsgo-game/pkg/l10n"
	"github.com/nsgo-dev/nsgo-game/pkg/project"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gamepad"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// TestMain gives the platform the main thread under nsgo test -target.
func TestMain(m *testing.M) { nsgotest.Main(m) }

// projectDir is the project root, which holds game.yaml, ui/ and resources/, from this package's directory, where the tests run.
const projectDir = "../.."

// projectFS returns the project root, skipping the test where it is not readable, as on a phone, a simulator or the web under nsgo test -target: the data the root package embeds and hands to Root cannot be embedded here, as go:embed does not reach parent directories.
func projectFS(t testing.TB) fs.FS {
	t.Helper()
	if _, err := os.Stat(path.Join(projectDir, "resources")); err != nil {
		t.Skipf("the project directory is not readable here: %v", err)
	}
	return os.DirFS(projectDir)
}

// projectFile returns the project's parsed game.yaml, as the root package passes it to Root.
func projectFile(t testing.TB, fsys fs.FS) *project.File {
	t.Helper()
	data, err := fs.ReadFile(fsys, project.FileName)
	if err != nil {
		t.Fatal(err)
	}
	f, err := project.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// stepTime is one fixed step of the game loop.
const stepTime = time.Second / stepRate

// device is a screen the tests play on.
type device struct {
	name  string
	w, h  core.Points
	idiom core.Idiom
	safe  core.Edges
}

// The devices of DESIGN.md's Tests: phone landscape with a 47 pt notch on the left, tablet and desktop.
var (
	phone      = device{"phone", 844, 390, core.IdiomPhone, core.Edges{Left: 47, Bottom: 21}}
	tablet     = device{"tablet", 1180, 820, core.IdiomTablet, core.Edges{Top: 24, Bottom: 20}}
	desktopDev = device{"desktop", 1440, 900, core.IdiomDesktop, core.Edges{}}
	devices    = []device{phone, tablet, desktopDev}
)

// testLocale is the system locale the tests play in unless they say otherwise: the game's first language, whose strings they check.
const testLocale = "zh-Hans"

// startWith starts a headless app of root.
func startWith(t testing.TB, root func(*core.Scope) core.Node, opts ...nsgotest.Option) *nsgotest.App {
	t.Helper()
	return nsgotest.Start(t, root, opts...)
}

// startGame starts the game on dev with a fixed seed and returns it on the title screen, with no leaderboard server.
func startGame(t testing.TB, dev device, opts ...nsgotest.Option) (*nsgotest.App, *orbitGame) {
	t.Helper()
	return startGameWith(t, dev, "", opts...)
}

// startGameWith starts the game as startGame does, talking to the leaderboard server at serverURL.
func startGameWith(t testing.TB, dev device, serverURL string, opts ...nsgotest.Option) (*nsgotest.App, *orbitGame) {
	t.Helper()
	files := projectFS(t)
	proj := projectFile(t, files)
	var g *orbitGame
	all := append([]nsgotest.Option{
		imagesLoad(t, files),
		nsgotest.Size(dev.w, dev.h),
		nsgotest.Idiom(dev.idiom),
		nsgotest.Environment(core.Environment{SafeArea: dev.safe, Locale: testLocale}),
	}, opts...)
	app := startWith(t, func(cx *core.Scope) core.Node {
		return root(cx, gameOptions{seed: 20261130, project: proj, files: files, serverURL: serverURL}, func(gg *orbitGame) { g = gg })
	}, all...)
	if g == nil {
		t.Fatal("the game did not start")
	}
	// Long stretches of play take the first card of every offer at once; the offer screen's own tests turn this off.
	g.autoOffers = true
	app.Advance(stepTime)
	waitBaked(t, app, g)
	return app, g
}

// imagesLoad makes every image in the project's resources/ load in the headless app, as the platform loads them, so the title's start button waits for nothing.
func imagesLoad(t testing.TB, files fs.FS) nsgotest.Option {
	t.Helper()
	sizes := map[string]core.Size{}
	err := fs.WalkDir(files, "resources", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || (path.Ext(name) != ".png" && path.Ext(name) != ".jpg") {
			return err
		}
		f, err := files.Open(name)
		if err != nil {
			return err
		}
		defer f.Close()
		cfg, _, err := image.DecodeConfig(f)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		sizes["asset:"+strings.TrimPrefix(name, "resources/")] = core.Size{Width: core.Points(cfg.Width), Height: core.Points(cfg.Height)}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return func(a *nsgotest.App) { a.ImageSizes = sizes }
}

// waitBaked waits, for a few real seconds at most, until the art has baked its hit-flash silhouettes and faded portrait, which it does on another goroutine, so renders show them, and both asset sets have answered.
func waitBaked(t testing.TB, app *nsgotest.App, g *orbitGame) {
	t.Helper()
	// The art belongs to the app's graph; read it there.
	state := func() (n int, err error) {
		app.Post(func() {
			n, err = g.art.baking, g.art.bakeErr
			if slices.ContainsFunc(g.load.sets(), func(s *assetSet) bool { return s.state == loadPending }) {
				n++
			}
		})
		app.Settle()
		return n, err
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		n, err := state()
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d images still baking", n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// centre returns the middle of a built screen's node.
func centre(t *testing.T, s *gameui.BuiltScreen, id string) core.Point {
	t.Helper()
	w := s.Widget(id)
	if w == nil {
		t.Fatalf("no node %s", id)
	}
	if w.Bounds().Size.Width <= 0 {
		t.Fatalf("node %s is not laid out", id)
	}
	// A screen drawn through a viewport, as the enlarged result card is, shows its nodes scaled.
	b := onScreen(s, w.Bounds())
	return core.Point{X: b.Origin.X + b.Size.Width/2, Y: b.Origin.Y + b.Size.Height/2}
}

// slide presses a slider of a built screen a fraction of the way along its track, as a finger or the mouse sets it.
func slide(t *testing.T, app *nsgotest.App, s *gameui.BuiltScreen, id string, fraction float32) {
	t.Helper()
	sl, ok := s.Widget(id).(*gameui.Slider)
	if !ok {
		t.Fatalf("no slider %s", id)
	}
	tr := sl.TrackBounds()
	if tr.Size.Width <= 0 {
		t.Fatalf("slider %s is not laid out", id)
	}
	app.PressAt("game-view", core.Point{X: tr.Origin.X + core.Points(fraction)*tr.Size.Width, Y: tr.Origin.Y + tr.Size.Height/2})
	app.Advance(stepTime)
}

// tap presses a node of a built screen as a finger or the mouse does.
func tap(t *testing.T, app *nsgotest.App, s *gameui.BuiltScreen, id string) {
	t.Helper()
	app.PressAt("game-view", centre(t, s, id))
	app.Advance(stepTime)
}

// tapStart taps the title's start, which opens the chapter menu, and then the menu's start, which plays the chosen chapter.
func tapStart(t *testing.T, app *nsgotest.App, g *orbitGame) {
	t.Helper()
	tap(t, app, g.ui.title, "start")
	tap(t, app, g.ui.chapters, "chapter_go")
}

// playFromTitle presses Enter on the title, which opens the chapter menu, and Enter again, which plays the chosen chapter.
func playFromTitle(app *nsgotest.App) {
	app.Key("enter")
	app.Advance(stepTime)
	app.Key("enter")
}

// hero returns the human player.
func hero(t *testing.T, g *orbitGame) sim.PlayerState {
	t.Helper()
	if g.run == nil {
		t.Fatal("no run")
	}
	h, ok := g.run.view.Player(g.run.human)
	if !ok {
		t.Fatal("the hero is not in the world")
	}
	return h
}

// labelText returns the text of a HUD label for the device class shown.
func labelText(g *orbitGame, base string) string {
	if l := label(g.ui.hud, g.ui.hudID(base)); l != nil && !l.Hidden {
		return l.Text
	}
	return ""
}

// checkHUD checks that the HUD shows the world: the hero's survival time and kills, and the leaderboard's leader.
func checkHUD(t *testing.T, g *orbitGame) {
	t.Helper()
	h := hero(t, g)
	v := g.run.view
	if got, want := labelText(g, "timer"), formatClock(float64(h.SurvivalTicks(v.Tick()))/stepRate); got != want {
		t.Errorf("timer shows %q, want %q", got, want)
	}
	if got, want := labelText(g, "kills"), g.ui.t("hud.kills", l10n.Param("kills", h.Kills)); got != want {
		t.Errorf("kills shows %q, want %q", got, want)
	}
	best := h
	for i := range v.PlayerCount() {
		p := v.PlayerAt(i)
		if p.Alive && boardBefore(v, &p, &best) {
			best = p
		}
	}
	if got, name := labelText(g, "row_1"), g.playerName(&best); !strings.Contains(got, name) || !strings.Contains(got, g.ui.num(v.Score(best))) {
		t.Errorf("the leaderboard's first row is %q, want %s with score %d", got, name, v.Score(best))
	}
}

// TestKeyboardPlaysAndTheHUDFollowsTheWorld starts a run with Enter on a desktop, walks right with the arrow key, and checks the HUD against the world as time passes and the hero fights.
func TestKeyboardPlaysAndTheHUDFollowsTheWorld(t *testing.T) {
	app, g := startGame(t, desktopDev)
	if g.class != gameui.DeviceDesktop {
		t.Fatalf("a 1440x900 desktop window uses the %s layout", g.class)
	}
	playFromTitle(app)
	app.Advance(stepTime)
	if g.screen != screenPlay {
		t.Fatal("Enter did not start a run")
	}
	if !g.run.firstRun || label(g.ui.hud, "hint_desktop").Hidden {
		t.Error("the movement hint does not show on the first run")
	}
	start := hero(t, g).Pos
	app.KeyDown("right")
	app.Advance(time.Second)
	app.KeyUp("right")
	if moved := hero(t, g).Pos.X - start.X; moved < 80 {
		t.Fatalf("holding right moved the hero %v units", moved)
	}
	checkHUD(t, g)
	for range 6 {
		tick := g.run.view.Tick()
		app.Advance(5 * time.Second)
		checkHUD(t, g)
		// Hit-stop holds the world for a few steps at a time; most of the time it runs at the loop's rate.
		if steps := g.run.view.Tick() - tick; steps < 5*stepRate*8/10 {
			t.Errorf("the world stepped %d times in 5 seconds", steps)
		}
	}
	app.Key("1")
	app.Advance(stepTime)
	if g.tooltipSlot != 0 || g.clock.Seconds() >= g.tooltipUntil {
		t.Error("the 1 key did not show the first weapon's stats")
	}
	if g.cam.Height != wideCameraHeight {
		t.Errorf("the desktop camera shows %v units of height", g.cam.Height)
	}
	if !label(g.ui.hud, "hint_desktop").Hidden {
		t.Error("the movement hint still shows half a minute in")
	}
}

// TestTouchJoystickPauseAndLeaderboard plays on a phone: the start button by touch, the floating joystick under the left thumb, the pause button, which stops the world, and the collapsed leaderboard, which a tap opens.
func TestTouchJoystickPauseAndLeaderboard(t *testing.T) {
	app, g := startGame(t, phone)
	if g.class != gameui.DevicePhone || g.cam.Height != phoneCameraHeight {
		t.Fatalf("a phone uses the %s layout and a %v-unit camera", g.class, g.cam.Height)
	}
	tapStart(t, app, g)
	if g.screen != screenPlay {
		t.Fatal("the start button did not start a run")
	}
	start := hero(t, g).Pos
	at := core.Point{X: 220, Y: 260}
	finger := app.Touch("game-view", at)
	app.Advance(stepTime)
	finger.Move(core.Point{X: at.X, Y: at.Y - 90})
	app.Advance(time.Second)
	if s := g.touch.Stick("move"); !s.Active() || s.BasePosition() != at {
		t.Errorf("the joystick did not float to the thumb: active %v, base %v", s.Active(), s.BasePosition())
	}
	finger.Lift()
	app.Advance(stepTime)
	if moved := start.Y - hero(t, g).Pos.Y; moved < 80 {
		t.Fatalf("pushing the joystick up moved the hero %v units up", moved)
	}
	checkHUD(t, g)

	tap(t, app, g.ui.hud, "pause_phone")
	if !g.paused {
		t.Fatal("the pause button did not pause")
	}
	tick := g.run.view.Tick()
	app.Advance(time.Second)
	if g.run.view.Tick() != tick {
		t.Fatal("the world stepped while paused")
	}
	tap(t, app, g.ui.pause, "resume")
	app.Advance(time.Second)
	if g.paused || g.run.view.Tick() <= tick {
		t.Fatal("resume did not start the world again")
	}

	if !label(g.ui.hud, "row_phone_4").Hidden {
		t.Error("the collapsed phone leaderboard shows a fourth row")
	}
	app.PressAt("game-view", centre(t, g.ui.hud, "row_phone_1"))
	app.Advance(stepTime)
	if !g.boardExpanded || g.run.view.PlayerCount() >= 4 && label(g.ui.hud, "row_phone_4").Hidden {
		t.Error("a tap on the leaderboard did not open it")
	}
}

// TestGamepadPlaysAndPauses starts a run with the South button on a tablet, walks with the left stick and pauses with Start.
func TestGamepadPlaysAndPauses(t *testing.T) {
	app, g := startGame(t, tablet)
	if g.class != gameui.DeviceTablet || g.cam.Height != wideCameraHeight {
		t.Fatalf("a tablet uses the %s layout and a %v-unit camera", g.class, g.cam.Height)
	}
	app.ConnectGamepad(1, "Xbox Wireless Controller")
	app.Advance(stepTime)
	press := func(b gamepad.Button) {
		app.SetGamepadButton(1, b, 1)
		app.Advance(2 * stepTime)
		app.SetGamepadButton(1, b, 0)
		app.Advance(2 * stepTime)
	}
	press(gamepad.ButtonSouth)
	if !g.chapterOpen {
		t.Fatal("South on the title did not open the chapter menu")
	}
	press(gamepad.ButtonSouth)
	if g.screen != screenPlay {
		t.Fatal("South did not start a run")
	}
	start := hero(t, g).Pos
	app.SetGamepadAxis(1, gamepad.AxisLeftX, -1)
	app.Advance(time.Second)
	app.SetGamepadAxis(1, gamepad.AxisLeftX, 0)
	if moved := start.X - hero(t, g).Pos.X; moved < 80 {
		t.Fatalf("the left stick moved the hero %v units left", moved)
	}
	press(gamepad.ButtonStart)
	if !g.paused {
		t.Fatal("Start did not pause")
	}
	press(gamepad.ButtonSouth)
	if g.paused {
		t.Fatal("South did not resume from the pause menu")
	}
	checkHUD(t, g)
}

// TestMouseHoldWalksTowardTheCursor holds the left button right of the hero on a desktop.
func TestMouseHoldWalksTowardTheCursor(t *testing.T) {
	app, g := startGame(t, desktopDev)
	tapStart(t, app, g)
	start := hero(t, g).Pos
	at := core.Point{X: desktopDev.w/2 + 300, Y: desktopDev.h / 2}
	app.MouseDownAt("game-view", at, core.MouseButtonLeft)
	app.Advance(time.Second)
	app.MouseUpAt("game-view", at, core.MouseButtonLeft)
	if moved := hero(t, g).Pos.X - start.X; moved < 80 {
		t.Fatalf("holding the mouse right of the hero moved them %v units", moved)
	}
	stop := hero(t, g).Pos
	app.Advance(time.Second)
	if drift := hero(t, g).Pos.Dist(stop); drift > 40 {
		t.Errorf("the hero walked on %v units after the button came up", drift)
	}
}

// TestEscapePausesTheWorld pauses with Escape on a desktop and opens the settings from the HUD's button.
func TestEscapePausesTheWorld(t *testing.T) {
	app, g := startGame(t, desktopDev)
	playFromTitle(app)
	app.Advance(time.Second)
	app.Key("escape")
	app.Advance(stepTime)
	if !g.paused {
		t.Fatal("Escape did not pause")
	}
	tick := g.run.view.Tick()
	app.Advance(time.Second)
	if g.run.view.Tick() != tick {
		t.Fatal("the world stepped while paused")
	}
	app.Key("escape")
	app.Advance(stepTime)
	if g.paused {
		t.Fatal("Escape did not resume")
	}
	tap(t, app, g.ui.hud, "settings_desktop")
	if !g.paused || !g.settingsOpen {
		t.Fatal("the settings button did not open the settings over a paused game")
	}
	app.Key("escape")
	app.Advance(stepTime)
	if g.settingsOpen || !g.paused {
		t.Fatal("Escape did not close the settings back to the pause menu")
	}
}

// keep returns the app's storage as a map, to start another app with it.
func keep(app *nsgotest.App) map[string]string {
	kept := map[string]string{}
	st := app.Storage()
	for _, k := range st.Keys() {
		kept[k], _ = st.GetItem(k)
	}
	return kept
}

// overwhelm adds a maxed-out student right beside the hero, whose weapons end the run quickly, and returns its id. It is not a bot, so it stands where it is: a bot politely keeps out of a weaker player's way and leaves the monsters coming for the hero alone, so the hero could not catch it.
func overwhelm(g *orbitGame) sim.PlayerID {
	h, _ := g.run.view.Player(g.run.human)
	return g.run.world.AddPlayer(sim.PlayerSpec{
		Name: "kane", Skin: "cat", Personality: 0,
		Pos: h.Pos.Add(sim.Vec{X: 36}),
		Weapons: []sim.WeaponState{
			{Kind: sim.WeaponLolly, Level: sim.MaxLevel},
			{Kind: sim.WeaponStar, Level: sim.MaxLevel},
			{Kind: sim.WeaponYoyo, Level: sim.MaxLevel},
			{Kind: sim.WeaponZap, Level: sim.MaxLevel},
		},
	})
}

// settleResult advances past the result card's entrance, so its numbers show their final values and every part of it is in.
func settleResult(app *nsgotest.App) { app.Advance((resultSettleSteps + 2) * stepTime) }

// playToTheEnd walks the hero into the rival's weapons with the arrow keys until the result shows.
func playToTheEnd(t *testing.T, app *nsgotest.App, g *orbitGame, rival sim.PlayerID) {
	t.Helper()
	held := map[string]bool{}
	hold := func(key string, on bool) {
		if held[key] != on {
			if on {
				app.KeyDown(key)
			} else {
				app.KeyUp(key)
			}
			held[key] = on
		}
	}
	defer func() {
		for k, on := range held {
			if on {
				app.KeyUp(k)
			}
		}
	}()
	for range 600 {
		if g.screen == screenResult {
			return
		}
		h, okH := g.run.view.Player(g.run.human)
		r, okR := g.run.view.Player(rival)
		if okH && okR && h.Alive && r.Alive {
			d := r.Pos.Sub(h.Pos)
			hold("right", d.X > 8)
			hold("left", d.X < -8)
			hold("down", d.Y > 8)
			hold("up", d.Y < -8)
		} else {
			for _, k := range []string{"right", "left", "down", "up"} {
				hold(k, false)
			}
		}
		app.Advance(100 * time.Millisecond)
	}
	t.Fatal("the run did not end")
}

// TestTheRunEndsWithAResultAndKeepsTheBest ends a run, checks the result against the hero's last state, and that the best run outlives the app; Enter then plays again.
func TestTheRunEndsWithAResultAndKeepsTheBest(t *testing.T) {
	app, g := startGame(t, desktopDev)
	playFromTitle(app)
	app.Advance(2 * time.Second)
	playToTheEnd(t, app, g, overwhelm(g))
	h := hero(t, g)
	res := g.run.result
	if res.Ticks != h.SurvivalTicks(g.run.view.Tick()) || res.Kills != h.Kills || res.Knockouts != h.Knockouts || res.Tier != h.FurthestTier {
		t.Fatalf("the result %+v does not match the hero %+v", res, h)
	}
	if want := g.data.RunScore(0, res.Ticks, res.Tier); res.Points != want || want <= 0 {
		t.Fatalf("the result scores %d, want %d", res.Points, want)
	}
	settleResult(app)
	if got, want := label(g.ui.result, "result_time").Text, g.ui.t("result.time", l10n.Param("time", formatClock(float64(res.Ticks)/stepRate))); got != want {
		t.Errorf("the result's time is %q, want %q", got, want)
	}
	if !g.run.newBest || len(g.prof.Best) != 1 || g.prof.Best[0] != res {
		t.Errorf("the first run is not the best: %+v", g.prof.Best)
	}
	if !strings.HasPrefix(label(g.ui.result, "result_best").Text, g.ui.t("result.newBest")) {
		t.Errorf("the result does not call the run a new best: %q", label(g.ui.result, "result_best").Text)
	}

	again, g2 := startGame(t, desktopDev, nsgotest.Storage(keep(app)))
	want := g2.ui.t("title.best", l10n.Param("score", g2.ui.num(res.Points)), l10n.Param("time", formatClock(float64(res.Ticks)/stepRate)))
	if got := label(g2.ui.title, "best").Text; got != want {
		t.Errorf("the title shows %q, want %q", got, want)
	}
	if g2.prof.Runs != 1 {
		t.Errorf("the profile counts %d runs", g2.prof.Runs)
	}
	playFromTitle(again)
	again.Advance(stepTime)
	if g2.run == nil || g2.run.firstRun {
		t.Error("the second run counts as the first")
	}

	app.Key("enter")
	app.Advance(stepTime)
	if g.screen != screenPlay {
		t.Error("Enter on the result did not play again")
	}
}

// TestSettingsAreSaved turns reduced motion on from the title's settings, the music off and the sound effects to half, and checks they outlive the app, play through the mixer's buses, and that reduced motion stops hit-stop and shake.
func TestSettingsAreSaved(t *testing.T) {
	app, g := startGame(t, phone)
	tap(t, app, g.ui.title, "title_settings")
	if !g.settingsOpen {
		t.Fatal("the settings did not open")
	}
	if b := button(g.ui.settings, "haptics"); b.Hidden {
		t.Error("a phone's settings hide the haptics switch")
	}
	if g.prof.Music != fullVolume || g.prof.Sound != fullVolume || g.ui.music.Value != fullVolume {
		t.Fatalf("a new profile does not start at full volume: music %d, sound %d, slider %v", g.prof.Music, g.prof.Sound, g.ui.music.Value)
	}
	tap(t, app, g.ui.settings, "motion")
	slide(t, app, g.ui.settings, "music", 0)
	slide(t, app, g.ui.settings, "sound", 0.5)
	tap(t, app, g.ui.settings, "settings_back")
	if g.settingsOpen || !g.reduceMotion() || g.prof.Music != 0 || g.prof.Sound != 50 {
		t.Fatalf("settings open %v, reduce motion %v, music %d, sound %d", g.settingsOpen, g.reduceMotion(), g.prof.Music, g.prof.Sound)
	}
	_, g2 := startGame(t, desktopDev, nsgotest.Storage(keep(app)))
	if !g2.reduceMotion() || g2.prof.Music != 0 || g2.prof.Sound != 50 {
		t.Fatalf("the settings did not outlive the app: %+v", g2.prof)
	}
	if g2.ui.music.Value != 0 || g2.ui.sound.Value != 50 {
		t.Errorf("the sliders read %v and %v", g2.ui.music.Value, g2.ui.sound.Value)
	}
	// The volumes scale the mix game.yaml gives each bus.
	mx := g2.sounds.mixer
	if got := mx.Volume(musicBus); got != 0 {
		t.Errorf("the music bus plays at %v", got)
	}
	if got, want := mx.Volume(sfxBus), g2.sounds.levels[1]*0.5; math.Abs(float64(got-want)) > 1e-6 || want <= 0 {
		t.Errorf("the sfx bus plays at %v, want %v", got, want)
	}
	if mx.Master() != 1 {
		t.Errorf("the master volume is %v", mx.Master())
	}
	if b := button(g2.ui.settings, "haptics"); !b.Hidden {
		t.Error("a desktop's settings show the haptics switch")
	}
	g2.freeze(3)
	g2.kick(shakeHeavy)
	if g2.hitStop != 0 || g2.shake != 0 {
		t.Error("reduced motion still freezes and shakes")
	}
	if want := g2.ui.t("settings.motion", l10n.Param("state", g2.ui.t("settings.on"))); button(g2.ui.settings, "motion").Text != want {
		t.Errorf("the motion switch reads %q", button(g2.ui.settings, "motion").Text)
	}
}

// TestFightingMakesFeedback plays a stretch of a run and checks that the world's events turned into the view's feedback: damage numbers, sparks and level-up rings, with the hit-stop and shake heavy hits ask for.
func TestFightingMakesFeedback(t *testing.T) {
	app, g := startGame(t, desktopDev)
	playFromTitle(app)
	app.Advance(stepTime)
	var popups, sparks, rings, hits int
	for range 60 * 40 {
		app.Advance(stepTime)
		popups = max(popups, len(g.fx.popups))
		sparks = max(sparks, len(g.fx.particles))
		rings = max(rings, len(g.fx.rings))
		for _, e := range g.run.view.Events() {
			if e.Kind == sim.EventHit {
				hits++
			}
		}
		if g.screen != screenPlay {
			break
		}
	}
	if hits == 0 {
		t.Fatal("nothing was hit in 40 seconds")
	}
	if popups == 0 || sparks == 0 {
		t.Errorf("%d hits gave at most %d damage numbers and %d particles", hits, popups, sparks)
	}
	if hero(t, g).Power > 1 && rings == 0 {
		t.Error("the hero levelled up without a rune circle")
	}
}

// drawnFacesRight reports whether a's art, drawn for a body facing right (or left), shows it facing the screen's right, and whether it faces a side at all.
func drawnFacesRight(a *animated, right bool) (faces, sideways bool) {
	if a.facing == faceFront {
		return false, false
	}
	faces = a.facing == faceRight
	if a.mirrored(right) {
		faces = !faces
	}
	return faces, true
}

// TestCharactersFaceWhereTheyMove walks the hero left and then right and checks that the drawn sprite faces each way, then lets the bots and monsters move and checks every student and every sideways monster on the screen faces the way it goes.
func TestCharactersFaceWhereTheyMove(t *testing.T) {
	app, g := startGame(t, desktopDev)
	playFromTitle(app)
	app.Advance(stepTime)
	for _, key := range []string{"left", "right"} {
		app.KeyDown(key)
		app.Advance(time.Second / 2)
		lk := g.looks.players[g.run.human]
		faces, _ := drawnFacesRight(g.art.chars["hero"], lk.right)
		if want := key == "right"; faces != want || !lk.moving {
			t.Errorf("walking %s the hero is drawn facing right %v (moving %v)", key, faces, lk.moving)
		}
		app.KeyUp(key)
	}
	for _, skin := range g.data.Bots.Skins {
		for _, right := range []bool{false, true} {
			if faces, _ := drawnFacesRight(g.art.chars[skin], right); faces != right {
				t.Errorf("the %s student facing right %v is drawn facing right %v", skin, right, faces)
			}
		}
	}
	var students, monsters int
	for range 240 {
		if students > 20 && monsters > 20 || g.screen != screenPlay {
			break
		}
		app.Advance(time.Second / 2)
		v := g.run.view
		for i := range v.PlayerCount() {
			p := v.PlayerAt(i)
			lk := g.looks.players[p.ID]
			if !p.Alive || lk == nil || math.Abs(p.Facing.X) < 0.5 {
				continue
			}
			a := g.art.chars[p.Skin]
			if a == nil {
				a = g.art.chars["hero"]
			}
			if faces, _ := drawnFacesRight(a, lk.right); faces != (p.Facing.X > 0) {
				t.Fatalf("%s heading %v is drawn facing right %v", p.Name, p.Facing, faces)
			}
			students++
		}
		for i := range v.MonsterCount() {
			m := v.MonsterAt(i)
			lk := g.looks.monsters[m.ID]
			if lk == nil || math.Abs(m.Vel.X) <= walkSpeed {
				continue
			}
			faces, sideways := drawnFacesRight(g.art.monsters[g.data.Monsters[m.Kind].ID], lk.right)
			if !sideways {
				continue
			}
			if faces != (m.Vel.X > 0) {
				t.Fatalf("a %s moving at %v is drawn facing right %v", g.data.Monsters[m.Kind].ID, m.Vel, faces)
			}
			monsters++
		}
	}
	if students == 0 || monsters == 0 {
		t.Errorf("checked %d students and %d sideways monsters", students, monsters)
	}
}

// TestMonsterHealthBars fights for a while and checks the monster health bars: a hurt monster shows one, a monster at full health shows none, a bar fades and goes a few seconds after the last hit, and gathering the bars allocates nothing once warm.
func TestMonsterHealthBars(t *testing.T) {
	app, g := startGame(t, desktopDev)
	playFromTitle(app)
	app.Advance(stepTime)
	var shown, fading, onScreen int
	for range 60 * 40 {
		app.Advance(stepTime)
		if g.screen != screenPlay {
			break
		}
		p := g.projection(g.viewSize(), 1)
		bars := g.monsterBars(p, 1)
		byID := map[sim.MonsterID]hpBar{}
		for _, b := range bars {
			byID[b.id] = b
		}
		v := g.run.view
		for i := range v.MonsterCount() {
			m := v.MonsterAt(i)
			if !contains(p.worldRect(), m.Pos.X, m.Pos.Y, 0) {
				continue
			}
			onScreen++
			b, ok := byID[m.ID]
			lk := g.looks.monsters[m.ID]
			since := float64(g.looks.tick-lk.hitTick) / stepRate
			switch {
			case m.Boss:
				if !ok {
					t.Fatal("a boss on screen has no health bar")
				}
			case m.HP >= m.MaxHP && ok:
				t.Fatalf("a monster at full health shows a bar: %+v", b)
			case ok && since >= barShow+barFade:
				t.Fatalf("a monster last hit %.1f s ago still shows a bar", since)
			case !ok && m.HP < m.MaxHP && since < barShow:
				t.Fatalf("a monster hurt %.1f s ago shows no bar", since)
			}
			if ok && !m.Boss {
				shown++
				if b.frac >= 1 || b.chip < b.frac {
					t.Fatalf("a bar shows %.2f health with %.2f chip", b.frac, b.chip)
				}
				if fading == 0 {
					// Age this monster's last hit to see its bar fade and go, then put it back.
					hit := lk.hitTick
					lk.hitTick = g.looks.tick - int64((barShow+barFade/2)*stepRate)
					if b := barOf(g.monsterBars(p, 1), m.ID); b == nil || b.level <= 0 || b.level >= barAlphaSteps {
						t.Fatalf("half way through its fade a bar is %+v", b)
					}
					lk.hitTick = g.looks.tick - int64((barShow+barFade)*stepRate)
					if b := barOf(g.monsterBars(p, 1), m.ID); b != nil {
						t.Fatalf("after its fade a bar is still %+v", b)
					}
					lk.hitTick = hit
					fading++
				}
			}
		}
	}
	if shown == 0 || fading == 0 || onScreen == 0 {
		t.Fatalf("over the fight %d bars showed, %d of them fading, for %d monsters on screen", shown, fading, onScreen)
	}
	p := g.projection(g.viewSize(), 1)
	if n := testing.AllocsPerRun(20, func() { g.monsterBars(p, 1) }); n > 0 {
		t.Errorf("gathering the health bars allocates %v times a frame", n)
	}
}

// barOf returns the bar of monster id among bars, or nil.
func barOf(bars []hpBar, id sim.MonsterID) *hpBar {
	for i := range bars {
		if bars[i].id == id {
			return &bars[i]
		}
	}
	return nil
}

// TestDesktopDrawRateFollowsFocus checks that a desktop window draws at most at the world's 60 steps a second, that a run pauses and the drawing drops to a few frames a second as the window loses the focus and stops once it is hidden, and that the drawing comes back with the focus while the run waits on the pause menu; and that a phone draws as fast as its display and keeps playing while only inactive.
func TestDesktopDrawRateFollowsFocus(t *testing.T) {
	env := core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, Locale: testLocale, WindowFrame: core.WindowFrame{Width: 1440, Height: 900}}
	app, g := startGame(t, desktopDev, nsgotest.Environment(env))
	draws := func(d time.Duration) uint64 {
		var before, after uint64
		app.Post(func() { before = g.frame.GetUntracked() })
		app.Settle()
		app.Advance(d)
		app.Post(func() { after = g.frame.GetUntracked() })
		app.Settle()
		return after - before
	}
	if g.loop.DrawRate != stepRate {
		t.Fatalf("a desktop window draws at most %d frames a second, want %d", g.loop.DrawRate, stepRate)
	}
	playFromTitle(app)
	app.Advance(stepTime)
	if n := draws(time.Second); n < stepRate*9/10 || n > stepRate {
		t.Errorf("a focused desktop window drew %d frames in a second", n)
	}
	env.Lifecycle = core.LifecycleInactive
	app.SetEnvironment(env)
	if !g.paused || g.screen != screenPlay {
		t.Fatal("the run did not pause as the window lost the focus")
	}
	if n := draws(time.Second); n > inactiveDrawRate+1 {
		t.Errorf("a window without the focus drew %d frames in a second", n)
	}
	env.Lifecycle = core.LifecycleBackground
	app.SetEnvironment(env)
	if n := draws(time.Second); n != 0 {
		t.Errorf("a hidden window drew %d frames in a second", n)
	}
	env.Lifecycle = core.LifecycleActive
	app.SetEnvironment(env)
	if n := draws(time.Second); n < stepRate*9/10 {
		t.Errorf("the window drew %d frames in a second once it had the focus again", n)
	}
	if !g.paused {
		t.Error("the run resumed by itself as the window got the focus back; the player resumes it from the pause menu")
	}

	app, g = startGame(t, phone)
	if g.loop.DrawRate != 0 {
		t.Errorf("a phone caps its drawing at %d frames a second", g.loop.DrawRate)
	}
	tapStart(t, app, g)
	app.SetEnvironment(core.Environment{SafeArea: phone.safe, Locale: testLocale, Lifecycle: core.LifecycleInactive})
	if g.paused {
		t.Error("a phone paused the run while only inactive")
	}
	app.SetEnvironment(core.Environment{SafeArea: phone.safe, Locale: testLocale, Lifecycle: core.LifecycleBackground})
	if !g.paused {
		t.Error("a phone did not pause the run in the background")
	}
}

// TestHitsLandWithImpact fights for a while and checks the hit feedback: every hit the hero lands bursts at the weapon's contact point with streaks along its motion, a connecting orbiting weapon smears, a struck monster's sprite recoils away from the weapon, damage numbers pop and fly off, kills pop and shake the screen no more often than killShakeGap, and the effects stay within their caps; with reduced motion nothing shakes or freezes.
func TestHitsLandWithImpact(t *testing.T) {
	for _, reduce := range []bool{false, true} {
		app, g := startGame(t, desktopDev, nsgotest.Environment(core.Environment{Locale: testLocale, ReduceMotion: reduce}))
		playFromTitle(app)
		app.Advance(stepTime)
		var impacts, kills, smears, recoils, pops, shakes, freezes int
		lastShake := -1.0
		for range 60 * 30 {
			shookBefore := g.lastKillShake
			app.Advance(stepTime)
			if g.screen != screenPlay {
				break
			}
			if g.hitStop > 0 {
				freezes++
			}
			if g.shake > 0 {
				shakes++
			}
			if g.lastKillShake != shookBefore {
				if lastShake >= 0 && g.lastKillShake-lastShake < killShakeGap {
					t.Fatalf("kills shook the screen %.2f s apart", g.lastKillShake-lastShake)
				}
				lastShake = g.lastKillShake
			}
			for _, im := range g.fx.impacts {
				if im.age <= 1.0/stepRate+1e-9 {
					impacts++
					if im.kill {
						kills++
					} else if l := math.Hypot(im.dx, im.dy); math.Abs(l-1) > 1e-6 {
						t.Fatalf("an impact's direction %v,%v is not a unit vector", im.dx, im.dy)
					}
				}
			}
			for _, tr := range g.looks.trails {
				if tr.smear > 0 {
					smears++
				}
			}
			for _, lk := range g.looks.monsters {
				if push, _ := lk.recoil(); push > 0 {
					recoils++
				}
			}
			for _, pp := range g.fx.popups {
				if pp.pop {
					pops++
				}
			}
			if len(g.fx.impacts) > maxImpacts || len(g.fx.particles) > maxParticles || len(g.fx.popups) > maxPopups {
				t.Fatalf("%d impacts, %d particles and %d popups are in flight", len(g.fx.impacts), len(g.fx.particles), len(g.fx.popups))
			}
		}
		if impacts == 0 || kills == 0 || smears == 0 || recoils == 0 || pops == 0 {
			t.Errorf("reduce motion %v: %d impacts, %d kill pops, %d smears, %d recoils, %d popping numbers", reduce, impacts, kills, smears, recoils, pops)
		}
		if reduce && (shakes > 0 || freezes > 0) {
			t.Errorf("with reduced motion the screen shook for %d steps and froze for %d", shakes, freezes)
		}
		if !reduce && (shakes == 0 || freezes == 0) {
			t.Errorf("the hero's kills neither shook the screen (%d steps) nor froze it (%d steps)", shakes, freezes)
		}
	}
}

// TestHitStopFollowsHowOftenEventsCome pins the hit-stop lengths: light hits never stop the world, the hero's kills stop it for freezeKill steps, heavy hits for freezeHeavy, and clashes, shatters the hero takes part in and boss kills for freezeDecide.
func TestHitStopFollowsHowOftenEventsCome(t *testing.T) {
	app, g := startGame(t, desktopDev)
	playFromTitle(app)
	app.Advance(stepTime)
	r := g.run
	h, ok := r.view.Player(r.human)
	if !ok {
		t.Fatal("no hero")
	}
	monster := sim.Ref{Kind: sim.RefMonster, ID: 1 << 30}
	for _, tc := range []struct {
		name string
		ev   sim.Event
		want int
	}{
		{"light hit", sim.Event{Kind: sim.EventHit, Source: r.human, Target: monster, Pos: h.Pos, Amount: 3}, 0},
		{"heavy hit", sim.Event{Kind: sim.EventHit, Source: r.human, Target: monster, Pos: h.Pos, Amount: 30, Heavy: true}, freezeHeavy},
		{"kill", sim.Event{Kind: sim.EventKill, Source: r.human, Target: monster, Pos: h.Pos}, freezeKill},
		{"boss kill", sim.Event{Kind: sim.EventKill, Source: r.human, Target: monster, Pos: h.Pos, Boss: true}, freezeDecide},
		{"clash", sim.Event{Kind: sim.EventClash, Source: r.human, Pos: h.Pos}, freezeDecide},
		{"shatter by the hero", sim.Event{Kind: sim.EventShatter, Source: r.human, Other: r.human + 100, Pos: h.Pos, Level: 3, OtherLevel: 1}, freezeDecide},
		{"shatter of the hero's", sim.Event{Kind: sim.EventShatter, Source: r.human + 100, Other: r.human, Pos: h.Pos, Level: 3, OtherLevel: 1}, freezeDecide},
		{"shatter elsewhere", sim.Event{Kind: sim.EventShatter, Source: r.human + 100, Other: r.human + 101, Pos: h.Pos, Level: 3, OtherLevel: 1}, 0},
	} {
		g.hitStop, g.lastFreeze = 0, 0
		g.handleEvents([]sim.Event{tc.ev})
		if g.hitStop != tc.want {
			t.Errorf("%s: hit-stop = %d steps, want %d", tc.name, g.hitStop, tc.want)
		}
	}
}

// TestShatterSplintersAndHints: a rival's weapon shattering one of the hero's items throws splinters in the broken weapon's colour where it broke and shows the shatter's hint once; a shatter between two other students shows no hint.
func TestShatterSplintersAndHints(t *testing.T) {
	app, g := startGame(t, desktopDev)
	playFromTitle(app)
	app.Advance(stepTime)
	r := g.run
	h, ok := r.view.Player(r.human)
	if !ok {
		t.Fatal("no hero")
	}
	g.toasts.queue = nil
	g.handleEvents([]sim.Event{{Kind: sim.EventShatter, Source: r.human + 100, Other: r.human + 101, Pos: h.Pos, Weapon: sim.WeaponStar, Level: 3, OtherWeapon: sim.WeaponBubble, OtherLevel: 1}})
	if len(g.toasts.queue) != 0 {
		t.Fatal("a shatter between two other students showed a hint")
	}
	g.fx.particles = nil
	g.handleEvents([]sim.Event{{Kind: sim.EventShatter, Source: r.human + 100, Other: r.human, Pos: h.Pos, Weapon: sim.WeaponStar, Level: 3, OtherWeapon: sim.WeaponBubble, OtherLevel: 1}})
	shards := 0
	for _, p := range g.fx.particles {
		if p.kind == particleShard {
			shards++
			if p.color != weaponColors[sim.WeaponBubble] {
				t.Fatalf("a splinter in %v, want the broken bubble's colour", p.color)
			}
		}
	}
	if shards == 0 {
		t.Fatal("no splinters")
	}
	if showing(g) != hintShatter {
		t.Fatalf("hint %d shows, want the shatter's", showing(g))
	}
}
