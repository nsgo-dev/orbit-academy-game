package view

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"math"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/gameloop"
	"github.com/nsgo-dev/nsgo-game/pkg/gameui"
	"github.com/nsgo-dev/nsgo-game/pkg/input"
	"github.com/nsgo-dev/nsgo-game/pkg/l10n"
	"github.com/nsgo-dev/nsgo-game/pkg/project"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/orbit-academy-game/bot"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// The actions and axes game.yaml binds; touchX and touchY are the floating joystick's, which touchFile binds.
const (
	actionLeft    = "left"
	actionRight   = "right"
	actionUp      = "up"
	actionDown    = "down"
	actionConfirm = "confirm"
	actionBack    = "back"
	actionPause   = "pause"
	// actionSlotPrev and actionSlotNext are the controller's shoulder buttons, which step the weapon tooltip through the slots.
	actionSlotPrev = "slotPrev"
	actionSlotNext = "slotNext"
	axisMoveX      = "moveX"
	axisMoveY      = "moveY"
	axisTouchX     = "touchX"
	axisTouchY     = "touchY"
)

// touchFile is the on-screen joystick: it floats to where the left thumb lands in the left part of the screen.
const touchFile = "ui/controls.touch.yaml"

const (
	// stepRate is the game loop's fixed rate, which is the simulation's.
	stepRate = 60
	// deathPause is how long the world plays on after the hero falls before the result shows, in steps.
	deathPause = 100
	// victoryPause is how long the world plays on after the final boss falls before the result shows, in steps: as long as the victory banner shows.
	victoryPause = bannerTime * stepRate
	// mouseDeadZone is how far from the hero, in view points, the cursor must be for a held button to walk.
	mouseDeadZone = 14
	// mouseFullSpeed is how far past the dead zone the cursor must be for full speed.
	mouseFullSpeed = 70
	// tapSlop is how far, in view points, a finger on the joystick may move and still tap; tapTime is how long it may stay down.
	tapSlop = 12
	tapTime = 300 * time.Millisecond
	// tapArrive is how near, in view points, a tapped walk comes to its point before it stops; it walks at full speed until then.
	tapArrive = 6
	// tooltipTime is how long a weapon's stats show after its key or a shoulder button is pressed, in seconds.
	tooltipTime = 2.5
	// tapTooltipTime is how long a weapon's stats show after its slot is tapped, in seconds.
	tapTooltipTime = 2
	// bannerTime is how long a banner shows, in seconds.
	bannerTime = 3
)

// screenID is which screen shows.
type screenID uint8

const (
	screenTitle screenID = iota
	screenPlay
	screenResult
)

// run is one play from start to the hero's fall or the final boss's.
type run struct {
	world  *sim.World
	view   sim.View
	human  sim.PlayerID
	pool   *bot.Pool
	inputs []sim.PlayerInput
	// overTicks counts the steps since the hero fell, 0 while they stand.
	overTicks int
	// wonTicks counts the steps since the final boss fell, 0 before; wonAt is the world tick it fell on, which ends the run's time.
	wonTicks int
	wonAt    int64
	firstRun bool
	result   score
	newBest  bool
	// firstClear is whether the run cleared its chapter for the first time, which the result shows as the next chapter unlocked or, for the last, the academy saved.
	firstClear bool
	// starlight is the starlight the run earned and banked, 0 when the profile could not be saved.
	starlight int
	// hero is the hero as the run ended, for the result's killer, rank and build.
	hero sim.PlayerState
	// before is the best run before this one was recorded, when there was one (hadBest), for how far the run beat it.
	before  score
	hadBest bool
	// resultSteps counts the steps since the result showed, for its stages, its count-up and a new record's stinger.
	resultSteps int
	// score is the score as far as it has counted up, and tiles what the card's stat tiles show (resultTiles), as the card draws them.
	score string
	tiles [len(resultTiles)]tileText
	// ticked is the score the count-up last ticked at, at step tickedAt; placedAt is the step the boards placed the run at, 0 before.
	ticked, tickedAt, placedAt int
	// seed is the world's seed, which the run's submission carries.
	seed uint64
}

// gameOptions start the game in a known state, as the tests need.
type gameOptions struct {
	// seed makes the first run's world; later runs follow from it.
	seed uint64
	// project is the parsed game.yaml: the window title, the input map and the sound buses.
	project *project.File
	// files hold the project's ui/ screens, strings and touch layout, the atlases' JSON and the ground textures, at their paths from the project root.
	files fs.FS
	// serverURL is the online leaderboard's server; empty plays without one, as most tests do.
	serverURL string
}

// orbitGame is the whole game: its art, screens and controls, the current run and what the view draws over it.
type orbitGame struct {
	cx      *core.Scope
	project *project.File
	data    *sim.Data
	art     *art
	load    titleLoad
	ui      *screens
	store   *profileStore
	prof    profile
	online  *onlineView

	actions *input.Actions
	touch   *input.TouchControls
	haptics *input.Haptics
	sounds  *sounds
	loop    *gameloop.Loop

	// desktop is whether the game runs in a desktop window, which caps and throttles its drawing (followLifecycle).
	desktop      bool
	screen       screenID
	paused       bool
	settingsOpen bool
	// languageOpen is whether the language menu shows over the settings.
	languageOpen bool
	// chapterOpen is whether the chapter menu shows over the title; pick is the chapter it has chosen, whose best runs the title shows, and loadout what the next run, and Retry, plays.
	chapterOpen bool
	pick        int
	loadout     loadout
	// chapterHint is whether the chapter menu shows the hint about a chapter just opened (hintChapterUnlocked), from the time it first does until it closes.
	chapterHint bool
	// confirmOpen is whether the pause menu asks whether to give the run up, or the loadout menu whether to unlock character unlockAsk ("" for the run's question).
	confirmOpen bool
	unlockAsk   string
	// shopOpen is whether the shop shows over the title, and shopStatus why its last purchase failed, "" when it did not.
	shopOpen   bool
	shopStatus string
	// offerOpen is whether the offer screen showed at the last look (followOffer), offerAt when it opened on the view's clock, and offerChoice the card taken, which the next step carries to the world, 0 for none.
	offerOpen   bool
	offerAt     time.Duration
	offerChoice int
	// offerShown is how long the offer on show has shown with the run not paused, which its countdown runs on (countOffer), and offerUntimed whether it waits without one (untimedOffers).
	offerShown   time.Duration
	offerUntimed bool
	// autoOffers takes the first card of every offer at once instead of showing the offer screen. The game never sets it; the tests that play long stretches do, so a chest on the way does not stop them.
	autoOffers bool
	musicOn    bool

	seed  uint64
	runs  uint64
	run   *run
	cam   camera
	looks *looks
	fx    fxState

	// clock is the view's own time, which moves with the loop's steps, paused or not; menus animate on it.
	clock time.Duration
	// playClock moves only while a run plays, hit-stops included, and stands still while it is paused, so what is timed in play (banners, glows, tooltips, bobbing pickups) waits for the player.
	playClock time.Duration
	alpha     float64
	// cardDim is how far from opaque the result card is drawn while it fades in, which its parts multiply into their own fades.
	cardDim float32
	// hitStop holds the world still for this many steps after a heavy hit or a clash.
	hitStop int
	// lastFreeze is when the last hit-stop began, on the play clock, so a crowd of hits does not hold the world still for long.
	lastFreeze float64
	// lastKillShake is when a kill last shook the screen, on the play clock.
	lastKillShake float64
	shake         float64
	shakeX        float64
	shakeY        float64
	// hurt is the red edge flash after the hero takes a hit, from 1 down to 0.
	hurt float64
	// banner is a line shown across the top for a moment, such as the boss arriving.
	banner      string
	bannerUntil float64
	// victoryUntil is when the victory banner, shown as the final boss falls, ends on the play clock.
	victoryUntil float64
	// areaBanner names the area and danger tier the hero just walked into, for a moment.
	areaBanner      string
	areaBannerUntil float64
	// heroTier is the danger tier the hero stood in at the last step, so crossing into another shows the area banner.
	heroTier int
	// hpChip is the hero's health the HUD bar's pale chip shows, draining after a hit down to the health left.
	hpChip float64
	// toasts are the one-time hints of this run, the one showing first.
	toasts toasts
	// guide is what the guidance labels show; objectiveGlow is when the objective line's gold glow after a completed objective ends, on the play clock; arrowSaid is the objective arrow's last screen reader text and arrowDist its last distance label.
	guide         guideShown
	objectiveGlow float64
	arrowSaid     arrowSaid

	size  core.Size
	class gameui.DeviceClass

	mouse struct {
		pos     core.Point
		inside  bool
		walking bool
	}
	// tap is the hero's walk to a world point a finger tapped or holds.
	tap           tapWalk
	boardExpanded bool
	// sliding is the menu whose slider a finger or the mouse is dragging, nil when none is.
	sliding      *gameui.BuiltScreen
	tooltipSlot  int
	tooltipUntil float64
	slotPulse    [sim.MaxWeapons]float64
	// dash is the hero's dash as the view follows it: a press waiting for it, its dial's flash and the afterimages of dashing students.
	dash dashState

	drawables   []drawable
	bars        []hpBar
	leaderboard []sim.PlayerState

	// tallHUD is whether the HUD is fitted to a phone held upright (fitHUD), and dashLift how far the touch file lifts the dash's button from the bottom, in its reference points (fitDash).
	tallHUD  bool
	dashLift float64
	// mapExpanded is whether the phone's map button has opened the radar; blips are the radar's marks this frame, and mapSaid its last screen reader summary.
	mapExpanded bool
	blips       []mapBlip
	marks       []sim.LandmarkState
	mapSaid     mapSaid

	frame *core.Signal[uint64]
}

