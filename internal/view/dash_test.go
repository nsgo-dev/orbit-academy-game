package view

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/gameui"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// heroDashes advances the app step by step for d and counts the dashes the hero starts.
func heroDashes(app *nsgotest.App, g *orbitGame, d time.Duration) int {
	n := 0
	for range int(d / stepTime) {
		app.Advance(stepTime)
		if g.run == nil {
			return n
		}
		for _, e := range g.run.view.Events() {
			if e.Kind == sim.EventDash && e.Source == g.run.human {
				n++
			}
		}
	}
	return n
}

// dashCycle is how long a dash and its cooldown take.
func dashCycle(g *orbitGame) time.Duration {
	dash, cooldown := g.data.DashTicks()
	return time.Duration(dash+cooldown) * stepTime
}

// TestDashFromKeysMouseAndScreenReader dashes on a desktop with Space, Shift, the mouse's right button, a click on the dial by the weapon slots and a screen reader's activation of its node, which reads as a dimmed button while the dash cools down. A press made while the dash cools down is dropped, unless it comes a moment before the dash is ready.
func TestDashFromKeysMouseAndScreenReader(t *testing.T) {
	app, g := startGame(t, desktopDev)
	// Reduced motion has no hit-stop, which would hold the world still and stretch the cooldown in app time.
	on := true
	g.prof.ReduceMotion = &on
	playFromTitle(app)
	app.Advance(time.Second)
	if g.screen != screenPlay {
		t.Fatal("Enter did not start a run")
	}
	cycle := dashCycle(g)
	presses := []struct {
		name  string
		press func()
	}{
		{"Space", func() { app.Key("space") }},
		{"Shift", func() { app.Key("shift") }},
		{"the right mouse button", func() { app.RightClick("game-view") }},
		{"a click on the dial", func() {
			dd, ok := g.dashDialAt(hero(t, g))
			if !ok || dd.touch {
				t.Fatalf("no dial by the weapon slots: %+v", dd)
			}
			at := core.Point{X: core.Points(dd.cx), Y: core.Points(dd.cy)}
			app.MouseDownAt("game-view", at, core.MouseButtonLeft)
			app.MouseUpAt("game-view", at, core.MouseButtonLeft)
		}},
		{"the screen reader", func() { app.AccessibilityAction(dashControl, core.ActionActivate) }},
	}
	for _, p := range presses {
		node := app.Find(dashControl)
		if node.Node == nil || node.Node.Role != core.RoleButton || node.Node.Disabled || node.Node.Label != g.ui.t("hud.dash") {
			t.Fatalf("before %s: the dash's node is %+v, want an enabled button", p.name, node.Node)
		}
		p.press()
		if n := heroDashes(app, g, 3*stepTime); n != 1 {
			t.Fatalf("%s started %d dashes", p.name, n)
		}
		if node := app.Find(dashControl); node.Node == nil || !node.Node.Disabled {
			t.Fatalf("after %s the dash's node is not dimmed while it cools down", p.name)
		}
		app.Advance(cycle)
	}

	// A press during the cooldown is dropped; one a few steps before the dash is ready waits for it.
	app.Key("space")
	if n := heroDashes(app, g, stepTime); n != 1 {
		t.Fatalf("Space started %d dashes", n)
	}
	app.Key("space")
	if n := heroDashes(app, g, cycle-4*stepTime); n != 0 {
		t.Fatalf("a press early in the cooldown started %d dashes when the dash came back", n)
	}
	app.Key("space")
	if n := heroDashes(app, g, 8*stepTime); n != 1 {
		t.Fatalf("a press 4 steps before the dash was ready did not wait for it: %d dashes", n)
	}
}

