package view

import (
	"fmt"
	"strings"

	"github.com/nsgo-dev/nsgo-game/pkg/gameui"
	"github.com/nsgo-dev/nsgo-game/pkg/l10n"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// loadout is what a run starts with: for now, the chapter it plays. Retry starts the next run with the same one.
type loadout struct {
	Chapter int
}

// chapterCardID is the node id of chapter ch's card on the chapter menu.
func chapterCardID(ch int) string { return fmt.Sprintf("chapter_%d", ch+1) }

// chapterMenus returns both layouts of the chapter menu: side by side, and stacked for a phone held upright.
func (s *screens) chapterMenus() [2]*gameui.BuiltScreen { return s.layouts("chapter") }

// setupChapters makes the chapter menus' cards draw their chapter and steps the focus along the cards with the arrows, the D-pad and the stick, in the order they show. Side by side, left and right go round from the last card to the first, and up and down leave the cards for the buttons below them; stacked, up and down step from card to card, and down from the last card goes on to the characters.
func (g *orbitGame) setupChapters() {
	for layout, m := range g.ui.chapterMenus() {
		var cards []gameui.Widget
		for ch := range g.data.Chapters {
			b := button(m, chapterCardID(ch))
			if b == nil {
				continue
			}
			b.TextDrawer = func(d *core.Drawing, p gameui.TextDrawParams) { g.drawChapterCard(d, p.Bounds, ch) }
			b.FrameDrawer = func(d *core.Drawing, bounds core.Bounds, st gameui.WidgetState) {
				g.drawChapterFrame(d, bounds, ch, st)
			}
			cards = append(cards, b)
		}
		n := len(cards)
		for i, w := range cards {
			if layout == 0 {
				m.Navigator.SetOverrides(w, gameui.NavOverrides{Left: cards[(i-1+n)%n], Right: cards[(i+1)%n]})
				continue
			}
			var o gameui.NavOverrides
			if i > 0 {
				o.Up = cards[i-1]
			}
			if i < n-1 {
				o.Down = cards[i+1]
			} else if b := button(m, heroButtonID(g.data.Characters[0].Skin)); b != nil {
				// Down from the last card goes on to the characters, from their first.
				o.Down = b
			}
			m.Navigator.SetOverrides(w, o)
		}
		if l := label(m, "loadout_balance"); l != nil {
			l.TextAlign = core.TextAlignEnd
		}
		// Stacked, the line under the characters (its name, trait and weapon) takes up to three lines where one is too narrow for it.
		if l := label(m, "loadout_trait"); l != nil && layout == 1 {
			l.TextAlign, l.TextDrawer = core.TextAlignCenter, drawThreeLines
		}
		for i := range g.data.Characters {
			c := &g.data.Characters[i]
			if b := button(m, heroButtonID(c.Skin)); b != nil {
				b.TextDrawer = func(*core.Drawing, gameui.TextDrawParams) {}
				b.FrameDrawer = func(d *core.Drawing, bounds core.Bounds, st gameui.WidgetState) { g.drawHeroChip(d, bounds, c, st) }
			}
		}
		for k := range sim.NumWeaponKinds {
			if b := button(m, extraButtonID(k)); b != nil {
				b.TextDrawer = func(*core.Drawing, gameui.TextDrawParams) {}
				b.FrameDrawer = func(d *core.Drawing, bounds core.Bounds, st gameui.WidgetState) { g.drawExtraChip(d, bounds, k, st) }
			}
		}
	}
}

// heroButtonID is the node id of character skin's button on the loadout menu, and extraButtonID that of weapon k's chip in the head start's row.
func heroButtonID(skin string) string       { return "hero_" + skin }
func extraButtonID(k sim.WeaponKind) string { return "extra_" + k.String() }

// loadoutClicks are the loadout menu's character buttons and weapon chips' actions, by node id.
func (g *orbitGame) loadoutClicks(clicks map[string]func()) {
	for _, c := range g.data.Characters {
		clicks[heroButtonID(c.Skin)] = func() { g.chooseHero(c.Skin) }
	}
	for k := range sim.NumWeaponKinds {
		clicks[extraButtonID(k)] = func() { g.chooseExtra(k) }
	}
}

// headStart returns the rank of the head start the player has bought.
func (g *orbitGame) headStart() int {
	for _, u := range g.data.Meta.Upgrades {
		if u.Kind == sim.UpgradeHeadStart {
			return g.prof.rank(u.ID)
		}
	}
	return 0
}

// chooseHero picks character skin on the loadout menu, or, while it is locked, asks whether to unlock it.
func (g *orbitGame) chooseHero(skin string) {
	if !g.prof.owns(g.data, skin) {
		g.askUnlock(skin)
		return
	}
	if skin == g.prof.loadout(g.data).Hero {
		return
	}
	g.prof.Hero = skin
	g.saveProfile()
	g.art.bakePortrait(g.cx, skin)
	g.fillChapters()
	g.haptics.Selection()
}

// chooseExtra picks weapon k as the head start's second weapon; without the head start, or for the character's own weapon, it does nothing.
func (g *orbitGame) chooseExtra(k sim.WeaponKind) {
	l := g.prof.loadout(g.data)
	if sig, _ := g.data.Signature(l.Hero); g.headStart() < 1 || k == sig || k.String() == l.Extra {
		return
	}
	g.prof.Extra = k.String()
	g.saveProfile()
	g.fillChapters()
	g.haptics.Selection()
}

// askUnlock asks, over the loadout menu, whether to spend the starlight character skin costs on unlocking it, saying what its trait and weapon are.
func (g *orbitGame) askUnlock(skin string) {
	if _, ok := g.data.Character(skin); !ok {
		return
	}
	// As for giving a run up, the focus moves to the safe answer when the player was steering with keys or a controller.
	steering := g.ui.chapters.Navigator.Focused() != nil
	g.unlockAsk = skin
	g.confirmOpen = true
	g.fillUnlock("")
	g.ui.confirm.Root.ClearFocus()
	if steering {
		g.ui.confirm.Navigator.SetFocus(button(g.ui.confirm, "confirm_cancel"))
	}
	g.clearInput()
}

// fillUnlock writes the dialog's question for character g.unlockAsk, with problem, why the last try failed, in place of its body when there is one. The yes button reads the cost, gold, and is disabled when the player cannot buy the character; the note under the body says why (the session is read-only, or the starlight is short) and how much starlight the player holds.
func (g *orbitGame) fillUnlock(problem string) {
	ui := g.ui
	c, _ := g.data.Character(g.unlockAsk)
	sig, _ := g.data.Signature(c.Skin)
	label(ui.confirm, "confirm_title").Text = ui.t("loadout.unlockTitle", l10n.Param("name", ui.t("char."+c.Skin+".name")))
	body := ui.t("char."+c.Skin+".trait") + " · " + ui.t("loadout.signature", l10n.Param("weapon", ui.weaponName(g.data, sig)))
	if problem != "" {
		body = problem
	}
	label(ui.confirm, "confirm_body").Text = body
	button(ui.confirm, "confirm_cancel").Text = ui.t("board.back")
	yes := button(ui.confirm, "confirm_quit")
	yes.Text = ui.t("loadout.unlockGo", l10n.Param("cost", ui.num(c.Cost)))
	yes.Background, yes.TextColor = colorGoldDeep, colorNavy
	yes.Disabled = g.store.readOnly || g.prof.Starlight < c.Cost
	note := label(ui.confirm, "confirm_note")
	note.Hidden = false
	switch held := ui.t("shop.balance", l10n.Param("starlight", ui.num(g.prof.Starlight))); {
	case g.store.readOnly:
		note.Text = ui.t("shop.readOnly")
	case g.prof.Starlight < c.Cost:
		note.Text = ui.t("shop.notEnough") + " · " + held
	default:
		note.Text = held
	}
}

// unlockHero unlocks the character the dialog asks about, saving it at once, and picks it; a purchase that failed says why in the dialog.
func (g *orbitGame) unlockHero() {
	skin := g.unlockAsk
	if err := g.store.unlockHero(&g.prof, skin); err != nil {
		g.fillUnlock(g.purchaseError(err))
		return
	}
	g.closeConfirm()
	g.haptics.Selection()
	g.fillShop()
	g.chooseHero(skin)
}

// openChapters shows the chapter menu over the title, the chosen chapter's set loading behind it and, the first time, the cards' grounds, and the hint about a chapter just opened the first time one is.
func (g *orbitGame) openChapters() {
	g.chapterOpen = true
	g.chapterHint = false
	for ch := 1; ch < len(g.data.Chapters); ch++ {
		if g.prof.unlocked(g.data, ch) && !g.prof.Hints.has(hintChapterUnlocked) {
			g.chapterHint = true
			g.prof.Hints |= 1 << hintChapterUnlocked
			g.saveProfile()
			break
		}
	}
	g.prefetchChapter(g.pick)
	if c := &g.load.cards; c.state == loadIdle && g.load.shared.state == loadReady {
		g.loadSet(c)
	}
	g.fillChapters()
	for _, m := range g.ui.chapterMenus() {
		m.Root.ClearFocus()
	}
	g.clearInput()
}

// closeChapters goes back from the chapter menu to the title, ending a start that waits.
func (g *orbitGame) closeChapters() {
	g.chapterOpen = false
	g.load.waitWorld = false
	g.fillStart()
	g.fillBest()
	g.ui.title.Root.ClearFocus()
	g.clearInput()
}

// chooseChapter chooses chapter ch on the chapter menu and starts loading its art; choosing the chosen chapter again starts it. A locked chapter cannot be chosen.
func (g *orbitGame) chooseChapter(ch int) {
	if ch < 0 || ch >= len(g.data.Chapters) || !g.prof.unlocked(g.data, ch) {
		return
	}
	if ch == g.pick {
		g.goChapter()
		return
	}
	g.pick = ch
	g.load.waitWorld = false
	g.prof.Chapter = g.data.ChapterIDs[ch]
	g.saveProfile()
	g.prefetchChapter(ch)
	g.fillChapters()
	g.fillBest()
	g.haptics.Selection()
}

// startChapter starts a run of the chosen chapter.
func (g *orbitGame) startChapter() {
	g.loadout = loadout{Chapter: g.pick}
	g.startRun()
}

// chapterLockedText says what opens chapter ch: clearing the chapter before it.
func (g *orbitGame) chapterLockedText(ch int) string {
	return g.ui.t("chapter.locked", l10n.Param("name", g.ui.chapterName(g.data, ch-1)))
}

// fillChapters writes the chapter menus: each card's name for screen readers, the hint about a chapter just opened, and the start button for the chosen chapter's set, disabled and reading its progress while it loads after a start, offering to try again when it failed.
func (g *orbitGame) fillChapters() {
	if g.ui.chapters == nil || len(g.load.chapters) == 0 {
		return
	}
	s := g.goSet()
	for _, m := range g.ui.chapterMenus() {
		for ch := range g.data.Chapters {
			b := button(m, chapterCardID(ch))
			if b == nil {
				continue
			}
			text := g.ui.t("chapter.number", l10n.Param("n", ch+1)) + " · " + g.ui.chapterName(g.data, ch) + " · " + g.ui.t("chapter.boss", l10n.Param("name", g.ui.monsterName(g.data, g.data.FinalBoss(ch))))
			if !g.prof.unlocked(g.data, ch) {
				text = g.ui.t("chapter.number", l10n.Param("n", ch+1)) + " · " + g.ui.chapterName(g.data, ch) + " · " + g.chapterLockedText(ch)
			}
			b.Text = text
		}
		if l := label(m, "chapter_hint"); l != nil {
			l.Hidden = !g.chapterHint
		}
		g.fillLoadout(m)
		b := button(m, "chapter_go")
		switch {
		case !g.prof.unlocked(g.data, g.pick):
			b.Text, b.Disabled = g.chapterLockedText(g.pick), true
		case s.state == loadFailed:
			b.Text, b.Disabled = g.ui.t("title.retry"), false
		case g.load.waitWorld:
			b.Text, b.Disabled = g.ui.t("title.loading", l10n.Param("percent", setPercent(s))), true
		default:
			b.Text, b.Disabled = g.ui.t("title.start"), false
		}
	}
}

// chapterNodes marks the chapter cards for screen readers as the gold frame and the veil show them: the chosen chapter's card selected, with the hint that activating it again starts the run, and a locked chapter's card disabled.
func (g *orbitGame) chapterNodes(d *core.Drawing, start int) {
	for i := start; i < len(d.Nodes); i++ {
		n := &d.Nodes[i]
		for ch := range g.data.Chapters {
			if n.ID != chapterCardID(ch) {
				continue
			}
			n.Selected = ch == g.pick
			n.Disabled = n.Disabled || !g.prof.unlocked(g.data, ch)
			if n.Selected && !n.Disabled {
				n.Hint = g.ui.t("title.start")
			}
		}
		l := g.prof.loadout(g.data)
		for _, c := range g.data.Characters {
			if n.ID == heroButtonID(c.Skin) {
				n.Selected = c.Skin == l.Hero
			}
		}
		sig, _ := g.data.Signature(l.Hero)
		for k := range sim.NumWeaponKinds {
			if n.ID == extraButtonID(k) {
				n.Selected, n.Disabled = k.String() == l.Extra, k == sig
			}
		}
	}
}

// fillLoadout writes the loadout menu m's starlight held, its character buttons and weapon chips for screen readers (a locked character with its cost) and the line under them: the character picked, its trait and its weapon, and with a head start the second weapon. The chips show only with a head start.
func (g *orbitGame) fillLoadout(m *gameui.BuiltScreen) {
	ui := g.ui
	l := g.prof.loadout(g.data)
	for _, c := range g.data.Characters {
		b := button(m, heroButtonID(c.Skin))
		if b == nil {
			continue
		}
		b.Text = ui.t("char." + c.Skin + ".name")
		if !g.prof.owns(g.data, c.Skin) {
			b.Text += " · " + ui.t("loadout.locked", l10n.Param("cost", ui.num(c.Cost)))
		}
	}
	head := g.headStart() >= 1
	for k := range sim.NumWeaponKinds {
		if b := button(m, extraButtonID(k)); b != nil {
			b.Text, b.Hidden = ui.t("loadout.extra", l10n.Param("weapon", ui.weaponName(g.data, k))), !head
		}
	}
	if l := label(m, "loadout_balance"); l != nil {
		l.Text = ui.t("shop.balance", l10n.Param("starlight", ui.num(g.prof.Starlight)))
	}
	if t := label(m, "loadout_trait"); t != nil {
		sig, _ := g.data.Signature(l.Hero)
		text := ui.t("char."+l.Hero+".name") + " · " + ui.t("char."+l.Hero+".trait") + " · " + ui.t("loadout.signature", l10n.Param("weapon", ui.weaponName(g.data, sig)))
		t.Text = text
	}
}

// drawHeroChip draws character c's button on the loadout menu: its portrait's face, dimmed under a padlock and its cost while it is locked, framed in gold when it is the one picked and brighter under the focus or the pointer.
func (g *orbitGame) drawHeroChip(d *core.Drawing, bounds core.Bounds, c *sim.CharacterData, st gameui.WidgetState) {
	x, y, w, h := float32(bounds.Origin.X), float32(bounds.Origin.Y), float32(bounds.Size.Width), float32(bounds.Size.Height)
	const radius = 10
	owned := g.prof.owns(g.data, c.Skin)
	picked := owned && c.Skin == g.prof.loadout(g.data).Hero
	d.Save()
	d.BeginPath().RoundRect(x, y, w, h, radius).Clip()
	d.SetFillColor(core.RGB(0x1a2650)).FillRect(x, y, w, h)
	if img, ok := g.art.portraits[c.Skin]; ok && g.load.cards.in[img.src.URI] {
		// The face sits in the portrait's upper half: show the head and shoulders.
		side := w * 1.5
		d.DrawImageIn(img.src, x+(w-side)/2, y-side*0.06, side, side)
	} else if a := g.art.chars[c.Skin]; a != nil && g.load.shared.in[a.src.URI] {
		// Until its portrait is in (the cards set loads with the menu), or should it fail to load, the character stands in the chip as it does in play, from the shared set the title waited for.
		f := a.idle.at(0)
		scale := h * 0.78 / f.Height
		sx := scale
		if a.mirrored(true) {
			sx = -sx
		}
		drawFrame(d, a.src, f, x+w/2, y+h*0.92, sx, scale, 0)
	}
	if !owned {
		d.SetFillColor(core.RGBA(0x070b1a, 0.62)).FillRect(x, y, w, h)
	} else if st.Pressed {
		d.SetFillColor(core.RGBA(0x101a33, 0.3)).FillRect(x, y, w, h)
	}
	d.Restore()
	if !owned {
		drawLock(d, x+w/2, y+h*0.4, h*0.34)
		cost := g.ui.num(c.Cost)
		d.SetTextAlign(core.TextAlignCenter)
		d.SetTextBaseline(core.BaselineMiddle)
		textOutlined(d, cost, x+w/2, y+h*0.8, fitFont(d, cost, core.Font{Size: core.Points(h * 0.24), Weight: core.FontWeightBold}, w-6), colorGold, colorNavy, 3)
	}
	edge, width := colorGoldDeep.Faded(0.6), float32(1.5)
	switch {
	case picked:
		edge, width = colorGold, 3
	case st.Hovered || st.Focused:
		edge, width = colorGold, 2
	}
	d.SetStrokeColor(edge).SetLineWidth(width).BeginPath().RoundRect(x+width/2, y+width/2, w-width, h-width, radius-width/2).Stroke()
}

// drawExtraChip draws weapon k's chip in the head start's row: its picture, framed in gold when it is the second weapon picked, faded when it is the character's own.
func (g *orbitGame) drawExtraChip(d *core.Drawing, bounds core.Bounds, k sim.WeaponKind, st gameui.WidgetState) {
	x, y, w, h := float32(bounds.Origin.X), float32(bounds.Origin.Y), float32(bounds.Size.Width), float32(bounds.Size.Height)
	const radius = 10
	l := g.prof.loadout(g.data)
	sig, _ := g.data.Signature(l.Hero)
	fill := core.RGB(0x1a2650)
	if st.Pressed {
		fill = mix(fill, colorNavy, 0.3)
	}
	d.SetFillColor(fill).BeginPath().RoundRect(x, y, w, h, radius).Fill()
	d.Save()
	if k == sig {
		d.SetAlpha(0.35)
	}
	g.drawWeaponIcon(d, sim.WeaponState{Kind: k, Level: 1}, x+w/2, y+h/2, h*0.72)
	d.Restore()
	edge, width := colorGoldDeep.Faded(0.6), float32(1.5)
	switch {
	case k.String() == l.Extra:
		edge, width = colorGold, 3
	case st.Hovered || st.Focused:
		edge, width = colorGold, 2
	}
	d.SetStrokeColor(edge).SetLineWidth(width).BeginPath().RoundRect(x+width/2, y+width/2, w-width, h-width, radius-width/2).Stroke()
}

// drawChapterFrame draws chapter ch's card: its ground as the background under a veil that keeps the words readable, dimmed when the chapter is locked, framed in gold when it is the chosen chapter and brighter under the focus or the pointer.
func (g *orbitGame) drawChapterFrame(d *core.Drawing, bounds core.Bounds, ch int, st gameui.WidgetState) {
	x, y, w, h := float32(bounds.Origin.X), float32(bounds.Origin.Y), float32(bounds.Size.Width), float32(bounds.Size.Height)
	const radius = 14
	d.Save()
	d.BeginPath().RoundRect(x, y, w, h, radius).Clip()
	side := max(w, h)
	d.DrawImageIn(g.art.ground.tile(ch), x+(w-side)/2, y+(h-side)/2, side, side)
	veil := core.RGBA(0x101a33, 0.55)
	switch {
	case !g.prof.unlocked(g.data, ch):
		veil = core.RGBA(0x070b1a, 0.82)
	case st.Hovered || st.Focused:
		veil = core.RGBA(0x101a33, 0.4)
	}
	if st.Pressed {
		veil = mix(veil, colorNavy, 0.3)
	}
	d.SetFillColor(veil).FillRect(x, y, w, h)
	d.Restore()
	edge, width := colorGoldDeep.Faded(0.6), float32(1.5)
	switch {
	case ch == g.pick:
		edge, width = colorGold, 3
	case st.Hovered || st.Focused:
		edge, width = colorGold, 2
	}
	d.SetStrokeColor(edge).SetLineWidth(width).BeginPath().RoundRect(x+width/2, y+width/2, w-width, h-width, radius-width/2).Stroke()
}

// drawChapterCard draws the words of chapter ch's card in bounds: its number, its name and its final boss, and its best run or that it is cleared; a locked chapter shows a lock and what opens it instead. A wide card (the stacked menu's) sets them a little smaller.
func (g *orbitGame) drawChapterCard(d *core.Drawing, bounds core.Bounds, ch int) {
	x, y, w, h := float32(bounds.Origin.X), float32(bounds.Origin.Y), float32(bounds.Size.Width), float32(bounds.Size.Height)
	if h < compactCard {
		g.drawCompactCard(d, bounds, ch)
		return
	}
	cx := x + w/2
	scale := min(h/172, w/180)
	if w > h*1.5 {
		scale = h / 128
	}
	tw := w - 20*scale
	ui := g.ui
	font := func(size float32, weight core.FontWeight, text string) core.Font {
		return fitFont(d, text, core.Font{Size: core.Points(size * scale), Weight: weight}, tw)
	}
	d.SetTextAlign(core.TextAlignCenter)
	d.SetTextBaseline(core.BaselineMiddle)
	number := ui.t("chapter.number", l10n.Param("n", ch+1))
	name := ui.chapterName(g.data, ch)
	textOutlined(d, number, cx, y+h*0.17, font(13, core.FontWeightBold, number), colorGold, colorNavy, 3)
	textOutlined(d, name, cx, y+h*0.36, font(19, core.FontWeightBold, name), colorWhite, colorNavy, 3)
	if !g.prof.unlocked(g.data, ch) {
		drawLock(d, cx, y+h*0.6, 22*scale)
		locked := g.chapterLockedText(ch)
		cardLines(d, locked, cx, y+h*0.83, tw, core.Font{Size: core.Points(12 * scale), Weight: core.FontWeightSemibold}, core.RGB(0xc7d0e8))
		return
	}
	boss := ui.t("chapter.boss", l10n.Param("name", ui.monsterName(g.data, g.data.FinalBoss(ch))))
	cardLines(d, boss, cx, y+h*0.58, tw, core.Font{Size: core.Points(13 * scale), Weight: core.FontWeightSemibold}, core.RGB(0xe6ebf7))
	var line string
	color := core.RGB(0xc7d0e8)
	id := g.data.ChapterIDs[ch]
	switch best := g.prof.bestOf(id); {
	case g.prof.cleared(id):
		line, color = ui.t("chapter.cleared"), colorGold
		if len(best) > 0 {
			line += " · " + ui.t("result.bestPlain", l10n.Param("score", ui.num(best[0].Points)))
		}
	case len(best) > 0:
		line = ui.t("result.bestPlain", l10n.Param("score", ui.num(best[0].Points)))
	}
	if line != "" {
		textOutlined(d, line, cx, y+h*0.8, font(12, core.FontWeightSemibold, line), color, colorNavy, 3)
	}
}

// cardLines draws text centred on (x, y) in font, outlined, within width: on one line when it fits, else broken over two lines centred on y as the text engine breaks it, so a long translation keeps most of its size instead of shrinking to half of it on a small card.
func cardLines(d *core.Drawing, text string, x, y, width float32, font core.Font, color core.Color) {
	if d.MeasureText(text, font) <= width {
		textOutlined(d, text, x, y, font, color, colorNavy, 3)
		return
	}
	var lines []string
	// Text too long even for two lines is set a tenth smaller at a time, at most three times, before it falls back to one line made to fit.
	for range 4 {
		lines = lines[:0]
		for _, l := range d.WrapText(text, width, font) {
			if s := strings.TrimSpace(l.Text); s != "" {
				lines = append(lines, s)
			}
		}
		if len(lines) <= 2 {
			break
		}
		font.Size *= 0.9
	}
	if len(lines) != 2 {
		textOutlined(d, text, x, y, fitFont(d, text, font, width), color, colorNavy, 3)
		return
	}
	step := float32(font.Size) * 1.2
	for i, l := range lines {
		textOutlined(d, l, x, y+(float32(i)-0.5)*step, fitFont(d, l, font, width), color, colorNavy, 3)
	}
}

// drawLock draws a padlock centred at (x, y), size points tall.
func drawLock(d *core.Drawing, x, y, size float32) {
	bw, bh := size*0.78, size*0.58
	top := y - size/2 + size*0.42
	d.SetStrokeColor(colorGold).SetLineWidth(size*0.11).BeginPath().Arc(x, top, size*0.24, 3.14159, 0, false).Stroke()
	d.SetFillColor(colorGold).BeginPath().RoundRect(x-bw/2, top, bw, bh, size*0.1).Fill()
	d.SetFillColor(colorNavy).BeginPath().Ellipse(x, top+bh*0.45, size*0.07, size*0.07).Fill()
}

// compactCard is the height below which a chapter card is drawn compact (drawCompactCard): the stacked loadout menu's cards, which make room for the characters below them.
const compactCard = 96

// drawCompactCard draws the words of chapter ch's card in bounds on two lines from its left edge: its number and name, then its final boss and its best run or that it is cleared; a locked chapter shows what opens it beside a lock at the right.
func (g *orbitGame) drawCompactCard(d *core.Drawing, bounds core.Bounds, ch int) {
	x, y, w, h := float32(bounds.Origin.X), float32(bounds.Origin.Y), float32(bounds.Size.Width), float32(bounds.Size.Height)
	ui := g.ui
	left := x + 14
	tw := w - 28
	locked := !g.prof.unlocked(g.data, ch)
	if locked {
		drawLock(d, x+w-26, y+h/2, 22)
		tw -= 30
	}
	d.SetTextAlign(core.TextAlignStart)
	d.SetTextBaseline(core.BaselineMiddle)
	title := ui.t("chapter.number", l10n.Param("n", ch+1)) + " · " + ui.chapterName(g.data, ch)
	textOutlined(d, title, left, y+h*0.32, fitFont(d, title, core.Font{Size: 16, Weight: core.FontWeightBold}, tw), colorWhite, colorNavy, 3)
	line, color := ui.t("chapter.boss", l10n.Param("name", ui.monsterName(g.data, g.data.FinalBoss(ch)))), core.RGB(0xe6ebf7)
	id := g.data.ChapterIDs[ch]
	switch best := g.prof.bestOf(id); {
	case locked:
		line, color = g.chapterLockedText(ch), core.RGB(0xc7d0e8)
	case g.prof.cleared(id):
		line, color = ui.t("chapter.cleared"), colorGold
		if len(best) > 0 {
			line += " · " + ui.t("result.bestPlain", l10n.Param("score", ui.num(best[0].Points)))
		}
	case len(best) > 0:
		line += " · " + ui.t("result.bestPlain", l10n.Param("score", ui.num(best[0].Points)))
	}
	textOutlined(d, line, left, y+h*0.7, fitFont(d, line, core.Font{Size: 12, Weight: core.FontWeightSemibold}, tw), color, colorNavy, 3)
}
