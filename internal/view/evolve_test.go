package view

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// evolveHero is the mid-run hero with its star at its most and its catalyst held, so the next chest offers its evolution, and its storm crystal at the catalyst level without its catalyst, so a card of that catalyst is marked.
func evolveHero(g *orbitGame) sim.PlayerSpec {
	spec := midRunHero(g)
	spec.Weapons[0].Level = sim.MaxLevel
	spec.Weapons[3].Level = g.data.Pickups.Offers.CatalystLevel
	for _, k := range []sim.WeaponKind{sim.WeaponStar} {
		cat, need, _ := g.data.Catalyst(k)
		if b, ok := cat.Boost(); ok {
			spec.Boosts[b] = max(spec.Boosts[b], need)
		} else if p, ok := cat.Passive(); ok {
			spec.Passives[p] = max(spec.Passives[p], need)
		}
	}
	return spec
}

// evolveScene plays the evolution of the hero's star from a chest: the offer with the evolution's card first, the moment it evolves, and the pause screen's build with it evolved. It shoots each as offer_evolve, evolve and pause_evolved.
func evolveScene(t *testing.T, app *nsgotest.App, g *orbitGame, dev device) {
	t.Helper()
	evolveSeconds := g.data.Pickups.Offers.EvolveSeconds
	g.data.Pickups.Offers.EvolveSeconds = 0
	defer func() { g.data.Pickups.Offers.EvolveSeconds = evolveSeconds }()
	g.autoOffers = false
	g.beginRun(evolveHero(g), false)
	app.Advance(2 * time.Second)
	o := openOffer(t, app.Advance, g)
	if o.Cards[0].Kind != sim.OfferEvolve {
		t.Fatalf("first card %+v, want the star's evolution", o.Cards[0])
	}
	shoot(t, app, g, dev, "offer_evolve")
	g.chooseOffer(1)
	for range 10 {
		app.Advance(stepTime)
		if hero(t, g).Weapons[0].Evolved {
			break
		}
	}
	if !hero(t, g).Weapons[0].Evolved {
		t.Fatal("the star did not evolve")
	}
	app.Advance(6 * stepTime)
	shoot(t, app, g, dev, "evolve")
	g.setPaused(true)
	app.Advance(stepTime)
	shoot(t, app, g, dev, "pause_evolved")
	g.setPaused(false)
	g.autoOffers = true
}

// effectWindow is the part of an effect's life from Start to Tick a shot of it waits for, so a wave or a meteor's mark shows partway, not just begun.
var effectWindow = map[sim.EffectKind][2]float32{
	sim.EffectComet:  {0, 1},
	sim.EffectWave:   {0.35, 0.8},
	sim.EffectVortex: {0.2, 0.8},
	sim.EffectMeteor: {0.4, 0.75},
	sim.EffectField:  {0, 0.5},
}

// evolvedShots plays each evolved weapon alone with the hero in a run and shoots it as evolved_<id> once its pattern's effect shows in view partway through: the comets, the tide's waves, the gravity wheel's pull, a meteor falling onto its mark and the tempest's fields.
func evolvedShots(t *testing.T, app *nsgotest.App, g *orbitGame, dev device) {
	t.Helper()
	for k := range sim.NumWeaponKinds {
		e, ok := g.data.Evolution(k)
		if !ok {
			continue
		}
		spec := sim.HumanSpec(g.ui.t("you"))
		spec.Weapons = []sim.WeaponState{{Kind: k, Level: sim.MaxLevel, Evolved: true}}
		spec.Boosts = sim.Boosts{sim.BoostDamage: 2, sim.BoostSpeed: 1, sim.BoostReach: 1}
		g.beginRun(spec, false)
		// Let the swarm gather first, so the pattern has monsters to work on.
		app.Advance(12 * time.Second)
		pattern, _ := g.data.Pattern(k)
		kind := sim.EffectKind(0)
		switch pattern {
		case sim.KindComet:
			kind = sim.EffectComet
		case sim.KindTide:
			kind = sim.EffectWave
		case sim.KindVortex:
			kind = sim.EffectVortex
		case sim.KindMeteor:
			kind = sim.EffectMeteor
		case sim.KindTempest:
			kind = sim.EffectField
		}
		found := false
		// A comet or a meteor must be well inside the view, so its streak or its fall shows whole; the others need only be in it.
		inset := 40.0
		if kind == sim.EffectComet || kind == sim.EffectMeteor {
			inset = 80
		}
		for range 60 * stepRate {
			app.Advance(stepTime)
			if g.screen != screenPlay {
				break
			}
			view := g.cam.rect(g.viewSize())
			win := effectWindow[kind]
			for i := range g.run.view.EffectCount() {
				ef := g.run.view.EffectAt(i)
				if ef.Kind != kind || !contains(view, ef.Pos.X, ef.Pos.Y, -inset) {
					continue
				}
				if p := effectProgress(g.run.view, ef, 0); p >= win[0] && p <= win[1] {
					found = true
				}
			}
			if found {
				break
			}
		}
		if !found {
			var efs []sim.EffectState
			for i := range g.run.view.EffectCount() {
				efs = append(efs, g.run.view.EffectAt(i))
			}
			t.Fatalf("the %s's effect never showed in view: screen %d, view %+v, hero at %v, %d monsters in view, effects %+v", e.ID, g.screen, g.cam.rect(g.viewSize()), hero(t, g).Pos, monstersInView(g), efs)
		}
		shoot(t, app, g, dev, "evolved_"+e.ID)
	}
}

// TestEvolvedWeaponsHaveTheirOwnArt checks that every evolution has its own picture, named by its id, which weaponImage gives an evolved weapon of its kind in the world, on the offer's cards and in the build tiles, and that a weapon not evolved keeps its kind's.
func TestEvolvedWeaponsHaveTheirOwnArt(t *testing.T) {
	_, g := startGame(t, desktopDev)
	for k := range sim.NumWeaponKinds {
		base := g.art.weapons[k]
		if got := g.art.weaponImage(k, false); got.src.URI != base.src.URI {
			t.Errorf("%s not evolved draws %q, want its own %q", k, got.src.URI, base.src.URI)
		}
		e, ok := g.data.Evolution(k)
		if !ok {
			continue
		}
		want := "asset:sprites/weapons/" + e.ID + ".png"
		if got := g.art.weaponImage(k, true); got.src.URI != want || got.w == 0 || got.h == 0 {
			t.Errorf("%s evolved draws %q (%vx%v), want %q", k, got.src.URI, got.w, got.h, want)
		}
	}
}
