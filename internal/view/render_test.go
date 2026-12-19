package view

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/gametest"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// shotsDir is where the review renders go, .game/shots under the project root; .game/ is ignored by Git.
const shotsDir = projectDir + "/.game/shots"

var (
	resourcesOnce   sync.Once
	resourceImages  map[string]image.Image
	resourceBytes   map[string][]byte
	resourceLoadErr error
)

// loadResourceImages decodes every image in resources/, keyed by its "asset:" URI, for the software renderer.
func loadResourceImages(t *testing.T) (map[string]image.Image, map[string][]byte) {
	t.Helper()
	fsys := projectFS(t)
	resourcesOnce.Do(func() {
		resourceImages, resourceBytes = map[string]image.Image{}, map[string][]byte{}
		resourceLoadErr = fs.WalkDir(fsys, "resources", func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			if ext := path.Ext(p); ext != ".png" && ext != ".jpg" {
				return nil
			}
			data, err := fs.ReadFile(fsys, p)
			if err != nil {
				return err
			}
			img, _, err := image.Decode(bytes.NewReader(data))
			if err != nil {
				return err
			}
			uri := "asset:" + strings.TrimPrefix(p, "resources/")
			resourceImages[uri], resourceBytes[uri] = img, data
			return nil
		})
	})
	if resourceLoadErr != nil {
		t.Fatal(resourceLoadErr)
	}
	return resourceImages, resourceBytes
}

// shoot draws the game's current frame on dev and writes it as <name>_<device>.png with the software renderer gametest.RenderOps, and, with SHOTS_TEXT=1 where the platform has a windowless renderer with its fonts, as <name>_<device>_text.png too, which shows the text that RenderOps's bitmap font, by design, only marks with placeholder boxes. It fails on a frame that is one flat colour.
func shoot(t *testing.T, app *nsgotest.App, g *orbitGame, dev device, name string) {
	t.Helper()
	imgs, raw := loadResourceImages(t)
	size := core.Size{Width: dev.w, Height: dev.h}
	app.Advance(stepTime)
	canvas := app.Find("game-canvas")
	if canvas.Drawing == nil || len(canvas.Drawing.Ops) == 0 {
		t.Fatalf("%s on %s drew nothing", name, dev.name)
	}
	// The canvas's own drawing, measured with the app's text engine; a copy, as the images are swapped below.
	d := *canvas.Drawing
	d.Images = slices.Clone(d.Images)
	// What a frame draws is in an asset set, which loads it before the frame, or a portrait, which the result screen loads as it first draws it.
	inSet := map[string]bool{}
	for _, s := range g.load.sets() {
		for _, uri := range s.uris() {
			inSet[uri] = true
		}
	}
	for _, img := range g.art.portraits {
		inSet[img.src.URI] = true
	}
	for _, src := range d.Images {
		if src.URI != "" && imgs[src.URI] == nil {
			t.Errorf("%s on %s draws %s, which is not in resources/", name, dev.name, src.URI)
		}
		if src.URI != "" && !inSet[src.URI] {
			t.Errorf("%s on %s draws %s, which is in no asset set", name, dev.name, src.URI)
		}
	}
	img := gametest.RenderOps(int(dev.w), int(dev.h), &d, gametest.RenderOptions{Images: imgs, Background: color.RGBA{0x10, 0x1a, 0x33, 0xff}})
	if colors := distinctColors(img); colors < 64 {
		t.Errorf("%s on %s renders only %d colours", name, dev.name, colors)
	}
	file := filepath.Join(shotsDir, name+"_"+dev.name+".png")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := gametest.WritePNG(file, img); err != nil {
		t.Fatal(err)
	}
	for i, op := range d.Ops {
		for _, v := range [...]float32{op.X, op.Y, op.X1, op.Y1, op.X2, op.Y2, op.W, op.H, op.R, op.A, op.A0, op.A1, op.RY} {
			if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
				t.Fatalf("%s on %s: op %d (%v) has a non-finite argument: %+v", name, dev.name, i, op.Kind, op)
			}
		}
	}
	for i, src := range d.Images {
		if data := raw[src.URI]; data != nil {
			d.Images[i] = core.ImageSource{Data: data}
		}
	}
	if os.Getenv("SHOTS_TEXT") == "" {
		return
	}
	var text *image.RGBA
	var err error
	app.Post(func() { text, err = nsgotest.Render(&d, size, 1) })
	app.Settle()
	if errors.Is(err, nsgotest.ErrNoPlayer) {
		return
	}
	if err != nil {
		t.Logf("%s on %s: the platform renderer failed: %v", name, dev.name, err)
		return
	}
	if err := gametest.WritePNG(filepath.Join(shotsDir, name+"_"+dev.name+"_text.png"), text); err != nil {
		t.Fatal(err)
	}
}

