package view

import (
	"math"

	"github.com/nsgo-dev/nsgo-game/pkg/sprite"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// The telegraphs: what the view draws so a player sees an attack or a boss coming before it lands. A boss's warning (sim.EventWarning, Data.Events.WarnSeconds ahead) shows a rune on the ground where it will appear, a violet glow along the screen's edges and an arrow at the edge pointing to the rune; a charger's wind-up draws the lane it is about to charge along; an elite wears a gold rim; a sigil shows the circle it will burst over, filling as it nears; a hero who lingers wears a ring that deepens the longer they stay.

// Telegraph colours: the bosses' pink and violet, the enemy crimson for a charge's lane, and gold, which marks the exceptional enemies (elites and the final boss).
var (
	colorBossPink  = core.RGB(0xff7aa8)
	colorWarnGlow  = core.RGB(0xb64cf0)
	colorLane      = core.RGB(0xd0204f)
	colorEliteGold = core.RGB(0xffc94a)
	// colorSigil is the falling stars' sigils and the linger's ring: the enemy crimson warmed towards gold.
	colorSigil = core.RGB(0xff5d4a)
)

// warnFadeIn is how long a warning's glow takes to fade in, in seconds.
const warnFadeIn = 0.4

// runeScale is how wide a boss's warning rune is, in boss radii.
const runeScale = 2.6

// warningProgress returns how far along warning wn is at the world's current tick and alpha of the way to the next, from 0 as it begins to 1 as the boss arrives.
func (g *orbitGame) warningProgress(wn sim.WarningState, alpha float64) float64 {
	span := float64(wn.Tick - wn.Start)
	if span <= 0 {
		return 1
	}
	return min(1, max(0, (float64(g.run.view.Tick()-wn.Start)+alpha)/span))
}

// drawWarningRunes draws, flat on the ground where each warned boss will appear, a rune that brightens and widens as its arrival nears: a violet glow and two pink rune circles turning against each other, held still with reduced motion.
func (g *orbitGame) drawWarningRunes(d *core.Drawing, p projection, alpha float64) {
	v := g.run.view
	z := float32(p.zoom)
	view := p.worldRect()
	t := g.playClock.Seconds()
	if g.reduceMotion() {
		t = 0
	}
	for i := range v.WarningCount() {
		wn := v.WarningAt(i)
		r := float32(g.data.Monsters[wn.Monster].Radius * runeScale)
		if !contains(view, wn.Pos.X, wn.Pos.Y, float64(r)) {
			continue
		}
		k := float32(g.warningProgress(wn, alpha))
		vx, vy := p.toView(wn.Pos.X, wn.Pos.Y)
		size := r * z * (0.7 + 0.3*k)
		d.Save()
		d.SetAlpha(0.35 + 0.35*k)
		drawTinted(d, g.art.mote, colorWarnGlow, vx, vy, size*2.2, 0)
		for j, spin := range [...]float64{0.8, -0.55} {
			d.Save()
			d.Translate(vx, vy)
			d.Scale(1, 0.42)
			d.SetAlpha((0.55 + 0.4*k) * (1 - 0.25*float32(j)))
			drawTinted(d, g.art.ring, colorBossPink, 0, 0, size*2*(1-0.25*float32(j)), float32(t*spin))
			d.Restore()
		}
		d.Restore()
	}
}

// drawWarningGlow draws a violet glow along the screen's edges while a boss is on its way, deepening as it nears; it beats slowly, and holds still with reduced motion.
func (g *orbitGame) drawWarningGlow(d *core.Drawing, w, h float32) {
	v := g.run.view
	if v.WarningCount() == 0 {
		return
	}
	k, fade := 0.0, 0.0
	for i := range v.WarningCount() {
		wn := v.WarningAt(i)
		k = max(k, g.warningProgress(wn, g.alpha))
		// It fades in over the warning's first moments rather than snapping on.
		fade = max(fade, min(1, (float64(v.Tick()-wn.Start)+g.alpha)/float64(v.TickRate())/warnFadeIn))
	}
	strength := float32(fade * (0.6 + 0.4*k))
	if !g.reduceMotion() {
		strength *= float32(0.75 + 0.25*math.Sin(g.playClock.Seconds()*2*math.Pi*1.5))
	}
	const bands = 5
	for i := range bands {
		inset := float32(i) * 10
		a := strength * 0.22 * float32(bands-i) / bands
		d.SetStrokeColor(colorWarnGlow.Faded(a)).SetLineWidth(20)
		d.BeginPath().Rect(inset, inset, w-2*inset, h-2*inset).Stroke()
	}
}

// drawBossArrows points from the screen's edge to each warned boss's rune and, while its arrival banner shows, to a boss that arrived off screen.
func (g *orbitGame) drawBossArrows(d *core.Drawing, p projection, safe core.Edges) {
	v := g.run.view
	if h, ok := v.Player(g.run.human); !ok || !h.Alive {
		return
	}
	icon := func(d *core.Drawing) {
		d.Save()
		d.Scale(1, 0.6)
		drawTinted(d, g.art.ring, colorBossPink, 0, 0, 30, 0)
		d.Restore()
		d.SetFillColor(colorBossPink).BeginPath().Ellipse(0, 0, 4, 4).Fill()
	}
	for i := range v.WarningCount() {
		g.drawEdgeArrow(d, p, safe, v.WarningAt(i).Pos, colorBossPink, icon)
	}
	if g.playClock.Seconds() >= g.bannerUntil {
		return
	}
	for i := range v.MonsterCount() {
		if m := v.MonsterAt(i); m.Boss {
			g.drawEdgeArrow(d, p, safe, m.Pos, colorBossPink, icon)
		}
	}
}

// drawChargeLanes draws, flat on the ground, the lane each charger in view is winding up to charge along (sim.MonsterState.Aim), as long as the charge carries it and as wide as its body: a faint band that fills from the monster outwards as the wind-up runs out, rimmed in the enemy crimson, with chevrons at its far end.
func (g *orbitGame) drawChargeLanes(d *core.Drawing, p projection, alpha float64) {
	v := g.run.view
	z := float32(p.zoom)
	view := p.worldRect()
	rate := float64(g.data.World.TickRate)
	for i := range v.MonsterCount() {
		m := v.MonsterAt(i)
		if m.Mode != sim.ModeWindup || !contains(view, m.Pos.X, m.Pos.Y, 400) {
			continue
		}
		md := &g.data.Monsters[m.Kind]
		total := max(1, math.Floor(md.Windup*rate))
		k := float32(min(1, max(0, 1-(float64(m.ModeTicks)-alpha)/total)))
		length := float32((md.ChargeSpeed*m.Speed/md.Speed*md.ChargeSeconds + m.Radius) * float64(p.zoom))
		half := float32(m.Radius) * 0.9 * z
		x, y := lerp(m.Prev, m.Pos, alpha)
		vx, vy := p.toView(x, y+m.Radius*0.6)
		d.Save()
		d.Translate(vx, vy)
		d.Rotate(float32(math.Atan2(m.Aim.Y, m.Aim.X)))
		d.SetFillColor(colorLane.Faded(0.22)).BeginPath().RoundRect(0, -half, length, 2*half, half).Fill()
		if k > 0 {
			d.SetFillColor(colorLane.Faded(0.25+0.3*k)).BeginPath().RoundRect(0, -half, max(length*k, 2*half), 2*half, half).Fill()
		}
		d.SetStrokeColor(colorLane.Faded(0.6+0.35*k)).SetLineWidth(max(1.5, 2.2*z)).BeginPath().RoundRect(0, -half, length, 2*half, half).Stroke()
		d.SetLineCap(core.CapRound).SetLineJoin(core.JoinRound)
		for c := range 2 {
			tip := length - half*0.5 - float32(c)*half*0.8
			d.BeginPath().MoveTo(tip-half*0.6, -half*0.55).LineTo(tip, 0).LineTo(tip-half*0.6, half*0.55).Stroke()
		}
		d.Restore()
	}
}

// drawEliteRings draws a gold ring on the ground under each elite in view, so it stands out of a crowd from afar.
func (g *orbitGame) drawEliteRings(d *core.Drawing, p projection, alpha float64) {
	v := g.run.view
	z := float32(p.zoom)
	view := p.worldRect()
	for i := range v.MonsterCount() {
		m := v.MonsterAt(i)
		if !m.Elite || !contains(view, m.Pos.X, m.Pos.Y, 120) {
			continue
		}
		x, y := lerp(m.Prev, m.Pos, alpha)
		vx, vy := p.toView(x, y+m.Radius*0.6)
		r := float32(m.Radius) * z
		d.Save()
		d.SetAlpha(0.35)
		drawTinted(d, g.art.mote, colorEliteGold, vx, vy, r*3.2, 0)
		d.SetAlpha(0.85)
		d.SetStrokeColor(colorEliteGold).SetLineWidth(max(1.5, 2*z)).BeginPath().Ellipse(vx, vy, r*1.45, r*0.55).Stroke()
		d.Restore()
	}
}

// drawRim draws frame f of a's silhouette in colour c just around where drawFrame draws the frame, offset a little each way, so the frame drawn over it shows a rim of c: the elites' gold rim. It draws nothing until the silhouette is baked.
func drawRim(d *core.Drawing, a *animated, f sprite.Frame, x, y, sx, sy, width float32, c core.Color) {
	if a.white.Pixels == nil {
		return
	}
	const k = 1.0 / silhouetteDiv
	for _, o := range [...][2]float32{{-1, 0}, {1, 0}, {0, -1}, {0, 1}} {
		d.Save()
		d.Translate(x+o[0]*width, y+o[1]*width)
		d.Scale(sx, sy)
		d.DrawTintedImageFrom(a.white, c, f.X*k, f.Y*k, f.W*k, f.H*k, f.OffsetX-f.PivotX, f.OffsetY-f.PivotY, f.W, f.H)
		d.Restore()
	}
}

// drawSigils draws, flat on the ground, the circle each sigil in view will burst over (sim.HazardState): a crimson disc that fills from its centre as the burst nears, its rim, and a gold rune turning inside it, held still with reduced motion. The rim is the sigil's true reach, so a body clear of it is safe.
func (g *orbitGame) drawSigils(d *core.Drawing, p projection, alpha float64) {
	v := g.run.view
	z := float32(p.zoom)
	view := p.worldRect()
	t := g.playClock.Seconds()
	if g.reduceMotion() {
		t = 0
	}
	for i := range v.HazardCount() {
		hz := v.HazardAt(i)
		if !contains(view, hz.Pos.X, hz.Pos.Y, hz.Radius) {
			continue
		}
		span := float64(hz.Tick - hz.Start)
		k := float32(1)
		if span > 0 {
			k = float32(min(1, max(0, (float64(v.Tick()-hz.Start)+alpha)/span)))
		}
		vx, vy := p.toView(hz.Pos.X, hz.Pos.Y)
		g.drawSigilMark(d, vx, vy, float32(hz.Radius)*z, 2.5*z, k, float32(t*(1+2*float64(k))))
	}
}

// drawSigilMark draws a sigil of radius r at (vx, vy): its crimson disc filled k of the way from its centre, its rim width wide and the gold rune turned by spin.
func (g *orbitGame) drawSigilMark(d *core.Drawing, vx, vy, r, width, k, spin float32) {
	d.Save()
	d.SetFillColor(colorSigil.Faded(0.12+0.1*k)).BeginPath().Ellipse(vx, vy, r, r).Fill()
	d.SetFillColor(colorSigil.Faded(0.3+0.25*k)).BeginPath().Ellipse(vx, vy, r*k, r*k).Fill()
	d.SetStrokeColor(colorSigil.Faded(0.55 + 0.4*k)).SetLineWidth(width)
	d.BeginPath().Ellipse(vx, vy, r, r).Stroke()
	d.SetAlpha(0.5 + 0.4*k)
	drawTinted(d, g.art.ring, colorEliteGold, vx, vy, r*1.5, spin)
	d.Restore()
}

// drawLingerRing draws a faint ring on the ground under the hero while they linger (sim.View.Linger), deepening and tightening as the swarm grows angrier, and beating once it is at its angriest, held steady with reduced motion.
func (g *orbitGame) drawLingerRing(d *core.Drawing, p projection, alpha float64) {
	v := g.run.view
	f := float32(v.Linger())
	h, ok := v.Player(g.run.human)
	if f <= 0 || !ok || !h.Alive {
		return
	}
	z := float32(p.zoom)
	x, y := lerp(h.Prev, h.Pos, alpha)
	vx, vy := p.toView(x, y+h.Radius*0.55)
	a := 0.2 + 0.5*f
	if f >= 1 && !g.reduceMotion() {
		a *= float32(0.8 + 0.2*math.Sin(g.playClock.Seconds()*2*math.Pi))
	}
	rx := float32(h.Radius) * z * (3.2 - 1.2*f)
	d.Save()
	d.SetStrokeColor(colorSigil.Faded(a)).SetLineWidth(3 * z)
	d.BeginPath().Ellipse(vx, vy, rx, rx*0.42).Stroke()
	d.Restore()
}
