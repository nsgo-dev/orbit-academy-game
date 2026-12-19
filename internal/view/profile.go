package view

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/nsgo-dev/nsgo-game/pkg/save"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/orbit-academy-game/sim"
)

const (
	// profilePrefix is the storage key prefix of the game's saves.
	profilePrefix = "orbitacademy"
	// profileSlot is the save slot that holds the player's settings and best runs.
	profileSlot = "profile"
	// profileVersion is the version of profile's saved form; bump it and register a save.Migration in newProfileStore when the form changes.
	profileVersion = 6
	// maxBest is how many best runs the profile keeps for each chapter, and maxLegacy how many of the runs from before the chapters (legacyBest).
	maxBest   = 5
	maxLegacy = 2 * maxBest
)

// score is one finished run.
type score struct {
	Ticks int64 `json:"ticks"`
	// Kills counts the monsters defeated and Knockouts the students; a run saved before version 2 counts both in Kills.
	Kills     int    `json:"kills"`
	Knockouts int    `json:"knockouts,omitempty"`
	Tier      int    `json:"tier"`
	Weapon    string `json:"weapon"`
	Level     int    `json:"level"`
	// Cleared marks a run won by defeating the final boss; Ticks is then the time it fell.
	Cleared bool `json:"cleared,omitempty"`
	// Points is the run's score, sim.Data.RunScore of Chapter, Ticks and Tier; version 2 added it, and migrateProfile1 scores the runs saved before.
	Points int `json:"score"`
	// Chapter is the id of the chapter the run played (sim.ChapterData.ID); version 5 added it, and the runs saved before have none and live in legacyBest.
	Chapter string `json:"chapter,omitempty"`
	// Hero is the skin of the character the run played (sim.CharacterData.Skin); version 6 added it, and the runs saved before played the hero.
	Hero string `json:"hero,omitempty"`
}

// better reports whether a beats b: a clear beats any fall, then the higher score, then a faster clear or a longer survival, then more students and monsters defeated.
func (a score) better(b score) bool {
	if a.Cleared != b.Cleared {
		return a.Cleared
	}
	if a.Points != b.Points {
		return a.Points > b.Points
	}
	if a.Ticks != b.Ticks && a.Cleared {
		return a.Ticks < b.Ticks
	}
	if a.Ticks != b.Ticks {
		return a.Ticks > b.Ticks
	}
	return a.Kills+a.Knockouts > b.Kills+b.Knockouts
}

// sortBest puts runs in order, best first; equal runs keep their order, ties broken by the furthest tier.
func sortBest(best []score) {
	slices.SortStableFunc(best, func(a, b score) int {
		if a.better(b) {
			return -1
		}
		if b.better(a) {
			return 1
		}
		return cmp.Compare(a.Tier, b.Tier)
	})
}

// profile is what the game keeps between launches.
type profile struct {
	// Music and Sound are the volumes of the music and the sound effects the player chose, in percent of the mix game.yaml's buses set, 0 to 100.
	Music int `json:"music"`
	Sound int `json:"sound"`
	// Haptics are on unless the player turned them off.
	HapticsOff bool `json:"hapticsOff,omitempty"`
	// ReduceMotion is the player's choice, or nil to follow the system setting.
	ReduceMotion *bool `json:"reduceMotion,omitempty"`
	// Locale is the tag of the language the player chose, or "" to follow the system's or the browser's. A profile saved before it, or by a version that spoke a language this one does not, follows the system's.
	Locale string `json:"locale,omitempty"`
	// Runs counts the runs started, so the desktop movement hint shows on the first only.
	Runs int `json:"runs"`
	// Hints are the one-time hints already shown.
	Hints hintSet `json:"hints,omitempty"`
	// Best holds the best runs of each chapter, up to maxBest of each, best first.
	Best []score `json:"best,omitempty"`
	// LegacyBest holds the best runs from before the chapters, as the version 4 and 5 migrations moved them out of Best: the fifteen-minute runs (sim data version 1), then the ten-minute runs of the single map (sim data versions 2 and 3). They are kept but not shown, since they cannot be compared with a chapter's scores.
	LegacyBest []score `json:"legacyBest,omitempty"`
	// Chapter is the id of the chapter the player last picked, which the chapter menu shows first; "" picks the first.
	Chapter string `json:"chapter,omitempty"`
	// Cleared holds the chapters whose final boss the player has beaten, by chapter id, each with the highest danger level it was beaten at (0 for now); a chapter missing has not been cleared. Clearing a chapter opens the next.
	Cleared map[string]int `json:"cleared,omitempty"`
	// Starlight is the starlight the player holds to spend in the shop and on characters, and Lifetime all they have earned; version 6 added both.
	Starlight int `json:"starlight,omitempty"`
	Lifetime  int `json:"lifetime,omitempty"`
	// Upgrades are the ranks of the shop's upgrades bought, by upgrade id (sim.UpgradeData.ID).
	Upgrades map[string]int `json:"upgrades,omitempty"`
	// Heroes are the characters unlocked, by skin; the first character (sim.Data.Characters[0]) is always open and not listed.
	Heroes []string `json:"heroes,omitempty"`
	// Hero is the skin of the character last picked, "" for the first; Extra the weapon id of the second weapon a head start brings, "" for none.
	Hero  string `json:"hero,omitempty"`
	Extra string `json:"extra,omitempty"`
}

