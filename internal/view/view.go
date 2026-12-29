package view

import (
	"image"
	"math"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/gameui"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// colorScrim dims the world under a menu.
var colorScrim = core.RGBA(0x070b1a, 0.5)

// titleShade is a navy shade fading out to the right, stretched over the left of the title's key art.
var titleShade = func() *image.RGBA {
	const w = 128
	img := image.NewRGBA(image.Rect(0, 0, w, 1))
	for x := range w {
		k := 1 - float64(x)/(w-1)
		a := 0.5 * k * k
		img.Pix[4*x], img.Pix[4*x+1], img.Pix[4*x+2], img.Pix[4*x+3] = uint8(0x0b*a+0.5), uint8(0x14*a+0.5), uint8(0x30*a+0.5), uint8(255*a+0.5)
	}
	return img
}()

// view is the game's view tree: one full-screen canvas that hears touches, the mouse and keys.
func (g *orbitGame) view() core.Node {
	gameView := core.View{
		TestID: "game-view",
		Style:  core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), Background: colorNavy},
		// The view is no Tab stop: keys and controllers play through the actions.
		NoFocus: true,
		OnLayout: func(b core.Bounds) {
			g.setSize(b.Size)
		},
		OnPress:     g.onPress,
		OnMouseDown: g.onMouseDown,
		OnMouseUp: func(ev core.MouseButtonEvent) {
			g.mouse.walking = g.mouse.walking && ev.Button != core.MouseButtonLeft
			if ev.Button == core.MouseButtonLeft {
				g.endSlide(ev.Position)
			}
		},
		OnTouch:      g.onTouch,
		OnMouseMove:  g.onMouseMove,
		OnMouseLeave: func(core.MouseEvent) { g.mouse.inside, g.mouse.walking = false, false },
		Children: []core.Node{
			core.Canvas{
				TestID: "game-canvas",
				Label:  g.project.Title(),
				// Screen readers press the buttons the canvas names (screenNodes, hudNodes) through here.
				OnAccessibilityAction: g.onAccessibilityAction,
				Style:                 core.Style{Position: core.Absolute, Top: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0), Left: core.Pt(0)},
				Draw: func(d *core.Drawing, size core.Size) {
					_ = g.frame.Get()
					g.draw(d, size)
				},
			},
			g.nameField(),
		},
	}
	g.actions.Attach(&gameView)
	g.touch.Attach(&gameView)
	// Attach makes the view claim the fingers the joystick takes, and a claimed finger presses nothing. The joystick's zone reaches under the menus and the HUD, whose buttons are pressed through this view, and no scroll view around it needs holding still.
	gameView.Responder = nil
	return gameView
}

// onPress presses a button of the menu on show, or of the HUD; on a phone a press on the leaderboard opens or closes it.
func (g *orbitGame) onPress(ev core.PressEvent) {
	if ev.Keyboard {
		return
	}
	if m := g.activeMenu(); m != nil {
		if m.Root.OnPress(ev) {
			m.Root.ClearFocus()
			// A press that opened another menu, as the pause menu's quit opens its question, leaves no focus ring on it either.
			if next := g.activeMenu(); next != nil {
				next.Root.ClearFocus()
			}
		}
		return
	}
	if g.screen != screenPlay {
		return
	}
	if g.ui.hud.Root.OnPress(ev) {
		g.ui.hud.Root.ClearFocus()
		return
	}
	// A tap on a weapon slot shows that weapon's stats for a moment, as its key does on a desktop.
	if i := g.slotAt(ev.Position); i >= 0 {
		g.showTooltip(i, tapTooltipTime)
		return
	}
	if g.class == gameui.DevicePhone {
		if b := g.ui.hud.Widget("board_phone"); b != nil && b.Bounds().Contains(ev.Position) {
			g.toggleBoard()
		}
		if g.onMap(ev.Position) {
			g.toggleMap()
		}
	}
}

// toggleBoard opens or closes the phone's leaderboard.
func (g *orbitGame) toggleBoard() {
	g.boardExpanded = !g.boardExpanded
	g.syncHUD()
}

