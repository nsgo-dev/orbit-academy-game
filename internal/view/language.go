package view

import (
	"fmt"
	"log"
	"strings"

	"github.com/nsgo-dev/nsgo-game/pkg/gameui"
	"github.com/nsgo-dev/nsgo-game/pkg/l10n"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// languageSystem is the language menu's button that follows the system's or the browser's language again.
const languageSystem = "lang_system"

// languageButton is the id of the language menu's button for the language tagged tag.
func languageButton(tag string) string { return "lang_" + strings.ReplaceAll(tag, "-", "_") }

// setupLanguages names the language menu's buttons and gives them and the settings' language button their flags, on both layouts of each. Each language's button reads the language's name in itself, as it is in every language, beside its flag; the button of the language the player chose, or of following the system when they chose none, is gold. The settings' button shows the flag of the language the game speaks before "Language: English".
func (s *screens) setupLanguages() error {
	for _, m := range s.layouts("language") {
		for _, l := range languages {
			b := button(m, languageButton(l.tag))
			if b == nil {
				return fmt.Errorf("screen %s: no button for %s", m.Doc.Name, l.tag)
			}
			b.Text = l.name
			b.TextDrawer = flagDrawer(l.flag, func() string { return l.name })
			s.markChoice(b, l.tag)
		}
		sys := button(m, languageSystem)
		if sys == nil {
			return fmt.Errorf("screen %s: no button %s", m.Doc.Name, languageSystem)
		}
		s.markChoice(sys, "")
	}
	for _, m := range s.layouts("settings") {
		set := button(m, "language")
		if set == nil {
			return fmt.Errorf("screen %s: no button language", m.Doc.Name)
		}
		set.TextDrawer = flagDrawer(func() *core.SVG {
			l, _ := languageOf(s.locale)
			return l.flag()
		}, func() string { return set.Text })
	}
	s.nameLanguages()
	return nil
}

// markChoice draws a language menu button gold while it is the player's choice, tag "" being following the system.
func (s *screens) markChoice(b *gameui.Button, tag string) {
	plain := b.FrameDrawer
	b.FrameDrawer = func(d *core.Drawing, bounds core.Bounds, st gameui.WidgetState) {
		if s.chosen != tag {
			plain(d, bounds, st)
			return
		}
		fill := colorGoldDeep
		if st.Hovered || st.Pressed {
			fill = mix(fill, colorWhite, 0.14)
		}
		drawPanel(d, bounds, fill, b.CornerRadius)
	}
}

// nameLanguages fills in the settings' language button, "Language: English", in the screens' language, on both layouts.
func (s *screens) nameLanguages() {
	l, _ := languageOf(s.locale)
	for _, m := range s.layouts("settings") {
		if b := button(m, "language"); b != nil {
			b.Text = s.t("settings.language", l10n.Param("name", l.name))
		}
	}
}

// flagDrawer returns a button text drawer that draws a flag and then the button's text, the pair centred on the button and the text shrunk to fit beside the flag when it is long.
func flagDrawer(flag func() *core.SVG, text func() string) gameui.TextDrawer {
	return func(d *core.Drawing, p gameui.TextDrawParams) {
		b := p.Bounds
		x, w := float32(b.Origin.X), float32(b.Size.Width)
		cy := float32(b.Origin.Y) + float32(b.Size.Height)/2
		size := float32(p.Font.Size)
		fh := size * 1.05
		fw, gap, pad := fh*4/3, size*0.5, float32(10)
		label := text()
		font := fitFont(d, label, p.Font, w-2*pad-fw-gap)
		tw := d.MeasureText(label, font)
		left := x + max(pad, (w-fw-gap-tw)/2)
		if svg := flag(); svg != nil {
			d.DrawSVGIn(svg, left, cy-fh/2, fw, fh)
			d.SetStrokeColor(core.RGBA(0x000000, 0.25)).SetLineWidth(0.75).StrokeRect(left, cy-fh/2, fw, fh)
		}
		d.SetFillColor(p.Color).SetTextAlign(core.TextAlignStart).SetTextBaseline(core.BaselineMiddle)
		d.FillText(label, left+fw+gap, cy, font)
	}
}

// fitFont returns font, made smaller when text set in it would be wider than width, down to half its size, so a long translation fits its place.
func fitFont(d *core.Drawing, text string, font core.Font, width float32) core.Font {
	if width <= 0 {
		return font
	}
	if tw := d.MeasureText(text, font); tw > width {
		font.Size = core.Points(max(float32(font.Size)*width/tw, float32(font.Size)/2))
	}
	return font
}

// openLanguages shows the language menu over the settings, and closeLanguages goes back to them.
func (g *orbitGame) openLanguages() {
	g.ui.chosen = g.prof.Locale
	g.languageOpen = true
	g.ui.language.Root.ClearFocus()
	g.clearInput()
}

func (g *orbitGame) closeLanguages() {
	g.languageOpen = false
	g.ui.settings.Root.ClearFocus()
	g.clearInput()
}

// chooseLanguage makes the game speak the language tagged tag from now on, or follow the system's again for "", saves the choice and goes back to the settings.
func (g *orbitGame) chooseLanguage(tag string) {
	g.prof.Locale = tag
	g.ui.chosen = tag
	g.saveProfile()
	g.applyLocale()
	g.closeLanguages()
}

// locale is the language the game speaks: the player's choice, else the one that suits the system's or the browser's locale, else English.
func (g *orbitGame) locale() string {
	if _, ok := languageOf(g.prof.Locale); ok {
		return g.prof.Locale
	}
	return matchLocale(g.cx.Env().Locale())
}

// applyLocale puts the game into the language it should speak (locale) and fills in again every text it wrote itself. A string already on show for a moment, such as a banner or a hint, keeps its language until it goes.
func (g *orbitGame) applyLocale() {
	loc := g.locale()
	if loc == g.ui.locale {
		return
	}
	g.ui.setLocale(loc)
	g.ui.chosen = g.prof.Locale
	g.nameTouchControls()
	g.applySettings()
	g.fillBest()
	g.fillStart()
	g.fillShop()
	g.syncOnlineText()
	if g.run != nil {
		g.guide.valid = false
		g.mapSaid.valid = false
		if g.screen == screenPlay {
			g.syncHUD()
			if g.offerShowing() {
				g.syncOffer()
			}
		}
	}
}

// nameTouchControls names the touch controls in the game's language for screen readers.
func (g *orbitGame) nameTouchControls() {
	layout := g.touch.Layout()
	changed := false
	for i := range layout.Controls {
		c := &layout.Controls[i]
		key := touchLabelKeys[c.ID]
		if key == "" {
			continue
		}
		if text := g.ui.t(key); text != c.Label {
			c.Label, changed = text, true
		}
	}
	if changed {
		if err := g.touch.SetLayout(layout); err != nil {
			log.Printf("orbitacademy: naming the touch controls: %v", err)
		}
	}
}

// touchLabelKeys are the keys of the touch controls' names, by control id.
var touchLabelKeys = map[string]string{"move": "touch.move", dashControl: "hud.dash"}

// playerName says a student's name in the game's language: "You" for the hero.
func (g *orbitGame) playerName(p *sim.PlayerState) string {
	if g.run != nil && p.ID == g.run.human {
		return g.ui.t("you")
	}
	return g.ui.botName(p.Name)
}
