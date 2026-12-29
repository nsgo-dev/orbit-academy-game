package view

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/l10n"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// chapterMenuIDs are the nodes of the chapter menu a player reads or presses.
var chapterMenuIDs = []string{"chapter_title", "chapter_1", "chapter_2", "chapter_3", "chapter_hint", "chapter_go", "chapter_back"}

// TestChapterCardsFitEveryDevice opens the chapter menu, the hint about a chapter just opened showing, on every device and on a phone held upright, and checks that every card and button lies inside the safe area and that no two of them overlap.
func TestChapterCardsFitEveryDevice(t *testing.T) {
	for _, dev := range append(slices.Clone(devices), upright) {
		t.Run(dev.name, func(t *testing.T) {
			app, g := startGame(t, dev)
			app.Post(func() {
				g.prof.clear("courtyard")
				g.startFromTitle()
			})
			app.Settle()
			app.Advance(stepTime)
			m := g.ui.chapters
			if !g.chapterOpen || !g.chapterHint || label(m, "chapter_hint").Hidden {
				t.Fatalf("the chapter menu is open %v, its hint shown %v", g.chapterOpen, g.chapterHint)
			}
			safe := core.Bounds{Origin: core.Point{X: dev.safe.Left, Y: dev.safe.Top}, Size: core.Size{Width: dev.w - dev.safe.Left - dev.safe.Right, Height: dev.h - dev.safe.Top - dev.safe.Bottom}}
			var placed []core.Bounds
			for _, id := range chapterMenuIDs {
				w := m.Widget(id)
				if w == nil {
					t.Fatalf("the chapter menu has no %s", id)
				}
				b := onScreen(m, w.Bounds())
				if b.Size.Width <= 0 || b.Size.Height <= 0 {
					t.Fatalf("%s is not laid out", id)
				}
				if !contains2(safe, b) {
					t.Errorf("%s at %v is not inside the safe area %v", id, b, safe)
				}
				for i, o := range placed {
					if overlaps(b, o) {
						t.Errorf("%s at %v overlaps %s at %v", id, b, chapterMenuIDs[i], o)
					}
				}
				placed = append(placed, b)
			}
		})
	}
}

