package view

import (
	"math"
	"strconv"

	"github.com/nsgo-dev/nsgo-game/pkg/l10n"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// Guidance: what tells the player where to go and how ready they are. The landmarks stand in the world (a star altar's circle and its hold on the ground, the altar and the vault upright among the decorations), the objective line under the health bar says what to do next, an arrow at the screen's edge points to it with the distance, and from the countdown on two more lines count down to the final boss and set the hero's power beside the power it recommends.

// Guidance colours: the objective's cyan, the player side's colour, so it never reads as a threat; the altar's gold; a contested altar in the boss pink.
var (
	colorObjective = core.RGB(0x6ee7ff)
	colorAltar     = core.RGB(0xffd76a)
	colorContest   = core.RGB(0xff7aa8)
	colorVaultSeal = core.RGB(0xb64cf0)
)

// Landmark sizes in world units: how tall the altar and the vault stand, and how far round a landmark the view leaves decorations out so nothing stands on it.
const (
	altarHeight   = 132
	vaultHeight   = 104
	landmarkClear = 230
	// objectivePulse is how long the objective line glows gold after one is completed, in seconds.
	objectivePulse = 1.6
)

// guideShown is what the guidance labels show, so they are set only when it changes.
type guideShown struct {
	valid               bool
	index               int
	waiting             bool
	wait, countdown     int
	area, chapter       int
	power, starlight    int
	finalShown, glowing bool
}

// guideIDs are the guidance labels' node ids of the current device class.
func (s *screens) guideIDs() (objective, final, power string) {
	return s.hudID("objective"), s.hudID("final"), s.hudID("power")
}

// objectiveText is the objective line: the objective and its progress, or how long until the next is given, or once every one is done, the area to explore.
func (g *orbitGame) objectiveText(o sim.ObjectiveState, h sim.PlayerState) string {
	s := g.ui
	if o.Done() {
		return s.t("hud.objectiveDone", l10n.Param("area", g.areaText(h.Tier)))
	}
	if o.Waiting {
		return s.t("hud.objectiveWait", l10n.Param("time", formatClock(math.Ceil(o.At-g.run.view.Seconds()))))
	}
	return s.t("hud.objective", l10n.Param("n", o.Index+1), l10n.Param("total", o.Count), l10n.Param("text", g.objectiveName(o)))
}

// objectiveName names an objective, a tier of the chapter's map by the HUD's area line: "前往魔法森林 · 危险 2", "激活魔法森林 · 危险 3的星辉祭坛", "击败一只精英".
func (g *orbitGame) objectiveName(o sim.ObjectiveState) string {
	s := g.ui
	area := g.areaText(o.Tier)
	switch o.Kind {
	case sim.ObjectiveReach:
		return s.t("objective.reach", l10n.Param("area", area))
	case sim.ObjectiveAltar, sim.ObjectiveVault:
		if o.Tier == 0 {
			return s.t("objective." + o.Kind)
		}
		return s.t("objective."+o.Kind+"In", l10n.Param("area", area))
	}
	return s.t("objective.elite")
}

// countdownLeft returns the seconds until the final boss comes, and whether the countdown shows: from Run.CountdownSeconds before it until it comes.
func (g *orbitGame) countdownLeft() (float64, bool) {
	v := g.run.view
	left := float64(v.RunTicks()-v.Tick()) / float64(v.TickRate())
	return left, left > 0 && left <= g.data.Run.CountdownSeconds
}

// syncGuidance sets the objective line, and from the countdown on the final boss's countdown and the hero's power beside the recommended power, only when what they say changes.
func (g *orbitGame) syncGuidance(h sim.PlayerState) {
	s := g.ui
	v := g.run.view
	oid, fid, pid := s.guideIDs()
	o := v.Objective()
	sh := guideShown{valid: true, index: o.Index, waiting: o.Waiting, area: h.Tier, chapter: g.chapter(), power: h.Power, starlight: h.Starlight}
	if o.Waiting {
		sh.wait = int(math.Ceil(o.At - v.Seconds()))
	}
	left, counting := g.countdownLeft()
	sh.finalShown = counting && h.Alive
	if counting {
		sh.countdown = int(math.Ceil(left))
	}
	sh.glowing = g.playClock.Seconds() < g.objectiveGlow
	old := g.guide
	if l := label(s.hud, oid); l != nil {
		if !old.valid || sh.index != old.index || sh.waiting != old.waiting || sh.wait != old.wait || sh.chapter != old.chapter || o.Done() && sh.area != old.area {
			l.Text = g.objectiveText(o, h)
		}
		l.Color = colorObjective
		if sh.glowing {
			l.Color = colorGold
		}
	}
	if l := label(s.hud, fid); l != nil {
		l.Hidden = !sh.finalShown
		if sh.finalShown && (!old.valid || sh.countdown != old.countdown || sh.chapter != old.chapter || !old.finalShown) {
			l.Text = s.t("hud.final", l10n.Param("name", s.monsterName(g.data, g.finalBoss())), l10n.Param("time", formatClock(float64(sh.countdown))))
		}
	}
	if l := label(s.hud, pid); l != nil {
		l.Hidden = !sh.finalShown
		if sh.finalShown && (!old.valid || sh.power != old.power || sh.starlight != old.starlight || !old.finalShown) {
			l.Text = s.t("hud.power", l10n.Param("power", h.Power), l10n.Param("recommended", g.data.Run.RecommendedPower), l10n.Param("starlight", h.Starlight), l10n.Param("need", g.data.Run.RecommendedStarlight))
		}
		// Gold when the hero holds the power and the starlight the final boss asks for, the bosses' pink when they fall short of either.
		l.Color = colorGold
		if !g.ready(h) {
			l.Color = colorBossPink
		}
	}
	g.guide = sh
	if sh.finalShown {
		g.showHint(hintFinal)
	}
	if o.Index == 0 && !o.Waiting && o.HasTarget {
		g.showHint(hintObjective)
	}
}

// ready reports whether the hero holds the power and the starlight the final boss asks for.
func (g *orbitGame) ready(h sim.PlayerState) bool {
	return h.Power >= g.data.Run.RecommendedPower && h.Starlight >= g.data.Run.RecommendedStarlight
}

// landmarkImage returns the picture of a landmark as it stands: the altar, or the vault sealed or opened.
func (g *orbitGame) landmarkImage(l *sim.LandmarkState) imageRef {
	switch {
	case l.Kind == sim.LandmarkAltar:
		return g.art.altar
	case l.Phase == sim.LandmarkDone:
		return g.art.vaultOpen
	}
	return g.art.vault
}

// landmarkHeight is how tall a landmark stands, in world units.
func landmarkHeight(k sim.LandmarkKind) float32 {
	if k == sim.LandmarkAltar {
		return altarHeight
	}
	return vaultHeight
}

// nearLandmark reports whether pos lies within landmarkClear of a loaded landmark, where the view leaves decorations out.
func (g *orbitGame) nearLandmark(pos sim.Vec) bool {
	v := g.run.view
	for i := range v.LandmarkCount() {
		if v.LandmarkAt(i).Pos.DistSq(pos) < landmarkClear*landmarkClear {
			return true
		}
	}
	return false
}

// drawLandmarkGround draws what the landmarks in view lay on the ground: a star altar's circle, the size of the sim's, as a gold rune ring that turns slowly (still with reduced motion); while it is held, the hold filling round it in gold, or pink while another player contests it; lit, a warm glow. An awake vault's seal glows violet under it.
func (g *orbitGame) drawLandmarkGround(d *core.Drawing, p projection) {
	v := g.run.view
	z := float32(p.zoom)
	view := p.worldRect()
	t := g.playClock.Seconds()
	if g.reduceMotion() {
		t = 0
	}
	r := float32(g.data.Landmarks.Altar.Radius)
	for i := range v.LandmarkCount() {
		l := v.LandmarkAt(i)
		if !contains(view, l.Pos.X, l.Pos.Y, float64(r)*1.3) {
			continue
		}
		vx, vy := p.toView(l.Pos.X, l.Pos.Y)
		if l.Kind == sim.LandmarkVault {
			if l.Phase == sim.LandmarkActive {
				d.Save()
				d.SetAlpha(float32(0.4 + 0.15*math.Sin(t*4)))
				drawTinted(d, g.art.mote, colorVaultSeal, vx, vy-vaultHeight*0.35*z, vaultHeight*1.6*z, 0)
				d.Restore()
			}
			continue
		}
		rad := r * z
		d.Save()
		switch l.Phase {
		case sim.LandmarkDone:
			d.SetAlpha(0.45)
			drawTinted(d, g.art.mote, colorAltar, vx, vy, rad*2.6, 0)
			d.SetAlpha(0.6)
			drawTinted(d, g.art.ring, colorAltar, vx, vy, rad*2, 0)
		default:
			d.SetAlpha(0.22)
			drawTinted(d, g.art.mote, colorAltar, vx, vy, rad*2.4, 0)
			d.SetAlpha(0.75)
			drawTinted(d, g.art.ring, colorAltar, vx, vy, rad*2, float32(t*0.25))
			d.SetAlpha(1)
			d.SetStrokeColor(colorAltar.Faded(0.85)).SetLineWidth(max(1.5, 2*z)).BeginPath().Ellipse(vx, vy, rad, rad).Stroke()
		}
		if l.Phase == sim.LandmarkActive {
			k := float32(l.Held) / float32(max(1, v.AltarTicks(l.Holder)))
			c := colorAltar
			if l.Contested {
				c = colorContest
			}
			start := float32(-math.Pi / 2)
			d.SetAlpha(1)
			d.SetLineCap(core.CapRound)
			d.SetStrokeColor(core.RGBA(0x101a33, 0.55)).SetLineWidth(max(3, 6*z)).BeginPath().Ellipse(vx, vy, rad+4*z, rad+4*z).Stroke()
			d.SetStrokeColor(c).SetLineWidth(max(3, 6*z)).BeginPath().Arc(vx, vy, rad+4*z, start, start+k*2*math.Pi, false).Stroke()
			d.SetLineCap(core.CapButt)
		}
		d.Restore()
	}
}

// drawLandmark draws a landmark upright on its place, with a soft contact shadow; a lit altar's star and a waiting one's glow in gold, breathing unless motion is reduced.
func (g *orbitGame) drawLandmark(d *core.Drawing, p projection, l sim.LandmarkState) {
	img := g.landmarkImage(&l)
	z := float32(p.zoom)
	h := landmarkHeight(l.Kind) * z
	w := h * img.w / img.h
	x, y := p.toView(l.Pos.X, l.Pos.Y)
	d.SetFillColor(colorShadow).BeginPath().Ellipse(x, y-h*0.02, w*0.4, w*0.12).Fill()
	d.DrawImageIn(img.src, x-w/2, y-h*0.97, w, h)
	if l.Kind != sim.LandmarkAltar || l.Phase == sim.LandmarkIdle && !g.objectiveIs(l.Pos) {
		return
	}
	glow := float32(0.55)
	if !g.reduceMotion() {
		glow += float32(0.2 * math.Sin(g.playClock.Seconds()*3))
	}
	d.Save()
	d.SetComposite(core.CompositeLighter)
	d.SetAlpha(glow)
	drawTinted(d, g.art.mote, colorAltar, x, y-h*0.74, h*0.6, 0)
	d.Restore()
}

// objectiveIs reports whether the objective's arrow points at pos.
func (g *orbitGame) objectiveIs(pos sim.Vec) bool {
	o := g.run.view.Objective()
	return o.HasTarget && o.Target == pos
}

// objectiveIcon draws the objective arrow's badge icon at the origin: the landmark it leads to, small, or a cyan star for a place or an elite.
func (g *orbitGame) objectiveIcon(o sim.ObjectiveState) func(d *core.Drawing) {
	return func(d *core.Drawing) {
		if o.Landmark != 0 {
			l := sim.LandmarkState{Kind: o.Landmark}
			img := g.landmarkImage(&l)
			drawImage(d, img, 0, 0, 26*img.w/max(img.w, img.h), 0, false)
			return
		}
		d.SetFillColor(colorObjective)
		d.BeginPath()
		for i := range 8 {
			a := float64(i)*math.Pi/4 - math.Pi/2
			r := float32(9)
			if i%2 == 1 {
				r = 3.5
			}
			x, y := float32(math.Cos(a))*r, float32(math.Sin(a))*r
			if i == 0 {
				d.MoveTo(x, y)
			} else {
				d.LineTo(x, y)
			}
		}
		d.ClosePath().Fill()
	}
}

// drawObjective points to the objective's target: from the screen's edge with the distance under the badge while it is off screen, as the chest's and the bosses' arrows do, or with a cyan chevron bobbing over it once it is in view (still with reduced motion). Screen readers hear its direction and distance on the objective line.
func (g *orbitGame) drawObjective(d *core.Drawing, p projection, safe core.Edges, h sim.PlayerState) {
	if !h.Alive || g.run.world.Won() {
		return
	}
	o := g.run.view.Objective()
	if !o.HasTarget {
		return
	}
	dist := h.Pos.Dist(o.Target)
	if contains(p.worldRect(), o.Target.X, o.Target.Y, -24) {
		lift := float32(70)
		if o.Landmark != 0 {
			lift = landmarkHeight(o.Landmark) + 18
		}
		bob := float32(0)
		if !g.reduceMotion() {
			bob = float32(4 * math.Sin(g.playClock.Seconds()*4))
		}
		z := float32(p.zoom)
		x, y := p.toView(o.Target.X, o.Target.Y)
		y -= lift*z + bob
		d.SetLineCap(core.CapRound).SetLineJoin(core.JoinRound)
		d.SetStrokeColor(colorNavy).SetLineWidth(7).BeginPath().MoveTo(x-9, y-6).LineTo(x, y+4).LineTo(x+9, y-6).Stroke()
		d.SetStrokeColor(colorObjective).SetLineWidth(4).BeginPath().MoveTo(x-9, y-6).LineTo(x, y+4).LineTo(x+9, y-6).Stroke()
		d.SetLineCap(core.CapButt)
	} else {
		label := g.arrowSaid.distance(dist)
		ax, ay, ok := g.drawEdgeArrowAt(d, p, safe, o.Target, colorObjective, g.objectiveIcon(o), arrowLabelWidth(label))
		if ok {
			font := core.Font{Size: arrowLabelSize, Weight: core.FontWeightSemibold}
			d.SetTextAlign(core.TextAlignCenter)
			d.SetTextBaseline(core.BaselineMiddle)
			textOutlined(d, label, ax, ay+arrowLabelY, font, colorWhite, colorNavy, 3)
		}
	}
	if w := g.ui.hud.Widget(g.ui.hudID("objective")); w != nil && w.Bounds().Size.Width > 0 {
		b := w.Bounds()
		b.Origin.Y += b.Size.Height
		b.Size.Height = 2
		d.Node(core.CanvasNode{ID: "objective-arrow", TestID: "objective-arrow", Bounds: b, Role: core.RoleText, Label: g.arrowLabel(o.Target.Sub(h.Pos), dist)})
	}
}

// arrowSaid keeps the objective arrow's texts, so a frame makes new ones only when what they say changes: the distance under its badge, rounded to tens, and its screen reader text, the direction and the distance rounded as the radar's summary rounds them.
type arrowSaid struct {
	dist         int
	distText     string
	dir, sayDist int
	said         string
}

// distance returns the distance label for dist world units: "820".
func (a *arrowSaid) distance(dist float64) string {
	if r := roundTo(dist, 10); a.distText == "" || r != a.dist {
		a.dist, a.distText = r, strconv.Itoa(r)
	}
	return a.distText
}

// arrowLabel returns the objective arrow's screen reader text for a target off along off, dist away: "目标 东北方向 距离 800".
func (g *orbitGame) arrowLabel(off sim.Vec, dist float64) string {
	a := &g.arrowSaid
	dir, r := compassOf(off.X, off.Y), roundTo(dist, mapSummaryStep)
	if a.said == "" || dir != a.dir || r != a.sayDist {
		a.dir, a.sayDist = dir, r
		a.said = g.ui.t("hud.arrow", l10n.Param("dir", g.ui.t(compass[dir])), l10n.Param("dist", r))
	}
	return a.said
}

// watchLandmarks shows the landmarks' hints the first time one comes into view.
func (g *orbitGame) watchLandmarks() {
	v := g.run.view
	if g.prof.Hints.has(hintAltar) && g.prof.Hints.has(hintVault) {
		return
	}
	view := g.cam.rect(g.viewSize())
	for i := range v.LandmarkCount() {
		l := v.LandmarkAt(i)
		if l.Phase == sim.LandmarkDone || !contains(view, l.Pos.X, l.Pos.Y, -40) {
			continue
		}
		if l.Kind == sim.LandmarkAltar {
			g.showHint(hintAltar)
		} else {
			g.showHint(hintVault)
		}
	}
}

// landmarkEvent shows a landmark changing: a burst where an altar is lit or a vault opens, and for the hero, a sound, and on lighting an altar a popup with their starlight.
func (g *orbitGame) landmarkEvent(e *sim.Event, seen, byHero bool) {
	if e.Phase != sim.LandmarkDone {
		if byHero && e.Phase == sim.LandmarkActive {
			g.sounds.play(sfxPickup, 0.8)
			if e.Landmark == sim.LandmarkVault {
				g.sounds.play(sfxHeavy, 0.6)
			}
		}
		return
	}
	if seen {
		lift := float64(landmarkHeight(e.Landmark)) * 0.6
		g.fx.burst(e.Pos.X, e.Pos.Y-lift, 70, 0.5, colorAltar)
		g.fx.sparks(e.Pos.X, e.Pos.Y-lift, 18, colorAltar, 200, 18)
		g.fx.motes(e.Pos.X, e.Pos.Y, 14, colorAltar, 60, 16, true)
	}
	if !byHero {
		return
	}
	g.sounds.play(sfxChest, 1)
	g.haptics.Success()
	if e.Landmark != sim.LandmarkAltar {
		return
	}
	if h, ok := g.run.view.Player(g.run.human); ok {
		g.fx.rings = append(g.fx.rings, ring{player: h.ID, x: h.Pos.X, y: h.Pos.Y, color: colorAltar})
		g.fx.popup(popup{x: h.Pos.X, y: h.Pos.Y - charHeight - 26, text: g.ui.t("popup.starlight", l10n.Param("count", h.Starlight)), size: 17, color: colorAltar, life: 1.8})
	}
}

// objectiveEvent celebrates a completed objective: a popup over the hero, the chest's sound and the objective line glowing gold for a moment.
func (g *orbitGame) objectiveEvent(e *sim.Event) {
	g.objectiveGlow = g.playClock.Seconds() + objectivePulse
	g.sounds.play(sfxLevelUp, 1.2)
	g.haptics.Success()
	g.fx.popup(popup{x: e.Pos.X, y: e.Pos.Y - charHeight - 44, text: g.ui.t("popup.objective"), size: 18, color: colorObjective, life: 1.8})
}

// guideTop is the lowest the HUD's top rows reach on the left, with the objective line and, while they show, the countdown and the power, so the edge arrows keep below them.
func (g *orbitGame) guideTop() float32 {
	bottom := float32(0)
	for _, id := range [...]string{"objective", "final", "power"} {
		l := label(g.ui.hud, g.ui.hudID(id))
		if l == nil || l.Hidden {
			continue
		}
		if w := g.ui.hud.Widget(g.ui.hudID(id)); w != nil {
			b := w.Bounds()
			bottom = max(bottom, float32(b.Origin.Y+b.Size.Height))
		}
	}
	return bottom
}
