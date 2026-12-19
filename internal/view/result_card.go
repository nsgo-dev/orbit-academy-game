package view

import (
	"log"
	"math"
	"strings"

	"github.com/nsgo-dev/nsgo-game/pkg/gameui"
	"github.com/nsgo-dev/nsgo/core"
)

// repoURL is the game's source on GitHub, which the result card's GitHub button opens; the button shows it without its scheme.
const repoURL = "https://github.com/nsgo-dev/orbit-academy-game"

// openRepo opens the game's source on GitHub: in the browser, or a new tab on the web. The address stays on the button, for a browser that blocks the tab.
func (g *orbitGame) openRepo() {
	g.cx.OpenURL(repoURL, func(opened bool) {
		if !opened {
			log.Printf("orbitacademy: %s did not open", repoURL)
		}
	})
}

// tallResultBelow is the widest view, in points inside the safe area, that shows the stacked result card when it is held upright: the wide card needs about this much.
const tallResultBelow = 640

// pickResult shows the stacked result card on a view held upright that is too narrow for the wide one, else the wide one, keeping the focus on the button it was on.
func (g *orbitGame) pickResult(size core.Size, safe core.Edges) {
	want := g.ui.resultWide
	if size.Height > size.Width && float32(size.Width-safe.Left-safe.Right) < tallResultBelow {
		want = g.ui.resultTall
	}
	old := g.ui.result
	if want == old {
		return
	}
	g.ui.result = want
	focused := old.Navigator.Focused()
	old.Root.ClearFocus()
	want.Root.ClearFocus()
	for id, w := range old.Nodes {
		if w == focused && focused != nil {
			if b := button(want, id); b != nil {
				want.Navigator.SetFocus(b)
			}
		}
	}
}

// maxResultZoom is how much larger than its laid-out size the result card is drawn on a large view, so it does not sit small in the middle of a desktop or a tablet.
const maxResultZoom = 1.5

// layoutResult lays the result card out in a view of size, enlarged as much as fills nine tenths of the view's width and most of its height inside the safe area, up to maxResultZoom: it is laid out in a virtual view that much smaller, which gameui scales up as it draws, so taps and the focus follow. It returns the enlargement.
func (g *orbitGame) layoutResult(size core.Size, safe core.Edges) float32 {
	m := g.ui.result
	bounds := core.Bounds{Size: size}
	// The panel is as large at any enlargement, so a first layout at the last one measures it.
	m.Layout(bounds)
	z := float32(1)
	if p := m.Widget("result_panel").Bounds(); p.Size.Width > 0 && p.Size.Height > 0 {
		w := float32(size.Width-safe.Left-safe.Right) * 0.9 / float32(p.Size.Width)
		h := float32(size.Height-safe.Top-safe.Bottom) * 0.86 / float32(p.Size.Height)
		z = max(1, min(maxResultZoom, w, h))
	}
	m.Root.Viewport = nil
	m.SetSafeArea(safe)
	if z > 1 {
		k := core.Points(z)
		m.Root.Viewport = &gameui.Viewport{VirtualWidth: float32(size.Width) / z, VirtualHeight: float32(size.Height) / z, ScaleMode: gameui.ScaleFit, LetterboxColor: core.Transparent}
		m.SetSafeArea(core.Edges{Top: safe.Top / k, Right: safe.Right / k, Bottom: safe.Bottom / k, Left: safe.Left / k})
	}
	m.Layout(bounds)
	return z
}

// onScreen returns where the rectangle r of screen b's layout shows in the view, through b's viewport if it has one.
func onScreen(b *gameui.BuiltScreen, r core.Bounds) core.Bounds {
	vp := b.Root.Viewport
	if vp == nil {
		return r
	}
	s, o := core.Points(vp.Scale()), vp.Rect().Origin
	return core.Bounds{Origin: core.Point{X: o.X + r.Origin.X*s, Y: o.Y + r.Origin.Y*s}, Size: core.Size{Width: r.Size.Width * s, Height: r.Size.Height * s}}
}