// TestChapterMenuByKeyboardAndScreenReader opens the chapter menu with Enter with only the courtyard open, and checks that screen readers hear each card's chapter, its final boss or what opens it, which card is chosen and which are locked, that left and right step round the cards and down leaves them for the buttons, that a locked card cannot be chosen, that choosing an open card keeps it in the profile and the title shows its best, that Escape and the back button go back to the title, and that Enter on the menu plays the chosen chapter.
func TestChapterMenuByKeyboardAndScreenReader(t *testing.T) {
	app, g := startGame(t, desktopDev)
	g.prof.Best = []score{{Ticks: 120 * stepRate, Points: 4200, Chapter: "courtyard"}}
	app.Key("enter")
	app.Advance(stepTime)
	if !g.chapterOpen || g.screen != screenTitle || g.pick != 0 {
		t.Fatalf("Enter on the title: chapter menu open %v, screen %v, chapter %d", g.chapterOpen, g.screen, g.pick)
	}
	if !label(g.ui.chapters, "chapter_hint").Hidden {
		t.Error("the hint about a chapter just opened shows with only the courtyard open")
	}
	nodes := canvasNodes(t, app)
	courtyard := g.ui.chapterName(g.data, 0)
	for ch, want := range []string{g.ui.t("chapter.boss", l10n.Param("name", g.ui.monsterName(g.data, g.data.FinalBoss(0)))), g.chapterLockedText(1), g.chapterLockedText(2)} {
		n := nodeByID(nodes, chapterCardID(ch))
		if n == nil || n.Role != core.RoleButton || !strings.Contains(n.Label, g.ui.chapterName(g.data, ch)) || !strings.Contains(n.Label, want) {
			t.Errorf("the screen reader hears chapter %d as %+v, want its name and %q", ch+1, n, want)
		}
	}
	// The chosen card says so, and that activating it again starts the run; the locked cards are disabled.
	for ch := range g.data.Chapters {
		n := nodeByID(nodes, chapterCardID(ch))
		if n == nil {
			continue
		}
		chosen, locked := ch == 0, ch > 0
		if n.Selected != chosen || n.Disabled != locked || (n.Hint == g.ui.t("title.start")) != chosen {
			t.Errorf("the screen reader hears chapter %d selected %v, disabled %v, hint %q; want selected %v, disabled %v", ch+1, n.Selected, n.Disabled, n.Hint, chosen, locked)
		}
	}
	if !strings.Contains(g.chapterLockedText(1), courtyard) {
		t.Errorf("the forest's lock %q does not name the courtyard", g.chapterLockedText(1))
	}

	nav := g.ui.chapters.Navigator
	app.Post(func() { nav.SetFocus(button(g.ui.chapters, "chapter_3")) })
	app.Settle()
	// Side by side, left and right go round the cards, and down leaves them for the buttons below.
	for _, step := range []struct{ key, want string }{{"right", "chapter_1"}, {"right", "chapter_2"}, {"left", "chapter_1"}, {"left", "chapter_3"}} {
		app.Key(step.key)
		app.Advance(stepTime)
		if f := nav.Focused(); f != button(g.ui.chapters, step.want) {
			t.Fatalf("%s moved the focus to %v, want %s", step.key, f, step.want)
		}
	}
	app.Key("down")
	app.Advance(stepTime)
	if f := nav.Focused(); f != button(g.ui.chapters, "chapter_go") && f != button(g.ui.chapters, "chapter_back") {
		t.Fatalf("down from the last card moved the focus to %v, want a button below the cards", f)
	}
	// The ruins are locked: Enter on their card chooses nothing and starts nothing.
	app.Post(func() { nav.SetFocus(button(g.ui.chapters, "chapter_3")) })
	app.Settle()
	app.Key("enter")
	app.Advance(stepTime)
	if g.pick != 0 || g.run != nil || button(g.ui.chapters, "chapter_go").Text != g.ui.t("title.start") {
		t.Fatalf("Enter on the locked ruins chose chapter %d, run %v", g.pick, g.run != nil)
	}

	// With the courtyard cleared the forest opens: choosing it keeps it in the profile, and the title shows its best, none yet.
	app.Post(func() { g.prof.clear("courtyard"); g.fillChapters() })
	app.Settle()
	tap(t, app, g.ui.chapters, "chapter_2")
	if g.pick != 1 || g.prof.Chapter != "forest" || !strings.Contains(keep(app)[profileKey], `"chapter":"forest"`) {
		t.Fatalf("choosing the forest picked %d and the profile keeps %q", g.pick, g.prof.Chapter)
	}
	app.Key("escape")
	app.Advance(stepTime)
	if g.chapterOpen || g.screen != screenTitle {
		t.Fatal("Escape did not go back to the title")
	}
	if got, want := label(g.ui.title, "best").Text, g.ui.t("title.none"); got != want {
		t.Errorf("with the forest chosen the title shows %q, want %q", got, want)
	}
	app.Key("enter")
	app.Advance(stepTime)
	tap(t, app, g.ui.chapters, "chapter_back")
	if g.chapterOpen {
		t.Fatal("the back button did not close the chapter menu")
	}
	app.Key("enter")
	app.Advance(stepTime)
	waitBaked(t, app, g)
	app.Key("enter")
	app.Advance(stepTime)
	waitBaked(t, app, g)
	app.Advance(stepTime)
	if g.run == nil || g.screen != screenPlay || g.run.world.Chapter() != 1 {
		t.Fatal("Enter on the chapter menu did not play the forest")
	}

	// The next start preselects the chapter the profile kept.
	_, g2 := startGame(t, desktopDev, nsgotest.Storage(keep(app)))
	if g2.pick != 1 || g2.loadout.Chapter != 1 {
		t.Errorf("a new start preselects chapter %d, loadout %d", g2.pick, g2.loadout.Chapter)
	}
}