// onAccessibilityAction presses what a screen reader activates, a button of the menu on show or of the HUD, a weapon slot, or the phone's leaderboard, and moves the settings' volume sliders as it adjusts them.
func (g *orbitGame) onAccessibilityAction(ev core.CanvasActionEvent) {
	m := g.activeMenu()
	if m == nil && g.screen == screenPlay && ev.Action == core.ActionActivate {
		m = g.ui.hud
		if ev.NodeID == boardToggle {
			g.toggleBoard()
			return
		}
		if ev.NodeID == dashControl {
			g.queueDash()
			return
		}
		if ev.NodeID == mapToggle {
			g.toggleMap()
			return
		}
		for i, id := range g.ui.ids.slots {
			if id == ev.NodeID {
				g.showTooltip(i, tapTooltipTime)
				return
			}
		}
	}
	if m == nil {
		return
	}
	if sl, ok := m.Widget(ev.NodeID).(*gameui.Slider); ok && !sl.Hidden {
		switch {
		case ev.HasValue:
			sl.SetValue(ev.Value)
		case ev.Action == core.ActionIncrement:
			sl.SetValue(sl.Value + sl.Step)
		case ev.Action == core.ActionDecrement:
			sl.SetValue(sl.Value - sl.Step)
		}
		return
	}
	if ev.Action != core.ActionActivate {
		return
	}
	// A disabled button is announced as disabled and does nothing, as for a tap.
	if b := button(m, ev.NodeID); b != nil && !b.Hidden && !b.Disabled && b.OnClick != nil {
		b.OnClick()
	}
}

// beginSlide starts dragging a slider of the menu on show when pos is over one, and reports whether it did. A tap on a slider sets it through onPress as well; the drag lets the finger or the mouse slide it.
func (g *orbitGame) beginSlide(pos core.Point) bool {
	m := g.activeMenu()
	if m == nil {
		return false
	}
	if _, ok := m.Root.HitTest(pos).(*gameui.Slider); !ok {
		return false
	}
	g.sliding = m
	m.Root.OnPointerDown(pos)
	return true
}

// moveSlide follows the finger dragging a slider.
func (g *orbitGame) moveSlide(pos core.Point) {
	if g.sliding != nil {
		g.sliding.Root.OnPointerMove(pos)
	}
}

// endSlide lets go of the slider being dragged.
func (g *orbitGame) endSlide(pos core.Point) {
	if g.sliding != nil {
		g.sliding.Root.OnPointerUp(pos)
		g.sliding = nil
	}
}

// onTouch drags the menus' sliders with a finger, and walks the hero to a world point a finger taps, or after a finger held down outside the joystick's reach.
func (g *orbitGame) onTouch(ev core.TouchEvent) {
	var finger core.Touch
	found := false
	for _, t := range ev.Touches {
		if t.Changed {
			finger, found = t, true
			break
		}
	}
	if !found {
		return
	}
	pos := finger.Position
	switch ev.Phase {
	case core.TouchStart:
		if g.sliding == nil && !g.beginSlide(pos) {
			g.tapDown(finger.ID, pos, ev.Time)
		}
	case core.TouchMove:
		g.moveSlide(pos)
		g.tapMove(finger.ID, pos)
	case core.TouchEnd:
		g.endSlide(pos)
		g.tapUp(finger.ID, pos, ev.Time)
	case core.TouchCancel:
		g.endSlide(pos)
		g.tap.pending, g.tap.held = false, false
	}
}

// tapDown starts a finger's walk at pos in the view. A finger the joystick floated to walks only if it lifts before it drags, as a tap; one outside the joystick's reach walks toward itself at once and while it stays down.
func (g *orbitGame) tapDown(id int, pos core.Point, at time.Duration) {
	if !g.overWorld(pos) {
		return
	}
	g.tap.finger, g.tap.down, g.tap.downAt = id, pos, at
	if s := g.touch.Stick("move"); s != nil && s.Active() {
		g.tap.pending, g.tap.held = true, false
		return
	}
	g.tap.pending, g.tap.held = false, true
	g.walkTo(pos)
}

// tapMove follows a held finger's walk, and stops a finger on the joystick from counting as a tap once it drags.
func (g *orbitGame) tapMove(id int, pos core.Point) {
	if id != g.tap.finger {
		return
	}
	if g.tap.held {
		g.walkTo(pos)
	}
	if g.tap.pending && pointDist(pos, g.tap.down) > tapSlop {
		g.tap.pending = false
	}
}