// drawResult draws the result card over the world: the cleared run's confetti, the card itself enlarged to fit the view and popping in as it shows, the hero's portrait, what ended the run and the build, and every node named for screen readers where it shows.
func (g *orbitGame) drawResult(d *core.Drawing, size core.Size, safe core.Edges) {
	m := g.ui.result
	if g.run.result.Cleared {
		g.drawConfettiRain(d, size)
	}
	z := g.layoutResult(size, safe)
	start := len(d.Nodes)
	d.Save()
	// The panel pops in from a little smaller, about its centre.
	g.cardDim = 0
	if k := g.cardShare(0, panelSteps); k < 1 {
		p := onScreen(m, m.Widget("result_panel").Bounds())
		cx, cy := float32(p.Origin.X+p.Size.Width/2), float32(p.Origin.Y+p.Size.Height/2)
		s := 0.88 + 0.12*easeOutBack(k)
		d.Translate(cx, cy)
		d.Scale(s, s)
		d.Translate(-cx, -cy)
		g.cardDim = 1 - easeOutCubic(k)
		d.SetAlpha(1 - g.cardDim)
	}
	m.Draw(d, core.Bounds{Size: size})
	g.ui.screenNodes(d, m)
	g.onlineNodes(d, start)
	d.Save()
	d.Scale(z, z)
	g.drawResultPortrait(d, float32(safe.Left)/z)
	g.drawKiller(d)
	g.drawBuild(d, m, "result_build", g.run.hero, g.buildShare)
	d.Restore()
	d.Restore()
	g.cardDim = 0
	for i := start; i < len(d.Nodes); i++ {
		n := &d.Nodes[i]
		n.Bounds = onScreen(m, n.Bounds)
		switch n.ID {
		case "result_title":
			n.Role = core.RoleHeader
		case "result_github":
			n.Role = core.RoleLink
		}
	}
}

// cardFade sets the alpha of what a part of the card draws next to share, under the whole card's own while it fades in (cardDim): a drawing's alpha replaces the one before rather than multiplying it.
func (g *orbitGame) cardFade(d *core.Drawing, share float32) { d.SetAlpha((1 - g.cardDim) * share) }

// cardShare returns how far a part of the card that comes in at step at, over steps steps, has come: from 0 to 1, moving smoothly between steps; 1 at once with reduced motion.
func (g *orbitGame) cardShare(at, steps int) float32 {
	if g.reduceMotion() || g.run == nil {
		return 1
	}
	t := (float64(g.run.resultSteps) + g.alpha - float64(at)) / float64(steps)
	return float32(min(1, max(0, t)))
}

// buildShare returns how far build tile i has popped in.
func (g *orbitGame) buildShare(i int) float32 { return g.cardShare(buildAt+buildStagger*i, buildSteps) }

// shine returns where a shine sweeping across a badge that came in at step at is, from 0 to 1, or -1 between shines: once just after it pops in, then every shinePeriod steps. It never shines with reduced motion.
func (g *orbitGame) shine(at int) float32 {
	if g.reduceMotion() {
		return -1
	}
	t := float64(g.run.resultSteps) + g.alpha - float64(at+badgeSteps/2)
	if t < 0 {
		return -1
	}
	t = math.Mod(t, shinePeriod)
	if t > shineSteps {
		return -1
	}
	return float32(t / shineSteps)
}

func easeOutCubic(t float32) float32 { return 1 - (1-t)*(1-t)*(1-t) }

// easeOutBack eases out past the end a little and back, for a pop.
func easeOutBack(t float32) float32 {
	const c = 1.70158
	u := t - 1
	return 1 + (c+1)*u*u*u + c*u*u
}

