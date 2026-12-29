package view

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/gameui"
	"github.com/nsgo-dev/nsgo-game/pkg/l10n"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gamepad"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// canvasNodes returns what the game canvas names for screen readers in its last frame.
func canvasNodes(t *testing.T, app *nsgotest.App) []core.CanvasNode {
	t.Helper()
	app.Advance(stepTime)
	c := app.Find("game-canvas")
	if c.Drawing == nil {
		t.Fatal("the canvas drew nothing")
	}
	return c.Drawing.Nodes
}

// nodeByID returns the canvas node with id, or nil.
func nodeByID(nodes []core.CanvasNode, id string) *core.CanvasNode {
	for i := range nodes {
		if nodes[i].NodeID() == id {
			return &nodes[i]
		}
	}
	return nil
}

// TestHUDShowsTheHerosHealthAndArea checks on every device that the HUD's health bar and area label sit inside the safe area under the timer, and that the bar follows the hero's health.
func TestHUDShowsTheHerosHealthAndArea(t *testing.T) {
	for _, dev := range devices {
		t.Run(dev.name, func(t *testing.T) {
			app, g := startGame(t, dev)
			g.startRun()
			app.Advance(time.Second)
			hp := g.ui.hud.Widget(g.ui.ids.hp)
			if hp == nil {
				t.Fatal("no health bar on this device")
			}
			b := hp.Bounds()
			if b.Origin.X < dev.safe.Left || b.Origin.Y < dev.safe.Top || b.Size.Height < 18 || b.Size.Width < 120 {
				t.Errorf("the health bar is at %+v, outside the safe area %+v or too small to read", b, dev.safe)
			}
			if stats := g.ui.hud.Widget(g.ui.hudID("stats")).Bounds(); b.Origin.Y < stats.Origin.Y+stats.Size.Height {
				t.Errorf("the health bar %+v overlaps the timer row %+v", b, stats)
			}
			if got, want := labelText(g, "area"), "学院中庭 · 危险 1"; got != want {
				t.Errorf("the area label shows %q, want %q", got, want)
			}
			h := hero(t, g)
			n := nodeByID(canvasNodes(t, app), "hp")
			if n == nil || n.Role != core.RoleProgressBar || n.Value != float32(h.HP) || n.Max != float32(h.MaxHP) {
				t.Fatalf("the health bar's node is %+v, want the hero's %v of %v", n, h.HP, h.MaxHP)
			}
		})
	}
}

// fillColors returns the fill colours a drawing sets.
func fillColors(d *core.Drawing) []core.Color {
	var out []core.Color
	for _, op := range d.Ops {
		if op.Kind == core.DrawFillColor {
			out = append(out, op.Color)
		}
	}
	return out
}

// TestLowHealthWarns checks that the health bar turns crimson and the screen's edges glow below 30% health, beating with motion on and holding still with reduced motion, and that a healthy hero draws no glow.
func TestLowHealthWarns(t *testing.T) {
	app, g := startGame(t, phone)
	g.startRun()
	app.Advance(time.Second)
	h := hero(t, g)
	low := h
	low.HP = h.MaxHP * 0.2
	g.hpChip = low.HP
	draw := func(p sim.PlayerState, at time.Duration) *core.Drawing {
		g.playClock = at
		d := &core.Drawing{}
		g.drawDanger(d, 844, 390, p)
		g.drawHPBar(d, p)
		return d
	}
	if d := draw(h, 0); slices.Contains(fillColors(d), colorDanger) {
		t.Error("a hero at full health has a crimson health bar")
	}
	healthy := &core.Drawing{}
	g.drawDanger(healthy, 844, 390, h)
	if len(healthy.Ops) != 0 {
		t.Error("a hero at full health draws the danger glow")
	}
	a, b := draw(low, 0), draw(low, 300*time.Millisecond)
	if !slices.Contains(fillColors(a), colorDanger) {
		t.Error("a hero at 20% health does not have a crimson health bar")
	}
	if len(a.Ops) == 0 || reflect.DeepEqual(a.Ops, b.Ops) {
		t.Error("the danger glow does not beat")
	}
	on := true
	g.prof.ReduceMotion = &on
	a, b = draw(low, 0), draw(low, 300*time.Millisecond)
	if len(a.Ops) == 0 || !reflect.DeepEqual(a.Ops, b.Ops) {
		t.Error("with reduced motion the danger glow is missing or still moves")
	}
}