// tapUp ends a finger's part in the walk: a tap on the joystick walks to where it lifted; a held finger's walk goes on to where it lifted.
func (g *orbitGame) tapUp(id int, pos core.Point, at time.Duration) {
	if id != g.tap.finger {
		return
	}
	if g.tap.pending && at-g.tap.downAt <= tapTime && pointDist(pos, g.tap.down) <= tapSlop {
		g.walkTo(pos)
	}
	g.tap.pending, g.tap.held = false, false
}

// walkTo sends the hero toward the world point under pos in the view.
func (g *orbitGame) walkTo(pos core.Point) {
	x, y := g.projection(g.viewSize(), 1).toWorld(float64(pos.X), float64(pos.Y))
	g.tap.to, g.tap.walking = sim.Vec{X: x, Y: y}, true
}

func pointDist(a, b core.Point) float64 {
	return math.Hypot(float64(a.X-b.X), float64(a.Y-b.Y))
}

// overWorld reports whether pos in the view is open world a press walks toward: a run with no menu on show, and no HUD widget, weapon slot, dash control or, on a phone, the leaderboard or the map under it.
func (g *orbitGame) overWorld(pos core.Point) bool {
	if g.screen != screenPlay || g.activeMenu() != nil {
		return false
	}
	if g.ui.hud.Root.HitTest(pos) != nil || g.slotAt(pos) >= 0 || g.dashDialHit(pos) {
		return false
	}
	if b := g.touch.Button(dashControl); b != nil && g.touch.Visible() && b.Contains(pos) {
		return false
	}
	if g.class == gameui.DevicePhone {
		if b := g.ui.hud.Widget("board_phone"); b != nil && b.Bounds().Contains(pos) {
			return false
		}
		if g.onMap(pos) {
			return false
		}
	}
	return true
}

// onMouseDown starts dragging a menu's slider under the cursor, or walking toward the cursor while the left button is held over the world.
func (g *orbitGame) onMouseDown(ev core.MouseButtonEvent) {
	g.mouse.pos = ev.Position
	if ev.Button == core.MouseButtonLeft && g.beginSlide(ev.Position) {
		return
	}
	if ev.Button != core.MouseButtonLeft || g.screen != screenPlay || g.activeMenu() != nil {
		return
	}
	// A click on the dash's dial by the weapon slots dashes rather than walks.
	if g.ui.hud.Root.HitTest(ev.Position) == nil && g.slotAt(ev.Position) < 0 && g.dashDialHit(ev.Position) {
		g.queueDash()
		return
	}
	g.mouse.walking = g.overWorld(ev.Position)
}

// onMouseMove follows the cursor for walking, hover highlights and tooltips.
func (g *orbitGame) onMouseMove(ev core.MouseEvent) {
	g.mouse.pos, g.mouse.inside = ev.Position, true
	if ev.PressedButton != core.MouseButtonLeft {
		g.mouse.walking = false
	}
	if g.sliding != nil {
		g.moveSlide(ev.Position)
	} else if m := g.activeMenu(); m != nil {
		m.Root.OnPointerMove(ev.Position)
	} else if g.screen == screenPlay {
		g.ui.hud.Root.OnPointerMove(ev.Position)
	}
}

