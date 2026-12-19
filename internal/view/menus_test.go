package view

import (
	"cmp"
	"math"
	"slices"
	"testing"
	"time"
	"unicode"

	"github.com/nsgo-dev/nsgo-game/pkg/gameui"
	"github.com/nsgo-dev/nsgo-game/pkg/l10n"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// TestMenusStackOnAnUprightPhone opens the pause menu, the settings, the language menu and the leaderboard on a phone held upright: each shows its stacked layout, the arrows step through its buttons and sliders in the order they show from top to bottom and left to right, the focus stays on its node as the phone turns either way, and a screen reader reads the menu in the order it shows, which for all but the settings is the order it reads the landscape layout in. The landscape settings read across their two columns row by row while their focus goes down one column and then the other; stacked in one column they read, and step, down the left column and then the right.
func TestMenusStackOnAnUprightPhone(t *testing.T) {
	for _, m := range []struct {
		name string
		open func(*nsgotest.App, *orbitGame)
	}{
		{"settings", func(_ *nsgotest.App, g *orbitGame) { g.openSettings() }},
		{"language", func(_ *nsgotest.App, g *orbitGame) { g.openSettings(); g.openLanguages() }},
		{"board", func(_ *nsgotest.App, g *orbitGame) { g.openBoard() }},
		{"pause", func(app *nsgotest.App, g *orbitGame) {
			g.beginRun(midRunHero(g), false)
			app.Advance(time.Second)
			g.setPaused(true)
		}},
	} {
		t.Run(m.name, func(t *testing.T) {
			app, g := startGame(t, upright)
			app.Advance(700 * time.Millisecond)
			m.open(app, g)
			app.Advance(stepTime)
			wide, tall := g.ui.layouts(m.name)[0], g.ui.layouts(m.name)[1]
			if g.activeMenu() != tall {
				t.Fatalf("the upright phone does not show the stacked %s", m.name)
			}
			// The focusable nodes as they show, from top to bottom and left to right.
			var shown []gameui.Widget
			for _, w := range tall.FocusOrder {
				if b := w.Bounds(); b.Size.Width > 0 && b.Size.Height > 0 {
					shown = append(shown, w)
				}
			}
			slices.SortStableFunc(shown, func(a, b gameui.Widget) int {
				if c := cmp.Compare(a.Bounds().Origin.Y, b.Bounds().Origin.Y); c != 0 {
					return c
				}
				return cmp.Compare(a.Bounds().Origin.X, b.Bounds().Origin.X)
			})
			idOf := func(s *gameui.BuiltScreen, w gameui.Widget) string {
				for id, n := range s.Nodes {
					if n == w {
						return id
					}
				}
				return ""
			}
			app.Key("down")
			app.Advance(stepTime)
			start := slices.Index(shown, tall.Navigator.Focused())
			if start < 0 {
				t.Fatalf("the first arrow focuses %v, none of the %s's buttons", tall.Navigator.Focused(), m.name)
			}
			for i := range len(shown) {
				want := shown[(start+i+1)%len(shown)]
				app.Key("down")
				app.Advance(stepTime)
				if f := tall.Navigator.Focused(); f != want {
					t.Fatalf("down from %s goes to %s, want %s", idOf(tall, shown[(start+i)%len(shown)]), idOf(tall, f), idOf(tall, want))
				}
			}
			app.Key("down")
			app.Advance(stepTime)
			focused := idOf(tall, tall.Navigator.Focused())
			order := func(s *gameui.BuiltScreen) []string {
				var ids []string
				for _, n := range canvasNodes(t, app) {
					if s.Nodes[n.ID] != nil {
						ids = append(ids, n.ID)
					}
				}
				return ids
			}
			stacked := order(tall)
			var steps []string
			for _, w := range shown {
				steps = append(steps, idOf(tall, w))
			}
			if read := slices.DeleteFunc(slices.Clone(stacked), func(id string) bool { _, ok := tall.Nodes[id].(*gameui.Label); return ok }); !slices.Equal(read, steps) {
				t.Errorf("a screen reader reads the stacked %s's controls as %v, which show as %v", m.name, read, steps)
			}
			// On its side the phone shows the landscape layout with the same node in focus, and upright again the stacked one.
			app.Resize(phone.w, phone.h)
			app.Advance(stepTime)
			if g.activeMenu() != wide {
				t.Fatalf("the phone on its side does not show the landscape %s", m.name)
			}
			if f := idOf(wide, wide.Navigator.Focused()); f != focused {
				t.Errorf("turned on its side the focus is on %q, want %q", f, focused)
			}
			landscape := order(wide)
			if m.name != "settings" && !slices.Equal(landscape, stacked) {
				t.Errorf("a screen reader reads the %s as %v on its side and %v upright", m.name, landscape, stacked)
			}
			app.Resize(upright.w, upright.h)
			app.Advance(stepTime)
			if g.activeMenu() != tall {
				t.Fatalf("the phone upright again does not show the stacked %s", m.name)
			}
			if f := idOf(tall, tall.Navigator.Focused()); f != focused {
				t.Errorf("upright again the focus is on %q, want %q", f, focused)
			}
		})
	}
}

// TestStackedSettingsSetTheVolume drags the stacked settings' music slider on an upright phone and checks that the volume and the landscape layout's slider follow it, so turning the phone shows the same value.
func TestStackedSettingsSetTheVolume(t *testing.T) {
	app, g := startGame(t, upright)
	g.openSettings()
	app.Advance(stepTime)
	if g.ui.settings != g.ui.layouts("settings")[1] {
		t.Fatal("the upright phone does not show the stacked settings")
	}
	slide(t, app, g.ui.settings, "music", 0.3)
	app.Advance(stepTime)
	if g.prof.Music == fullVolume || int(math.Round(float64(g.ui.tallMusic.Value))) != g.prof.Music || g.ui.music.Value != float32(g.prof.Music) {
		t.Fatalf("the music is at %d, its stacked slider at %v and its landscape slider at %v", g.prof.Music, g.ui.tallMusic.Value, g.ui.music.Value)
	}
}

// TestPowerLineFitsAnUprightPhone checks that the phone HUD's power line keeps the width its screen file gives it on a phone on its side and a large one upright, is narrowed to the safe area on a small upright phone, and there still holds its text in every language with the largest numbers it can show.
func TestPowerLineFitsAnUprightPhone(t *testing.T) {
	fsys := projectFS(t)
	s, err := buildScreens(fsys, gameui.DevicePhone, sourceLocale, nil)
	if err != nil {
		t.Fatal(err)
	}
	g := &orbitGame{ui: s, class: gameui.DevicePhone}
	l := label(s.hud, "power_phone")
	for _, v := range []struct {
		size  core.Size
		safe  core.Edges
		width float32
	}{
		{core.Size{Width: 844, Height: 390}, core.Edges{Left: 47, Bottom: 21}, s.powerWidth},
		{core.Size{Width: 390, Height: 844}, core.Edges{Top: 47, Bottom: 34}, s.powerWidth},
		{core.Size{Width: 360, Height: 640}, core.Edges{Top: 24}, 360 - 2*powerInset},
	} {
		g.fitHUD(v.size, v.safe, core.Bounds{})
		if l.Width != v.width {
			t.Errorf("on a %vx%v phone the power line is %v pt wide, want %v", v.size.Width, v.size.Height, l.Width, v.width)
		}
	}
	box := l.Width - float32(l.Padding.Left+l.Padding.Right)
	d := sim.DefaultData()
	for _, lang := range languages {
		text := s.cat.T(lang.tag, "hud.power", l10n.Param("power", int(sim.NumWeaponKinds)*sim.MaxLevel), l10n.Param("recommended", d.Run.RecommendedPower), l10n.Param("starlight", 99), l10n.Param("need", d.Run.RecommendedStarlight))
		if w, _ := gameui.MeasureScreenText(text, float32(l.Font.Size)); w > box {
			t.Errorf("%s: %q needs %v pt, more than the %v pt of the small phone's power line", lang.tag, text, w, box)
		}
	}
}

// TestBoardStatusFitsTheStackedBoard checks that every status the leaderboard view gives, in every language and with large numbers, fits the stacked layout's status line in at most two lines at its size. It measures with gameui.MeasureScreenText, the layout check's measure, which is the same on every host and errs wide (a CJK character a whole em): a host's own text engine is not, as one without a Thai font measures Thai as boxes several times its width.
func TestBoardStatusFitsTheStackedBoard(t *testing.T) {
	app, g := startGame(t, upright)
	g.openBoard()
	app.Advance(stepTime)
	if g.ui.board != g.ui.layouts("board")[1] {
		t.Fatal("the upright phone does not show the stacked leaderboard")
	}
	l := label(g.ui.board, "board_status")
	w, size := float32(l.Bounds().Size.Width), float32(l.Font.Size)
	if w <= 0 || size <= 0 {
		t.Fatalf("the status line is %v pt wide at %v pt", w, size)
	}
	measure := func(text string) float32 { tw, _ := gameui.MeasureScreenText(text, size); return tw }
	for _, lang := range languages {
		big := func(n int) string { return l10n.FormatNumber(lang.tag, float64(n), l10n.Decimals(0)) }
		for _, s := range []struct {
			key  string
			args []l10n.Arg
		}{
			{"board.loading", nil},
			{"board.offline", nil},
			{"board.empty", nil},
			{"board.noName", nil},
			{"board.mine", []l10n.Arg{l10n.Param("rank", big(12345)), l10n.Param("total", big(123456))}},
			{"board.unranked", []l10n.Arg{l10n.Param("total", big(123456))}},
		} {
			text := g.ui.cat.T(lang.tag, s.key, s.args...)
			for _, line := range splitLine(text, w, measure) {
				if lw := measure(line); lw > w {
					t.Errorf("%s %s: %q is %v pt wide in a %v pt status line", lang.tag, s.key, line, lw, w)
				}
			}
		}
	}
}

// TestSplitLineBreaksWithinALongWord checks that splitLine cuts at a space where it can, and within a word where the first word alone is too long or the language writes no spaces, never before a combining mark.
func TestSplitLineBreaksWithinALongWord(t *testing.T) {
	// Every character 10 pt wide, combining marks too, so the cuts are easy to follow.
	measure := func(text string) float32 { return 10 * float32(len([]rune(text))) }
	for _, c := range []struct {
		text  string
		width float32
		want  []string
	}{
		{"short", 100, []string{"short"}},
		{"one two three", 100, []string{"one two", "three"}},
		// A first word longer than the line: cut within it.
		{"abcdefghijkl mn", 100, []string{"abcdefghij", "kl mn"}},
		// Thai: a cut that would start the second line with a tone mark (U+0E49) moves back to its letter, and a first word too long for the line is cut between its letters.
		{"กกกกกกกกก้ก", 90, []string{"กกกกกกกก", "ก้ก"}},
		{"เชื่อมต่อตาราง ตรวจ", 90, []string{"เชื่อมต่อ", "ตาราง ตรวจ"}},
	} {
		got := splitLine(c.text, c.width, measure)
		if !slices.Equal(got, c.want) {
			t.Errorf("splitLine(%q, %v) = %q, want %q", c.text, c.width, got, c.want)
		}
		for _, line := range got {
			if r := []rune(line); len(got) > 1 && unicode.In(r[0], unicode.Mn, unicode.Mc, unicode.Me) {
				t.Errorf("splitLine(%q) starts a line with the combining mark in %q", c.text, line)
			}
		}
	}
}

// TestHUDKeepsClearOfAMiniGameCapsule plays on a phone held either way and on a tablet whose host keeps a mini game's capsule over the top right corner, as WeChat does, where its touches never reach the game: the pause and map buttons and the leaderboard keep out of it, the HUD's parts still clear each other, and a tap on the pause button pauses.
func TestHUDKeepsClearOfAMiniGameCapsule(t *testing.T) {
	upright := device{"phone-upright", 390, 844, core.IdiomPhone, core.Edges{Top: 47, Bottom: 34}}
	for _, v := range []struct {
		dev     device
		capsule core.Bounds
	}{
		// WeChat's capsule: 87 × 32, 7 pt in from the screen's right edge, below the status bar upright and near the top on its side.
		{phone, core.Bounds{Origin: core.Point{X: 844 - 7 - 87, Y: 8}, Size: core.Size{Width: 87, Height: 32}}},
		{upright, core.Bounds{Origin: core.Point{X: 390 - 7 - 87, Y: 51}, Size: core.Size{Width: 87, Height: 32}}},
		{tablet, core.Bounds{Origin: core.Point{X: 1180 - 10 - 87, Y: 28}, Size: core.Size{Width: 87, Height: 32}}},
	} {
		t.Run(v.dev.name, func(t *testing.T) {
			app, g := startGame(t, v.dev, nsgotest.Environment(core.Environment{SafeArea: v.dev.safe, Locale: testLocale, MenuButton: v.capsule}))
			tapStart(t, app, g)
			app.Advance(stepTime)
			checkHUD(t, g)
			for _, base := range []string{"pause", "map", "board"} {
				id := g.ui.hudID(base)
				w := g.ui.hud.Widget(id)
				if w == nil {
					t.Fatalf("no node %s", id)
				}
				b := onScreen(g.ui.hud, w.Bounds())
				if b.Origin.X < v.capsule.Origin.X+v.capsule.Size.Width && v.capsule.Origin.X < b.Origin.X+b.Size.Width &&
					b.Origin.Y < v.capsule.Origin.Y+v.capsule.Size.Height && v.capsule.Origin.Y < b.Origin.Y+b.Size.Height {
					t.Errorf("%s at %+v meets the capsule at %+v", id, b, v.capsule)
				}
			}
			tap(t, app, g.ui.hud, g.ui.hudID("pause"))
			if !g.paused {
				t.Fatal("a tap on the pause button beside the capsule did not pause")
			}
		})
	}
}
