package view

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/l10n"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/gamepad"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// openOffer gives the hero of g's run a chest's offer and waits out the guard, so the offer takes a choice.
func openOffer(t *testing.T, advance func(time.Duration), g *orbitGame) sim.Offer {
	t.Helper()
	if !g.run.world.OfferChest(g.run.human) {
		t.Fatal("the hero took no offer")
	}
	advance(offerGuard + 4*stepTime)
	if !g.offerShowing() || g.activeMenu() != g.ui.offer {
		t.Fatal("the offer screen did not show")
	}
	return hero(t, g).Offers[0]
}

// took reports whether hero h took card c, from the hero before it.
func took(before, h sim.PlayerState, c sim.OfferCard) bool {
	switch c.Kind {
	case sim.OfferWeapon:
		return before.Level(c.Weapon) == 0 && h.Level(c.Weapon) == 1
	case sim.OfferLevel:
		return h.Level(c.Weapon) == before.Level(c.Weapon)+1
	case sim.OfferBoost:
		b, _ := c.Pickup.Boost()
		return h.Boosts[b] == before.Boosts[b]+1
	case sim.OfferPassive:
		k, _ := c.Pickup.Passive()
		return h.Passives[k] == before.Passives[k]+1
	}
	return h.HP > before.HP
}

// TestOfferPausesTheRunForKeys opens an offer on a desktop: the run stands still under it, a key pressed as it opens takes nothing, the number keys then take a card, and confirm with the arrows takes another; with two offers waiting the second shows after the first is taken.
func TestOfferPausesTheRunForKeys(t *testing.T) {
	app, g := startGame(t, desktopDev)
	g.autoOffers = false
	g.beginRun(midRunHero(g), false)
	app.Advance(time.Second)
	if !g.run.world.OfferChest(g.run.human) {
		t.Fatal("no offer")
	}
	// A key pressed as the offer opens, meant for the run, takes nothing.
	app.Advance(stepTime)
	app.Key("1")
	app.Advance(stepTime)
	if !g.offerShowing() || hero(t, g).NumOffers != 1 {
		t.Fatal("a key pressed as the offer opened took a card")
	}
	tick := g.run.view.Tick()
	app.Advance(time.Second)
	if g.run.view.Tick() != tick {
		t.Fatal("the world stepped under the offer")
	}
	g.run.world.OfferChest(g.run.human)
	before := hero(t, g)
	card := before.Offers[0].Cards[1]
	app.Key("2")
	app.Advance(2 * stepTime)
	h := hero(t, g)
	if h.NumOffers != 1 || !took(before, h, card) {
		t.Fatalf("key 2 did not take card %+v: %d offers left", card, h.NumOffers)
	}
	if g.run.view.Tick() == tick {
		t.Fatal("the world did not step to take the card")
	}
	// The second offer shows next; confirm focuses the first card, the arrow steps to the next and confirm takes it.
	if !g.offerShowing() {
		t.Fatal("the second offer did not show")
	}
	app.Advance(offerGuard)
	before = hero(t, g)
	card = before.Offers[0].Cards[1]
	app.Key("enter")
	app.Advance(stepTime)
	app.Key("right")
	app.Advance(stepTime)
	if f := g.ui.offer.Navigator.Focused(); f == nil || f != button(g.ui.offer, "offer_desktop_2") {
		t.Fatalf("the arrow did not move the focus to the second card: %v", f)
	}
	app.Key("enter")
	app.Advance(2 * stepTime)
	if h := hero(t, g); h.NumOffers != 0 || !took(before, h, card) {
		t.Fatalf("enter on the second card did not take %+v", card)
	}
	if g.offerShowing() || g.activeMenu() != nil {
		t.Fatal("the offer screen stayed after the last card was taken")
	}
	tick = g.run.view.Tick()
	app.Advance(time.Second)
	if g.run.view.Tick() == tick {
		t.Fatal("the run did not go on")
	}
}

