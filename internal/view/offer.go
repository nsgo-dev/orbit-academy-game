package view

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/nsgo-dev/nsgo-game/pkg/gameui"
	"github.com/nsgo-dev/nsgo-game/pkg/l10n"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

const (
	// offerGuard is how long after an offer opens its cards take no choice, so a key, a button or a tap meant for the run does not take a card unseen.
	offerGuard = 350 * time.Millisecond
	// offerIntro is how long the offer rises into place; with reduce motion it shows at once.
	offerIntro = 220 * time.Millisecond
	// offerTime is how long an offer waits for a choice once its guard is over before it takes its recommended card itself (sim.RecommendedCard), and offerWarn the last stretch of it, where the bar turns warm and ticks each second.
	offerTime = 8 * time.Second
	offerWarn = 3 * time.Second
)

// colorOfferWarm is the countdown bar's colour in its last offerWarn.
var colorOfferWarm = core.RGB(0xff8a5c)

// offerShowing reports whether the hero's first offer waits for a choice: the run stands still under the offer screen until they take a card. It does not show once the run is lost or won, nor in the step that carries the choice just made.
func (g *orbitGame) offerShowing() bool {
	if g.screen != screenPlay || g.run == nil || g.offerChoice != 0 || g.run.world.Over() || g.run.world.Won() {
		return false
	}
	h, ok := g.run.view.Player(g.run.human)
	return ok && h.Alive && h.NumOffers > 0
}

// followOffer notices an offer opening: it notes the time for the guard and the rise, fills in the cards for screen readers and drops the input held for the run.
func (g *orbitGame) followOffer() {
	if g.autoOffers && g.offerShowing() {
		g.offerChoice = 1
	}
	open := g.offerShowing()
	if open && !g.offerOpen {
		g.offerAt, g.offerShown = g.clock, 0
		g.offerUntimed = g.untimedOffers()
		g.ui.offer.Root.ClearFocus()
		g.syncOffer()
		g.clearInput()
	}
	g.offerOpen = open
}

// untimedOffers reports whether offers wait for a choice however long it takes: while a screen reader runs, as reading the cards out takes longer than any countdown would fairly give (WCAG 2.2.1).
func (g *orbitGame) untimedOffers() bool { return g.cx.Env().ScreenReader() }

// offerLeft is how long the offer on show waits before it takes its recommended card: the whole offerTime through the guard, then less for every step it shows with the run not paused.
func (g *orbitGame) offerLeft() time.Duration {
	return min(offerTime, max(0, offerTime+offerGuard-g.offerShown))
}

// offerSecondsLeft is offerLeft in whole seconds, rounded up, as the countdown shows it.
func offerSecondsLeft(left time.Duration) int { return int((left + time.Second - 1) / time.Second) }

// countOffer runs the countdown of the offer on show for one step dt while the run is not paused: a soft tick each second of its last offerWarn, and its recommended card taken, as a press would take it, when it runs out. Under a screen reader it does not run (untimedOffers).
func (g *orbitGame) countOffer(dt time.Duration) {
	if !g.offerShowing() || g.paused {
		return
	}
	if untimed := g.untimedOffers(); untimed != g.offerUntimed {
		g.offerUntimed = untimed
		g.syncOffer()
	}
	if g.offerUntimed {
		return
	}
	before := offerSecondsLeft(g.offerLeft())
	g.offerShown += dt
	left := g.offerLeft()
	if s := offerSecondsLeft(left); s < before && s > 0 && time.Duration(s)*time.Second <= offerWarn {
		g.sounds.play(sfxTick, 0.8)
	}
	if left == 0 {
		h, _ := g.run.view.Player(g.run.human)
		g.chooseOffer(sim.RecommendedCard(g.data, h))
	}
}

// chooseOffer takes card n (from 1) of the hero's first offer: the next step carries it to the world as Input.Choice.
func (g *orbitGame) chooseOffer(n int) {
	if !g.offerShowing() || g.paused || g.clock-g.offerAt < offerGuard {
		return
	}
	h, _ := g.run.view.Player(g.run.human)
	if n < 1 || n > h.Offers[0].NumCards {
		return
	}
	g.offerChoice = n
	g.offerOpen = false
	g.ui.offer.Root.ClearFocus()
	g.clearInput()
	g.touch.Wake()
}

