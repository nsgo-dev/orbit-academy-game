package view

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/gameui"
	"github.com/nsgo-dev/nsgo-game/pkg/l10n"
	"github.com/nsgo-dev/nsgo-game/pkg/save"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// failingBackend is a save backend whose writes fail while fail is set, keeping what it last wrote.
type failingBackend struct {
	fail  bool
	slots map[string][]byte
}

func (b *failingBackend) Read(slot string) ([]byte, error) {
	if v, ok := b.slots[slot]; ok {
		return v, nil
	}
	return nil, save.ErrNotFound
}
func (b *failingBackend) ReadBackup(string) ([]byte, error) { return nil, save.ErrNotFound }
func (b *failingBackend) Write(slot string, data []byte) error {
	if b.fail {
		return errors.New("disk full")
	}
	if b.slots == nil {
		b.slots = map[string][]byte{}
	}
	b.slots[slot] = slices.Clone(data)
	return nil
}
func (b *failingBackend) Delete(slot string) error { delete(b.slots, slot); return nil }
func (b *failingBackend) Exists(slot string) bool  { _, ok := b.slots[slot]; return ok }
func (b *failingBackend) Slots() ([]string, error) {
	return slices.Sorted(maps.Keys(b.slots)), nil
}

func testStore(d *sim.Data) (*profileStore, *failingBackend) {
	b := &failingBackend{}
	return &profileStore{backend: b, data: d, store: save.NewStore(b, save.WithVersion(profileVersion))}, b
}

// TestPurchaseRules checks the shop's and the loadout menu's purchases: each rank costs what the data says, in order, and the last cannot be bought again; a character costs its unlock and is owned once; a purchase the player cannot afford, one in a read-only session and one whose save fails change nothing, the last put back as it was.
func TestPurchaseRules(t *testing.T) {
	d := sim.DefaultData()
	s, b := testStore(d)
	p := profile{Starlight: 2000}
	u := d.Meta.Upgrades[0]
	spent := 0
	for i, cost := range u.Costs {
		if err := s.buyUpgrade(&p, u.ID); err != nil {
			t.Fatalf("rank %d: %v", i+1, err)
		}
		spent += cost
		if p.rank(u.ID) != i+1 || p.Starlight != 2000-spent {
			t.Fatalf("rank %d: rank %d, %d starlight left, want %d", i+1, p.rank(u.ID), p.Starlight, 2000-spent)
		}
	}
	if err := s.buyUpgrade(&p, u.ID); !errors.Is(err, errMaxed) || p.Starlight != 2000-spent {
		t.Errorf("a rank past the last: %v, %d starlight left", err, p.Starlight)
	}
	if saved, err := s.load(); err != nil || saved.rank(u.ID) != u.Ranks() || saved.Starlight != p.Starlight {
		t.Errorf("the purchase saved %+v (%v)", saved, err)
	}

	c := d.Characters[1]
	if err := s.unlockHero(&p, c.Skin); err != nil || !p.owns(d, c.Skin) || p.Starlight != 2000-spent-c.Cost {
		t.Fatalf("unlocking %s: %v, owned %v, %d left", c.Skin, err, p.owns(d, c.Skin), p.Starlight)
	}
	if err := s.unlockHero(&p, c.Skin); !errors.Is(err, errMaxed) {
		t.Errorf("unlocking %s again: %v", c.Skin, err)
	}
	if err := s.unlockHero(&p, d.Characters[0].Skin); !errors.Is(err, errMaxed) {
		t.Errorf("unlocking the first character, always open: %v", err)
	}

	poor := profile{Starlight: u.Costs[0] - 1}
	if err := s.buyUpgrade(&poor, u.ID); !errors.Is(err, errNotEnough) || poor.Starlight != u.Costs[0]-1 || poor.rank(u.ID) != 0 {
		t.Errorf("buying without the starlight: %v, %+v", err, poor)
	}

	b.fail = true
	before := profile{Starlight: 500, Upgrades: map[string]int{u.ID: 1}, Heroes: []string{c.Skin}}
	q := before
	q.Upgrades, q.Heroes = maps.Clone(before.Upgrades), slices.Clone(before.Heroes)
	if err := s.buyUpgrade(&q, u.ID); err == nil || q.Starlight != 500 || !maps.Equal(q.Upgrades, before.Upgrades) {
		t.Errorf("a purchase whose save failed: %v, %+v", err, q)
	}
	if err := s.unlockHero(&q, d.Characters[2].Skin); err == nil || q.Starlight != 500 || !slices.Equal(q.Heroes, before.Heroes) {
		t.Errorf("an unlock whose save failed: %v, %+v", err, q)
	}

	b.fail = false
	s.readOnly = true
	if err := s.buyUpgrade(&q, u.ID); !errors.Is(err, errProfileReadOnly) || q.Starlight != 500 || q.rank(u.ID) != 1 {
		t.Errorf("a purchase in a read-only session: %v, %+v", err, q)
	}
}