// distinctColors counts the colours of a sample of img's pixels.
func distinctColors(img *image.RGBA) int {
	seen := map[[3]uint8]bool{}
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y += 7 {
		for x := b.Min.X; x < b.Max.X; x += 7 {
			c := img.RGBAAt(x, y)
			seen[[3]uint8{c.R, c.G, c.B}] = true
		}
	}
	return len(seen)
}

// midRunHero is a hero some minutes into a run, with several kinds of weapons, so the renders show the HUD's slots and every orbit.
func midRunHero(g *orbitGame) sim.PlayerSpec {
	spec := sim.HumanSpec(g.ui.t("you"))
	spec.Weapons = []sim.WeaponState{
		{Kind: sim.WeaponStar, Level: 3},
		{Kind: sim.WeaponBubble, Level: 2},
		{Kind: sim.WeaponYoyo, Level: 2},
		{Kind: sim.WeaponZap, Level: 1},
	}
	spec.Boosts = sim.Boosts{sim.BoostDamage: 2, sim.BoostSpeed: 1, sim.BoostReach: 1, sim.BoostCount: 1}
	spec.Passives = sim.Passives{sim.PassiveVigor: 2, sim.PassiveSwift: 3, sim.PassiveGuard: 1, sim.PassiveRegen: 1}
	return spec
}

// hazardScene plays a mid-run hero standing still with the hazards brought forward, the sigils falling from 2 s, the linger full by 4 s and the climax beginning at 4 s, until a whole volley shows on the ground, the linger's ring under the hero and the climax's banner over the play. It changes the game's data, so it comes last.
func hazardScene(t *testing.T, app *nsgotest.App, g *orbitGame) {
	t.Helper()
	// A run shortened for the final boss's scenes would end before the climax.
	def := sim.DefaultData()
	g.data.Run.LengthSeconds = def.Run.LengthSeconds
	g.data.Monsters[g.finalBoss()].HP = def.Monsters[def.FinalBoss(0)].HP
	hz := &g.data.Hazards
	hz.Sigils.StartSeconds = 2
	hz.Sigils.Curve = []sim.SigilStep{{At: 2, Interval: 2, Count: sim.MaxVolley}}
	hz.Linger.StartSeconds, hz.Linger.GraceSeconds, hz.Linger.FullSeconds = 0, 1, 4
	g.data.Chapters[0].Timeline = []sim.TimedEvent{{At: 4, Kind: sim.EventClimax}}
	// The hero stands through the volley however the swarm and the sigils fall on it, which the linger makes heavy.
	g.data.Player.MaxHP = 1e5
	if err := g.data.Validate(); err != nil {
		t.Fatal(err)
	}
	g.beginRun(midRunHero(g), false)
	for range 10 * stepRate {
		app.Advance(stepTime)
		if v := g.run.view; v.Climax() && v.HazardCount() >= sim.MaxVolley && v.Linger() >= 1 {
			// The banner fades in, and the volley has most of its warning left.
			app.Advance(400 * time.Millisecond)
			return
		}
	}
	v := g.run.view
	t.Fatalf("the volley, the linger and the climax did not come together: climax %v, %d sigils, linger %.2f, screen %d", v.Climax(), v.HazardCount(), v.Linger(), g.screen)
}