// clearChapter plays a run of chapter ch to the result, beaten quickly: the run ends after four seconds with a final boss of 30 health.
func clearChapter(t *testing.T, app *nsgotest.App, g *orbitGame, ch int) {
	t.Helper()
	g.loadout = loadout{Chapter: ch}
	g.data.Run.LengthSeconds = 4
	g.data.Monsters[g.data.FinalBoss(ch)].HP = 30
	if err := g.data.Validate(); err != nil {
		t.Fatal(err)
	}
	g.beginRun(midRunHero(g), false)
	if g.run.world.Chapter() != ch {
		t.Fatalf("the run plays chapter %d, not %d", g.run.world.Chapter(), ch)
	}
	app.Advance(2 * time.Second)
	finalBossInView(t, app, g)
	playToVictory(t, app, g)
	for range victoryPause + 10 {
		if g.screen == screenResult {
			break
		}
		app.Advance(stepTime)
	}
	if g.screen != screenResult || !g.run.result.Cleared || g.run.result.Chapter != g.data.ChapterIDs[ch] {
		t.Fatalf("no cleared result of chapter %d: %+v", ch, g.run.result)
	}
	settleResult(app)
}

// TestFirstClearOpensTheNextChapter clears each chapter in turn: the first clear of the courtyard and of the forest shows the badge that names the chapter it opens and saves the clear, the first clear of the ruins the one that says the academy is saved, and a second clear of the courtyard the usual best line. The chapter menu then shows the hint about the chapter just opened, once.
func TestFirstClearOpensTheNextChapter(t *testing.T) {
	app, g := startGame(t, desktopDev)
	steps := []struct {
		ch   int
		want string
	}{
		{0, g.ui.t("result.unlocked", l10n.Param("name", g.ui.chapterName(g.data, 1)))},
		{1, g.ui.t("result.unlocked", l10n.Param("name", g.ui.chapterName(g.data, 2)))},
		{2, g.ui.t("result.saved")},
	}
	for _, s := range steps {
		id := g.data.ChapterIDs[s.ch]
		if !g.prof.unlocked(g.data, s.ch) || g.prof.cleared(id) {
			t.Fatalf("before its first clear %s is open %v, cleared %v", id, g.prof.unlocked(g.data, s.ch), g.prof.cleared(id))
		}
		clearChapter(t, app, g, s.ch)
		if !g.run.firstClear || label(g.ui.result, "result_best").Text != s.want {
			t.Errorf("the first clear of %s reads %q (first clear %v), want %q", id, label(g.ui.result, "result_best").Text, g.run.firstClear, s.want)
		}
		var saved struct {
			Data profile `json:"data"`
		}
		if err := json.Unmarshal([]byte(keep(app)[profileKey]), &saved); err != nil {
			t.Fatal(err)
		}
		if !saved.Data.cleared(id) || len(saved.Data.bestOf(id)) != 1 {
			t.Errorf("the saved profile has %s cleared %v, with best runs %+v", id, saved.Data.cleared(id), saved.Data.bestOf(id))
		}
		if next := s.ch + 1; next < len(g.data.Chapters) && !g.prof.unlocked(g.data, next) {
			t.Errorf("clearing %s did not open chapter %d", id, next+1)
		}
		if s.ch == 0 {
			app.Post(func() { g.showTitle(); g.openChapters() })
			app.Settle()
			if !g.chapterHint || label(g.ui.chapters, "chapter_hint").Hidden || !g.prof.Hints.has(hintChapterUnlocked) {
				t.Error("the chapter menu does not show the hint about the forest just opened")
			}
			app.Post(func() { g.closeChapters(); g.openChapters() })
			app.Settle()
			if g.chapterHint {
				t.Error("the hint about a chapter just opened shows a second time")
			}
		}
	}
	clearChapter(t, app, g, 0)
	if got := label(g.ui.result, "result_best").Text; g.run.firstClear || got == steps[0].want || got == steps[1].want {
		t.Errorf("a second clear of the courtyard reads %q, first clear %v", got, g.run.firstClear)
	}
}

