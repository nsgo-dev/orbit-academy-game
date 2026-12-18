package view

import (
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// canvasNode returns the canvas node with id the game drew last, if any.
func canvasNode(app *nsgotest.App, id string) (core.CanvasNode, bool) {
	c := app.Find("game-canvas")
	if c.Drawing == nil {
		return core.CanvasNode{}, false
	}
	for _, n := range c.Drawing.Nodes {
		if n.ID == id {
			return n, true
		}
	}
	return core.CanvasNode{}, false
}

// nextRunLandmark returns the landmark of kind nearest to the origin in the world the game's next run will have: the landmarks follow from the seed alone.
func nextRunLandmark(t *testing.T, g *orbitGame, kind sim.LandmarkKind) sim.LandmarkState {
	t.Helper()
	w := sim.MustNew(sim.Config{Seed: g.seed + g.runs*0x9e3779b97f4a7c15, Data: g.data})
	var best sim.LandmarkState
	bestD := math.Inf(1)
	for _, l := range w.View().LandmarksNear(sim.Vec{}, 6000, nil) {
		if d := l.Pos.Len(); l.Kind == kind && d < bestD {
			best, bestD = l, d
		}
	}
	if math.IsInf(bestD, 1) {
		t.Fatalf("no landmark of kind %d near the origin", kind)
	}
	return best
}

// hudText returns the text of the HUD label of the current device class named base ("objective"), and whether it shows.
func hudText(g *orbitGame, base string) (string, bool) {
	l := label(g.ui.hud, g.ui.hudID(base))
	if l == nil {
		return "", false
	}
	return l.Text, !l.Hidden
}

// TestObjectiveLineAndArrow plays the start of a run on every device: before the first objective is given the line says when it comes; then it names the objective, the arrow tells screen readers its direction and distance, the radar marks the landmarks and the objective, and its hint shows.
func TestObjectiveLineAndArrow(t *testing.T) {
	for _, dev := range devices {
		t.Run(dev.name, func(t *testing.T) {
			app, g := startGame(t, dev)
			g.beginRun(midRunHero(g), false)
			app.Advance(2 * time.Second)
			if text, ok := hudText(g, "objective"); !ok || !strings.Contains(text, "下一个目标") {
				t.Fatalf("before the first objective the line reads %q", text)
			}
			first := g.data.Chapters[0].Objectives[0].At
			for g.run.view.Seconds() < first+1 {
				app.Advance(500 * time.Millisecond)
			}
			text, ok := hudText(g, "objective")
			if !ok || !strings.Contains(text, "激活星辉祭坛") || !strings.Contains(text, "1/") {
				t.Fatalf("the first objective reads %q", text)
			}
			n, ok := canvasNode(app, "objective-arrow")
			if !ok || !strings.Contains(n.Label, "方向") || !strings.Contains(n.Label, "距离") {
				t.Fatalf("the objective arrow tells screen readers %q", n.Label)
			}
			if f, shown := hudText(g, "final"); shown {
				t.Fatalf("the countdown shows %q at the start of the run", f)
			}
			o := g.run.view.Objective()
			h := hero(t, g)
			found := false
			for _, b := range g.blips {
				found = found || b.kind == blipObjective
			}
			if !o.HasTarget || !found && h.Pos.Dist(o.Target) <= minimapRange {
				t.Fatalf("objective %+v: the radar does not mark it", o)
			}
			hinted := false
			for range 12 * stepRate {
				hinted = hinted || showing(g) == hintObjective
				if hinted {
					break
				}
				app.Advance(stepTime)
			}
			if !hinted {
				t.Fatal("the objective's hint never showed")
			}
		})
	}
}

// TestCountdownSetsPowerBesideTheBoss checks the build-up to the final boss: from Run.CountdownSeconds before it, a line counts down to it and another sets the hero's power beside the recommended power, pink while the hero falls short; both go once it comes.
func TestCountdownSetsPowerBesideTheBoss(t *testing.T) {
	app, g := startGame(t, desktopDev)
	length := g.data.Run.CountdownSeconds + 30
	// The hero stands still all along: the linger's pressure and the timeline's bosses and elites, which would bring it down, are not what this checks.
	g.data.Hazards.Linger.StartSeconds = length
	g.data.Chapters[0].Timeline = nil
	shortenRun(t, g, length, g.data.Monsters[g.finalBoss()].HP)
	g.beginRun(midRunHero(g), false)
	app.Advance(25 * time.Second)
	if _, shown := hudText(g, "final"); shown {
		t.Fatal("the countdown shows before its time")
	}
	app.Advance(10 * time.Second)
	final, shown := hudText(g, "final")
	left := int(math.Ceil(length - g.run.view.Seconds()))
	if !shown || !strings.Contains(final, g.ui.monsterName(g.data, g.finalBoss())) || !strings.Contains(final, formatClock(float64(left))) {
		t.Fatalf("the countdown reads %q (shown %v), want the chapter's final boss and %s left", final, shown, formatClock(float64(left)))
	}
	power, shown := hudText(g, "power")
	h := hero(t, g)
	if !shown || !strings.Contains(power, "战力 "+strconv.Itoa(h.Power)) || !strings.Contains(power, strconv.Itoa(g.data.Run.RecommendedPower)) || !strings.Contains(power, "星辉 0/") {
		t.Fatalf("the power line reads %q for power %d", power, h.Power)
	}
	if l := label(g.ui.hud, g.ui.hudID("power")); l.Color != colorBossPink {
		t.Fatal("a hero below the recommended power and starlight is not warned in pink")
	}
	if showing(g) != hintFinal && !g.prof.Hints.has(hintFinal) {
		t.Fatal("the countdown's hint did not show")
	}
	for g.run.view.Tick() < g.run.view.RunTicks()+2 {
		if g.screen != screenPlay {
			t.Fatal("the run ended before the final boss came")
		}
		app.Advance(time.Second)
	}
	if _, shown := hudText(g, "final"); shown {
		t.Fatal("the countdown stays after the final boss came")
	}
}

// TestLandmarksInView checks that a star altar and a sealed vault coming into view show their hints and their radar marks, that a held altar's hold fills, and that lighting it pops the hero's starlight.
func TestLandmarksInView(t *testing.T) {
	app, g := startGame(t, desktopDev)
	altar := nextRunLandmark(t, g, sim.LandmarkAltar)
	spec := midRunHero(g)
	spec.Pos = altar.Pos.Add(sim.Vec{X: 40})
	g.beginRun(spec, false)
	app.Advance(time.Second)
	if !g.prof.Hints.has(hintAltar) && showing(g) != hintAltar && !queued(g, hintAltar) {
		t.Fatal("an altar in view showed no hint")
	}
	marked := false
	for _, b := range g.blips {
		marked = marked || b.kind == blipAltar && !b.rim
	}
	if !marked {
		t.Fatal("the radar does not mark the altar the hero stands in")
	}
	l, ok := g.run.world.LandmarkOf(altar.Key)
	if !ok || l.Phase != sim.LandmarkActive || l.Holder != g.run.human {
		t.Fatalf("the hero standing in the altar does not hold it: %+v", l)
	}
	lit := false
	for range 30 * stepRate {
		app.Advance(stepTime)
		for _, p := range g.fx.popups {
			lit = lit || strings.Contains(p.text, "星辉 ×1")
		}
		if lit {
			break
		}
	}
	if !lit {
		t.Fatal("lighting the altar popped no starlight")
	}
	vault := nextRunLandmark(t, g, sim.LandmarkVault)
	spec.Pos = vault.Pos.Add(sim.Vec{X: 320})
	g.beginRun(spec, false)
	app.Advance(time.Second)
	if !g.prof.Hints.has(hintVault) && showing(g) != hintVault && !queued(g, hintVault) {
		t.Fatal("a vault in view showed no hint")
	}
	n, ok := canvasNode(app, "minimap")
	if !ok || !strings.Contains(n.Label, "封印宝库") && !strings.Contains(n.Label, "星辉祭坛") {
		t.Fatalf("the radar's summary does not name the nearest landmark: %q", n.Label)
	}
}

// queued reports whether hint h waits in the toast queue.
func queued(g *orbitGame, h hint) bool {
	for _, t := range g.toasts.queue {
		if t.hint == h {
			return true
		}
	}
	return false
}

// guidanceShots renders the guidance on dev: the objective line and its arrow, a star altar being held through its wave, a sealed vault, and the countdown with the hero's power beside the recommended power.
func guidanceShots(t *testing.T, app *nsgotest.App, g *orbitGame, dev device) {
	t.Helper()
	// The run's own swarm and timeline, whatever the scenes before set up.
	ev, sp := g.data.Events, g.data.Spawning
	d := sim.DefaultData()
	g.data.Events, g.data.Spawning = d.Events, d.Spawning
	defer func() {
		g.data.Events, g.data.Spawning = ev, sp
		if err := g.data.Validate(); err != nil {
			t.Error(err)
		}
	}()
	if err := g.data.Validate(); err != nil {
		t.Fatal(err)
	}
	g.beginRun(midRunHero(g), false)
	for g.run.view.Seconds() < g.data.Chapters[0].Objectives[0].At+1 {
		app.Advance(500 * time.Millisecond)
	}
	shoot(t, app, g, dev, "objective")

	altar := nextRunLandmark(t, g, sim.LandmarkAltar)
	spec := midRunHero(g)
	spec.Pos = altar.Pos.Add(sim.Vec{X: 30, Y: 20})
	g.beginRun(spec, false)
	app.Advance(6 * time.Second)
	if l, ok := g.run.world.LandmarkOf(altar.Key); !ok || l.Phase != sim.LandmarkActive {
		t.Fatalf("the altar is not held for its render: %+v", l)
	}
	shoot(t, app, g, dev, "altar")

	vault := nextRunLandmark(t, g, sim.LandmarkVault)
	// Just outside its wake radius, so it stands sealed with its guard asleep.
	spec.Pos = vault.Pos.Add(sim.Vec{X: 280, Y: 40})
	g.beginRun(spec, false)
	app.Advance(1500 * time.Millisecond)
	shoot(t, app, g, dev, "vault")

	length, hp := g.data.Run.LengthSeconds, g.data.Monsters[g.finalBoss()].HP
	shortenRun(t, g, g.data.Run.CountdownSeconds+40, hp)
	g.beginRun(midRunHero(g), false)
	app.Advance(46 * time.Second)
	shoot(t, app, g, dev, "countdown")
	shortenRun(t, g, length, hp)
}
