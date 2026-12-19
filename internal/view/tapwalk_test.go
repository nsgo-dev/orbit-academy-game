package view

import (
	"math"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// tapAt taps the game view at pos: a finger down for one step, then up.
func tapAt(app *nsgotest.App, pos core.Point) {
	finger := app.Touch("game-view", pos)
	app.Advance(stepTime)
	finger.Lift()
}

// checkWalkedTo fails unless the hero stopped just short of the world point that was under pos when it was tapped.
func checkWalkedTo(t *testing.T, g *orbitGame, to sim.Vec) {
	t.Helper()
	h := hero(t, g)
	if g.tap.walking {
		t.Fatalf("the hero is still walking to the tapped point %v from %v", to, h.Pos)
	}
	reach := (tapArrive + 3) / g.cam.zoom(g.viewSize())
	if d := math.Hypot(h.Pos.X-to.X, h.Pos.Y-to.Y); d > reach {
		t.Errorf("the hero stopped %.2f units from the tapped point, more than %.2f", d, reach)
	}
}

// tappedPoint returns the world point under pos in the view now; the camera follows the hero, so it holds until the hero moves.
func tappedPoint(g *orbitGame, pos core.Point) sim.Vec {
	x, y := g.projection(g.viewSize(), 1).toWorld(float64(pos.X), float64(pos.Y))
	return sim.Vec{X: x, Y: y}
}

// TestTapWalksToThePoint plays on a phone: a tap on the world beyond the joystick's reach walks the hero there and stops, as does a tap under the left thumb, where the joystick floats; a drag there steers with the joystick and walks nowhere after it lifts.
func TestTapWalksToThePoint(t *testing.T) {
	app, g := startGame(t, phone)
	tapStart(t, app, g)
	if g.screen != screenPlay {
		t.Fatal("the start button did not start a run")
	}

	right := core.Point{X: 640, Y: 195}
	to := tappedPoint(g, right)
	start := hero(t, g).Pos
	tapAt(app, right)
	app.Advance(3 * time.Second)
	if moved := hero(t, g).Pos.X - start.X; moved <= 0 {
		t.Fatalf("a tap to the right moved the hero %v units across", moved)
	}
	checkWalkedTo(t, g, to)

	thumb := core.Point{X: 220, Y: 260}
	to = tappedPoint(g, thumb)
	tapAt(app, thumb)
	app.Advance(3 * time.Second)
	checkWalkedTo(t, g, to)

	finger := app.Touch("game-view", thumb)
	app.Advance(stepTime)
	finger.Move(core.Point{X: thumb.X, Y: thumb.Y - 90})
	app.Advance(stepTime)
	finger.Lift()
	app.Advance(stepTime)
	if g.tap.walking {
		t.Error("a drag on the joystick walks on to where it lifted")
	}
}

// TestHeldFingerWalksTowardIt plays on a phone: a finger held on the world beyond the joystick's reach walks the hero toward it, and the walk follows the finger as it slides.
func TestHeldFingerWalksTowardIt(t *testing.T) {
	app, g := startGame(t, phone)
	tapStart(t, app, g)
	start := hero(t, g).Pos
	at := core.Point{X: 640, Y: 120}
	finger := app.Touch("game-view", at)
	app.Advance(500 * time.Millisecond)
	if !g.tap.walking || !g.tap.held {
		t.Fatal("a held finger did not start a walk")
	}
	if h := hero(t, g).Pos; h.X <= start.X || h.Y >= start.Y {
		t.Errorf("a finger up and to the right moved the hero from %v to %v", start, h)
	}
	down := core.Point{X: 640, Y: 300}
	want := tappedPoint(g, down)
	finger.Move(down)
	app.Advance(stepTime)
	if math.Hypot(g.tap.to.X-want.X, g.tap.to.Y-want.Y) > 5 {
		t.Errorf("the walk went to %v after the finger slid, want near %v", g.tap.to, want)
	}
	finger.Lift()
	app.Advance(3 * time.Second)
	if g.tap.walking {
		t.Error("the walk did not end at the point the finger lifted from")
	}
}
