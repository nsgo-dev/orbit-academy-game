package view

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/gameui"
	"github.com/nsgo-dev/nsgo-game/pkg/l10n"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// TestResultShowsKillerRankAndBuild lets a rival fell the hero and checks the result: the score counting up to the run's score, who felled the hero, the hero's place in the standings, the monsters and students defeated, and the build named tile by tile for screen readers.
func TestResultShowsKillerRankAndBuild(t *testing.T) {
	app, g := startGame(t, desktopDev)
	playFromTitle(app)
	app.Advance(2 * time.Second)
	playToTheEnd(t, app, g, overwhelm(g))
	res, h := g.run.result, g.run.hero
	final := g.ui.t("result.score", l10n.Param("score", g.ui.num(res.Points)))
	if res.Points <= 0 {
		t.Fatalf("the run scored %d", res.Points)
	}
	if got := label(g.ui.result, "result_score").Text; got == final {
		t.Errorf("the score shows %q at once, without counting up", got)
	}
	settleResult(app)
	if got := label(g.ui.result, "result_score").Text; got != final {
		t.Errorf("the score shows %q after counting up, want %q", got, final)
	}
	if h.KilledBy.Kind != sim.RefPlayer || h.KilledBy.Name != "kane" || h.KilledBy.Skin != "cat" {
		t.Fatalf("the hero was felled by %+v, want the rival", h.KilledBy)
	}
	if got, want := label(g.ui.result, "result_killer").Text, g.ui.t("result.killer", l10n.Param("name", "凯恩")); got != want {
		t.Errorf("the killer reads %q, want %q", got, want)
	}
	if h.Rank < 1 || h.Rank > h.RankOf || h.RankOf < 2 {
		t.Fatalf("the hero finished #%d of %d", h.Rank, h.RankOf)
	}
	if got, want := label(g.ui.result, "result_rank").Text, g.ui.t("result.rank", l10n.Param("rank", h.Rank), l10n.Param("of", h.RankOf)); got != want {
		t.Errorf("the rank reads %q, want %q", got, want)
	}
	if got, want := label(g.ui.result, "result_kills").Text, g.ui.t("result.kills", l10n.Param("kills", h.Kills)); got != want {
		t.Errorf("the kills read %q, want %q", got, want)
	}
	if got, want := label(g.ui.result, "result_knockouts").Text, g.ui.t("result.knockouts", l10n.Param("knockouts", h.Knockouts)); got != want {
		t.Errorf("the knockouts read %q, want %q", got, want)
	}
	nodes := canvasNodes(t, app)
	if nodeByID(nodes, "result_killer") == nil {
		t.Error("the killer is not named for screen readers")
	}
	for i, wp := range h.WeaponList() {
		want := g.ui.t("hud.weapon", l10n.Param("weapon", g.ui.weaponName(g.data, wp.Kind)), l10n.Param("level", wp.Level))
		if n := nodeByID(nodes, fmt.Sprintf("result_build-%d", i)); n == nil || n.Label != want {
			t.Errorf("build tile %d is %+v, want %q", i, n, want)
		}
	}
}

// sigilFall starts a mid-run hero standing still under sigils strong enough to fell it at the first burst past its spawn protection, and plays until the result shows.
func sigilFall(t *testing.T, app *nsgotest.App, g *orbitGame) {
	t.Helper()
	hz := &g.data.Hazards
	hz.Sigils.StartSeconds, hz.Sigils.Damage = 2, 1e6
	hz.Sigils.Curve = []sim.SigilStep{{At: 2, Interval: 2, Count: 1}}
	hz.Linger.StartSeconds = g.data.Run.LengthSeconds
	g.data.Chapters[0].Timeline = nil
	if err := g.data.Validate(); err != nil {
		t.Fatal(err)
	}
	g.beginRun(midRunHero(g), false)
	for range 20 * stepRate {
		if g.screen == screenResult {
			return
		}
		app.Advance(stepTime)
	}
	t.Fatal("the sigils did not fell the hero")
}

// TestResultNamesTheSigil lets a sigil fell the hero and checks that the result names it, with its picture, and gives the tip for it.
func TestResultNamesTheSigil(t *testing.T) {
	app, g := startGame(t, desktopDev)
	sigilFall(t, app, g)
	settleResult(app)
	if k := g.run.hero.KilledBy; k.Kind != sim.RefSigil {
		t.Fatalf("the hero was felled by %+v, want a sigil", k)
	}
	if got, want := label(g.ui.result, "result_killer").Text, g.ui.t("result.killer", l10n.Param("name", g.ui.t("hazard.sigil"))); got != want || !strings.Contains(got, "星印") {
		t.Errorf("the killer reads %q, want %q", got, want)
	}
	if got, want := label(g.ui.result, "result_tip").Text, g.ui.t("result.tip.sigil"); got != want {
		t.Errorf("the tip reads %q, want %q", got, want)
	}
	if row, _ := g.ui.result.Widget("result_killer_row").(*gameui.HBox); row == nil || row.Hidden {
		t.Error("the killer row is hidden")
	}
}

// TestResultWithReducedMotionShowsItsNumbersAtOnce checks that with reduced motion the result's numbers do not count up.
func TestResultWithReducedMotionShowsItsNumbersAtOnce(t *testing.T) {
	app, g := startGame(t, desktopDev)
	on := true
	g.prof.ReduceMotion = &on
	playFromTitle(app)
	app.Advance(2 * time.Second)
	playToTheEnd(t, app, g, overwhelm(g))
	if got, want := label(g.ui.result, "result_score").Text, g.ui.t("result.score", l10n.Param("score", g.ui.num(g.run.result.Points))); got != want {
		t.Errorf("with reduced motion the score shows %q, want %q at once", got, want)
	}
}

// TestPauseShowsTheBuild pauses a hero with several weapons, boosts and passive items and checks the pause menu names each, weapons first, then the boosts and the passive items in their order.
func TestPauseShowsTheBuild(t *testing.T) {
	for _, dev := range devices {
		t.Run(dev.name, func(t *testing.T) {
			app, g := startGame(t, dev)
			g.beginRun(midRunHero(g), false)
			app.Advance(time.Second)
			g.setPaused(true)
			h := hero(t, g)
			var want []string
			for _, wp := range h.WeaponList() {
				want = append(want, g.ui.t("hud.weapon", l10n.Param("weapon", g.ui.weaponName(g.data, wp.Kind)), l10n.Param("level", wp.Level)))
			}
			for b := sim.BoostKind(0); b < sim.NumBoostKinds; b++ {
				if h.Boosts[b] > 0 {
					want = append(want, g.boostText(b, h.Boosts[b]))
				}
			}
			for p := sim.PassiveKind(0); p < sim.NumPassiveKinds; p++ {
				if h.Passives[p] > 0 {
					want = append(want, g.passiveText(p, h.Passives[p]))
				}
			}
			if len(want) != 12 {
				t.Fatalf("the hero holds %d things, want 4 weapons, 4 boosts and 4 passive items", len(want))
			}
			nodes := canvasNodes(t, app)
			for i, w := range want {
				if n := nodeByID(nodes, fmt.Sprintf("pause_build-%d", i)); n == nil || n.Label != w {
					t.Errorf("build tile %d is %+v, want %q", i, n, w)
				}
			}
			if nodeByID(nodes, fmt.Sprintf("pause_build-%d", len(want))) != nil {
				t.Error("the pause menu shows more than the hero holds")
			}
		})
	}
}