// offerCardID is the id of card i (from 0) of the offer screen in the current device class.
func (g *orbitGame) offerCardID(i int) string { return g.ui.hudID(fmt.Sprintf("offer_%d", i+1)) }

// offerCard is what one card of an offer shows: its picture, its name, the change it makes (a new weapon, a level, a stack, an evolution) and a line on what it does. A weapon's card draws weapon as its picture, with the evolutions' mark once it evolves; a card that leads to an evolution, the catalyst a weapon lacks or the level that brings a weapon holding its catalyst to its most, marks its corner with the evolved weapon, leads.
type offerCard struct {
	img                  imageRef
	name, change, effect string
	weapon, leads        *sim.WeaponState
}

// describeCard says what card c offers a hero h.
func (g *orbitGame) describeCard(h sim.PlayerState, c sim.OfferCard) offerCard {
	t := g.ui.t
	var leads *sim.WeaponState
	if k, ok := g.data.CatalystFor(&h, c, g.data.Pickups.Offers.CatalystLevel); ok {
		leads = &sim.WeaponState{Kind: k, Level: sim.MaxLevel, Evolved: true}
	}
	switch c.Kind {
	case sim.OfferEvolve:
		ws := sim.WeaponState{Kind: c.Weapon, Level: sim.MaxLevel, Evolved: true}
		return offerCard{img: g.art.weaponImage(c.Weapon, true), name: g.ui.evolvedName(g.data, ws), change: t("offer.evolve"), effect: t("offer.evolve." + g.data.WeaponID(ws)), weapon: &ws}
	case sim.OfferWeapon:
		return offerCard{img: g.art.weapons[c.Weapon], name: g.ui.weaponName(g.data, c.Weapon), change: t("offer.new"), effect: t("offer.weapon." + c.Weapon.String())}
	case sim.OfferLevel:
		from := h.Level(c.Weapon)
		to := min(from+1, sim.MaxLevel)
		// The damage the weapon deals, with the hero's Might (Data.PlayerStats).
		a, b := g.data.PlayerStats(&h, sim.WeaponState{Kind: c.Weapon, Level: from}), g.data.PlayerStats(&h, sim.WeaponState{Kind: c.Weapon, Level: to})
		effect := t("offer.damage", l10n.Param("from", int(math.Round(a.Damage))), l10n.Param("to", int(math.Round(b.Damage))))
		if b.Count != a.Count {
			effect = t("offer.count", l10n.Param("from", a.Count), l10n.Param("to", b.Count))
		}
		return offerCard{img: g.art.weapons[c.Weapon], name: g.ui.weaponName(g.data, c.Weapon), change: t("offer.level", l10n.Param("from", from), l10n.Param("to", to)), effect: effect, leads: leads}
	case sim.OfferBoost, sim.OfferPassive:
		n := 0
		if b, ok := c.Pickup.Boost(); ok {
			n = h.Boosts[b]
		} else if k, ok := c.Pickup.Passive(); ok {
			n = h.Passives[k]
		}
		effect, _ := g.stackText(c.Pickup, n+1)
		return offerCard{img: g.art.pickups[c.Pickup], name: t("pickup." + c.Pickup.String()), change: t("offer.stack", l10n.Param("from", n), l10n.Param("to", n+1)), effect: effect, leads: leads}
	}
	return offerCard{img: g.art.pickups[sim.PickupHeart], name: t("offer.healName"), change: t("offer.heal", l10n.Param("hp", int(math.Round(g.data.Pickups.Offers.Heal)))), effect: t("offer.healEffect")}
}