// owns reports whether the player may play character skin of d: the first character always, the others once unlocked.
func (p *profile) owns(d *sim.Data, skin string) bool {
	return skin == d.Characters[0].Skin || slices.Contains(p.Heroes, skin)
}

// rank returns the rank of upgrade id the player has bought.
func (p *profile) rank(id string) int { return p.Upgrades[id] }

// loadout returns what the player brings to a run of d beside the chapter: the character picked, if they still own it, the head start's second weapon, the one picked unless it is the character's own (then the first weapon that is not), and the upgrades bought.
func (p *profile) loadout(d *sim.Data) sim.Loadout {
	hero := p.Hero
	if !p.owns(d, hero) {
		hero = d.Characters[0].Skin
	}
	sig, _ := d.Signature(hero)
	extra, ok := sim.WeaponKindByID(p.Extra)
	if !ok || extra == sig {
		extra = sim.WeaponKind(0)
		if sig == extra {
			extra++
		}
	}
	return sim.Loadout{Hero: hero, Extra: extra.String(), Upgrades: p.Upgrades}
}

// thanksPerRun and maxThanks are the starlight migrateProfile5 gives a player who played before version 6 for every run they started, and at most.
const (
	thanksPerRun = 3
	maxThanks    = 150
)

// migrateProfile5 upgrades a version 5 profile to version 6, which brings the starlight and the shop: a player who played before is thanked with thanksPerRun starlight for each run they started, at most maxThanks, to spend at once. Everything else carries over untouched.
func migrateProfile5(data json.RawMessage) (json.RawMessage, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	var runs int
	if raw, ok := m["runs"]; ok {
		if err := json.Unmarshal(raw, &runs); err != nil {
			return nil, err
		}
	}
	thanks, err := json.Marshal(min(max(runs, 0)*thanksPerRun, maxThanks))
	if err != nil {
		return nil, err
	}
	m["starlight"], m["lifetime"] = thanks, thanks
	return json.Marshal(m)
}

// cleared reports whether the player has beaten chapter id's final boss.
func (p *profile) cleared(id string) bool {
	_, ok := p.Cleared[id]
	return ok
}

// unlocked reports whether chapter ch of d is open: the first always is, and each other once the one before it is cleared.
func (p *profile) unlocked(d *sim.Data, ch int) bool {
	return ch <= 0 || ch < len(d.ChapterIDs) && p.cleared(d.ChapterIDs[ch-1])
}

// clear marks chapter id cleared, keeping a higher level it was cleared at before, and reports whether this is its first clear.
func (p *profile) clear(id string) bool {
	if p.cleared(id) {
		return false
	}
	if p.Cleared == nil {
		p.Cleared = map[string]int{}
	}
	p.Cleared[id] = 0
	return true
}

// bestOf returns the best runs of chapter id, best first.
func (p *profile) bestOf(id string) []score {
	var out []score
	for _, s := range p.Best {
		if s.Chapter == id {
			out = append(out, s)
		}
	}
	return out
}

// fullVolume is the volume a new profile starts with, in percent.
const fullVolume = 100

// newProfile returns the profile of a player who has never played: full volumes, nothing else set.
func newProfile() profile { return profile{Music: fullVolume, Sound: fullVolume} }

// migrateProfile2 upgrades a version 2 profile to version 3. Version 2 had a sound switch for everything, soundOff, where version 3 has a volume each for the music and the sound effects: a profile with the sound off keeps it off as both volumes at 0, any other starts at full volume.
func migrateProfile2(data json.RawMessage) (json.RawMessage, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	var off bool
	if raw, ok := m["soundOff"]; ok {
		if err := json.Unmarshal(raw, &off); err != nil {
			return nil, err
		}
	}
	delete(m, "soundOff")
	vol := json.RawMessage("100")
	if off {
		vol = json.RawMessage("0")
	}
	m["music"], m["sound"] = vol, vol
	return json.Marshal(m)
}

