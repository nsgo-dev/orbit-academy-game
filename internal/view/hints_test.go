package view

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// hintNode returns the canvas node of the hint toast on show, if any.
func hintNode(app *nsgotest.App) (core.CanvasNode, bool) {
	c := app.Find("game-canvas")
	if c.Drawing == nil {
		return core.CanvasNode{}, false
	}
	for _, n := range c.Drawing.Nodes {
		if n.ID == "hint" {
			return n, true
		}
	}
	return core.CanvasNode{}, false
}

// showing returns the hint on show, or numHints when none is.
func showing(g *orbitGame) hint {
	if len(g.toasts.queue) == 0 {
		return numHints
	}
	return g.toasts.queue[0].hint
}

// pickUp hands the view the event of the hero taking a pickup of kind k, as the world reports it.
func pickUp(g *orbitGame, k sim.PickupKind) {
	h, _ := g.run.view.Player(g.run.human)
	g.handleEvents([]sim.Event{{Kind: sim.EventPickup, Source: g.run.human, Pickup: k, Pos: h.Pos}})
}

// TestHintsShowOncePerProfile plays a first run on a phone: the first monster's spawn shows how to move on a touch screen, the first potion says what it does once its turn comes, a second potion says nothing more, another student in view and low health show theirs, each hint is read out as a polite live region, and the toast fades out after its time. A second launch on the same storage shows none of the hints seen, but still those not yet seen.
func TestHintsShowOncePerProfile(t *testing.T) {
	app, g := startGame(t, phone)
	// The hints this test does not follow count as seen, so the run's chance pickups and passing bots show none of theirs.
	tested := []hint{hintMove, pickupHint(sim.PickupHeart), hintLowHP, hintRival, pickupHint(sim.PickupMagnet)}
	g.prof.Hints = 1<<numHints - 1
	for _, h := range tested {
		g.prof.Hints &^= 1 << h
	}
	// The rival hint waits for the student added below.
	g.prof.Hints |= 1 << hintRival
	g.startRun()
	app.Advance(time.Second)
	if showing(g) != hintMove {
		t.Fatalf("the first spawn shows hint %d, want the move hint", showing(g))
	}
	n, ok := hintNode(app)
	if !ok || n.Label != g.ui.t("hint.move.touch") || n.Live != core.LiveRegionPolite || n.Bounds.Size.Width <= 0 {
		t.Fatalf("the hint's node is %+v (found %v), want the touch move hint as a polite live region", n, ok)
	}
	if !g.prof.Hints.has(hintMove) {
		t.Error("the profile does not record the move hint as shown")
	}

	pickUp(g, sim.PickupHeart)
	pickUp(g, sim.PickupHeart)
	if len(g.toasts.queue) != 2 {
		t.Fatalf("%d hints queued after two potions, want the move hint and one potion hint", len(g.toasts.queue))
	}
	app.Advance(time.Duration(toastTime * float64(time.Second)))
	if showing(g) != pickupHint(sim.PickupHeart) || g.toasts.queue[0].icon == nil {
		t.Fatalf("after the move hint the toast shows hint %d", showing(g))
	}
	if n, _ := hintNode(app); n.Label != g.ui.t("hint.pickup.heart") {
		t.Errorf("the potion hint reads %q", n.Label)
	}
	pickUp(g, sim.PickupHeart)
	if len(g.toasts.queue) != 1 {
		t.Error("a potion shows its hint again")
	}

	// A paused run holds its hint where it is.
	g.setPaused(true)
	app.Advance(2 * time.Duration(toastTime*float64(time.Second)))
	if showing(g) != pickupHint(sim.PickupHeart) {
		t.Error("the hint ran out while the run was paused")
	}
	g.setPaused(false)
	app.Advance(time.Duration(toastTime*float64(time.Second)) + time.Second)
	if _, ok := hintNode(app); ok || len(g.toasts.queue) != 0 {
		t.Fatal("the potion hint did not go away")
	}

	h := hero(t, g)
	low := h
	low.HP = h.MaxHP * 0.2
	g.watchHints(low)
	if showing(g) != hintLowHP {
		t.Errorf("low health shows hint %d", showing(g))
	}
	g.prof.Hints &^= 1 << hintRival
	g.run.world.AddPlayer(sim.PlayerSpec{Name: "赛琳", Skin: "bear", Bot: true, Personality: 1, Pos: h.Pos.Add(sim.Vec{X: 120})})
	app.Advance(stepTime)
	if len(g.toasts.queue) != 2 || g.toasts.queue[1].hint != hintRival {
		t.Errorf("another student in view did not queue the rival hint: %+v", g.toasts.queue)
	}

	again, g2 := startGame(t, phone, nsgotest.Storage(keep(app)))
	for _, seen := range tested[:len(tested)-1] {
		if !g2.prof.Hints.has(seen) {
			t.Errorf("the profile lost hint %d", seen)
		}
	}
	g2.startRun()
	again.Advance(time.Second)
	if len(g2.toasts.queue) != 0 {
		t.Fatalf("the second launch shows hint %d again", showing(g2))
	}
	pickUp(g2, sim.PickupHeart)
	if len(g2.toasts.queue) != 0 {
		t.Error("the second launch shows the potion hint again")
	}
	pickUp(g2, sim.PickupMagnet)
	if showing(g2) != pickupHint(sim.PickupMagnet) {
		t.Error("a pickup not seen before shows no hint")
	}
}

// TestMoveHintFollowsTheDevice checks that a desktop's move hint does not talk about the touch screen; its keys are on the WASD chip beside it.
func TestMoveHintFollowsTheDevice(t *testing.T) {
	app, g := startGame(t, desktopDev)
	g.startRun()
	app.Advance(time.Second)
	if n, _ := hintNode(app); n.Label != g.ui.t("hint.move.keys") {
		t.Errorf("a desktop's move hint reads %q", n.Label)
	}
}

// TestEveryHintHasText checks that every hint has its string in the catalog, both move hints included.
func TestEveryHintHasText(t *testing.T) {
	_, g := startGame(t, desktopDev)
	keys := append(hintKeys[:], "hint.move.touch")
	for _, k := range keys {
		if got := g.ui.t(k); got == "" || got == k {
			t.Errorf("hint %s has no text", k)
		}
	}
}

// TestHintBitsStayPut checks that the hints keep the bits the profiles saved them under: the pickups' hints fit below hintObjective, so a new pickup kind cannot push the later hints onto other bits, and every hint fits the saved set.
func TestHintBitsStayPut(t *testing.T) {
	if hintPickup+hint(sim.NumPickupKinds) > hintObjective {
		t.Errorf("%d pickup kinds outgrow the bits reserved for their hints (%d to %d): give the new kinds bits after the last hint instead", sim.NumPickupKinds, hintPickup, hintObjective-1)
	}
	want := map[hint]int{hintMove: 0, hintRival: 1, hintClash: 2, hintBoss: 3, hintLowHP: 4, hintTier: 5, hintPickup: 6, hintObjective: 19, hintAltar: 20, hintVault: 21, hintFinal: 22, hintShatter: 23, hintSigil: 24, hintLinger: 25, hintEvolve: 26}
	for h, bit := range want {
		if int(h) != bit {
			t.Errorf("hint %s has bit %d, saved profiles have it at %d", hintKeys[h], h, bit)
		}
	}
	if numHints > 32 {
		t.Errorf("%d hints outgrow the saved set's 32 bits", numHints)
	}
}