// Root is the game's root NSGo component: a full-screen Canvas driven by a fixed-step gameloop.Loop, drawing the world, the HUD and the menus. proj is the parsed game.yaml; files hold the data the view reads as it starts, at their paths from the project root: ui/*.screen.yaml, ui/strings.*.yaml, ui/controls.touch.yaml, the JSON of the atlases under resources/sprites/chars and resources/sprites/monsters, and resources/ground/*.jpg. serverURL is the online leaderboard's server (cmd/orbit-server), empty for none.
func Root(cx *core.Scope, proj *project.File, files fs.FS, serverURL string) core.Node {
	return root(cx, gameOptions{seed: uint64(time.Now().UnixNano()), project: proj, files: files, serverURL: serverURL}, nil)
}

// root builds the game under cx and hands it to ready, when not nil, as the tests take it.
func root(cx *core.Scope, opts gameOptions, ready func(*orbitGame)) core.Node {
	desktop.SetTitle(cx, opts.project.Title())
	// The world is wider than tall on every device: a phone turns sideways.
	cx.RequestOrientation(core.OrientationLandscape)
	g, err := newOrbitGame(cx, opts)
	if err != nil {
		return core.Text{
			Content: fmt.Sprintf("The game failed to load: %v", err),
			Style:   core.Style{Color: core.RGB(0xf87171), FontSize: 14, Padding: core.All(16)},
		}
	}
	attachMCP(cx, g)
	// Back (Escape on a keyboard, Android's back button and gesture, the browser's back) pauses a run and leaves the menus; on the title it is the platform's, which closes the app. Escape is not bound to the pause action as well, or one press would pause and go back at once.
	cx.OnBackPressWith(g.systemBack, core.BackOptions{Takes: g.takesBack})
	if ready != nil {
		ready(g)
	}
	return g.view()
}

// newOrbitGame loads the art, data, screens and controls and starts the loop on the title screen.
func newOrbitGame(cx *core.Scope, opts gameOptions) (*orbitGame, error) {
	data := sim.DefaultData()
	a, err := loadArt(opts.files, data)
	if err != nil {
		return nil, err
	}
	g := &orbitGame{
		cx:      cx,
		project: opts.project,
		data:    data,
		art:     a,
		store:   newProfileStore(cx.Storage(), data),
		actions: input.NewActions(),
		seed:    opts.seed,
		looks:   newLooks(),
		frame:   core.NewSignal(cx, uint64(0)),
	}
	var loadErr error
	g.prof, loadErr = g.store.load()
	if loadErr != nil {
		log.Printf("orbitacademy: %v", loadErr)
	}
	g.size = cx.Env().Window()
	g.class = classify(cx.Env().Pointer(), g.size)
	g.ui, err = buildScreens(opts.files, g.class, g.locale(), g.clicks())
	if err != nil {
		return nil, err
	}
	g.cam.Height = heightFor(g.class)
	g.setupOffer()
	g.setupResult()
	g.pickResult(g.size, cx.Env().SafeArea())
	g.pickOffer(g.size, cx.Env().SafeArea())
	g.pickMenus(g.size, cx.Env().SafeArea())
	g.online = newOnlineView(cx, opts.serverURL, opts.project.AppVersion)
	g.styleOnline()
	g.syncOnlineText()

	opts.project.BindInput(g.actions)
	touchYAML, err := fs.ReadFile(opts.files, touchFile)
	if err != nil {
		return nil, err
	}
	layout, err := input.ParseTouchLayout(touchYAML)
	if err != nil {
		return nil, err
	}
	g.touch, err = input.NewTouchControls(cx, layout)
	if err != nil {
		return nil, err
	}
	for _, c := range layout.Controls {
		if c.ID == dashControl {
			g.dashLift = c.Offset.Y
		}
	}
	g.touch.BindActions(g.actions)
	g.nameTouchControls()
	g.fitHUD(g.size, cx.Env().SafeArea(), cx.Env().MenuButton())
	g.actions.WatchKeys(cx)
	g.actions.WatchGamepads(cx)
	g.actions.WatchLifecycle(cx)

	g.haptics = input.NewHaptics(cx)
	g.sounds = newSounds(cx, opts.project)
	g.actions.Mixer = g.sounds.mixer
	// The settings' two layouts each have their sliders, which set the same volumes.
	for _, sl := range [...]*gameui.Slider{g.ui.music, g.ui.tallMusic} {
		sl.OnChange = func(v float32) { g.setVolume(&g.prof.Music, v) }
	}
	for _, sl := range [...]*gameui.Slider{g.ui.sound, g.ui.tallSound} {
		sl.OnChange = func(v float32) { g.setVolume(&g.prof.Sound, v) }
	}
	g.applySettings()
	if ch, ok := data.ChapterIndex(g.prof.Chapter); ok && g.prof.unlocked(data, ch) {
		g.pick = ch
	}
	g.loadout = loadout{Chapter: g.pick}
	g.setupChapters()
	g.setupShop()
	g.showTitle()
	g.loadTitle()
	// The game follows the system's or the browser's language as it changes, until the player chooses one.
	cx.Effect(func() {
		_ = cx.Env().Locale()
		cx.Untrack(g.applyLocale)
	})
	g.startOnline()

	g.loop = &gameloop.Loop{
		Rate:      stepRate,
		Immersive: true,
		Update:    g.update,
		Draw: func(alpha float64) {
			g.alpha = alpha
			g.frame.Update(func(n uint64) uint64 { return n + 1 })
		},
	}
	g.desktop = desktop.IsAvailable(cx)
	if g.desktop {
		g.loop.DrawRate = desktopDrawRate
	}
	cx.Effect(func() {
		lc := cx.Env().Lifecycle()
		cx.Untrack(func() { g.followLifecycle(lc) })
	})
	g.loop.Run(cx)
	return g, nil
}

// Draw rates on desktops, in frames a second. The world steps 60 times a second, so drawing a full Retina window faster than that on a 120 Hz display only redraws the same step interpolated, at twice the GPU work; a window the player is not using draws a few frames a second, enough to show the pause menu, and none once it is hidden, minimized or covered, where the loop stops.
const (
	desktopDrawRate  = stepRate
	inactiveDrawRate = 4
)

// followLifecycle pauses a run and slows the drawing as the app stops being used: a run pauses as the app goes to the background, so the player comes back to the pause menu rather than into a swarm, and on a desktop also as its window loses the focus, where the drawing drops to inactiveDrawRate until the window has the focus again.
func (g *orbitGame) followLifecycle(lc core.Lifecycle) {
	away := lc == core.LifecycleBackground || g.desktop && lc != core.LifecycleActive
	if away {
		g.setPaused(true)
	}
	if !g.desktop {
		return
	}
	if away {
		g.loop.DrawRate = inactiveDrawRate
	} else {
		g.loop.DrawRate = desktopDrawRate
	}
}

// classify returns the HUD layout for a pointer and a view size: phones and tablets by their short side, desktops by their shape, a window narrower than 4:3 taking the tablet layout and one of 21:9 or wider the ultrawide one.
func classify(pointer core.Pointer, size core.Size) gameui.DeviceClass {
	w, h := float64(size.Width), float64(size.Height)
	if pointer == core.PointerCoarse {
		if min(w, h) < 600 {
			return gameui.DevicePhone
		}
		return gameui.DeviceTablet
	}
	switch {
	case h > 0 && w/h < 4.0/3.0:
		return gameui.DeviceTablet
	case h > 0 && w/h >= 2.3:
		return gameui.DeviceUltrawide
	}
	return gameui.DeviceDesktop
}