// TestOfferTakesATap opens an offer on a phone, where a tap on a card takes it, and pauses over it with the pause button's back.
func TestOfferTakesATap(t *testing.T) {
	app, g := startGame(t, phone)
	g.autoOffers = false
	g.beginRun(midRunHero(g), false)
	app.Advance(time.Second)
	o := openOffer(t, app.Advance, g)
	// Back pauses over the offer, and resuming shows it again.
	g.systemBack()
	app.Advance(stepTime)
	if !g.paused || g.activeMenu() != g.ui.pause {
		t.Fatal("back did not pause over the offer")
	}
	g.setPaused(false)
	app.Advance(stepTime)
	if g.activeMenu() != g.ui.offer {
		t.Fatal("the offer did not show again after the pause")
	}
	before := hero(t, g)
	tap(t, app, g.ui.offer, "offer_phone_3")
	app.Advance(stepTime)
	if h := hero(t, g); h.NumOffers != 0 || !took(before, h, o.Cards[2]) {
		t.Fatalf("the tap did not take card %+v", o.Cards[2])
	}
}

// TestOfferTakesTheController opens an offer on a tablet and takes its third card with the D-pad and South.
func TestOfferTakesTheController(t *testing.T) {
	app, g := startGame(t, tablet)
	g.autoOffers = false
	app.ConnectGamepad(1, "Xbox Wireless Controller")
	g.beginRun(midRunHero(g), false)
	app.Advance(time.Second)
	o := openOffer(t, app.Advance, g)
	press := func(b gamepad.Button) {
		app.SetGamepadButton(1, b, 1)
		app.Advance(2 * stepTime)
		app.SetGamepadButton(1, b, 0)
		app.Advance(2 * stepTime)
	}
	press(gamepad.ButtonSouth)
	press(gamepad.ButtonDPadLeft)
	if f := g.ui.offer.Navigator.Focused(); f != button(g.ui.offer, "offer_tablet_3") {
		t.Fatalf("left from the first card did not wrap round to the third: %v", f)
	}
	before := hero(t, g)
	press(gamepad.ButtonSouth)
	if h := hero(t, g); h.NumOffers != 0 || !took(before, h, o.Cards[2]) {
		t.Fatalf("South did not take card %+v", o.Cards[2])
	}
}

// TestOfferReadsOut checks what a screen reader finds on the offer: the title, and each card as a button named for what it gives, which activating takes.
func TestOfferReadsOut(t *testing.T) {
	app, g := startGame(t, desktopDev)
	g.autoOffers = false
	g.beginRun(midRunHero(g), false)
	app.Advance(time.Second)
	o := openOffer(t, app.Advance, g)
	h := hero(t, g)
	found := map[string]core.CanvasNode{}
	for _, n := range canvasNodes(t, app) {
		found[n.ID] = n
	}
	if n, ok := found["offer_desktop_title"]; !ok || n.Label != g.ui.t("offer.title") {
		t.Fatalf("the offer's title reads %+v", n)
	}
	for i, c := range o.CardList() {
		id := g.offerCardID(i)
		n, ok := found[id]
		want := g.describeCard(h, c)
		if !ok || n.Role != core.RoleButton || !strings.Contains(n.Label, want.name) || !strings.Contains(n.Label, want.change) || !strings.Contains(n.Label, want.effect) {
			t.Fatalf("card %d reads %+v, want a button naming %+v", i+1, n, want)
		}
	}
	g.onAccessibilityAction(core.CanvasActionEvent{NodeID: g.offerCardID(0), Action: core.ActionActivate})
	app.Advance(2 * stepTime)
	if after := hero(t, g); after.NumOffers != 0 || !took(h, after, o.Cards[0]) {
		t.Fatalf("activating the first card did not take %+v", o.Cards[0])
	}
}

