package view

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/l10n"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// The storage keys save.StorageBackend keeps the profile slot under.
const (
	profileKey       = profilePrefix + ".slot." + profileSlot
	profileBackupKey = profilePrefix + ".bak." + profileSlot
	profileDamaged   = profilePrefix + ".damaged." + profileSlot
	unreadableKey    = profilePrefix + ".slot." + profileUnreadableSlot
)

func TestScoreBetter(t *testing.T) {
	for _, c := range []struct {
		name string
		a, b score
		want bool
	}{
		{"longer survival wins", score{Ticks: 200, Kills: 1}, score{Ticks: 100, Kills: 50}, true},
		{"shorter survival loses", score{Ticks: 100, Kills: 50}, score{Ticks: 200, Kills: 1}, false},
		{"a tie goes to more kills", score{Ticks: 100, Kills: 9}, score{Ticks: 100, Kills: 8}, true},
		{"fewer kills lose a tie", score{Ticks: 100, Kills: 8}, score{Ticks: 100, Kills: 9}, false},
		{"an equal run is not better", score{Ticks: 100, Kills: 8, Tier: 3}, score{Ticks: 100, Kills: 8}, false},
		{"a higher score beats a longer survival", score{Ticks: 100, Points: 50}, score{Ticks: 200, Points: 40}, true},
		{"a clear beats a higher-scoring fall", score{Ticks: 100, Points: 50, Cleared: true}, score{Ticks: 200, Points: 90}, true},
		{"knockouts count in a tie", score{Ticks: 100, Kills: 5, Knockouts: 4}, score{Ticks: 100, Kills: 8}, true},
	} {
		if got := c.a.better(c.b); got != c.want {
			t.Errorf("%s: %+v better than %+v = %v, want %v", c.name, c.a, c.b, got, c.want)
		}
	}
}

// TestRecordKeepsTheTopFive records seven runs and checks that the five best stay, best first, survival before kills, and that record reports only a new best.
func TestRecordKeepsTheTopFive(t *testing.T) {
	var p profile
	runs := []struct {
		s       score
		newBest bool
	}{
		{score{Ticks: 300, Kills: 4}, true},
		{score{Ticks: 100, Kills: 1}, false},
		{score{Ticks: 300, Kills: 9}, true},  // same time, more kills
		{score{Ticks: 300, Kills: 9}, false}, // an equal run is no new best
		{score{Ticks: 500, Kills: 0}, true},
		{score{Ticks: 50, Kills: 99}, false},
		{score{Ticks: 200, Kills: 2}, false},
	}
	for i, r := range runs {
		if got := p.record(r.s); got != r.newBest {
			t.Errorf("run %d %+v: new best %v, want %v", i, r.s, got, r.newBest)
		}
	}
	want := []score{{Ticks: 500}, {Ticks: 300, Kills: 9}, {Ticks: 300, Kills: 9}, {Ticks: 300, Kills: 4}, {Ticks: 200, Kills: 2}}
	if !slices.Equal(p.Best, want) {
		t.Errorf("best runs %+v, want %+v", p.Best, want)
	}
	// A run worse than all five does not get in.
	if p.record(score{Ticks: 10}) || len(p.Best) != maxBest || p.Best[maxBest-1] != want[maxBest-1] {
		t.Errorf("a run worse than the five best changed them: %+v", p.Best)
	}
}

// TestFutureProfileIsNeverOverwritten starts on a profile a newer version of the game wrote: the game plays with defaults, and neither the settings changed nor a finished run write over it, nor is that run called a new record.
func TestFutureProfileIsNeverOverwritten(t *testing.T) {
	future := `{"version":99,"data":{"runs":42,"soundOff":true,"best":[{"ticks":99999,"kills":7}],"newField":"kept"}}`
	app, g := startGame(t, desktopDev, nsgotest.Storage(map[string]string{profileKey: future}))
	if !g.store.readOnly {
		t.Fatal("the store is not read-only for a future profile")
	}
	if g.prof.Runs != 0 || g.prof.Music != fullVolume || g.prof.Sound != fullVolume || len(g.prof.Best) != 0 {
		t.Fatalf("the game did not start with defaults: %+v", g.prof)
	}
	tap(t, app, g.ui.title, "title_settings")
	slide(t, app, g.ui.settings, "sound", 0)
	tap(t, app, g.ui.settings, "motion")
	tap(t, app, g.ui.settings, "settings_back")
	if g.prof.Sound != 0 {
		t.Fatal("the sound slider does not work for the session")
	}
	playFromTitle(app)
	app.Advance(2 * time.Second)
	playToTheEnd(t, app, g, overwhelm(g))
	if g.run.newBest {
		t.Error("an unsaved run is called a new record")
	}
	if got, want := label(g.ui.result, "result_best").Text, g.ui.t("result.bestPlain", l10n.Param("score", g.ui.num(g.run.result.Points))); got != want {
		t.Errorf("the result reads %q, not the plain best %q", got, want)
	}
	kept := keep(app)
	if kept[profileKey] != future {
		t.Errorf("the future profile was overwritten with %q", kept[profileKey])
	}
	for _, k := range []string{profileBackupKey, profileDamaged, unreadableKey} {
		if v, ok := kept[k]; ok {
			t.Errorf("the session wrote %s = %q", k, v)
		}
	}
}

