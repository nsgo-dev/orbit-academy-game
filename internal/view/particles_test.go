package view

import (
	"bytes"
	"image/color"
	"testing"

	"github.com/nsgo-dev/nsgo-game/pkg/gametest"
	"github.com/nsgo-dev/nsgo/core"
)

// drawParticlesEach draws the particles as the game first did, each inside its own Save and Restore: the reference drawParticles must match pixel for pixel.
func drawParticlesEach(g *orbitGame, d *core.Drawing, p projection) {
	z := float32(p.zoom)
	for _, pt := range g.fx.particles {
		k := pt.age / pt.life
		x, y := p.toView(pt.x, pt.y)
		d.Save()
		if pt.additive {
			d.SetComposite(core.CompositeLighter)
		}
		switch pt.kind {
		case particleSpark:
			d.SetAlpha(float32(1 - k))
			drawTinted(d, g.art.spark, pt.color, x, y, float32(pt.size)*z*float32(1-0.5*k), float32(pt.rot))
		case particleMote:
			d.SetAlpha(float32(1-k) * 0.9)
			drawTinted(d, g.art.mote, pt.color, x, y, float32(pt.size)*z, 0)
		case particleConfetti:
			d.SetAlpha(float32(min(1, (1-k)*2)))
			d.Translate(x, y)
			d.Rotate(float32(pt.rot))
			s := float32(pt.size) * z
			d.SetFillColor(pt.color).FillRect(-s, -s*0.5, 2*s, s)
		}
		d.Restore()
	}
}

// TestParticlesDrawTheSamePixels throws a cap's worth of sparks, motes (additive and not) and confetti and checks that drawParticles renders exactly the pixels drawParticlesEach does, with fewer drawing operations.
func TestParticlesDrawTheSamePixels(t *testing.T) {
	imgs, _ := loadResourceImages(t)
	_, g := startGame(t, desktopDev)
	g.startRun()
	f := &g.fx
	f.clear()
	for i := range 300 {
		x, y := f.spread()*600, f.spread()*350
		switch i % 4 {
		case 0:
			f.sparks(x, y, 3, weaponColors[i%5], 300, 6)
		case 1:
			f.motes(x, y, 3, colorViolet, 30, 10, i%8 == 1)
		case 2:
			f.confetti(x, y, 2)
		case 3:
			f.motes(x, y, 2, colorGold, 20, 14, true)
		}
	}
	f.update(0.05)
	if len(f.particles) < maxParticles/2 {
		t.Fatalf("only %d particles", len(f.particles))
	}
	p := g.projection(g.size, 1)
	render := func(draw func(*core.Drawing)) ([]byte, int) {
		d := &core.Drawing{}
		draw(d)
		img := gametest.RenderOps(int(desktopDev.w), int(desktopDev.h), d, gametest.RenderOptions{Images: imgs, Background: color.RGBA{0x80, 0x90, 0xa0, 0xff}})
		return img.Pix, len(d.Ops)
	}
	want, nEach := render(func(d *core.Drawing) { drawParticlesEach(g, d, p) })
	got, n := render(func(d *core.Drawing) { g.drawParticles(d, p) })
	if !bytes.Equal(want, got) {
		t.Error("the particles render differently from drawing each inside its own Save and Restore")
	}
	t.Logf("%d particles: %d operations, %d drawing each inside its own Save and Restore", len(f.particles), n, nEach)
	if n >= nEach*7/10 {
		t.Errorf("%d particles take %d operations, %d drawn each inside its own Save and Restore", len(f.particles), n, nEach)
	}
}