// draw paints the frame into a view of size: the title, or the world with its HUD, and the menu on show.
func (g *orbitGame) draw(d *core.Drawing, size core.Size) {
	g.setSize(size)
	safe := g.cx.Env().SafeArea()
	bounds := core.Bounds{Size: size}
	g.touch.Resize(size, safe)
	if g.screen == screenTitle {
		g.drawTitle(d, size, safe)
	} else if g.run != nil {
		g.drawPlay(d, size, safe)
	}
	var m *gameui.BuiltScreen
	switch {
	case g.online.prompt.open:
		m = g.ui.name
	case g.online.board.open:
		m = g.ui.board
	case g.languageOpen:
		m = g.ui.language
	case g.settingsOpen:
		m = g.ui.settings
	case g.chapterOpen && g.screen == screenTitle && g.confirmOpen:
		m = g.ui.confirm
	case g.chapterOpen && g.screen == screenTitle:
		m = g.ui.chapters
	case g.shopOpen && g.screen == screenTitle:
		m = g.ui.shop
	case g.screen == screenResult:
		m = g.ui.result
	case g.screen == screenPlay && g.paused && g.confirmOpen:
		m = g.ui.confirm
	case g.screen == screenPlay && g.paused:
		m = g.ui.pause
	case g.offerShowing():
		m = g.ui.offer
	}
	if m != nil && m == g.ui.result && g.run != nil {
		d.SetFillColor(colorScrim).FillRect(0, 0, float32(size.Width), float32(size.Height))
		g.drawResult(d, size, safe)
		return
	}
	if m != nil {
		d.SetFillColor(colorScrim).FillRect(0, 0, float32(size.Width), float32(size.Height))
		m.SetSafeArea(safe)
		if m == g.ui.offer {
			g.drawOffer(d, bounds)
		} else {
			m.Draw(d, bounds)
		}
		start := len(d.Nodes)
		g.ui.screenNodes(d, m)
		g.onlineNodes(d, start)
		switch m {
		case g.ui.chapters:
			g.chapterNodes(d, start)
		case g.ui.shop:
			g.shopNodes(d, start)
		}
		switch m {
		case g.ui.name:
			g.drawNameField(d)
		case g.ui.pause:
			if h, ok := g.run.view.Player(g.run.human); ok {
				g.drawBuild(d, m, "pause_build", h, nil)
			}
		}
	}
}

// drawResultPortrait draws the portrait of the character the run played, faded at its cut edges, leaning in from the result panel's left edge, as far as the safe area's left edge at safeLeft, in the result card's layout.
func (g *orbitGame) drawResultPortrait(d *core.Drawing, safeLeft float32) {
	panel := g.ui.result.Widget("result_panel")
	if panel == nil || g.art.portraitFaded.Pixels == nil || g.run == nil || g.art.fadedSkin != g.run.hero.Skin {
		return
	}
	b := panel.Bounds()
	x, y, h := float32(b.Origin.X), float32(b.Origin.Y), float32(b.Size.Height)
	size := min(h*0.9, 150, x-safeLeft)
	if size < 48 {
		return
	}
	// The portrait stands on the panel's bottom edge and just touches its frame, short of the panel's padding so it covers no text or button.
	d.DrawImageIn(g.art.portraitFaded, x-size+12, y+h-size, size, size)
}

// drawPlay draws the world, the labels over it and the HUD.
func (g *orbitGame) drawPlay(d *core.Drawing, size core.Size, safe core.Edges) {
	still := g.paused || g.screen != screenPlay || g.hitStop > 0 || g.offerShowing()
	p := g.projection(size, g.alpha)
	alpha := g.alpha
	if still {
		// A still world draws where it stopped.
		p, alpha = g.projection(size, 1), 1
	}
	g.drawWorld(d, p, alpha)
	g.drawLabels(d, p, alpha)
	w, h := float32(size.Width), float32(size.Height)
	hero, _ := g.run.view.Player(g.run.human)
	g.drawDanger(d, w, h, hero)
	g.drawWarningGlow(d, w, h)
	if g.hurt > 0 {
		// A red glow along the edges when the hero is hit.
		for i := range 4 {
			inset := float32(i) * 7
			d.SetStrokeColor(core.RGBA(0xff2a4d, float32(g.hurt)*0.22*float32(4-i)/4)).SetLineWidth(14)
			d.BeginPath().Rect(inset, inset, w-2*inset, h-2*inset).Stroke()
		}
	}
	if g.screen != screenPlay {
		return
	}
	g.drawObjective(d, p, safe, hero)
	g.drawBoxArrow(d, p, safe)
	g.drawBossArrows(d, p, safe)
	g.drawBanner(d, "banner-area", g.areaBanner, g.areaBannerUntil, w/2, float32(safe.Top)+h*0.14, 22, colorGold)
	g.drawBanner(d, "banner-boss", g.banner, g.bannerUntil, w/2, float32(safe.Top)+h*bossBannerY, bossBannerSize, colorBossPink)
	g.drawBanner(d, "banner-victory", g.ui.t("banner.victory"), g.victoryUntil, w/2, float32(safe.Top)+h*0.32, 40, colorGold)
	g.drawToast(d, w, h)
	g.ui.hud.SetSafeArea(safe)
	g.ui.hud.Draw(d, core.Bounds{Size: size})
	g.drawRunBar(d)
	g.drawHPBar(d, hero)
	g.drawSlots(d)
	g.drawMagnet(d, hero)
	g.drawBoosts(d, hero)
	g.drawDash(d, hero)
	g.drawMinimap(d, p, hero, alpha)
	g.drawTooltip(d, safe)
	g.ui.screenNodes(d, g.ui.hud)
	g.hudNodes(d, hero)
	g.dashNode(d, hero)
	g.drawStick(d)
}

