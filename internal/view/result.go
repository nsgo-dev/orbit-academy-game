package view

import (
	"fmt"
	"math"

	"github.com/nsgo-dev/nsgo-game/pkg/gameui"
	"github.com/nsgo-dev/nsgo-game/pkg/l10n"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// The result card comes in in stages, counted in steps from when it shows (resultSteps): the panel and the title, the score counting up while the stat tiles and the build come in one by one, then the record or the best and the tip once the score lands. With reduced motion it all shows at once.
const (
	// countUpSteps is how long the result's numbers take to count up from zero, and countStart when they start, once the panel is in.
	countUpSteps = 72
	countStart   = 10
	countEnd     = countStart + countUpSteps
	// panelSteps is how long the panel takes to come in, and titleAt and titleSteps when and how long its title unfurls.
	panelSteps = 16
	titleAt    = 4
	titleSteps = 16
	// The stat tiles come in from tileAt, tileGap apart, each over tileSteps.
	tileAt    = 16
	tileGap   = 6
	tileSteps = 14
	// What ended the run comes in at sideAt over sideSteps, and the build's tiles pop in from buildAt, buildStagger apart, each over buildSteps.
	sideAt       = 22
	sideSteps    = 16
	buildAt      = 28
	buildStagger = 3
	buildSteps   = 12
	// The record or the best comes in at badgeAt over badgeSteps, the tip at tipAt over tipSteps.
	badgeAt    = countEnd + 2
	badgeSteps = 18
	tipAt      = countEnd
	tipSteps   = 16
	// A new record's badge, and a place near the top of a board, shine across every shinePeriod steps, each shine taking shineSteps.
	shinePeriod = 150
	shineSteps  = 36
	// tickGap is the least number of steps between two of the count-up's ticks.
	tickGap = 4
	// resultSettleSteps is when every stage has finished, with a build of any size.
	resultSettleSteps = badgeAt + badgeSteps + 12
)

// recordStinger is the new record's stinger, after the count-up: the level-up chime as a quick climb above the victory's fanfare (fifth, octave, the octave's major third), as the steps after the score lands each note starts on and its playback rate. It borrows the chime until the game has a sound of its own for a record; the card's sparkle plays with its first note.
var recordStinger = [...]struct {
	step int
	rate float32
}{{2, 1.5}, {10, 2}, {18, 2.52}}

// resultTiles are the card's stat tiles in the order they come in: the survival time, the place in the standings, the monsters and the students defeated, the furthest area.
var resultTiles = [...]string{"result_time", "result_rank", "result_kills", "result_knockouts", "result_tier"}

// tileText is what a stat tile shows, its caption and its value apart; the tile's label holds both in one line for screen readers.
type tileText struct{ caption, value string }

// earlyFall is how soon a fall counts as early, in seconds, for the card's tip.
const earlyFall = 120

// results returns both result cards, the wide and the tall: the game fills both, so turning the device shows the same run.
func (s *screens) results() [2]*gameui.BuiltScreen {
	return [2]*gameui.BuiltScreen{s.resultWide, s.resultTall}
}

// setResultText writes text into the label id of both result cards.
func (g *orbitGame) setResultText(id, text string) {
	for _, b := range g.ui.results() {
		if l := label(b, id); l != nil {
			l.Text = text
		}
	}
}

// hideResult hides or shows the node id, a label or a row, on both result cards.
func (g *orbitGame) hideResult(id string, hidden bool) {
	for _, b := range g.ui.results() {
		switch w := b.Widget(id).(type) {
		case *gameui.Label:
			w.Hidden = hidden
		case *gameui.HBox:
			w.Hidden = hidden
		case *gameui.ColorRect:
			w.Hidden = hidden
		}
	}
}

// fillResult writes the finished run into the result cards: the title, the rank, the furthest area, what felled the hero (or the final boss they felled), how the run compares to the best and a tip; the numbers then count up step by step (countResult).
func (g *orbitGame) fillResult() {
	r := g.run
	s, ui, h := r.result, g.ui, r.hero
	title := ui.t("result.title")
	if s.Cleared {
		title = ui.t("result.cleared")
	}
	g.setResultText("result_title", title)
	g.hideResult("result_rank", h.RankOf == 0)
	g.setResultText("result_rank", ui.t("result.rank", l10n.Param("rank", h.Rank), l10n.Param("of", h.RankOf)))
	r.tiles[1] = tileText{ui.t("result.stat.rank"), ui.t("result.stat.rankValue", l10n.Param("rank", ui.num(h.Rank)), l10n.Param("of", ui.num(h.RankOf)))}
	g.setResultText("result_tier", ui.t("result.tier", l10n.Param("area", ui.chapterName(g.data, g.chapter())), l10n.Param("tier", s.Tier+1)))
	r.tiles[4] = tileText{ui.t("result.stat.tier"), g.areaText(s.Tier)}
	killer := ""
	switch {
	case s.Cleared:
		killer = ui.t("result.slain", l10n.Param("name", ui.monsterName(g.data, g.finalBoss())))
	case h.KilledBy.Kind == sim.RefPlayer:
		killer = ui.t("result.killer", l10n.Param("name", ui.botName(h.KilledBy.Name)))
	case h.KilledBy.Kind == sim.RefMonster:
		killer = ui.t("result.killer", l10n.Param("name", ui.monsterName(g.data, h.KilledBy.Monster)))
	case h.KilledBy.Kind == sim.RefSigil:
		killer = ui.t("result.killer", l10n.Param("name", ui.t("hazard.sigil")))
	}
	g.setResultText("result_killer", killer)
	g.hideResult("result_killer", killer == "")
	g.hideResult("result_killer_pic", killer == "")
	g.setResultText("result_best", g.bestText())
	// Starlight that could not be saved is not shown, like a record.
	starlight := ui.t("result.starlight", l10n.Param("n", ui.num(r.starlight)))
	if r.firstClear {
		starlight = ui.t("result.starlightFirst", l10n.Param("n", ui.num(r.starlight)), l10n.Param("bonus", ui.num(g.data.Meta.Earn.FirstClear)))
	}
	g.setResultText("result_starlight", starlight)
	g.hideResult("result_starlight", r.starlight == 0)
	// The wide card's killer row holds the starlight under the killer's name, so it shows while either does; the stacked card has the starlight on a row of its own.
	for _, b := range g.ui.results() {
		if row, ok := b.Widget("result_killer_row").(*gameui.HBox); ok {
			row.Hidden = killer == "" && (b == g.ui.resultTall || r.starlight == 0)
		}
	}
	g.setResultText("result_tip", ui.t(g.tipKey()))
	r.ticked, r.tickedAt, r.placedAt = 0, 0, 0
	g.countResult()
}

// bestText says what the run opened, on a chapter's first clear: the next chapter, or for the last one the academy saved. Otherwise it says how the run compares to the chapter's best: a new record by how much it beat the last one, or the best and how far short of it the run fell.
func (g *orbitGame) bestText() string {
	r, ui := g.run, g.ui
	s, best := r.result, g.prof.bestOf(r.result.Chapter)[0]
	switch next := g.chapter() + 1; {
	case r.firstClear && next >= len(g.data.Chapters):
		return ui.t("result.saved")
	case r.firstClear:
		return ui.t("result.unlocked", l10n.Param("name", ui.chapterName(g.data, next)))
	case r.newBest && r.hadBest && s.Points > r.before.Points:
		return ui.t("result.newBestBy", l10n.Param("diff", ui.num(s.Points-r.before.Points)))
	case r.newBest:
		return ui.t("result.newBest")
	case best.Cleared && !s.Cleared:
		return ui.t("result.bestCleared", l10n.Param("score", ui.num(best.Points)))
	case best.Points > s.Points:
		return ui.t("result.best", l10n.Param("score", ui.num(best.Points)), l10n.Param("diff", ui.num(best.Points-s.Points)))
	}
	return ui.t("result.bestPlain", l10n.Param("score", ui.num(best.Points)))
}

// tipKey picks the card's tip from how the run ended: a clear, a rival's knockout, a sigil, the final boss, another boss, an early fall to the swarm, or a later one.
func (g *orbitGame) tipKey() string {
	r := g.run
	s, k := r.result, r.hero.KilledBy
	switch {
	case s.Cleared:
		return "result.tip.cleared"
	case k.Kind == sim.RefPlayer:
		return "result.tip.rival"
	case k.Kind == sim.RefSigil:
		return "result.tip.sigil"
	case k.Kind == sim.RefMonster && k.Monster == g.finalBoss():
		return "result.tip.final"
	case k.Kind == sim.RefMonster && g.isBoss(k.Monster):
		return "result.tip.boss"
	case s.Ticks < earlyFall*stepRate:
		return "result.tip.early"
	}
	return "result.tip.objective"
}

// isBoss reports whether a kind of monster comes as a boss on the run's timeline.
func (g *orbitGame) isBoss(k sim.MonsterKind) bool {
	id := g.data.Monsters[k].ID
	for _, e := range g.data.Chapter(g.chapter()).Timeline {
		if e.Kind == sim.EventBoss && e.Monster == id {
			return true
		}
	}
	return false
}

// countShare returns how far the result's numbers have counted up, from 0 to 1, easing out; at once with reduced motion.
func (g *orbitGame) countShare() float64 {
	if g.reduceMotion() || g.run.resultSteps >= countEnd {
		return 1
	}
	t := float64(max(0, g.run.resultSteps-countStart)) / countUpSteps
	return 1 - math.Pow(1-t, 3)
}

// countResult writes the result's numbers as far as they have counted up: the score, the time and the monsters and students defeated, in their labels and on their tiles.
func (g *orbitGame) countResult() {
	r := g.run
	s, ui := r.result, g.ui
	k := g.countShare()
	part := func(n int) string { return ui.num(int(math.Round(float64(n) * k))) }
	r.score = part(s.Points)
	g.setResultText("result_score", ui.t("result.score", l10n.Param("score", r.score)))
	timeKey, capKey := "result.time", "result.stat.time"
	if s.Cleared {
		timeKey, capKey = "result.clearTime", "result.stat.clearTime"
	}
	clock := formatClock(float64(s.Ticks) * k / stepRate)
	g.setResultText("result_time", ui.t(timeKey, l10n.Param("time", clock)))
	r.tiles[0] = tileText{ui.t(capKey), clock}
	g.setResultText("result_kills", ui.t("result.kills", l10n.Param("kills", part(s.Kills))))
	r.tiles[2] = tileText{ui.t("result.stat.kills"), part(s.Kills)}
	g.setResultText("result_knockouts", ui.t("result.knockouts", l10n.Param("knockouts", part(s.Knockouts))))
	r.tiles[3] = tileText{ui.t("result.stat.knockouts"), part(s.Knockouts)}
}

// stepResult moves the result on one step: the whoosh of its entrance, the numbers counting up with a tick as the score climbs, the chime as it lands, a new record's sparkle and stinger, and a sparkle when the boards place the run near their top.
func (g *orbitGame) stepResult() {
	r := g.run
	if r == nil {
		return
	}
	r.resultSteps++
	n, still := r.resultSteps, g.reduceMotion()
	if n <= countEnd+1 {
		g.countResult()
	}
	if n == 1 && !still {
		g.sounds.play(sfxWhoosh, 1)
	}
	if !still && n > countStart && n < countEnd {
		k := g.countShare()
		if shown := int(math.Round(float64(r.result.Points) * k)); shown != r.ticked && n-r.tickedAt >= tickGap {
			r.ticked, r.tickedAt = shown, n
			// The tick climbs in pitch with the count.
			g.sounds.play(sfxTick, float32(1+0.5*k))
		}
	}
	land := countEnd
	if still {
		land = 0
	}
	if n == land+1 {
		g.sounds.play(sfxChime, 1)
	}
	if r.newBest {
		if n == land+recordStinger[0].step {
			g.sounds.play(sfxSparkle, 1)
		}
		for _, s := range recordStinger {
			if n == land+s.step {
				g.sounds.play(sfxWin, s.rate)
			}
		}
	}
	if g.online.result.state == resultPlaced && r.placedAt == 0 {
		r.placedAt = n
	}
	if r.placedAt > 0 && n == g.placeAt() && g.topPlace() {
		g.sounds.play(sfxSparkle, 1.12)
	}
}

// placeAt is the step the boards' places come in at: when they arrived, but not before the record or the best.
func (g *orbitGame) placeAt() int {
	if g.reduceMotion() {
		return g.run.placedAt
	}
	return max(g.run.placedAt, badgeAt+6)
}

// topPlace reports whether the boards placed the run in their top three, this week's or all time.
func (g *orbitGame) topPlace() bool {
	o := g.online.result
	return o.state == resultPlaced && (o.weekly > 0 && o.weekly <= 3 || o.allTime > 0 && o.allTime <= 3)
}

// buildEntry is one thing a hero's build holds: a weapon with its level, or a stack of something that raises every weapon, with its count.
type buildEntry struct {
	img imageRef
	// text is what shows on the tile ("Lv3", "x2"); name is what a screen reader says ("星刃 Lv3").
	text, name string
	// maxed is set once it can go no higher, which shows in gold.
	maxed bool
	// group starts a new row: weapons are one group, the player-wide stacks another.
	group int
	// weapon is the weapon a weapon's entry shows, so an evolved one draws its mark; nil for a stack.
	weapon *sim.WeaponState
}

// buildEntries lists what a hero holds: their weapons with their levels, then every player-wide stack held in PlayerState (the boosts, then the passive items), in their order. A new kind of player-wide stack in PlayerState shows by adding its entries here as a further group.
func (g *orbitGame) buildEntries(h sim.PlayerState) []buildEntry {
	var es []buildEntry
	for _, wp := range h.WeaponList() {
		es = append(es, buildEntry{
			img:    g.art.weaponImage(wp.Kind, wp.Evolved),
			text:   g.ui.t("hud.level", l10n.Param("level", wp.Level)),
			name:   g.ui.t("hud.weapon", l10n.Param("weapon", g.ui.evolvedName(g.data, wp)), l10n.Param("level", wp.Level)),
			maxed:  wp.Level >= sim.MaxLevel,
			weapon: &wp,
		})
	}
	for b := sim.BoostKind(0); b < sim.NumBoostKinds; b++ {
		n := h.Boosts[b]
		if n <= 0 {
			continue
		}
		es = append(es, buildEntry{
			img:   g.art.pickups[sim.PickupMight+sim.PickupKind(b)],
			text:  fmt.Sprintf("x%d", n),
			name:  g.boostText(b, n),
			maxed: n >= g.data.Pickups.Boosts.Boost(b).Max,
			group: 1,
		})
	}
	for p := sim.PassiveKind(0); p < sim.NumPassiveKinds; p++ {
		n := h.Passives[p]
		if n <= 0 {
			continue
		}
		es = append(es, buildEntry{
			img:   g.art.pickups[sim.PickupVigor+sim.PickupKind(p)],
			text:  fmt.Sprintf("x%d", n),
			name:  g.passiveText(p, n),
			maxed: n >= g.data.Pickups.Passives.Passive(p).Max,
			group: 2,
		})
	}
	return es
}

// buildTileMax and buildGap are the largest tile of a build and the gap between two tiles, in points.
const (
	buildTileMax = 48
	buildGap     = 6
)

// buildLayout picks the largest tile, at most buildTileMax points, at which the entries fit in a box w by h points, each group starting a row of its own, and returns it with the columns a row holds.
func buildLayout(es []buildEntry, w, h float32) (tile float32, cols int) {
	for tile = buildTileMax; tile > 12; tile-- {
		cols = max(1, int((w+buildGap)/(tile+buildGap)))
		rows, n, group := 0, 0, -1
		for _, e := range es {
			if e.group != group || n == cols {
				rows++
				n = 0
				group = e.group
			}
			n++
		}
		if float32(rows)*(tile+buildGap)-buildGap <= h {
			return tile, cols
		}
	}
	return tile, max(1, int((w+buildGap)/(tile+buildGap)))
}

// drawBuild draws a hero's build into the screen node id of b: a tile per weapon with its picture and level, then a row of tiles for the player-wide stacks, each named for screen readers. When appear is not nil, it says how far tile i has popped in, from 0 to 1.
func (g *orbitGame) drawBuild(d *core.Drawing, b *gameui.BuiltScreen, id string, h sim.PlayerState, appear func(i int) float32) {
	w := b.Widget(id)
	if w == nil || w.Bounds().Size.Width <= 0 {
		return
	}
	bb := w.Bounds()
	const inset = 8
	bx, by := float32(bb.Origin.X)+inset, float32(bb.Origin.Y)+inset
	bw, bh := float32(bb.Size.Width)-2*inset, float32(bb.Size.Height)-2*inset
	es := g.buildEntries(h)
	tile, cols := buildLayout(es, bw, bh)
	x, y, n, group := bx, by, 0, -1
	for i, e := range es {
		if group < 0 {
			group = e.group
		} else if e.group != group || n == cols {
			x, y, n, group = bx, y+tile+buildGap, 0, e.group
		}
		if appear == nil {
			g.drawBuildTile(d, e, x, y, tile)
		} else if k := appear(i); k > 0 {
			d.Save()
			g.cardFade(d, easeOutCubic(k))
			c, sc := tile/2, 0.6+0.4*easeOutBack(k)
			d.Translate(x+c, y+c)
			d.Scale(sc, sc)
			g.drawBuildTile(d, e, -c, -c, tile)
			d.Restore()
		}
		node := fmt.Sprintf("%s-%d", id, i)
		d.Node(core.CanvasNode{ID: node, TestID: node, Role: core.RoleText, Label: e.name,
			Bounds: core.Bounds{Origin: core.Point{X: core.Points(x), Y: core.Points(y)}, Size: core.Size{Width: core.Points(tile), Height: core.Points(tile)}}})
		x += tile + buildGap
		n++
	}
}

// drawBuildTile draws one build entry on a navy tile sz points square at (x, y): its picture above and its level or count below, gold once it is at its most.
func (g *orbitGame) drawBuildTile(d *core.Drawing, e buildEntry, x, y, sz float32) {
	edge := colorGoldDeep
	if e.maxed {
		edge = colorGold
	}
	d.SetFillColor(colorNavyPanel).BeginPath().RoundRect(x, y, sz, sz, 8).Fill()
	d.SetStrokeColor(edge).SetLineWidth(1.25).BeginPath().RoundRect(x+0.6, y+0.6, sz-1.2, sz-1.2, 7.4).Stroke()
	icon := sz * 0.56
	if e.weapon != nil {
		g.drawWeaponIcon(d, *e.weapon, x+sz/2, y+sz*0.4, icon)
	} else {
		iw := icon
		if e.img.h > e.img.w {
			iw = icon * e.img.w / e.img.h
		}
		drawImage(d, e.img, x+sz/2, y+sz*0.4, iw, 0, false)
	}
	color := colorWhite
	if e.maxed {
		color = colorGold
	}
	font := core.Font{Size: core.Points(max(10, sz*0.26)), Weight: core.FontWeightBold}
	d.SetTextAlign(core.TextAlignCenter)
	d.SetTextBaseline(core.BaselineMiddle)
	textOutlined(d, e.text, x+sz/2, y+sz-float32(font.Size)*0.55-2, font, color, colorNavy, 3)
}

// drawKiller draws what the result names in its killer row's picture, popping in with the side column: the portrait of the student who felled the hero, the monster or the sigil that did, or for a clear the final boss the hero felled.
func (g *orbitGame) drawKiller(d *core.Drawing) {
	r := g.run
	w := g.ui.result.Widget("result_killer_pic")
	row, _ := g.ui.result.Widget("result_killer_row").(*gameui.HBox)
	if pic, ok := w.(*gameui.ColorRect); !ok || pic.Hidden || row == nil || row.Hidden || w.Bounds().Size.Width <= 0 {
		return
	}
	b := w.Bounds()
	x, y, sz := float32(b.Origin.X), float32(b.Origin.Y), float32(b.Size.Width)
	cx, cy, rad := x+sz/2, y+sz/2, sz/2
	k := r.hero.KilledBy
	monster, student, sigil := sim.MonsterKind(0), "", false
	switch {
	case r.result.Cleared:
		monster = g.finalBoss()
	case k.Kind == sim.RefPlayer:
		student = k.Skin
	case k.Kind == sim.RefMonster:
		monster = k.Monster
	case k.Kind == sim.RefSigil:
		sigil = true
	}
	// The picture pops in with the side column.
	pop := g.cardShare(sideAt, sideSteps)
	if pop <= 0 {
		return
	}
	d.Save()
	g.cardFade(d, easeOutCubic(pop))
	sc := 0.7 + 0.3*easeOutBack(pop)
	d.Translate(cx, cy)
	d.Scale(sc, sc)
	d.Translate(-cx, -cy)
	d.Save()
	d.BeginPath().Ellipse(cx, cy, rad-1, rad-1).Clip()
	switch {
	case sigil:
		// A burst sigil, still: its disc full and its rune at rest.
		g.drawSigilMark(d, cx, cy, rad*0.62, 1.5, 1, 0)
	case student != "":
		if img, ok := g.art.portraits[student]; ok {
			// The portrait's face sits in its upper half: show the head and shoulders, a little larger than the circle.
			s := sz * 1.25
			d.DrawImageIn(img.src, cx-s/2, y-sz*0.06, s, s)
		}
	default:
		a := g.art.monsters[g.data.Monsters[monster].ID]
		if f := a.walk.at(0); f.Height > 0 {
			scale := min(sz*0.86/f.Width, sz*0.86/f.Height)
			drawArtFrame(d, a, f, cx, y+sz*0.93, scale, scale, 0)
		}
	}
	d.Restore()
	edge := colorGoldDeep
	if student == "" {
		edge = core.RGB(0xc0407a)
	}
	d.SetStrokeColor(edge).SetLineWidth(1.5).BeginPath().Ellipse(cx, cy, rad-0.75, rad-0.75).Stroke()
	d.Restore()
}