// TestOfferCardsSayWhatTheyGive checks each kind of card's words: a new weapon its name and what it does, a level the levels and the damage or count it brings, a boost or passive item its stacks and what they add, and the heal card its health.
func TestOfferCardsSayWhatTheyGive(t *testing.T) {
	_, g := startGame(t, desktopDev)
	h := sim.PlayerState{HP: 50, MaxHP: 100, NumWeapons: 1}
	h.Weapons[0] = sim.WeaponState{Kind: sim.WeaponStar, Level: 2}
	h.Boosts[sim.BoostDamage] = 1
	for _, tc := range []struct {
		card sim.OfferCard
		want offerCard
	}{
		{sim.OfferCard{Kind: sim.OfferWeapon, Weapon: sim.WeaponBubble}, offerCard{name: "奥术法球", change: "新法器", effect: g.ui.t("offer.weapon.bubble")}},
		{sim.OfferCard{Kind: sim.OfferLevel, Weapon: sim.WeaponStar}, offerCard{name: "星刃", change: "Lv2 → Lv3", effect: "数量 2 → 3"}},
		{sim.OfferCard{Kind: sim.OfferBoost, Pickup: sim.PickupMight}, offerCard{name: "力量结晶", change: "x1 → x2", effect: "伤害 +30%"}},
		{sim.OfferCard{Kind: sim.OfferPassive, Pickup: sim.PickupGuard}, offerCard{name: "守护盾徽", change: "x0 → x1", effect: "减伤 3%"}},
		{sim.OfferCard{Kind: sim.OfferHeal}, offerCard{name: "治愈", change: "+30", effect: "恢复生命"}},
	} {
		got := g.describeCard(h, tc.card)
		if got.name != tc.want.name || got.change != tc.want.change || got.effect != tc.want.effect {
			t.Errorf("card %+v says %+v, want %+v", tc.card, got, tc.want)
		}
	}
}

// TestOfferCountsDown lets an offer's time run out on a desktop: its countdown waits out the guard, stands still while the run is paused, and then takes the recommended card through the same choice as a key; the recommended card is the one the sim names.
func TestOfferCountsDown(t *testing.T) {
	app, g := startGame(t, desktopDev)
	g.autoOffers = false
	g.beginRun(midRunHero(g), false)
	app.Advance(time.Second)
	if !g.run.world.OfferChest(g.run.human) {
		t.Fatal("no offer")
	}
	app.Advance(offerGuard / 2)
	if g.offerLeft() != offerTime {
		t.Fatalf("the countdown ran during the guard: %v left", g.offerLeft())
	}
	app.Advance(offerGuard)
	before := hero(t, g)
	rec := sim.RecommendedCard(g.data, before)
	if rec < 1 || rec > before.Offers[0].NumCards {
		t.Fatalf("recommended card %d of %d", rec, before.Offers[0].NumCards)
	}
	card := before.Offers[0].Cards[rec-1]
	app.Advance(offerTime - 2*time.Second)
	if !g.offerShowing() || hero(t, g).NumOffers != 1 {
		t.Fatal("the offer went before its time")
	}
	// Paused, the countdown stands still, however long the pause.
	left := g.offerLeft()
	g.setPaused(true)
	app.Advance(10 * time.Second)
	if g.offerLeft() != left || hero(t, g).NumOffers != 1 {
		t.Fatalf("the countdown ran while paused: %v left, was %v", g.offerLeft(), left)
	}
	g.setPaused(false)
	app.Advance(left - 2*stepTime)
	if !g.offerShowing() {
		t.Fatal("the offer went before its time after the pause")
	}
	app.Advance(4 * stepTime)
	h := hero(t, g)
	if h.NumOffers != 0 || !took(before, h, card) {
		t.Fatalf("the countdown did not take the recommended card %d %+v: %d offers left", rec, card, h.NumOffers)
	}
	if g.offerShowing() || g.activeMenu() != nil {
		t.Fatal("the offer screen stayed after its time ran out")
	}
}

// TestOfferPickStopsTheCountdown takes a card by hand partway through the countdown, which takes nothing else, and the next offer waiting starts its own countdown from the full time.
func TestOfferPickStopsTheCountdown(t *testing.T) {
	app, g := startGame(t, desktopDev)
	g.autoOffers = false
	g.beginRun(midRunHero(g), false)
	app.Advance(time.Second)
	o := openOffer(t, app.Advance, g)
	g.run.world.OfferChest(g.run.human)
	app.Advance(offerTime / 2)
	// A card the countdown would not take, so taking it shows the hand chose.
	pick := sim.RecommendedCard(g.data, hero(t, g))%o.NumCards + 1
	before := hero(t, g)
	app.Key(slotKeys[pick-1])
	app.Advance(2 * stepTime)
	h := hero(t, g)
	if h.NumOffers != 1 || !took(before, h, o.Cards[pick-1]) {
		t.Fatalf("key %d did not take card %+v", pick, o.Cards[pick-1])
	}
	if !g.offerShowing() {
		t.Fatal("the second offer did not show")
	}
	app.Advance(offerGuard)
	if g.offerLeft() < offerTime-2*stepTime {
		t.Fatalf("the second offer's countdown starts at %v, want %v", g.offerLeft(), offerTime)
	}
	app.Advance(offerTime - time.Second)
	if h := hero(t, g); h.NumOffers != 1 || !g.offerShowing() {
		t.Fatalf("the second offer went before its own time: %d offers left", h.NumOffers)
	}
	app.Advance(time.Second + 4*stepTime)
	if h := hero(t, g); h.NumOffers != 0 {
		t.Fatal("the second offer's countdown did not take a card")
	}
}