// TestStackedChapterMenuSteps opens the chapter menu on a phone held upright, where the cards stack: down steps from card to card and from the last card on to the start button, and up from the first card does not go round to the last.
func TestStackedChapterMenuSteps(t *testing.T) {
	app, g := startGame(t, upright)
	app.Post(func() {
		g.prof.clear("courtyard")
		g.startFromTitle()
	})
	app.Settle()
	app.Advance(stepTime)
	m := g.ui.chapters
	if !g.chapterOpen || m != g.ui.chapterMenus()[1] {
		t.Fatalf("the chapter menu is open %v, stacked %v", g.chapterOpen, m == g.ui.chapterMenus()[1])
	}
	nav := m.Navigator
	app.Post(func() { nav.SetFocus(button(m, "chapter_1")) })
	app.Settle()
	app.Key("up")
	app.Advance(stepTime)
	if f := nav.Focused(); f == button(m, "chapter_3") {
		t.Fatal("up from the first card went round to the last")
	}
	app.Post(func() { nav.SetFocus(button(m, "chapter_1")) })
	app.Settle()
	for _, want := range []string{"chapter_2", "chapter_3", heroButtonID(g.data.Characters[0].Skin)} {
		app.Key("down")
		app.Advance(stepTime)
		if f := nav.Focused(); f != button(m, want) {
			t.Fatalf("down moved the focus to %v, want %s", f, want)
		}
	}
}

// TestUnsavedFirstClearIsNotAnnounced clears the courtyard on a profile a newer version of the game wrote, which this session may not write: the clear opens the forest for the session, but the result does not announce the unlock, which would be gone on the next launch, and reads the plain best line instead. The starlight the run earned is neither announced nor banked, so it cannot be spent or saved later in the session.
func TestUnsavedFirstClearIsNotAnnounced(t *testing.T) {
	future := `{"version":99,"data":{"runs":42}}`
	app, g := startGame(t, desktopDev, nsgotest.Storage(map[string]string{profileKey: future}))
	if !g.store.readOnly {
		t.Fatal("the store is not read-only for a future profile")
	}
	clearChapter(t, app, g, 0)
	if g.run.firstClear || g.run.newBest {
		t.Errorf("an unsaved clear is announced: first clear %v, new best %v", g.run.firstClear, g.run.newBest)
	}
	if got, want := label(g.ui.result, "result_best").Text, g.ui.t("result.bestPlain", l10n.Param("score", g.ui.num(g.run.result.Points))); got != want {
		t.Errorf("the result reads %q, not the plain best %q", got, want)
	}
	if !g.prof.unlocked(g.data, 1) {
		t.Error("the clear does not open the forest for the session")
	}
	if g.run.starlight != 0 || !label(g.ui.result, "result_starlight").Hidden {
		t.Errorf("unsaved starlight is announced: %d", g.run.starlight)
	}
	if g.prof.Starlight != 0 || g.prof.Lifetime != 0 {
		t.Errorf("unsaved starlight is banked: %d (lifetime %d)", g.prof.Starlight, g.prof.Lifetime)
	}
}