// clicks are the actions of the screens' buttons, by node ID.
func (g *orbitGame) clicks() map[string]func() {
	pause := func() { g.setPaused(true) }
	clicks := map[string]func(){
		"start":            g.startFromTitle,
		"title_board":      g.openBoard,
		"chapter_1":        func() { g.chooseChapter(0) },
		"chapter_2":        func() { g.chooseChapter(1) },
		"chapter_3":        func() { g.chooseChapter(2) },
		"chapter_go":       g.goChapter,
		"chapter_back":     g.closeChapters,
		"title_settings":   g.openSettings,
		"name":             func() { g.openPrompt(g.online.name != "") },
		"name_ok":          g.submitName,
		"name_skip":        g.closePrompt,
		"board_weekly":     func() { g.selectTab(0) },
		"board_alltime":    func() { g.selectTab(1) },
		"board_join":       func() { g.openPrompt(false) },
		"board_retry":      func() { g.loadBoard(g.online.board.tab) },
		"board_back":       g.closeBoard,
		"pause_phone":      pause,
		"pause_tablet":     pause,
		"pause_desktop":    pause,
		"settings_desktop": func() { g.setPaused(true); g.openSettings() },
		"resume":           func() { g.setPaused(false) },
		"pause_settings":   g.openSettings,
		"quit":             g.askQuit,
		"confirm_cancel":   g.closeConfirm,
		"confirm_quit":     g.confirmYes,
		"haptics":          g.toggleHaptics,
		"motion":           g.toggleMotion,
		"settings_back":    g.closeSettings,
		"language":         g.openLanguages,
		"language_back":    g.closeLanguages,
		languageSystem:     func() { g.chooseLanguage("") },
		"retry":            g.retry,
		"home":             g.showTitle,
		"result_github":    g.openRepo,
		"offer_phone_1":    func() { g.chooseOffer(1) },
		"offer_phone_2":    func() { g.chooseOffer(2) },
		"offer_phone_3":    func() { g.chooseOffer(3) },
		"offer_tablet_1":   func() { g.chooseOffer(1) },
		"offer_tablet_2":   func() { g.chooseOffer(2) },
		"offer_tablet_3":   func() { g.chooseOffer(3) },
		"offer_desktop_1":  func() { g.chooseOffer(1) },
		"offer_desktop_2":  func() { g.chooseOffer(2) },
		"offer_desktop_3":  func() { g.chooseOffer(3) },
	}
	for _, l := range languages {
		clicks[languageButton(l.tag)] = func() { g.chooseLanguage(l.tag) }
	}
	g.shopClicks(clicks)
	g.loadoutClicks(clicks)
	return clicks
}

// viewSize is the size of the game view as last laid out, or the window's before the first layout.
func (g *orbitGame) viewSize() core.Size {
	if g.size.Width > 0 && g.size.Height > 0 {
		return g.size
	}
	return g.cx.Env().Window()
}

// setSize follows the game view's size and the device class it gives.
func (g *orbitGame) setSize(size core.Size) {
	if size.Width <= 0 || size.Height <= 0 {
		return
	}
	g.size = size
	class := classify(g.cx.Env().Pointer(), size)
	if class != g.class {
		g.class = class
		g.ui.setClass(class)
		g.cam.Height = heightFor(class)
		// The new class shows its own copies of the HUD's labels, which have to be filled in now: they otherwise wait for the next world step, which never comes while the run is paused.
		g.syncHUD()
	}
	g.pickResult(size, g.cx.Env().SafeArea())
	g.pickOffer(size, g.cx.Env().SafeArea())
	g.pickMenus(size, g.cx.Env().SafeArea())
	g.fitHUD(size, g.cx.Env().SafeArea(), g.cx.Env().MenuButton())
}

// reduceMotion reports whether hit-stop, screen shake and camera look-ahead are off: the player's choice, or the system's until they make one.
func (g *orbitGame) reduceMotion() bool {
	if g.prof.ReduceMotion != nil {
		return *g.prof.ReduceMotion
	}
	return g.cx.Env().ReduceMotion()
}

// touchDevice reports whether the game runs on a touch screen, where haptics apply.
func (g *orbitGame) touchDevice() bool { return g.cx.Env().Pointer() == core.PointerCoarse }

// applySettings makes the sound and haptics follow the profile, and both layouts of the settings menu show them.
func (g *orbitGame) applySettings() {
	g.sounds.setVolumes(g.prof.Music, g.prof.Sound)
	g.haptics.SetEnabled(!g.prof.HapticsOff && g.touchDevice())
	state := func(on bool) l10n.Arg {
		if on {
			return l10n.Param("state", g.ui.t("settings.on"))
		}
		return l10n.Param("state", g.ui.t("settings.off"))
	}
	g.ui.music.Value, g.ui.sound.Value = float32(g.prof.Music), float32(g.prof.Sound)
	g.ui.tallMusic.Value, g.ui.tallSound.Value = g.ui.music.Value, g.ui.sound.Value
	for _, s := range g.ui.layouts("settings") {
		// Haptics follow the pointer, not the layout: a desktop window narrow enough for the tablet layout still has no touch screen to buzz.
		hap := button(s, "haptics")
		hap.Text = g.ui.t("settings.haptics", state(!g.prof.HapticsOff))
		hap.Hidden = !g.touchDevice()
		button(s, "motion").Text = g.ui.t("settings.motion", state(g.reduceMotion()))
	}
}

// saveProfile saves the profile and reports whether it was written. A failed write is logged; a read-only session (see profileStore.load) writes nothing and was logged as it loaded.
func (g *orbitGame) saveProfile() bool {
	err := g.store.save(g.prof)
	if err != nil && !errors.Is(err, errProfileReadOnly) {
		log.Printf("orbitacademy: saving the profile: %v", err)
	}
	return err == nil
}

// setVolume sets one of the profile's volumes from its slider, in percent, saves the profile and plays the volumes at once.
func (g *orbitGame) setVolume(vol *int, v float32) {
	p := int(math.Round(float64(v)))
	if p == *vol {
		return
	}
	*vol = p
	g.saveProfile()
	g.applySettings()
}

func (g *orbitGame) toggleHaptics() {
	g.prof.HapticsOff = !g.prof.HapticsOff
	g.saveProfile()
	g.applySettings()
	g.haptics.Selection()
}

func (g *orbitGame) toggleMotion() {
	on := !g.reduceMotion()
	g.prof.ReduceMotion = &on
	g.saveProfile()
	g.applySettings()
}

// openSettings shows the settings over the title or the pause menu, and closeSettings goes back.
func (g *orbitGame) openSettings() {
	g.applySettings()
	g.settingsOpen = true
	g.ui.settings.Root.ClearFocus()
	g.clearInput()
}

func (g *orbitGame) closeSettings() {
	g.settingsOpen = false
	g.languageOpen = false
	g.clearInput()
}

// clearInput lets go of every held key, button and pointer, so nothing held on one screen acts on the next.
func (g *orbitGame) clearInput() {
	g.actions.Reset()
	g.touch.Reset()
	g.mouse.walking = false
	g.tap = tapWalk{}
	g.sliding = nil
	g.dash.buffer = 0
}

// showTitle shows the title screen with the best run.
func (g *orbitGame) showTitle() {
	g.screen = screenTitle
	g.paused = false
	g.settingsOpen, g.languageOpen = false, false
	g.online.board.open = false
	g.chapterOpen = false
	g.confirmOpen, g.unlockAsk = false, ""
	g.shopOpen, g.shopStatus = false, ""
	g.offerOpen, g.offerChoice = false, 0
	g.run = nil
	g.fx.clear()
	g.hitStop, g.shake, g.hurt = 0, 0, 0
	g.sounds.pause(false)
	g.haptics.SetPaused(false)
	g.fillBest()
	g.fillShop()
	g.ui.title.Root.ClearFocus()
	g.clearInput()
	g.startMusic()
}

// fillBest shows the saved best runs of the chosen chapter on the title: the best with its score and time, and the others' scores.
func (g *orbitGame) fillBest() {
	mine := g.prof.bestOf(g.data.ChapterIDs[g.pick])
	best := g.ui.t("title.none")
	if len(mine) > 0 {
		b := mine[0]
		key := "title.best"
		if b.Cleared {
			key = "title.bestCleared"
		}
		best = g.ui.t(key, l10n.Param("score", g.ui.num(b.Points)), l10n.Param("time", formatClock(float64(b.Ticks)/stepRate)))
	}
	label(g.ui.title, "best").Text = best
	// The other saved runs, best first, as their scores.
	more := label(g.ui.title, "best_more")
	more.Hidden = len(mine) < 2
	if !more.Hidden {
		scores := make([]string, 0, len(mine)-1)
		for _, b := range mine[1:] {
			scores = append(scores, g.ui.num(b.Points))
		}
		more.Text = g.ui.t("title.more", l10n.Param("scores", strings.Join(scores, " · ")))
	}
}

func (g *orbitGame) startMusic() {
	if !g.musicOn {
		g.sounds.startMusic()
		g.musicOn = true
	}
}

func (g *orbitGame) stopMusic() {
	if g.musicOn {
		g.sounds.stopMusic()
		g.musicOn = false
	}
}