// shatterScene starts a mid-run hero beside a rival whose star outranks the hero's and plays until the rival's weapon shatters one of the hero's items, a few steps after, as its splinters fly.
func shatterScene(t *testing.T, app *nsgotest.App, g *orbitGame) {
	t.Helper()
	g.beginRun(midRunHero(g), true)
	app.Advance(500 * time.Millisecond)
	h := hero(t, g)
	g.run.world.AddPlayer(sim.PlayerSpec{Name: "selene", Skin: "bear", Bot: true, Personality: 1, Pos: h.Pos.Add(sim.Vec{X: 70, Y: 10}),
		Weapons: []sim.WeaponState{{Kind: sim.WeaponStar, Level: 6}, {Kind: sim.WeaponLolly, Level: 3}}})
	for range 600 {
		app.Advance(stepTime)
		for _, e := range g.run.view.Events() {
			if e.Kind == sim.EventShatter && e.Other == g.run.human {
				app.Advance(3 * stepTime)
				return
			}
		}
	}
	t.Fatal("no shatter of the hero's in ten seconds")
}

// busyFight is how many monsters on screen make a busy fight.
const busyFight = 15

// monstersInView counts the monsters the camera shows.
func monstersInView(g *orbitGame) int {
	view := g.cam.rect(g.viewSize())
	n := 0
	for i := range g.run.view.MonsterCount() {
		if m := g.run.view.MonsterAt(i); contains(view, m.Pos.X, m.Pos.Y, 0) {
			n++
		}
	}
	return n
}