// syncOffer fills the offer screen's cards from the hero's first offer: each card's text is what a screen reader says for it, and the cards the offer does not have hide.
func (g *orbitGame) syncOffer() {
	h, ok := g.run.view.Player(g.run.human)
	if !ok || h.NumOffers == 0 {
		return
	}
	o := h.Offers[0]
	rec := sim.RecommendedCard(g.data, h)
	for i := range sim.OfferCards {
		text := ""
		if i < o.NumCards {
			c := g.describeCard(h, o.Cards[i])
			text = g.ui.t("offer.card", l10n.Param("name", c.name), l10n.Param("change", c.change), l10n.Param("effect", c.effect))
			if i+1 == rec {
				text = g.ui.t("offer.recommendedCard", l10n.Param("card", text))
			}
		}
		// Every device class's copy on both layouts, so a window resized across classes or a phone turned while the offer shows reads the same cards.
		for _, m := range g.ui.offers() {
			for _, class := range offerClasses {
				if b := button(m, fmt.Sprintf("offer_%s_%d", class, i+1)); b != nil {
					b.Hidden, b.Text = i >= o.NumCards, text
				}
			}
		}
	}
	// The countdown's row draws its bar and says nothing, or says the offer waits where it does not count down.
	timer := ""
	if g.offerUntimed {
		timer = g.ui.t("offer.untimed")
	}
	for _, m := range g.ui.offers() {
		for _, class := range offerClasses {
			if l := label(m, "offer_"+class+"_timer"); l != nil {
				l.Text = timer
			}
		}
	}
}

// offerClasses are the suffixes of the offer screen's per-class nodes.
var offerClasses = [...]string{"phone", "tablet", "desktop"}

// offers returns both offer layouts, the cards side by side and stacked: the game fills both, so turning the device shows the same offer.
func (s *screens) offers() [2]*gameui.BuiltScreen {
	return [2]*gameui.BuiltScreen{s.offerWide, s.offerTall}
}

// tallOfferBelow is the widest view, in points inside the safe area, that shows the stacked offer on a phone held upright: the phone's side-by-side cards need about this much, as the result card's two columns do.
const tallOfferBelow = tallResultBelow

// pickOffer shows the stacked offer on a phone held upright, too narrow for its three cards side by side, else the offer of the device class, keeping the focus on the card it was on. Tablets and desktops keep their side-by-side cards at any shape.
func (g *orbitGame) pickOffer(size core.Size, safe core.Edges) {
	want := g.ui.offerWide
	if g.class == gameui.DevicePhone && size.Height > size.Width && float32(size.Width-safe.Left-safe.Right) < tallOfferBelow {
		want = g.ui.offerTall
	}
	old := g.ui.offer
	if want == old {
		return
	}
	g.ui.offer = want
	// Both layouts give their cards the same ids, so the focus moves to the same card.
	focused := old.Navigator.Focused()
	old.Root.ClearFocus()
	want.Root.ClearFocus()
	if focused == nil {
		return
	}
	for id, w := range old.Nodes {
		if w == focused {
			if b := button(want, id); b != nil {
				want.Navigator.SetFocus(b)
			}
		}
	}
}

// setupOffer makes the offer screens' buttons draw their cards and steps their focus round the cards with the arrows, the D-pad and the stick: across the side-by-side cards and up and down the stacked ones, each way round from the last card to the first.
func (g *orbitGame) setupOffer() {
	for _, m := range g.ui.offers() {
		for _, class := range offerClasses {
			var cards []gameui.Widget
			for i := range sim.OfferCards {
				b := button(m, fmt.Sprintf("offer_%s_%d", class, i+1))
				if b == nil {
					continue
				}
				b.TextDrawer = func(d *core.Drawing, p gameui.TextDrawParams) { g.drawOfferCard(d, p.Bounds, i) }
				b.FrameDrawer = func(d *core.Drawing, bounds core.Bounds, st gameui.WidgetState) {
					evolve := g.offerCardKind(i) == sim.OfferEvolve
					fill, edge, width := core.RGBA(0x1a2650, 0.96), colorGoldDeep.Faded(0.85), float32(1.5)
					if evolve {
						// An evolution's card is framed in gold over a warmer fill, so it stands out from the start.
						fill, edge, width = core.RGBA(0x3a2f4a, 0.97), colorGold, 3
					}
					if st.Hovered || st.Focused {
						fill, edge = core.RGBA(0x243466, 0.98), colorGold
						if evolve {
							fill = core.RGBA(0x4a3a58, 0.98)
						}
					}
					if st.Pressed {
						fill = mix(fill, colorNavy, 0.3)
					}
					x, y, w, h := float32(bounds.Origin.X), float32(bounds.Origin.Y), float32(bounds.Size.Width), float32(bounds.Size.Height)
					d.SetFillColor(fill).BeginPath().RoundRect(x, y, w, h, 14).Fill()
					d.SetStrokeColor(edge).SetLineWidth(width).BeginPath().RoundRect(x+width/2, y+width/2, w-width, h-width, 14-width/2).Stroke()
				}
				cards = append(cards, b)
			}
			if l := label(m, "offer_"+class+"_timer"); l != nil {
				l.TextAlign = core.TextAlignCenter
				l.DrawBackground = g.drawOfferTimer
			}
			n := len(cards)
			for i, w := range cards {
				prev, next := cards[(i-1+n)%n], cards[(i+1)%n]
				m.Navigator.SetOverrides(w, gameui.NavOverrides{Left: prev, Right: next, Up: prev, Down: next})
			}
		}
	}
}

