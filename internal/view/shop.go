package view

import (
	"errors"
	"strings"

	"github.com/nsgo-dev/nsgo-game/pkg/gameui"
	"github.com/nsgo-dev/nsgo-game/pkg/l10n"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// shopMenus returns both layouts of the shop: rows side by side with their buttons, and narrower for a phone held upright.
func (s *screens) shopMenus() [2]*gameui.BuiltScreen { return s.layouts("shop") }

// shopButtonID and shopInfoID are the node ids of upgrade id's buy button and of the label beside it, which draws its icon, name, description and ranks; shopDescID is that of the line under them on the stacked shop, too narrow for the description beside the button, which draws it there instead.
func shopButtonID(id string) string { return "shop_" + id }
func shopInfoID(id string) string   { return "shop_" + id + "_info" }
func shopDescID(id string) string   { return "shop_" + id + "_desc" }

// setupShop makes the shop's rows draw their upgrade.
func (g *orbitGame) setupShop() {
	for _, m := range g.ui.shopMenus() {
		for i := range g.data.Meta.Upgrades {
			u := &g.data.Meta.Upgrades[i]
			desc := label(m, shopDescID(u.ID))
			if l := label(m, shopInfoID(u.ID)); l != nil {
				l.TextDrawer = func(d *core.Drawing, p gameui.TextDrawParams) { g.drawUpgrade(d, p.Bounds, u, desc == nil) }
			}
			// The line has no text of its own, so screen readers hear the description once, with the row.
			if desc != nil {
				desc.DrawBackground = func(d *core.Drawing, b core.Bounds) { g.drawUpgradeDesc(d, b, u) }
			}
		}
	}
}

// shopClicks are the shop's buttons' actions, by node id.
func (g *orbitGame) shopClicks(clicks map[string]func()) {
	for _, u := range g.data.Meta.Upgrades {
		clicks[shopButtonID(u.ID)] = func() { g.buyUpgrade(u.ID) }
	}
	clicks["title_shop"] = g.openShop
	clicks["shop_back"] = g.closeShop
}

// openShop shows the shop over the title.
func (g *orbitGame) openShop() {
	g.shopOpen = true
	g.shopStatus = ""
	g.fillShop()
	for _, m := range g.ui.shopMenus() {
		m.Root.ClearFocus()
	}
	g.clearInput()
}

// closeShop goes back from the shop to the title.
func (g *orbitGame) closeShop() {
	g.shopOpen = false
	g.fillTitleShop()
	g.ui.title.Root.ClearFocus()
	g.clearInput()
}

// buyUpgrade buys the next rank of upgrade id from the shop, saving it at once; a purchase that could not be made says why under the rows.
func (g *orbitGame) buyUpgrade(id string) {
	err := g.store.buyUpgrade(&g.prof, id)
	g.shopStatus = g.purchaseError(err)
	if err == nil {
		g.haptics.Selection()
	}
	g.fillShop()
}

// purchaseError returns what the shop and the loadout menu say when a purchase failed with err, "" when it did not.
func (g *orbitGame) purchaseError(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, errProfileReadOnly):
		return g.ui.t("shop.readOnly")
	case errors.Is(err, errNotEnough):
		return g.ui.t("shop.notEnough")
	case errors.Is(err, errMaxed), errors.Is(err, errUnknown):
		return ""
	}
	return g.ui.t("shop.saveFailed")
}

// fillTitleShop writes the title's shop button: the starlight the player holds.
func (g *orbitGame) fillTitleShop() {
	if b := button(g.ui.title, "title_shop"); b != nil {
		b.Text = g.ui.t("title.shop", l10n.Param("starlight", g.ui.num(g.prof.Starlight)))
	}
}

// fillShop writes the shop: the starlight held, each upgrade's row (for screen readers its name, rank and what it does; its button the next rank's cost, or that it is maxed, disabled when the player cannot afford it or the session is read-only) and why the last purchase failed, or that the shop is closed in a read-only session.
func (g *orbitGame) fillShop() {
	g.fillTitleShop()
	if g.ui.shop == nil {
		return
	}
	ui := g.ui
	status := g.shopStatus
	if g.store.readOnly {
		status = ui.t("shop.readOnly")
	}
	for _, m := range g.ui.shopMenus() {
		label(m, "shop_balance").Text = ui.t("shop.balance", l10n.Param("starlight", ui.num(g.prof.Starlight)))
		for i := range g.data.Meta.Upgrades {
			u := &g.data.Meta.Upgrades[i]
			rank := g.prof.rank(u.ID)
			label(m, shopInfoID(u.ID)).Text = ui.t("upgrade."+u.ID+".name") + " · " + ui.t("shop.rank", l10n.Param("rank", rank), l10n.Param("max", u.Ranks())) + " · " + ui.t("upgrade."+u.ID+".desc")
			b := button(m, shopButtonID(u.ID))
			cost, ok := upgradeCost(g.data, &g.prof, u.ID)
			if !ok {
				b.Text, b.Disabled = ui.t("shop.maxed"), true
				continue
			}
			b.Text = ui.t("shop.buy", l10n.Param("cost", ui.num(cost)))
			b.Disabled = g.store.readOnly || g.prof.Starlight < cost
		}
		l := label(m, "shop_status")
		l.Text, l.Hidden = status, status == ""
	}
}

// shopNodes names each buy button for screen readers with its upgrade, "Vitality · Buy · 20", where the button shows only the cost beside the row, and has the status line under the rows read out when it changes.
func (g *orbitGame) shopNodes(d *core.Drawing, start int) {
	for i := start; i < len(d.Nodes); i++ {
		n := &d.Nodes[i]
		if n.ID == "shop_status" {
			n.Live = core.LiveRegionPolite
			continue
		}
		for _, u := range g.data.Meta.Upgrades {
			if n.ID == shopButtonID(u.ID) {
				n.Label = g.ui.t("upgrade."+u.ID+".name") + " · " + n.Label
			}
		}
	}
}