// startRun starts a new run of the loadout's chapter.
func (g *orbitGame) startRun() {
	l := g.prof.loadout(g.data)
	g.art.bakePortrait(g.cx, l.Hero)
	g.beginRun(g.data.LoadoutSpec(g.ui.t("you"), l), true)
}

// retry starts the run again from the result, with the same loadout.
func (g *orbitGame) retry() { g.startRun() }

// beginRun starts a run of the loadout's chapter whose hero is spec, with the other students the world keeps around them when autoBots is set. The asset sets of the other chapters are let go.
func (g *orbitGame) beginRun(spec sim.PlayerSpec, autoBots bool) {
	seed := g.seed + g.runs*0x9e3779b97f4a7c15
	g.runs++
	w := sim.MustNew(sim.Config{Seed: seed, Data: g.data, AutoBots: autoBots, Chapter: g.loadout.Chapter})
	g.releaseOtherChapters(g.loadout.Chapter)
	human := w.AddPlayer(spec)
	g.run = &run{world: w, view: w.View(), human: human, pool: bot.NewPool(), firstRun: g.prof.Runs == 0, seed: seed}
	g.prof.Runs++
	g.saveProfile()
	g.looks = newLooks()
	g.fx.clear()
	g.hitStop, g.shake, g.hurt, g.banner, g.areaBanner, g.victoryUntil = 0, 0, 0, "", "", 0
	g.toasts = toasts{}
	g.guide, g.objectiveGlow, g.arrowSaid = guideShown{}, 0, arrowSaid{}
	g.slotPulse = [sim.MaxWeapons]float64{}
	g.dash = dashState{images: g.dash.images[:0]}
	g.tooltipUntil = 0
	g.boardExpanded = false
	g.mapExpanded = false
	h, _ := g.run.view.Player(human)
	g.heroTier, g.hpChip = h.Tier, h.HP
	g.cam.Height = heightFor(g.class)
	g.cam.snap(h.Pos)
	g.screen = screenPlay
	g.load.waitWorld = false
	g.chapterOpen = false
	g.paused = false
	g.settingsOpen, g.languageOpen = false, false
	g.confirmOpen = false
	g.offerOpen, g.offerChoice = false, 0
	g.sounds.pause(false)
	g.haptics.SetPaused(false)
	g.clearInput()
	g.touch.Wake()
	g.startMusic()
	g.syncHUD()
}

// setPaused pauses or resumes a run. The world stops: its fixed step does not advance while paused.
func (g *orbitGame) setPaused(paused bool) {
	if g.screen != screenPlay || g.paused == paused {
		return
	}
	g.paused = paused
	if !paused {
		g.settingsOpen, g.languageOpen = false, false
		g.confirmOpen = false
		g.touch.Wake()
	}
	g.ui.pause.Root.ClearFocus()
	g.sounds.pause(paused)
	g.haptics.SetPaused(paused)
	g.clearInput()
}

// askQuit asks, over the pause menu, whether to give the run up.
func (g *orbitGame) askQuit() {
	if g.screen != screenPlay || !g.paused {
		return
	}
	// A run whose hero has already fallen, or that is already won, is over, not given up: it goes to its result, recorded.
	if g.run.world.Over() || g.run.world.Won() {
		g.finishRun()
		return
	}
	// The focus moves to the dialog's safe answer when the player was steering the pause menu with keys or a controller, so their next confirm does not give the run up.
	steering := g.ui.pause.Navigator.Focused() != nil
	g.unlockAsk = ""
	label(g.ui.confirm, "confirm_title").Text = g.ui.t("confirm.title")
	label(g.ui.confirm, "confirm_body").Text = g.ui.t("confirm.body")
	label(g.ui.confirm, "confirm_note").Hidden = true
	button(g.ui.confirm, "confirm_cancel").Text = g.ui.t("confirm.cancel")
	// The unlock question (askUnlock) repaints the yes button; giving up is red, as the screen file has it.
	yes := button(g.ui.confirm, "confirm_quit")
	yes.Text, yes.Disabled = g.ui.t("confirm.quit"), false
	yes.Background, yes.TextColor = core.RGB(0x7a2340), colorWhite
	g.confirmOpen = true
	g.ui.confirm.Root.ClearFocus()
	if steering {
		g.ui.confirm.Navigator.SetFocus(button(g.ui.confirm, "confirm_cancel"))
	}
	g.clearInput()
}

// closeConfirm goes back from the dialog's question: from giving the run up to the pause menu, from unlocking a character to the loadout menu.
func (g *orbitGame) closeConfirm() {
	g.confirmOpen = false
	if g.unlockAsk != "" {
		g.unlockAsk = ""
		g.ui.chapters.Root.ClearFocus()
	} else {
		g.ui.pause.Root.ClearFocus()
	}
	g.clearInput()
}

// confirmYes answers the dialog's question yes: gives the run up, or unlocks the character asked about.
func (g *orbitGame) confirmYes() {
	if g.unlockAsk != "" {
		g.unlockHero()
		return
	}
	g.abandonRun()
}

// abandonRun gives the run up and goes to the title. A run given up is not a result: it is not recorded among the best runs.
func (g *orbitGame) abandonRun() {
	if g.screen != screenPlay {
		return
	}
	g.showTitle()
}

// systemBack takes the platform's back (Android's back button and gesture, the browser's back) as the menus' back: in play it pauses, on a menu it goes back the way the menu came, and on the title it leaves back to the platform, so the app closes as Android apps do.
func (g *orbitGame) systemBack() bool {
	if !g.takesBack() {
		return false
	}
	if m := g.activeMenu(); m != nil {
		g.back(m)
	} else {
		g.setPaused(true)
	}
	return true
}

// takesBack reports whether back stays in the game: everywhere but on the title itself.
func (g *orbitGame) takesBack() bool {
	return g.screen != screenTitle || g.chapterOpen || g.shopOpen || g.settingsOpen || g.languageOpen || g.online.prompt.open || g.online.board.open
}

// activeMenu returns the menu that takes input now, or nil during play.
func (g *orbitGame) activeMenu() *gameui.BuiltScreen {
	switch {
	case g.online.prompt.open:
		return g.ui.name
	case g.online.board.open:
		return g.ui.board
	case g.languageOpen:
		return g.ui.language
	case g.settingsOpen:
		return g.ui.settings
	case g.confirmOpen && (g.screen == screenPlay || g.chapterOpen):
		return g.ui.confirm
	case g.chapterOpen && g.screen == screenTitle:
		return g.ui.chapters
	case g.shopOpen && g.screen == screenTitle:
		return g.ui.shop
	case g.screen == screenTitle:
		return g.ui.title
	case g.screen == screenResult:
		return g.ui.result
	case g.paused:
		return g.ui.pause
	case g.offerShowing():
		return g.ui.offer
	}
	return nil
}

// update is one fixed step: read the input, move the menus or the run on, and age the effects.
func (g *orbitGame) update(dt time.Duration) {
	g.actions.Step()
	g.touch.Update(dt)
	g.clock += dt
	g.sounds.advance(dt)
	g.followOffer()
	// While the name field has the keyboard, the keys type the name rather than steer the prompt: Return submits it through the field.
	if m := g.activeMenu(); m != nil && !(m == g.ui.name && g.online.prompt.focused) {
		g.navigate(m)
	}
	switch g.screen {
	case screenPlay:
		if g.actions.JustPressed(actionPause) {
			switch {
			case g.languageOpen:
				g.closeLanguages()
			case g.settingsOpen:
				g.closeSettings()
			case g.confirmOpen:
				g.closeConfirm()
			default:
				g.setPaused(!g.paused)
			}
		}
		// While an offer shows, the number keys take its cards and the run stands still.
		offer := g.offerShowing()
		for i := range sim.MaxWeapons {
			if !g.actions.JustPressed(slotActions[i]) {
				continue
			}
			if offer {
				g.chooseOffer(i + 1)
			} else {
				g.showTooltip(i, tooltipTime)
			}
		}
		if offer {
			g.countOffer(dt)
			break
		}
		if g.actions.JustPressed(actionSlotNext) {
			g.cycleTooltip(1)
		}
		if g.actions.JustPressed(actionSlotPrev) {
			g.cycleTooltip(-1)
		}
		if g.actions.JustPressed(actionDash) {
			g.queueDash()
		}
		if !g.paused && g.screen == screenPlay {
			g.stepPlay(dt)
		}
	case screenTitle:
		if g.actions.JustPressed(actionPause) {
			switch {
			case g.languageOpen:
				g.closeLanguages()
			case g.settingsOpen:
				g.closeSettings()
			case g.online.board.open || g.online.prompt.open:
			case g.confirmOpen:
				g.closeConfirm()
			case g.chapterOpen:
				g.closeChapters()
			case g.shopOpen:
				g.closeShop()
			}
		}
		g.startWaited()
	case screenResult:
		g.fx.update(dt.Seconds())
		g.stepResult()
	}
}