// TestOfferWaitsForScreenReaders opens an offer while a screen reader runs: it never takes a card itself, its countdown row says so, and the recommended card says it is recommended.
func TestOfferWaitsForScreenReaders(t *testing.T) {
	app, g := startGame(t, desktopDev, nsgotest.Environment(core.Environment{Locale: testLocale, ScreenReader: true}))
	g.autoOffers = false
	g.beginRun(midRunHero(g), false)
	app.Advance(time.Second)
	o := openOffer(t, app.Advance, g)
	app.Advance(3 * offerTime)
	if h := hero(t, g); h.NumOffers != 1 || !g.offerShowing() {
		t.Fatal("the offer took a card itself under a screen reader")
	}
	rec := sim.RecommendedCard(g.data, hero(t, g))
	found := map[string]core.CanvasNode{}
	for _, n := range canvasNodes(t, app) {
		found[n.ID] = n
	}
	if n, ok := found["offer_desktop_timer"]; !ok || n.Label != g.ui.t("offer.untimed") {
		t.Fatalf("the countdown row reads %+v, want %q", n, g.ui.t("offer.untimed"))
	}
	badge := g.ui.t("offer.recommended")
	for i := range o.NumCards {
		n := found[g.offerCardID(i)]
		if got, want := strings.Contains(n.Label, badge), i+1 == rec; got != want {
			t.Errorf("card %d reads %q: recommended %v, want %v", i+1, n.Label, got, want)
		}
	}
	// The cards still take a choice.
	before := hero(t, g)
	g.onAccessibilityAction(core.CanvasActionEvent{NodeID: g.offerCardID(rec - 1), Action: core.ActionActivate})
	app.Advance(2 * stepTime)
	if h := hero(t, g); h.NumOffers != 0 || !took(before, h, o.Cards[rec-1]) {
		t.Fatalf("activating the recommended card did not take %+v", o.Cards[rec-1])
	}
}

// TestOfferCountdownIsDeterministic lets the same offer run out in two games from the same seed: both worlds go on the same, as the card taken travels to the world as an input like any choice.
func TestOfferCountdownIsDeterministic(t *testing.T) {
	var sums [2]uint64
	for i := range sums {
		app, g := startGame(t, desktopDev)
		g.autoOffers = false
		g.beginRun(midRunHero(g), false)
		app.Advance(time.Second)
		openOffer(t, app.Advance, g)
		app.Advance(offerTime + time.Second)
		if hero(t, g).NumOffers != 0 {
			t.Fatal("the countdown took no card")
		}
		g.autoOffers = true
		app.Advance(2 * time.Second)
		sums[i] = g.run.world.Checksum()
	}
	if sums[0] != sums[1] {
		t.Fatalf("the same run with the countdown's card went two ways: %x and %x", sums[0], sums[1])
	}
}

