package view

import (
	"reflect"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/l10n"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// quietTimeline makes the runs g begins quiet (no swarm, no local spawns) with only timeline's events and warnings warn seconds ahead, and restores the data when the test ends.
func quietTimeline(t *testing.T, g *orbitGame, warn float64, timeline ...sim.TimedEvent) {
	t.Helper()
	ev, sp, tl := g.data.Events, g.data.Spawning, g.data.Chapters[0].Timeline
	t.Cleanup(func() {
		g.data.Events, g.data.Spawning, g.data.Chapters[0].Timeline = ev, sp, tl
		if err := g.data.Validate(); err != nil {
			t.Error(err)
		}
	})
	g.data.Spawning.CapStart, g.data.Spawning.CapMax, g.data.Spawning.Local.Cap = 0, 0, 0
	g.data.Events.WarnSeconds = warn
	g.data.Chapters[0].Timeline = timeline
	if err := g.data.Validate(); err != nil {
		t.Fatal(err)
	}
}

// weakHero is a hero with one level-1 star, so an elite lives long enough to be drawn.
func weakHero(g *orbitGame) sim.PlayerSpec {
	spec := sim.HumanSpec(g.ui.t("you"))
	spec.Weapons = []sim.WeaponState{{Kind: sim.WeaponStar, Level: 1}}
	return spec
}

// walker holds the arrow keys that walk the hero toward a point.
type walker struct {
	app  *nsgotest.App
	held map[string]bool
}

func newWalker(t *testing.T, app *nsgotest.App) *walker {
	w := &walker{app: app, held: map[string]bool{}}
	t.Cleanup(w.stop)
	return w
}

func (w *walker) hold(key string, on bool) {
	if w.held[key] != on {
		if on {
			w.app.KeyDown(key)
		} else {
			w.app.KeyUp(key)
		}
		w.held[key] = on
	}
}

// toward holds the keys that walk from the hero at from toward to, or none once within 8 units on an axis.
func (w *walker) toward(from, to sim.Vec) {
	d := to.Sub(from)
	w.hold("right", d.X > 8)
	w.hold("left", d.X < -8)
	w.hold("down", d.Y > 8)
	w.hold("up", d.Y < -8)
}

func (w *walker) stop() {
	for _, k := range []string{"right", "left", "down", "up"} {
		w.hold(k, false)
	}
}

// eliteOf returns the first elite in the world.
func eliteOf(g *orbitGame) (sim.MonsterState, bool) {
	for i := range g.run.view.MonsterCount() {
		if m := g.run.view.MonsterAt(i); m.Elite {
			return m, true
		}
	}
	return sim.MonsterState{}, false
}

// eventShots renders the run's peaks on a quiet field: an elite golem in its gold rim, the same golem winding up a charge with its lane drawn, then in another run a boss's warning as it begins (its banner, the glow along the edges and the arrow to where it will appear) and the warning's rune on the ground once the hero has walked up to it.
func eventShots(t *testing.T, app *nsgotest.App, g *orbitGame, dev device) {
	t.Helper()
	quietTimeline(t, g, 3, sim.TimedEvent{At: 0.5, Kind: sim.EventElite, Monster: "shroom", Count: 1})
	g.beginRun(weakHero(g), false)
	walk := newWalker(t, app)
	view := func() sim.Rect { return g.cam.rect(g.viewSize()) }

	// The elite comes in from outside the camera; meet it halfway and stand once it is inside the view, still out of its charge's reach.
	var shotElite, shotLane bool
	for range 60 * 20 {
		app.Advance(stepTime)
		m, ok := eliteOf(g)
		if !ok {
			continue
		}
		h := hero(t, g)
		if !shotElite {
			if contains(view(), m.Pos.X, m.Pos.Y, -40) {
				walk.stop()
				if m.Mode == sim.ModeWalk {
					app.Advance(stepTime)
					shoot(t, app, g, dev, "elite")
					shotElite = true
				}
			} else {
				walk.toward(h.Pos, m.Pos)
			}
			continue
		}
		// Drawn once most of the wind-up has run, its lane mostly filled.
		total := int(g.data.Monsters[m.Kind].Windup * float64(g.data.World.TickRate))
		if m.Mode == sim.ModeWindup && m.ModeTicks <= total*2/5 {
			shoot(t, app, g, dev, "lane")
			shotLane = true
			break
		}
	}
	if !shotElite || !shotLane {
		t.Fatalf("drew the elite %v and its lane %v", shotElite, shotLane)
	}

	// A boss's warning, half a second in, in a run of its own so the elite is not about; it is long here, so the hero can walk up to its rune before the boss comes.
	walk.stop()
	quietTimeline(t, g, 8, sim.TimedEvent{At: 9, Kind: sim.EventBoss, Monster: "bigblob"})
	g.beginRun(weakHero(g), false)
	app.Advance(1500 * time.Millisecond)
	if g.run.view.WarningCount() == 0 {
		t.Fatal("no boss warning")
	}
	shoot(t, app, g, dev, "warning")

	// Walk up to the rune where the boss will appear.
	wn := g.run.view.WarningAt(0)
	r := g.data.Monsters[wn.Monster].Radius * runeScale
	for range 60 * 20 {
		if contains(view(), wn.Pos.X, wn.Pos.Y, -r) {
			break
		}
		walk.toward(hero(t, g).Pos, wn.Pos)
		app.Advance(stepTime)
	}
	walk.stop()
	if !contains(view(), wn.Pos.X, wn.Pos.Y, -r) {
		t.Fatal("the hero never reached the rune")
	}
	// The warning's banner showed for its first 3 s; show it again so the render has both.
	g.bannerUntil = g.playClock.Seconds() + bannerTime/2
	app.Advance(stepTime)
	shoot(t, app, g, dev, "rune")
}

// TestBossWarningComesBeforeTheBoss checks that a boss's warning names it in the boss banner and lists the spot it will appear on, which the arrow points to while it is off screen, and that the boss arrives there with its own banner.
func TestBossWarningComesBeforeTheBoss(t *testing.T) {
	app, g := startGame(t, desktopDev)
	quietTimeline(t, g, 3, sim.TimedEvent{At: 4, Kind: sim.EventBoss, Monster: "phantom"})
	g.beginRun(weakHero(g), false)
	app.Advance(1500 * time.Millisecond)
	if g.run.view.WarningCount() != 1 {
		t.Fatalf("%d warnings 0.5 s after the warning's time", g.run.view.WarningCount())
	}
	phantom, _ := g.data.MonsterKindByID("phantom")
	name := g.ui.monsterName(g.data, phantom)
	if want := g.ui.t("banner.warning", l10n.Param("name", name)); g.banner != want {
		t.Errorf("the banner reads %q, want %q", g.banner, want)
	}
	wn := g.run.view.WarningAt(0)
	if contains(g.cam.rect(g.viewSize()), wn.Pos.X, wn.Pos.Y, 0) {
		t.Fatalf("the boss is to arrive at %v, inside the view", wn.Pos)
	}
	arrows := &core.Drawing{}
	g.drawBossArrows(arrows, g.projection(g.viewSize(), 1), core.Edges{})
	if len(arrows.Ops) == 0 {
		t.Error("no arrow points to the boss on its way")
	}
	app.Advance(3 * time.Second)
	if g.run.view.WarningCount() != 0 || g.banner != name {
		t.Fatalf("after the warning: %d warnings, banner %q, want none and %q", g.run.view.WarningCount(), g.banner, name)
	}
	for i := range g.run.view.MonsterCount() {
		if m := g.run.view.MonsterAt(i); m.Kind == phantom && m.Boss {
			return
		}
	}
	t.Fatal("the boss did not arrive")
}

// TestWarningGlowHoldsStillWithReducedMotion checks that the boss warning's glow along the edges beats with motion on and holds still with reduced motion, as the rune does.
func TestWarningGlowHoldsStillWithReducedMotion(t *testing.T) {
	app, g := startGame(t, phone)
	quietTimeline(t, g, 3, sim.TimedEvent{At: 4, Kind: sim.EventBoss, Monster: "bigblob"})
	g.beginRun(weakHero(g), false)
	app.Advance(2 * time.Second)
	if g.run.view.WarningCount() != 1 {
		t.Fatal("no warning")
	}
	p := g.projection(g.viewSize(), 1)
	draw := func(at time.Duration) *core.Drawing {
		g.playClock = at
		d := &core.Drawing{}
		g.drawWarningGlow(d, 844, 390)
		g.drawWarningRunes(d, p, 1)
		return d
	}
	a, b := draw(10*time.Second), draw(10*time.Second+300*time.Millisecond)
	if len(a.Ops) == 0 || reflect.DeepEqual(a.Ops, b.Ops) {
		t.Error("the warning glow does not beat")
	}
	on := true
	g.prof.ReduceMotion = &on
	a, b = draw(10*time.Second), draw(10*time.Second+300*time.Millisecond)
	if len(a.Ops) == 0 || !reflect.DeepEqual(a.Ops, b.Ops) {
		t.Error("with reduced motion the warning glow is missing or still moves")
	}
}
