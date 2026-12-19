package view

import (
	"cmp"
	"fmt"
	"io/fs"
	"math"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo-game/pkg/gameui"
	"github.com/nsgo-dev/nsgo-game/pkg/l10n"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// screenFiles are the screens the game builds, by name.
var screenFiles = []string{"hud", "title", "pause", "pause_tall", "confirm", "settings", "settings_tall", "language", "language_tall", "result", "result_tall", "offer", "offer_tall", "name", "board", "board_tall", "chapter", "chapter_tall", "shop", "shop_tall"}

// uiTheme is the look of the HUD and menus: dark navy panels with thin gold trim and rounded corners, white text, gold highlights.
func uiTheme() gameui.Theme {
	th := gameui.DefaultTheme()
	th.Font = core.Font{Size: core.Points(gameui.DefaultScreenFontSize), Weight: core.FontWeightSemibold}
	th.PanelBackground = colorNavyPanel
	th.PanelBorder = colorGoldDeep
	th.Background = core.RGB(0x22305a)
	th.Hover = core.RGB(0x2e3f73)
	th.Active = core.RGB(0x18234a)
	th.Border = colorGoldDeep
	th.FocusedBorder = colorGold
	th.Text = colorWhite
	th.MutedText = core.RGB(0xc7d0e8)
	th.Accent = colorGold
	th.CornerRadius = 12
	th.BorderWidth = 1.5
	th.FocusWidth = 2.5
	th.TextDrawer = drawFittedText
	return th
}

// drawFittedText draws a label's or a button's text as gameui would, set smaller when it is too wide for its box (fitFont), so a long translation or a long name it holds stays inside.
func drawFittedText(d *core.Drawing, p gameui.TextDrawParams) {
	b := p.Bounds
	left, right := float32(b.Origin.X), float32(b.Origin.X+b.Size.Width)
	var width float32
	switch p.Align {
	case core.TextAlignCenter:
		width = right - left - 2*textInset
	case core.TextAlignEnd, core.TextAlignRight:
		width = p.X - left - textInset
	default:
		// The text starts at its box's left padding; the same padding is kept on the right.
		width = right - p.X - (p.X - left)
	}
	d.SetFillColor(p.Color).SetTextAlign(p.Align).SetTextBaseline(p.Baseline)
	d.FillText(p.Text, p.X, p.Y, fitFont(d, p.Text, p.Font, width))
}

// textInset is the least room drawFittedText keeps between centred or end-aligned text and its box's edge.
const textInset = 4

// iconKeys are the keys of the names of the HUD's icon buttons, which draw an icon in place of their text: the name is what screen readers say.
var iconKeys = map[string]string{"pause_phone": "hud.pause", "pause_tablet": "hud.pause", "pause_desktop": "hud.pause", "settings_desktop": "hud.settings"}

// nameIcons names the HUD's icon buttons in the screens' language.
func (s *screens) nameIcons() {
	for id, key := range iconKeys {
		if b := button(s.hud, id); b != nil {
			b.Text = s.t(key)
		}
	}
}

// loadScreenDoc reads one screen file from files.
func loadScreenDoc(files fs.FS, name string) (*gameui.ScreenDoc, error) {
	sub, err := fs.Sub(files, "ui")
	if err != nil {
		return nil, err
	}
	return gameui.LoadScreenFS(sub, name+".screen.yaml")
}

// screens are the built HUD and menus.
type screens struct {
	cat *l10n.Catalog
	// locale is the language the screens are in, one of languages' tags.
	locale                     string
	theme                      gameui.Theme
	byName                     map[string]*gameui.BuiltScreen
	hud, title, pause, confirm *gameui.BuiltScreen
	settings, result, offer    *gameui.BuiltScreen
	// language is the language menu.
	language *gameui.BuiltScreen
	// The pause menu, the settings, the language menu, the leaderboard view, the loadout menu and the shop each have a layout for a landscape view and a stacked one for a phone held upright, named for the menu and with "_tall"; pause, settings, language, board, chapters and shop are the ones on show (pickMenus).
	// resultWide and resultTall are the result card side by side and stacked, for a view held upright too narrow for the wide one; result is the one on show (pickResult).
	resultWide, resultTall *gameui.BuiltScreen
	// offerWide and offerTall are the offer with its cards side by side and stacked, for a phone held upright; offer is the one on show (pickOffer).
	offerWide, offerTall *gameui.BuiltScreen
	// name is the name prompt and board the leaderboard view (online.go).
	name, board *gameui.BuiltScreen
	// chapters is the loadout menu the title's start opens, its chapters, character and head-start weapon (chapters.go), and shop the upgrade shop the title's shop button opens (shop.go).
	chapters, shop *gameui.BuiltScreen
	// chosen is the language the player chose, "" when they follow the system's; the language menu marks its button.
	chosen string
	class  gameui.DeviceClass
	// ids are the current class's HUD node ids, built once per class rather than on every step and frame.
	ids hudIDs
	// shown is what the HUD labels show now, so a step only formats the ones whose values changed.
	shown hudShown
	// music and sound are the volume sliders of the settings' landscape layout, in percent, and tallMusic and tallSound those of their stacked layout; the game keeps each pair at the same value.
	music, sound, tallMusic, tallSound *gameui.Slider
	// sliderNames name each slider for screen readers and its label, and sliderKeys are the keys of the names.
	sliderNames map[*gameui.Slider]string
	sliderKeys  []sliderKey
	// powerWidth is the width the HUD's screen file gives the phone's power line, guideWidth that of its objective and countdown lines, areaWidth that of its area label and boardOffset where it sets its leaderboard (fitHUD).
	powerWidth, guideWidth, areaWidth float32
	boardOffset                       gameui.ScreenOffsetDoc
	// cornerOffsets are where the HUD's screen file sets the nodes at the top right corner, the pause and map buttons and the leaderboard of the phone and the tablet, which clearOfCapsule moves.
	cornerOffsets map[string]gameui.ScreenOffsetDoc
}

// cornerIDs are the HUD's nodes at the top right corner on a phone and a tablet, which a mini game's capsule covers (clearOfCapsule).
var cornerIDs = [...]string{"pause_phone", "map_phone", "board_phone", "pause_tablet", "map_tablet", "board_tablet"}

// hudIDs are the node ids of one device class's HUD.
type hudIDs struct {
	timer, kills, rowYou string
	hp, area, board      string
	rows                 [boardRows]string
	slots                [sim.MaxWeapons]string
	// minimap is the radar's node, on a phone its button.
	minimap string
}

// boardRows is how many leaderboard rows the HUD has.
const boardRows = 5

// hudRow is what one leaderboard row shows.
type hudRow struct {
	rank, score int
	name        string
}

// hudShown is what the HUD labels were last given; a zero value forces every label to be filled in.
type hudShown struct {
	valid   bool
	ticks   int64
	kills   int
	tier    int
	chapter int
	rows    [boardRows]hudRow
	you     hudRow
}

// slotActions are the actions of the weapon slot keys, and slotKeys the keys' labels.
var (
	slotActions = [sim.MaxWeapons]string{"slot1", "slot2", "slot3", "slot4", "slot5", "slot6"}
	slotKeys    = [sim.MaxWeapons]string{"1", "2", "3", "4", "5", "6"}
)

// buildIDs fills in the HUD node ids of the current class and makes the HUD refill its labels.
func (s *screens) buildIDs() {
	s.ids = hudIDs{timer: s.hudID("timer"), kills: s.hudID("kills"), rowYou: s.hudID("row_you"), hp: s.hudID("hp"), area: s.hudID("area"), board: s.hudID("board")}
	s.ids.minimap = s.hudID("map")
	for i := range s.ids.rows {
		s.ids.rows[i] = s.hudID(fmt.Sprintf("row_%d", i+1))
	}
	for i := range s.ids.slots {
		s.ids.slots[i] = s.hudID(fmt.Sprintf("slot_%d", i+1))
	}
	s.shown = hudShown{}
}

// t returns the string key names in the screens' language.
func (s *screens) t(key string, args ...l10n.Arg) string { return s.cat.T(s.locale, key, args...) }

// plural returns the string key names in the screens' language, in the plural form the language takes for count, which fills in its {count}.
func (s *screens) plural(key string, count int, args ...l10n.Arg) string {
	return s.cat.Plural(s.locale, key, count, args...)
}

// num writes a whole number as the screens' language groups its digits: 12,345 in English, 12.345 in German, 12 345 in French.
func (s *screens) num(n int) string { return l10n.FormatNumber(s.locale, float64(n), l10n.Decimals(0)) }

// decimal writes v rounded to two decimal places, with no trailing zeros, in the screens' language: 0.5 in English, 0,5 in German.
func (s *screens) decimal(v float64) string {
	v = math.Round(v*100) / 100
	places := 0
	for places < 2 && math.Abs(v*math.Pow10(places)-math.Round(v*math.Pow10(places))) > 1e-9 {
		places++
	}
	return l10n.FormatNumber(s.locale, v, l10n.Decimals(places))
}

// weaponName, monsterName and chapterName name a weapon, a monster and a chapter in the screens' language.
func (s *screens) weaponName(d *sim.Data, k sim.WeaponKind) string {
	return s.t("weapon." + d.Weapons[k].ID)
}

// evolvedName names weapon ws as it is: its evolution's name once it evolved, else its kind's.
func (s *screens) evolvedName(d *sim.Data, ws sim.WeaponState) string {
	return s.t("weapon." + d.WeaponID(ws))
}

func (s *screens) monsterName(d *sim.Data, k sim.MonsterKind) string {
	return s.t("monster." + d.Monsters[k].ID)
}

// chapterName is the name of chapter ch's map, its area string: the academy courtyard, the enchanted forest, the crystal ruins.
func (s *screens) chapterName(d *sim.Data, ch int) string { return s.t("area." + d.Chapter(ch).ID) }

// botName says a student's name, which the sim keeps as the ID of a name in the string tables ("lia", "lulu"), in the screens' language; a name that is no such ID, as tests give, shows as it is.
func (s *screens) botName(name string) string {
	key := "bot." + name
	if !s.cat.Has(s.locale, key) {
		return name
	}
	return s.t(key)
}

// buildScreens builds every screen for a device class in a language, calling the actions onClick names by node ID.
func buildScreens(files fs.FS, class gameui.DeviceClass, locale string, onClick map[string]func()) (*screens, error) {
	cat, err := loadCatalog(files)
	if err != nil {
		return nil, err
	}
	s := &screens{cat: cat, locale: locale, theme: uiTheme(), byName: map[string]*gameui.BuiltScreen{}, class: class}
	for _, name := range screenFiles {
		doc, err := loadScreenDoc(files, name)
		if err != nil {
			return nil, fmt.Errorf("screen %s: %w", name, err)
		}
		th := s.theme
		b, err := gameui.BuildScreen(doc, gameui.ScreenBuildOptions{
			DeviceClass: class,
			Catalog:     cat,
			Locale:      locale,
			Theme:       &th,
			OnClick:     onClick,
			// One click map serves every screen, so a key names a node in only some of them.
			IgnoreUnknownCallbacks: true,
		})
		if err != nil {
			return nil, fmt.Errorf("screen %s: %w", name, err)
		}
		// The game lays every screen out in view points, so a HUD keeps its sizes on any window and its anchors follow the safe area.
		b.Root.Viewport = nil
		styleScreen(b)
		s.byName[name] = b
	}
	s.hud, s.title, s.pause, s.confirm, s.settings, s.result, s.offer = s.byName["hud"], s.byName["title"], s.byName["pause"], s.byName["confirm"], s.byName["settings"], s.byName["result"], s.byName["offer"]
	s.language = s.byName["language"]
	s.resultWide, s.resultTall = s.result, s.byName["result_tall"]
	s.offerWide, s.offerTall = s.offer, s.byName["offer_tall"]
	s.name, s.board = s.byName["name"], s.byName["board"]
	s.chapters = s.byName["chapter"]
	s.shop = s.byName["shop"]
	s.sliderNames = map[*gameui.Slider]string{}
	wide, tall := s.byName["settings"], s.byName["settings_tall"]
	if s.music, err = s.volumeSlider(wide, "music", "settings.music"); err != nil {
		return nil, err
	}
	if s.sound, err = s.volumeSlider(wide, "sound", "settings.sound"); err != nil {
		return nil, err
	}
	if s.tallMusic, err = s.volumeSlider(tall, "music", "settings.music"); err != nil {
		return nil, err
	}
	if s.tallSound, err = s.volumeSlider(tall, "sound", "settings.sound"); err != nil {
		return nil, err
	}
	if err := s.setupLanguages(); err != nil {
		return nil, err
	}
	for _, id := range []string{"pause_title", "confirm_title", "confirm_body", "confirm_note", "language_title", "result_title", "offer_phone_title", "offer_tablet_title", "offer_desktop_title", "name_title", "name_body", "name_error", "board_title", "board_status"} {
		for _, b := range s.byName {
			if l, ok := b.Widget(id).(*gameui.Label); ok {
				l.TextAlign = core.TextAlignCenter
			}
		}
	}
	for _, id := range []string{"pause_phone", "pause_tablet", "pause_desktop"} {
		if b, ok := s.hud.Widget(id).(*gameui.Button); ok {
			b.TextDrawer = drawPauseIcon
		}
	}
	if b, ok := s.hud.Widget("settings_desktop").(*gameui.Button); ok {
		b.TextDrawer = drawGearIcon
	}
	s.nameIcons()
	s.buildIDs()
	s.powerWidth = label(s.hud, "power_phone").Width
	s.guideWidth = label(s.hud, "objective_phone").Width
	s.areaWidth = label(s.hud, "area_phone").Width
	s.boardOffset = s.hudItem("board_phone").Offset
	s.cornerOffsets = make(map[string]gameui.ScreenOffsetDoc, len(cornerIDs))
	for _, id := range cornerIDs {
		s.cornerOffsets[id] = s.hudItem(id).Offset
	}
	return s, nil
}

// volumeSlider puts a slider from 0 to 100 percent in place of the button with id on b, a layout of the settings, which the screen file lays out: the screen format has no slider node, so the file holds a button of the slider's size, place and focus order, and the slider takes its place in the panel, the focus order and the menu's up and down steps. Its label names the volume with the percent; a screen reader hears it as an adjustable value named by nameKey. Remove once screen files have slider nodes (https://github.com/nsgo-dev/nsgo-game/issues/1344).
func (s *screens) volumeSlider(b *gameui.BuiltScreen, id, nameKey string) (*gameui.Slider, error) {
	old := button(b, id)
	if old == nil {
		return nil, fmt.Errorf("screen settings: no button %s for the %s slider", id, id)
	}
	sl := &gameui.Slider{Min: 0, Max: fullVolume, Step: 10, Value: fullVolume, Width: old.Width, Height: old.Height, Font: old.Font}
	sl.TextDrawer = func(d *core.Drawing, p gameui.TextDrawParams) {
		d.SetFillColor(p.Color).SetTextAlign(core.TextAlignStart).SetTextBaseline(core.BaselineMiddle)
		// The label shrinks to the room the slider leaves before its track, which it caps at under half its width, so a long name in another language does not run under the knob.
		text := s.volumeText(s.sliderNames[sl], int(math.Round(float64(sl.Value))))
		x := p.X + 8
		d.FillText(text, x, p.Y, fitFont(d, text, p.Font, float32(sl.TrackBounds().Origin.X)-x-4))
	}
	bg, r := old.Background, old.CornerRadius
	sl.FrameDrawer = func(d *core.Drawing, bounds core.Bounds, st gameui.WidgetState) {
		fill := bg
		if st.Hovered || st.Pressed {
			fill = mix(bg, colorWhite, 0.1)
		}
		drawPanel(d, bounds, fill, r)
	}
	replaced := false
	for _, w := range b.Nodes {
		box, ok := w.(*gameui.VBox)
		if !ok {
			continue
		}
		if i := slices.Index(box.Children, gameui.Widget(old)); i >= 0 {
			box.Children[i] = sl
			replaced = true
		}
	}
	if !replaced {
		return nil, fmt.Errorf("screen settings: button %s is not in a vbox", id)
	}
	b.Nodes[id] = sl
	for i, w := range b.FocusOrder {
		if w == gameui.Widget(old) {
			b.FocusOrder[i] = sl
		}
	}
	// The menu's up and down steps follow the focus order round, as BuildScreen wires them.
	n := len(b.FocusOrder)
	for i, w := range b.FocusOrder {
		b.Navigator.SetOverrides(w, gameui.NavOverrides{Up: b.FocusOrder[(i-1+n)%n], Down: b.FocusOrder[(i+1)%n]})
	}
	s.sliderKeys = append(s.sliderKeys, sliderKey{sl, nameKey})
	s.nameSlider(sl, nameKey)
	return sl, nil
}

// sliderKey is a volume slider and the key of its name.
type sliderKey struct {
	slider *gameui.Slider
	key    string
}

// nameSlider names a volume slider in the screens' language. The label is laid out at its widest, so the track stays put as the percent changes, and drawn with the percent the slider holds. The slider has no value text of its own, and its track starts after the label (https://github.com/nsgo-dev/nsgo-game/issues/2787).
func (s *screens) nameSlider(sl *gameui.Slider, nameKey string) {
	name := s.t(nameKey)
	s.sliderNames[sl] = name
	sl.Label = s.volumeText(name, fullVolume) + "\u3000"
}

// setLocale puts every screen into another language: the texts the screen files name and the sliders' names now, the HUD's labels at their next fill. The texts the game fills in itself are the caller's to fill again.
func (s *screens) setLocale(locale string) {
	if locale == s.locale {
		return
	}
	s.locale = locale
	for _, b := range s.byName {
		b.ApplyCatalog(s.cat, locale)
	}
	for _, sk := range s.sliderKeys {
		s.nameSlider(sk.slider, sk.key)
	}
	s.nameLanguages()
	s.nameIcons()
	s.shown = hudShown{}
}

// volumeText is a volume slider's label: its name and percent.
func (s *screens) volumeText(name string, percent int) string {
	return s.t("settings.volume", l10n.Param("name", name), l10n.Param("percent", percent))
}

// setClass shows the nodes of a device class on every screen.
func (s *screens) setClass(class gameui.DeviceClass) {
	if s.class == class {
		return
	}
	s.class = class
	for _, b := range s.byName {
		b.SetDeviceClass(class)
	}
	s.buildIDs()
}

// tallMenus are the menus with a stacked layout for a phone held upright, by the name of their screen file; the stacked layout's file adds "_tall" to it.
var tallMenus = [...]string{"pause", "settings", "language", "board", "chapter", "shop"}

// layouts returns both layouts of the menu named name, one of tallMenus: for a landscape view and stacked. The game fills both, so turning the device shows the same menu.
func (s *screens) layouts(name string) [2]*gameui.BuiltScreen {
	return [2]*gameui.BuiltScreen{s.byName[name], s.byName[name+"_tall"]}
}

// shownMenu returns where the layout on show of the menu named name, one of tallMenus, is kept.
func (s *screens) shownMenu(name string) **gameui.BuiltScreen {
	switch name {
	case "pause":
		return &s.pause
	case "settings":
		return &s.settings
	case "language":
		return &s.language
	case "chapter":
		return &s.chapters
	case "shop":
		return &s.shop
	}
	return &s.board
}

// tallMenuBelow is the widest view, in points inside the safe area, that shows the menus' stacked layouts on a phone held upright: the landscape layouts need up to 630 pt, the language menu's, and an upright phone gives far less, as for the offer.
const tallMenuBelow = tallOfferBelow

// pickMenus shows the stacked layouts of tallMenus on a phone held upright, too narrow for their landscape layouts, and the landscape layouts elsewhere, keeping the focus on the node it was on. Tablets and desktops keep the landscape layouts at any shape.
func (g *orbitGame) pickMenus(size core.Size, safe core.Edges) {
	tall := g.class == gameui.DevicePhone && size.Height > size.Width && float32(size.Width-safe.Left-safe.Right) < tallMenuBelow
	for _, name := range tallMenus {
		both := g.ui.layouts(name)
		want := both[0]
		if tall {
			want = both[1]
		}
		shown := g.ui.shownMenu(name)
		old := *shown
		if want == old {
			continue
		}
		*shown = want
		// Both layouts give their nodes the same ids, so the focus moves to the same button or slider.
		focused := old.Navigator.Focused()
		old.Root.ClearFocus()
		want.Root.ClearFocus()
		if focused == nil {
			continue
		}
		for id, w := range old.Nodes {
			if w == focused && want.Nodes[id] != nil {
				want.Navigator.SetFocus(want.Nodes[id])
			}
		}
	}
}

// powerInset is how far in from the safe area's left edge the phone HUD's guide column, with the power line, stands (guide_phone in ui/hud.screen.yaml), and how far the power line keeps from its right edge where it is narrowed.
const powerInset = 8

// tallGuideLine is the height of each of the phone HUD's guide lines, the objective, the countdown and the power, on a phone held upright: the height their 12 pt text and padding take elsewhere, fixed so the leaderboard can stand below the three wherever they show.
const tallGuideLine = 19

// fitHUD fits the phone HUD to a phone held upright, where the top rows on the left and the pause and map buttons on the right share a narrow width, and gives the nodes back the sizes and places their screen file gives them elsewhere. Upright, the area label, the objective line and the countdown end before the buttons' column, shrinking their text to fit as every HUD label does; the power line, below the map button, keeps the safe area's width less powerInset each side, which a small Android phone needs, as gameui's layout check measures its strings with their placeholders, "{recommended}" and the like, while the numbers it shows are far shorter (TestPowerLineFitsAnUprightPhone); and the leaderboard moves from beside the timer, where it has no room, to under the buttons' column below the three guide lines, so it grows down as it opens without meeting them, with the radar opening under it (minimapBounds); and the dash's touch button keeps above the weapon slots (fitDash). On every phone and tablet the top right corner keeps clear of capsule, the menu and close buttons a mini game's host keeps there, where there is one (clearOfCapsule).
func (g *orbitGame) fitHUD(size core.Size, safe core.Edges, capsule core.Bounds) {
	s := g.ui
	power, objective, final, area := label(s.hud, "power_phone"), label(s.hud, "objective_phone"), label(s.hud, "final_phone"), label(s.hud, "area_phone")
	board, guide := s.hudItem("board_phone"), s.hudItem("guide_phone")
	g.tallHUD = g.class == gameui.DevicePhone && size.Height > size.Width
	g.fitDash(size, safe)
	drop, reach := g.clearOfCapsule(size, safe, capsule)
	if !g.tallHUD {
		power.Width, objective.Width, final.Width, area.Width = s.powerWidth, s.guideWidth, s.guideWidth, s.areaWidth
		power.Height, objective.Height, final.Height = 0, 0, 0
		return
	}
	room := float32(size.Width - safe.Left - safe.Right)
	// The buttons' column: the map button, as wide as the pause button over it, with its inset from the safe area's right edge and as much room again before it, or a capsule's width and that inset where a mini game's host keeps one there, as the top rows run beside it.
	buttons := s.hudItem("map_phone")
	column := buttons.FixedWidth + 2*buttons.Offset.X
	if reach > 0 {
		column = max(column, reach+buttons.Offset.X)
	}
	power.Width = min(s.powerWidth, room-2*powerInset)
	objective.Width = min(s.guideWidth, room-guide.Offset.X-column)
	final.Width = objective.Width
	status := s.hudItem("status_phone")
	row := status.Widget.(*gameui.HBox)
	hp := s.hud.Widget("hp_phone").(*gameui.ColorRect)
	area.Width = min(s.areaWidth, room-status.Offset.X-column-hp.Width-row.Spacing)
	power.Height, objective.Height, final.Height = tallGuideLine, tallGuideLine, tallGuideLine
	lines := guide.Widget.(*gameui.VBox)
	board.Offset = gameui.ScreenOffsetDoc{X: buttons.Offset.X, Y: guide.Offset.Y + 3*tallGuideLine + 2*lines.Spacing + buttons.Offset.X}
	if drop > 0 {
		// Below the capsule the column reaches further down, and the leaderboard stays under it.
		board.Offset.Y = max(board.Offset.Y, buttons.Offset.Y+buttons.FixedHeight+buttons.Offset.X)
	}
}

// clearOfCapsule moves the HUD's top right corner clear of the capsule a mini game's host keeps there (core.Env.MenuButton, which miniprogram.MenuButton reads), whose touches never reach the game: the pause and map buttons go below it and the leaderboard beside them to its left. It returns how far the capsule reaches below the safe area's top (drop) and in from its right edge (reach), both 0 where there is none, as on every other target, where the corner stays where the screen file puts it.
func (g *orbitGame) clearOfCapsule(size core.Size, safe core.Edges, m core.Bounds) (drop, reach float32) {
	s := g.ui
	if m.Size.Width > 0 && m.Size.Height > 0 {
		drop = max(0, float32(m.Origin.Y+m.Size.Height-safe.Top))
		reach = max(0, float32(size.Width-safe.Right-m.Origin.X))
	}
	for _, id := range cornerIDs {
		it, base := s.hudItem(id), s.cornerOffsets[id]
		it.Offset = base
		if drop == 0 {
			continue
		}
		if strings.HasPrefix(id, "board_") {
			// The leaderboard keeps its top, beside the timer, and moves left of the capsule with the pause button's inset between them.
			it.Offset.X = max(base.X, reach+s.cornerOffsets["pause"+id[len("board"):]].X)
			continue
		}
		it.Offset.Y = base.Y + drop
	}
	return drop, reach
}

// hudItem returns the HUD's top-level node with id as its screen file anchors it, or nil.
func (s *screens) hudItem(id string) *gameui.AnchoredItem {
	for i := range s.hud.Canvas.Items {
		if s.hud.Canvas.Items[i].ID == id {
			return &s.hud.Canvas.Items[i]
		}
	}
	return nil
}

// hudID returns the id of a HUD node that exists once per device class, such as "timer" or "slot_3".
func (s *screens) hudID(base string) string {
	suffix := "desktop"
	switch s.class {
	case gameui.DevicePhone:
		suffix = "phone"
	case gameui.DeviceTablet:
		suffix = "tablet"
	}
	if i := strings.IndexByte(base, '_'); i >= 0 {
		return base[:i] + "_" + suffix + base[i:]
	}
	return base + "_" + suffix
}

// label returns the label with id on b, or nil.
func label(b *gameui.BuiltScreen, id string) *gameui.Label {
	l, _ := b.Widget(id).(*gameui.Label)
	return l
}

// button returns the button with id on b, or nil.
func button(b *gameui.BuiltScreen, id string) *gameui.Button {
	w, _ := b.Widget(id).(*gameui.Button)
	return w
}

// styleScreen gives a built screen's panels and buttons the gold trim.
func styleScreen(b *gameui.BuiltScreen) {
	for _, w := range b.Nodes {
		switch w := w.(type) {
		case *gameui.VBox:
			if w.DrawBackground != nil {
				w.DrawBackground = trimmedPanel(16)
			}
		case *gameui.HBox:
			if w.DrawBackground != nil {
				w.DrawBackground = trimmedPanel(12)
			}
		case *gameui.Label:
			if w.Background != 0 {
				bg, r := w.Background, w.CornerRadius
				w.DrawBackground = func(d *core.Drawing, bounds core.Bounds) {
					drawPanel(d, bounds, bg, r)
				}
			}
		case *gameui.Button:
			bg, r := w.Background, w.CornerRadius
			w.FrameDrawer = func(d *core.Drawing, bounds core.Bounds, st gameui.WidgetState) {
				fill := bg
				switch {
				case st.Pressed:
					fill = mix(bg, colorNavy, 0.3)
				case st.Hovered:
					fill = mix(bg, colorWhite, 0.14)
				}
				drawPanel(d, bounds, fill, r)
			}
		}
	}
}

// trimmedPanel returns a background drawer of a navy panel with a gold edge.
func trimmedPanel(radius float32) func(*core.Drawing, core.Bounds) {
	return func(d *core.Drawing, b core.Bounds) { drawPanel(d, b, colorNavyPanel, radius) }
}

// drawPanel fills b with fill and traces it with a thin gold line.
func drawPanel(d *core.Drawing, b core.Bounds, fill core.Color, radius float32) {
	x, y, w, h := float32(b.Origin.X), float32(b.Origin.Y), float32(b.Size.Width), float32(b.Size.Height)
	if w <= 0 || h <= 0 {
		return
	}
	r := min(radius, w/2, h/2)
	d.SetFillColor(fill).BeginPath().RoundRect(x, y, w, h, r).Fill()
	d.SetStrokeColor(colorGoldDeep.Faded(0.85)).SetLineWidth(1.25).BeginPath().RoundRect(x+0.75, y+0.75, w-1.5, h-1.5, max(0, r-0.75)).Stroke()
}

// mix returns a blended a fraction t of the way to b.
func mix(a, b core.Color, t float64) core.Color {
	ar, ag, ab, aa := a.Components()
	br, bg, bb, _ := b.Components()
	m := func(x, y float64) float64 { return x + (y-x)*t }
	return core.RGBA(uint32(m(ar, br)*255)<<16|uint32(m(ag, bg)*255)<<8|uint32(m(ab, bb)*255), float32(aa))
}

// drawPauseIcon draws two bars in place of a pause button's label, which stays its accessible name.
func drawPauseIcon(d *core.Drawing, p gameui.TextDrawParams) {
	b := p.Bounds
	cx, cy := float32(b.Origin.X)+float32(b.Size.Width)/2, float32(b.Origin.Y)+float32(b.Size.Height)/2
	s := min(float32(b.Size.Width), float32(b.Size.Height)) * 0.36
	d.SetFillColor(p.Color)
	d.BeginPath().RoundRect(cx-s*0.55, cy-s/2, s*0.36, s, 2).Fill()
	d.BeginPath().RoundRect(cx+s*0.19, cy-s/2, s*0.36, s, 2).Fill()
}

// drawGearIcon draws a gear in place of the settings button's label.
func drawGearIcon(d *core.Drawing, p gameui.TextDrawParams) {
	b := p.Bounds
	cx, cy := float32(b.Origin.X)+float32(b.Size.Width)/2, float32(b.Origin.Y)+float32(b.Size.Height)/2
	r := min(float32(b.Size.Width), float32(b.Size.Height)) * 0.2
	d.SetFillColor(p.Color)
	d.Save()
	d.Translate(cx, cy)
	for i := range 8 {
		d.Save()
		d.Rotate(float32(i) * math.Pi / 4)
		d.FillRect(-r*0.28, -r*1.45, r*0.56, r*0.6)
		d.Restore()
	}
	d.BeginPath().Ellipse(0, 0, r*1.05, r*1.05).Fill()
	d.SetFillColor(colorNavy).BeginPath().Ellipse(0, 0, r*0.45, r*0.45).Fill()
	d.Restore()
}

// syncHUD copies the world's numbers into the HUD's labels.
func (g *orbitGame) syncHUD() {
	r := g.run
	if r == nil {
		return
	}
	s := g.ui
	h, _ := r.view.Player(r.human)
	ticks := h.SurvivalTicks(r.view.Tick())
	setText := func(id, text string) {
		if l := label(s.hud, id); l != nil {
			l.Text = text
		}
	}
	// The labels only change when their values do: the timer once a second, the rest on kills and power.
	rate := int64(r.view.TickRate())
	if !s.shown.valid || ticks/rate != s.shown.ticks/rate {
		setText(s.ids.timer, formatClock(float64(ticks)/float64(rate)))
	}
	if !s.shown.valid || h.Kills != s.shown.kills {
		setText(s.ids.kills, s.t("hud.kills", l10n.Param("kills", h.Kills)))
	}
	if !s.shown.valid || h.Tier != s.shown.tier || g.chapter() != s.shown.chapter {
		setText(s.ids.area, g.areaText(h.Tier))
	}

	// The leaderboard ranks the living students and the hero by their score so far, as the sim's standings do.
	board := g.leaderboard[:0]
	for i := range r.view.PlayerCount() {
		p := r.view.PlayerAt(i)
		if p.Alive || p.ID == r.human {
			board = append(board, p)
		}
	}
	sortBoard(board, r.view)
	g.leaderboard = board
	rank := 0
	for i, p := range board {
		if p.ID == r.human {
			rank = i + 1
		}
	}
	shown := 5
	if s.class == gameui.DevicePhone && !g.boardExpanded {
		shown = 3
	}
	rowText := func(row hudRow) string {
		return s.t("hud.row", l10n.Param("rank", row.rank), l10n.Param("name", row.name), l10n.Param("score", s.num(row.score)))
	}
	for i := range boardRows {
		l := label(s.hud, s.ids.rows[i])
		if l == nil {
			continue
		}
		l.Hidden = i >= shown || i >= len(board)
		if l.Hidden {
			continue
		}
		p := board[i]
		row := hudRow{rank: i + 1, score: r.view.Score(p), name: g.playerName(&p)}
		if !s.shown.valid || row != s.shown.rows[i] {
			l.Text = rowText(row)
			s.shown.rows[i] = row
		}
		l.Color = colorWhite
		if p.ID == r.human {
			l.Color = colorGold
		}
	}
	if l := label(s.hud, s.ids.rowYou); l != nil {
		l.Hidden = rank <= shown
		you := hudRow{rank: rank, score: r.view.Score(h), name: g.playerName(&h)}
		if !l.Hidden && (!s.shown.valid || you != s.shown.you) {
			l.Text = rowText(you)
			s.shown.you = you
		}
	}
	s.shown.valid, s.shown.ticks, s.shown.kills, s.shown.tier, s.shown.chapter = true, ticks, h.Kills, h.Tier, g.chapter()
	g.syncGuidance(h)
	if l := label(s.hud, "hint_desktop"); l != nil {
		l.Hidden = s.class != gameui.DeviceDesktop && s.class != gameui.DeviceUltrawide || !r.firstRun || r.view.Seconds() > hintSeconds
	}
}

// hintSeconds is how long the desktop movement hint shows in the first run.
const hintSeconds = 20

// sortBoard orders players as the standings do (sim.RanksBefore): by their score so far, then knockouts, kills and who joined first.
func sortBoard(b []sim.PlayerState, v sim.View) {
	for i := 1; i < len(b); i++ {
		for j := i; j > 0 && boardBefore(v, &b[j], &b[j-1]); j-- {
			b[j], b[j-1] = b[j-1], b[j]
		}
	}
}

// boardBefore reports whether a ranks above b on the leaderboard.
func boardBefore(v sim.View, a, b *sim.PlayerState) bool {
	return sim.RanksBefore(a, b, v.Score(*a), v.Score(*b))
}

// drawSlots draws the hero's weapons into the HUD's slots: the weapon's picture, a pip per level, on desktop the slot's key, and a glow on a slot that just levelled up.
func (g *orbitGame) drawSlots(d *core.Drawing) {
	r := g.run
	s := g.ui
	h, ok := r.view.Player(r.human)
	if !ok {
		return
	}
	desktop := s.class == gameui.DeviceDesktop || s.class == gameui.DeviceUltrawide
	for i := range sim.MaxWeapons {
		w := s.hud.Widget(s.ids.slots[i])
		if w == nil {
			continue
		}
		b := w.Bounds()
		x, y, sz := float32(b.Origin.X), float32(b.Origin.Y), float32(b.Size.Width)
		if sz <= 0 {
			continue
		}
		owned := i < h.NumWeapons
		edge := colorGoldDeep.Faded(0.45)
		if owned {
			edge = colorGoldDeep
			if h.Weapons[i].Evolved {
				edge = colorGold
			}
		}
		if pulse := g.slotPulse[i] - g.playClock.Seconds(); pulse > 0 {
			k := float32(pulse / slotPulseTime)
			d.Save()
			d.SetComposite(core.CompositeLighter)
			d.SetAlpha(k)
			drawTinted(d, g.art.mote, colorGold, x+sz/2, y+sz/2, sz*2.1, 0)
			d.Restore()
			edge = colorGold
		}
		d.SetStrokeColor(edge).SetLineWidth(1.5).BeginPath().RoundRect(x+0.75, y+0.75, sz-1.5, sz-1.5, 9).Stroke()
		if owned {
			wp := h.Weapons[i]
			icon := sz * 0.62
			first, pip, step := pipRow(sz)
			if pip < minPipRadius {
				// Pips this small do not read: the level shows as a number under the icon instead.
				g.drawWeaponIcon(d, wp, x+sz/2, y+sz*0.38, icon)
				font := core.Font{Size: core.Points(max(11, sz*0.28)), Weight: core.FontWeightBold}
				d.SetTextAlign(core.TextAlignCenter)
				d.SetTextBaseline(core.BaselineMiddle)
				textOutlined(d, s.t("hud.level", l10n.Param("level", wp.Level)), x+sz/2, y+sz-float32(font.Size)/2-pipInset, font, colorGold, colorNavy, 3)
			} else {
				g.drawWeaponIcon(d, wp, x+sz/2, y+sz*0.43, icon)
				py := y + sz - pip - pipInset
				for lv := range sim.MaxLevel {
					c := core.RGBA(0xffffff, 0.22)
					if lv < wp.Level {
						c = colorGold
					}
					d.SetFillColor(c).BeginPath().Ellipse(x+first+float32(lv)*step, py, pip, pip).Fill()
				}
			}
		}
		if desktop {
			kx, ky := x+3, y+3
			d.SetFillColor(core.RGBA(0x0b1226, 0.9)).BeginPath().RoundRect(kx, ky, 15, 15, 4).Fill()
			d.SetStrokeColor(colorGoldDeep).SetLineWidth(1).Stroke()
			d.SetTextAlign(core.TextAlignCenter)
			d.SetTextBaseline(core.BaselineMiddle)
			d.SetFillColor(colorWhite).FillText(slotKeys[i], kx+7.5, ky+8, core.Font{Size: 10, Weight: core.FontWeightBold})
		}
	}
}

// pipInset is the least space, in points, between a slot's level pips and its frame.
const pipInset = 4

// minPipRadius is the smallest level pip that reads, in points; a slot whose pips would be smaller, as a phone's are, shows the level as a number.
const minPipRadius = 2

// pipRow lays a row of sim.MaxLevel level pips across the bottom of a slot sz points wide, inside its frame: the first pip's centre from the slot's left edge, the pips' radius and the distance from one pip's centre to the next.
func pipRow(sz float32) (first, radius, step float32) {
	const gapRatio = 0.5 // the gap between two pips, as a share of a pip's radius
	n := float32(sim.MaxLevel)
	radius = min(sz/18, (sz-2*pipInset)/(2*n+(n-1)*gapRatio))
	step = radius * (2 + gapRatio)
	first = (sz - (n-1)*step) / 2
	return first, radius, step
}

// slotPulseTime is how long a slot glows after its weapon levels up, in seconds.
const slotPulseTime = 0.6

// slotAt returns the HUD weapon slot under pos, or -1.
func (g *orbitGame) slotAt(pos core.Point) int {
	for i := range sim.MaxWeapons {
		if w := g.ui.hud.Widget(g.ui.ids.slots[i]); w != nil && w.Bounds().Size.Width > 0 && w.Bounds().Contains(pos) {
			return i
		}
	}
	return -1
}

// drawTooltip draws a weapon's stats over its slot for a moment after its slot was tapped, its key pressed or a shoulder button stepped to it, and on a desktop while the mouse is over it.
func (g *orbitGame) drawTooltip(d *core.Drawing, safe core.Edges) {
	s := g.ui
	r := g.run
	h, ok := r.view.Player(r.human)
	if !ok {
		return
	}
	slot := -1
	if g.playClock.Seconds() < g.tooltipUntil {
		slot = g.tooltipSlot
	}
	if g.mouse.inside && (s.class == gameui.DeviceDesktop || s.class == gameui.DeviceUltrawide) {
		if i := g.slotAt(g.mouse.pos); i >= 0 {
			slot = i
		}
	}
	if slot < 0 || slot >= h.NumWeapons {
		return
	}
	wp := h.Weapons[slot]
	wd := &g.data.Weapons[wp.Kind]
	lv := &wd.Levels[wp.Level-1]
	whole := func(v float64) string { return s.num(int(math.Round(v))) }
	lines := []string{
		s.t("tip.name", l10n.Param("weapon", s.weaponName(g.data, wp.Kind)), l10n.Param("level", wp.Level)),
		s.t("tip.damage", l10n.Param("damage", whole(lv.Damage)), l10n.Param("count", lv.Count)),
	}
	if wp.Kind == sim.WeaponZap {
		lines = append(lines, s.t("tip.zap", l10n.Param("damage", whole(lv.ZapDamage)), l10n.Param("range", whole(lv.ZapRange))))
	} else {
		lines = append(lines, s.t("tip.orbit", l10n.Param("radius", whole(lv.Radius)), l10n.Param("knockback", whole(lv.Knockback))))
	}
	b := s.hud.Widget(s.ids.slots[slot]).Bounds()
	font := core.Font{Size: 13, Weight: core.FontWeightSemibold}
	var tw float32
	for _, l := range lines {
		tw = max(tw, d.MeasureText(l, font))
	}
	w, hgt := tw+24, float32(len(lines))*19+14
	x := float32(b.Origin.X) + float32(b.Size.Width)/2 - w/2
	x = min(max(x, float32(safe.Left)+8), float32(g.size.Width-safe.Right)-w-8)
	y := float32(b.Origin.Y) - hgt - 10
	drawPanel(d, core.Bounds{Origin: core.Point{X: core.Points(x), Y: core.Points(y)}, Size: core.Size{Width: core.Points(w), Height: core.Points(hgt)}}, colorNavyPanel, 10)
	d.SetTextAlign(core.TextAlignStart)
	d.SetTextBaseline(core.BaselineMiddle)
	for i, l := range lines {
		c := colorWhite
		if i == 0 {
			c = colorGold
		}
		d.SetFillColor(c).FillText(l, x+12, y+7+float32(i)*19+9.5, font)
	}
}

// screenNodes names every visible button and text of b as a canvas node, so screen readers and tests find them, in reading order: top to bottom, then left to right.
func (s *screens) screenNodes(d *core.Drawing, b *gameui.BuiltScreen) {
	start := len(d.Nodes)
	for id, w := range b.Nodes {
		var node core.CanvasNode
		switch w := w.(type) {
		case *gameui.Button:
			if w.Hidden {
				continue
			}
			node = core.CanvasNode{Role: core.RoleButton, Label: w.Text, Disabled: w.Disabled}
		case *gameui.Label:
			if w.Hidden || strings.TrimSpace(w.Text) == "" {
				continue
			}
			node = core.CanvasNode{Role: core.RoleText, Label: w.Text}
		case *gameui.Slider:
			name, ok := s.sliderNames[w]
			if w.Hidden || !ok {
				continue
			}
			percent := int(math.Round(float64(w.Value)))
			node = core.CanvasNode{Role: core.RoleAdjustable, Label: name, Value: w.Value, Min: w.Min, Max: w.Max, Step: w.Step, ValueText: fmt.Sprintf("%d%%", percent)}
		default:
			continue
		}
		node.ID, node.TestID, node.Bounds = id, id, w.Bounds()
		if node.Bounds.Size.Width <= 0 {
			continue
		}
		d.Node(node)
	}
	added := d.Nodes[start:]
	slices.SortFunc(added, func(a, b core.CanvasNode) int {
		if c := cmp.Compare(a.Bounds.Origin.Y, b.Bounds.Origin.Y); c != 0 {
			return c
		}
		return cmp.Compare(a.Bounds.Origin.X, b.Bounds.Origin.X)
	})
}

// boardToggle is the canvas node of the phone leaderboard, which a tap opens and closes.
const boardToggle = "board-toggle"

// hudNodes names what the HUD draws itself for screen readers: the hero's health, the magnet's time left, the boosts and passive items, the weapons in their slots, and on a phone the leaderboard's toggle.
func (g *orbitGame) hudNodes(d *core.Drawing, h sim.PlayerState) {
	s := g.ui
	if w := s.hud.Widget(s.ids.hp); w != nil && w.Bounds().Size.Width > 0 {
		d.Node(core.CanvasNode{ID: "hp", TestID: "hp", Bounds: w.Bounds(), Role: core.RoleProgressBar,
			Label: s.t("hud.hp", l10n.Param("hp", hpPoints(h.HP)), l10n.Param("max", hpPoints(h.MaxHP))),
			Value: float32(h.HP), Min: 0, Max: float32(h.MaxHP)})
	}
	if b, ok := g.runBarBounds(); ok {
		total := float64(g.run.world.RunTicks()) / float64(g.data.World.TickRate)
		now := g.run.view.Seconds()
		d.Node(core.CanvasNode{ID: "run", TestID: "run", Bounds: b, Role: core.RoleProgressBar,
			Label: s.t("hud.run", l10n.Param("time", formatClock(min(now, total))), l10n.Param("total", formatClock(total))),
			Value: float32(min(now, total)), Min: 0, Max: float32(total)})
	}
	if b, ok := g.magnetBounds(h); ok {
		d.Node(core.CanvasNode{ID: "magnet", TestID: "magnet", Bounds: b, Role: core.RoleText,
			Label: s.plural("hud.magnet", int(math.Ceil(float64(h.MagnetTicks)/float64(g.data.World.TickRate))))})
	}
	for _, c := range g.boostChips(h) {
		id := "boost-"
		if b, ok := c.pickup.Boost(); ok {
			id += b.String()
		} else if p, ok := c.pickup.Passive(); ok {
			id = "passive-" + p.String()
		}
		label, _ := g.stackText(c.pickup, c.stacks)
		d.Node(core.CanvasNode{ID: id, TestID: id, Bounds: c.bounds, Role: core.RoleText, Label: label})
	}
	for i, wp := range h.WeaponList() {
		w := s.hud.Widget(s.ids.slots[i])
		if w == nil || w.Bounds().Size.Width <= 0 {
			continue
		}
		d.Node(core.CanvasNode{ID: s.ids.slots[i], TestID: s.ids.slots[i], Bounds: w.Bounds(), Role: core.RoleButton,
			Label: s.t("hud.weapon", l10n.Param("weapon", s.weaponName(g.data, wp.Kind)), l10n.Param("level", wp.Level))})
	}
	if s.class == gameui.DevicePhone {
		if w := s.hud.Widget(s.ids.board); w != nil && w.Bounds().Size.Width > 0 {
			label, expanded := s.t("hud.board.expand"), core.ExpandedFalse
			if g.boardExpanded {
				label, expanded = s.t("hud.board.collapse"), core.ExpandedTrue
			}
			d.Node(core.CanvasNode{ID: boardToggle, TestID: boardToggle, Bounds: w.Bounds(), Role: core.RoleButton, Label: label, Expanded: expanded})
		}
	}
}

// hpPoints is health as the HUD counts it: whole points, rounded up, so a hero with any health left never reads 0.
func hpPoints(hp float64) int { return int(math.Ceil(max(hp, 0))) }

// lowHP is the share of their health below which the hero is in danger: the HUD bar turns crimson and the screen's edges pulse.
const lowHP = 0.3

// drawHPBar draws the hero's health into the HUD's health bar: a fill green, gold below half and crimson in danger, a pale chip of the health just lost draining behind it, and the points over it.
func (g *orbitGame) drawHPBar(d *core.Drawing, h sim.PlayerState) {
	w := g.ui.hud.Widget(g.ui.ids.hp)
	if w == nil || h.MaxHP <= 0 {
		return
	}
	b := w.Bounds()
	x, y, bw, bh := float32(b.Origin.X), float32(b.Origin.Y), float32(b.Size.Width), float32(b.Size.Height)
	if bw <= 0 || bh <= 0 {
		return
	}
	frac := float32(min(max(h.HP/h.MaxHP, 0), 1))
	chip := float32(min(max(g.hpChip/h.MaxHP, 0), 1))
	const inset = 3
	ix, iy, iw, ih := x+inset, y+inset, bw-2*inset, bh-2*inset
	r := ih / 2
	fillBar := func(c core.Color, k float32) {
		if k <= 0 {
			return
		}
		fw := iw * k
		d.SetFillColor(c).BeginPath().RoundRect(ix, iy, fw, ih, min(r, fw/2)).Fill()
	}
	fillBar(core.RGBA(0xffffff, 0.55), chip)
	c := colorHeal
	switch {
	case frac < lowHP:
		c = colorDanger
	case frac < 0.5:
		c = colorGold
	}
	fillBar(c, frac)
	d.SetStrokeColor(colorGoldDeep).SetLineWidth(1.25).BeginPath().RoundRect(x+0.75, y+0.75, bw-1.5, bh-1.5, bh/2-0.75).Stroke()
	font := core.Font{Size: core.Points(bh * 0.62), Weight: core.FontWeightBold}
	d.SetTextAlign(core.TextAlignCenter)
	d.SetTextBaseline(core.BaselineMiddle)
	textOutlined(d, fmt.Sprintf("%d / %d", hpPoints(h.HP), hpPoints(h.MaxHP)), x+bw/2, y+bh/2+0.5, font, colorWhite, colorNavy, 3)
}

// colorDanger is the hero's health bar and the screen's edges while their health is low.
var colorDanger = core.RGB(0xff3d5e)

// magnetBounds returns where the magnet's countdown sits on the HUD, just left of the weapon slots, while the hero's magnet pulls.
func (g *orbitGame) magnetBounds(h sim.PlayerState) (core.Bounds, bool) {
	if h.MagnetTicks <= 0 || !h.Alive {
		return core.Bounds{}, false
	}
	row := g.ui.hud.Widget(g.ui.hudID("slots"))
	first := g.ui.hud.Widget(g.ui.ids.slots[0])
	if row == nil || first == nil || first.Bounds().Size.Width <= 0 {
		return core.Bounds{}, false
	}
	rb, sz := row.Bounds(), first.Bounds().Size.Height
	return core.Bounds{Origin: core.Point{X: rb.Origin.X - sz - 10, Y: first.Bounds().Origin.Y}, Size: core.Size{Width: sz, Height: sz}}, true
}

// boostChips returns where each boost and passive item the hero holds sits on the HUD: the boosts in a row of chips just above the weapon slots, aligned to their right edge, in boost order, and the passive items in a row of their own above them (or in the first row while the hero has no boost); a row that would meet the dash's touch button ends left of it.
func (g *orbitGame) boostChips(h sim.PlayerState) []boostChip {
	if !h.Alive {
		return nil
	}
	row := g.ui.hud.Widget(g.ui.hudID("slots"))
	first := g.ui.hud.Widget(g.ui.ids.slots[0])
	if row == nil || first == nil || first.Bounds().Size.Width <= 0 {
		return nil
	}
	rb := row.Bounds()
	sz := first.Bounds().Size.Height * 0.5
	var boosts, passives []boostChip
	for b := sim.BoostKind(0); b < sim.NumBoostKinds; b++ {
		if h.Boosts[b] > 0 {
			boosts = append(boosts, boostChip{pickup: sim.PickupMight + sim.PickupKind(b), stacks: h.Boosts[b], most: g.data.Pickups.Boosts.Boost(b).Max})
		}
	}
	for p := sim.PassiveKind(0); p < sim.NumPassiveKinds; p++ {
		if h.Passives[p] > 0 {
			passives = append(passives, boostChip{pickup: sim.PickupVigor + sim.PickupKind(p), stacks: h.Passives[p], most: g.data.Pickups.Passives.Passive(p).Max})
		}
	}
	const width, gap = 2.3, 6
	dash, hasDash := g.dashDialAt(h)
	db := dash.bounds()
	y := rb.Origin.Y - sz - 8
	for _, chips := range [][]boostChip{boosts, passives} {
		if len(chips) == 0 {
			continue
		}
		x := rb.Origin.X + rb.Size.Width
		// A row that would run into the dash's touch button (on a phone it sits over the right end of the slots) ends left of it instead.
		if w := core.Points(len(chips))*(sz*width+gap) - gap; hasDash && y < db.Origin.Y+db.Size.Height && db.Origin.Y < y+sz && x-w < db.Origin.X+db.Size.Width && db.Origin.X < x {
			x = db.Origin.X - gap
		}
		for i := len(chips) - 1; i >= 0; i-- {
			x -= sz * width
			chips[i].bounds = core.Bounds{Origin: core.Point{X: x, Y: y}, Size: core.Size{Width: sz * width, Height: sz}}
			x -= gap
		}
		y -= sz + gap
	}
	return append(boosts, passives...)
}

// boostChip is one boost or passive item on the HUD: the pickup that gives it, its stacks and most stacks, in bounds.
type boostChip struct {
	pickup       sim.PickupKind
	stacks, most int
	bounds       core.Bounds
}

// drawBoosts draws the hero's boosts and passive items above the weapon slots: each pickup's icon on a navy pill with its stacks ("x3"), gold once at its most.
func (g *orbitGame) drawBoosts(d *core.Drawing, h sim.PlayerState) {
	for _, c := range g.boostChips(h) {
		b := c.bounds
		x, y, w, ht := float32(b.Origin.X), float32(b.Origin.Y), float32(b.Size.Width), float32(b.Size.Height)
		d.SetFillColor(colorNavyPanel).BeginPath().RoundRect(x, y, w, ht, ht/2).Fill()
		d.SetStrokeColor(pickupGlow[c.pickup]).SetLineWidth(1.25).BeginPath().RoundRect(x+0.6, y+0.6, w-1.2, ht-1.2, ht/2-0.6).Stroke()
		img := g.art.pickups[c.pickup]
		icon := ht * 0.86
		drawImage(d, img, x+ht/2+1, y+ht/2, icon*img.w/img.h, 0, false)
		color := colorWhite
		if c.stacks >= c.most {
			color = colorGold
		}
		d.SetTextAlign(core.TextAlignCenter)
		d.SetTextBaseline(core.BaselineMiddle)
		textOutlined(d, fmt.Sprintf("x%d", c.stacks), x+ht+(w-ht)/2-1, y+ht/2+0.5, core.Font{Size: core.Points(ht * 0.62), Weight: core.FontWeightBold}, color, colorNavy, 3)
	}
}

// drawMagnet draws the magnet's countdown: the charm in a ring that empties as its time runs out.
func (g *orbitGame) drawMagnet(d *core.Drawing, h sim.PlayerState) {
	b, ok := g.magnetBounds(h)
	if !ok {
		return
	}
	total := max(1, math.Round(g.data.Player.MagnetSeconds*float64(g.data.World.TickRate)))
	left := float32(min(float64(h.MagnetTicks)/total, 1))
	sz := float32(b.Size.Width)
	cx, cy := float32(b.Origin.X)+sz/2, float32(b.Origin.Y)+sz/2
	rad := sz / 2
	d.SetFillColor(colorNavyPanel).BeginPath().Ellipse(cx, cy, rad, rad).Fill()
	img := g.art.pickups[sim.PickupMagnet]
	icon := sz * 0.56
	drawImage(d, img, cx, cy, icon*img.w/img.h, 0, false)
	ring := rad - 2.5
	d.SetLineWidth(3.5).SetLineCap(core.CapRound)
	d.SetStrokeColor(core.RGBA(0xffffff, 0.18)).BeginPath().Ellipse(cx, cy, ring, ring).Stroke()
	start := float32(-math.Pi / 2)
	d.SetStrokeColor(colorCyan).BeginPath().Arc(cx, cy, ring, start, start+left*2*math.Pi, false).Stroke()
	d.SetLineCap(core.CapButt)
}