// setupResult gives both result cards their look: the panel's frame, the title's ribbon, the score, the record and the boards' badges, the stat tiles with their icons, the tip and the GitHub button, each coming in at its stage.
func (g *orbitGame) setupResult() {
	for _, b := range g.ui.results() {
		tall := b == g.ui.resultTall
		if p, ok := b.Widget("result_panel").(*gameui.VBox); ok {
			p.DrawBackground = g.drawCardPanel
		}
		set := func(id string, fn gameui.TextDrawer) {
			if l := label(b, id); l != nil {
				l.TextDrawer = fn
			}
		}
		set("result_title", g.drawCardTitle)
		set("result_score", func(d *core.Drawing, p gameui.TextDrawParams) { g.drawCardScore(d, p, tall) })
		// The badges sit at the left of the wide card's stats column, and centred in a row of their own.
		set("result_best", func(d *core.Drawing, p gameui.TextDrawParams) {
			if tall {
				p = centrePill(d, p)
			}
			g.drawCardBest(d, p)
		})
		set("result_online", func(d *core.Drawing, p gameui.TextDrawParams) { g.drawCardOnline(d, centrePill(d, p)) })
		// The starlight the run earned pops in after the build, gold on a first clear.
		set("result_starlight", func(d *core.Drawing, p gameui.TextDrawParams) {
			if g.run == nil {
				return
			}
			if tall {
				p = centrePill(d, p)
			}
			g.drawBadge(d, p, sideAt+8, g.run.firstClear, drawStar)
		})
		for i, id := range resultTiles {
			set(id, func(d *core.Drawing, p gameui.TextDrawParams) { g.drawCardTile(d, p, i) })
		}
		set("result_killer", g.fadeIn(sideAt))
		set("result_build_title", g.fadeIn(sideAt+4))
		set("result_tip", g.drawCardTip)
		if gh := button(b, "result_github"); gh != nil {
			gh.TextDrawer = g.drawGitHubText
			gh.FrameDrawer = drawGitHubFrame
			// A mini game cannot open an outside address, and WeChat's review refuses a game that shows one, so the button and the address on it are left out there.
			gh.Hidden = miniGame
		}
	}
}

// Colours of the card.
var (
	colorCardTop    = core.RGB(0x1a2a55)
	colorCardBottom = core.RGB(0x0c1430)
	colorTile       = core.RGBA(0x0b1226, 0.82)
	colorTileEdge   = core.RGBA(0xffffff, 0.09)
	colorMuted      = core.RGB(0xc7d0e8)
	colorRibbon     = core.RGB(0x5a2363)
	colorRibbonDeep = core.RGB(0x34164a)
)

// drawCardPanel draws the card's panel: navy, lighter at the top, with a soft shadow, a gold frame and a fainter inner line, and a gold diamond at each corner; a cleared run's frame is brighter.
func (g *orbitGame) drawCardPanel(d *core.Drawing, b core.Bounds) {
	x, y, w, h := float32(b.Origin.X), float32(b.Origin.Y), float32(b.Size.Width), float32(b.Size.Height)
	if w <= 0 || h <= 0 {
		return
	}
	const r = 16
	d.Save()
	d.SetShadow(core.RGBA(0x02040c, 0.55), 0, 6, 22)
	d.SetFillColor(colorCardBottom).BeginPath().RoundRect(x, y, w, h, r).Fill()
	d.Restore()
	d.SetFillGradient(core.CanvasLinear(x, y, x, y+h, core.GradientStop{Offset: 0, Color: colorCardTop}, core.GradientStop{Offset: 0.55, Color: core.RGB(0x111c3d)}, core.GradientStop{Offset: 1, Color: colorCardBottom}))
	d.BeginPath().RoundRect(x, y, w, h, r).Fill()
	edge := colorGoldDeep.Faded(0.85)
	if g.run != nil && g.run.result.Cleared {
		edge = colorGold
	}
	d.SetStrokeColor(edge).SetLineWidth(1.5).BeginPath().RoundRect(x+0.75, y+0.75, w-1.5, h-1.5, r-0.75).Stroke()
	d.SetStrokeColor(colorGold.Faded(0.18)).SetLineWidth(1).BeginPath().RoundRect(x+4.5, y+4.5, w-9, h-9, r-4).Stroke()
	for _, c := range [4][2]float32{{x + 9, y + 9}, {x + w - 9, y + 9}, {x + 9, y + h - 9}, {x + w - 9, y + h - 9}} {
		diamond(d, c[0], c[1], 3.2, edge)
	}
}

// diamond fills a small diamond of half-diagonal r at (x, y).
func diamond(d *core.Drawing, x, y, r float32, c core.Color) {
	d.SetFillColor(c).BeginPath().MoveTo(x, y-r).LineTo(x+r, y).LineTo(x, y+r).LineTo(x-r, y).ClosePath().Fill()
}