// navigate moves a menu's focus with the direction actions, presses the focused button on confirm (or the menu's main button when none has the focus), and goes back on back.
func (g *orbitGame) navigate(m *gameui.BuiltScreen) {
	a := g.actions
	nav := m.Navigator
	for _, step := range [...]struct {
		action string
		nav    gameui.NavAction
	}{{actionUp, gameui.NavUp}, {actionDown, gameui.NavDown}, {actionLeft, gameui.NavLeft}, {actionRight, gameui.NavRight}} {
		if a.JustPressed(step.action) {
			nav.HandleAction(step.nav)
		}
	}
	if a.JustPressed(actionConfirm) {
		if nav.Focused() != nil {
			nav.HandleAction(gameui.NavConfirm)
		} else {
			g.primary(m)
		}
		return
	}
	if a.JustPressed(actionBack) {
		g.back(m)
	}
}

// primary presses a menu's main button.
func (g *orbitGame) primary(m *gameui.BuiltScreen) {
	switch m {
	case g.ui.title:
		g.startFromTitle()
	case g.ui.chapters:
		g.goChapter()
	case g.ui.shop:
		g.closeShop()
	case g.ui.result:
		g.retry()
	case g.ui.pause:
		g.setPaused(false)
	case g.ui.settings:
		g.closeSettings()
	case g.ui.language:
		g.closeLanguages()
	case g.ui.confirm:
		g.closeConfirm()
	case g.ui.name:
		g.submitName()
	case g.ui.board:
		g.closeBoard()
	case g.ui.offer:
		// Confirm with no card in focus focuses the first, so a press meant for the run takes nothing unseen.
		g.ui.offer.Navigator.SetFocus(button(g.ui.offer, g.offerCardID(0)))
	}
}

// back leaves a menu the way it came.
func (g *orbitGame) back(m *gameui.BuiltScreen) {
	switch m {
	case g.ui.name:
		g.closePrompt()
	case g.ui.board:
		g.closeBoard()
	case g.ui.chapters:
		g.closeChapters()
	case g.ui.shop:
		g.closeShop()
	case g.ui.settings:
		g.closeSettings()
	case g.ui.language:
		g.closeLanguages()
	case g.ui.pause:
		g.setPaused(false)
	case g.ui.confirm:
		g.closeConfirm()
	case g.ui.result:
		g.showTitle()
	case g.ui.offer:
		// An offer cannot be put off, but the run can be paused over it.
		g.setPaused(true)
	}
}

// showTooltip shows the stats of the weapon in slot for secs seconds.
func (g *orbitGame) showTooltip(slot int, secs float64) {
	g.tooltipSlot, g.tooltipUntil = slot, g.playClock.Seconds()+secs
}

// cycleTooltip shows the stats of the next (step 1) or previous (step -1) owned weapon, starting from the one on show, or the first when none is.
func (g *orbitGame) cycleTooltip(step int) {
	h, ok := g.run.view.Player(g.run.human)
	if !ok || h.NumWeapons == 0 {
		return
	}
	slot := 0
	if g.playClock.Seconds() < g.tooltipUntil && g.tooltipSlot < h.NumWeapons {
		slot = (g.tooltipSlot + step + h.NumWeapons) % h.NumWeapons
	}
	g.showTooltip(slot, tooltipTime)
}

// tapWalk is a finger's walk to a world point. A finger the joystick floated to is pending until it lifts as a tap or drags; a finger outside the joystick's reach is held, and the point follows it while it stays down.
type tapWalk struct {
	finger        int
	down          core.Point
	downAt        time.Duration
	pending, held bool
	walking       bool
	to            sim.Vec
}

// humanInput reads the hero's move for this step from the keys, the left stick, the touch joystick, a held mouse button and a tapped point, and the dash from a press waiting for it.
func (g *orbitGame) humanInput(h sim.PlayerState) sim.Input {
	a := g.actions
	x := a.Axis(axisMoveX) + a.Axis(axisTouchX)
	// The touch stick reads up as positive, the world's y grows downward.
	y := a.Axis(axisMoveY) - a.Axis(axisTouchY)
	p := g.projection(g.viewSize(), 1)
	hx, hy := p.toView(h.Pos.X, h.Pos.Y)
	// Any other move ends a tapped walk, unless a finger still holds it.
	if g.tap.walking && !g.tap.held && (x != 0 || y != 0 || g.mouse.walking) {
		g.tap.walking = false
	}
	if g.mouse.walking {
		dx, dy := float64(g.mouse.pos.X)-float64(hx), float64(g.mouse.pos.Y)-float64(hy)
		if l := math.Hypot(dx, dy); l > mouseDeadZone {
			s := min((l-mouseDeadZone)/mouseFullSpeed, 1) / l
			x += dx * s
			y += dy * s
		}
	}
	if g.tap.walking {
		tx, ty := p.toView(g.tap.to.X, g.tap.to.Y)
		dx, dy := float64(tx)-float64(hx), float64(ty)-float64(hy)
		if l := math.Hypot(dx, dy); l > tapArrive {
			x += dx / l
			y += dy / l
		} else if !g.tap.held {
			g.tap.walking = false
		}
	}
	if l := math.Hypot(x, y); l > 1 {
		x, y = x/l, y/l
	}
	return sim.Input{MoveX: x, MoveY: y, Dash: g.dashPressed(), Choice: g.offerChoice}
}

// stepPlay advances the run one fixed step: the camera follows the hero, the world learns what the camera shows, the bots and the hero decide, the world steps, and its events become effects, sounds and HUD numbers.
func (g *orbitGame) stepPlay(dt time.Duration) {
	r := g.run
	sec := dt.Seconds()
	g.playClock += dt
	g.ageToasts()
	g.decayShake()
	g.hurt = max(0, g.hurt-sec*3)
	if g.hitStop > 0 {
		g.hitStop--
		return
	}
	h, _ := r.view.Player(r.human)
	g.cam.follow(h.Pos, g.cameraVelocity(h), sec, !g.reduceMotion() && h.Alive)
	r.world.SetView(g.cam.rect(g.viewSize()))
	r.inputs = r.pool.Inputs(r.view, r.inputs[:0])
	if h.Alive {
		r.inputs = append(r.inputs, sim.PlayerInput{Player: r.human, Input: g.humanInput(h)})
	}
	r.world.Step(r.inputs)
	g.offerChoice = 0
	g.handleEvents(r.view.Events())
	g.looks.update(r.view, dt)
	g.fx.update(sec)
	g.followDash(sec)
	g.followHero(sec)
	if h, ok := r.view.Player(r.human); ok {
		g.watchHints(h)
	}
	g.watchLandmarks()
	g.syncHUD()
	if r.world.Over() {
		r.overTicks++
		if r.overTicks >= deathPause {
			g.finishRun()
		}
	}
	if r.world.Won() {
		r.wonTicks++
		g.celebrate(r.wonTicks)
		if r.wonTicks >= victoryPause {
			g.finishRun()
		}
	}
}

// winStinger is the victory's fanfare: the level-up chime played as a rising arpeggio (root, major third, fifth, octave), as the steps after the final boss's fall each note starts on and its playback rate.
var winStinger = [...]struct {
	step int
	rate float32
}{{1, 1}, {14, 1.26}, {27, 1.5}, {44, 2}}

// celebrate plays the victory, step by step after the final boss's fall: the fanfare's notes and bursts of confetti around the hero.
func (g *orbitGame) celebrate(step int) {
	for _, n := range winStinger {
		if n.step == step {
			g.sounds.play(sfxWin, n.rate)
		}
	}
	if step%20 != 1 {
		return
	}
	h, ok := g.run.view.Player(g.run.human)
	if !ok {
		return
	}
	view := g.cam.rect(g.viewSize())
	x := h.Pos.X + g.fx.spread()*float64(view.Max.X-view.Min.X)*0.35
	y := h.Pos.Y + g.fx.spread()*float64(view.Max.Y-view.Min.Y)*0.3
	g.fx.confetti(x, y, 36)
}

// hpChipDrain is how fast the HUD health bar's pale chip drains down to the health left, in health points a second.
const hpChipDrain = 40

// lingerHintAt is how far the hero's linger (sim.View.Linger) has grown when its hint shows.
const lingerHintAt = 0.5

// followHero shows the area banner as the hero crosses into another danger tier, the linger's hint once the hero has lingered, the evolutions' once a weapon of theirs stands at its most, and drains the health bar's chip.
func (g *orbitGame) followHero(sec float64) {
	h, ok := g.run.view.Player(g.run.human)
	if !ok {
		return
	}
	if h.Alive && h.Tier != g.heroTier {
		g.heroTier = h.Tier
		g.areaBanner = g.areaText(h.Tier)
		g.areaBannerUntil = g.playClock.Seconds() + bannerTime
		g.showHint(hintTier)
	}
	if h.Alive && g.run.view.Linger() >= lingerHintAt {
		g.showHint(hintLinger)
	}
	for _, ws := range h.WeaponList() {
		if h.Alive && ws.Level >= sim.MaxLevel && !ws.Evolved {
			g.showHint(hintEvolve)
		}
	}
	if h.HP >= g.hpChip {
		g.hpChip = h.HP
	} else {
		g.hpChip = max(h.HP, g.hpChip-hpChipDrain*sec)
	}
}