// TestUnreadableProfileIsSetAsideAndStartsAfresh starts on profiles that cannot be read, one that is not JSON and one whose data has the wrong types: each is copied aside before a fresh profile is saved over it, and the fresh one then saves and loads as usual.
func TestUnreadableProfileIsSetAsideAndStartsAfresh(t *testing.T) {
	for name, raw := range map[string]string{
		"garbage":    `{not json`,
		"wrong type": `{"version":1,"data":{"runs":"many"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			app, g := startGame(t, phone, nsgotest.Storage(map[string]string{profileKey: raw}))
			if g.store.readOnly {
				t.Fatal("an unreadable profile made the store read-only")
			}
			if kept := keep(app); kept[unreadableKey] != raw {
				t.Fatalf("the unreadable profile was not set aside: %q", kept[unreadableKey])
			}
			tap(t, app, g.ui.title, "title_settings")
			slide(t, app, g.ui.settings, "music", 0)
			tap(t, app, g.ui.settings, "settings_back")
			kept := keep(app)
			if kept[unreadableKey] != raw {
				t.Errorf("saving the fresh profile lost the copy set aside: %q", kept[unreadableKey])
			}
			_, g2 := startGame(t, phone, nsgotest.Storage(kept))
			if g2.store.readOnly || g2.prof.Music != 0 {
				t.Fatalf("the fresh profile did not save: read-only %v, %+v", g2.store.readOnly, g2.prof)
			}
		})
	}
}

// TestProfileMigratesFromVersion1 starts on a profile version 1 wrote, before runs had a score: its settings and runs carry over, every best run is scored from its survival time and furthest tier, the runs are put in the order scores give (a clear still first), the sound switch it had then becomes both volumes at 0 (see TestVersionTwoProfileMigrates), and the next save writes the current version.
func TestProfileMigratesFromVersion1(t *testing.T) {
	v1 := `{"version":1,"data":{"soundOff":true,"runs":12,"best":[` +
		`{"ticks":55320,"kills":310,"tier":1,"weapon":"star","level":8,"cleared":true},` +
		`{"ticks":36000,"kills":120,"tier":1,"weapon":"bubble","level":5},` +
		`{"ticks":30000,"kills":95,"tier":4,"weapon":"zap","level":6},` +
		`{"ticks":-5,"kills":1,"tier":0,"weapon":"star","level":1}]}}`
	app, g := startGame(t, desktopDev, nsgotest.Storage(map[string]string{profileKey: v1}))
	if g.store.readOnly {
		t.Fatal("a version 1 profile made the store read-only")
	}
	if g.prof.Music != 0 || g.prof.Sound != 0 || g.prof.Runs != 12 {
		t.Fatalf("the settings did not carry over: %+v", g.prof)
	}
	d := sim.DefaultData()
	want := []score{
		{Ticks: 55320, Kills: 310, Tier: 1, Weapon: "star", Level: 8, Cleared: true, Points: d.RunScore(0, 55320, 1)},
		{Ticks: 30000, Kills: 95, Tier: 4, Weapon: "zap", Level: 6, Points: d.RunScore(0, 30000, 4)},
		{Ticks: 36000, Kills: 120, Tier: 1, Weapon: "bubble", Level: 5, Points: d.RunScore(0, 36000, 1)},
	}
	// Scored as version 2, the runs then move out of the best runs as version 4 sets the fifteen-minute runs aside.
	if !slices.Equal(g.prof.LegacyBest, want) || len(g.prof.Best) != 0 {
		t.Fatalf("migrated best runs %+v and set aside %+v, want none and %+v", g.prof.Best, g.prof.LegacyBest, want)
	}
	// The run that went further now ranks above the one that lasted longer.
	if want[1].Points <= want[2].Points {
		t.Fatalf("the tier 4 run scores %d, not above the longer tier 1 run's %d", want[1].Points, want[2].Points)
	}
	if got, w := label(g.ui.title, "best").Text, g.ui.t("title.none"); got != w {
		t.Errorf("the title shows %q, want %q", got, w)
	}
	tap(t, app, g.ui.title, "title_settings")
	tap(t, app, g.ui.settings, "motion")
	tap(t, app, g.ui.settings, "settings_back")
	var saved struct {
		Version int     `json:"version"`
		Data    profile `json:"data"`
	}
	if err := json.Unmarshal([]byte(keep(app)[profileKey]), &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Version != profileVersion || profileVersion != 6 || !slices.Equal(saved.Data.LegacyBest, want) || len(saved.Data.Best) != 0 {
		t.Fatalf("the profile saved as version %d with %+v and %+v", saved.Version, saved.Data.Best, saved.Data.LegacyBest)
	}
	_, g2 := startGame(t, desktopDev, nsgotest.Storage(keep(app)))
	if !slices.Equal(g2.prof.LegacyBest, want) || len(g2.prof.Best) != 0 || g2.prof.Music != 0 || g2.prof.Sound != 0 {
		t.Fatalf("the saved profile loads as %+v", g2.prof)
	}
}

// TestVersionTwoProfileMigrates loads profiles version 2 of the game wrote, with its one sound switch: the sound off becomes both volumes at 0, on or unset both at full, and the rest of the profile carries over, its best runs set aside as version 4 does; the next save writes version 4 without the old switch.
func TestVersionTwoProfileMigrates(t *testing.T) {
	for _, c := range []struct {
		name, data string
		volume     int
	}{
		{"sound off", `{"soundOff":true,"hapticsOff":true,"runs":3,"best":[{"ticks":600,"kills":9,"tier":1,"weapon":"star","level":3}]}`, 0},
		{"sound on", `{"runs":3,"hapticsOff":true,"best":[{"ticks":600,"kills":9,"tier":1,"weapon":"star","level":3}]}`, fullVolume},
	} {
		t.Run(c.name, func(t *testing.T) {
			v2 := `{"version":2,"data":` + c.data + `}`
			app, g := startGame(t, phone, nsgotest.Storage(map[string]string{profileKey: v2}))
			if g.store.readOnly {
				t.Fatal("a version 2 profile made the store read-only")
			}
			p := g.prof
			if p.Music != c.volume || p.Sound != c.volume || !p.HapticsOff || p.Runs != 3 || len(p.Best) != 0 || len(p.LegacyBest) != 1 || p.LegacyBest[0].Kills != 9 || p.Hints != 0 {
				t.Fatalf("the migrated profile is %+v", p)
			}
			if got := g.sounds.mixer.Volume(musicBus); (got == 0) != (c.volume == 0) {
				t.Errorf("the music bus plays at %v", got)
			}
			playFromTitle(app)
			app.Advance(stepTime)
			saved := keep(app)[profileKey]
			if !strings.Contains(saved, `"version":6`) || strings.Contains(saved, "soundOff") {
				t.Fatalf("the next save wrote %s", saved)
			}
			_, g2 := startGame(t, phone, nsgotest.Storage(keep(app)))
			if g2.prof.Music != c.volume || g2.prof.Sound != c.volume || g2.prof.Runs != 4 {
				t.Errorf("the saved profile loads as %+v", g2.prof)
			}
		})
	}
}

// TestVersionThreeProfileMigrates loads a profile version 3 of the game wrote, from the fifteen-minute runs: the settings and the hints carry over, the best runs move to LegacyBest, kept but not shown, so the title shows no best run and a new run of any score becomes the best; the next save writes version 5 and keeps the old runs.
func TestVersionThreeProfileMigrates(t *testing.T) {
	v3 := `{"version":3,"data":{"music":40,"sound":70,"hapticsOff":true,"locale":"fr","runs":9,"hints":5,"best":[` +
		`{"ticks":54000,"kills":900,"tier":5,"weapon":"star","level":8,"cleared":true,"score":36000},` +
		`{"ticks":30000,"kills":95,"tier":4,"weapon":"zap","level":6,"score":12000}]}}`
	app, g := startGame(t, desktopDev, nsgotest.Storage(map[string]string{profileKey: v3}))
	if g.store.readOnly {
		t.Fatal("a version 3 profile made the store read-only")
	}
	p := g.prof
	if p.Music != 40 || p.Sound != 70 || !p.HapticsOff || p.Locale != "fr" || p.Runs != 9 || p.Hints != 5 {
		t.Fatalf("the settings did not carry over: %+v", p)
	}
	legacy := []score{
		{Ticks: 54000, Kills: 900, Tier: 5, Weapon: "star", Level: 8, Cleared: true, Points: 36000},
		{Ticks: 30000, Kills: 95, Tier: 4, Weapon: "zap", Level: 6, Points: 12000},
	}
	if len(p.Best) != 0 || !slices.Equal(p.LegacyBest, legacy) {
		t.Fatalf("best runs %+v, set aside %+v", p.Best, p.LegacyBest)
	}
	if got, w := label(g.ui.title, "best").Text, g.ui.t("title.none"); got != w {
		t.Errorf("the title shows %q, want %q", got, w)
	}
	if !g.prof.record(score{Ticks: 600, Kills: 3, Tier: 0, Points: 60}) {
		t.Error("a first ten-minute run is not the new best over the set-aside runs")
	}
	tap(t, app, g.ui.title, "title_settings")
	tap(t, app, g.ui.settings, "motion")
	tap(t, app, g.ui.settings, "settings_back")
	saved := keep(app)[profileKey]
	if !strings.Contains(saved, `"version":6`) || !strings.Contains(saved, `"legacyBest"`) {
		t.Fatalf("the next save wrote %s", saved)
	}
	_, g2 := startGame(t, desktopDev, nsgotest.Storage(keep(app)))
	if !slices.Equal(g2.prof.LegacyBest, legacy) || g2.prof.Music != 40 {
		t.Errorf("the saved profile loads as %+v", g2.prof)
	}
}