// TestBackPausesAndLeavesTheMenus presses the platform's back as Android's back button does: it pauses a run, leaves the settings, the quit question and the pause menu the way they came, and on the title is left to the platform, which closes the app.
func TestBackPausesAndLeavesTheMenus(t *testing.T) {
	app, g := startGame(t, phone)
	app.Back()
	if app.BackUnhandled != 1 || g.screen != screenTitle {
		t.Fatalf("back on the title: %d backs left to the platform, screen %v", app.BackUnhandled, g.screen)
	}
	tap(t, app, g.ui.title, "title_settings")
	app.Back()
	if g.settingsOpen || app.BackUnhandled != 1 {
		t.Fatal("back did not close the title's settings")
	}
	tapStart(t, app, g)
	app.Advance(time.Second)
	app.Back()
	app.Advance(stepTime)
	if !g.paused {
		t.Fatal("back did not pause the run")
	}
	tick := g.run.view.Tick()
	tap(t, app, g.ui.pause, "pause_settings")
	app.Back()
	app.Advance(stepTime)
	if g.settingsOpen || !g.paused {
		t.Fatal("back did not close the settings to the pause menu")
	}
	tap(t, app, g.ui.pause, "quit")
	app.Back()
	app.Advance(stepTime)
	if g.confirmOpen || !g.paused || g.run == nil {
		t.Fatal("back did not cancel the quit question")
	}
	app.Back()
	app.Advance(stepTime)
	if g.paused || g.screen != screenPlay {
		t.Fatal("back did not resume from the pause menu")
	}
	app.Advance(time.Second)
	if g.run.view.Tick() <= tick {
		t.Error("the world did not step again")
	}
	if app.BackUnhandled != 1 {
		t.Errorf("%d backs were left to the platform in play", app.BackUnhandled-1)
	}
}