// record adds s to the best runs of its chapter and reports whether it is that chapter's new best.
func (p *profile) record(s score) bool {
	mine := p.bestOf(s.Chapter)
	first := len(mine) == 0 || s.better(mine[0])
	p.Best = append(p.Best, s)
	sortBest(p.Best)
	p.Best = trimBest(p.Best, maxBest)
	return first
}

// trimBest keeps the first n runs of each chapter in best, which is in order, best first.
func trimBest(best []score, n int) []score {
	kept := map[string]int{}
	return slices.DeleteFunc(best, func(s score) bool {
		kept[s.Chapter]++
		return kept[s.Chapter] > n
	})
}

// profileUnreadableSlot is the slot an unreadable profile's raw copies are kept in before the game starts afresh, so the player's data can still be recovered by hand; its backup copy, if any, goes to profileUnreadableSlot + "-backup".
const profileUnreadableSlot = "profile-unreadable"

// errProfileReadOnly is what save returns when the session may not write the profile: the stored one was written by a newer version of the game, or could not be set aside before starting afresh.
var errProfileReadOnly = errors.New("profile: read-only this session; the stored profile is kept as it is")

// profileStore saves the profile to a save.Store, a versioned JSON slot in the app's storage on every platform.
type profileStore struct {
	backend save.Backend
	store   *save.Store
	// data is what load keeps the meta progression within: the characters and the upgrades there are.
	data *sim.Data
	// readOnly is set by load when the stored profile must not be overwritten: the session plays with what it loaded, and save writes nothing.
	readOnly bool
}

func newProfileStore(storage core.Storage, d *sim.Data) *profileStore {
	backend := save.StorageBackend(storage, profilePrefix)
	return &profileStore{backend: backend, data: d, store: save.NewStore(backend, save.WithVersion(profileVersion), save.WithMigration(1, migrateProfile1(d)), save.WithMigration(2, migrateProfile2), save.WithMigration(3, migrateProfile3), save.WithMigration(4, migrateProfile4), save.WithMigration(5, migrateProfile5))}
}

// migrateProfile4 upgrades a version 4 profile to version 5. Version 4's best runs were runs of the single map, before the chapters, which no chapter's scores can be compared with: they join legacyBest after the fifteen-minute runs, kept but not shown. A player with a clear among them, or among the fifteen-minute runs, beat the colossus at the end of that map, so every chapter opens for them: the courtyard and the forest count as cleared, the ruins, whose final boss is still the colossus, not. The settings and the hints carry over untouched.
func migrateProfile4(data json.RawMessage) (json.RawMessage, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	var legacy, best []score
	for key, to := range map[string]*[]score{"legacyBest": &legacy, "best": &best} {
		if raw, ok := m[key]; ok {
			if err := json.Unmarshal(raw, to); err != nil {
				return nil, err
			}
		}
	}
	delete(m, "best")
	if len(best) > 0 {
		legacy = append(legacy, best...)
		raw, err := json.Marshal(legacy)
		if err != nil {
			return nil, err
		}
		m["legacyBest"] = raw
	}
	if slices.ContainsFunc(legacy, func(s score) bool { return s.Cleared }) {
		m["cleared"] = json.RawMessage(`{"courtyard":0,"forest":0}`)
	}
	return json.Marshal(m)
}

// migrateProfile3 upgrades a version 3 profile to version 4. Version 3's best runs were runs of fifteen minutes, scored up to 36000; version 4's are runs of ten, scored up to 24000, so the old ones would sit above every new run for good: they move to legacyBest, kept but not shown. The settings and the hints carry over untouched.
func migrateProfile3(data json.RawMessage) (json.RawMessage, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if best, ok := m["best"]; ok {
		m["legacyBest"] = best
		delete(m, "best")
	}
	return json.Marshal(m)
}

// migrateProfile1 upgrades a version 1 profile to version 2: it scores the best runs saved before runs had a score, from their survival time and furthest tier as d scores them now in its first chapter, and puts them in the order scores give. Later migrations move them to legacyBest, where their scores are not shown. The other fields pass through untouched.
func migrateProfile1(d *sim.Data) save.Migration {
	return func(raw json.RawMessage) (json.RawMessage, error) {
		var doc map[string]json.RawMessage
		if err := json.Unmarshal(raw, &doc); err != nil {
			return nil, err
		}
		b, ok := doc["best"]
		if !ok {
			return raw, nil
		}
		var best []score
		if err := json.Unmarshal(b, &best); err != nil {
			return nil, err
		}
		for i := range best {
			best[i].Points = d.RunScore(0, best[i].Ticks, best[i].Tier)
		}
		sortBest(best)
		out, err := json.Marshal(best)
		if err != nil {
			return nil, err
		}
		doc["best"] = out
		return json.Marshal(doc)
	}
}