// drawCardTitle draws the title on a ribbon with notched tails, unfurling from the middle: plum with gold letters after a fall, gold with navy letters for a clear.
func (g *orbitGame) drawCardTitle(d *core.Drawing, p gameui.TextDrawParams) {
	b := p.Bounds
	k := g.cardShare(titleAt, titleSteps)
	if k <= 0 {
		return
	}
	cleared := g.run != nil && g.run.result.Cleared
	x, y, w, h := float32(b.Origin.X), float32(b.Origin.Y), float32(b.Size.Width), float32(b.Size.Height)
	cx, cy := x+w/2, y+h/2
	font := core.Font{Size: p.Font.Size, Weight: core.FontWeightBold}
	font = fitFont(d, p.Text, font, w-96)
	bw := min(w, d.MeasureText(p.Text, font)+84)
	g.cardFade(d, easeOutCubic(k))
	d.Translate(cx, cy)
	d.Scale(0.4+0.6*easeOutBack(k), 1)
	hw, hh, tail := bw/2, h/2, float32(14)
	fill, deep, ink, outline := colorRibbon, colorRibbonDeep, colorGold, colorNavy
	if cleared {
		fill, deep, ink, outline = colorGold, colorGoldDeep, colorNavy, core.RGB(0xfff1c4)
	}
	// The tails sit behind the band, a shade darker, notched at their ends.
	for _, s := range [2]float32{-1, 1} {
		ox := s * (hw - tail*0.6)
		d.SetFillColor(deep).BeginPath().MoveTo(ox, -hh+5).LineTo(ox+s*(tail+8), -hh+5).LineTo(ox+s*(tail+2), 2).LineTo(ox+s*(tail+8), hh+3).LineTo(ox, hh+3).ClosePath().Fill()
	}
	d.SetFillGradient(core.CanvasLinear(0, -hh, 0, hh, core.GradientStop{Offset: 0, Color: mix(fill, colorWhite, 0.12)}, core.GradientStop{Offset: 1, Color: fill}))
	d.BeginPath().RoundRect(-hw+tail*0.6, -hh, bw-tail*1.2, h, 6).Fill()
	d.SetStrokeColor(colorGoldDeep).SetLineWidth(1.25).BeginPath().RoundRect(-hw+tail*0.6+0.6, -hh+0.6, bw-tail*1.2-1.2, h-1.2, 5.4).Stroke()
	for _, s := range [2]float32{-1, 1} {
		diamond(d, s*(hw-tail*0.6-11), 0, 3, colorGold.Faded(0.9))
	}
	d.SetTextAlign(core.TextAlignCenter)
	d.SetTextBaseline(core.BaselineMiddle)
	textOutlined(d, p.Text, 0, 1, font, ink, outline.Faded(0.6), 3)
}

// drawCardScore draws the score as the card's largest number under a small caption, on the left of the wide card and centred on the tall one; it swells and throws gold sparks as it lands.
func (g *orbitGame) drawCardScore(d *core.Drawing, p gameui.TextDrawParams, centred bool) {
	r := g.run
	if r == nil {
		return
	}
	b := p.Bounds
	x, y, w, h := float32(b.Origin.X), float32(b.Origin.Y), float32(b.Size.Width), float32(b.Size.Height)
	caption := g.ui.t("result.stat.score")
	capFont := core.Font{Size: 11, Weight: core.FontWeightSemibold}
	numFont := fitFont(d, r.score, core.Font{Size: 34, Weight: core.FontWeightBold}, w)
	align, ax := core.TextAlignStart, x
	if centred {
		align, ax = core.TextAlignCenter, x+w/2
	}
	d.SetTextAlign(align)
	d.SetTextBaseline(core.BaselineMiddle)
	d.SetFillColor(colorMuted).FillText(strings.ToUpper(caption), ax, y+7, capFont)
	ny := y + h/2 + 7
	nw := d.MeasureText(r.score, numFont)
	nx := ax + nw/2
	if centred {
		nx = ax
	}
	// The landing: a swell of the number and sparks thrown out round it.
	land := g.cardShare(countEnd, 18)
	if land > 0 && land < 1 {
		s := 1 + 0.14*float32(math.Sin(math.Pi*float64(land)))
		d.Save()
		d.Translate(nx, ny)
		d.Scale(s, s)
		d.Translate(-nx, -ny)
		textOutlined(d, r.score, ax, ny, numFont, colorGold, colorNavy, 5)
		d.Restore()
		d.Save()
		d.SetComposite(core.CompositeLighter)
		for i := range 8 {
			a := float64(i)*math.Pi/4 + 0.3
			dist := 14 + nw*0.35 + 26*land
			g.cardFade(d, 1-land)
			drawTinted(d, g.art.spark, colorGold, nx+float32(math.Cos(a))*dist, ny+float32(math.Sin(a))*dist*0.55, 14*(1-land*0.5), float32(a))
		}
		d.Restore()
		return
	}
	textOutlined(d, r.score, ax, ny, numFont, colorGold, colorNavy, 5)
}