// The boss banner's height on the screen, as a fraction of the view's height below the safe area's top, and its text size.
const (
	bossBannerY    = 0.22
	bossBannerSize = 26
)

// drawBanner draws a line of text, named id for screen readers, centred at (x, y) while the play clock is before until, fading in and out at its ends.
func (g *orbitGame) drawBanner(d *core.Drawing, id, text string, until float64, x, y, size float32, c core.Color) {
	left := until - g.playClock.Seconds()
	if text == "" || left <= 0 {
		return
	}
	k := float32(min(1, left*2, (bannerTime-left)*4))
	d.Save()
	d.SetAlpha(k)
	d.SetTextAlign(core.TextAlignCenter)
	d.SetTextBaseline(core.BaselineMiddle)
	textOutlined(d, text, x, y, core.Font{Size: core.Points(size), Weight: core.FontWeightBold}, c, colorNavy, 5)
	d.Restore()
	d.Node(core.CanvasNode{ID: id, TestID: id, Role: core.RoleText, Label: text, Live: core.LiveRegionPolite,
		Bounds: core.Bounds{Origin: core.Point{X: core.Points(x - size*4), Y: core.Points(y - size/2)}, Size: core.Size{Width: core.Points(size * 8), Height: core.Points(size)}}})
}

// confettiBits is how many paper bits fall over a cleared run's result.
const confettiBits = 70

// drawConfettiRain draws paper bits in the student palette falling over the whole view, swaying and turning, behind a cleared run's result panel; with reduced motion they hang still where they are.
func (g *orbitGame) drawConfettiRain(d *core.Drawing, size core.Size) {
	w, h := float64(size.Width), float64(size.Height)
	t := g.clock.Seconds()
	if g.reduceMotion() {
		t = 0
	}
	d.Save()
	for i := range confettiBits {
		// Fixed per-bit randoms from a hash of the index, so the rain needs no state.
		r := func(k uint64) float64 {
			x := (uint64(i)+1)*0x9e3779b97f4a7c15 + k*0xbf58476d1ce4e5b9
			x ^= x >> 31
			x *= 0x94d049bb133111eb
			x ^= x >> 29
			return float64(x%10000) / 10000
		}
		speed := 50 + 70*r(1)
		y := math.Mod(r(2)*(h+40)+t*speed, h+40) - 20
		x := r(3)*w + math.Sin(t*(0.8+r(4))+r(5)*6.3)*18
		s := float32(4 + 3*r(6))
		d.SetFillColor(confettiColors[i%len(confettiColors)])
		d.SetAlpha(0.9)
		d.Save()
		d.Translate(float32(x), float32(y))
		d.Rotate(float32(r(7)*6.3 + t*(r(8)*6-3)))
		d.FillRect(-s, -s*0.5, 2*s, s)
		d.Restore()
	}
	d.Restore()
}

// drawRunBar draws the run's progress toward its end under the HUD timer: a gold line filling up over the run's length, and once it is full and the final boss is out, a pink one.
func (g *orbitGame) drawRunBar(d *core.Drawing) {
	b, ok := g.runBarBounds()
	if !ok {
		return
	}
	x, y, bw, bh := float32(b.Origin.X), float32(b.Origin.Y), float32(b.Size.Width), float32(b.Size.Height)
	k := float32(min(1, float64(g.run.view.Tick())/float64(g.run.world.RunTicks())))
	d.SetFillColor(core.RGBA(0xffffff, 0.22)).BeginPath().RoundRect(x, y, bw, bh, bh/2).Fill()
	c := colorGold
	if k >= 1 {
		c = core.RGB(0xff7aa8)
	}
	if k > 0 {
		d.SetFillColor(c).BeginPath().RoundRect(x, y, max(bw*k, bh), bh, bh/2).Fill()
	}
}