// TestRenderScreens renders the title, the settings, play at the start with the first hint, a pickup's hint, a busy fight, the pause menu over it, a clash, the pause menu with a full build, a chest's offer as it opens and in its last seconds, a rival's higher-level weapon shattering the hero's, an evolution's offer, moment and build, each evolved weapon at work, the radar in a fight with students, a boss and a chest, an elite, a charge's lane, a boss's warning and its rune, the objective line and its arrow, a star altar being held, a sealed vault, the countdown to the final boss with the hero's power, the result after a rival's knockout, after the monsters' (with a full build) and after a sigil's, the final boss, the victory, the cleared result and a volley of sigils around a hero who lingers as the climax begins on a phone in landscape with a notch on the left, a tablet and a desktop, into PNGs under .game/shots for review.
func TestRenderScreens(t *testing.T) {
	for _, dev := range devices {
		t.Run(dev.name, func(t *testing.T) {
			// The platform's text engine, where there is one, measures the text as the app would, so centred labels sit where they will on screen.
			app, g := startGame(t, dev, nsgotest.TextEngine(nsgotest.PlatformTextEngine()))
			app.Advance(700 * time.Millisecond)
			shoot(t, app, g, dev, "title")

			// The shop and the loadout menu of a player some runs in: a few ranks bought, the head start among them, and one character unlocked.
			metaProfile(g)
			metaScreens(t, app, g, dev)

			// The settings with the music turned down.
			g.openSettings()
			g.ui.music.SetValue(60)
			app.Advance(stepTime)
			shoot(t, app, g, dev, "settings")
			g.closeSettings()

			// Play at the start of the first run, with its move hint.
			g.startRun()
			app.Advance(1500 * time.Millisecond)
			shoot(t, app, g, dev, "play")

			// A pickup's hint, once the move hint has had its time.
			pickUp(g, sim.PickupMagnet)
			for range 10 * stepRate {
				if showing(g) == pickupHint(sim.PickupMagnet) && g.playClock.Seconds()-g.toasts.shownAt > 1 {
					break
				}
				app.Advance(stepTime)
			}
			if showing(g) != pickupHint(sim.PickupMagnet) {
				t.Fatalf("the magnet's hint did not show; hint %d does", showing(g))
			}
			shoot(t, app, g, dev, "hint")

			// A busy fight: a hero holding their ground while the swarm closes in, drawn once it fills the screen. It has no bots, so the render is the same from run to run whatever the bots decide.
			spec := sim.HumanSpec(g.ui.t("you"))
			spec.Weapons = []sim.WeaponState{{Kind: sim.WeaponStar, Level: 3}, {Kind: sim.WeaponBubble, Level: 3}}
			g.beginRun(spec, false)
			for range 200 {
				app.Advance(time.Second)
				if g.screen != screenPlay || g.run.overTicks > 0 || monstersInView(g) >= busyFight {
					break
				}
			}
			if g.screen != screenPlay || g.run.overTicks > 0 {
				t.Fatal("the hero fell before the fight could be drawn")
			}
			if n := monstersInView(g); n < busyFight {
				t.Errorf("the fight shows only %d monsters", n)
			}
			shoot(t, app, g, dev, "fight")

			// Pause over the fight.
			g.setPaused(true)
			app.Advance(stepTime)
			shoot(t, app, g, dev, "pause")
			g.setPaused(false)

			// A clash: a rival student right beside the hero, until their weapons meet. The rival's star is the hero's level, so the stars bounce.
			g.beginRun(midRunHero(g), true)
			app.Advance(500 * time.Millisecond)
			h := hero(t, g)
			g.run.world.AddPlayer(sim.PlayerSpec{Name: "selene", Skin: "bear", Bot: true, Personality: 1, Pos: h.Pos.Add(sim.Vec{X: 70, Y: 10}),
				Weapons: []sim.WeaponState{{Kind: sim.WeaponStar, Level: 3}, {Kind: sim.WeaponLolly, Level: 3}}})
			clashed := false
			for range 600 {
				app.Advance(stepTime)
				for _, e := range g.run.view.Events() {
					if e.Kind == sim.EventClash && (e.Source == g.run.human || e.Other == g.run.human) {
						clashed = true
					}
				}
				if clashed {
					break
				}
			}
			if !clashed {
				t.Fatal("no clash in ten seconds")
			}
			app.Advance(3 * stepTime)
			shoot(t, app, g, dev, "clash")

			// Pause with that build: four weapons, every boost and every passive item.
			g.setPaused(true)
			app.Advance(stepTime)
			shoot(t, app, g, dev, "pause_build")
			g.setPaused(false)

			// A chest's offer over that build: three cards to choose one from.
			g.autoOffers = false
			if !g.run.world.OfferChest(g.run.human) {
				t.Fatal("the hero took no offer")
			}
			app.Advance(offerGuard)
			if g.activeMenu() != g.ui.offer {
				t.Fatal("the offer screen did not show")
			}
			shoot(t, app, g, dev, "offer")
			// Its last seconds, where the countdown turns warm.
			app.Advance(offerTime - offerWarn + 700*time.Millisecond)
			shoot(t, app, g, dev, "offer_warn")
			g.chooseOffer(1)
			app.Advance(2 * stepTime)
			g.autoOffers = true

			// A shatter: the same rival with a star three levels above the hero's, which shatters the hero's items where they meet, with the shatter's hint.
			shatterScene(t, app, g)
			shoot(t, app, g, dev, "shatter")

			// An evolution: the chest's offer with its card first, the moment the star evolves and the build with it; then each evolved weapon at work.
			evolveScene(t, app, g, dev)
			evolvedShots(t, app, g, dev)

			// The run's peaks: an elite, a charge's lane and a boss's warning.
			eventShots(t, app, g, dev)

			// The guidance: the objective line and its arrow, a star altar held through its wave, a sealed vault and the countdown to the final boss with the hero's power.
			guidanceShots(t, app, g, dev)

			// The radar in a fight with students, the boss and a chest; a phone opens it with its button.
			minimapScene(t, app, g)
			if dev.idiom == core.IdiomPhone {
				app.PressAt("game-view", centre(t, g.ui.hud, g.ui.ids.minimap))
			}
			shoot(t, app, g, dev, "minimap")

			// The result after a fall.
			g.startRun()
			app.Advance(3 * time.Second)
			playToTheEnd(t, app, g, overwhelm(g))
			settleResult(app)
			shoot(t, app, g, dev, "result")

			// The result after the monsters wore a fragile hero with a full build down.
			hp := g.data.Player.MaxHP
			g.data.Player.MaxHP = 3
			if err := g.data.Validate(); err != nil {
				t.Fatal(err)
			}
			// Without regeneration, and at 3 health so its vigor and guard do not carry it through the opening while its orbits clear the swarm: the first minute's contact is gentle.
			fragile := midRunHero(g)
			fragile.Passives[sim.PassiveRegen] = 0
			g.beginRun(fragile, false)
			for range 240 {
				if g.screen == screenResult {
					break
				}
				app.Advance(500 * time.Millisecond)
			}
			g.data.Player.MaxHP = hp
			if err := g.data.Validate(); err != nil {
				t.Fatal(err)
			}
			if g.screen != screenResult || g.run.hero.KilledBy.Kind != sim.RefMonster {
				t.Fatalf("the monsters did not fell the hero: screen %d, killed by %+v", g.screen, g.run.hero.KilledBy)
			}
			settleResult(app)
			shoot(t, app, g, dev, "result_monster")

			// The run's end: the final boss in view with its banner, the victory, and the cleared result.
			shortenRun(t, g, 4, 30)
			g.beginRun(midRunHero(g), false)
			finalBossInView(t, app, g)
			// Its banner shows for the 3 s after it appears outside the view; show it again so the render has both.
			g.bannerUntil = g.playClock.Seconds() + bannerTime/2
			shoot(t, app, g, dev, "final")
			playToVictory(t, app, g)
			app.Advance(400 * time.Millisecond)
			shoot(t, app, g, dev, "victory")
			for range victoryPause {
				if g.screen == screenResult {
					break
				}
				app.Advance(stepTime)
			}
			settleResult(app)
			shoot(t, app, g, dev, "cleared")

			// A volley of sigils around a hero who lingers, as the climax begins.
			hazardScene(t, app, g)
			shoot(t, app, g, dev, "hazards")

			// The result after a sigil felled the hero.
			sigilFall(t, app, g)
			settleResult(app)
			shoot(t, app, g, dev, "result_sigil")
		})
	}
}