// areaText names the run's chapter and a danger tier of it, counted from 1: "魔法森林 · 危险 3".
func (g *orbitGame) areaText(tier int) string {
	return g.ui.t("hud.area", l10n.Param("area", g.ui.chapterName(g.data, g.chapter())), l10n.Param("tier", tier+1))
}

// chapter returns the chapter of the run on show, or the one the next run plays when none is.
func (g *orbitGame) chapter() int {
	if g.run != nil {
		return g.run.world.Chapter()
	}
	return g.loadout.Chapter
}

// finalBoss returns the final boss of the chapter on show.
func (g *orbitGame) finalBoss() sim.MonsterKind { return g.data.FinalBoss(g.chapter()) }

// finishRun records the run and shows the result.
func (g *orbitGame) finishRun() {
	r := g.run
	h, _ := r.view.Player(r.human)
	now := r.view.Tick()
	cleared := r.world.Won()
	if cleared {
		// A clear's time is when the final boss fell, not when the celebration ended.
		now = r.wonAt
	}
	s := score{
		Ticks:     h.SurvivalTicks(now),
		Kills:     h.Kills,
		Knockouts: h.Knockouts,
		Tier:      h.FurthestTier,
		Weapon:    g.data.WeaponID(h.BestWeapon),
		Level:     h.BestWeapon.Level,
		Cleared:   cleared,
		Chapter:   g.data.Chapter(g.chapter()).ID,
		Hero:      h.Skin,
	}
	s.Points = g.data.RunScore(g.chapter(), s.Ticks, s.Tier)
	r.result, r.hero, r.resultSteps = s, h, 0
	mine := g.prof.bestOf(s.Chapter)
	r.hadBest = len(mine) > 0
	if r.hadBest {
		r.before = mine[0]
	}
	// A chapter's first clear opens the next one, or, for the last, ends the campaign.
	first := cleared && g.prof.clear(s.Chapter)
	// Every run earns starlight, banked with the run.
	earned := g.data.Starlight(r.world.Summary(h, now, first))
	g.prof.Starlight += earned
	g.prof.Lifetime += earned
	best := g.prof.record(s)
	// A best or a first clear that could not be saved is not announced: it would be gone on the next launch.
	saved := g.saveProfile()
	r.firstClear, r.newBest = first && saved, best && saved
	if saved {
		r.starlight = earned
	} else {
		// Starlight is banked only once saved, as a purchase is only made once saved (profileStore.spend): kept in memory, it could be spent in the shop or written by a later save, such as a volume change.
		g.prof.Starlight -= earned
		g.prof.Lifetime -= earned
	}
	g.recordOnline(s, r.seed, time.Now().UTC())
	g.fillResult()
	g.screen = screenResult
	g.ui.result.Root.ClearFocus()
	g.clearInput()
}

// Screen shake, in view points.
const (
	shakeHeavy = 5
	shakeClash = 4
	shakeBoss  = 9
	shakeKill  = 2.5
)

// kick shakes the screen by amount, unless motion is reduced.
func (g *orbitGame) kick(amount float64) {
	if !g.reduceMotion() {
		g.shake = max(g.shake, amount)
	}
}

// killShakeGap is the least time between two kills' shakes, in seconds, so a swarm mown down at once does not rattle the screen unreadable.
const killShakeGap = 0.35

// killShake shakes the screen a little for one of the hero's kills, unless motion is reduced or the last kill shook it a moment ago.
func (g *orbitGame) killShake() {
	now := g.playClock.Seconds()
	if g.lastKillShake != 0 && now-g.lastKillShake < killShakeGap {
		return
	}
	g.lastKillShake = now
	g.kick(shakeKill)
}

// freezeGap is the least time between two hit-stops, in seconds.
const freezeGap = 0.4

// Hit-stop lengths in steps, shorter for the events that come often: orbiting weapons land many light hits a second, so those never stop the world; a kill (about one a second) stops it for 1 step, a heavy hit for 2, and the rare, decisive ones (a clash between students, a boss kill) for 4.
const (
	freezeKill   = 1
	freezeHeavy  = 2
	freezeDecide = 4
)

// freeze holds the world still for steps, unless motion is reduced or the last hit-stop was a moment ago.
func (g *orbitGame) freeze(steps int) {
	now := g.playClock.Seconds()
	if g.reduceMotion() || g.lastFreeze != 0 && now-g.lastFreeze < freezeGap {
		return
	}
	g.lastFreeze = now
	g.hitStop = max(g.hitStop, steps)
}

// decayShake settles the shake one step and picks this step's offset.
func (g *orbitGame) decayShake() {
	if g.shake < 0.2 {
		g.shake, g.shakeX, g.shakeY = 0, 0, 0
		return
	}
	g.shakeX = g.fx.spread() * g.shake
	g.shakeY = g.fx.spread() * g.shake
	g.shake *= 0.8
}

