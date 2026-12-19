package view

import (
	"math"
	"os"
	"runtime"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// ultrawide is a 3440x1440 desktop monitor, the widest view the ground has to tile.
var ultrawide = device{"ultrawide", 3440, 1440, core.IdiomDesktop, core.Edges{}}

// soakRadius is how far from the origin a soaking hero walks round it: out in the courtyard's second tier, where the decorations and landmarks are dense and the monsters busy.
const soakRadius = 3000

// soakHero is a hero strong enough to hold a busy fight for minutes, standing soakRadius from the origin.
func soakHero(g *orbitGame) sim.PlayerSpec {
	spec := sim.HumanSpec(g.ui.t("you"))
	spec.Pos = sim.Vec{X: soakRadius}
	spec.Weapons = []sim.WeaponState{
		{Kind: sim.WeaponStar, Level: 6},
		{Kind: sim.WeaponBubble, Level: 5},
		{Kind: sim.WeaponYoyo, Level: 5},
		{Kind: sim.WeaponZap, Level: 4},
		{Kind: sim.WeaponLolly, Level: 4},
	}
	return spec
}

// soakWalk returns the direction, a unit vector, a soaking hero at pos walks in t seconds into the soak: round the origin at distance edge, weaving in and out every 16 seconds, so the view keeps meeting chunks it has not met for a while.
func soakWalk(edge float64, pos sim.Vec, t float64) (float64, float64) {
	r := max(math.Hypot(pos.X, pos.Y), 1)
	ux, uy := pos.X/r, pos.Y/r
	target := edge + 450*math.Sin(t*2*math.Pi/16)
	out := min(max((target-r)/150, -1.5), 1.5)
	dx, dy := -uy+ux*out, ux+uy*out
	l := math.Hypot(dx, dy)
	return dx / l, dy / l
}

// liveHeap returns the live heap after a full collection.
func liveHeap() uint64 {
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return ms.HeapAlloc
}

// Budgets of a busy fight's frame, with headroom over what the game draws and keeps.
const (
	// opsBudget is how many drawing operations a frame of a busy fight may record. A soak's frames record about 1900 on average and 3600 at most; maxParticles particles alone take about 3600 (TestParticlesDrawTheSamePixels), so a frame at the particle cap over a busy fight stays well under this.
	opsBudget = 9000
	// heapGrowthBudget is how much the live heap's floor may rise between the first and the last minute of a soak.
	heapGrowthBudget = 6 << 20
)

// TestBusyFightStaysWithinBudget plays a busy fight on an ultrawide monitor for SOAK_MINUTES of play (2 by default), walking the hero round the origin and in and out, and checks that every frame records fewer than opsBudget drawing operations and that the live heap stays flat. It logs the worst frame time, which is wall-clock time and so not asserted.
func TestBusyFightStaysWithinBudget(t *testing.T) {
	if testing.Short() {
		t.Skip("a soak of minutes")
	}
	minutes := 2.0
	if s := os.Getenv("SOAK_MINUTES"); s != "" {
		m, err := strconv.ParseFloat(s, 64)
		if err != nil {
			t.Fatal(err)
		}
		minutes = m
	}
	app, g := startGame(t, ultrawide)
	g.beginRun(soakHero(g), false)
	canvas := app.Find("game-canvas")
	const warmUp = 60 * stepRate
	frames := int(minutes * 60 * stepRate)
	var (
		ops, opsMax, particlesMax, runs int
		worst                           time.Duration
		times                           []time.Duration
		floors                          []uint64
		floor                           uint64 = math.MaxUint64
	)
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
	for f := range frames {
		h, _ := g.run.view.Player(g.run.human)
		dx, dy := soakWalk(soakRadius, h.Pos, float64(f)/stepRate)
		hold("right", dx > 0.38)
		hold("left", dx < -0.38)
		hold("down", dy > 0.38)
		hold("up", dy < -0.38)
		start := time.Now()
		app.Advance(stepTime)
		took := time.Since(start)
		if g.screen != screenPlay || g.run.overTicks > 0 {
			runs++
			g.beginRun(soakHero(g), false)
			continue
		}
		if f < warmUp {
			continue
		}
		n := len(canvas.Drawing.Ops)
		ops += n
		opsMax = max(opsMax, n)
		particlesMax = max(particlesMax, len(g.fx.particles))
		times = append(times, took)
		worst = max(worst, took)
		if (f-warmUp)%(5*stepRate) == 0 {
			floor = min(floor, liveHeap())
		}
		if (f-warmUp+1)%(60*stepRate) == 0 {
			floors = append(floors, floor)
			floor = math.MaxUint64
		}
	}
	for k := range held {
		hold(k, false)
	}
	measured := len(times)
	if measured == 0 {
		t.Fatal("no frame was measured after the warm-up")
	}
	slices.Sort(times)
	t.Logf("%d frames after a %d s warm-up (%d restarts): ops/frame mean %d, max %d; particles max %d", measured, warmUp/stepRate, runs, ops/measured, opsMax, particlesMax)
	t.Logf("frame time p50 %v, p99 %v, worst %v", times[measured/2], times[measured*99/100], worst)
	for i, fl := range floors {
		t.Logf("live heap floor in minute %d after the warm-up: %.1f MiB", i+1, float64(fl)/(1<<20))
	}
	if opsMax > opsBudget {
		t.Errorf("a frame recorded %d drawing operations, over the budget of %d", opsMax, opsBudget)
	}
	if len(floors) >= 2 {
		if grew := int64(floors[len(floors)-1]) - int64(floors[0]); grew > heapGrowthBudget {
			t.Errorf("the live heap's floor grew %.1f MiB from the first minute to the last", float64(grew)/(1<<20))
		}
	}
}

// BenchmarkBusyFightFrame measures one frame of a busy fight on a desktop window: a fixed step of the world and the drawing of the frame. Run it with -benchmem; its allocations include NSGo's own per frame.
func BenchmarkBusyFightFrame(b *testing.B) {
	app, g := startGame(b, desktopDev)
	begin := func() {
		// The busy fight of TestRenderScreens: a hero holding their ground while the swarm closes in.
		spec := sim.HumanSpec(g.ui.t("you"))
		spec.Weapons = []sim.WeaponState{{Kind: sim.WeaponStar, Level: 3}, {Kind: sim.WeaponBubble, Level: 3}}
		g.beginRun(spec, false)
		for range 200 {
			app.Advance(time.Second)
			if g.screen != screenPlay || g.run.overTicks > 0 {
				break
			}
			if monstersInView(g) >= busyFight {
				return
			}
		}
		b.Fatal("the fight did not get busy")
	}
	begin()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		app.Advance(stepTime)
		if g.screen != screenPlay || g.run.overTicks > 0 {
			b.StopTimer()
			begin()
			b.StartTimer()
		}
	}
}