// TestRenderLocales renders the title, the settings, the language menu, play at the start with the HUD and its first hint, the pause menu and the result after a fall in a few languages, those of SHOTS_LOCALES (comma-separated) or by default English, Japanese, German and Thai, the long, the tall and the dense, on a phone, a tablet and a desktop, into PNGs under .game/shots/<locale>/ for review.
func TestRenderLocales(t *testing.T) {
	locales := []string{"en", "ja", "de", "th"}
	if env := os.Getenv("SHOTS_LOCALES"); env != "" {
		locales = strings.Split(env, ",")
	}
	for _, loc := range locales {
		if _, ok := languageOf(loc); !ok {
			t.Fatalf("the game does not speak %q", loc)
		}
		for _, dev := range devices {
			t.Run(loc+"/"+dev.name, func(t *testing.T) {
				app, g := startGame(t, dev, nsgotest.TextEngine(nsgotest.PlatformTextEngine()), nsgotest.Environment(core.Environment{SafeArea: dev.safe, Locale: loc}))
				if g.ui.locale != loc {
					t.Fatalf("the game speaks %q", g.ui.locale)
				}
				app.Advance(700 * time.Millisecond)
				shoot(t, app, g, dev, loc+"/title")
				g.openSettings()
				app.Advance(stepTime)
				shoot(t, app, g, dev, loc+"/settings")
				g.openLanguages()
				app.Advance(stepTime)
				shoot(t, app, g, dev, loc+"/language")
				g.closeSettings()
				g.startRun()
				app.Advance(1500 * time.Millisecond)
				shoot(t, app, g, dev, loc+"/play")
				g.setPaused(true)
				app.Advance(stepTime)
				shoot(t, app, g, dev, loc+"/pause")
				g.setPaused(false)
				app.Advance(3 * time.Second)
				playToTheEnd(t, app, g, overwhelm(g))
				settleResult(app)
				shoot(t, app, g, dev, loc+"/result")
			})
		}
	}
}

// TestRenderPortraitPhone draws a run on a phone held upright, as a mobile browser leaves it outside full screen: the hero and its orbit must keep the landscape view's scale rather than fill the screen; a chest's offer, as it opens and in its last seconds; an evolution's offer, moment and build, and each evolved weapon at work; the stacked result card after a fall; and a volley of sigils around a hero who lingers as the climax begins.
func TestRenderPortraitPhone(t *testing.T) {
	app, g := startGame(t, upright, nsgotest.TextEngine(nsgotest.PlatformTextEngine()))
	app.Advance(700 * time.Millisecond)
	metaProfile(g)
	shoot(t, app, g, upright, "title")
	metaScreens(t, app, g, upright)
	g.startRun()
	app.Advance(1500 * time.Millisecond)
	shoot(t, app, g, upright, "play")

	// A chest's offer: its three cards stacked down the narrow screen.
	g.autoOffers = false
	if !g.run.world.OfferChest(g.run.human) {
		t.Fatal("the hero took no offer")
	}
	app.Advance(offerGuard)
	if g.activeMenu() != g.ui.offer {
		t.Fatal("the offer screen did not show")
	}
	shoot(t, app, g, upright, "offer")
	app.Advance(offerTime - offerWarn + 700*time.Millisecond)
	shoot(t, app, g, upright, "offer_warn")
	g.chooseOffer(1)
	app.Advance(2 * stepTime)
	g.autoOffers = true

	// An evolution, on the stacked offer, and each evolved weapon at work.
	evolveScene(t, app, g, upright)
	evolvedShots(t, app, g, upright)

	// The stacked result card after a fall.
	g.startRun()
	app.Advance(3 * time.Second)
	playToTheEnd(t, app, g, overwhelm(g))
	settleResult(app)
	shoot(t, app, g, upright, "result")

	// A volley of sigils around a hero who lingers, as the climax begins.
	hazardScene(t, app, g)
	shoot(t, app, g, upright, "hazards")
}