// TestProfileMigratesFromVersion5 loads a version 5 profile: it carries over and thanks the player with three starlight for every run started, at most 150, to spend at once; the next save writes version 6, which loads again as it was.
func TestProfileMigratesFromVersion5(t *testing.T) {
	for _, c := range []struct {
		runs, want int
	}{{0, 0}, {9, 27}, {50, 150}, {400, 150}} {
		v5 := `{"version":5,"data":{"music":40,"sound":70,"runs":` + itoa(c.runs) + `,"hints":5,"chapter":"forest","cleared":{"courtyard":0},"best":[{"ticks":36000,"kills":900,"tier":3,"weapon":"star","level":8,"cleared":true,"score":36000,"chapter":"courtyard"}]}}`
		app, g := startGame(t, desktopDev, nsgotest.Storage(map[string]string{profileKey: v5}))
		if g.store.readOnly {
			t.Fatal("a version 5 profile made the store read-only")
		}
		p := g.prof
		if p.Starlight != c.want || p.Lifetime != c.want {
			t.Errorf("%d runs: %d starlight (%d lifetime), want %d", c.runs, p.Starlight, p.Lifetime, c.want)
		}
		if p.Music != 40 || p.Runs != c.runs || p.Chapter != "forest" || !p.cleared("courtyard") || len(p.Best) != 1 || p.Hero != "" || len(p.Upgrades) != 0 {
			t.Fatalf("%d runs: the profile did not carry over: %+v", c.runs, p)
		}
		if got := button(g.ui.title, "title_shop").Text; !strings.Contains(got, g.ui.num(c.want)) {
			t.Errorf("%d runs: the title's shop button reads %q", c.runs, got)
		}
		tap(t, app, g.ui.title, "title_settings")
		tap(t, app, g.ui.settings, "motion")
		tap(t, app, g.ui.settings, "settings_back")
		saved := keep(app)[profileKey]
		if !strings.Contains(saved, `"version":6`) {
			t.Fatalf("the next save wrote %s", saved)
		}
		_, g2 := startGame(t, desktopDev, nsgotest.Storage(keep(app)))
		if g2.prof.Starlight != c.want {
			t.Errorf("%d runs: the saved profile loads with %d starlight", c.runs, g2.prof.Starlight)
		}
	}
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// TestProfileMetaIsClamped loads a profile with meta progression the game does not have: starlight below zero, an unknown upgrade, a rank past the last, an unknown character, the first listed, one twice, a pick not owned and an unknown second weapon. Each is dropped or held to what there is.
func TestProfileMetaIsClamped(t *testing.T) {
	d := sim.DefaultData()
	u := d.Meta.Upgrades[0]
	raw := `{"version":6,"data":{"runs":3,"starlight":-5,"lifetime":-1,"upgrades":{"` + u.ID + `":99,"nope":2},"heroes":["` + d.Characters[0].Skin + `","ghost","` + d.Characters[1].Skin + `","` + d.Characters[1].Skin + `"],"hero":"` + d.Characters[2].Skin + `","extra":"sword"}}`
	_, g := startGame(t, desktopDev, nsgotest.Storage(map[string]string{profileKey: raw}))
	p := g.prof
	if p.Starlight != 0 || p.Lifetime != 0 {
		t.Errorf("starlight %d, lifetime %d", p.Starlight, p.Lifetime)
	}
	if !maps.Equal(p.Upgrades, map[string]int{u.ID: u.Ranks()}) {
		t.Errorf("upgrades %v", p.Upgrades)
	}
	if !slices.Equal(p.Heroes, []string{d.Characters[1].Skin}) || p.Hero != "" || p.Extra != "" {
		t.Errorf("heroes %v, hero %q, extra %q", p.Heroes, p.Hero, p.Extra)
	}
}

// TestCharactersHaveTheirArt checks that every character has a walking atlas and a portrait the loadout menu and the result show, and that the loadout menu has a button for each and a chip for each weapon.
func TestCharactersHaveTheirArt(t *testing.T) {
	_, g := startGame(t, desktopDev)
	for _, c := range g.data.Characters {
		if _, ok := g.art.chars[c.Skin]; !ok {
			t.Errorf("%s has no atlas", c.Skin)
		}
		if _, ok := g.art.portraits[c.Skin]; !ok {
			t.Errorf("%s has no portrait", c.Skin)
		}
		for _, m := range g.ui.chapterMenus() {
			if button(m, heroButtonID(c.Skin)) == nil {
				t.Errorf("the loadout menu has no button for %s", c.Skin)
			}
		}
	}
	for k := range sim.NumWeaponKinds {
		for _, m := range g.ui.chapterMenus() {
			if button(m, extraButtonID(k)) == nil {
				t.Errorf("the loadout menu has no chip for %s", k)
			}
		}
	}
	for _, u := range g.data.Meta.Upgrades {
		for _, m := range g.ui.shopMenus() {
			if button(m, shopButtonID(u.ID)) == nil || label(m, shopInfoID(u.ID)) == nil {
				t.Errorf("the shop has no row for %s", u.ID)
			}
		}
	}
}

// TestShopAndLoadoutPlay buys in the shop from the title and unlocks a character on the loadout menu through the dialog, then plays a run as it with its weapon and the upgrades bought: the run ends with starlight on the result card, added to the profile and saved.
func TestShopAndLoadoutPlay(t *testing.T) {
	d := sim.DefaultData()
	c := d.Characters[1]
	raw := `{"version":6,"data":{"runs":3,"starlight":400}}`
	app, g := startGame(t, desktopDev, nsgotest.Storage(map[string]string{profileKey: raw}))
	app.Advance(700 * time.Millisecond)
	tap(t, app, g.ui.title, "title_shop")
	if !g.shopOpen {
		t.Fatal("the shop button does not open the shop")
	}
	u := d.Meta.Upgrades[0]
	tap(t, app, g.ui.shop, shopButtonID(u.ID))
	if g.prof.rank(u.ID) != 1 || g.prof.Starlight != 400-u.Costs[0] {
		t.Fatalf("the buy button bought rank %d, %d starlight left", g.prof.rank(u.ID), g.prof.Starlight)
	}
	// Back leaves the shop for the title.
	g.back(g.activeMenu())
	if g.shopOpen || g.activeMenu() != g.ui.title {
		t.Fatal("back does not leave the shop")
	}
	tap(t, app, g.ui.title, "start")
	if !g.chapterOpen {
		t.Fatal("start does not open the loadout menu")
	}
	tap(t, app, g.ui.chapters, heroButtonID(c.Skin))
	if !g.confirmOpen || g.unlockAsk != c.Skin || g.activeMenu() != g.ui.confirm {
		t.Fatal("a locked character does not ask to unlock it")
	}
	tap(t, app, g.ui.confirm, "confirm_quit")
	if g.confirmOpen || !g.prof.owns(d, c.Skin) || g.prof.loadout(d).Hero != c.Skin {
		t.Fatalf("the unlock did not unlock and pick %s: %+v", c.Skin, g.prof)
	}
	starlight := g.prof.Starlight
	g.autoOffers = true
	tap(t, app, g.ui.chapters, "chapter_go")
	app.Advance(2 * time.Second)
	if g.screen != screenPlay {
		t.Fatal("the run did not start")
	}
	h, _ := g.run.view.Player(g.run.human)
	sig, _ := d.Signature(c.Skin)
	if h.Skin != c.Skin || h.WeaponList()[0].Kind != sig || h.Meta.MaxHP != u.Step {
		t.Fatalf("the hero plays %s with %v and %+v", h.Skin, h.WeaponList(), h.Meta)
	}
	// Starlight comes for every 30 s survived.
	app.Advance(35 * time.Second)
	playToTheEnd(t, app, g, overwhelm(g))
	if g.run.starlight <= 0 || g.prof.Starlight != starlight+g.run.starlight || g.prof.Lifetime != g.run.starlight {
		t.Fatalf("the run earned %d, the profile holds %d (lifetime %d), had %d", g.run.starlight, g.prof.Starlight, g.prof.Lifetime, starlight)
	}
	if l := label(g.ui.result, "result_starlight"); l.Hidden || !strings.Contains(l.Text, g.ui.num(g.run.starlight)) {
		t.Errorf("the result card reads %q (hidden %v)", l.Text, l.Hidden)
	}
	if g.run.result.Hero != c.Skin {
		t.Errorf("the run is recorded as played by %q", g.run.result.Hero)
	}
	_, g2 := startGame(t, desktopDev, nsgotest.Storage(keep(app)))
	if g2.prof.Starlight != g.prof.Starlight || !g2.prof.owns(d, c.Skin) {
		t.Errorf("the saved profile loads with %d starlight, %v", g2.prof.Starlight, g2.prof.Heroes)
	}
}

// TestShopTextStaysReadable draws every upgrade's row at every rank, at the size of the shop's rows side by side and of the stacked shop's rows with the line under them, in every language, and checks that no text of it is set under 9 points or runs out of its box: the head start's description shows the part for the next rank, and a description too long for one line takes two. The drawing has no text engine, so it measures text as nsgo's approximation does, the same on every host.
func TestShopTextStaysReadable(t *testing.T) {
	app, g := startGame(t, phone)
	wide := []core.Bounds{{Size: core.Size{Width: 404, Height: 42}}}
	tall := []core.Bounds{{Size: core.Size{Width: 166, Height: 44}}, {Origin: core.Point{Y: 44}, Size: core.Size{Width: 300, Height: 26}}}
	app.Post(func() {
		for _, l := range languages {
			g.chooseLanguage(l.tag)
			for i := range g.data.Meta.Upgrades {
				u := &g.data.Meta.Upgrades[i]
				for rank := range u.Ranks() + 1 {
					g.prof.Upgrades = map[string]int{u.ID: rank}
					for _, boxes := range [][]core.Bounds{wide, tall} {
						for k, b := range boxes {
							d := &core.Drawing{}
							switch {
							case len(boxes) == 1:
								g.drawUpgrade(d, b, u, true)
							case k == 0:
								g.drawUpgrade(d, b, u, false)
							default:
								g.drawUpgradeDesc(d, b, u)
							}
							for i := range d.Ops {
								op := &d.Ops[i]
								if op.Kind != core.DrawFillText {
									continue
								}
								if d.OpFont(op).Size < 9 {
									t.Errorf("%s, %v box of %s at rank %d: %q is set at %.1f points", l.tag, b.Size, u.ID, rank, d.OpText(op), float32(d.OpFont(op).Size))
								}
								if w := d.MeasureText(d.OpText(op), d.OpFont(op)); op.X+w > float32(b.Size.Width) {
									t.Errorf("%s, %v box of %s at rank %d: %q runs to %.0f, out of the box", l.tag, b.Size, u.ID, rank, d.OpText(op), op.X+w)
								}
							}
						}
					}
				}
			}
		}
	})
	app.Settle()
}

// TestLoadoutTraitStaysReadable sets the stacked loadout menu's line under the characters, each character's name, trait and weapon, in every language, and checks that it takes at most three lines and is set at 9 points or more.
func TestLoadoutTraitStaysReadable(t *testing.T) {
	app, g := startGame(t, upright)
	app.Post(func() {
		m := g.ui.chapterMenus()[1]
		l := label(m, "loadout_trait")
		size := core.Size{Width: core.Points(l.Width), Height: core.Points(l.Height)}
		for _, lang := range languages {
			g.chooseLanguage(lang.tag)
			for _, c := range g.data.Characters {
				g.prof.Heroes, g.prof.Hero = []string{c.Skin}, c.Skin
				g.fillLoadout(m)
				d := &core.Drawing{}
				l.TextDrawer(d, gameui.TextDrawParams{Bounds: core.Bounds{Size: size}, Text: l.Text, Font: l.Font, Color: l.Color, Align: l.TextAlign})
				n := 0
				for i := range d.Ops {
					op := &d.Ops[i]
					if op.Kind != core.DrawFillText {
						continue
					}
					n++
					if d.OpFont(op).Size < 9 {
						t.Errorf("%s, %s: %q is set at %.1f points", lang.tag, c.Skin, d.OpText(op), float32(d.OpFont(op).Size))
					}
				}
				if n == 0 || n > 3 {
					t.Errorf("%s, %s: %q takes %d lines", lang.tag, c.Skin, l.Text, n)
				}
			}
		}
	})
	app.Settle()
}

// TestShopForScreenReaders opens the shop with starlight for the first rank of Vitality alone: its buy button is named with the upgrade and enabled, a dearer one is announced disabled, and activating that one from a screen reader buys nothing.
func TestShopForScreenReaders(t *testing.T) {
	d := sim.DefaultData()
	cheap, dear := d.Meta.Upgrades[0], d.Meta.Upgrades[1]
	raw := fmt.Sprintf(`{"version":6,"data":{"runs":3,"starlight":%d}}`, cheap.Costs[0])
	app, g := startGame(t, desktopDev, nsgotest.Storage(map[string]string{profileKey: raw}))
	app.Advance(700 * time.Millisecond)
	tap(t, app, g.ui.title, "title_shop")
	app.Advance(stepTime)
	nodes := canvasNodes(t, app)
	for _, c := range []struct {
		u        sim.UpgradeData
		disabled bool
	}{{cheap, false}, {dear, true}} {
		n := nodeByID(nodes, shopButtonID(c.u.ID))
		if n == nil || n.Role != core.RoleButton || !strings.Contains(n.Label, g.ui.t("upgrade."+c.u.ID+".name")) || n.Disabled != c.disabled {
			t.Errorf("the screen reader hears %s's buy button as %+v, want its name and disabled %v", c.u.ID, n, c.disabled)
		}
	}
	// nsgotest refuses to activate a disabled node, as a screen reader would; the game must refuse too, should one try.
	app.Post(func() {
		g.onAccessibilityAction(core.CanvasActionEvent{NodeID: shopButtonID(dear.ID), Action: core.ActionActivate})
	})
	app.Settle()
	if g.prof.rank(dear.ID) != 0 || g.prof.Starlight != cheap.Costs[0] {
		t.Errorf("activating a disabled buy button bought rank %d, %d starlight left", g.prof.rank(dear.ID), g.prof.Starlight)
	}
}

// TestUnlockSaysWhatThePlayerHolds opens the loadout menu with too little starlight for any character: the menu shows the starlight held, and the unlock dialog says it is short, with what is held, beside its disabled button.
func TestUnlockSaysWhatThePlayerHolds(t *testing.T) {
	d := sim.DefaultData()
	c := d.Characters[1]
	raw := fmt.Sprintf(`{"version":6,"data":{"runs":3,"starlight":%d}}`, c.Cost-1)
	app, g := startGame(t, desktopDev, nsgotest.Storage(map[string]string{profileKey: raw}))
	app.Advance(700 * time.Millisecond)
	tap(t, app, g.ui.title, "start")
	held := g.ui.t("shop.balance", l10n.Param("starlight", g.ui.num(c.Cost-1)))
	if got := label(g.ui.chapters, "loadout_balance").Text; got != held {
		t.Errorf("the loadout menu shows %q, want %q", got, held)
	}
	tap(t, app, g.ui.chapters, heroButtonID(c.Skin))
	if !g.confirmOpen || !button(g.ui.confirm, "confirm_quit").Disabled {
		t.Fatal("the unlock dialog does not open with its button disabled")
	}
	note := label(g.ui.confirm, "confirm_note")
	if note.Hidden || !strings.Contains(note.Text, g.ui.t("shop.notEnough")) || !strings.Contains(note.Text, held) {
		t.Errorf("the unlock dialog's note reads %q (hidden %v)", note.Text, note.Hidden)
	}
	app.Advance(stepTime)
	if n := nodeByID(canvasNodes(t, app), "confirm_quit"); n == nil || !n.Disabled {
		t.Errorf("the screen reader hears the unlock button as %+v, want it disabled", n)
	}
}

// TestHeroChipsDrawBeforeTheirPortraits draws the loadout menu's character chips before the cards set has brought their portraits, and after: the chip shows the character's figure from the shared set until its portrait is in, then the portrait.
func TestHeroChipsDrawBeforeTheirPortraits(t *testing.T) {
	app, g := startGame(t, phone)
	waitBaked(t, app, g)
	app.Post(func() {
		bounds := core.Bounds{Size: core.Size{Width: 52, Height: 52}}
		for i := range g.data.Characters {
			c := &g.data.Characters[i]
			uris := func(in bool) []string {
				portrait := g.art.portraits[c.Skin].src.URI
				saved := g.load.cards.in[portrait]
				if g.load.cards.in == nil {
					g.load.cards.in = map[string]bool{}
				}
				g.load.cards.in[portrait] = in
				defer func() { g.load.cards.in[portrait] = saved }()
				d := &core.Drawing{}
				g.drawHeroChip(d, bounds, c, gameui.WidgetState{})
				var out []string
				for i := range d.Ops {
					op := &d.Ops[i]
					if n := d.OpImageIndex(op); n > 0 {
						out = append(out, d.Images[n-1].URI)
					}
				}
				return out
			}
			if got := uris(false); !slices.Contains(got, g.art.chars[c.Skin].src.URI) {
				t.Errorf("%s's chip before its portrait draws %v, not its figure", c.Skin, got)
			}
			if got := uris(true); !slices.Contains(got, g.art.portraits[c.Skin].src.URI) {
				t.Errorf("%s's chip with its portrait in draws %v", c.Skin, got)
			}
		}
	})
	app.Settle()
}

// TestTextsCountTheMeta checks that what the run's texts say counts the meta progression: a level-up card's damage includes the hero's Might, as the sim deals it, and the vigor passive's health is a share of the base health Vitality and the character's trait raise.
func TestTextsCountTheMeta(t *testing.T) {
	app, g := startGame(t, phone)
	app.Post(func() {
		d := g.data
		k := sim.WeaponStar
		h := sim.PlayerState{Meta: sim.MetaBonus{Damage: 0.25}, NumWeapons: 1}
		h.Weapons[0] = sim.WeaponState{Kind: k, Level: 3}
		want := d.PlayerStats(&h, h.Weapons[0]).Damage
		if plain := d.Stats(h.Weapons[0], h.Boosts).Damage; math.Round(want) == math.Round(plain) {
			t.Fatalf("Might does not change the star's damage: %.1f and %.1f", want, plain)
		}
		card := g.describeCard(h, sim.OfferCard{Kind: sim.OfferLevel, Weapon: k})
		if from := g.ui.num(int(math.Round(want))); !strings.Contains(card.effect, from) {
			t.Errorf("the level-up card reads %q, want the damage with Might, %s", card.effect, from)
		}
		bear, _ := d.Character("bear")
		base := d.BaseHP("bear", sim.MetaBonus{MaxHP: 30})
		if base != d.Player.MaxHP+30+bear.Trait.MaxHP {
			t.Errorf("the bear's base health with 30 of Vitality is %.0f", base)
		}
	})
	app.Settle()
}