// offerCardKind is the kind of card i (from 0) of the hero's first offer, sim.OfferHeal without one.
func (g *orbitGame) offerCardKind(i int) sim.OfferKind {
	if g.run == nil {
		return sim.OfferHeal
	}
	h, ok := g.run.view.Player(g.run.human)
	if !ok || h.NumOffers == 0 || i >= h.Offers[0].NumCards {
		return sim.OfferHeal
	}
	return h.Offers[0].Cards[i].Kind
}

// drawOfferPicture draws card c's picture centred at (x, y), icon points across: a weapon's with its mark once evolved, else the card's own.
func (g *orbitGame) drawOfferPicture(d *core.Drawing, c offerCard, x, y, icon float32) {
	if c.weapon != nil {
		g.drawWeaponIcon(d, *c.weapon, x, y, icon)
		return
	}
	iw := icon
	if c.img.h > c.img.w {
		iw = icon * c.img.w / c.img.h
	}
	drawImage(d, c.img, x, y, iw, 0, false)
}

// drawOfferLeads marks a card that leads to an evolution in its corner at (x, y) with the evolved weapon it leads to, size points across.
func (g *orbitGame) drawOfferLeads(d *core.Drawing, c offerCard, x, y, size float32) {
	if c.leads == nil {
		return
	}
	d.SetFillColor(colorNavy.Faded(0.85)).BeginPath().Ellipse(x, y, size*0.62, size*0.62).Fill()
	d.SetStrokeColor(colorGold).SetLineWidth(1.25).BeginPath().Ellipse(x, y, size*0.62, size*0.62).Stroke()
	g.drawWeaponIcon(d, *c.leads, x, y, size*0.7)
}

// drawOfferCard draws card i of the hero's first offer in bounds: its picture, its name, the change in gold and what it does, with the key that takes it in a corner where there are keys.
func (g *orbitGame) drawOfferCard(d *core.Drawing, bounds core.Bounds, i int) {
	h, ok := g.run.view.Player(g.run.human)
	if !ok || h.NumOffers == 0 || i >= h.Offers[0].NumCards {
		return
	}
	c := g.describeCard(h, h.Offers[0].Cards[i])
	x, y, w, ht := float32(bounds.Origin.X), float32(bounds.Origin.Y), float32(bounds.Size.Width), float32(bounds.Size.Height)
	if w > ht*1.5 {
		g.drawOfferRow(d, bounds, i, i+1 == sim.RecommendedCard(g.data, h), c)
		return
	}
	cx := x + w/2
	scale := ht / 220
	icon := 70 * scale
	d.SetFillColor(core.RGBA(0x6ee7ff, 0.12)).BeginPath().Ellipse(cx, y+ht*0.27, icon*0.62, icon*0.62).Fill()
	g.drawOfferPicture(d, c, cx, y+ht*0.27, icon)
	d.SetTextAlign(core.TextAlignCenter)
	d.SetTextBaseline(core.BaselineMiddle)
	textOutlined(d, c.name, cx, y+ht*0.56, core.Font{Size: core.Points(18 * scale), Weight: core.FontWeightBold}, colorWhite, colorNavy, 3)
	textOutlined(d, c.change, cx, y+ht*0.71, core.Font{Size: core.Points(15 * scale), Weight: core.FontWeightBold}, colorGold, colorNavy, 3)
	d.SetFillColor(core.RGB(0xc7d0e8))
	d.FillText(c.effect, cx, y+ht*0.85, core.Font{Size: core.Points(13 * scale), Weight: core.FontWeightSemibold})
	if i+1 == sim.RecommendedCard(g.data, h) {
		g.drawOfferBadge(d, x, y, w, scale)
	}
	g.drawOfferKey(d, x, y, i, scale)
	g.drawOfferLeads(d, c, x+w-22*scale, y+ht*0.27+icon*0.3, 30*scale)
}

