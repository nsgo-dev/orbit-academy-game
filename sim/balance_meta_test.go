package sim

import (
	"slices"
	"testing"
)

// charSeeds is how many seeds TestBalanceMeta plays each character on in the courtyard.
const charSeeds = 48

// fullMeta returns the loadout of a player who has bought every rank of every upgrade, playing character skin with the first weapon that is not its own as the head start's second.
func fullMeta(d *Data, skin string) Loadout {
	l := Loadout{Hero: skin, Upgrades: map[string]int{}}
	for _, u := range d.Meta.Upgrades {
		l.Upgrades[u.ID] = u.Ranks()
	}
	sig, _ := d.Signature(skin)
	for k := range NumWeaponKinds {
		if k != sig {
			l.Extra = k.String()
			break
		}
	}
	return l
}

// TestBalanceMeta checks what the meta progression does to a run, with the objective-following fighter in the courtyard and the ruins: a new player (the hero, no upgrades) can clear the courtyard; a player with the whole shop bought (every upgrade at its last rank, the head start's second weapon included, against bots that share the same bonus) still loses some courtyard runs, clears the ruins only in a band that leaves room to lose, and still falls standing still from minute 5; every character clears the courtyard about as often as the hero; and a run earns about the starlight the shop was priced for.
func TestBalanceMeta(t *testing.T) {
	if testing.Short() {
		t.Skip("whole runs")
	}
	d := DefaultData()
	length := int(d.Run.LengthSeconds)
	const last = 2
	clears := func(runs []balanceStats) int {
		n := 0
		for _, st := range runs {
			if st.won {
				n++
			}
		}
		return n
	}

	// A new player clears the courtyard: arm64 16 of 24, amd64 15 (12 and 11 before the weapons' early levels were retuned for the characters, see below).
	fresh := followRuns(t, 0)
	won := clears(fresh)
	t.Logf("no meta, the hero: the courtyard cleared in %d of %d runs", won, chapterSeeds)
	if won < 6 {
		t.Errorf("a new player clears the courtyard in %d of %d runs, want at least 6", won, chapterSeeds)
	}

	// Earnings: a clear earns 70.3 on arm64 and 68.1 on amd64 on average without the first-clear bonus, about the 71 issue #59 priced the shop for, and a fall 45.2 and 48.9 (at 9:15 and 10:17 on average): a run earns 62.0 and 60.9, so the shop and every character take 36 and 37 runs (before the weapons were retuned, a clear earned 72.7 and 70.5 and the whole took 37 and 39 runs). The band is centred on the issue's 71, about 20% either side; at the first pass (1 for every 20 s survived, 3 for each altar) a clear earned 91 and 88.
	var clearSum, lossSum, lossSecs float64
	var parts [2][3]float64
	nLoss := 0
	for _, st := range fresh {
		k := 0
		if !st.won {
			k = 1
		}
		parts[k][0] += float64(st.summary.Altars)
		parts[k][1] += float64(st.summary.Bosses)
		parts[k][2] += float64(st.summary.Elites)
		if st.won {
			clearSum += float64(st.earned)
			continue
		}
		lossSum += float64(st.earned)
		lossSecs += st.seconds
		nLoss++
	}
	price := 0
	for _, u := range d.Meta.Upgrades {
		for _, c := range u.Costs {
			price += c
		}
	}
	for _, c := range d.Characters {
		price += c.Cost
	}
	perRun := (clearSum + lossSum) / float64(len(fresh))
	t.Logf("a courtyard run earns %.1f starlight on average, so the shop and every character (%d) take %.0f runs", perRun, price, float64(price)/perRun)
	if won > 0 {
		mean := clearSum / float64(won)
		c, l := float64(won), float64(max(nLoss, 1))
		t.Logf("a courtyard clear earns %.1f starlight on average (%.1f altars, %.1f bosses, %.1f elites); %d falls earn %.1f at %.0f s on average (%.1f altars, %.1f bosses, %.1f elites)", mean, parts[0][0]/c, parts[0][1]/c, parts[0][2]/c, nLoss, lossSum/l, lossSecs/l, parts[1][0]/l, parts[1][1]/l, parts[1][2]/l)
		if mean < 55 || mean > 90 {
			t.Errorf("a courtyard clear earns %.1f starlight on average, want 55 to 90", mean)
		}
	}

	// Every character clears the courtyard about as often as the hero, within the issue's 4 runs in 24, on charSeeds seeds, so the band is the same share of 48 runs (on 24 seeds one character's count swings by about 4 between versions of the sim, as much as the band). arm64: frog 23, cat 26, bear 28 and bunny 24 of 48, the hero 29; amd64: frog 26, cat 26, bear 35 and bunny 19, the hero 26, so amd64's bear is over the band and its bunny 1 run inside it. Over 160 other seeds (1001 to 1160, amd64) the hero clears 99, bear 96, frog 79, cat 77 and bunny 69: a character's clears follow its signature weapon (star and lolly lead, zap trails), not its trait. With bear's trait at +0, +10 or +20 health it clears 91 to 96, the hero's altar trait at 0%, 10% or 20% moves the hero by 1, and bunny's shard trait at x0.85, x0.55 or x0.4 leaves it at 63 to 69, so no trait within the issue's kind closes the gap; the signature weapons' early levels do (zap x1.8 on levels 1 to 5, yoyo x1.2 and bubble x1.25 on levels 1 to 3 brought all five within 13 runs in 160), which is a balance decision for the weapons, recorded in the PR for issue #59.
	hero := append(slices.Clone(fresh), balanceRunsFrom(t, "hero", 0, chapterSeeds+1, charSeeds-chapterSeeds, length+120, playFollow, DefaultData, func(*Data) PlayerSpec { return HumanSpec("me") })...)
	heroWon := clears(hero)
	const charBand = charSeeds * 4 / 24
	for _, c := range d.Characters[1:] {
		runs := balanceRunsAs(t, c.Skin, 0, charSeeds, length+120, playFollow, DefaultData, func(d *Data) PlayerSpec {
			return d.LoadoutSpec("me", Loadout{Hero: c.Skin})
		})
		n := clears(runs)
		t.Logf("no meta, %s: the courtyard cleared in %d of %d runs, the hero in %d", c.Skin, n, charSeeds, heroWon)
		if n < heroWon-charBand || n > heroWon+charBand {
			t.Errorf("%s clears the courtyard in %d of %d runs, the hero in %d; want within %d", c.Skin, n, charSeeds, heroWon, charBand)
		}
	}

	// The whole shop: arm64 courtyard 21, ruins 14; amd64 21 and 11 (before the weapons were retuned, 18 and 16; 19 and 18). The courtyard sits 1 run from the band's edge on both, under the 2 every band keeps: see the PR for issue #59.
	full := func(d *Data) PlayerSpec { return d.LoadoutSpec("me", fullMeta(d, d.Characters[0].Skin)) }
	for _, b := range []struct {
		ch, min, max int
	}{{0, 0, 22}, {last, 8, 20}} {
		runs := balanceRunsAs(t, "meta", b.ch, chapterSeeds, length+120, playFollow, DefaultData, full)
		n := clears(runs)
		t.Logf("full meta: %s cleared in %d of %d runs", d.ChapterIDs[b.ch], n, chapterSeeds)
		if n < b.min || n > b.max {
			t.Errorf("with the whole shop bought %s is cleared in %d of %d runs, want %d to %d", d.ChapterIDs[b.ch], n, chapterSeeds, b.min, b.max)
		}
	}

	// The whole shop standing still from minute 5 still falls: arm64 24 of 24 at 334 s at the median, amd64 24 at 334 s.
	still := balanceRunsAs(t, "meta-still", 0, chapterSeeds, length, playStop, DefaultData, full)
	fell := 0
	var deaths []float64
	for _, s := range still {
		deaths = append(deaths, s.seconds)
		if !s.alive && s.seconds < 9*60 {
			fell++
		}
	}
	t.Logf("full meta standing still from minute 5: %d of %d fall before minute 9, median at %.0f s", fell, chapterSeeds, median(deaths))
	if fell < chapterSeeds*14/16 {
		t.Errorf("with the whole shop only %d of %d runs standing still from minute 5 fall before minute 9, want at least %d", fell, chapterSeeds, chapterSeeds*14/16)
	}
	if m := median(deaths); m > 7.5*60 {
		t.Errorf("with the whole shop runs standing still from minute 5 fall at %.0f s at the median, want by 7:30", m)
	}
}