// TestProfileMigratesFromVersion4 loads profiles version 4 of the game wrote, from the single map before the chapters: the best runs move to LegacyBest, kept but not shown, after the fifteen-minute runs; a clear among either opens every chapter, the courtyard and the forest counted cleared, and a profile without one opens the courtyard alone. The settings and the hints carry over and the next save writes version 5.
func TestProfileMigratesFromVersion4(t *testing.T) {
	for _, c := range []struct {
		name, best, legacy string
		cleared            []string
	}{
		{"cleared", `[{"ticks":36000,"kills":400,"tier":3,"weapon":"star","level":8,"cleared":true,"score":18000}]`, `[]`, []string{"courtyard", "forest"}},
		{"cleared in the fifteen-minute runs", `[]`, `[{"ticks":54000,"kills":900,"tier":5,"weapon":"star","level":8,"cleared":true,"score":36000}]`, []string{"courtyard", "forest"}},
		{"not cleared", `[{"ticks":30000,"kills":95,"tier":4,"weapon":"zap","level":6,"score":12000}]`, `[]`, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			v4 := `{"version":4,"data":{"music":40,"sound":70,"locale":"fr","runs":9,"hints":5,"best":` + c.best + `,"legacyBest":` + c.legacy + `}}`
			app, g := startGame(t, desktopDev, nsgotest.Storage(map[string]string{profileKey: v4}))
			if g.store.readOnly {
				t.Fatal("a version 4 profile made the store read-only")
			}
			p := g.prof
			if p.Music != 40 || p.Sound != 70 || p.Locale != "fr" || p.Runs != 9 || p.Hints != 5 {
				t.Fatalf("the settings did not carry over: %+v", p)
			}
			var best, legacy []score
			for _, raw := range []struct {
				s  string
				to *[]score
			}{{c.best, &best}, {c.legacy, &legacy}} {
				if err := json.Unmarshal([]byte(raw.s), raw.to); err != nil {
					t.Fatal(err)
				}
			}
			if want := append(legacy, best...); len(p.Best) != 0 || !slices.Equal(p.LegacyBest, want) {
				t.Fatalf("best runs %+v, set aside %+v, want none and %+v", p.Best, p.LegacyBest, want)
			}
			for ch, id := range g.data.ChapterIDs {
				if got, want := p.cleared(id), slices.Contains(c.cleared, id); got != want {
					t.Errorf("%s cleared %v, want %v", id, got, want)
				}
				if got, want := p.unlocked(g.data, ch), ch == 0 || len(c.cleared) > 0; got != want {
					t.Errorf("%s open %v, want %v", id, got, want)
				}
			}
			if got, w := label(g.ui.title, "best").Text, g.ui.t("title.none"); got != w {
				t.Errorf("the title shows %q, want %q", got, w)
			}
			tap(t, app, g.ui.title, "title_settings")
			tap(t, app, g.ui.settings, "motion")
			tap(t, app, g.ui.settings, "settings_back")
			if saved := keep(app)[profileKey]; !strings.Contains(saved, `"version":6`) {
				t.Fatalf("the next save wrote %s", saved)
			}
		})
	}
}

// TestRenderScreensOfChapters renders the chapters on a phone in landscape with a notch on the left, a phone held upright, a tablet and a desktop, into PNGs under .game/shots for review: the courtyard's first clear with the badge that opens the forest, the chapter select it leads to with the forest chosen and the hint about it, play in each chapter, each chapter's final boss in view with its banner, and the ruins' first clear with the badge that ends the campaign.
func TestRenderScreensOfChapters(t *testing.T) {
	for _, dev := range append(slices.Clone(devices), upright) {
		t.Run(dev.name, func(t *testing.T) {
			app, g := startGame(t, dev, nsgotest.TextEngine(nsgotest.PlatformTextEngine()))
			app.Advance(700 * time.Millisecond)
			length := g.data.Run.LengthSeconds
			// load loads chapter ch's set, as choosing it on the chapter select does, and waits for it.
			load := func(ch int) {
				app.Post(func() { g.prefetchChapter(ch) })
				app.Settle()
				waitBaked(t, app, g)
			}
			hp := g.data.Monsters[g.data.FinalBoss(0)].HP
			load(0)
			clearChapter(t, app, g, 0)
			g.data.Monsters[g.data.FinalBoss(0)].HP = hp
			shoot(t, app, g, dev, "chapter_unlocked")

			app.Post(func() {
				g.showTitle()
				g.startFromTitle()
				g.chooseChapter(1)
			})
			app.Settle()
			waitBaked(t, app, g)
			shoot(t, app, g, dev, "chapter_select")
			app.Post(g.closeChapters)
			app.Settle()

			for ch, id := range g.data.ChapterIDs {
				load(ch)
				g.data.Run.LengthSeconds = length
				g.loadout = loadout{Chapter: ch}
				g.beginRun(midRunHero(g), false)
				app.Advance(3 * time.Second)
				shoot(t, app, g, dev, "chapter_play_"+id)

				g.data.Run.LengthSeconds = 4
				g.beginRun(midRunHero(g), false)
				finalBossInView(t, app, g)
				g.bannerUntil = g.playClock.Seconds() + bannerTime/2
				shoot(t, app, g, dev, "chapter_final_"+id)
			}
			g.prof.clear("forest")
			clearChapter(t, app, g, 2)
			shoot(t, app, g, dev, "chapter_saved")
		})
	}
}