// runBarBounds returns where the run's progress line sits: along the bottom of the timer's badge, or on a phone just under the timer, inside the stats row.
func (g *orbitGame) runBarBounds() (core.Bounds, bool) {
	w := g.ui.hud.Widget(g.ui.ids.timer)
	if w == nil || w.Bounds().Size.Width <= 0 {
		return core.Bounds{}, false
	}
	b := w.Bounds()
	inset, below, height := core.Points(12), core.Points(-6), core.Points(2.5)
	if g.class == gameui.DevicePhone {
		inset, below, height = 0, 1, 2.5
	}
	return core.Bounds{
		Origin: core.Point{X: b.Origin.X + inset, Y: b.Origin.Y + b.Size.Height + below},
		Size:   core.Size{Width: b.Size.Width - 2*inset, Height: height},
	}, true
}

// drawDanger draws a crimson glow along the screen's edges while the hero's health is low, deeper the lower it is, beating slowly; with reduced motion it holds still.
func (g *orbitGame) drawDanger(d *core.Drawing, w, h float32, hero sim.PlayerState) {
	if !hero.Alive || hero.MaxHP <= 0 || hero.HP >= hero.MaxHP*lowHP {
		return
	}
	depth := float32(1 - hero.HP/(hero.MaxHP*lowHP))
	strength := 0.55 + 0.45*depth
	if !g.reduceMotion() {
		// A heartbeat that quickens as the health falls.
		beat := math.Sin(g.playClock.Seconds() * 2 * math.Pi * (1 + 0.6*float64(depth)))
		strength *= float32(0.7 + 0.3*beat)
	} else {
		strength *= 0.8
	}
	const bands = 6
	for i := range bands {
		inset := float32(i) * 9
		a := strength * 0.2 * float32(bands-i) / bands
		d.SetStrokeColor(core.RGBA(0xc4123a, a)).SetLineWidth(18)
		d.BeginPath().Rect(inset, inset, w-2*inset, h-2*inset).Stroke()
	}
}

// drawStick draws the floating joystick where the thumb holds it; it shows nothing until a thumb lands.
func (g *orbitGame) drawStick(d *core.Drawing) {
	s := g.touch.Stick("move")
	if s == nil || !s.Active() || !g.touch.Visible() {
		return
	}
	base, knob := s.BasePosition(), s.KnobPosition()
	bx, by := float32(base.X), float32(base.Y)
	d.SetFillColor(core.RGBA(0x101a33, 0.35)).BeginPath().Ellipse(bx, by, s.Radius, s.Radius).Fill()
	d.SetStrokeColor(colorGold.Faded(0.7)).SetLineWidth(2).Stroke()
	kr := s.Radius * 0.42
	d.SetFillColor(core.RGBA(0xffd76a, 0.85)).BeginPath().Ellipse(float32(knob.X), float32(knob.Y), kr, kr).Fill()
	d.SetStrokeColor(colorWhite.Faded(0.9)).SetLineWidth(1.5).Stroke()
	d.Node(core.CanvasNode{ID: "touch-move", TestID: "touch-move", Role: core.RoleAdjustable, Label: g.ui.t("touch.move"),
		Bounds: core.Bounds{Origin: core.Point{X: base.X - core.Points(s.Radius), Y: base.Y - core.Points(s.Radius)}, Size: core.Size{Width: core.Points(2 * s.Radius), Height: core.Points(2 * s.Radius)}}})
}

// drawTitle draws the key art, the name of the game with blades orbiting it, and the title menu.
func (g *orbitGame) drawTitle(d *core.Drawing, size core.Size, safe core.Edges) {
	w, h := float32(size.Width), float32(size.Height)
	d.SetFillColor(colorNavy).FillRect(0, 0, w, h)
	g.drawTitleArt(d, w, h)
	// Deepen the sky on the left so the name and the menu read.
	d.DrawImageIn(core.ImageSource{Pixels: titleShade}, 0, 0, w*0.62, h)

	menu := g.ui.title
	menu.SetSafeArea(safe)
	menu.Layout(core.Bounds{Size: size})
	top := float32(safe.Top) + 12
	if start := menu.Widget("start"); start != nil {
		top = float32(start.Bounds().Origin.Y)
	}
	left := float32(safe.Left) + 36
	areaTop := float32(safe.Top) + 14
	logoSize := min(max((top-areaTop)*0.42, 34), 112, w*0.09)
	cx := left + logoSize*2.45
	cy := areaTop + (top-areaTop)*0.46
	g.drawLogo(d, cx, cy, logoSize)
	menu.Draw(d, core.Bounds{Size: size})
	g.ui.screenNodes(d, menu)
	g.startNode(d)
}