// upgradeDesc returns what upgrade u's row says a rank of it does at rank: for the head start, whose description has a part for each rank split at " · " ("Rank 1: … · Rank 2: …"), the part for the next rank, or for the last once it is bought, as the whole description is too long for a row; for the others the description.
func (g *orbitGame) upgradeDesc(u *sim.UpgradeData, rank int) string {
	desc := g.ui.t("upgrade." + u.ID + ".desc")
	if parts := strings.Split(desc, " · "); u.Kind == sim.UpgradeHeadStart && len(parts) == u.Ranks() {
		return parts[min(rank, len(parts)-1)]
	}
	return desc
}

// drawDescLines draws text left-aligned at x, centred in the band from top to bottom, as large as it fits up to font's size: on one line, or broken over two where splitLine breaks it, whichever sets it larger.
func drawDescLines(d *core.Drawing, text string, x, top, bottom, width float32, font core.Font) {
	fit := func(lines []string) core.Font {
		f := font
		f.Size = core.Points(min(float32(font.Size), (bottom-top)/float32(len(lines))/1.2))
		for _, l := range lines {
			f = fitFont(d, l, f, width)
		}
		return f
	}
	lines, f := []string{text}, fit([]string{text})
	if two := splitLine(text, width, func(s string) float32 { return d.MeasureText(s, font) }); len(two) == 2 {
		if f2 := fit(two); f2.Size > f.Size {
			lines, f = two, f2
		}
	}
	lh := (bottom - top) / float32(len(lines))
	d.SetTextBaseline(core.BaselineMiddle).SetTextAlign(core.TextAlignStart).SetFillColor(core.RGB(0xc7d0e8))
	for i, l := range lines {
		d.FillText(l, x, top+lh*(float32(i)+0.5), f)
	}
}

// upgradeIcon returns the picture of upgrade u: the pickup whose in-run effect it carries over, or for the head start the chosen character's signature weapon.
func (g *orbitGame) upgradeIcon(u *sim.UpgradeData) imageRef {
	switch u.Kind {
	case sim.UpgradeMaxHP:
		return g.art.pickups[sim.PickupVigor]
	case sim.UpgradeSpeed:
		return g.art.pickups[sim.PickupSwift]
	case sim.UpgradeDamage:
		return g.art.pickups[sim.PickupMight]
	case sim.UpgradePickup:
		return g.art.pickups[sim.PickupMagnet]
	}
	k, _ := g.data.Signature(g.prof.loadout(g.data).Hero)
	return g.art.weapons[k]
}

// drawUpgrade draws upgrade u's row in bounds: its icon, its name and a pip for each rank, gold for those bought, and with desc what a rank does under them. Without it (the stacked shop, whose line under the row says it) the pips go under the name, which then has the row's width.
func (g *orbitGame) drawUpgrade(d *core.Drawing, bounds core.Bounds, u *sim.UpgradeData, desc bool) {
	x, y, w, h := float32(bounds.Origin.X), float32(bounds.Origin.Y), float32(bounds.Size.Width), float32(bounds.Size.Height)
	icon := min(h-8, 34)
	img := g.upgradeIcon(u)
	if img.h > 0 {
		drawImage(d, img, x+6+icon/2, y+h/2, icon*min(1, img.w/img.h), 0, false)
	}
	tx := x + icon + 14
	tw := w - (tx - x) - 8
	rank := g.prof.rank(u.ID)
	pip := min(float32(8), h/6)
	pipsW := float32(u.Ranks())*(pip+4) - 4
	nameW, nameY, px, pipY := tw-pipsW-8, y+h*0.3, x+w-8-pipsW+pip/2, y+h*0.3
	if !desc {
		nameW, nameY, px, pipY = tw, y+h*0.36, tx+pip/2, y+h*0.74
	}
	d.SetTextBaseline(core.BaselineMiddle)
	d.SetTextAlign(core.TextAlignStart)
	name := g.ui.t("upgrade." + u.ID + ".name")
	textOutlined(d, name, tx, nameY, fitFont(d, name, core.Font{Size: core.Points(min(15, h*0.36)), Weight: core.FontWeightBold}, nameW), colorWhite, colorNavy, 3)
	if desc {
		drawDescLines(d, g.upgradeDesc(u, rank), tx, y+h*0.5, y+h-3, tw, core.Font{Size: core.Points(min(12, h*0.28)), Weight: core.FontWeightSemibold})
	}
	for i := range u.Ranks() {
		cx := px + float32(i)*(pip+4)
		if i < rank {
			d.SetFillColor(colorGold).BeginPath().Ellipse(cx, pipY, pip/2, pip/2).Fill()
			continue
		}
		d.SetStrokeColor(colorGoldDeep.Faded(0.7)).SetLineWidth(1.25).BeginPath().Ellipse(cx, pipY, pip/2-0.6, pip/2-0.6).Stroke()
	}
}

// drawUpgradeDesc draws what a rank of upgrade u does on the stacked shop's line under its row, in bounds, lined up with the row's name.
func (g *orbitGame) drawUpgradeDesc(d *core.Drawing, bounds core.Bounds, u *sim.UpgradeData) {
	x, y, w, h := float32(bounds.Origin.X), float32(bounds.Origin.Y), float32(bounds.Size.Width), float32(bounds.Size.Height)
	const indent = 48
	drawDescLines(d, g.upgradeDesc(u, g.prof.rank(u.ID)), x+indent, y, y+h, w-indent-8, core.Font{Size: 12, Weight: core.FontWeightSemibold})
}