// TestOfferStacksOnAnUprightPhone opens an offer on a phone held upright: its cards stack one under another inside the safe area, the arrows step down and up them in that order, the focus stays on its card as the phone turns either way, a screen reader reads the title and the cards in the same order on both layouts, and a tap takes a stacked card.
func TestOfferStacksOnAnUprightPhone(t *testing.T) {
	app, g := startGame(t, upright)
	g.autoOffers = false
	g.beginRun(midRunHero(g), false)
	app.Advance(time.Second)
	o := openOffer(t, app.Advance, g)
	if g.ui.offer != g.ui.offerTall {
		t.Fatal("the upright phone does not show the stacked offer")
	}
	safe := core.Bounds{Origin: core.Point{X: upright.safe.Left, Y: upright.safe.Top}, Size: core.Size{Width: upright.w - upright.safe.Left - upright.safe.Right, Height: upright.h - upright.safe.Top - upright.safe.Bottom}}
	var last core.Bounds
	for i := range o.NumCards {
		b := button(g.ui.offer, g.offerCardID(i)).Bounds()
		if b.Size.Width < 280 || b.Size.Height < 100 || !contains2(safe, b) {
			t.Errorf("card %d at %v is not a large row inside the safe area %v", i+1, b, safe)
		}
		if i > 0 && (b.Origin.X != last.Origin.X || b.Origin.Y < last.Origin.Y+last.Size.Height) {
			t.Errorf("card %d at %v does not sit under card %d at %v", i+1, b, i, last)
		}
		last = b
	}
	if b := label(g.ui.offer, "offer_phone_timer").Bounds(); !contains2(safe, b) {
		t.Errorf("the countdown at %v is not inside the safe area %v", b, safe)
	}
	order := func() []string {
		var ids []string
		for _, n := range canvasNodes(t, app) {
			if strings.HasPrefix(n.ID, "offer_") {
				ids = append(ids, n.ID)
			}
		}
		return ids
	}
	tall := order()
	focus := func(want string) {
		t.Helper()
		if f := g.ui.offer.Navigator.Focused(); f == nil || f != button(g.ui.offer, want) {
			t.Fatalf("the focus is on %v, want %s", f, want)
		}
	}
	app.Key("enter")
	app.Advance(stepTime)
	app.Key("down")
	app.Advance(stepTime)
	focus("offer_phone_2")
	app.Key("up")
	app.Advance(stepTime)
	app.Key("up")
	app.Advance(stepTime)
	focus("offer_phone_3")
	app.Key("down")
	app.Advance(stepTime)
	app.Key("down")
	app.Advance(stepTime)
	focus("offer_phone_2")
	// Turned on its side the phone shows its cards side by side with the same card in focus, and back upright the stack again.
	app.Resize(phone.w, phone.h)
	app.Advance(stepTime)
	if g.ui.offer != g.ui.offerWide {
		t.Fatal("the phone on its side does not show the side-by-side offer")
	}
	focus("offer_phone_2")
	if wide := order(); !slices.Equal(wide, tall) {
		t.Errorf("a screen reader reads %v side by side and %v stacked", wide, tall)
	}
	app.Resize(upright.w, upright.h)
	app.Advance(stepTime)
	if g.ui.offer != g.ui.offerTall {
		t.Fatal("the phone upright again does not show the stacked offer")
	}
	focus("offer_phone_2")
	before := hero(t, g)
	tap(t, app, g.ui.offer, "offer_phone_3")
	app.Advance(stepTime)
	if h := hero(t, g); h.NumOffers != 0 || !took(before, h, o.Cards[2]) {
		t.Fatalf("the tap did not take card %+v", o.Cards[2])
	}
}