// TestQuittingAsksAndForgetsTheRun gives a run up from the pause menu by touch, keyboard and controller: the menu asks first, its buttons are touch-sized, the focus lands on the safe answer, and a run given up is not among the best runs.
func TestQuittingAsksAndForgetsTheRun(t *testing.T) {
	t.Run("touch", func(t *testing.T) {
		app, g := startGame(t, phone)
		tapStart(t, app, g)
		app.Advance(3 * time.Second)
		tap(t, app, g.ui.hud, "pause_phone")
		tap(t, app, g.ui.pause, "quit")
		if !g.confirmOpen || g.screen != screenPlay || g.run == nil {
			t.Fatal("quit left the run without asking")
		}
		if f := g.ui.confirm.Navigator.Focused(); f != nil {
			t.Error("a tap leaves a focus ring on the question")
		}
		for _, id := range []string{"confirm_cancel", "confirm_quit"} {
			if b := g.ui.confirm.Widget(id).Bounds(); b.Size.Height < 44 || b.Size.Width < 44 {
				t.Errorf("%s is %v, smaller than a 44 pt target", id, b.Size)
			}
		}
		nodes := canvasNodes(t, app)
		if n := nodeByID(nodes, "confirm_title"); n == nil || n.Label != "放弃本局？" || n.Role != core.RoleText {
			t.Errorf("the question reads %+v", n)
		}
		tap(t, app, g.ui.confirm, "confirm_cancel")
		if g.confirmOpen || !g.paused || g.run == nil {
			t.Fatal("cancel did not go back to the pause menu")
		}
		tap(t, app, g.ui.pause, "quit")
		tap(t, app, g.ui.confirm, "confirm_quit")
		if g.screen != screenTitle || g.run != nil {
			t.Fatal("giving up did not go to the title")
		}
		if len(g.prof.Best) != 0 {
			t.Errorf("a run given up was recorded: %+v", g.prof.Best)
		}
		again, g2 := startGame(t, phone, nsgotest.Storage(keep(app)))
		_ = again
		if len(g2.prof.Best) != 0 || label(g2.ui.title, "best").Text != g2.ui.t("title.none") {
			t.Error("a run given up shows among the best after a restart")
		}
	})
	t.Run("keyboard", func(t *testing.T) {
		app, g := startGame(t, desktopDev)
		playFromTitle(app)
		app.Advance(time.Second)
		app.Key("escape")
		app.Advance(stepTime)
		for range 4 {
			if f := g.ui.pause.Navigator.Focused(); f == g.ui.pause.Widget("quit") {
				break
			}
			app.Key("down")
			app.Advance(stepTime)
		}
		app.Key("enter")
		app.Advance(stepTime)
		if !g.confirmOpen {
			t.Fatal("Enter on quit did not ask")
		}
		if g.ui.confirm.Navigator.Focused() != g.ui.confirm.Widget("confirm_cancel") {
			t.Error("the question's focus is not on the safe answer")
		}
		app.Key("enter")
		app.Advance(stepTime)
		if g.confirmOpen || g.run == nil {
			t.Fatal("Enter on the safe answer did not keep the run")
		}
		tap(t, app, g.ui.pause, "quit")
		app.Key("escape")
		app.Advance(stepTime)
		if g.confirmOpen || !g.paused {
			t.Fatal("Escape did not take the question back")
		}
	})
	t.Run("gamepad", func(t *testing.T) {
		app, g := startGame(t, tablet)
		app.ConnectGamepad(1, "Xbox Wireless Controller")
		app.Advance(stepTime)
		press := func(b gamepad.Button) {
			app.SetGamepadButton(1, b, 1)
			app.Advance(2 * stepTime)
			app.SetGamepadButton(1, b, 0)
			app.Advance(2 * stepTime)
		}
		press(gamepad.ButtonSouth)
		press(gamepad.ButtonSouth)
		app.Advance(time.Second)
		press(gamepad.ButtonStart)
		for range 4 {
			if g.ui.pause.Navigator.Focused() == g.ui.pause.Widget("quit") {
				break
			}
			press(gamepad.ButtonDPadDown)
		}
		press(gamepad.ButtonSouth)
		if !g.confirmOpen {
			t.Fatal("South on quit did not ask")
		}
		press(gamepad.ButtonDPadDown)
		if g.ui.confirm.Navigator.Focused() != g.ui.confirm.Widget("confirm_quit") {
			t.Fatal("down did not reach the give-up button")
		}
		press(gamepad.ButtonSouth)
		if g.screen != screenTitle || len(g.prof.Best) != 0 {
			t.Fatalf("South on give up: screen %v, best %+v", g.screen, g.prof.Best)
		}
	})
}

// TestCrossingIntoAHarderTierShowsABanner walks the hero out of the courtyard's second danger tier into its third: the banner names the chapter and the new tier.
func TestCrossingIntoAHarderTierShowsABanner(t *testing.T) {
	app, g := startGame(t, desktopDev)
	spec := sim.HumanSpec(g.ui.t("you"))
	spec.Pos = sim.Vec{X: 2985}
	g.beginRun(spec, false)
	app.Advance(stepTime)
	if g.areaBanner != "" || labelText(g, "area") != "学院中庭 · 危险 2" {
		t.Fatalf("at the start: banner %q, area label %q", g.areaBanner, labelText(g, "area"))
	}
	app.KeyDown("right")
	app.Advance(time.Second)
	app.KeyUp("right")
	want := "学院中庭 · 危险 3"
	if hero(t, g).Tier != 2 || g.areaBanner != want || labelText(g, "area") != want {
		t.Fatalf("in tier %d: banner %q, area label %q, want %q", hero(t, g).Tier, g.areaBanner, labelText(g, "area"), want)
	}
	if n := nodeByID(canvasNodes(t, app), "banner-area"); n == nil || n.Label != want {
		t.Errorf("the banner's node is %+v", n)
	}
	app.Advance(bannerTime * time.Second)
	if n := nodeByID(canvasNodes(t, app), "banner-area"); n != nil {
		t.Error("the banner outstays its time")
	}
}