// TestRenderEdgeArrowByTheBoard draws a run with a chest just off screen beyond the leaderboard, open and full of students, as seen from the view's centre, so the chest's arrow would stand on it: on a phone held upright, where the leaderboard stands under the pause button, and held sideways.
func TestRenderEdgeArrowByTheBoard(t *testing.T) {
	for _, dev := range []device{upright, phone} {
		t.Run(dev.name, func(t *testing.T) {
			app, g := startGame(t, dev, nsgotest.TextEngine(nsgotest.PlatformTextEngine()))
			spec := midRunHero(g)
			box, found := sim.Vec{}, false
			// Chests are rare: try the worlds of the next runs until one has a chest around its start.
			for range 30 {
				g.beginRun(spec, false)
				app.Advance(stepTime)
				for i := range g.run.view.PickupCount() {
					if pk := g.run.view.PickupAt(i); pk.Kind == sim.PickupBox && (!found || pk.Pos.Len() < box.Len()) {
						box, found = pk.Pos, true
					}
				}
				if found {
					break
				}
			}
			if !found {
				t.Fatal("no chest lies around the start of thirty runs")
			}
			students := func() {
				for i := range boardRows + 1 {
					g.run.world.AddPlayer(sim.PlayerSpec{Name: "赛琳", Skin: "bear", Pos: sim.Vec{X: g.data.World.TierDistance*float64(g.data.Chapters[0].MaxTier()+1) + 200*float64(i)},
						Weapons: []sim.WeaponState{{Kind: sim.WeaponStar, Level: 1}}})
				}
			}
			students()
			g.boardExpanded = true
			g.syncHUD()
			app.Advance(stepTime)
			bb := g.ui.hud.Widget(g.ui.ids.board).Bounds()
			p := g.projection(g.viewSize(), 1)
			// The line from the view's centre through the leaderboard's, out to just past the view's edge.
			ux, uy := float64(bb.Origin.X+bb.Size.Width/2)-p.w/2, float64(bb.Origin.Y+bb.Size.Height/2)-p.h/2
			l := math.Hypot(ux, uy)
			ux, uy = ux/l, uy/l
			edge := math.Inf(1)
			if ux != 0 {
				edge = min(edge, p.w/2/math.Abs(ux))
			}
			if uy != 0 {
				edge = min(edge, p.h/2/math.Abs(uy))
			}
			wx, wy := p.toWorld(p.w/2+ux*(edge+60), p.h/2+uy*(edge+60))
			h := hero(t, g)
			// The same seed again, so the same chunks with the same chest load, with the hero standing back from it.
			g.runs--
			spec.Pos = box.Sub(sim.Vec{X: wx - h.Pos.X, Y: wy - h.Pos.Y})
			g.beginRun(spec, false)
			students()
			g.boardExpanded = true
			g.syncHUD()
			app.Advance(1500 * time.Millisecond)
			h = hero(t, g)
			nearest, best := sim.Vec{}, math.Inf(1)
			for i := range g.run.view.PickupCount() {
				if pk := g.run.view.PickupAt(i); pk.Kind == sim.PickupBox && pk.Pos.DistSq(h.Pos) < best {
					nearest, best = pk.Pos, pk.Pos.DistSq(h.Pos)
				}
			}
			if nearest != box {
				t.Fatalf("the arrow points to the chest at %+v, not the one at %+v", nearest, box)
			}
			shoot(t, app, g, dev, "arrow_board")
		})
	}
}