// drawOfferRow draws card i, c, as a row of the stacked offer in bounds: its picture on the left, and on its right its name, the change in gold and what it does over up to two lines, with the recommended badge in the top right corner and the key that takes it in the top left where there are keys. Its words are as large as the phone's side-by-side cards draw them or larger, and shrink only to fit the row.
func (g *orbitGame) drawOfferRow(d *core.Drawing, bounds core.Bounds, i int, recommended bool, c offerCard) {
	x, y, w, ht := float32(bounds.Origin.X), float32(bounds.Origin.Y), float32(bounds.Size.Width), float32(bounds.Size.Height)
	scale := ht / 124
	icon := 64 * scale
	ix, iy := x+ht*0.47, y+ht/2
	d.SetFillColor(core.RGBA(0x6ee7ff, 0.12)).BeginPath().Ellipse(ix, iy, icon*0.62, icon*0.62).Fill()
	g.drawOfferPicture(d, c, ix, iy, icon)
	tx := x + ht*0.95
	tw := x + w - 14*scale - tx
	d.SetTextAlign(core.TextAlignStart)
	d.SetTextBaseline(core.BaselineMiddle)
	name := fitFont(d, c.name, core.Font{Size: core.Points(17 * scale), Weight: core.FontWeightBold}, tw)
	textOutlined(d, c.name, tx, y+ht*0.30, name, colorWhite, colorNavy, 3)
	change := fitFont(d, c.change, core.Font{Size: core.Points(14 * scale), Weight: core.FontWeightBold}, tw)
	textOutlined(d, c.change, tx, y+ht*0.52, change, colorGold, colorNavy, 3)
	d.SetFillColor(core.RGB(0xc7d0e8))
	effect := core.Font{Size: core.Points(12 * scale), Weight: core.FontWeightSemibold}
	lines := splitLine(c.effect, tw, func(text string) float32 { return d.MeasureText(text, effect) })
	for _, l := range lines {
		effect = fitFont(d, l, effect, tw)
	}
	if len(lines) == 1 {
		d.FillText(lines[0], tx, y+ht*0.75, effect)
	} else {
		d.FillText(lines[0], tx, y+ht*0.69, effect)
		d.FillText(lines[1], tx, y+ht*0.69+float32(effect.Size)*1.25, effect)
	}
	d.SetTextAlign(core.TextAlignCenter)
	if recommended {
		g.drawOfferBadge(d, x, y, w, 0.9*scale)
	}
	g.drawOfferKey(d, x, y, i, 0.9*scale)
	g.drawOfferLeads(d, c, ix+icon*0.42, iy+icon*0.38, 26*scale)
}

// splitLine splits text into two lines where it is wider than width as measure measures it: at the last space that leaves the first line within width, or, for a language written without spaces or a first word too long for the line, at the last character that does, never before a combining mark, so a Thai vowel or tone mark stays on its letter. Text that fits, or that cannot be split, stays one line.
func splitLine(text string, width float32, measure func(string) float32) []string {
	if measure(text) <= width {
		return []string{text}
	}
	runes := []rune(text)
	// last returns the last cut after which the first line fits, among the runes ok allows a cut before, or 0 for none.
	last := func(ok func(r rune) bool) int {
		cut := 0
		for j := 1; j < len(runes); j++ {
			if !ok(runes[j]) {
				continue
			}
			if measure(string(runes[:j])) > width {
				break
			}
			cut = j
		}
		return cut
	}
	cut := 0
	if strings.ContainsRune(text, ' ') {
		cut = last(func(r rune) bool { return r == ' ' })
	}
	if cut == 0 {
		cut = last(func(r rune) bool { return !unicode.In(r, unicode.Mn, unicode.Mc, unicode.Me) })
	}
	if cut == 0 {
		return []string{text}
	}
	return []string{strings.TrimSpace(string(runes[:cut])), strings.TrimSpace(string(runes[cut:]))}
}