// TestWeaponInfoOnTouchAndController taps a phone's weapon slot and steps a tablet's tooltip with the shoulder buttons; the phone shows levels as numbers, its pips being too small to read.
func TestWeaponInfoOnTouchAndController(t *testing.T) {
	t.Run("phone", func(t *testing.T) {
		app, g := startGame(t, phone)
		g.beginRun(midRunHero(g), true)
		app.Advance(time.Second)
		tap(t, app, g.ui.hud, g.ui.ids.slots[1])
		if g.tooltipSlot != 1 || g.playClock.Seconds() >= g.tooltipUntil {
			t.Fatal("a tap on the second slot did not show its stats")
		}
		var shown bool
		app.Advance(stepTime)
		d := app.Find("game-canvas").Drawing
		for i := range d.Ops {
			op := &d.Ops[i]
			if op.Kind == core.DrawFillText && d.OpText(op) == "奥术法球  Lv2" {
				shown = true
			}
		}
		if !shown {
			t.Error("the tooltip does not name the weapon")
		}
		app.Advance(tapTooltipTime * time.Second)
		if g.playClock.Seconds() < g.tooltipUntil {
			t.Error("the tooltip outstays its time")
		}
		if _, r, _ := pipRow(float32(g.ui.hud.Widget(g.ui.ids.slots[0]).Bounds().Size.Width)); r >= minPipRadius {
			t.Errorf("a phone's level pips are %v pt, readable, but the design shows numbers", r)
		}
		var number bool
		d = app.Find("game-canvas").Drawing
		for i := range d.Ops {
			op := &d.Ops[i]
			number = number || op.Kind == core.DrawFillText && d.OpText(op) == "Lv3"
		}
		if !number {
			t.Error("the phone's slots do not show the level as a number")
		}
	})
	t.Run("tablet", func(t *testing.T) {
		app, g := startGame(t, tablet)
		if _, r, _ := pipRow(56); r < minPipRadius {
			t.Errorf("a tablet's level pips are %v pt", r)
		}
		app.ConnectGamepad(1, "Xbox Wireless Controller")
		app.Advance(stepTime)
		press := func(b gamepad.Button) {
			app.SetGamepadButton(1, b, 1)
			app.Advance(2 * stepTime)
			app.SetGamepadButton(1, b, 0)
			app.Advance(2 * stepTime)
		}
		g.beginRun(midRunHero(g), true)
		app.Advance(stepTime)
		var got []int
		for _, b := range []gamepad.Button{gamepad.ButtonRB, gamepad.ButtonRB, gamepad.ButtonLB, gamepad.ButtonLB} {
			press(b)
			got = append(got, g.tooltipSlot)
		}
		if want := []int{0, 1, 0, 3}; !slices.Equal(got, want) || g.playClock.Seconds() >= g.tooltipUntil {
			t.Errorf("the shoulder buttons stepped the tooltip through %v, want %v", got, want)
		}
	})
}

