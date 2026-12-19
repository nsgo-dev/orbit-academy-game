package view

import (
	"math"

	"github.com/nsgo-dev/nsgo-game/pkg/gameui"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// Camera spans in world units along the view's shorter side: DESIGN.md's World section shows about 420 units on phones and 520 on tablets and desktops. Measuring the shorter side keeps a phone held upright (a mobile browser does not lock the orientation outside full screen) from zooming in until the hero fills the screen.
const (
	phoneCameraHeight = 420
	wideCameraHeight  = 520
	// cameraFollow is how fast the camera closes on its target, per second: it covers 1-exp(-cameraFollow*t) of the distance in t seconds.
	cameraFollow = 7.0
	// cameraLookAhead is how far ahead of the hero the camera aims, in seconds of its velocity.
	cameraLookAhead = 0.22
)

// camera follows the hero over the world. X and Y are its centre in world units after the last step, PrevX and PrevY before it, for drawing between steps.
type camera struct {
	X, Y         float64
	PrevX, PrevY float64
	// Height is how many world units it shows along the view's shorter side: its height in landscape, its width in portrait.
	Height float64
}

// heightFor returns the camera height for a device class.
func heightFor(class gameui.DeviceClass) float64 {
	if class == gameui.DevicePhone {
		return phoneCameraHeight
	}
	return wideCameraHeight
}

// snap puts the camera on p at once.
func (c *camera) snap(p sim.Vec) {
	c.X, c.Y = p.X, p.Y
	c.PrevX, c.PrevY = p.X, p.Y
}

// follow moves the camera one step of dt seconds toward p plus look-ahead along vel.
func (c *camera) follow(p, vel sim.Vec, dt float64, lookAhead bool) {
	c.PrevX, c.PrevY = c.X, c.Y
	tx, ty := p.X, p.Y
	if lookAhead {
		tx += vel.X * cameraLookAhead
		ty += vel.Y * cameraLookAhead
	}
	k := 1 - math.Exp(-cameraFollow*dt)
	c.X += (tx - c.X) * k
	c.Y += (ty - c.Y) * k
}

// zoom returns the points per world unit for a view of the given size in points: the camera's span fits the shorter side.
func (c *camera) zoom(size core.Size) float64 {
	short := min(float64(size.Width), float64(size.Height))
	if c.Height <= 0 || short <= 0 {
		return 1
	}
	return short / c.Height
}

// rect returns the world rectangle a view of size shows with the camera at its latest position.
func (c *camera) rect(size core.Size) sim.Rect {
	z := c.zoom(size)
	hw, hh := float64(size.Width)/z/2, float64(size.Height)/z/2
	return sim.Rect{Min: sim.Vec{X: c.X - hw, Y: c.Y - hh}, Max: sim.Vec{X: c.X + hw, Y: c.Y + hh}}
}

// at returns the camera centre alpha of the way from its previous position to its latest one.
func (c *camera) at(alpha float64) (x, y float64) {
	return c.PrevX + (c.X-c.PrevX)*alpha, c.PrevY + (c.Y-c.PrevY)*alpha
}

// projection maps world points to view points for one drawn frame.
type projection struct {
	camX, camY float64
	zoom       float64
	w, h       float64
	// shakeX and shakeY offset the whole world, in view points.
	shakeX, shakeY float64
}

// toView returns where world point (x, y) lands in the view.
func (p projection) toView(x, y float64) (float32, float32) {
	return float32((x-p.camX)*p.zoom + p.w/2 + p.shakeX), float32((y-p.camY)*p.zoom + p.h/2 + p.shakeY)
}

// toWorld returns the world point under view point (x, y).
func (p projection) toWorld(x, y float64) (float64, float64) {
	return (x-p.w/2-p.shakeX)/p.zoom + p.camX, (y-p.h/2-p.shakeY)/p.zoom + p.camY
}

// worldRect returns the world rectangle the frame shows.
func (p projection) worldRect() sim.Rect {
	x0, y0 := p.toWorld(0, 0)
	x1, y1 := p.toWorld(p.w, p.h)
	return sim.Rect{Min: sim.Vec{X: x0, Y: y0}, Max: sim.Vec{X: x1, Y: y1}}
}

// contains reports whether a circle of radius r at world point (x, y) shows in r, with margin.
func contains(r sim.Rect, x, y, margin float64) bool {
	return x >= r.Min.X-margin && x <= r.Max.X+margin && y >= r.Min.Y-margin && y <= r.Max.Y+margin
}