// TestChapterCardTextStaysReadable draws every chapter card, locked and open, at the size of a landscape phone's cards and of the stacked menu's, in every language, and checks that no line of it is set under 9 points: a line too long for the card breaks over two lines instead of shrinking to half its size. The drawing has no text engine, so it measures text as nsgo's approximation does, the same on every host.
func TestChapterCardTextStaysReadable(t *testing.T) {
	app, g := startGame(t, phone)
	cards := []core.Size{{Width: 180, Height: 172}, {Width: 300, Height: 112}}
	app.Post(func() { checkCardText(t, g, cards) })
	app.Settle()
}

func checkCardText(t *testing.T, g *orbitGame, cards []core.Size) {
	for _, l := range languages {
		g.chooseLanguage(l.tag)
		for _, open := range []bool{false, true} {
			g.prof.Cleared = nil
			if open {
				g.prof.clear("courtyard")
				g.prof.clear("forest")
			}
			for _, size := range cards {
				for ch := range g.data.Chapters {
					d := &core.Drawing{}
					g.drawChapterCard(d, core.Bounds{Size: size}, ch)
					for i := range d.Ops {
						op := &d.Ops[i]
						if op.Kind == core.DrawFillText && d.OpFont(op).Size < 9 {
							t.Errorf("%s, %v card of chapter %d (open %v): %q is set at %.1f points", l.tag, size, ch+1, open, d.OpText(op), float32(d.OpFont(op).Size))
						}
					}
				}
			}
		}
	}
}

// TestChapterCardsShowTheirGrounds opens the chapter menu of a new player, with the forest and the ruins locked and their sets never loaded, and checks that every card draws its chapter's ground rather than its average colour once the cards' grounds are in; and that they still do after a run of the courtyard, which lets go of the other chapters' sets.
func TestChapterCardsShowTheirGrounds(t *testing.T) {
	app, g := startGame(t, phone)
	waitBaked(t, app, g)
	check := func(when string) {
		t.Helper()
		app.Post(func() {
			for ch := range g.data.Chapters {
				if got := g.art.ground.tile(ch); got.URI != g.art.ground.asset[ch].URI {
					t.Errorf("%s, the card of chapter %d draws %v, not its ground", when, ch+1, got.URI)
				}
			}
		})
		app.Settle()
	}
	app.Key("enter")
	app.Advance(stepTime)
	waitBaked(t, app, g)
	if !g.chapterOpen {
		t.Fatal("Enter did not open the chapter menu")
	}
	check("on the chapter menu")
	app.Key("enter")
	app.Advance(stepTime)
	waitBaked(t, app, g)
	if g.run == nil {
		t.Fatal("Enter on the chapter menu did not start the courtyard")
	}
	app.Post(func() { g.showTitle(); g.openChapters() })
	app.Settle()
	check("after a run of the courtyard")
}