// load returns the saved profile, or a fresh one when there is none or it cannot be used, with the error that made it fresh so the game still starts:
//   - a profile from a newer version of the game (or one this build has no migration for) is left untouched: the store turns read-only for the session and the game plays with defaults;
//   - any other unreadable profile is copied raw to profileUnreadableSlot first, and the game starts afresh over it; if that copy fails, the store turns read-only instead, so nothing is lost.
func (s *profileStore) load() (profile, error) {
	p := newProfile()
	err := s.store.Load(profileSlot, &p)
	switch {
	case err == nil:
	case errors.Is(err, save.ErrNotFound):
		err = nil
	case errors.Is(err, save.ErrFutureVersion), errors.Is(err, save.ErrMissingMigration):
		p = newProfile()
		s.readOnly = true
		err = fmt.Errorf("the stored profile is from another version of the game; playing with defaults and leaving it untouched: %w", err)
	default:
		p = newProfile()
		if berr := s.setAside(); berr != nil {
			s.readOnly = true
			err = fmt.Errorf("the stored profile is unreadable and could not be set aside (%w); playing with defaults and leaving it untouched: %w", berr, err)
		} else {
			err = fmt.Errorf("the stored profile is unreadable; set it aside in slot %q and started afresh: %w", profileUnreadableSlot, err)
		}
	}
	// A save edited by hand may hold anything: keep the volumes in range and only plausible runs.
	p.Music, p.Sound = min(max(p.Music, 0), fullVolume), min(max(p.Sound, 0), fullVolume)
	implausible := func(s score) bool { return s.Ticks < 0 || s.Kills < 0 || s.Knockouts < 0 || s.Tier < 0 || s.Points < 0 }
	p.Best = trimBest(slices.DeleteFunc(p.Best, implausible), maxBest)
	p.LegacyBest = slices.DeleteFunc(p.LegacyBest, implausible)
	if len(p.LegacyBest) > maxLegacy {
		p.LegacyBest = p.LegacyBest[:maxLegacy]
	}
	s.clampMeta(&p)
	return p, err
}

// clampMeta keeps p's meta progression to what the game has: no starlight below zero, only the upgrades there are at ranks they have, only the characters there are, the first not listed, each once, and a pick and a second weapon that exist.
func (s *profileStore) clampMeta(p *profile) {
	d := s.data
	p.Starlight, p.Lifetime = max(p.Starlight, 0), max(p.Lifetime, 0)
	for id, n := range p.Upgrades {
		u, ok := d.Upgrade(id)
		switch {
		case !ok || n <= 0:
			delete(p.Upgrades, id)
		case n > u.Ranks():
			p.Upgrades[id] = u.Ranks()
		}
	}
	if len(p.Upgrades) == 0 {
		p.Upgrades = nil
	}
	var heroes []string
	for _, skin := range p.Heroes {
		if _, ok := d.Character(skin); ok && skin != d.Characters[0].Skin && !slices.Contains(heroes, skin) {
			heroes = append(heroes, skin)
		}
	}
	p.Heroes = heroes
	if !p.owns(d, p.Hero) {
		p.Hero = ""
	}
	if _, ok := sim.WeaponKindByID(p.Extra); !ok {
		p.Extra = ""
	}
}

// setAside copies the profile slot's raw primary and backup copies, whichever exist, to profileUnreadableSlot, before a fresh profile is saved over them.
func (s *profileStore) setAside() error {
	copies := [...]struct {
		read func(string) ([]byte, error)
		to   string
	}{
		{s.backend.Read, profileUnreadableSlot},
		{s.backend.ReadBackup, profileUnreadableSlot + "-backup"},
	}
	for _, c := range copies {
		raw, err := c.read(profileSlot)
		if errors.Is(err, save.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		if err := s.backend.Write(c.to, raw); err != nil {
			return err
		}
	}
	return nil
}

// save writes p to the profile slot, or returns errProfileReadOnly without writing when load made the store read-only.
func (s *profileStore) save(p profile) error {
	if s.readOnly {
		return errProfileReadOnly
	}
	return s.store.Save(profileSlot, p)
}