// TestDashTouchButton dashes with the touch button on a phone and a tablet, which sits on the right, clear of the joystick's half of the screen, the weapon slots and the boost and passive pills above them.
func TestDashTouchButton(t *testing.T) {
	for _, dev := range []device{phone, tablet} {
		t.Run(dev.name, func(t *testing.T) {
			app, g := startGame(t, dev)
			// No hit-stop, which would stretch the cooldown in app time.
			on := true
			g.prof.ReduceMotion = &on
			g.beginRun(midRunHero(g), false)
			app.Advance(time.Second)
			h := hero(t, g)
			dd, ok := g.dashDialAt(h)
			if !ok || !dd.touch {
				t.Fatalf("no touch dash button: %+v", dd)
			}
			b := dd.bounds()
			if b.Size.Width < 44 {
				t.Errorf("the dash button is %v pt wide, under the 44 pt touch target", b.Size.Width)
			}
			if b.Origin.X < g.size.Width*0.55 {
				t.Errorf("the dash button at %v sits on the joystick's side of the screen", b)
			}
			for i := range sim.MaxWeapons {
				if w := g.ui.hud.Widget(g.ui.ids.slots[i]); w != nil && overlaps(b, w.Bounds()) {
					t.Errorf("the dash button %v covers weapon slot %d %v", b, i+1, w.Bounds())
				}
			}
			for _, c := range g.boostChips(h) {
				if overlaps(b, c.bounds) {
					t.Errorf("the dash button %v covers the %s pill %v", b, c.pickup, c.bounds)
				}
			}
			if w := g.ui.hud.Widget(g.ui.hudID("board")); w != nil && overlaps(b, w.Bounds()) {
				t.Errorf("the dash button %v covers the leaderboard %v", b, w.Bounds())
			}
			finger := app.Touch("game-view", core.Point{X: core.Points(dd.cx), Y: core.Points(dd.cy)})
			n := heroDashes(app, g, 3*stepTime)
			finger.Lift()
			if n != 1 {
				t.Fatalf("the touch button started %d dashes", n)
			}
			// Held, it dashes once, not again each time the dash comes back: it is pressed once per touch.
			app.Advance(dashCycle(g))
			finger = app.Touch("game-view", core.Point{X: core.Points(dd.cx), Y: core.Points(dd.cy)})
			if n := heroDashes(app, g, dashCycle(g)+10*stepTime); n != 1 {
				t.Fatalf("a touch held through the cooldown started %d dashes, want one", n)
			}
			finger.Lift()
		})
	}
}

// TestDashDialSitsBesideTheSlots checks the desktop's dial: right of the weapon slots, inside the view, clear of the magnet's countdown on their left.
func TestDashDialSitsBesideTheSlots(t *testing.T) {
	app, g := startGame(t, desktopDev)
	g.beginRun(midRunHero(g), false)
	app.Advance(time.Second)
	if g.class != gameui.DeviceDesktop {
		t.Fatalf("layout %s", g.class)
	}
	dd, ok := g.dashDialAt(hero(t, g))
	if !ok || dd.touch {
		t.Fatalf("no dial: %+v", dd)
	}
	b := dd.bounds()
	row := g.ui.hud.Widget(g.ui.hudID("slots")).Bounds()
	if b.Origin.X < row.Origin.X+row.Size.Width || b.Origin.X+b.Size.Width > g.size.Width {
		t.Errorf("the dial %v is not right of the slots %v inside the view", b, row)
	}
	if b.Origin.Y < row.Origin.Y || b.Origin.Y+b.Size.Height > row.Origin.Y+row.Size.Height+1 {
		t.Errorf("the dial %v is not level with the slots %v", b, row)
	}
}

// TestRenderDash renders the dash on a phone, a tablet and a desktop: ready beside the boosts and weapon slots, a dash in flight with its afterimages, and the ring filling as it cools down.
func TestRenderDash(t *testing.T) {
	for _, dev := range devices {
		t.Run(dev.name, func(t *testing.T) {
			app, g := startGame(t, dev, nsgotest.TextEngine(nsgotest.PlatformTextEngine()))
			g.beginRun(midRunHero(g), false)
			app.Advance(2500 * time.Millisecond)
			shoot(t, app, g, dev, "dashready")

			// Walk right, with the joystick on a touch screen and the arrow key on a desktop, so the dash and its trail run across the view.
			var finger *nsgotest.Finger
			if dev.idiom == core.IdiomDesktop {
				app.KeyDown("right")
			} else {
				at := core.Point{X: dev.safe.Left + 150, Y: dev.h - 150}
				finger = app.Touch("game-view", at)
				app.Advance(stepTime)
				finger.Move(core.Point{X: at.X + 80, Y: at.Y})
			}
			app.Advance(400 * time.Millisecond)
			g.queueDash()
			if n := heroDashes(app, g, 7*stepTime); n != 1 {
				t.Fatalf("%d dashes", n)
			}
			if len(g.dash.images) == 0 {
				t.Fatal("the dash left no afterimages")
			}
			shoot(t, app, g, dev, "dash")
			app.Advance(1500 * time.Millisecond)
			shoot(t, app, g, dev, "dashcool")
			if finger != nil {
				finger.Lift()
			} else {
				app.KeyUp("right")
			}
		})
	}
}