// TestPopupsNameWhatTheHeroGot checks the popups over the hero: a level-up names the weapon it raised, a new weapon its name, and a rune shard adds no bare "+1" of its own.
func TestPopupsNameWhatTheHeroGot(t *testing.T) {
	app, g := startGame(t, desktopDev)
	g.startRun()
	app.Advance(time.Second)
	h := hero(t, g)
	texts := func(evs ...sim.Event) []string {
		g.fx.popups = g.fx.popups[:0]
		for i := range evs {
			evs[i].Source = h.ID
			evs[i].Pos = h.Pos
		}
		g.handleEvents(evs)
		var out []string
		for _, p := range g.fx.popups {
			out = append(out, p.text)
		}
		return out
	}
	if got := texts(sim.Event{Kind: sim.EventPickup, Pickup: sim.PickupCandy}, sim.Event{Kind: sim.EventLevelUp, Weapon: sim.WeaponStar, Level: 3}); !slices.Equal(got, []string{"星刃 Lv3"}) {
		t.Errorf("a rune shard's level-up pops %q", got)
	}
	if got := texts(sim.Event{Kind: sim.EventNewWeapon, Weapon: sim.WeaponBubble, Level: 1}); !slices.Equal(got, []string{"获得 奥术法球"}) {
		t.Errorf("a new weapon pops %q", got)
	}
	// A rune shard that does not yet buy a level-up says how full the gauge is.
	if got := texts(sim.Event{Kind: sim.EventPickup, Pickup: sim.PickupCandy}, sim.Event{Kind: sim.EventShard, Level: 2, Amount: 5}); !slices.Equal(got, []string{"符文 2/5"}) {
		t.Errorf("a rune shard short of a level-up pops %q", got)
	}
	// A passive item says what its stacks now add to the hero; one already at its most says nothing of its own.
	pv := &g.data.Pickups.Passives
	for _, c := range []struct {
		pickup sim.PickupKind
		level  int
		want   string
	}{
		{sim.PickupVigor, 2, fmt.Sprintf("生命上限 +%d", int(math.Round(2*pv.Vigor.Step*g.data.Player.MaxHP)))},
		{sim.PickupSwift, 1, fmt.Sprintf("移速 +%d%%", int(math.Round(pv.Swift.Step*100)))},
		{sim.PickupGuard, 3, fmt.Sprintf("减伤 %d%%", int(math.Round(3*pv.Guard.Step*100)))},
		{sim.PickupRegen, 2, "回复 " + strconv.FormatFloat(math.Round(2*pv.Regen.Step*100)/100, 'f', -1, 64) + "/秒"},
	} {
		if got := texts(sim.Event{Kind: sim.EventPassive, Pickup: c.pickup, Level: c.level, Amount: 1}); !slices.Equal(got, []string{c.want}) {
			t.Errorf("%v x%d pops %q, want %q", c.pickup, c.level, got, c.want)
		}
	}
	if got := texts(sim.Event{Kind: sim.EventPassive, Pickup: sim.PickupGuard, Level: pv.Guard.Max}); len(got) != 0 {
		t.Errorf("a guard past its most pops %q", got)
	}
}

// TestBoostAndPassiveChips checks the HUD's pills: the boosts in a row just above the weapon slots and the passive items in a row above them, right-aligned to the slots, none overlapping, all inside the view, gold once at their most.
func TestBoostAndPassiveChips(t *testing.T) {
	for _, dev := range devices {
		t.Run(dev.name, func(t *testing.T) {
			app, g := startGame(t, dev)
			g.startRun()
			app.Advance(time.Second)
			h := hero(t, g)
			h.Passives = sim.Passives{sim.PassiveVigor: 1, sim.PassiveGuard: 2}
			only := g.boostChips(h)
			row := g.ui.hud.Widget(g.ui.hudID("slots")).Bounds()
			if len(only) != 2 || only[0].pickup != sim.PickupVigor || only[1].pickup != sim.PickupGuard || only[1].bounds.Origin.Y+only[1].bounds.Size.Height > row.Origin.Y {
				t.Fatalf("passives without boosts: %+v above slots at %+v; want vigor and guard in the first row", only, row)
			}
			h.Boosts = sim.Boosts{1, 1, 1, 1}
			h.Passives = sim.Passives{1, g.data.Pickups.Passives.Swift.Max, 1, 1}
			chips := g.boostChips(h)
			if len(chips) != int(sim.NumBoostKinds)+int(sim.NumPassiveKinds) {
				t.Fatalf("%d chips for every boost and passive", len(chips))
			}
			boostRow, passiveRow := chips[0].bounds.Origin.Y, chips[sim.NumBoostKinds].bounds.Origin.Y
			right := row.Origin.X + row.Size.Width
			for i, c := range chips {
				b := c.bounds
				if b.Origin.X < dev.safe.Left || b.Origin.Y < 0 || b.Origin.X+b.Size.Width > right+0.01 || b.Origin.Y+b.Size.Height > row.Origin.Y {
					t.Errorf("chip %v at %+v leaves the view or the space above the slots at %+v", c.pickup, b, row)
				}
				want := boostRow
				if i >= int(sim.NumBoostKinds) {
					want = passiveRow
				}
				if b.Origin.Y != want {
					t.Errorf("chip %v is not in its row", c.pickup)
				}
				for _, o := range chips[i+1:] {
					if overlaps(b, o.bounds) {
						t.Errorf("chips %v at %+v and %v at %+v overlap", c.pickup, b, o.pickup, o.bounds)
					}
				}
			}
			if passiveRow >= boostRow {
				t.Errorf("the passive row at %v is not above the boost row at %v", passiveRow, boostRow)
			}
			if c := chips[int(sim.NumBoostKinds)+int(sim.NumPassiveKinds)-3]; c.pickup != sim.PickupSwift || c.stacks < c.most {
				t.Errorf("swift at its most: %+v", c)
			}
		})
	}
}