// drawOfferBadge draws the recommended badge in the top right corner of the card at x, y, w wide, at scale: the card the offer takes when its time runs out, marked from the start.
func (g *orbitGame) drawOfferBadge(d *core.Drawing, x, y, w, scale float32) {
	text := g.ui.t("offer.recommended")
	font := core.Font{Size: core.Points(11 * scale), Weight: core.FontWeightBold}
	bh := 18 * scale
	bw := min(d.MeasureText(text, font)+12*scale, w-40*scale)
	font = fitFont(d, text, font, bw-12*scale)
	bx, by := x+w-8-bw, y+8
	d.SetFillColor(colorGold).BeginPath().RoundRect(bx, by, bw, bh, bh/2).Fill()
	d.SetFillColor(colorNavy)
	d.FillText(text, bx+bw/2, by+bh/2, font)
}

// drawOfferKey draws the key that takes card i in the top left corner of the card at x, y, at scale, for keyboards; touch screens show none.
func (g *orbitGame) drawOfferKey(d *core.Drawing, x, y float32, i int, scale float32) {
	if g.touchDevice() {
		return
	}
	k := 20 * scale
	d.SetStrokeColor(colorGoldDeep.Faded(0.7)).SetLineWidth(1).BeginPath().RoundRect(x+8, y+8, k, k, 5).Stroke()
	d.SetFillColor(colorGold)
	d.FillText(slotKeys[i], x+8+k/2, y+8+k/2, core.Font{Size: core.Points(12 * scale), Weight: core.FontWeightBold})
}

// drawOfferTimer draws the countdown's row in bounds: a bar that drains from full to empty over offerTime with the seconds left at its end, gold and then warm for the last offerWarn. With reduce motion the bar stands still between whole seconds. Nothing shows where offers do not count down; the row's label says so instead.
func (g *orbitGame) drawOfferTimer(d *core.Drawing, bounds core.Bounds) {
	if g.offerUntimed || !g.offerShowing() {
		return
	}
	left := g.offerLeft()
	secs := offerSecondsLeft(left)
	frac := float32(left) / float32(offerTime)
	if g.reduceMotion() {
		frac = float32(time.Duration(secs)*time.Second) / float32(offerTime)
	}
	fill := colorGold
	if left <= offerWarn {
		fill = colorOfferWarm
	}
	x, y, w, h := float32(bounds.Origin.X), float32(bounds.Origin.Y), float32(bounds.Size.Width), float32(bounds.Size.Height)
	num := h * 1.6
	bar := min(6, h/2)
	bw := w - num
	by := y + (h-bar)/2
	d.SetFillColor(core.RGBA(0xffffff, 0.12)).BeginPath().RoundRect(x, by, bw, bar, bar/2).Fill()
	if fw := bw * frac; fw > 0 {
		d.SetFillColor(fill).BeginPath().RoundRect(x, by, max(fw, bar), bar, bar/2).Fill()
	}
	d.SetTextAlign(core.TextAlignCenter)
	d.SetTextBaseline(core.BaselineMiddle)
	d.SetFillColor(fill)
	d.FillText(strconv.Itoa(secs), x+bw+num/2, y+h/2, core.Font{Size: core.Points(h * 0.85), Weight: core.FontWeightBold})
}

// drawOffer draws the offer screen over the still run, rising into place as it opens unless motion is reduced.
func (g *orbitGame) drawOffer(d *core.Drawing, bounds core.Bounds) {
	m := g.ui.offer
	k := float32(1)
	if !g.reduceMotion() {
		k = float32(min(1, float64(g.clock-g.offerAt)/float64(offerIntro)))
		k = 1 - (1-k)*(1-k)
	}
	d.Save()
	d.SetAlpha(k)
	d.Translate(0, (1-k)*18)
	m.Draw(d, bounds)
	d.Restore()
}
