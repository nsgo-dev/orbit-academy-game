package view

import (
	"cmp"
	"fmt"
	"math"
	"slices"

	"github.com/nsgo-dev/nsgo-game/pkg/gameui"
	"github.com/nsgo-dev/nsgo-game/pkg/sprite"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/orbit-academy-game/bot"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// weaponArt is how a weapon kind's item is drawn: its largest side as a multiple of the item's hit radius, and how it turns.
var weaponArt = [sim.NumWeaponKinds]struct {
	size float64
	turn func(angle, clock float64) float64
}{
	// The blade points up and to the right in its image; it is turned to point along its flight.
	sim.WeaponStar:   {4.6, func(a, _ float64) float64 { return a + 3*math.Pi/4 }},
	sim.WeaponBubble: {2.5, func(_, _ float64) float64 { return 0 }},
	sim.WeaponYoyo:   {2.7, func(_, c float64) float64 { return c * 11 }},
	sim.WeaponLolly:  {3.1, func(a, c float64) float64 { return 0.18 * math.Sin(c*3+a) }},
	sim.WeaponZap:    {3.3, func(_, _ float64) float64 { return 0 }},
}

// pickupHeights are how large each pickup kind is drawn, in world units of its larger side.
var pickupHeights = [sim.NumPickupKinds]float64{
	sim.PickupCandy:  26,
	sim.PickupBox:    32,
	sim.PickupWeapon: 30,
	sim.PickupHeart:  26,
	sim.PickupMagnet: 26,
	sim.PickupMight:  28,
	sim.PickupHaste:  28,
	sim.PickupReach:  24,
	sim.PickupMulti:  28,
	sim.PickupVigor:  28,
	sim.PickupSwift:  28,
	sim.PickupGuard:  28,
	sim.PickupRegen:  28,
}

// pickupGlow is the light under each pickup kind: gold for growth, cyan for the rest.
var pickupGlow = [sim.NumPickupKinds]core.Color{
	sim.PickupCandy:  colorGold,
	sim.PickupBox:    colorGold,
	sim.PickupWeapon: colorCyan,
	sim.PickupHeart:  core.RGB(0xff8fb1),
	sim.PickupMagnet: colorCyan,
	sim.PickupMight:  core.RGB(0xff5a4a),
	sim.PickupHaste:  core.RGB(0x5ee08a),
	sim.PickupReach:  core.RGB(0xb68cff),
	sim.PickupMulti:  colorGold,
	sim.PickupVigor:  core.RGB(0xff6fae),
	sim.PickupSwift:  core.RGB(0x9fd6ff),
	sim.PickupGuard:  core.RGB(0xffa23a),
	sim.PickupRegen:  core.RGB(0xb6e34a),
}

// drawable is one thing of the y-sorted world layer.
type drawable struct {
	y    float64
	kind uint8
	i    int32
	j    int32
}

const (
	drawDecor uint8 = iota
	drawPlayer
	drawMonster
	drawPickup
	drawItem
	drawGhost
	drawLandmark
)

// drawImage draws img with its centre at (x, y) in the view, w points wide, turned by rot and mirrored when flip is set.
func drawImage(d *core.Drawing, img imageRef, x, y, w float32, rot float32, flip bool) {
	h := w * img.h / img.w
	d.Save()
	d.Translate(x, y)
	if rot != 0 {
		d.Rotate(rot)
	}
	if flip {
		d.Scale(-1, 1)
	}
	d.DrawImageIn(img.src, -w/2, -h/2, w, h)
	d.Restore()
}

// drawTinted draws a white effect image in colour c with its centre at (x, y), size points wide and turned by rot.
func drawTinted(d *core.Drawing, img imageRef, c core.Color, x, y, size, rot float32) {
	h := size * img.h / img.w
	d.Save()
	d.Translate(x, y)
	if rot != 0 {
		d.Rotate(rot)
	}
	d.DrawTintedImageIn(img.src, c, -size/2, -h/2, size, h)
	d.Restore()
}

// drawFrame draws an atlas frame with its pivot at (x, y), scaled by sx and sy (a negative sx mirrors it) and turned by rot about the pivot.
func drawFrame(d *core.Drawing, src core.ImageSource, f sprite.Frame, x, y, sx, sy, rot float32) {
	d.Save()
	d.Translate(x, y)
	if rot != 0 {
		d.Rotate(rot)
	}
	d.Scale(sx, sy)
	d.DrawImageFrom(src, f.X, f.Y, f.W, f.H, f.OffsetX-f.PivotX, f.OffsetY-f.PivotY, f.W, f.H)
	d.Restore()
}

// drawArtFrame draws frame f of a as drawFrame does, recoloured by a's tint and light when it has them (monsterTints).
func drawArtFrame(d *core.Drawing, a *animated, f sprite.Frame, x, y, sx, sy, rot float32) {
	if !a.tinted {
		drawFrame(d, a.src, f, x, y, sx, sy, rot)
		return
	}
	d.Save()
	d.Translate(x, y)
	if rot != 0 {
		d.Rotate(rot)
	}
	d.Scale(sx, sy)
	d.DrawTintedImageFrom(a.src, a.tint, f.X, f.Y, f.W, f.H, f.OffsetX-f.PivotX, f.OffsetY-f.PivotY, f.W, f.H)
	d.SetComposite(core.CompositeLighter)
	d.DrawTintedImageFrom(a.src, a.light, f.X, f.Y, f.W, f.H, f.OffsetX-f.PivotX, f.OffsetY-f.PivotY, f.W, f.H)
	d.Restore()
}

// drawFlash draws frame f of a's white silhouette where drawFrame draws the frame, at alpha: the white hit flash. It draws nothing until the silhouette is baked.
func drawFlash(d *core.Drawing, a *animated, f sprite.Frame, x, y, sx, sy, rot, alpha float32) {
	if alpha <= 0 || a.white.Pixels == nil {
		return
	}
	const k = 1.0 / silhouetteDiv
	d.Save()
	d.SetAlpha(min(1, alpha))
	d.Translate(x, y)
	if rot != 0 {
		d.Rotate(rot)
	}
	d.Scale(sx, sy)
	d.DrawImageFrom(a.white, f.X*k, f.Y*k, f.W*k, f.H*k, f.OffsetX-f.PivotX, f.OffsetY-f.PivotY, f.W, f.H)
	d.Restore()
}

// flashAlpha is how strongly a body flashes white with ticks of its hit flash left: full on the hit, fading out over the flash.
func (g *orbitGame) flashAlpha(ticks int) float32 {
	total := max(1, math.Round(g.data.Player.HitFlashSeconds*float64(g.data.World.TickRate)))
	return 0.9 * float32(min(1, float64(ticks)/total))
}

func lerp(a, b sim.Vec, t float64) (float64, float64) {
	return a.X + (b.X-a.X)*t, a.Y + (b.Y-a.Y)*t
}

// drawWorld draws the world as projection p shows it, alpha of the way between the last two steps.
func (g *orbitGame) drawWorld(d *core.Drawing, p projection, alpha float64) {
	r := g.run
	v := r.view
	view := p.worldRect()
	z := float32(p.zoom)

	g.drawGround(d, p, view)

	// Flat decorations lie on the ground under everything.
	for i := range v.ChunkCount() {
		c := v.ChunkAt(i)
		hidden := g.hiddenLandmarks(&c)
		for j, dec := range c.DecorationList() {
			id := g.data.Chunks.Kinds[dec.Kind].ID
			look := decorKinds[id]
			if !look.flat || hidden&(1<<j) != 0 || !contains(view, dec.Pos.X, dec.Pos.Y, 120) {
				continue
			}
			img := g.art.decor[id][g.chapter()]
			x, y := p.toView(dec.Pos.X, dec.Pos.Y)
			w := float32(float64(look.height)*dec.Scale) * z * img.w / max(img.w, img.h)
			d.SetAlpha(0.85)
			drawImage(d, img, x, y, w, 0, dec.Flip)
			d.SetAlpha(1)
		}
	}

	// The landmarks' circles and seals lie on the ground.
	g.drawLandmarkGround(d, p)

	// Level-up rune circles glow on the ground under their player.
	for _, rg := range g.fx.rings {
		g.drawRing(d, p, rg)
	}

	// Shattered weapon items growing back, faint under everything standing.
	for i := range v.RegrowingCount() {
		if it := v.RegrowingAt(i); contains(view, it.Pos.X, it.Pos.Y, 60) {
			g.drawRegrowing(d, p, it, alpha)
		}
	}

	// What is coming is told on the ground: the runes of bosses on their way, the gold rings under elites, the lanes of charges winding up, the sigils about to burst and the ring of a hero who lingers.
	g.drawWarningRunes(d, p, alpha)
	g.drawEliteRings(d, p, alpha)
	g.drawChargeLanes(d, p, alpha)
	g.drawSigils(d, p, alpha)
	g.drawLingerRing(d, p, alpha)
	// The evolved weapons' waves and meteor marks lie on the ground too.
	g.drawEffectGround(d, p, alpha)

	// The final boss's aura glows on the ground under it.
	final := g.finalBoss()
	for i := range v.MonsterCount() {
		if m := v.MonsterAt(i); m.Kind == final && contains(view, m.Pos.X, m.Pos.Y, 200) {
			g.drawFinalAura(d, p, m, alpha)
		}
	}

	// Contact shadows.
	d.SetFillColor(colorShadow)
	for i := range v.PlayerCount() {
		pl := v.PlayerAt(i)
		if !pl.Alive {
			continue
		}
		x, y := lerp(pl.Prev, pl.Pos, alpha)
		vx, vy := p.toView(x, y+pl.Radius*0.55)
		d.BeginPath().Ellipse(vx, vy, float32(pl.Radius)*1.15*z, float32(pl.Radius)*0.42*z).Fill()
	}
	for i := range v.MonsterCount() {
		m := v.MonsterAt(i)
		if !contains(view, m.Pos.X, m.Pos.Y, 80) {
			continue
		}
		x, y := lerp(m.Prev, m.Pos, alpha)
		vx, vy := p.toView(x, y+m.Radius*0.6)
		d.BeginPath().Ellipse(vx, vy, float32(m.Radius)*1.1*z, float32(m.Radius)*0.4*z).Fill()
	}

	// Dashing students leave fading afterimages on the ground behind them.
	g.drawAfterimages(d, p)

	// The y-sorted layer.
	list := g.drawables[:0]
	for i := range v.ChunkCount() {
		c := v.ChunkAt(i)
		hidden := g.hiddenLandmarks(&c)
		for j, dec := range c.DecorationList() {
			if decorKinds[g.data.Chunks.Kinds[dec.Kind].ID].flat || hidden&(1<<j) != 0 || !contains(view, dec.Pos.X, dec.Pos.Y, 220) {
				continue
			}
			list = append(list, drawable{y: dec.Pos.Y, kind: drawDecor, i: int32(i), j: int32(j)})
		}
	}
	for i := range v.LandmarkCount() {
		if l := v.LandmarkAt(i); contains(view, l.Pos.X, l.Pos.Y, 220) {
			list = append(list, drawable{y: l.Pos.Y, kind: drawLandmark, i: int32(i)})
		}
	}
	for i := range v.PlayerCount() {
		pl := v.PlayerAt(i)
		if pl.Alive && contains(view, pl.Pos.X, pl.Pos.Y, 90) {
			list = append(list, drawable{y: pl.Pos.Y + pl.Radius*0.55, kind: drawPlayer, i: int32(i)})
		}
	}
	for i := range v.MonsterCount() {
		m := v.MonsterAt(i)
		if contains(view, m.Pos.X, m.Pos.Y, 150) {
			list = append(list, drawable{y: m.Pos.Y + m.Radius*0.6, kind: drawMonster, i: int32(i)})
		}
	}
	for i := range v.PickupCount() {
		pk := v.PickupAt(i)
		if contains(view, pk.Pos.X, pk.Pos.Y, 40) {
			list = append(list, drawable{y: pk.Pos.Y + pk.Radius, kind: drawPickup, i: int32(i)})
		}
	}
	for i := range v.ItemCount() {
		it := v.ItemAt(i)
		if contains(view, it.Pos.X, it.Pos.Y, 60) {
			list = append(list, drawable{y: it.Pos.Y + it.Radius, kind: drawItem, i: int32(i)})
		}
	}
	for i, gh := range g.fx.ghosts {
		list = append(list, drawable{y: gh.y, kind: drawGhost, i: int32(i)})
	}
	slices.SortStableFunc(list, func(a, b drawable) int { return cmp.Compare(a.y, b.y) })
	g.drawables = list
	for _, it := range list {
		switch it.kind {
		case drawDecor:
			c := v.ChunkAt(int(it.i))
			g.drawDecor(d, p, c.Tier, c.DecorationList()[it.j])
		case drawPlayer:
			g.drawPlayer(d, p, v.PlayerAt(int(it.i)), alpha)
		case drawMonster:
			g.drawMonster(d, p, v.MonsterAt(int(it.i)), alpha)
		case drawPickup:
			g.drawPickup(d, p, v.PickupAt(int(it.i)), alpha)
		case drawItem:
			g.drawItem(d, p, v.ItemAt(int(it.i)), alpha)
		case drawGhost:
			g.drawGhost(d, p, g.fx.ghosts[it.i])
		case drawLandmark:
			g.drawLandmark(d, p, v.LandmarkAt(int(it.i)))
		}
	}

	g.drawMonsterBars(d, p, alpha)

	// Light: weapon trails and zaps add onto what is under them; bursts flash over it.
	d.Save()
	d.SetComposite(core.CompositeLighter)
	g.drawTrails(d, p, alpha)
	for _, bl := range g.fx.bolts {
		g.drawBolt(d, p, bl)
	}
	g.drawEffectLight(d, p, alpha)
	d.Restore()
	g.drawEffectSolid(d, p, alpha)
	for _, b := range g.fx.bursts {
		t := b.age / b.life
		x, y := p.toView(b.x, b.y)
		size := float32(b.radius*(0.6+0.9*t)) * z * 2
		d.SetAlpha(float32(1-t) * 0.75)
		drawTinted(d, g.art.mote, b.color, x, y, size, 0)
		d.SetStrokeColor(b.color).SetLineWidth(2.5*z*float32(1-t)).BeginPath().Ellipse(x, y, size*0.42, size*0.42).Stroke()
	}
	d.SetAlpha(1)
	g.drawSmears(d, p, alpha)
	g.drawImpacts(d, p)
	g.drawParticles(d, p)
}

// drawImpacts draws each hit's burst at its contact point: a flash, a ring opening out, and streaks of light thrown along the weapon's motion, white cored over the weapon's colour; a defeat's streaks go all round and its flash is fuller.
func (g *orbitGame) drawImpacts(d *core.Drawing, p projection) {
	z := float32(p.zoom)
	d.SetLineCap(core.CapRound)
	for _, im := range g.fx.impacts {
		t := im.age / im.life
		fade := float32(1 - t)
		x, y := p.toView(im.x, im.y)
		size := float32(im.size) * z
		// The flash: brightest at the hit and gone in a few frames, small enough that a crowd of kills does not wash the hero out.
		if flash := 1 - t/0.4; flash > 0 {
			d.SetAlpha(float32(flash) * 0.85)
			k := float32(0.5)
			if im.kill {
				k = 0.6
			}
			drawTinted(d, g.art.mote, colorWhite, x, y, size*k*(1+0.5*float32(t)), 0)
		}
		r := size * float32(0.25+0.6*math.Sqrt(t))
		d.SetAlpha(fade * 0.85)
		d.SetStrokeColor(im.color).SetLineWidth(max(1, 3*z*fade)).BeginPath().Ellipse(x, y, r, r*0.8).Stroke()
		// Streaks fly out from the contact point, longest early, shrinking to their tips as they fade.
		base := math.Atan2(im.dy, im.dx)
		seed := im.seed | 1
		next := func() float64 {
			seed ^= seed << 13
			seed ^= seed >> 17
			seed ^= seed << 5
			return float64(seed) / (1 << 32)
		}
		ease := 1 - (1-t)*(1-t)
		for pass := range 2 {
			c, w := im.color, 4*z*fade+1
			if pass == 1 {
				c, w = colorWhite, 1.6*z*fade+0.4
			}
			d.SetStrokeColor(c).SetLineWidth(w).BeginPath()
			s := seed
			for i := range im.streaks {
				a := base + (next()*2-1)*0.75
				if im.kill {
					a = base + (float64(i)+next()*0.6)*2*math.Pi/float64(im.streaks)
				}
				l := im.size * (0.6 + 0.7*next())
				from := l * (0.15 + 0.85*ease)
				to := from + l*0.7*(1-t)
				ca, sa := math.Cos(a), math.Sin(a)
				x0, y0 := p.toView(im.x+ca*from, im.y+sa*from)
				x1, y1 := p.toView(im.x+ca*to, im.y+sa*to)
				d.MoveTo(x0, y0).LineTo(x1, y1)
			}
			d.Stroke()
			seed = s
		}
	}
	d.SetAlpha(1)
}

// drawSmears draws the bright slash along a weapon's trail where it just connected: a wide stroke in its colour under a white core, over the head of its orbit, fading in smearTime.
func (g *orbitGame) drawSmears(d *core.Drawing, p projection, alpha float64) {
	v := g.run.view
	z := float32(p.zoom)
	d.SetLineCap(core.CapRound).SetLineJoin(core.JoinRound)
	for k, tr := range g.looks.trails {
		if tr.smear <= 0 || tr.n < 2 {
			continue
		}
		owner, ok := v.Player(k.owner)
		if !ok || !owner.Alive {
			continue
		}
		ox, oy := lerp(owner.Prev, owner.Pos, alpha)
		n := min(tr.n, smearLen)
		for i := 1; i < n; i++ {
			if tr.off[i-1].Sub(tr.off[i]).LenSq() > 60*60 {
				n = i
				break
			}
		}
		if n < 2 {
			continue
		}
		s := float32(tr.smear)
		for pass := range 2 {
			c, w := weaponColors[tr.kind], 10*z*s+2
			if pass == 1 {
				c, w = colorWhite, 4*z*s+1
			}
			d.SetAlpha(0.85 * s)
			d.SetStrokeColor(c).SetLineWidth(w).BeginPath()
			for i := range n {
				x, y := p.toView(ox+tr.off[i].X, oy+tr.off[i].Y)
				if i == 0 {
					d.MoveTo(x, y)
				} else {
					d.LineTo(x, y)
				}
			}
			d.Stroke()
		}
	}
	d.SetAlpha(1)
}

// smearLen is how many of a trail's points, newest first, a slash smear covers.
const smearLen = 5

// drawGround tiles the chapter's ground texture over the view.
func (g *orbitGame) drawGround(d *core.Drawing, p projection, view sim.Rect) {
	src := g.art.ground.tile(g.chapter())
	z := float32(p.zoom)
	// Tiles overlap by a fraction of a point so no background shows between them.
	size := groundTile*z + 0.75
	x0, y0 := int(math.Floor(view.Min.X/groundTile)), int(math.Floor(view.Min.Y/groundTile))
	x1, y1 := int(math.Ceil(view.Max.X/groundTile)), int(math.Ceil(view.Max.Y/groundTile))
	for ty := y0; ty < y1; ty++ {
		for tx := x0; tx < x1; tx++ {
			vx, vy := p.toView(float64(tx*groundTile), float64(ty*groundTile))
			d.DrawImageIn(src, vx, vy, size, size)
		}
	}
}

// landmarkKinds are the decorations that read as landmarks (magic circles and ponds, rune stones and statues, lantern posts) rather than filler like flowers and trees.
var landmarkKinds = map[string]bool{"puddle": true, "rock": true, "mushroom": true}

// circleChance is the share of chunks, out of 100, that show their first magic circle or pond.
const circleChance = 35

// landmarkGap is the least distance, in world units, between two landmarks the view shows in a chunk.
const landmarkGap = 200

// hiddenLandmarks returns a bit per decoration of chunk c that the view leaves out, so landmarks stay sparse as DESIGN.md asks: each landmark kind shows at most once in a chunk, a magic circle only in some chunks, no landmark stands on another, and nothing stands on a star altar or a sealed vault. The world generates more; decorations are visual only, so thinning them here changes no rule.
func (g *orbitGame) hiddenLandmarks(c *sim.ChunkState) uint32 {
	var hidden uint32
	var seen [8]string
	var kept [sim.MaxDecorations]sim.Vec
	nSeen, nKept := 0, 0
	// A fixed hash of the chunk's key, so a chunk shows the same landmarks every time it is drawn.
	h := uint32(c.Key.X)*0x9e3779b1 ^ uint32(c.Key.Y)*0x85ebca77
	h ^= h >> 15
	h *= 0x2c1b3c6d
	h ^= h >> 13
	list := c.DecorationList()
	for j, dec := range list {
		if g.nearLandmark(dec.Pos) {
			hidden |= 1 << j
			continue
		}
		id := g.data.Chunks.Kinds[dec.Kind].ID
		if !landmarkKinds[id] {
			continue
		}
		hide := slices.Contains(seen[:nSeen], id) || id == "puddle" && h%100 >= circleChance
		for _, p := range kept[:nKept] {
			if hide {
				break
			}
			hide = p.Sub(dec.Pos).LenSq() < landmarkGap*landmarkGap
		}
		if hide {
			hidden |= 1 << j
			continue
		}
		if nSeen < len(seen) {
			seen[nSeen] = id
			nSeen++
		}
		kept[nKept] = dec.Pos
		nKept++
	}
	return hidden
}

// drawDecor draws one upright decoration standing on its position.
func (g *orbitGame) drawDecor(d *core.Drawing, p projection, tier int, dec sim.Decoration) {
	id := g.data.Chunks.Kinds[dec.Kind].ID
	img := g.art.decor[id][g.chapter()]
	h := float32(float64(decorKinds[id].height)*dec.Scale) * float32(p.zoom)
	w := h * img.w / img.h
	x, y := p.toView(dec.Pos.X, dec.Pos.Y)
	d.SetFillColor(colorShadow).BeginPath().Ellipse(x, y-h*0.02, w*0.36, w*0.1).Fill()
	d.Save()
	d.Translate(x, y)
	if dec.Flip {
		d.Scale(-1, 1)
	}
	d.DrawImageIn(img.src, -w/2, -h*0.97, w, h)
	d.Restore()
}

// drawPlayer draws a student: the walk or idle clip facing where they go, with a step bob, a lean, a squash and a white flash when hit, and a blink while protected.
func (g *orbitGame) drawPlayer(d *core.Drawing, p projection, pl sim.PlayerState, alpha float64) {
	a := g.art.chars[pl.Skin]
	if a == nil {
		a = g.art.chars["hero"]
	}
	lk := g.looks.players[pl.ID]
	var t float64
	moving, right := false, false
	c := &a.idle
	if lk != nil {
		t = lk.t.Seconds()
		moving, right = lk.moving, lk.right
		if moving {
			c = &a.walk
		}
	}
	f := c.at(secondsDuration(t))
	x, y := lerp(pl.Prev, pl.Pos, alpha)
	vx, vy := p.toView(x, y+pl.Radius*0.55)
	z := float32(p.zoom)
	scale := a.height / f.Height * z
	var bob, lean float32
	if moving {
		bob = float32(math.Abs(math.Sin(t*math.Pi*2.6))) * 2.2 * z
		lean = float32(min(max(pl.Vel.X/g.data.Player.Speed, -1), 1)) * 0.07
	}
	sqx, sqy := float32(1), float32(1)
	if pl.HitFlashTicks > 0 {
		sqx, sqy = 1.08, 0.92
	}
	sx := scale * sqx
	if a.mirrored(right) {
		sx = -sx
	}
	d.Save()
	if pl.InvulnTicks > 0 && (pl.InvulnTicks/5)%2 == 0 {
		d.SetAlpha(0.45)
	}
	drawFrame(d, a.src, f, vx, vy-bob, sx, scale*sqy, lean)
	d.Restore()
	drawFlash(d, a, f, vx, vy-bob, sx, scale*sqy, lean, g.flashAlpha(pl.HitFlashTicks))
}

// drawMonster draws a monster's move clip, shaking through a wind-up, stretched in a charge, flashing white when hit, an elite inside a gold rim.
func (g *orbitGame) drawMonster(d *core.Drawing, p projection, m sim.MonsterState, alpha float64) {
	md := &g.data.Monsters[m.Kind]
	a := g.art.monsters[md.ID]
	lk := g.looks.monsters[m.ID]
	var t float64
	right := false
	if lk != nil {
		t, right = lk.t.Seconds(), lk.right
	}
	f := a.walk.at(secondsDuration(t))
	x, y := lerp(m.Prev, m.Pos, alpha)
	vx, vy := p.toView(x, y+m.Radius*0.6)
	z := float32(p.zoom)
	scale := a.height * float32(m.Radius/md.Radius) / f.Height * z
	sqx, sqy := float32(1), float32(1)
	switch m.Mode {
	case sim.ModeWindup:
		vx += float32(math.Sin(t*60)) * 1.6 * z
		sqx, sqy = 1.06, 0.94
	case sim.ModeCharge:
		sqx, sqy = 1.12, 0.92
	}
	// A hit knocks the sprite back along the blow and stretches it that way, then it springs back through a squash. Stretching follows the blow's main axis, as a sprite only scales along the screen's.
	if push, stretch := lk.recoil(); push != 0 || stretch != 0 {
		dir := lk.kick.Normalize()
		vx += float32(dir.X*push) * z
		vy += float32(dir.Y*push) * z
		axis := dir.X*dir.X - dir.Y*dir.Y
		if axis >= 0 {
			axis = max(axis, 0.5)
		} else {
			axis = min(axis, -0.5)
		}
		sqx *= float32(1 + stretch*axis)
		sqy *= float32(1 - stretch*axis)
	} else if m.HitFlashTicks > 0 {
		sqx, sqy = sqx*1.1, sqy*0.9
	}
	sx := scale * sqx
	if a.mirrored(right) {
		sx = -sx
	}
	if m.Elite {
		drawRim(d, a, f, vx, vy, sx, scale*sqy, max(1.5, 2*z), colorEliteGold)
	}
	drawArtFrame(d, a, f, vx, vy, sx, scale*sqy, 0)
	drawFlash(d, a, f, vx, vy, sx, scale*sqy, 0, g.flashAlpha(m.HitFlashTicks))
}

// Final boss aura colours: gold, which no other enemy wears, over the enemy violet.
var (
	colorAuraGold   = core.RGB(0xffc94a)
	colorAuraViolet = core.RGB(0x7a2fd0)
)

// drawFinalAura draws the final boss's aura on the ground under it: a violet glow breathing slowly, two gold rune circles turning against each other, and a gold rim that tightens as it winds up a charge, so it reads as the run's last, different threat from afar.
func (g *orbitGame) drawFinalAura(d *core.Drawing, p projection, m sim.MonsterState, alpha float64) {
	x, y := lerp(m.Prev, m.Pos, alpha)
	vx, vy := p.toView(x, y+m.Radius*0.6)
	z := float32(p.zoom)
	t := g.playClock.Seconds()
	breath := float32(0.5 + 0.5*math.Sin(t*2.2))
	r := float32(m.Radius) * z
	d.Save()
	d.SetAlpha(0.5 + 0.25*breath)
	drawTinted(d, g.art.mote, colorAuraViolet, vx, vy, r*5.2, 0)
	d.Save()
	d.SetComposite(core.CompositeLighter)
	d.SetAlpha(0.35 + 0.2*breath)
	drawTinted(d, g.art.mote, colorAuraGold, vx, vy, r*3.4, 0)
	d.Restore()
	// The circles lie flat on the ground, squashed into the top-down view, laid over it rather than added, so their gold holds on the light courtyard.
	for i, spin := range [...]float64{0.45, -0.3} {
		size := r * (3.3 - 0.7*float32(i))
		d.Save()
		d.Translate(vx, vy)
		d.Scale(1, 0.42)
		d.SetAlpha(0.7 - 0.2*float32(i))
		drawTinted(d, g.art.ring, colorAuraGold, 0, 0, size, float32(t*spin))
		d.Restore()
	}
	rim := float32(1)
	if m.Mode == sim.ModeWindup {
		rim = 0.8 + 0.2*float32(math.Abs(math.Sin(t*14)))
	}
	d.SetAlpha(0.8)
	d.SetStrokeColor(colorAuraGold).SetLineWidth(2.5*z).BeginPath().Ellipse(vx, vy, r*1.75*rim, r*0.74*rim).Stroke()
	d.Restore()
}

// drawGhost draws a defeated monster shrinking and fading as it dissolves.
func (g *orbitGame) drawGhost(d *core.Drawing, p projection, gh ghost) {
	a := g.art.monsters[gh.monster]
	if a == nil {
		return
	}
	k := gh.age / ghostLife
	f := a.walk.at(secondsDuration(gh.t))
	x, y := p.toView(gh.x, gh.y-k*10)
	z := float32(p.zoom)
	scale := a.height * float32(gh.scale*(1-0.35*k)) / f.Height * z
	sx := scale
	if gh.flip {
		sx = -sx
	}
	sy := scale * float32(1+0.15*k)
	d.Save()
	d.SetAlpha(float32(1 - k))
	drawArtFrame(d, a, f, x, y, sx, sy, 0)
	d.Restore()
	drawFlash(d, a, f, x, y, sx, sy, 0, float32(1-k)*0.8)
}

// glowLight is how a glow under a pickup or weapon is drawn on each chapter's ground, by chapter id, as the alpha it is laid over the ground with and the alpha it is added as light with. Added light turns into a white halo on the light courtyard and ruins, so there a glow is mostly coloured light laid over the ground; on the darker forest more of it is added and it shines.
var glowLight = map[string]struct{ over, add float32 }{
	"courtyard": {0.32, 0.1},
	"forest":    {0.18, 0.4},
	"ruins":     {0.28, 0.14},
}

// drawGlow draws a soft glow of colour c centred at (vx, vy) in the view, size points wide, at strength, mixed for the chapter's ground as glowLight says.
func (g *orbitGame) drawGlow(d *core.Drawing, c core.Color, vx, vy, size, strength float32) {
	gl := glowLight[g.data.Chapter(g.chapter()).ID]
	over, add := gl.over, gl.add
	d.Save()
	d.SetAlpha(over * strength)
	drawTinted(d, g.art.mote, c, vx, vy, size, 0)
	d.SetComposite(core.CompositeLighter)
	d.SetAlpha(add * strength)
	drawTinted(d, g.art.mote, c, vx, vy, size, 0)
	d.Restore()
}

// drawPickup draws a pickup floating over a soft glow; one a magnet pulls flies to its player along an arc.
func (g *orbitGame) drawPickup(d *core.Drawing, p projection, pk sim.PickupState, alpha float64) {
	x, y := lerp(pk.Prev, pk.Pos, alpha)
	if a := g.looks.arcs[pk.ID]; a != nil {
		if to, ok := g.run.view.Player(a.to); ok {
			total := a.from.Dist(to.Pos)
			if total > 1 {
				left := math.Hypot(to.Pos.X-x, to.Pos.Y-y)
				k := min(max(1-left/total, 0), 1)
				n := to.Pos.Sub(a.from).Perp().Normalize()
				bend := math.Sin(k*math.Pi) * total * 0.22
				x += n.X * bend
				y += n.Y * bend
			}
		}
	}
	z := float32(p.zoom)
	clock := g.playClock.Seconds()
	phase := float64(pk.ID%97) * 0.37
	float := math.Sin(clock*3.2+phase) * 3
	scale := float32(1)
	if !pk.Ready {
		scale = 0.75
	}
	vx, vy := p.toView(x, y)
	gx, gy := p.toView(x, y+4)
	fade := g.pickupFade(pk, g.run.view.Tick())
	pulse := float32(0.8 + 0.2*math.Sin(clock*4+phase))
	g.drawGlow(d, pickupGlow[pk.Kind], gx, gy, float32(pickupHeights[pk.Kind])*1.8*z*scale, pulse*fade)
	img := g.art.pickups[pk.Kind]
	if pk.Kind == sim.PickupWeapon {
		img = g.art.weapons[pk.Weapon]
		d.SetStrokeColor(colorCyan.Faded(0.8*fade)).SetLineWidth(1.5*z).BeginPath().
			Ellipse(gx, gy, 15*z*scale, 15*z*scale).Stroke()
	}
	size := float32(pickupHeights[pk.Kind]) * z * scale
	w := size
	if img.h > img.w {
		w = size * img.w / img.h
	}
	if fade < 1 {
		d.Save()
		d.SetAlpha(fade)
	}
	drawImage(d, img, vx, vy-float32(float)*z-size*0.25, w, 0, false)
	if fade < 1 {
		d.Restore()
	}
}

// expireWarning is how long before a dropped pickup vanishes it starts to blink, in seconds, and expireHurry how long before it blinks faster.
const (
	expireWarning = 4
	expireHurry   = 1.5
)

// pickupFade is how opaque a pickup is drawn at tick: a dropped pickup no magnet pulls blinks through its last expireWarning seconds, twice as fast in its last expireHurry; with reduced motion it fades out steadily instead.
func (g *orbitGame) pickupFade(pk sim.PickupState, tick int64) float32 {
	if !pk.Dropped || pk.Attractor != 0 {
		return 1
	}
	rate := float64(g.data.World.TickRate)
	left := (float64(pk.SpawnTick) + math.Round(g.data.Pickups.DropLifetime*rate) - float64(tick)) / rate
	if left >= expireWarning {
		return 1
	}
	left = max(left, 0)
	if g.reduceMotion() {
		return float32(0.3 + 0.7*left/expireWarning)
	}
	hz := 2.5
	if left < expireHurry {
		hz = 5
	}
	// Each blink starts bright, so the warning begins with the pickup in full view.
	if math.Mod((expireWarning-left)*hz, 1) < 0.6 {
		return 1
	}
	return 0.25
}

// drawItem draws an orbiting weapon over its own glow.
func (g *orbitGame) drawItem(d *core.Drawing, p projection, it sim.ItemState, alpha float64) {
	x, y := lerp(it.Prev, it.Pos, alpha)
	vx, vy := p.toView(x, y)
	z := float32(p.zoom)
	look := weaponArt[it.Kind]
	img := g.art.weaponImage(it.Kind, it.Evolved)
	size := float32(it.Radius*look.size) * z
	if it.Evolved {
		// An evolved weapon's items glow gold under their own light.
		g.drawGlow(d, colorGold, vx, vy, size*1.9, 0.8)
	}
	g.drawGlow(d, weaponColors[it.Kind], vx, vy, size*1.3, 1)
	w := size
	if img.h > img.w {
		w = size * img.w / img.h
	}
	if it.Kind == sim.WeaponLolly {
		vy += float32(math.Sin(g.playClock.Seconds()*4+float64(it.Index))) * 2 * z
	}
	drawImage(d, img, vx, vy, w, float32(look.turn(it.Angle, g.playClock.Seconds())), false)
}

// drawRegrowing draws a shattered weapon item growing back in its place on the orbit: a faint, small copy of the weapon that swells and fills in as it regrows, without the glow of a whole one, so the gap in the orbit reads at a glance.
func (g *orbitGame) drawRegrowing(d *core.Drawing, p projection, it sim.ItemState, alpha float64) {
	x, y := lerp(it.Prev, it.Pos, alpha)
	vx, vy := p.toView(x, y)
	k := float32(it.Regrow)
	look := weaponArt[it.Kind]
	img := g.art.weaponImage(it.Kind, it.Evolved)
	size := float32(it.Radius*look.size) * float32(p.zoom) * (0.45 + 0.55*k)
	w := size
	if img.h > img.w {
		w = size * img.w / img.h
	}
	d.SetAlpha(0.12 + 0.38*k)
	drawImage(d, img, vx, vy, w, float32(look.turn(it.Angle, g.playClock.Seconds())), false)
	d.SetAlpha(1)
}

// drawTrails draws each orbiting item's light trail: a fading ribbon along its recent orbit.
func (g *orbitGame) drawTrails(d *core.Drawing, p projection, alpha float64) {
	v := g.run.view
	z := float32(p.zoom)
	d.SetLineCap(core.CapRound).SetLineJoin(core.JoinRound)
	for k, tr := range g.looks.trails {
		if tr.n < 2 {
			continue
		}
		owner, ok := v.Player(k.owner)
		if !ok || !owner.Alive {
			continue
		}
		ox, oy := lerp(owner.Prev, owner.Pos, alpha)
		if !contains(p.worldRect(), ox, oy, 160) {
			continue
		}
		c := weaponColors[tr.kind]
		width := float32(5) * z
		if tr.kind == sim.WeaponBubble || tr.kind == sim.WeaponLolly {
			width = 7 * z
		}
		// A jump between two steps (an orbit change after a level-up) is no trail: it ends before the jump.
		n := 1
		for n < tr.n && tr.off[n-1].Sub(tr.off[n]).LenSq() <= 60*60 {
			n++
		}
		if n < 2 {
			continue
		}
		d.SetStrokeColor(c)
		// The trail fades and thins towards its tail in a few bands, each one stroked path, rather than one stroke per step.
		segs := n - 1
		for band := range trailBands {
			from, to := band*segs/trailBands, (band+1)*segs/trailBands
			if from >= to {
				continue
			}
			fade := 1 - (float32(from+to)/2)/float32(segs)
			d.SetAlpha(0.55 * fade)
			d.SetLineWidth(width*fade + 1)
			d.BeginPath()
			for i := from; i <= to; i++ {
				x, y := p.toView(ox+tr.off[i].X, oy+tr.off[i].Y)
				if i == from {
					d.MoveTo(x, y)
				} else {
					d.LineTo(x, y)
				}
			}
			d.Stroke()
		}
	}
	d.SetAlpha(1)
}

// trailBands is how many fading bands a weapon trail is drawn in.
const trailBands = 3

// drawRing draws a level-up's radial glow and turning rune circle under its player.
func (g *orbitGame) drawRing(d *core.Drawing, p projection, rg ring) {
	x, y := rg.x, rg.y
	if pl, ok := g.run.view.Player(rg.player); ok && pl.Alive {
		x, y = pl.Pos.X, pl.Pos.Y+pl.Radius*0.55
	}
	k := rg.age / ringLife
	vx, vy := p.toView(x, y)
	z := float32(p.zoom)
	size := float32(46+40*k) * z
	d.Save()
	d.SetComposite(core.CompositeLighter)
	d.SetAlpha(float32(1-k) * 0.7)
	drawTinted(d, g.art.mote, rg.color, vx, vy-14*z, size*2.2, 0)
	d.SetAlpha(float32(1 - k))
	d.Translate(vx, vy)
	d.Scale(1, 0.45)
	drawTinted(d, g.art.ring, rg.color, 0, 0, size*2, float32(k*2.5))
	d.Restore()
}

// drawBolt draws a zap's lightning as a jagged line from point to point.
func (g *orbitGame) drawBolt(d *core.Drawing, p projection, b bolt) {
	k := b.age / boltLife
	seed := b.seed
	jitter := func() float64 {
		seed ^= seed << 13
		seed ^= seed >> 7
		seed ^= seed << 17
		return float64(seed>>11)/(1<<53)*2 - 1
	}
	z := float32(p.zoom)
	for pass := range 2 {
		w := float32(4) * z
		c := weaponColors[sim.WeaponZap]
		if pass == 1 {
			w, c = 1.6*z, colorWhite
		}
		d.SetAlpha(float32(1 - k))
		d.SetStrokeColor(c).SetLineWidth(w).SetLineJoin(core.JoinRound)
		d.BeginPath()
		for i := 0; i+1 < len(b.points); i++ {
			a, e := b.points[i], b.points[i+1]
			ax, ay := p.toView(a.X, a.Y)
			if i == 0 {
				d.MoveTo(ax, ay)
			}
			n := e.Sub(a).Perp().Normalize()
			for s := 1; s < 4; s++ {
				t := float64(s) / 4
				j := jitter() * 10
				mx, my := p.toView(a.X+(e.X-a.X)*t+n.X*j, a.Y+(e.Y-a.Y)*t+n.Y*j)
				d.LineTo(mx, my)
			}
			ex, ey := p.toView(e.X, e.Y)
			d.LineTo(ex, ey)
		}
		d.Stroke()
		seed = b.seed
	}
	d.SetAlpha(1)
}

// drawParticles draws sparks, motes and confetti, in order. One Save and Restore holds them all: each sets its own alpha, the composite changes only between an additive particle and a normal one, the fill colour only between confetti of different colours, and only a turned particle saves the transform. This draws the same pixels as a Save and Restore around every particle with about two-thirds fewer operations for motes and a quarter fewer for sparks.
func (g *orbitGame) drawParticles(d *core.Drawing, p projection) {
	z := float32(p.zoom)
	d.Save()
	additive, filled := false, false
	var fill core.Color
	for _, pt := range g.fx.particles {
		k := pt.age / pt.life
		x, y := p.toView(pt.x, pt.y)
		if pt.additive != additive {
			additive = pt.additive
			if additive {
				d.SetComposite(core.CompositeLighter)
			} else {
				d.SetComposite(core.CompositeSourceOver)
			}
		}
		switch pt.kind {
		case particleSpark:
			d.SetAlpha(float32(1 - k))
			drawTinted(d, g.art.spark, pt.color, x, y, float32(pt.size)*z*float32(1-0.5*k), float32(pt.rot))
		case particleMote:
			// A mote does not turn, so it is drawn in place without a transform of its own.
			d.SetAlpha(float32(1-k) * 0.9)
			s := float32(pt.size) * z
			h := s * g.art.mote.h / g.art.mote.w
			d.DrawTintedImageIn(g.art.mote.src, pt.color, x-s/2, y-h/2, s, h)
		case particleConfetti:
			d.SetAlpha(float32(min(1, (1-k)*2)))
			if !filled || fill != pt.color {
				fill, filled = pt.color, true
				d.SetFillColor(fill)
			}
			s := float32(pt.size) * z
			d.Save()
			d.Translate(x, y)
			d.Rotate(float32(pt.rot))
			d.FillRect(-s, -s*0.5, 2*s, s)
			d.Restore()
		case particleShard:
			d.SetAlpha(float32(min(1, (1-k)*2)))
			s := float32(pt.size) * z
			d.Save()
			d.Translate(x, y)
			d.Rotate(float32(pt.rot))
			d.BeginPath().MoveTo(-s, -s*0.35).LineTo(s, 0).LineTo(-s*0.6, s*0.45).ClosePath()
			d.SetFillColor(pt.color).Fill()
			d.SetStrokeColor(colorWhite).SetLineWidth(z).Stroke()
			d.Restore()
			filled = false
		}
	}
	d.Restore()
}

// drawLabels draws, in view points, a name tag and health bar over every student and the floating numbers and labels.
func (g *orbitGame) drawLabels(d *core.Drawing, p projection, alpha float64) {
	v := g.run.view
	view := p.worldRect()
	z := float32(p.zoom)
	nameFont := core.Font{Size: 11, Weight: core.FontWeightBold}
	hero, hasHero := v.Player(g.run.human)
	heroTop := bot.TopLevel(&hero)
	d.SetTextAlign(core.TextAlignCenter)
	d.SetTextBaseline(core.BaselineMiddle)
	for i := range v.PlayerCount() {
		pl := v.PlayerAt(i)
		if !pl.Alive || !contains(view, pl.Pos.X, pl.Pos.Y, 60) {
			continue
		}
		x, y := lerp(pl.Prev, pl.Pos, alpha)
		vx, vy := p.toView(x, y+pl.Radius*0.55)
		top := vy - charHeight*z - 4
		barW, barH := float32(36), float32(4.5)
		frac := float32(pl.HP / max(pl.MaxHP, 1))
		d.SetFillColor(core.RGBA(0x0b1226, 0.75)).BeginPath().RoundRect(vx-barW/2-1, top-1, barW+2, barH+2, 3).Fill()
		hp := core.RGB(0x5fe08a)
		if frac < 0.35 {
			hp = core.RGB(0xff5d73)
		}
		d.SetFillColor(hp).BeginPath().RoundRect(vx-barW/2, top, barW*frac, barH, 2).Fill()
		name := g.ui.botName(pl.Name)
		col := colorWhite
		if pl.ID == g.run.human {
			name, col = g.ui.t("you"), colorGold
		} else if hasHero {
			g.drawOutrank(d, vx-barW/2-7, top+barH/2, bot.TopLevel(&pl)-heroTop)
		}
		textOutlined(d, name, vx, top-8, nameFont, col, colorNavy, 3)
	}
	for _, pp := range g.fx.popups {
		k := pp.age / pp.life
		x, y := p.toView(pp.x, pp.y)
		size := pp.size
		if pp.pop {
			// A damage number springs in past its size and settles with a bounce, as it flies off.
			size *= float32(1 + 0.6*math.Exp(-pp.age*13)*math.Cos(pp.age*30))
		} else {
			y -= float32(18*k+6*math.Sin(min(k*4, 1)*math.Pi/2)) * 1.4
			if k < 0.15 {
				size *= float32(0.6 + 0.4*k/0.15*1.25)
			}
		}
		d.Save()
		d.SetAlpha(float32(min(1, (1-k)*2.5)))
		font := core.Font{Size: core.Points(size), Weight: core.FontWeightBold}
		if pp.icon != nil {
			drawImage(d, *pp.icon, x-size*0.9, y, size*1.1, 0, false)
			x += size * 0.35
		}
		textOutlined(d, pp.text, x, y, font, pp.color, colorNavy, max(2.5, size/6))
		d.Restore()
	}
}

// drawOutrank marks, left of a rival's health bar, how their top weapon's level compares with the hero's (diff is theirs less the hero's): a crimson chevron up when theirs is higher and would shatter the hero's weapons in a clash, a green one down when the hero's would shatter theirs, nothing when they would bounce.
func (g *orbitGame) drawOutrank(d *core.Drawing, x, y float32, diff int) {
	if diff == 0 {
		return
	}
	c, s := colorCrimson, float32(-1)
	if diff < 0 {
		c, s = colorHeal, 1
	}
	d.BeginPath().MoveTo(x-4.5, y-3*s).LineTo(x+4.5, y-3*s).LineTo(x, y+3.5*s).ClosePath()
	d.SetStrokeColor(colorNavy).SetLineWidth(2.5).SetLineJoin(core.JoinRound).Stroke()
	d.SetFillColor(c).Fill()
}

// textOutlined draws text with a dark outline so it reads over any ground.
func textOutlined(d *core.Drawing, text string, x, y float32, font core.Font, fill, outline core.Color, width float32) {
	d.SetStrokeColor(outline).SetLineWidth(width).SetLineJoin(core.JoinRound)
	d.StrokeText(text, x, y, font)
	d.SetFillColor(fill)
	d.FillText(text, x, y, font)
}

// drawBoxArrow points from the edge of the view to the nearest treasure chest when it is off screen.
func (g *orbitGame) drawBoxArrow(d *core.Drawing, p projection, safe core.Edges) {
	v := g.run.view
	h, ok := v.Player(g.run.human)
	if !ok || !h.Alive {
		return
	}
	best, bestD := sim.Vec{}, math.Inf(1)
	for i := range v.PickupCount() {
		pk := v.PickupAt(i)
		if pk.Kind != sim.PickupBox {
			continue
		}
		if dd := pk.Pos.DistSq(h.Pos); dd < bestD {
			best, bestD = pk.Pos, dd
		}
	}
	if math.IsInf(bestD, 1) {
		return
	}
	g.drawEdgeArrow(d, p, safe, best, colorGold, func(d *core.Drawing) {
		drawImage(d, g.art.pickups[sim.PickupBox], 0, 0, 24, 0, false)
	})
}

// drawEdgeArrow points from the edge of the view to world point target when it is off screen: a navy badge rimmed in colour c with icon drawn at its centre, and an arrowhead in c, pulsing gently unless motion is reduced.
func (g *orbitGame) drawEdgeArrow(d *core.Drawing, p projection, safe core.Edges, target sim.Vec, c core.Color, icon func(d *core.Drawing)) {
	g.drawEdgeArrowAt(d, p, safe, target, c, icon, 0)
}

// drawEdgeArrowAt is drawEdgeArrow, keeping clear room for a label labelW wide that the caller draws under the badge (none at 0), reporting where the badge's centre is, and false when target is on screen and nothing was drawn.
func (g *orbitGame) drawEdgeArrowAt(d *core.Drawing, p projection, safe core.Edges, target sim.Vec, c core.Color, icon func(d *core.Drawing), labelW float32) (float32, float32, bool) {
	a, ok := g.edgeArrowAt(p, safe, target, labelW)
	if !ok {
		return 0, 0, false
	}
	pulse := float32(1 + arrowPulse*math.Sin(g.playClock.Seconds()*6))
	if g.reduceMotion() {
		pulse = 1
	}
	d.Save()
	d.Translate(a.x, a.y)
	d.SetFillColor(colorNavyPanel).BeginPath().Ellipse(0, 0, 19*pulse, 19*pulse).Fill()
	d.SetStrokeColor(c).SetLineWidth(1.5).Stroke()
	icon(d)
	d.Rotate(float32(math.Atan2(float64(a.dy), float64(a.dx))))
	d.SetFillColor(c).BeginPath().MoveTo(31*pulse, 0).LineTo(22*pulse, -7).LineTo(22*pulse, 7).ClosePath().Fill()
	d.Restore()
	return a.x, a.y, true
}

// The edge arrow's look: how much its pulse grows it at most, and where the objective's distance label stands under the badge's centre, and its text size.
const (
	arrowPulse     = 0.08
	arrowLabelY    = 30
	arrowLabelSize = 11
)

// arrowLabelWidth returns about how wide the edge arrow's label text, digits, draws with its outline, without measuring it, so where an arrow stands does not hang on the platform's fonts.
func arrowLabelWidth(text string) float32 {
	return float32(len(text))*arrowLabelSize*0.62 + 3
}

// edgeArrow is where an edge arrow stands: its badge's centre and the unit direction its head points, at its target.
type edgeArrow struct{ x, y, dx, dy float32 }

// bounds returns the rectangle the arrow covers at the height of its pulse: its badge, its head and, labelW wide when not 0, the label under the badge.
func (a edgeArrow) bounds(labelW float32) core.Bounds {
	const r = 19*(1+arrowPulse) + 0.75
	x0, y0, x1, y1 := a.x-r, a.y-r, a.x+r, a.y+r
	// The head's tip and the two corners of its base, turned to point along (dx, dy).
	for _, q := range [...][2]float32{{31 * (1 + arrowPulse), 0}, {22 * (1 + arrowPulse), -7}, {22 * (1 + arrowPulse), 7}} {
		x, y := a.x+a.dx*q[0]-a.dy*q[1], a.y+a.dy*q[0]+a.dx*q[1]
		x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
	}
	if labelW > 0 {
		x0, x1 = min(x0, a.x-labelW/2), max(x1, a.x+labelW/2)
		y1 = max(y1, a.y+arrowLabelY+arrowLabelSize/2+2.5)
	}
	return core.Bounds{Origin: core.Point{X: core.Points(x0), Y: core.Points(y0)}, Size: core.Size{Width: core.Points(x1 - x0), Height: core.Points(y1 - y0)}}
}

// clearOf reports whether the arrow, with a label labelW wide, keeps arrowGap clear of every part of the HUD in parts.
func (a edgeArrow) clearOf(parts []hudPart, labelW float32) bool {
	b := a.bounds(labelW)
	b.Origin.X -= arrowGap
	b.Origin.Y -= arrowGap
	b.Size.Width += 2 * arrowGap
	b.Size.Height += 2 * arrowGap
	for _, part := range parts {
		if overlaps(b, part.b) {
			return false
		}
	}
	return true
}

// arrowGap is the least room an edge arrow keeps from a part of the HUD; arrowStep is how far apart the spots along its track are that an arrow in the way of the HUD tries.
const (
	arrowGap  = 4
	arrowStep = 2
)

// edgeArrowAt returns where the edge arrow to world point target stands, keeping clear room for a label labelW wide under its badge (none at 0), and false while target is on screen. It stands on its track, a rectangle inset from the view's edges, where the line from the view's centre to the target meets it, pointing along that line; where that spot would cover a part of the HUD (hudParts), it slides along the track to the nearest spot clear of every part and points from there at the target. With no spot clear, it keeps its first.
func (g *orbitGame) edgeArrowAt(p projection, safe core.Edges, target sim.Vec, labelW float32) (edgeArrow, bool) {
	if contains(p.worldRect(), target.X, target.Y, -24) {
		return edgeArrow{}, false
	}
	cx, cy := float32(p.w/2), float32(p.h/2)
	tx, ty := p.toView(target.X, target.Y)
	dx, dy := tx-cx, ty-cy
	l := float32(math.Hypot(float64(dx), float64(dy)))
	if l < 1 {
		return edgeArrow{}, false
	}
	dx, dy = dx/l, dy/l
	// The track keeps to the edges, below the HUD's top rows (the timer and kills, the health bar and area) and, outside phones, above the hotbar along the bottom, so the arrows rest in the same places whatever the HUD shows; the parts of the HUD they would still meet they slide clear of below.
	margin := float32(30)
	left, right := float32(safe.Left)+margin, float32(p.w)-float32(safe.Right)-margin
	top, bottom := float32(safe.Top)+margin+64, float32(p.h)-float32(safe.Bottom)-margin
	// Below the objective line and, while they show, the countdown and the power under it, on the left where they stand.
	if gt := g.guideTop(); gt > 0 && dx < 0 {
		top = max(top, gt+margin)
	}
	if g.class != gameui.DevicePhone {
		bottom -= 70
	}
	// While the boss banner shows, keep below it too, so an arrow never covers its words.
	if g.banner != "" && g.playClock.Seconds() < g.bannerUntil {
		top = max(top, float32(safe.Top)+float32(p.h)*bossBannerY+bossBannerSize/2+24)
	}
	// Walk out from the centre to the track, noting the side it meets: 0 the top, 1 the right, 2 the bottom, 3 the left.
	s, side := float32(math.Inf(1)), 0
	if dx > 0 {
		s, side = (right-cx)/dx, 1
	} else if dx < 0 {
		s, side = (left-cx)/dx, 3
	}
	if dy > 0 {
		if v := (bottom - cy) / dy; v < s {
			s, side = v, 2
		}
	} else if dy < 0 {
		if v := (top - cy) / dy; v < s {
			s, side = v, 0
		}
	}
	a := edgeArrow{cx + dx*s, cy + dy*s, dx, dy}
	h, _ := g.run.view.Player(g.run.human)
	parts := g.hudParts(h)
	w, ht := right-left, bottom-top
	if a.clearOf(parts, labelW) || w <= 0 || ht <= 0 {
		return a, true
	}
	// The track, walked clockwise from its top left corner: where along it the arrow stands, and the spot at any distance along it.
	perimeter := 2 * (w + ht)
	at := [...]float32{a.x - left, w + a.y - top, w + ht + right - a.x, 2*w + ht + bottom - a.y}[side]
	spot := func(pos float32) (float32, float32) {
		pos = float32(math.Mod(float64(pos), float64(perimeter)))
		if pos < 0 {
			pos += perimeter
		}
		switch {
		case pos < w:
			return left + pos, top
		case pos < w+ht:
			return right, top + pos - w
		case pos < 2*w+ht:
			return right - (pos - w - ht), bottom
		}
		return left, bottom - (pos - 2*w - ht)
	}
	for off := float32(arrowStep); off <= perimeter/2; off += arrowStep {
		for _, way := range [...]float32{1, -1} {
			x, y := spot(at + way*off)
			ux, uy := tx-x, ty-y
			l := float32(math.Hypot(float64(ux), float64(uy)))
			if l < 1 {
				continue
			}
			if b := (edgeArrow{x, y, ux / l, uy / l}); b.clearOf(parts, labelW) {
				return b, true
			}
		}
	}
	return a, true
}

// hudPart is one part of the HUD and where it shows.
type hudPart struct {
	name string
	b    core.Bounds
}

// hudParts returns the parts of the HUD that show now, with hero h: the timer and health rows, the objective line, the countdown and the power line under it, the leaderboard, the pause button or the desktop's row of buttons, the weapon slots, the boosts, the dash (the touch button while the touch controls show, or else its dial beside the slots), the radar and on a phone its button. The edge arrows keep clear of each; TestHUDPartsClearEachOther checks that no two meet.
func (g *orbitGame) hudParts(h sim.PlayerState) []hudPart {
	var parts []hudPart
	for _, id := range [...]string{"stats", "status", "objective", "final", "power", "board", "pause", "buttons", "slots"} {
		// The desktop's pause button stands in its row of buttons.
		if id == "pause" && g.ui.hud.Widget(g.ui.hudID("buttons")) != nil {
			continue
		}
		w := g.ui.hud.Widget(g.ui.hudID(id))
		if w == nil {
			continue
		}
		if l, ok := w.(*gameui.Label); ok && l.Hidden {
			continue
		}
		parts = append(parts, hudPart{g.ui.hudID(id), w.Bounds()})
	}
	for _, ch := range g.boostChips(h) {
		parts = append(parts, hudPart{"pill " + ch.pickup.String(), ch.bounds})
	}
	// While the touch controls show, the dial rings the dash button.
	if dd, ok := g.dashDialAt(h); ok {
		name := "dash"
		if dd.touch {
			name = "dash button"
		}
		parts = append(parts, hudPart{name, dd.bounds()})
	}
	if b, ok := g.minimapBounds(); ok {
		parts = append(parts, hudPart{"radar", b})
	}
	if b, ok := g.mapButtonBounds(); ok {
		parts = append(parts, hudPart{"map button", b})
	}
	return parts
}

// overlaps reports whether two rectangles share any area.
func overlaps(a, b core.Bounds) bool {
	return a.Size.Width > 0 && b.Size.Width > 0 &&
		a.Origin.X < b.Origin.X+b.Size.Width && b.Origin.X < a.Origin.X+a.Size.Width &&
		a.Origin.Y < b.Origin.Y+b.Size.Height && b.Origin.Y < a.Origin.Y+a.Size.Height
}

// formatClock formats seconds as m:ss.
func formatClock(seconds float64) string {
	s := int(seconds)
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// Monster health bars. A monster shows its bar once it has been hurt, fully for barShow seconds after its last hit and fading out over barFade more, so a swarm at full health stays clean; a boss always shows a wider, thicker one. Sizes are world units, so the bars follow each device's camera.
const (
	barShow       = 2.4
	barFade       = 0.6
	barWidthScale = 1.9
	barMinWidth   = 24
	barMaxWidth   = 40
	barHeight     = 3.2
	bossBarWidth  = 112
	bossBarHeight = 6
	// barAlphaSteps is how many levels a fading bar's alpha is rounded to, so the bars draw in a few batched paths rather than one each.
	barAlphaSteps = 4
)

// Monster bar colours: one crimson bar for every monster whatever its body colour, and violet for the bosses, so the bar is part of the enemy cue all monsters share; never the players' green.
var (
	colorBarBack = core.RGBA(0x1a0820, 0.8)
	colorBarChip = core.RGB(0xffc2d4)
	colorBarFill = core.RGB(0xe0386b)
	colorBossBar = core.RGB(0xb64cf0)
	colorBossRim = core.RGB(0xf3dcff)
)

// hpBar is one monster health bar to draw, in view points.
type hpBar struct {
	id         sim.MonsterID
	x, y, w, h float32
	frac, chip float32
	level      int
	boss       bool
}

// drawMonsterBars draws the health bars of the monsters on screen, batched by colour and alpha level: one path for every bar's back, chip and fill at each level.
func (g *orbitGame) drawMonsterBars(d *core.Drawing, p projection, alpha float64) {
	bars := g.monsterBars(p, alpha)
	if len(bars) == 0 {
		return
	}
	for level := 1; level <= barAlphaSteps; level++ {
		d.SetAlpha(float32(level) / barAlphaSteps)
		for pass := range 3 {
			some := false
			d.BeginPath()
			for _, b := range bars {
				if b.level != level {
					continue
				}
				l := b.x - b.w/2
				switch pass {
				case 0:
					d.RoundRect(l-1, b.y-1, b.w+2, b.h+2, (b.h+2)/2)
				case 1:
					if b.chip > b.frac {
						d.Rect(l+b.w*b.frac, b.y, b.w*(b.chip-b.frac), b.h)
					}
				case 2:
					if !b.boss && b.frac > 0 {
						d.RoundRect(l, b.y, max(b.w*b.frac, b.h), b.h, b.h/2)
					}
				}
				some = true
			}
			if !some {
				continue
			}
			d.SetFillColor([...]core.Color{colorBarBack, colorBarChip, colorBarFill}[pass]).Fill()
		}
	}
	// A boss's bar is violet with a light rim, over the batched ones.
	d.SetAlpha(1)
	for _, b := range bars {
		if !b.boss {
			continue
		}
		l := b.x - b.w/2
		if b.frac > 0 {
			d.SetFillColor(colorBossBar).BeginPath().RoundRect(l, b.y, max(b.w*b.frac, b.h), b.h, b.h/2).Fill()
		}
		d.SetStrokeColor(colorBossRim).SetLineWidth(1.2).BeginPath().RoundRect(l-1, b.y-1, b.w+2, b.h+2, (b.h+2)/2).Stroke()
	}
}

// monsterBars returns the health bars of the monsters on screen as projection p shows them, alpha of the way between the last two steps, in a slice the next call reuses.
func (g *orbitGame) monsterBars(p projection, alpha float64) []hpBar {
	v := g.run.view
	view := p.worldRect()
	z := float32(p.zoom)
	tick := g.looks.tick
	bars := g.bars[:0]
	for i := range v.MonsterCount() {
		m := v.MonsterAt(i)
		lk := g.looks.monsters[m.ID]
		if lk == nil || m.MaxHP <= 0 || !contains(view, m.Pos.X, m.Pos.Y, 60) {
			continue
		}
		level := barAlphaSteps
		if !m.Boss {
			if lk.hitTick == 0 || m.HP >= m.MaxHP {
				continue
			}
			since := float64(tick-lk.hitTick) / stepRate
			if since >= barShow+barFade {
				continue
			}
			if since > barShow {
				level = int(math.Ceil((1 - (since-barShow)/barFade) * barAlphaSteps))
			}
		}
		md := &g.data.Monsters[m.Kind]
		x, y := lerp(m.Prev, m.Pos, alpha)
		vx, vy := p.toView(x, y+m.Radius*0.6)
		top := vy - g.art.monsters[md.ID].height*float32(m.Radius/md.Radius)*z*0.86 - 3
		b := hpBar{id: m.ID, x: vx, y: top, frac: float32(m.HP / m.MaxHP), chip: float32(min(lk.chip, m.MaxHP) / m.MaxHP), level: level, boss: m.Boss}
		if m.Boss {
			b.w, b.h = bossBarWidth*z, max(5, bossBarHeight*z)
		} else {
			b.w, b.h = float32(min(max(m.Radius*barWidthScale, barMinWidth), barMaxWidth))*z, max(3, barHeight*z)
		}
		bars = append(bars, b)
	}
	g.bars = bars
	return bars
}