// handleEvents turns one step's events into effects, sounds, haptics and the HUD's glows.
func (g *orbitGame) handleEvents(evs []sim.Event) {
	r := g.run
	view := g.cam.rect(g.viewSize())
	for i := range evs {
		e := &evs[i]
		seen := contains(view, e.Pos.X, e.Pos.Y, 80)
		byHero := e.Source == r.human
		switch e.Kind {
		case sim.EventHit:
			toHero := e.Target.Kind == sim.RefPlayer && sim.PlayerID(e.Target.ID) == r.human
			if seen {
				g.showHit(e, toHero)
			}
			switch {
			case toHero:
				g.sounds.play(sfxHurt, 1)
				g.haptics.Light()
				g.hurt = 1
			case byHero && e.Heavy:
				g.sounds.play(sfxHeavy, 1)
			case byHero:
				g.sounds.play(sfxHit, float32(0.92+0.16*g.fx.rand()))
			}
			if e.Heavy && (byHero || toHero) {
				g.freeze(freezeHeavy)
				g.kick(shakeHeavy)
			}
		case sim.EventKill:
			if e.Target.Kind == sim.RefMonster && seen {
				md := &g.data.Monsters[e.Monster]
				gh := ghost{monster: md.ID, x: e.Pos.X, y: e.Pos.Y + md.Radius*0.6, scale: 1}
				if lk := g.looks.monsters[sim.MonsterID(e.Target.ID)]; lk != nil {
					gh.flip, gh.t = g.art.monsters[md.ID].mirrored(lk.right), lk.t.Seconds()
				}
				g.fx.ghost(gh)
				g.fx.motes(e.Pos.X, e.Pos.Y, 9, core.RGB(0x3a1450), md.Radius, 16, false)
				g.fx.motes(e.Pos.X, e.Pos.Y, 4, colorViolet, md.Radius, 12, true)
				g.fx.motes(e.Pos.X, e.Pos.Y, 5, colorWhite, md.Radius*0.8, 11, false)
				// The kill pop: a white flash, a ring and streaks all round.
				g.fx.impact(impact{x: e.Pos.X, y: e.Pos.Y, dy: -1, life: 0.3, size: md.Radius * 2.8, color: colorViolet, streaks: killStreaks, kill: true})
				if e.Boss {
					g.fx.sparks(e.Pos.X, e.Pos.Y, 24, colorGold, 220, 22)
					g.kick(shakeBoss)
				}
			}
			if byHero {
				g.sounds.play(sfxSwish, float32(0.95+0.1*g.fx.rand()))
				if e.Boss {
					g.freeze(freezeDecide)
				} else {
					g.freeze(freezeKill)
				}
				g.killShake()
			}
		case sim.EventDash:
			g.onDash(e, seen, byHero)
		case sim.EventLandmark:
			g.landmarkEvent(e, seen, byHero)
		case sim.EventObjective:
			g.objectiveEvent(e)
		case sim.EventDeath:
			if seen {
				g.fx.confetti(e.Pos.X, e.Pos.Y, 42)
				g.fx.burst(e.Pos.X, e.Pos.Y, 40, 0.4, colorGold)
			}
			if sim.PlayerID(e.Target.ID) == r.human {
				g.sounds.play(sfxLose, 1)
				g.stopMusic()
				g.haptics.Heavy()
			}
		case sim.EventPickup:
			if seen {
				g.fx.burst(e.Pos.X, e.Pos.Y, 18, 0.25, pickupGlow[e.Pickup])
				g.fx.sparks(e.Pos.X, e.Pos.Y, 4, pickupGlow[e.Pickup], 90, 10)
			}
			if byHero {
				g.showHint(pickupHint(e.Pickup))
				switch e.Pickup {
				case sim.PickupBox:
					g.sounds.play(sfxChest, 1)
				case sim.PickupMagnet:
					g.sounds.play(sfxPickup, 1.25)
				default:
					g.sounds.play(sfxPickup, float32(0.96+0.12*g.fx.rand()))
				}
				g.pickupPopup(e)
			}
		case sim.EventLevelUp, sim.EventNewWeapon:
			c := colorCyan
			if byHero {
				c = colorGold
			}
			if p, ok := r.view.Player(e.Source); ok && contains(view, p.Pos.X, p.Pos.Y, 80) {
				g.fx.rings = append(g.fx.rings, ring{player: e.Source, x: p.Pos.X, y: p.Pos.Y, color: c})
				g.fx.motes(p.Pos.X, p.Pos.Y, 10, c, 24, 14, true)
			}
			if byHero {
				g.sounds.play(sfxLevelUp, 1)
				g.haptics.Success()
				if h, ok := r.view.Player(r.human); ok {
					for slot, w := range h.WeaponList() {
						if w.Kind == e.Weapon {
							g.slotPulse[slot] = g.playClock.Seconds() + slotPulseTime
						}
					}
					// The popup names the weapon, so a rune shard's level-up says which weapon it raised.
					name := g.ui.weaponName(g.data, e.Weapon)
					text := g.ui.t("hud.weapon", l10n.Param("weapon", name), l10n.Param("level", e.Level))
					if e.Kind == sim.EventNewWeapon {
						text = g.ui.t("popup.new", l10n.Param("weapon", name))
					}
					icon := g.art.weapons[e.Weapon]
					g.fx.popup(popup{x: h.Pos.X, y: h.Pos.Y - charHeight - 8, text: text, size: 17, color: colorGold, icon: &icon, life: 1.6})
				}
			}
		case sim.EventEvolve:
			g.evolveEvent(e, seen, byHero)
		case sim.EventMeteor:
			g.meteorEvent(e, seen, byHero)
		case sim.EventHeal:
			if byHero {
				if h, ok := r.view.Player(r.human); ok {
					icon := g.art.pickups[sim.PickupHeart]
					g.fx.popup(popup{x: h.Pos.X, y: h.Pos.Y - 30, text: fmt.Sprintf("+%d", int(math.Round(e.Amount))), size: 16, color: colorHeal, icon: &icon})
				}
			}
		case sim.EventBoost, sim.EventPassive:
			if p, ok := r.view.Player(e.Source); ok && e.Amount > 0 && contains(view, p.Pos.X, p.Pos.Y, 80) {
				g.fx.rings = append(g.fx.rings, ring{player: e.Source, x: p.Pos.X, y: p.Pos.Y, color: pickupGlow[e.Pickup]})
				g.fx.motes(p.Pos.X, p.Pos.Y, 10, pickupGlow[e.Pickup], 24, 14, true)
			}
			if byHero && e.Amount > 0 {
				g.sounds.play(sfxLevelUp, 1.1)
				g.haptics.Success()
				g.boostPopup(e)
			}
		case sim.EventShard:
			if byHero {
				g.shardPopup(e)
			}
		case sim.EventMagnet:
			if p, ok := r.view.Player(e.Source); ok && contains(view, p.Pos.X, p.Pos.Y, 80) {
				g.fx.rings = append(g.fx.rings, ring{player: e.Source, x: p.Pos.X, y: p.Pos.Y, color: colorCyan})
			}
		case sim.EventClash:
			hero := byHero || e.Other == r.human
			if seen {
				g.fx.sparks(e.Pos.X, e.Pos.Y, 12, colorGold, 210, 24)
				g.fx.sparks(e.Pos.X, e.Pos.Y, 8, colorCyan, 160, 18)
				g.fx.burst(e.Pos.X, e.Pos.Y, 42, 0.3, colorGold)
				g.sounds.play(sfxClang, float32(0.95+0.1*g.fx.rand()))
			}
			if hero {
				g.freeze(freezeDecide)
				g.kick(shakeClash)
				g.haptics.Medium()
				g.showHint(hintClash)
			}
		case sim.EventShatter:
			// A higher-level weapon broke an item of a lower one: splinters in the broken weapon's colour and a flash, gold when the hero broke it and crimson when the hero's own item broke.
			hero := byHero || e.Other == r.human
			if seen {
				flash := colorWhite
				switch {
				case byHero:
					flash = colorGold
				case e.Other == r.human:
					flash = colorCrimson
				}
				g.fx.shards(e.Pos.X, e.Pos.Y, 18, weaponColors[e.OtherWeapon])
				g.fx.sparks(e.Pos.X, e.Pos.Y, 10, flash, 240, 20)
				g.fx.burst(e.Pos.X, e.Pos.Y, 56, 0.34, flash)
				g.sounds.play(sfxShatter, float32(0.95+0.1*g.fx.rand()))
			}
			if hero {
				g.freeze(freezeDecide)
				g.kick(shakeClash)
				g.haptics.Medium()
				g.showHint(hintShatter)
			}
		case sim.EventZap:
			if seen {
				pts := make([]sim.Vec, 0, e.ChainN+1)
				pts = append(pts, e.Pos)
				pts = append(pts, e.Chain[:e.ChainN]...)
				g.fx.bolts = append(g.fx.bolts, bolt{points: pts, seed: uint64(e.Tick)*2654435761 + uint64(i) + 1})
				for _, c := range e.Chain[:e.ChainN] {
					g.fx.sparks(c.X, c.Y, 3, weaponColors[sim.WeaponZap], 110, 12)
				}
				if byHero {
					g.sounds.play(sfxZap, float32(0.95+0.1*g.fx.rand()))
				}
			}
		case sim.EventVictory:
			r.wonAt = e.Tick
			g.victoryUntil = g.playClock.Seconds() + bannerTime
			g.stopMusic()
			g.haptics.Success()
			if h, ok := r.view.Player(r.human); ok {
				g.fx.confetti(h.Pos.X, h.Pos.Y, 90)
				g.fx.burst(h.Pos.X, h.Pos.Y, 90, 0.6, colorGold)
			}
			g.fx.sparks(e.Pos.X, e.Pos.Y, 40, colorGold, 280, 26)
			g.kick(shakeBoss)
		case sim.EventSigil:
			if sim.PlayerID(e.Target.ID) == r.human {
				g.showHint(hintSigil)
			}
		case sim.EventBurst:
			// A sigil bursts: a flash over its circle and gold sparks, and a dull thud when it is the hero's own or catches them. Its damage shows as the hits it deals.
			if seen {
				g.fx.burst(e.Pos.X, e.Pos.Y, g.data.Hazards.Sigils.Radius, 0.3, colorSigil)
				g.fx.sparks(e.Pos.X, e.Pos.Y, 8, colorEliteGold, 200, 14)
			}
			if sim.PlayerID(e.Target.ID) == r.human {
				g.sounds.play(sfxHeavy, 0.35)
			}
		case sim.EventClimaxBegin:
			// The climax begins: its banner, and a clang and a horn under it.
			g.banner = g.ui.t("hud.climax")
			g.bannerUntil = g.playClock.Seconds() + bannerTime
			g.sounds.play(sfxClang, 0.6)
			g.sounds.play(sfxHeavy, 0.5)
			g.haptics.Medium()
		case sim.EventWarning:
			// A boss is on its way: its name over the coming arrival's banner, and a deep horn (the heavy hit and the clang pitched down; the game has no horn of its own yet). The rune, the glow along the edges and the arrow are drawn from the world's warnings.
			g.banner = g.ui.t("banner.warning", l10n.Param("name", g.ui.monsterName(g.data, e.Monster)))
			g.bannerUntil = g.playClock.Seconds() + bannerTime
			g.sounds.play(sfxHeavy, 0.5)
			g.sounds.play(sfxClang, 0.45)
			g.haptics.Medium()
		case sim.EventSpawn:
			if e.Boss {
				name := g.ui.monsterName(g.data, e.Monster)
				g.banner = name
				if e.Monster == g.finalBoss() {
					g.banner = g.ui.t("banner.final", l10n.Param("name", name))
				}
				g.bannerUntil = g.playClock.Seconds() + bannerTime
				g.sounds.play(sfxHeavy, 0.7)
				g.kick(shakeBoss)
				g.showHint(hintBoss)
			} else if e.Target.Kind == sim.RefPlayer && seen {
				g.fx.motes(e.Pos.X, e.Pos.Y, 10, colorCyan, 20, 14, true)
			}
			if e.Target.Kind == sim.RefMonster {
				g.showHint(hintMove)
			}
		}
	}
}