// TestMagnetCountdown checks that the magnet's countdown sits left of the weapon slots, inside the view, only while a magnet pulls.
func TestMagnetCountdown(t *testing.T) {
	for _, dev := range devices {
		t.Run(dev.name, func(t *testing.T) {
			app, g := startGame(t, dev)
			g.startRun()
			app.Advance(time.Second)
			h := hero(t, g)
			if _, ok := g.magnetBounds(h); ok {
				t.Fatal("the countdown shows without a magnet")
			}
			h.MagnetTicks = 300
			b, ok := g.magnetBounds(h)
			row := g.ui.hud.Widget(g.ui.hudID("slots")).Bounds()
			if !ok || b.Origin.X+b.Size.Width > row.Origin.X || b.Origin.X < dev.safe.Left || b.Size.Height < 36 {
				t.Errorf("the countdown is at %+v beside the slots at %+v", b, row)
			}
		})
	}
}

// TestDroppedPickupsBlinkBeforeTheyVanish checks pickupFade: a drop shows fully until its last seconds, then blinks, faster at the end, or fades steadily with reduced motion; a pickup of the map and one a magnet pulls never blink.
func TestDroppedPickupsBlinkBeforeTheyVanish(t *testing.T) {
	app, g := startGame(t, desktopDev)
	_ = app
	rate := int64(g.data.World.TickRate)
	life := int64(g.data.Pickups.DropLifetime) * rate
	drop := sim.PickupState{Dropped: true, SpawnTick: 1000}
	end := drop.SpawnTick + life
	for tick := drop.SpawnTick; tick < end-expireWarning*rate; tick += 7 {
		if f := g.pickupFade(drop, tick); f != 1 {
			t.Fatalf("a fresh drop fades to %v at %d ticks", f, tick-drop.SpawnTick)
		}
	}
	// blinks counts the dim spells in the ticks from a to b.
	blinks := func(p sim.PickupState, a, b int64) int {
		n, dim := 0, false
		for tick := a; tick < b; tick++ {
			d := g.pickupFade(p, tick) < 1
			if d && !dim {
				n++
			}
			dim = d
		}
		return n
	}
	slow := blinks(drop, end-expireWarning*rate, end-2*rate)
	fast := blinks(drop, end-rate, end)
	if slow < 4 || fast < 4 {
		t.Errorf("the drop blinks %d times in its slow two seconds and %d in its last second", slow, fast)
	}
	if g.pickupFade(drop, end-expireWarning*rate) != 1 {
		t.Error("the warning does not start bright")
	}
	if n := blinks(sim.PickupState{SpawnTick: 1000}, end-expireWarning*rate, end); n != 0 {
		t.Error("a pickup of the map blinks")
	}
	if n := blinks(sim.PickupState{Dropped: true, SpawnTick: 1000, Attractor: 1}, end-expireWarning*rate, end); n != 0 {
		t.Error("a pickup a magnet pulls blinks")
	}
	on := true
	g.prof.ReduceMotion = &on
	prev := float32(1)
	for tick := end - expireWarning*rate; tick < end; tick++ {
		f := g.pickupFade(drop, tick)
		if f > prev || f < 0.3 {
			t.Fatalf("with reduced motion the drop's opacity goes from %v to %v", prev, f)
		}
		prev = f
	}
}