// TestOfferMarksEvolutions checks the cards on the way to an evolution: the evolve card names the evolved weapon, says it evolves and what its pattern does, and draws the weapon evolved; the catalyst a weapon at the catalyst level still lacks, and the level that brings a weapon holding its catalyst to its most, are marked with the evolved weapon, while other cards are not.
func TestOfferMarksEvolutions(t *testing.T) {
	_, g := startGame(t, desktopDev)
	d := g.data
	cat, need, _ := d.Catalyst(sim.WeaponStar)
	kind := sim.OfferPassive
	if _, ok := cat.Boost(); ok {
		kind = sim.OfferBoost
	}
	h := sim.PlayerState{HP: 100, MaxHP: 100, NumWeapons: 2}
	h.Weapons[0] = sim.WeaponState{Kind: sim.WeaponStar, Level: d.Pickups.Offers.CatalystLevel}
	h.Weapons[1] = sim.WeaponState{Kind: sim.WeaponBubble, Level: 1}
	evolved := sim.WeaponState{Kind: sim.WeaponStar, Level: sim.MaxLevel, Evolved: true}
	got := g.describeCard(h, sim.OfferCard{Kind: sim.OfferEvolve, Weapon: sim.WeaponStar})
	if got.name != "彗星刃" || got.change != "进化" || got.effect != g.ui.t("offer.evolve.comet") || got.weapon == nil || *got.weapon != evolved {
		t.Errorf("the evolve card says %+v", got)
	}
	if c := g.describeCard(h, sim.OfferCard{Kind: kind, Pickup: cat}); c.leads == nil || *c.leads != evolved {
		t.Errorf("the star's catalyst at Lv%d is not marked: %+v", h.Weapons[0].Level, c)
	}
	other := sim.PickupMight
	if other == cat {
		other = sim.PickupHaste
	}
	if c := g.describeCard(h, sim.OfferCard{Kind: sim.OfferBoost, Pickup: other}); c.leads != nil {
		t.Errorf("a boost that is no catalyst is marked: %+v", c)
	}
	h.Weapons[0].Level = d.Pickups.Offers.CatalystLevel - 1
	if c := g.describeCard(h, sim.OfferCard{Kind: kind, Pickup: cat}); c.leads != nil {
		t.Errorf("the star's catalyst below the catalyst level is marked: %+v", c)
	}
	// The level to MaxLevel is marked once the catalyst is held.
	h.Weapons[0].Level = sim.MaxLevel - 1
	level := sim.OfferCard{Kind: sim.OfferLevel, Weapon: sim.WeaponStar}
	if c := g.describeCard(h, level); c.leads != nil {
		t.Errorf("the level to the star's most is marked without the catalyst: %+v", c)
	}
	if b, ok := cat.Boost(); ok {
		h.Boosts[b] = need
	} else if p, ok := cat.Passive(); ok {
		h.Passives[p] = need
	}
	if c := g.describeCard(h, level); c.leads == nil || *c.leads != evolved {
		t.Errorf("the level to the star's most with its catalyst is not marked: %+v", c)
	}
}

// TestEvolutionShows evolves the hero's weapon in a run: the banner names the evolved weapon, the build names it on the pause screen, and the run's score keeps the evolved weapon's id.
func TestEvolutionShows(t *testing.T) {
	app, g := startGame(t, desktopDev)
	g.autoOffers = false
	g.data.Pickups.Offers.EvolveSeconds = 0
	spec := midRunHero(g)
	spec.Weapons[0].Level = sim.MaxLevel
	cat, need, _ := g.data.Catalyst(spec.Weapons[0].Kind)
	if b, ok := cat.Boost(); ok {
		spec.Boosts[b] = max(spec.Boosts[b], need)
	} else if p, ok := cat.Passive(); ok {
		spec.Passives[p] = max(spec.Passives[p], need)
	}
	g.beginRun(spec, false)
	app.Advance(time.Second)
	if !g.prof.Hints.has(hintEvolve) && !slices.ContainsFunc(g.toasts.queue, func(t toast) bool { return t.hint == hintEvolve }) {
		t.Errorf("no evolution hint with a weapon at its most")
	}
	o := openOffer(t, app.Advance, g)
	if o.Cards[0].Kind != sim.OfferEvolve {
		t.Fatalf("first card %+v, want the evolution", o.Cards[0])
	}
	g.chooseOffer(1)
	app.Advance(4 * stepTime)
	h := hero(t, g)
	if !h.Weapons[0].Evolved {
		t.Fatal("the hero's weapon did not evolve")
	}
	name := g.ui.evolvedName(g.data, h.Weapons[0])
	if want := g.ui.t("hud.evolved", l10n.Param("weapon", name)); g.banner != want {
		t.Errorf("banner %q, want %q", g.banner, want)
	}
	es := g.buildEntries(h)
	if es[0].weapon == nil || !es[0].weapon.Evolved || !strings.Contains(es[0].name, name) {
		t.Errorf("the build's first entry %+v does not name %q", es[0], name)
	}
	g.finishRun()
	if g.run.result.Weapon != g.data.WeaponID(h.Weapons[0]) {
		t.Errorf("the score keeps weapon %q, want %q", g.run.result.Weapon, g.data.WeaponID(h.Weapons[0]))
	}
}