// drawCardBest draws how the run compares to the best: a new record, or a chapter's first clear with what it opened, as a gold badge with a star that pops in and shines, else the best and the gap on a quiet pill.
func (g *orbitGame) drawCardBest(d *core.Drawing, p gameui.TextDrawParams) {
	r := g.run
	if r == nil {
		return
	}
	if r.newBest || r.firstClear {
		g.drawBadge(d, p, badgeAt, true, drawStar)
		return
	}
	k := g.cardShare(tipAt, tipSteps)
	g.cardFade(d, easeOutCubic(k))
	g.drawPill(d, p, colorTile, colorGoldDeep.Faded(0.55), colorGold, drawCrown, -1)
}

// drawCardOnline draws what the boards say of the run: its places as a badge that pops in, gold and shining when it is near the top of a board; while it is being sent, or cannot be, a quiet line.
func (g *orbitGame) drawCardOnline(d *core.Drawing, p gameui.TextDrawParams) {
	if g.run == nil {
		return
	}
	if g.online.result.state != resultPlaced {
		g.cardFade(d, easeOutCubic(g.cardShare(tipAt, tipSteps)))
		g.drawPill(d, p, core.Transparent, core.Transparent, colorMuted, drawDot, -1)
		return
	}
	g.drawBadge(d, p, g.placeAt(), g.topPlace(), drawTrophy)
}

// drawBadge draws a badge that pops in at step at, with its icon: gold with navy letters and a shine across it when bright, else navy with a cyan edge.
func (g *orbitGame) drawBadge(d *core.Drawing, p gameui.TextDrawParams, at int, bright bool, icon func(*core.Drawing, float32, float32, float32, core.Color)) {
	k := g.cardShare(at, badgeSteps)
	if k <= 0 {
		return
	}
	b := p.Bounds
	cx, cy := float32(b.Origin.X)+26, float32(b.Origin.Y+b.Size.Height/2)
	s := 0.5 + 0.5*easeOutBack(k)
	g.cardFade(d, easeOutCubic(min(1, k*1.6)))
	d.Translate(cx, cy)
	d.Scale(s, s)
	d.Translate(-cx, -cy)
	if bright {
		g.drawPill(d, p, colorGold, colorWhite.Faded(0.7), colorNavy, icon, g.shine(at))
		return
	}
	g.drawPill(d, p, core.RGB(0x13234a), colorCyan.Faded(0.75), colorWhite, icon, -1)
}

// centrePill narrows a badge label's bounds to its pill, centred in them.
func centrePill(d *core.Drawing, p gameui.TextDrawParams) gameui.TextDrawParams {
	w := float32(p.Bounds.Size.Width)
	pw := min(w, d.MeasureText(p.Text, fitFont(d, p.Text, core.Font{Size: p.Font.Size, Weight: core.FontWeightBold}, w-36))+36)
	p.Bounds.Origin.X += core.Points((w - pw) / 2)
	p.Bounds.Size.Width = core.Points(pw)
	return p
}