// smallUpright is a small Android phone held upright, 360 pt wide.
var smallUpright = device{"phone_small", 360, 640, core.IdiomPhone, core.Edges{Top: 24}}

// TestRenderPortraitPhoneMenus draws the menus on a phone held upright, the large one and a small one: the settings, the language menu and the leaderboard from the title, the pause menu over a run with a full build, and the countdown to the final boss with the HUD's power line; and on the small phone the run's HUD before the countdown, with the objective line.
func TestRenderPortraitPhoneMenus(t *testing.T) {
	for _, dev := range []device{upright, smallUpright} {
		t.Run(dev.name, func(t *testing.T) {
			app, g := startGame(t, dev, nsgotest.TextEngine(nsgotest.PlatformTextEngine()))
			app.Advance(700 * time.Millisecond)
			g.openSettings()
			app.Advance(stepTime)
			shoot(t, app, g, dev, "settings")
			g.openLanguages()
			app.Advance(stepTime)
			shoot(t, app, g, dev, "language")
			g.closeSettings()
			g.openBoard()
			app.Advance(stepTime)
			shoot(t, app, g, dev, "board")
			g.closeBoard()

			g.beginRun(midRunHero(g), false)
			app.Advance(time.Second)
			if dev == smallUpright {
				shoot(t, app, g, dev, "play")
			}
			g.setPaused(true)
			app.Advance(stepTime)
			shoot(t, app, g, dev, "pause_build")
			g.setPaused(false)

			length, hp := g.data.Run.LengthSeconds, g.data.Monsters[g.finalBoss()].HP
			shortenRun(t, g, g.data.Run.CountdownSeconds+40, hp)
			g.beginRun(midRunHero(g), false)
			app.Advance(46 * time.Second)
			shoot(t, app, g, dev, "countdown")
			shortenRun(t, g, length, hp)
		})
	}
}

// TestRenderResultEntrance renders the result card coming in on a desktop, a few frames of its entrance: the panel popping in with its title, the tiles and the build arriving as the score counts up, the score landing, and the record badge popping in with its shine.
func TestRenderResultEntrance(t *testing.T) {
	app, g := startGame(t, desktopDev, nsgotest.TextEngine(nsgotest.PlatformTextEngine()))
	g.startRun()
	app.Advance(2 * time.Second)
	playToTheEnd(t, app, g, overwhelm(g))
	g.run.resultSteps = 0
	at := 0
	// shoot draws a step on from where it is.
	for _, n := range []int{6, 24, 44, countEnd + 4, badgeAt + 12} {
		for ; at < n-1; at++ {
			app.Advance(stepTime)
		}
		shoot(t, app, g, desktopDev, fmt.Sprintf("result_entrance_%02d", n))
		at++
	}
}

// metaProfile gives the player of g a profile some runs in: starlight to spend, a few ranks bought with the head start among them, and the second character unlocked.
func metaProfile(g *orbitGame) {
	d := g.data
	g.prof.Starlight, g.prof.Lifetime = 260, 900
	g.prof.Upgrades = map[string]int{}
	for i, u := range d.Meta.Upgrades {
		g.prof.Upgrades[u.ID] = min(u.Ranks(), 1+i%3)
	}
	g.prof.Heroes = []string{d.Characters[1].Skin}
	g.fillShop()
}

// metaScreens shoots the shop, the loadout menu with the second character picked and the unlock dialog of the last character with too little starlight for it, then goes back to the title.
func metaScreens(t *testing.T, app *nsgotest.App, g *orbitGame, dev device) {
	t.Helper()
	g.openShop()
	app.Advance(stepTime)
	shoot(t, app, g, dev, "shop")
	g.closeShop()
	g.openChapters()
	g.chooseHero(g.data.Characters[1].Skin)
	app.Advance(700 * time.Millisecond)
	shoot(t, app, g, dev, "loadout")
	held := g.prof.Starlight
	g.prof.Starlight = 120
	g.fillTitleShop()
	g.askUnlock(g.data.Characters[len(g.data.Characters)-1].Skin)
	app.Advance(stepTime)
	shoot(t, app, g, dev, "unlock")
	g.closeConfirm()
	g.prof.Starlight = held
	g.fillTitleShop()
	g.closeChapters()
	app.Advance(stepTime)
}
