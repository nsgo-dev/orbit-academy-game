package view

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/l10n"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// shortenRun makes the game's runs end after seconds with a final boss of hp health, so a test meets and beats it quickly.
func shortenRun(t *testing.T, g *orbitGame, seconds, hp float64) {
	t.Helper()
	g.data.Run.LengthSeconds = seconds
	g.data.Monsters[g.finalBoss()].HP = hp
	if err := g.data.Validate(); err != nil {
		t.Fatal(err)
	}
}

// finalBossInView plays until the final boss stands in the camera's view, and returns it.
func finalBossInView(t *testing.T, app *nsgotest.App, g *orbitGame) sim.MonsterState {
	t.Helper()
	for range 60 * 40 {
		app.Advance(stepTime)
		view := g.cam.rect(g.viewSize())
		for i := range g.run.view.MonsterCount() {
			if m := g.run.view.MonsterAt(i); m.Kind == g.finalBoss() && contains(view, m.Pos.X, m.Pos.Y, -60) {
				return m
			}
		}
		if g.screen != screenPlay {
			t.Fatal("the run ended before the final boss came into view")
		}
	}
	t.Fatal("the final boss never came into view")
	return sim.MonsterState{}
}

// playToVictory plays until the final boss falls.
func playToVictory(t *testing.T, app *nsgotest.App, g *orbitGame) {
	t.Helper()
	for range 60 * 60 {
		if g.run.world.Won() {
			return
		}
		if g.screen != screenPlay || g.run.world.Over() {
			t.Fatal("the run ended before the final boss fell")
		}
		app.Advance(stepTime)
	}
	t.Fatal("the final boss did not fall in a minute")
}

// TestVictoryEndsTheRunCleared meets the final boss at the run's end, beats it and checks the victory: the boss banner, the timer's progress full, the victory banner, a result that says the run was cleared at the time the boss fell, and a best run saved as a clear that the title shows.
func TestVictoryEndsTheRunCleared(t *testing.T) {
	app, g := startGame(t, desktopDev)
	shortenRun(t, g, 4, 30)
	g.beginRun(midRunHero(g), false)
	app.Advance(2 * time.Second)
	if n := nodeByID(canvasNodes(t, app), "run"); n == nil || n.Role != core.RoleProgressBar || n.Value <= 0 || n.Value >= n.Max {
		t.Fatalf("the run's progress halfway is %+v", n)
	}
	finalBossInView(t, app, g)
	want := g.ui.t("banner.final", l10n.Param("name", g.ui.monsterName(g.data, g.finalBoss())))
	if g.banner != want {
		t.Errorf("the boss banner reads %q, want %q", g.banner, want)
	}
	if n := nodeByID(canvasNodes(t, app), "run"); n == nil || n.Value != n.Max {
		t.Errorf("the run's progress once the final boss is out is %+v", n)
	}
	playToVictory(t, app, g)
	app.Advance(stepTime)
	if n := nodeByID(canvasNodes(t, app), "banner-victory"); n == nil || n.Label != g.ui.t("banner.victory") {
		t.Errorf("the victory banner is %+v", n)
	}
	for range victoryPause + 10 {
		if g.screen == screenResult {
			break
		}
		app.Advance(stepTime)
	}
	if g.screen != screenResult {
		t.Fatal("no result after the victory")
	}
	settleResult(app)
	res := g.run.result
	h := hero(t, g)
	if !res.Cleared || res.Ticks != g.run.wonAt-h.SpawnTick || !h.Alive {
		t.Fatalf("the result %+v does not record a clear at tick %d", res, g.run.wonAt)
	}
	if got := label(g.ui.result, "result_title").Text; got != g.ui.t("result.cleared") {
		t.Errorf("the result's title is %q", got)
	}
	if got, want := label(g.ui.result, "result_time").Text, g.ui.t("result.clearTime", l10n.Param("time", formatClock(float64(res.Ticks)/stepRate))); got != want {
		t.Errorf("the result's time is %q, want %q", got, want)
	}
	_, g2 := startGame(t, desktopDev, nsgotest.Storage(keep(app)))
	if got, want := label(g2.ui.title, "best").Text, g2.ui.t("title.bestCleared", l10n.Param("score", g2.ui.num(res.Points)), l10n.Param("time", formatClock(float64(res.Ticks)/stepRate))); got != want {
		t.Errorf("the title shows %q, want %q", got, want)
	}

	// A defeat afterwards says so, and does not take the clear's place as the best.
	def := sim.DefaultData()
	shortenRun(t, g, def.Run.LengthSeconds, def.Monsters[def.FinalBoss(0)].HP)
	g.startRun()
	app.Advance(2 * time.Second)
	playToTheEnd(t, app, g, overwhelm(g))
	if got := label(g.ui.result, "result_title").Text; got != g.ui.t("result.title") {
		t.Errorf("a defeat's title is %q", got)
	}
	if want := g.ui.t("result.bestCleared", l10n.Param("score", g.ui.num(g.prof.Best[0].Points))); !g.prof.Best[0].Cleared || label(g.ui.result, "result_best").Text != want {
		t.Errorf("the clear is not kept as the best: %+v, the result reads %q, want %q", g.prof.Best, label(g.ui.result, "result_best").Text, want)
	}
}

// TestBestRunsRankClearsFirst checks the best runs' order: any clear before any fall, then the higher score, a faster clear before a slower one of the same score, a longer fall before a shorter one.
func TestBestRunsRankClearsFirst(t *testing.T) {
	var p profile
	p.record(score{Ticks: 70000, Kills: 900, Tier: 5, Points: 36000})
	p.record(score{Ticks: 56000, Kills: 500, Cleared: true, Points: 9000})
	p.record(score{Ticks: 55000, Kills: 400, Cleared: true, Points: 9000})
	p.record(score{Ticks: 57000, Kills: 400, Cleared: true, Tier: 2, Points: 18000})
	p.record(score{Ticks: 30000, Kills: 300, Points: 5000})
	want := []int64{57000, 55000, 56000, 70000, 30000}
	for i, s := range p.Best {
		if s.Ticks != want[i] {
			t.Fatalf("best runs %+v, want ticks in the order %v", p.Best, want)
		}
	}
}