// drawPill draws a label's text on a pill as wide as the text, starting at the label's left, with an icon before the text; a shine from 0 to 1 sweeps a bright band across it. A transparent fill draws the icon and the text alone.
func (g *orbitGame) drawPill(d *core.Drawing, p gameui.TextDrawParams, fill, edge, ink core.Color, icon func(*core.Drawing, float32, float32, float32, core.Color), shine float32) {
	b := p.Bounds
	x, y, w, h := float32(b.Origin.X), float32(b.Origin.Y), float32(b.Size.Width), float32(b.Size.Height)
	font := core.Font{Size: p.Font.Size, Weight: core.FontWeightBold}
	font = fitFont(d, p.Text, font, w-36)
	pw := min(w, d.MeasureText(p.Text, font)+36)
	r := h / 2
	if fill != core.Transparent {
		if fill == colorGold {
			d.SetFillGradient(core.CanvasLinear(x, y, x, y+h, core.GradientStop{Offset: 0, Color: core.RGB(0xffe9a3)}, core.GradientStop{Offset: 1, Color: colorGoldDeep}))
		} else {
			d.SetFillColor(fill)
		}
		d.BeginPath().RoundRect(x, y, pw, h, r).Fill()
		if shine >= 0 {
			d.Save()
			d.BeginPath().RoundRect(x, y, pw, h, r).Clip()
			sx := x - 30 + (pw+60)*shine
			d.SetFillColor(colorWhite.Faded(0.55)).BeginPath().MoveTo(sx, y).LineTo(sx+14, y).LineTo(sx+4, y+h).LineTo(sx-10, y+h).ClosePath().Fill()
			d.Restore()
		}
		d.SetStrokeColor(edge).SetLineWidth(1).BeginPath().RoundRect(x+0.5, y+0.5, pw-1, h-1, r-0.5).Stroke()
	}
	icon(d, x+r+2, y+h/2, h*0.32, ink)
	d.SetFillColor(ink).SetTextAlign(core.TextAlignStart).SetTextBaseline(core.BaselineMiddle)
	d.FillText(p.Text, x+26, y+h/2+0.5, font)
}

// drawCardTile draws stat tile i: a navy tile with its icon in a gold ring, the caption and the value apart, sliding up into place at its turn.
func (g *orbitGame) drawCardTile(d *core.Drawing, p gameui.TextDrawParams, i int) {
	r := g.run
	if r == nil {
		return
	}
	k := g.cardShare(tileAt+tileGap*i, tileSteps)
	if k <= 0 {
		return
	}
	b := p.Bounds
	x, y, w, h := float32(b.Origin.X), float32(b.Origin.Y), float32(b.Size.Width), float32(b.Size.Height)
	g.cardFade(d, easeOutCubic(k))
	d.Translate(0, 8*(1-easeOutCubic(k)))
	d.SetFillColor(colorTile).BeginPath().RoundRect(x, y, w, h, 8).Fill()
	d.SetStrokeColor(colorTileEdge).SetLineWidth(1).BeginPath().RoundRect(x+0.5, y+0.5, w-1, h-1, 7.5).Stroke()
	ix, iy := x+13, y+h/2
	d.SetFillColor(colorGold.Faded(0.14)).BeginPath().Ellipse(ix, iy, 9, 9).Fill()
	tileIcons[i](d, ix, iy, 5.5, colorGold)
	t := r.tiles[i]
	valFont := fitFont(d, t.value, core.Font{Size: 14, Weight: core.FontWeightBold}, (w-30)*0.62)
	vw := d.MeasureText(t.value, valFont)
	capFont := fitFont(d, t.caption, core.Font{Size: p.Font.Size, Weight: core.FontWeightSemibold}, w-34-vw-8)
	d.SetTextBaseline(core.BaselineMiddle)
	d.SetTextAlign(core.TextAlignStart)
	d.SetFillColor(colorMuted).FillText(t.caption, x+26, iy+0.5, capFont)
	d.SetTextAlign(core.TextAlignEnd)
	d.SetFillColor(colorWhite).FillText(t.value, x+w-8, iy+0.5, valFont)
}

// fadeIn returns a text drawer that fades a label's text in from step at, sliding it up a little, and fits it to its box as the theme's does.
func (g *orbitGame) fadeIn(at int) gameui.TextDrawer {
	return func(d *core.Drawing, p gameui.TextDrawParams) {
		k := g.cardShare(at, sideSteps)
		g.cardFade(d, easeOutCubic(k))
		d.Translate(0, 6*(1-easeOutCubic(k)))
		drawFittedText(d, p)
	}
}

// drawCardTip draws the tip centred under the columns, after a small light bulb, once the score has landed.
func (g *orbitGame) drawCardTip(d *core.Drawing, p gameui.TextDrawParams) {
	b := p.Bounds
	k := g.cardShare(tipAt, tipSteps)
	if k <= 0 {
		return
	}
	x, w, cy := float32(b.Origin.X), float32(b.Size.Width), float32(b.Origin.Y+b.Size.Height/2)
	font := fitFont(d, p.Text, p.Font, w-22)
	tw := d.MeasureText(p.Text, font)
	left := x + (w-tw-18)/2
	g.cardFade(d, easeOutCubic(k))
	drawBulb(d, left+6, cy, float32(font.Size)*0.5, colorGold)
	d.SetFillColor(p.Color).SetTextAlign(core.TextAlignStart).SetTextBaseline(core.BaselineMiddle)
	d.FillText(p.Text, left+18, cy+0.5, font)
}