// drawLogo draws the name of the game at (cx, cy) with a ring of glowing blades orbiting it in perspective.
func (g *orbitGame) drawLogo(d *core.Drawing, cx, cy, size float32) {
	// With reduced motion the blades stand still around the name.
	t := g.clock.Seconds()
	if g.reduceMotion() {
		t = 0
	}
	rx, ry := size*2.65, size*0.95
	const blades = 7
	type blade struct{ x, y, depth, angle float32 }
	var list [blades]blade
	for i := range blades {
		a := t*0.7 + float64(i)*2*math.Pi/blades
		x := cx + rx*float32(math.Cos(a))
		y := cy + size*0.1 + ry*float32(math.Sin(a))
		// The tangent of the ellipse, so each blade flies along the ring.
		tx, ty := -float64(rx)*math.Sin(a), float64(ry)*math.Cos(a)
		list[i] = blade{x, y, float32(math.Sin(a)), float32(math.Atan2(ty, tx))}
	}
	fade := g.bladeFade()
	drawBlades := func(front bool) {
		for _, b := range list {
			if (b.depth > 0) != front {
				continue
			}
			s := size * (0.62 + 0.18*b.depth)
			// Until the blade's sprite has loaded the blade is drawn in shapes, and the sprite fades in over it.
			if fade < 1 {
				d.Save()
				d.SetAlpha((0.75 + 0.25*b.depth) * (1 - fade))
				drawCodeBlade(d, b.x, b.y, s*1.25, b.angle)
				d.Restore()
			}
			if fade > 0 {
				d.Save()
				d.SetComposite(core.CompositeLighter)
				d.SetAlpha((0.55 + 0.25*b.depth) * fade)
				drawTinted(d, g.art.mote, colorCyan, b.x, b.y, s*1.7, 0)
				d.Restore()
				d.Save()
				d.SetAlpha((0.75 + 0.25*b.depth) * fade)
				drawImage(d, g.art.weapons[sim.WeaponStar], b.x, b.y, s, b.angle+math.Pi/4, false)
				d.Restore()
			}
		}
	}
	// While the title art loads the ring is a magic circle, which fades with the art's stand-in.
	if a := g.titleFade(); a < 1 {
		drawRuneRing(d, cx, cy+size*0.1, rx, ry, float32(t*0.12), 1-a)
	}
	// The ring's light trail.
	d.Save()
	d.SetComposite(core.CompositeLighter)
	d.SetStrokeColor(colorCyan.Faded(0.35)).SetLineWidth(2.2)
	d.BeginPath().Ellipse(cx, cy+size*0.1, rx, ry).Stroke()
	d.Restore()
	drawBlades(false)
	d.SetTextAlign(core.TextAlignCenter)
	d.SetTextBaseline(core.BaselineMiddle)
	// The name fits inside the ring; a long one, as Latin letters make it, is set smaller.
	name := g.ui.t("title.name")
	font := fitFont(d, name, core.Font{Size: core.Points(size), Weight: core.FontWeightBold}, rx*1.7)
	textOutlined(d, name, cx, cy, font, colorGold, colorNavy, max(4, float32(font.Size)/9))
	drawBlades(true)
	// The subtitle sits on the ring's front arc, so it goes over the front blades: a blade passing under it must not hide its letters.
	subtitle := g.ui.t("title.subtitle")
	sub := fitFont(d, subtitle, core.Font{Size: core.Points(max(11, size*0.24)), Weight: core.FontWeightSemibold}, rx*1.9)
	textOutlined(d, subtitle, cx, cy+size*0.86, sub, colorWhite, colorNavy, 3)
}
