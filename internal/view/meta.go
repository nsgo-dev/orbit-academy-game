package view

import (
	"errors"
	"maps"
	"slices"

	"github.com/nsgo-dev/orbit-academy-game/sim"
)

// Why a purchase in the shop or on the loadout menu was refused; a read-only session refuses with errProfileReadOnly.
var (
	errNotEnough = errors.New("meta: not enough starlight")
	errMaxed     = errors.New("meta: already bought")
	errUnknown   = errors.New("meta: no such upgrade or character")
)

// upgradeCost returns what the next rank of upgrade id costs p, and false when p has every rank or there is no such upgrade.
func upgradeCost(d *sim.Data, p *profile, id string) (int, bool) {
	u, ok := d.Upgrade(id)
	if !ok || p.rank(id) >= u.Ranks() {
		return 0, false
	}
	return u.Costs[p.rank(id)], true
}

// buyUpgrade buys the next rank of upgrade id for p and saves p at once; see spend.
func (s *profileStore) buyUpgrade(p *profile, id string) error {
	u, ok := s.data.Upgrade(id)
	if !ok {
		return errUnknown
	}
	cost, ok := upgradeCost(s.data, p, id)
	if !ok {
		return errMaxed
	}
	return s.spend(p, cost, func() {
		if p.Upgrades == nil {
			p.Upgrades = map[string]int{}
		}
		p.Upgrades[u.ID]++
	})
}

// unlockHero unlocks character skin for p and saves p at once; see spend.
func (s *profileStore) unlockHero(p *profile, skin string) error {
	c, ok := s.data.Character(skin)
	if !ok {
		return errUnknown
	}
	if p.owns(s.data, skin) {
		return errMaxed
	}
	return s.spend(p, c.Cost, func() { p.Heroes = append(p.Heroes, c.Skin) })
}

// spend takes cost starlight from p, applies the purchase buy and saves p. A purchase is only made once it is saved: in a read-only session it is refused before anything changes, and when the save fails p is put back as it was and the error returned.
func (s *profileStore) spend(p *profile, cost int, buy func()) error {
	if s.readOnly {
		return errProfileReadOnly
	}
	if p.Starlight < cost {
		return errNotEnough
	}
	starlight, heroes, upgrades := p.Starlight, slices.Clone(p.Heroes), maps.Clone(p.Upgrades)
	p.Starlight -= cost
	buy()
	if err := s.save(*p); err != nil {
		p.Starlight, p.Heroes, p.Upgrades = starlight, heroes, upgrades
		return err
	}
	return nil
}
