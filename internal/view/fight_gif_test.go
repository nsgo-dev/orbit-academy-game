package view

import (
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/gametest"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// gifFrameRate is how many frames a second the fight preview records.
const gifFrameRate = 15

// TestRenderFightFrames records about three seconds of a busy fight on the desktop as numbered PNG frames under .game/shots/fight/, for an animated preview of play. The hero, steered by held arrow keys as a player would, circles through the swarm. It only runs with SHOTS_GIF=1, as rendering every frame takes a while.
func TestRenderFightFrames(t *testing.T) {
	if os.Getenv("SHOTS_GIF") == "" {
		t.Skip("set SHOTS_GIF=1 to record the fight preview")
	}
	dev := desktopDev
	imgs, _ := loadResourceImages(t)
	app, g := startGame(t, dev)
	playFromTitle(app)
	app.Advance(stepTime)
	spec := sim.HumanSpec(g.ui.t("you"))
	spec.Weapons = []sim.WeaponState{{Kind: sim.WeaponStar, Level: 3}, {Kind: sim.WeaponBubble, Level: 3}, {Kind: sim.WeaponYoyo, Level: 2}}
	g.beginRun(spec, false)
	for range 200 {
		app.Advance(time.Second)
		if g.screen != screenPlay || g.run.overTicks > 0 || monstersInView(g) >= busyFight {
			break
		}
	}
	if g.screen != screenPlay || g.run.overTicks > 0 || monstersInView(g) < busyFight {
		t.Fatalf("no busy fight to record: %d monsters in view", monstersInView(g))
	}
	dir := filepath.Join(shotsDir, "fight")
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// A loop of held arrows: the hero walks a rough square through the monsters, so the orbits sweep across them.
	keys := [][]string{{"right"}, {"right", "down"}, {"down"}, {"left"}, {"left", "up"}, {"up"}}
	frames := 3 * gifFrameRate
	var held []string
	for i := range frames {
		if want := keys[i*len(keys)/frames]; fmt.Sprint(want) != fmt.Sprint(held) {
			for _, k := range held {
				app.KeyUp(k)
			}
			for _, k := range want {
				app.KeyDown(k)
			}
			held = want
		}
		app.Advance(time.Second / gifFrameRate)
		d := app.Find("game-canvas").Drawing
		if d == nil || len(d.Ops) == 0 {
			t.Fatalf("frame %d drew nothing", i)
		}
		img := gametest.RenderOps(int(dev.w), int(dev.h), d, gametest.RenderOptions{Images: imgs, Background: color.RGBA{0x10, 0x1a, 0x33, 0xff}})
		if err := gametest.WritePNG(filepath.Join(dir, fmt.Sprintf("frame_%03d.png", i)), img); err != nil {
			t.Fatal(err)
		}
	}
	for _, k := range held {
		app.KeyUp(k)
	}
	if g.screen != screenPlay || g.run.overTicks > 0 {
		t.Error("the hero fell during the recorded fight")
	}
}