// drawGitHubFrame draws the GitHub button: a dark slate with a thin edge, lighter while hovered and pressed darker, gold-edged while focused, so it reads as a link beside the main buttons rather than one of them.
func drawGitHubFrame(d *core.Drawing, b core.Bounds, st gameui.WidgetState) {
	x, y, w, h := float32(b.Origin.X), float32(b.Origin.Y), float32(b.Size.Width), float32(b.Size.Height)
	fill := core.RGB(0x0b1226)
	switch {
	case st.Pressed:
		fill = core.RGB(0x070b18)
	case st.Hovered:
		fill = core.RGB(0x18234a)
	}
	edge := colorWhite.Faded(0.22)
	if st.Hovered || st.Focused {
		edge = colorGold.Faded(0.8)
	}
	d.SetFillColor(fill).BeginPath().RoundRect(x, y, w, h, 12).Fill()
	d.SetStrokeColor(edge).SetLineWidth(1.25).BeginPath().RoundRect(x+0.6, y+0.6, w-1.2, h-1.2, 11.4).Stroke()
}

// drawGitHubText draws the GitHub button's inside: the GitHub mark, the call to star the game over its address, and a gold star at the end.
func (g *orbitGame) drawGitHubText(d *core.Drawing, p gameui.TextDrawParams) {
	b := p.Bounds
	x, y, w, h := float32(b.Origin.X), float32(b.Origin.Y), float32(b.Size.Width), float32(b.Size.Height)
	drawGitHubMark(d, x+21, y+h/2, 20, colorWhite)
	addr := strings.TrimPrefix(repoURL, "https://")
	room := w - 40 - 28
	font := fitFont(d, p.Text, core.Font{Size: p.Font.Size, Weight: core.FontWeightBold}, room)
	small := fitFont(d, addr, core.Font{Size: 10.5, Weight: core.FontWeightMedium}, room)
	d.SetTextAlign(core.TextAlignStart).SetTextBaseline(core.BaselineMiddle)
	d.SetFillColor(p.Color).FillText(p.Text, x+40, y+h/2-7, font)
	d.SetFillColor(core.RGB(0x9fb0d8)).FillText(addr, x+40, y+h/2+8, small)
	drawStar(d, x+w-16, y+h/2, 6.5, colorGold)
}

// githubMark is the GitHub mark (Primer Octicons' mark-github, MIT), on a 16-point square, which GitHub's logo guidelines allow for linking to a repository.
var githubMark = mustPath("M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82.64-.18 1.32-.27 2-.27.68 0 1.36.09 2 .27 1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.013 8.013 0 0016 8c0-4.42-3.58-8-8-8z")

// mustPath parses SVG path data that is part of the program.
func mustPath(data string) *core.Path {
	p, err := core.ParsePath(data)
	if err != nil {
		panic(err)
	}
	return p
}

// drawGitHubMark fills the GitHub mark size points square centred at (x, y).
func drawGitHubMark(d *core.Drawing, x, y, size float32, c core.Color) {
	d.Save()
	d.Translate(x-size/2, y-size/2)
	d.Scale(size/16, size/16)
	d.SetFillColor(c).FillPath(githubMark, core.EvenOdd)
	d.Restore()
}

// The card's icons, each drawn at (x, y) about r points from its centre in colour c.

// tileIcons are the stat tiles' icons, in resultTiles' order: a clock, a trophy, a slime, a classmate and a flag.
var tileIcons = [len(resultTiles)]func(d *core.Drawing, x, y, r float32, c core.Color){drawClock, drawTrophy, drawSlime, drawStudent, drawFlag}

func drawClock(d *core.Drawing, x, y, r float32, c core.Color) {
	d.SetStrokeColor(c).SetLineWidth(1.4).SetLineCap(core.CapRound)
	d.BeginPath().Ellipse(x, y, r, r).Stroke()
	d.BeginPath().MoveTo(x, y-r*0.6).LineTo(x, y).LineTo(x+r*0.45, y+r*0.3).Stroke()
	d.SetLineCap(core.CapButt)
}

