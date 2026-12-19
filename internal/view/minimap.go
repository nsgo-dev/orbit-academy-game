package view

import (
	"math"
	"strings"

	"github.com/nsgo-dev/nsgo-game/pkg/gameui"
	"github.com/nsgo-dev/nsgo-game/pkg/l10n"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/orbit-academy-game/bot"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// The minimap is a round radar on the HUD, centred on the hero with north up, showing minimapRange world units around them: the other students as dots coloured by whether the hero can take them, the leader ringed in gold, bosses, elites and chests as icons, and the danger tiers' edges as rings. What lies beyond its rim clamps to the rim as a pip in its direction. It reads the sim's view each frame and keeps nothing but its reused blip list and its screen reader summary.
const (
	// minimapRange is how far from the hero the radar's rim reaches, in world units: about a screen's width each way, so the radar spans about two screens.
	minimapRange = 1000
	// phoneMapSize is the diameter of the radar a phone's map button opens, in points.
	phoneMapSize = 128
	// mapSummaryStep is what the screen reader summary rounds distances to, in world units, so it changes only as things really move.
	mapSummaryStep = 50
)

// mapToggle is the canvas node of the phone's map button, which a tap opens and closes.
const mapToggle = "map-toggle"

// blipKind is what a mark on the radar stands for.
type blipKind uint8

// Blip kinds, in the order they are drawn: landmarks under the objective's mark under chests under bosses under students.
const (
	// blipAltar and blipVault are the landmarks, dimmed once done; blipObjective is where the objective's arrow points.
	blipAltar blipKind = iota
	blipVault
	blipObjective
	blipChest
	blipElite
	blipBoss
	blipFinal
	// The other students, by the bots' own comparison of strength with the hero (bot.Strength with the hunt and flee ratios).
	blipWeaker
	blipEven
	blipStronger
	numBlipKinds
)

// mapBlip is one mark on the radar: an offset from its centre in points, or for something beyond the rim, a pip at the rim in its direction.
type mapBlip struct {
	kind   blipKind
	x, y   float32
	rim    bool
	leader bool
	// done marks a landmark already lit or opened.
	done bool
}

// Radar colours: the students the hero can take in the heal green, an even match in white, a stronger one in the danger crimson; bosses in their bar's violet, the final boss rimmed in its aura's gold.
var (
	colorMapDisc  = core.RGBA(0x101a33, 0.88)
	colorMapGrid  = core.RGBA(0xffffff, 0.12)
	colorMapFrame = core.RGBA(0xffffff, 0.28)
	colorMapTier  = core.RGBA(0xffffff, 0.32)
	colorMapArea  = core.RGBA(0xffd76a, 0.75)
	blipColors    = [numBlipKinds]core.Color{
		blipAltar:     colorAltar,
		blipVault:     colorVaultSeal,
		blipObjective: colorObjective,
		blipChest:     colorGold,
		blipElite:     colorCrimson,
		blipBoss:      colorBossBar,
		blipFinal:     colorBossBar,
		blipWeaker:    colorHeal,
		blipEven:      colorWhite,
		blipStronger:  colorDanger,
	}
)

// standing returns how a rival measures up to the hero, as the bots judge it: weaker when the hero would hunt it, stronger when the hero should keep away, even otherwise.
func standing(d *sim.Data, hero, rival *sim.PlayerState) blipKind {
	mine, theirs := bot.Strength(d, hero), bot.Strength(d, rival)
	switch {
	case mine > theirs*d.Bots.HuntRatio:
		return blipWeaker
	case theirs > mine*d.Bots.FleeRatio:
		return blipStronger
	}
	return blipEven
}

// monsterBlip returns the radar mark of a monster, and false for the swarm, which the radar leaves out.
func (g *orbitGame) monsterBlip(m *sim.MonsterState) (blipKind, bool) {
	switch {
	case m.Kind == g.finalBoss():
		return blipFinal, true
	case m.Boss:
		return blipBoss, true
	case m.Elite:
		return blipElite, true
	}
	return 0, false
}

// lerpPos returns a body's position alpha of the way from its previous step to its latest.
func lerpPos(prev, pos sim.Vec, alpha float64) sim.Vec {
	return sim.Vec{X: prev.X + (pos.X-prev.X)*alpha, Y: prev.Y + (pos.Y-prev.Y)*alpha}
}

// minimapBounds returns where the radar sits: its HUD node on a tablet and a desktop; on a phone, while its button has opened it, under the button and the leaderboard, right-aligned to the button or, where the dash button would be under it, just left of the dash button.
func (g *orbitGame) minimapBounds() (core.Bounds, bool) {
	s := g.ui
	w := s.hud.Widget(s.ids.minimap)
	if w == nil || w.Bounds().Size.Width <= 0 {
		return core.Bounds{}, false
	}
	b := w.Bounds()
	if s.class != gameui.DevicePhone {
		return b, true
	}
	if !g.mapExpanded {
		return core.Bounds{}, false
	}
	top := b.Origin.Y + b.Size.Height
	if bw := s.hud.Widget(s.ids.board); bw != nil && bw.Bounds().Size.Width > 0 {
		top = max(top, bw.Bounds().Origin.Y+bw.Bounds().Size.Height)
	}
	const size = core.Points(phoneMapSize)
	right := b.Origin.X + b.Size.Width
	// The dash button stands on the right above the boosts, where a radar under the button would reach: the radar opens left of it, so the two never meet, whether the leaderboard is open or not and whether the touch controls show or not.
	if db := g.touch.Button(dashControl); db != nil && db.Radius > 0 {
		right = min(right, db.Center.X-core.Points(db.Radius)-8)
	}
	return core.Bounds{Origin: core.Point{X: right - size, Y: top + 6}, Size: core.Size{Width: size, Height: size}}, true
}

// mapButtonBounds returns the phone's map button, or false on other devices.
func (g *orbitGame) mapButtonBounds() (core.Bounds, bool) {
	if g.ui.class != gameui.DevicePhone {
		return core.Bounds{}, false
	}
	w := g.ui.hud.Widget(g.ui.ids.minimap)
	if w == nil || w.Bounds().Size.Width <= 0 {
		return core.Bounds{}, false
	}
	return w.Bounds(), true
}

// onMap reports whether pos is on the phone's map button or the radar it opened, which a tap opens and closes.
func (g *orbitGame) onMap(pos core.Point) bool {
	if b, ok := g.mapButtonBounds(); ok && b.Contains(pos) {
		return true
	}
	if g.ui.class != gameui.DevicePhone {
		return false
	}
	b, ok := g.minimapBounds()
	return ok && b.Contains(pos)
}

// toggleMap opens or closes the phone's radar.
func (g *orbitGame) toggleMap() { g.mapExpanded = !g.mapExpanded }

// gatherBlips fills g.blips with the radar's marks around the hero at c, for a radar of radius rad points: every other student, boss and elite, in range or at the rim, every chest in range and, when none is, the nearest beyond it at the rim.
func (g *orbitGame) gatherBlips(h *sim.PlayerState, c sim.Vec, rad float32, alpha float64) {
	v := g.run.view
	scale := float64(rad) / minimapRange
	blips := g.blips[:0]
	place := func(kind blipKind, p sim.Vec) mapBlip {
		dx, dy := p.X-c.X, p.Y-c.Y
		dist := math.Hypot(dx, dy)
		if dist <= minimapRange {
			return mapBlip{kind: kind, x: float32(dx * scale), y: float32(dy * scale)}
		}
		return mapBlip{kind: kind, x: float32(dx / dist), y: float32(dy / dist), rim: true}
	}
	var leader sim.PlayerID
	if len(g.leaderboard) > 0 {
		leader = g.leaderboard[0].ID
	}
	nearChest, farChest, farDist := false, sim.Vec{}, math.Inf(1)
	for i := range v.PickupCount() {
		pk := v.PickupAt(i)
		if pk.Kind != sim.PickupBox {
			continue
		}
		p := lerpPos(pk.Prev, pk.Pos, alpha)
		if dd := p.DistSq(c); dd <= minimapRange*minimapRange {
			blips = append(blips, place(blipChest, p))
			nearChest = true
		} else if dd < farDist {
			farChest, farDist = p, dd
		}
	}
	if !nearChest && !math.IsInf(farDist, 1) {
		blips = append(blips, place(blipChest, farChest))
	}
	g.marks = v.LandmarksNear(c, minimapRange, g.marks[:0])
	for _, l := range g.marks {
		kind := blipAltar
		if l.Kind == sim.LandmarkVault {
			kind = blipVault
		}
		b := place(kind, l.Pos)
		b.done = l.Phase == sim.LandmarkDone
		blips = append(blips, b)
	}
	if o := v.Objective(); o.HasTarget {
		blips = append(blips, place(blipObjective, o.Target))
	}
	for i := range v.MonsterCount() {
		m := v.MonsterAt(i)
		if kind, ok := g.monsterBlip(&m); ok {
			blips = append(blips, place(kind, lerpPos(m.Prev, m.Pos, alpha)))
		}
	}
	for i := range v.PlayerCount() {
		p := v.PlayerAt(i)
		if p.ID == h.ID || !p.Alive {
			continue
		}
		b := place(standing(g.data, h, &p), lerpPos(p.Prev, p.Pos, alpha))
		b.leader = p.ID == leader
		blips = append(blips, b)
	}
	g.blips = blips
}

// drawMinimap draws the radar, or on a phone its button and, while open, the radar, and names them for screen readers.
func (g *orbitGame) drawMinimap(d *core.Drawing, p projection, h sim.PlayerState, alpha float64) {
	if g.run == nil || !h.Alive {
		return
	}
	if b, ok := g.mapButtonBounds(); ok {
		g.drawMapButton(d, b)
		label, expanded := g.ui.t("hud.map.expand"), core.ExpandedFalse
		if g.mapExpanded {
			label, expanded = g.ui.t("hud.map.collapse"), core.ExpandedTrue
		}
		d.Node(core.CanvasNode{ID: mapToggle, TestID: mapToggle, Bounds: b, Role: core.RoleButton, Label: label, Expanded: expanded})
	}
	b, ok := g.minimapBounds()
	if !ok {
		return
	}
	rad := float32(b.Size.Width) / 2
	cx, cy := float32(b.Origin.X)+rad, float32(b.Origin.Y)+rad
	u := rad / 80 // the size unit of the marks: 1 on a desktop's radar
	c := lerpPos(h.Prev, h.Pos, alpha)
	g.gatherBlips(&h, c, rad, alpha)
	scale := float64(rad) / minimapRange
	motion := !g.reduceMotion()

	d.SetFillColor(colorMapDisc).BeginPath().Ellipse(cx, cy, rad, rad).Fill()
	d.Save()
	d.BeginPath().Ellipse(cx, cy, rad-1, rad-1).Clip()
	// North up: a cross through the hero and a ring at half the range.
	d.SetStrokeColor(colorMapGrid).SetLineWidth(1)
	d.BeginPath().MoveTo(cx-rad, cy).LineTo(cx+rad, cy).MoveTo(cx, cy-rad).LineTo(cx, cy+rad).Ellipse(cx, cy, rad/2, rad/2).Stroke()
	// The danger tiers' edges, rings round the origin.
	ox, oy := cx-float32(c.X*scale), cy-float32(c.Y*scale)
	dist := math.Hypot(c.X, c.Y)
	for k := 1; k <= g.data.Chapter(g.chapter()).MaxTier(); k++ {
		r := float64(k) * g.data.World.TierDistance
		if math.Abs(dist-r) > minimapRange {
			continue
		}
		d.SetStrokeColor(colorMapTier).SetLineWidth(1.25*u).BeginPath().Ellipse(ox, oy, float32(r*scale), float32(r*scale)).Stroke()
	}
	// What the screen shows.
	view := p.worldRect()
	d.SetStrokeColor(colorMapFrame).SetLineWidth(1).BeginPath().Rect(cx+float32((view.Min.X-c.X)*scale), cy+float32((view.Min.Y-c.Y)*scale), float32((view.Max.X-view.Min.X)*scale), float32((view.Max.Y-view.Min.Y)*scale)).Stroke()

	// Landmarks as a gold star (an altar) or a violet block rimmed in gold (a vault), dim once done, and a cyan ring round the objective's target.
	for _, bl := range g.blips {
		if bl.rim {
			continue
		}
		x, y := cx+bl.x, cy+bl.y
		alpha := float32(1)
		if bl.done {
			alpha = 0.4
		}
		switch bl.kind {
		case blipAltar:
			d.SetFillColor(colorAltar.Faded(alpha)).BeginPath()
			for i := range 8 {
				a := float64(i)*math.Pi/4 - math.Pi/2
				r := 5.5 * u
				if i%2 == 1 {
					r = 2.2 * u
				}
				px, py := x+float32(math.Cos(a))*r, y+float32(math.Sin(a))*r
				if i == 0 {
					d.MoveTo(px, py)
				} else {
					d.LineTo(px, py)
				}
			}
			d.ClosePath().Fill()
			d.SetStrokeColor(colorNavy.Faded(alpha)).SetLineWidth(1).Stroke()
		case blipVault:
			s := 3.6 * u
			d.SetFillColor(colorVaultSeal.Faded(alpha)).BeginPath().RoundRect(x-s, y-s, 2*s, 2*s, s*0.4).Fill()
			d.SetStrokeColor(colorGold.Faded(alpha)).SetLineWidth(1.25).Stroke()
		case blipObjective:
			d.SetStrokeColor(colorObjective).SetLineWidth(1.75*u).BeginPath().Ellipse(x, y, 8*u, 8*u).Stroke()
		}
	}
	// Chests as their picture, bosses as diamonds, the students as dots batched by colour.
	chest := g.art.pickups[sim.PickupBox]
	for _, bl := range g.blips {
		if bl.kind == blipChest && !bl.rim {
			drawImage(d, chest, cx+bl.x, cy+bl.y, 11*u, 0, false)
		}
	}
	pulse := float32(0)
	if motion {
		pulse = float32(0.5 + 0.5*math.Sin(g.playClock.Seconds()*5))
	}
	for _, bl := range g.blips {
		if bl.rim {
			continue
		}
		var size float32
		var rim core.Color
		switch bl.kind {
		case blipElite:
			size, rim = 4*u, colorGold
		case blipBoss:
			size, rim = 5.5*u, colorBossRim
		case blipFinal:
			size, rim = 7*u, colorAuraGold
		default:
			continue
		}
		x, y := cx+bl.x, cy+bl.y
		if bl.kind != blipElite {
			// A halo that breathes, held still with reduced motion.
			hr := size * (1.7 + 0.35*pulse)
			d.SetFillColor(blipColors[bl.kind].Faded(0.3)).BeginPath().Ellipse(x, y, hr, hr).Fill()
		}
		d.SetFillColor(blipColors[bl.kind]).BeginPath().MoveTo(x, y-size).LineTo(x+size, y).LineTo(x, y+size).LineTo(x-size, y).ClosePath().Fill()
		d.SetStrokeColor(rim).SetLineWidth(1.25).Stroke()
	}
	dot := 3.2 * u
	for k := blipWeaker; k <= blipStronger; k++ {
		some := false
		d.BeginPath()
		for _, bl := range g.blips {
			if bl.kind == k && !bl.rim {
				d.Ellipse(cx+bl.x, cy+bl.y, dot, dot)
				some = true
			}
		}
		if some {
			d.SetFillColor(blipColors[k]).Fill()
			d.SetStrokeColor(colorNavy).SetLineWidth(1).Stroke()
		}
	}
	// The leader of the standings wears a gold ring, the hero too when they lead.
	for _, bl := range g.blips {
		if bl.leader && !bl.rim {
			d.SetStrokeColor(colorGold).SetLineWidth(1.5*u).BeginPath().Ellipse(cx+bl.x, cy+bl.y, dot+2.5*u, dot+2.5*u).Stroke()
		}
	}
	g.drawMapHero(d, h, cx, cy, u)
	d.Restore()

	d.SetStrokeColor(colorGoldDeep).SetLineWidth(1.5).BeginPath().Ellipse(cx, cy, rad-0.75, rad-0.75).Stroke()
	// North: a gold notch on the rim.
	d.SetFillColor(colorGold).BeginPath().MoveTo(cx, cy-rad-1).LineTo(cx+4*u, cy-rad+5*u).LineTo(cx-4*u, cy-rad+5*u).ClosePath().Fill()
	// What lies beyond the rim: pips pointing out at it, batched by colour.
	for k := range numBlipKinds {
		some := false
		d.BeginPath()
		for _, bl := range g.blips {
			if bl.kind != k || !bl.rim {
				continue
			}
			tip, base, half := rad-2, rad-2-6*u, 3.2*u
			px, py := bl.y, -bl.x // across the direction
			d.MoveTo(cx+bl.x*tip, cy+bl.y*tip).LineTo(cx+bl.x*base+px*half, cy+bl.y*base+py*half).LineTo(cx+bl.x*base-px*half, cy+bl.y*base-py*half).ClosePath()
			some = true
		}
		if some {
			d.SetFillColor(blipColors[k]).Fill()
			d.SetStrokeColor(colorNavy).SetLineWidth(1).Stroke()
		}
	}
	d.Node(core.CanvasNode{ID: "minimap", TestID: "minimap", Bounds: b, Role: core.RoleText, Label: g.mapSummary(&h, c)})
}

// drawMapHero draws the hero at the radar's centre, an arrow along where they face, ringed in gold when they lead the standings.
func (g *orbitGame) drawMapHero(d *core.Drawing, h sim.PlayerState, cx, cy, u float32) {
	fx, fy := float32(h.Facing.X), float32(h.Facing.Y)
	if l := float32(math.Hypot(float64(fx), float64(fy))); l > 0 {
		fx, fy = fx/l, fy/l
	} else {
		fx, fy = 0, -1
	}
	s := 5.5 * u
	px, py := -fy, fx
	d.SetFillColor(colorCyan).BeginPath().MoveTo(cx+fx*s, cy+fy*s).LineTo(cx-fx*s*0.7+px*s*0.75, cy-fy*s*0.7+py*s*0.75).LineTo(cx-fx*s*0.35, cy-fy*s*0.35).LineTo(cx-fx*s*0.7-px*s*0.75, cy-fy*s*0.7-py*s*0.75).ClosePath().Fill()
	d.SetStrokeColor(colorWhite).SetLineWidth(1.25).Stroke()
	if len(g.leaderboard) > 0 && g.leaderboard[0].ID == h.ID {
		d.SetStrokeColor(colorGold).SetLineWidth(1.5*u).BeginPath().Ellipse(cx, cy, s+3*u, s+3*u).Stroke()
	}
}

// drawMapButton draws the phone's map button: a little radar, gold-rimmed while open, with a pip at its rim toward each boss.
func (g *orbitGame) drawMapButton(d *core.Drawing, b core.Bounds) {
	r := float32(b.Size.Width) / 2
	cx, cy := float32(b.Origin.X)+r, float32(b.Origin.Y)+r
	d.SetFillColor(colorNavyPanel).BeginPath().Ellipse(cx, cy, r, r).Fill()
	edge := colorGoldDeep
	if g.mapExpanded {
		edge = colorGold
	}
	d.SetStrokeColor(edge).SetLineWidth(1.5).BeginPath().Ellipse(cx, cy, r-0.75, r-0.75).Stroke()
	d.SetStrokeColor(core.RGBA(0xffffff, 0.45)).SetLineWidth(1.25).BeginPath().Ellipse(cx, cy, r*0.55, r*0.55).MoveTo(cx-r*0.55, cy).LineTo(cx+r*0.55, cy).MoveTo(cx, cy-r*0.55).LineTo(cx, cy+r*0.55).Stroke()
	d.SetFillColor(colorCyan).BeginPath().Ellipse(cx, cy, 2.5, 2.5).Fill()
	h, ok := g.run.view.Player(g.run.human)
	if !ok {
		return
	}
	v := g.run.view
	some := false
	d.BeginPath()
	for i := range v.MonsterCount() {
		m := v.MonsterAt(i)
		if kind, ok := g.monsterBlip(&m); !ok || kind == blipElite {
			continue
		}
		dx, dy := m.Pos.X-h.Pos.X, m.Pos.Y-h.Pos.Y
		l := math.Hypot(dx, dy)
		if l < 1 {
			continue
		}
		x, y := cx+float32(dx/l)*r*0.72, cy+float32(dy/l)*r*0.72
		d.Ellipse(x, y, 3, 3)
		some = true
	}
	if some {
		d.SetFillColor(colorBossBar).Fill()
		d.SetStrokeColor(colorBossRim).SetLineWidth(1).Stroke()
	}
}

// mapSummaryKey is what the radar's screen reader summary says, so it is worded again only when that changes.
type mapSummaryKey struct {
	// rival is the nearest student's name, which for a bot is the ID of a name in the string tables, and boss the nearest boss's monster ID: IDs, so wording the key each frame allocates nothing.
	rival, boss         string
	rivalKind           blipKind
	rivalDir, bossDir   int
	rivalDist, bossDist int
	// mark is the nearest landmark not done yet, by its string key, with its direction and distance.
	mark              string
	markDir, markDist int
}

// compass names the eight directions, counterclockwise from east, as the summary says them.
var compass = [8]string{"dir.e", "dir.ne", "dir.n", "dir.nw", "dir.w", "dir.sw", "dir.s", "dir.se"}

// compassOf returns the index in compass of the direction (dx, dy) points in the world, whose y grows southward.
func compassOf(dx, dy float64) int {
	a := math.Atan2(-dy, dx)
	return (int(math.Round(a/(math.Pi/4))) + 8) % 8
}

// mapSummary returns the radar's text for screen readers: the nearest other student, how they measure up, their direction and distance, and the same for the nearest boss.
func (g *orbitGame) mapSummary(h *sim.PlayerState, c sim.Vec) string {
	v := g.run.view
	var key mapSummaryKey
	best := math.Inf(1)
	for i := range v.PlayerCount() {
		p := v.PlayerAt(i)
		if p.ID == h.ID || !p.Alive {
			continue
		}
		if dd := p.Pos.DistSq(c); dd < best {
			best = dd
			key.rival, key.rivalKind = p.Name, standing(g.data, h, &p)
			key.rivalDir, key.rivalDist = compassOf(p.Pos.X-c.X, p.Pos.Y-c.Y), roundTo(math.Sqrt(dd), mapSummaryStep)
		}
	}
	best = math.Inf(1)
	for i := range v.MonsterCount() {
		m := v.MonsterAt(i)
		if kind, ok := g.monsterBlip(&m); !ok || kind == blipElite {
			continue
		}
		if dd := m.Pos.DistSq(c); dd < best {
			best = dd
			key.boss = g.data.Monsters[m.Kind].ID
			key.bossDir, key.bossDist = compassOf(m.Pos.X-c.X, m.Pos.Y-c.Y), roundTo(math.Sqrt(dd), mapSummaryStep)
		}
	}
	best = math.Inf(1)
	for _, l := range g.marks {
		if l.Phase == sim.LandmarkDone {
			continue
		}
		if dd := l.Pos.DistSq(c); dd < best {
			best = dd
			key.mark = "landmark.altar"
			if l.Kind == sim.LandmarkVault {
				key.mark = "landmark.vault"
			}
			key.markDir, key.markDist = compassOf(l.Pos.X-c.X, l.Pos.Y-c.Y), roundTo(math.Sqrt(dd), mapSummaryStep)
		}
	}
	if g.mapSaid.valid && key == g.mapSaid.key {
		return g.mapSaid.text
	}
	t := g.ui.t
	var items []string
	if key.rival != "" {
		items = append(items, t("hud.map.rival", l10n.Param("name", g.ui.botName(key.rival)), l10n.Param("standing", t(standingKeys[key.rivalKind-blipWeaker])),
			l10n.Param("dir", t(compass[key.rivalDir])), l10n.Param("dist", key.rivalDist)))
	}
	if key.boss != "" {
		items = append(items, t("hud.map.boss", l10n.Param("name", t("monster."+key.boss)), l10n.Param("dir", t(compass[key.bossDir])), l10n.Param("dist", key.bossDist)))
	}
	if key.mark != "" {
		items = append(items, t("hud.map.landmark", l10n.Param("name", t(key.mark)), l10n.Param("dir", t(compass[key.markDir])), l10n.Param("dist", key.markDist)))
	}
	if len(items) == 0 {
		items = append(items, t("hud.map.none"))
	}
	g.mapSaid.valid, g.mapSaid.key = true, key
	g.mapSaid.text = t("hud.map", l10n.Param("items", strings.Join(items, t("hud.map.sep"))))
	return g.mapSaid.text
}

// standingKeys word a rival's standing, from blipWeaker.
var standingKeys = [3]string{"hud.map.weaker", "hud.map.even", "hud.map.stronger"}

// roundTo rounds x to the nearest multiple of step.
func roundTo(x float64, step int) int { return int(math.Round(x/float64(step))) * step }

// mapSaid is the radar's last screen reader summary and what it said.
type mapSaid struct {
	valid bool
	key   mapSummaryKey
	text  string
}