// showHit shows one hit where it lands. A monster's bite flashes crimson on the student. A weapon's hit bursts at the contact point, its streaks and sparks thrown along the weapon's motion, smears a slash along the weapon's trail, knocks the struck monster's sprite back with a squash, and pops a damage number that flies off away from the weapon; a heavy hit's is bigger and gold, and the bots' fights elsewhere show a little smaller so the hero's own read first.
func (g *orbitGame) showHit(e *sim.Event, toHero bool) {
	amount := fmt.Sprint(max(1, int(math.Round(e.Amount))))
	if e.Source == 0 {
		g.fx.sparks(e.Pos.X, e.Pos.Y, 3, colorCrimson, 130, 12)
		g.fx.burst(e.Pos.X, e.Pos.Y, 14, 0.16, colorCrimson)
		g.fx.popup(popup{x: e.Pos.X, y: e.Pos.Y - 12, text: amount, size: 15, color: colorHurt})
		return
	}
	c := weaponColors[e.Weapon]
	at, motion, push, item, smear := g.contact(e)
	mine := e.Source == g.run.human || toHero
	streaks, size, life, sparks, sparkSize := lightStreaks, 26.0, 0.2, 3, 12.0
	if e.Heavy {
		streaks, size, life, sparks, sparkSize = heavyStreaks, 42, 0.26, 8, 17
	}
	if !mine {
		streaks, size, sparks = streaks-1, size*0.75, sparks-1
	}
	g.fx.impact(impact{x: at.X, y: at.Y, dx: motion.X, dy: motion.Y, life: life, size: size, color: c, streaks: streaks})
	g.fx.sparksAlong(at.X, at.Y, motion.X, motion.Y, sparks, c, 170, sparkSize, 0.55)
	if smear {
		if tr := g.looks.trails[item]; tr != nil {
			tr.smear = 1
		}
	}
	if e.Target.Kind == sim.RefMonster {
		if lk := g.looks.monsters[sim.MonsterID(e.Target.ID)]; lk != nil {
			lk.strike(push, e.Heavy)
		}
	}
	col, pt := colorWhite, float32(16)
	if e.Heavy {
		col, pt = colorGold, 24
	}
	if toHero {
		col = colorHurt
	}
	if !mine {
		pt *= 0.85
	}
	g.fx.popup(popup{x: e.Pos.X + push.X*6, y: e.Pos.Y - 14, text: amount, size: pt, color: col, pop: true,
		vx: push.X*popupFling + g.fx.spread()*10, vy: push.Y*popupFling*0.6 - popupRise})
}

// How fast a damage number flies off, in units a second: along the hit, away from the weapon, and upward.
const (
	popupFling = 75
	popupRise  = 40
)

// colorHurt is the hero's own damage taken.
var colorHurt = core.RGB(0xff6b81)

// contact works out where weapon hit e landed: the point on the target's body the weapon touched, the weapon's direction of motion there, and the direction the target was struck in (from the weapon through the target's centre), each a unit vector; and, for an orbiting item, the item that connected. A zap reaches from its crystal through the air, so it strikes from its owner and smears nothing.
func (g *orbitGame) contact(e *sim.Event) (at, motion, push sim.Vec, item itemKey, found bool) {
	v := g.run.view
	center := e.Pos
	radius := g.data.Player.Radius
	if e.Target.Kind == sim.RefMonster {
		radius = g.data.Monsters[e.Monster].Radius
	}
	owner, ok := v.Player(e.Source)
	push = sim.Vec{Y: 1}
	if ok {
		if d := center.Sub(owner.Pos); d.LenSq() > 1e-6 {
			push = d.Normalize()
		}
	}
	motion = push
	if !ok || e.Weapon == sim.WeaponZap {
		return center.AddScaled(push, -radius*0.5), motion, push, item, false
	}
	best := math.Inf(1)
	var it sim.ItemState
	for i := range v.ItemCount() {
		c := v.ItemAt(i)
		if c.Owner != e.Source || c.Kind != e.Weapon {
			continue
		}
		if d := c.Pos.DistSq(center); d < best {
			best, it, found = d, c, true
		}
	}
	if !found {
		return center.AddScaled(push, -radius*0.5), motion, push, item, false
	}
	if d := center.Sub(it.Pos); d.LenSq() > 1e-6 {
		push = d.Normalize()
	}
	motion = push.Perp()
	if m := it.Pos.Sub(it.Prev).Sub(owner.Pos.Sub(owner.Prev)); m.LenSq() > 1e-6 {
		motion = m.Normalize()
	}
	return center.AddScaled(push, -min(radius, math.Sqrt(best))), motion, push, itemKey{it.Owner, it.Slot, it.Index}, true
}

// boostPopup floats a boost's or a passive item's icon over the hero with what it now adds ("伤害 +30%", "减伤 8%"); one already at its most says nothing, as the heal that follows does.
func (g *orbitGame) boostPopup(e *sim.Event) {
	h, ok := g.run.view.Player(g.run.human)
	if !ok || e.Amount == 0 {
		return
	}
	text, ok := g.stackText(e.Pickup, e.Level)
	if !ok {
		return
	}
	icon := g.art.pickups[e.Pickup]
	g.fx.popup(popup{x: h.Pos.X, y: h.Pos.Y - charHeight - 8, text: text, size: 17, color: pickupGlow[e.Pickup], icon: &icon, life: 1.6})
}

// shardPopup floats a rune shard's icon over the hero with how full the gauge toward the next level-up is ("符文 2/5").
func (g *orbitGame) shardPopup(e *sim.Event) {
	h, ok := g.run.view.Player(g.run.human)
	if !ok {
		return
	}
	icon := g.art.pickups[sim.PickupCandy]
	text := g.ui.t("popup.shard", l10n.Param("have", e.Level), l10n.Param("need", int(e.Amount)))
	g.fx.popup(popup{x: h.Pos.X, y: h.Pos.Y - charHeight - 8, text: text, size: 15, color: colorCyan, icon: &icon, life: 1.2})
}

// stackText says what n stacks of the boost or passive item a pickup of kind k gives add up to, and false for the other kinds.
func (g *orbitGame) stackText(k sim.PickupKind, n int) (string, bool) {
	if b, ok := k.Boost(); ok {
		return g.boostText(b, n), true
	}
	if p, ok := k.Passive(); ok {
		return g.passiveText(p, n), true
	}
	return "", false
}

// boostText says what n stacks of boost b add to every weapon.
func (g *orbitGame) boostText(b sim.BoostKind, n int) string {
	step := g.data.Pickups.Boosts.Boost(b).Step
	if b == sim.BoostCount {
		return g.ui.t("boost.count", l10n.Param("count", int(step)*n))
	}
	return g.ui.t(boostKeys[b], l10n.Param("percent", int(math.Round(step*float64(n)*100))))
}

// boostKeys are the strings naming each boost's total.
var boostKeys = [sim.NumBoostKinds]string{"boost.damage", "boost.speed", "boost.reach", "boost.count"}

// passiveText says what n stacks of passive p add to the hero: the max health gained, the speed and the share of damage taken away in percent, the health healed a second.
func (g *orbitGame) passiveText(p sim.PassiveKind, n int) string {
	total := g.data.PassiveTotal(p, n)
	switch p {
	case sim.PassiveVigor:
		return g.ui.t("passive.vigor", l10n.Param("amount", int(math.Round(total*g.humanBaseHP()))))
	case sim.PassiveRegen:
		return g.ui.t("passive.regen", l10n.Param("amount", g.ui.decimal(total)))
	}
	return g.ui.t("passive."+p.String(), l10n.Param("percent", int(math.Round(total*100))))
}

// humanBaseHP is the run's human's base max health, which the vigor passive multiplies (Data.BaseHP): player.maxHP with its Vitality and its character's trait.
func (g *orbitGame) humanBaseHP() float64 {
	if g.run != nil {
		if h, ok := g.run.view.Player(g.run.human); ok {
			return g.data.BaseHP(h.Skin, h.Meta)
		}
	}
	return g.data.Player.MaxHP
}

// pickupPopup floats a chest's or a charm's icon over the hero. A rune shard, a dropped weapon and a potion show nothing of their own: the level-up, new weapon or heal that follows names what they gave.
func (g *orbitGame) pickupPopup(e *sim.Event) {
	h, ok := g.run.view.Player(g.run.human)
	if !ok || e.Pickup != sim.PickupBox && e.Pickup != sim.PickupMagnet {
		return
	}
	icon := g.art.pickups[e.Pickup]
	g.fx.popup(popup{x: h.Pos.X, y: h.Pos.Y - 34, size: 16, color: colorGold, icon: &icon})
}

// projection returns how a frame alpha of the way into the next step maps the world into a view of size.
func (g *orbitGame) projection(size core.Size, alpha float64) projection {
	x, y := g.cam.at(alpha)
	return projection{camX: x, camY: y, zoom: g.cam.zoom(size), w: float64(size.Width), h: float64(size.Height), shakeX: g.shakeX, shakeY: g.shakeY}
}