func drawTrophy(d *core.Drawing, x, y, r float32, c core.Color) {
	d.SetFillColor(c)
	d.BeginPath().MoveTo(x-r*0.75, y-r).LineTo(x+r*0.75, y-r).QuadTo(x+r*0.75, y+r*0.25, x, y+r*0.3).QuadTo(x-r*0.75, y+r*0.25, x-r*0.75, y-r).ClosePath().Fill()
	d.FillRect(x-r*0.14, y+r*0.25, r*0.28, r*0.45)
	d.BeginPath().RoundRect(x-r*0.5, y+r*0.65, r, r*0.35, r*0.1).Fill()
	d.SetStrokeColor(c).SetLineWidth(1.2)
	d.BeginPath().Arc(x-r*0.75, y-r*0.5, r*0.38, math.Pi/2, math.Pi*1.5, false).Stroke()
	d.BeginPath().Arc(x+r*0.75, y-r*0.5, r*0.38, -math.Pi/2, math.Pi/2, false).Stroke()
}

func drawSlime(d *core.Drawing, x, y, r float32, c core.Color) {
	d.SetFillColor(c).BeginPath().MoveTo(x-r, y+r*0.75).QuadTo(x-r, y-r, x, y-r).QuadTo(x+r, y-r, x+r, y+r*0.75).ClosePath().Fill()
	d.SetFillColor(colorNavy)
	d.BeginPath().Ellipse(x-r*0.35, y, r*0.16, r*0.22).Fill()
	d.BeginPath().Ellipse(x+r*0.35, y, r*0.16, r*0.22).Fill()
}

func drawStudent(d *core.Drawing, x, y, r float32, c core.Color) {
	d.SetFillColor(c)
	d.BeginPath().Ellipse(x, y-r*0.4, r*0.45, r*0.45).Fill()
	d.BeginPath().MoveTo(x-r*0.85, y+r).QuadTo(x-r*0.85, y+r*0.1, x, y+r*0.1).QuadTo(x+r*0.85, y+r*0.1, x+r*0.85, y+r).ClosePath().Fill()
}

func drawFlag(d *core.Drawing, x, y, r float32, c core.Color) {
	d.SetStrokeColor(c).SetLineWidth(1.4).BeginPath().MoveTo(x-r*0.6, y+r).LineTo(x-r*0.6, y-r).Stroke()
	d.SetFillColor(c).BeginPath().MoveTo(x-r*0.6, y-r).LineTo(x+r*0.9, y-r*0.55).LineTo(x-r*0.6, y-r*0.05).ClosePath().Fill()
}

// drawStar fills a five-pointed star.
func drawStar(d *core.Drawing, x, y, r float32, c core.Color) {
	d.SetFillColor(c).BeginPath()
	for i := range 10 {
		rad := r
		if i%2 == 1 {
			rad = r * 0.45
		}
		a := float64(i)*math.Pi/5 - math.Pi/2
		px, py := x+rad*float32(math.Cos(a)), y+rad*float32(math.Sin(a))
		if i == 0 {
			d.MoveTo(px, py)
		} else {
			d.LineTo(px, py)
		}
	}
	d.ClosePath().Fill()
}

func drawCrown(d *core.Drawing, x, y, r float32, c core.Color) {
	d.SetFillColor(c).BeginPath().MoveTo(x-r, y+r*0.7).LineTo(x-r, y-r*0.5).LineTo(x-r*0.45, y).LineTo(x, y-r).LineTo(x+r*0.45, y).LineTo(x+r, y-r*0.5).LineTo(x+r, y+r*0.7).ClosePath().Fill()
}

func drawDot(d *core.Drawing, x, y, r float32, c core.Color) {
	d.SetFillColor(c.Faded(0.7)).BeginPath().Ellipse(x, y, r*0.45, r*0.45).Fill()
}

func drawBulb(d *core.Drawing, x, y, r float32, c core.Color) {
	d.SetFillColor(c).BeginPath().Ellipse(x, y-r*0.25, r*0.7, r*0.7).Fill()
	d.FillRect(x-r*0.35, y+r*0.35, r*0.7, r*0.35)
	d.FillRect(x-r*0.25, y+r*0.78, r*0.5, r*0.2)
}
