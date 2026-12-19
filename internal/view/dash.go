package view

import (
	"log"
	"math"
	"slices"

	"github.com/nsgo-dev/nsgo-game/pkg/gameui"
	"github.com/nsgo-dev/nsgo-game/pkg/input"
	"github.com/nsgo-dev/nsgo-game/pkg/sprite"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// The dash: its press, its touch button or HUD dial with the cooldown ring, its node for screen readers, the afterimages a dashing student leaves and its sound.

const (
	// actionDash is game.yaml's dash action: Space or Shift, a controller's South button, the mouse's right button, and the touch layout's dash button.
	actionDash = "dash"
	// dashControl is the touch layout's dash button and the canvas node that names the dash for screen readers.
	dashControl = "dash"
	// dashBufferSteps is how long a press of the dash waits for the dash to be ready, in steps, so a press a moment before the cooldown ends is not lost.
	dashBufferSteps = 9
	// afterimageEvery is how often a dashing student leaves an afterimage, in steps.
	afterimageEvery = 2
	// afterimageLife is how long an afterimage fades for, in seconds, and afterimageLifeReduced with reduce motion, which keeps the trail short.
	afterimageLife        = 0.3
	afterimageLifeReduced = 0.1
	// dashFlashTime is how long the dash's dial flashes as it comes ready, in seconds.
	dashFlashTime = 0.4
	// maxAfterimages caps the afterimages in flight, so a crowd of dashing students stays readable.
	maxAfterimages = 48
)

// dashGap is the least room, in points, the dash's touch button keeps above the weapon slots on a phone held upright.
const dashGap = 6

// fitDash keeps the dash's touch button clear above the weapon slots on a phone held upright, and gives it back the lift from the bottom its touch file gives it elsewhere. The touch layout scales to the smaller of the safe area's sides over its landscape reference, which upright is the width: the lift, written for the landscape phone, then scales below the slots' height on a phone under about 390 pt across, and the button sat over their top. The boosts above the slots end left of the button wherever it stands (boostChips).
func (g *orbitGame) fitDash(size core.Size, safe core.Edges) {
	if g.touch == nil {
		return
	}
	layout := g.touch.Layout()
	i := slices.IndexFunc(layout.Controls, func(c input.TouchControlSpec) bool { return c.ID == dashControl })
	if i < 0 {
		return
	}
	lift := g.dashLift
	if g.tallHUD {
		ref := layout.Reference
		scale := min(float64(size.Width-safe.Left-safe.Right)/ref.Width, float64(size.Height-safe.Top-safe.Bottom)/ref.Height)
		if layout.MaxScale > 0 {
			scale = min(scale, layout.MaxScale)
		}
		slots, slot := g.ui.hudItem("slots_phone"), g.ui.hud.Widget("slot_phone_1").(*gameui.ColorRect)
		lift = max(lift, float64(slots.Offset.Y+slot.Height+dashGap)/scale)
	}
	if c := &layout.Controls[i]; c.Offset.Y != lift {
		c.Offset.Y = lift
		if err := g.touch.SetLayout(layout); err != nil {
			log.Printf("orbitacademy: lifting the dash button: %v", err)
		}
	}
}

// dashState is the view's side of the hero's dash: a press waiting for the dash to be ready, when the dial last came ready, and the afterimages in flight.
type dashState struct {
	buffer int
	// cooling is whether the hero's dash was cooling down at the last step, so the step it comes ready flashes the dial.
	cooling bool
	readyAt float64
	images  []afterimage
}

// afterimage is a fading copy of a dashing student, left behind where it was.
type afterimage struct {
	skin string
	f    sprite.Frame
	// x, y is where its feet stood, in world units.
	x, y      float64
	flip      bool
	age, life float64
}

// queueDash presses the hero's dash: it starts on the next step the dash is ready, unless that is more than dashBufferSteps away.
func (g *orbitGame) queueDash() {
	if g.screen == screenPlay && !g.paused {
		g.dash.buffer = dashBufferSteps
	}
}

// dashPressed reports whether the hero's input this step asks for a dash.
func (g *orbitGame) dashPressed() bool { return g.dash.buffer > 0 }

// followDash runs after each world step: it lets a press that started a dash go, ages a waiting one, flashes the dial as the dash comes ready, and lays and fades the afterimages of dashing students.
func (g *orbitGame) followDash(sec float64) {
	r := g.run
	ds := &g.dash
	h, ok := r.view.Player(r.human)
	switch {
	case !ok || !h.Alive:
		ds.buffer = 0
	case h.DashTicks > 0:
		// The press was taken.
		ds.buffer = 0
	case ds.buffer > 0:
		ds.buffer--
	}
	if ok {
		if ds.cooling && h.DashCooldown == 0 {
			ds.readyAt = g.playClock.Seconds()
		}
		ds.cooling = h.DashCooldown > 0
	}
	n := 0
	for _, im := range ds.images {
		im.age += sec
		if im.age < im.life {
			ds.images[n] = im
			n++
		}
	}
	ds.images = ds.images[:n]
	if r.view.Tick()%afterimageEvery != 0 {
		return
	}
	life := afterimageLife
	if g.reduceMotion() {
		life = afterimageLifeReduced
	}
	view := g.cam.rect(g.viewSize())
	for i := range r.view.PlayerCount() {
		pl := r.view.PlayerAt(i)
		if !pl.Alive || pl.DashTicks <= 0 || !contains(view, pl.Pos.X, pl.Pos.Y, 90) || len(ds.images) >= maxAfterimages {
			continue
		}
		a, f, flip := g.playerPose(pl)
		if a == nil {
			continue
		}
		ds.images = append(ds.images, afterimage{skin: pl.Skin, f: f, x: pl.Pos.X, y: pl.Pos.Y + pl.Radius*0.55, flip: flip, life: life})
	}
}

// playerPose returns the atlas, frame and mirroring a student is drawn with now, as drawPlayer picks them.
func (g *orbitGame) playerPose(pl sim.PlayerState) (*animated, sprite.Frame, bool) {
	a := g.art.chars[pl.Skin]
	if a == nil {
		a = g.art.chars["hero"]
	}
	if a == nil {
		return nil, sprite.Frame{}, false
	}
	lk := g.looks.players[pl.ID]
	if lk == nil {
		return a, a.idle.at(0), false
	}
	c := &a.idle
	if lk.moving {
		c = &a.walk
	}
	return a, c.at(lk.t), a.mirrored(lk.right)
}

// onDash turns a dash into its burst of light, its sound and, for the hero, a light tap of haptics.
func (g *orbitGame) onDash(e *sim.Event, seen, byHero bool) {
	if seen {
		if pl, ok := g.run.view.Player(e.Source); ok {
			// Sparks thrown back along the way the student came from, and a puff of light at their feet.
			g.fx.sparksAlong(e.Pos.X, e.Pos.Y+pl.Radius*0.4, -pl.DashDir.X, -pl.DashDir.Y, 9, colorCyan, 170, 9, 0.7)
			g.fx.burst(e.Pos.X, e.Pos.Y+pl.Radius*0.5, pl.Radius*1.6, 0.25, colorCyan)
		}
	}
	switch {
	case byHero:
		g.sounds.play(sfxDash, 1)
		g.haptics.Selection()
	case seen:
		g.sounds.play(sfxDash, 1.15)
	}
}

// drawAfterimages draws the fading copies dashing students leave behind them, under everything standing on the ground: the student's frame in the player side's blue, newest strongest, with a cyan rim of light where the silhouette is baked.
func (g *orbitGame) drawAfterimages(d *core.Drawing, p projection) {
	z := float32(p.zoom)
	const k = 1.0 / silhouetteDiv
	for _, im := range g.dash.images {
		a := g.art.chars[im.skin]
		if a == nil {
			a = g.art.chars["hero"]
		}
		if a == nil || im.f.H <= 0 {
			continue
		}
		fade := float32(1 - im.age/im.life)
		x, y := p.toView(im.x, im.y)
		scale := a.height / im.f.H * z
		sx := scale
		if im.flip {
			sx = -sx
		}
		f := im.f
		d.Save()
		d.Translate(x, y)
		d.Scale(sx, scale)
		d.SetAlpha(0.6 * fade)
		d.DrawTintedImageFrom(a.src, colorAfterimage, f.X, f.Y, f.W, f.H, f.OffsetX-f.PivotX, f.OffsetY-f.PivotY, f.W, f.H)
		if a.white.Pixels != nil {
			d.SetComposite(core.CompositeLighter)
			d.SetAlpha(0.35 * fade)
			d.DrawTintedImageFrom(a.white, colorCyan, f.X*k, f.Y*k, f.W*k, f.H*k, f.OffsetX-f.PivotX, f.OffsetY-f.PivotY, f.W, f.H)
		}
		d.Restore()
	}
}

// colorAfterimage tints a dashing student's afterimages: the player side's blue.
var colorAfterimage = core.RGB(0x5fa8ff)

// dashDial is where the dash shows on screen: the touch button while the touch controls show, otherwise a dial next to the weapon slots.
type dashDial struct {
	cx, cy, r float32
	// touch is whether it is the touch button, pressed whether a finger holds it, and alpha how opaque the touch controls are.
	touch, pressed bool
	alpha          float32
}

// bounds returns the dial's square.
func (dd dashDial) bounds() core.Bounds {
	return core.Bounds{Origin: core.Point{X: core.Points(dd.cx - dd.r), Y: core.Points(dd.cy - dd.r)}, Size: core.Size{Width: core.Points(2 * dd.r), Height: core.Points(2 * dd.r)}}
}

// dashDialAt returns where the dash shows now, and false while the hero cannot dash.
func (g *orbitGame) dashDialAt(h sim.PlayerState) (dashDial, bool) {
	if !h.Alive || g.screen != screenPlay {
		return dashDial{}, false
	}
	if b := g.touch.Button(dashControl); b != nil && g.touch.Visible() && b.Radius > 0 {
		return dashDial{cx: float32(b.Center.X), cy: float32(b.Center.Y), r: b.Radius, touch: true, pressed: b.Held(), alpha: g.touch.Alpha()}, true
	}
	row := g.ui.hud.Widget(g.ui.hudID("slots"))
	first := g.ui.hud.Widget(g.ui.ids.slots[0])
	if row == nil || first == nil || first.Bounds().Size.Width <= 0 {
		return dashDial{}, false
	}
	rb, fb := row.Bounds(), first.Bounds()
	sz := float32(fb.Size.Height)
	x := float32(rb.Origin.X+rb.Size.Width) + 10
	// A slot row against the right edge, as a phone's is, leaves no room on its right: the dial goes left of it, past the magnet's place.
	if right := float32(g.viewSize().Width-g.cx.Env().SafeArea().Right) - 6; x+sz > right {
		x = float32(rb.Origin.X) - 2*(sz+10)
	}
	return dashDial{cx: x + sz/2, cy: float32(fb.Origin.Y) + sz/2, r: sz / 2, alpha: 1}, true
}

// dashReadiness returns how far the hero's dash has come back, from 0 just after a dash to 1 once it is ready, and the seconds left until it is.
func (g *orbitGame) dashReadiness(h sim.PlayerState) (k float32, left int) {
	if h.DashCooldown <= 0 {
		return 1, 0
	}
	dash, _ := g.data.DashTicks()
	k = 1 - float32(h.DashCooldown)/float32(max(1, dash+g.data.DashCooldown(h.Skin)))
	return k, int(math.Ceil(float64(h.DashCooldown) / float64(g.data.World.TickRate)))
}

// drawDash draws the dash: the touch button, or the dial next to the weapon slots with its key, each with a ring that fills as the dash comes back and turns gold once it is ready, flashing as it does.
func (g *orbitGame) drawDash(d *core.Drawing, h sim.PlayerState) {
	dd, ok := g.dashDialAt(h)
	if !ok || dd.alpha <= 0 {
		return
	}
	k, _ := g.dashReadiness(h)
	ready := k >= 1
	cx, cy, r := dd.cx, dd.cy, dd.r
	if dd.pressed {
		r *= 0.93
	}
	d.Save()
	d.SetAlpha(dd.alpha)
	if ready {
		d.Save()
		d.SetAlpha(dd.alpha * 0.55)
		drawTinted(d, g.art.mote, colorCyan, cx, cy, r*2.6, 0)
		d.Restore()
	}
	fill := colorNavyPanel
	if dd.touch {
		fill = core.RGBA(0x101a33, 0.72)
	}
	d.SetFillColor(fill).BeginPath().Ellipse(cx, cy, r, r).Fill()
	ring := r - 3
	width := max(3, r*0.1)
	d.SetLineWidth(width).SetLineCap(core.CapRound)
	if ready {
		d.SetStrokeColor(colorGold).BeginPath().Ellipse(cx, cy, ring, ring).Stroke()
	} else {
		d.SetStrokeColor(core.RGBA(0xffffff, 0.18)).BeginPath().Ellipse(cx, cy, ring, ring).Stroke()
		start := float32(-math.Pi / 2)
		d.SetStrokeColor(colorCyan).BeginPath().Arc(cx, cy, ring, start, start+k*2*math.Pi, false).Stroke()
	}
	d.SetLineCap(core.CapButt)
	icon := colorWhite
	if !ready {
		icon = core.RGBA(0xffffff, 0.45)
	}
	drawDashIcon(d, cx, cy, r*0.56, icon)
	// The dial flashes as the dash comes ready: a gold ring opening out.
	if t := float32((g.playClock.Seconds() - g.dash.readyAt) / dashFlashTime); ready && g.dash.readyAt > 0 && t < 1 {
		grow := float32(1)
		if !g.reduceMotion() {
			grow += 0.35 * t
		}
		d.SetAlpha(dd.alpha * (1 - t))
		d.SetStrokeColor(colorGold).SetLineWidth(2.5).BeginPath().Ellipse(cx, cy, r*grow, r*grow).Stroke()
	}
	d.Restore()
	if !dd.touch && (g.class == gameui.DeviceDesktop || g.class == gameui.DeviceUltrawide) {
		// The key, as the weapon slots show theirs.
		key := g.ui.t("hud.dashKey")
		font := core.Font{Size: 10, Weight: core.FontWeightBold}
		kw := d.MeasureText(key, font) + 8
		kx, ky := cx-r, cy-r
		d.SetFillColor(core.RGBA(0x0b1226, 0.9)).BeginPath().RoundRect(kx, ky, kw, 15, 4).Fill()
		d.SetStrokeColor(colorGoldDeep).SetLineWidth(1).Stroke()
		d.SetTextAlign(core.TextAlignCenter)
		d.SetTextBaseline(core.BaselineMiddle)
		d.SetFillColor(colorWhite).FillText(key, kx+kw/2, ky+8, font)
	}
}

// drawDashIcon draws the dash's glyph, size points across, centred at (cx, cy): two chevrons pointing ahead with speed lines trailing behind them.
func drawDashIcon(d *core.Drawing, cx, cy, size float32, c core.Color) {
	s := size / 2
	d.SetStrokeColor(c).SetLineWidth(max(2, size*0.14)).SetLineCap(core.CapRound).SetLineJoin(core.JoinRound)
	for _, ox := range [...]float32{-0.05, 0.42} {
		x := cx + ox*s
		d.BeginPath().MoveTo(x-0.32*s, cy-0.55*s).LineTo(x+0.18*s, cy).LineTo(x-0.32*s, cy+0.55*s).Stroke()
	}
	d.SetLineWidth(max(1.5, size*0.09))
	for i, y := range [...]float32{-0.32, 0, 0.32} {
		x0 := cx - (0.95-0.12*float32(i%2))*s
		d.BeginPath().MoveTo(x0, cy+y*s).LineTo(cx-0.6*s, cy+y*s).Stroke()
	}
	d.SetLineCap(core.CapButt).SetLineJoin(core.JoinMiter)
}

// dashNode names the dash for screen readers: a button that dashes, dimmed with the seconds left while it cools down.
func (g *orbitGame) dashNode(d *core.Drawing, h sim.PlayerState) {
	dd, ok := g.dashDialAt(h)
	if !ok {
		return
	}
	_, left := g.dashReadiness(h)
	label := g.ui.t("hud.dash")
	if left > 0 {
		label = g.ui.plural("hud.dashCooling", left)
	}
	d.Node(core.CanvasNode{ID: dashControl, TestID: dashControl, Bounds: dd.bounds(), Role: core.RoleButton, Label: label, Disabled: left > 0})
}

// dashDialHit reports whether pos falls on the dash's dial next to the weapon slots, which a click presses.
func (g *orbitGame) dashDialHit(pos core.Point) bool {
	if g.run == nil {
		return false
	}
	h, ok := g.run.view.Player(g.run.human)
	if !ok {
		return false
	}
	dd, ok := g.dashDialAt(h)
	return ok && !dd.touch && dd.bounds().Contains(pos)
}

// cameraVelocity is the velocity the camera looks ahead along: a dash's burst counts as walking its way, so the view does not lurch ahead and back.
func (g *orbitGame) cameraVelocity(h sim.PlayerState) sim.Vec {
	if h.DashTicks > 0 {
		return h.DashDir.Scale(g.data.Player.Speed)
	}
	return h.Vel
}