// TestScreenReadersReadTheHUDAndResult checks the canvas nodes: the HUD's numbers and the phone leaderboard's toggle, which a screen reader opens, and the result's texts.
func TestScreenReadersReadTheHUDAndResult(t *testing.T) {
	app, g := startGame(t, phone)
	tapStart(t, app, g)
	app.Advance(time.Second)
	nodes := canvasNodes(t, app)
	for _, id := range []string{"timer_phone", "kills_phone", "row_phone_1", "area_phone"} {
		n := nodeByID(nodes, id)
		if n == nil || n.Role != core.RoleText || n.Label != label(g.ui.hud, id).Text {
			t.Errorf("%s reads %+v", id, n)
		}
	}
	if n := nodeByID(nodes, g.ui.ids.slots[0]); n == nil || n.Label != "星刃 Lv1" {
		t.Errorf("the first weapon slot reads %+v", n)
	}
	toggle := nodeByID(nodes, boardToggle)
	if toggle == nil || toggle.Role != core.RoleButton || toggle.Expanded != core.ExpandedFalse {
		t.Fatalf("the leaderboard toggle is %+v", toggle)
	}
	app.AccessibilityAction(boardToggle, core.ActionActivate)
	app.Advance(stepTime)
	if !g.boardExpanded {
		t.Fatal("activating the toggle did not open the leaderboard")
	}
	if n := nodeByID(canvasNodes(t, app), boardToggle); n == nil || n.Expanded != core.ExpandedTrue || n.Label != g.ui.t("hud.board.collapse") {
		t.Errorf("the open leaderboard's toggle is %+v", n)
	}
	app.AccessibilityAction("pause_phone", core.ActionActivate)
	app.Advance(stepTime)
	if !g.paused {
		t.Fatal("activating the pause button did not pause")
	}
	g.setPaused(false)
	playToTheEnd(t, app, g, overwhelm(g))
	settleResult(app)
	nodes = canvasNodes(t, app)
	for _, id := range []string{"result_title", "result_score", "result_time", "result_rank", "result_kills", "result_knockouts", "result_tier", "result_killer", "result_best"} {
		// The title heads the card.
		role := core.RoleText
		if id == "result_title" {
			role = core.RoleHeader
		}
		if n := nodeByID(nodes, id); n == nil || n.Role != role || !strings.Contains(n.Label, label(g.ui.result, id).Text) {
			t.Errorf("%s reads %+v", id, n)
		}
	}
	if want := g.ui.t("result.time", l10n.Param("time", formatClock(float64(g.run.result.Ticks)/stepRate))); nodeByID(nodes, "result_time").Label != want {
		t.Errorf("the result's time reads %q, want %q", nodeByID(nodes, "result_time").Label, want)
	}
	if g.class != gameui.DevicePhone {
		t.Fatal("not a phone")
	}
}

// TestRenderReadability renders, for review under .game/shots, what this HUD adds on every device: the area banner as the hero walks into the forest, a weapon's tooltip, the hero in danger with dropped pickups blinking, and the quit question.
func TestRenderReadability(t *testing.T) {
	for _, dev := range devices {
		t.Run(dev.name, func(t *testing.T) {
			app, g := startGame(t, dev, nsgotest.TextEngine(nsgotest.PlatformTextEngine()))

			spec := midRunHero(g)
			spec.Pos = sim.Vec{X: 2985}
			g.beginRun(spec, false)
			app.KeyDown("right")
			app.Advance(700 * time.Millisecond)
			app.KeyUp("right")
			if g.areaBanner == "" {
				t.Fatal("no area banner")
			}
			g.showTooltip(1, tapTooltipTime)
			shoot(t, app, g, dev, "area")

			g.setPaused(true)
			g.askQuit()
			app.Advance(stepTime)
			shoot(t, app, g, dev, "confirm")
			g.setPaused(false)

			// Drops left behind as a strong hero steps away from the fight, drawn once one blinks dim.
			blinking := func() bool {
				view := g.cam.rect(g.viewSize())
				for i := range g.run.view.PickupCount() {
					pk := g.run.view.PickupAt(i)
					if contains(view, pk.Pos.X, pk.Pos.Y, 0) && g.pickupFade(pk, g.run.view.Tick()) < 1 {
						return true
					}
				}
				return false
			}
			strong := sim.HumanSpec(g.ui.t("you"))
			strong.Weapons = []sim.WeaponState{{Kind: sim.WeaponStar, Level: 6}, {Kind: sim.WeaponBubble, Level: 5}, {Kind: sim.WeaponZap, Level: 4}}
			g.beginRun(strong, false)
			app.Advance(10 * time.Second)
			app.KeyDown("up")
			app.Advance(time.Second)
			app.KeyUp("up")
			found := false
			for range 120 * stepRate {
				app.Advance(stepTime)
				if found = blinking(); found || g.run.overTicks > 0 {
					break
				}
			}
			if found {
				shoot(t, app, g, dev, "expiring")
			} else {
				drops, oldest := 0, int64(0)
				for i := range g.run.view.PickupCount() {
					if pk := g.run.view.PickupAt(i); pk.Dropped {
						drops++
						oldest = max(oldest, g.run.view.Tick()-pk.SpawnTick)
					}
				}
				t.Errorf("no drop blinked in view: %d drops, the oldest %d ticks, paused %v, over %d, kills %d, tick %d", drops, oldest, g.paused, g.run.overTicks, hero(t, g).Kills, g.run.view.Tick())
			}

			// A hero with a weak weapon holding their ground until the swarm wears them down.
			g.beginRun(sim.HumanSpec(g.ui.t("you")), false)
			danger := false
			for range 180 * stepRate {
				app.Advance(stepTime)
				if g.run.overTicks > 0 {
					break
				}
				if h := hero(t, g); h.HP < h.MaxHP*lowHP {
					danger = true
					break
				}
			}
			if !danger {
				t.Fatal("the hero never came into danger")
			}
			shoot(t, app, g, dev, "danger")
		})
	}
}

// TestQuittingAfterTheFallKeepsTheResult pauses in the moment between the hero's fall and the result: quitting then shows the result and records it, as the run is over, not given up.
func TestQuittingAfterTheFallKeepsTheResult(t *testing.T) {
	app, g := startGame(t, desktopDev)
	playFromTitle(app)
	app.Advance(time.Second)
	rival := overwhelm(g)
	for range 600 {
		if g.run.world.Over() {
			break
		}
		h, _ := g.run.view.Player(g.run.human)
		r, _ := g.run.view.Player(rival)
		g.run.world.SetView(g.cam.rect(g.viewSize()))
		if d := r.Pos.Sub(h.Pos); d.Len() > 20 {
			app.KeyDown("right")
		}
		app.Advance(stepTime)
		app.KeyUp("right")
	}
	if !g.run.world.Over() || g.screen != screenPlay {
		t.Fatalf("the hero did not fall in play: over %v, screen %v", g.run.world.Over(), g.screen)
	}
	g.setPaused(true)
	g.askQuit()
	if g.confirmOpen || g.screen != screenResult || len(g.prof.Best) != 1 {
		t.Fatalf("quitting after the fall: question %v, screen %v, best %+v", g.confirmOpen, g.screen, g.prof.Best)
	}
}
