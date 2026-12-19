package view

import (
	"fmt"
	"log"
	"math"
	"time"

	"github.com/nsgo-dev/nsgo-game/pkg/project"
	"github.com/nsgo-dev/nsgo-game/pkg/sound"
	"github.com/nsgo-dev/nsgo/audio"
	"github.com/nsgo-dev/nsgo/core"
)

// The mixer buses game.yaml configures.
const (
	sfxBus   = "sfx"
	musicBus = "music"
)

// themeFile is the theme's path under resources/.
const themeFile = "audio/theme.m4a"

// musicFade is how long the theme takes to fade in or out.
const musicFade = 800 * time.Millisecond

// sfx names one sound effect.
type sfx uint8

const (
	sfxHit sfx = iota
	sfxHeavy
	sfxClang
	sfxPickup
	sfxLevelUp
	sfxHurt
	sfxZap
	sfxSwish
	sfxChest
	sfxLose
	// sfxWin is the victory fanfare's note: the level-up chime again, its own voice so the notes of the rising arpeggio (winStinger) overlap and never wait on a level-up's gap.
	sfxWin
	// sfxDash is a dash's whoosh: the swish again, its own voice so it never waits on a kill's.
	sfxDash
	// sfxTick, sfxChime, sfxSparkle and sfxWhoosh are the result card's: the count-up's tick (played a little lower, also the offer's countdown in its last seconds), the score landing, a new record or a top place on a board, and the card's entrance. They are synthesized (synth.go).
	sfxTick
	sfxChime
	sfxSparkle
	sfxWhoosh
	// sfxShatter is a weapon item shattering against a higher-level one, set apart from the clang of a bounce. It is synthesized (synth.go).
	sfxShatter
	numSfx
)

// effectSpec is one effect's file, its loudness as CREDITS.md measured it, how loud it should sit in the mix relative to the others, how many may overlap, and the least time between two plays. An effect synthesized in code has no file but synth, which makes its samples.
type effectSpec struct {
	file  string
	lufs  float64
	level float64
	limit int
	gap   time.Duration
	synth func() []float64
}

var effectSpecs = [numSfx]effectSpec{
	sfxHit:     {"audio/hit.wav", -17.7, 0.55, 3, 60 * time.Millisecond, nil},
	sfxHeavy:   {"audio/heavy.wav", -20.7, 0.9, 2, 120 * time.Millisecond, nil},
	sfxClang:   {"audio/clang.wav", -16.8, 0.95, 2, 150 * time.Millisecond, nil},
	sfxPickup:  {"audio/pickup.wav", -15.6, 0.6, 3, 50 * time.Millisecond, nil},
	sfxLevelUp: {"audio/levelup.wav", -14.1, 0.9, 1, 400 * time.Millisecond, nil},
	sfxHurt:    {"audio/hurt.wav", -14.9, 0.8, 2, 200 * time.Millisecond, nil},
	sfxZap:     {"audio/zap.wav", -14.8, 0.45, 2, 180 * time.Millisecond, nil},
	sfxSwish:   {"audio/swish.wav", -18.4, 0.45, 2, 90 * time.Millisecond, nil},
	sfxChest:   {"audio/chest.wav", -18.5, 0.95, 1, 300 * time.Millisecond, nil},
	sfxLose:    {"audio/lose.wav", -11.1, 1, 1, time.Second, nil},
	sfxWin:     {"audio/levelup.wav", -14.1, 1, 4, 0, nil},
	sfxDash:    {"audio/swish.wav", -18.4, 0.7, 2, 80 * time.Millisecond, nil},
	sfxTick:    {"", -12.9, 0.3, 3, 45 * time.Millisecond, synthTick},
	sfxChime:   {"", -14.4, 0.8, 1, 300 * time.Millisecond, synthChime},
	sfxSparkle: {"", -12.9, 0.85, 2, 400 * time.Millisecond, synthSparkle},
	sfxWhoosh:  {"", -11.0, 0.6, 1, 300 * time.Millisecond, synthWhoosh},
	sfxShatter: {"", -18.0, 1, 2, 120 * time.Millisecond, synthShatter},
}

// mixLoudness is the loudness every effect is brought to before its level applies.
const mixLoudness = -20.0

// volume returns the voice volume that plays s at its level in the mix.
func (s effectSpec) volume() float32 {
	return float32(min(1, math.Pow(10, (mixLoudness-s.lufs)/20)*s.level))
}

// sounds plays the theme and the effects through a mixer whose buses game.yaml sets.
type sounds struct {
	mixer *sound.Mixer
	// levels are the volumes game.yaml gives the music and sfx buses, which the player's volumes scale.
	levels  [2]float32
	music   *sound.Music
	effects [numSfx]*sound.Effect
	last    [numSfx]time.Duration
	// now is the game's own clock, which the gaps between plays are measured on.
	now time.Duration
}

// newSounds makes the mixer and the theme's music; loadEffects loads the effects.
func newSounds(cx *core.Scope, proj *project.File) *sounds {
	s := &sounds{mixer: sound.NewMixer(cx, "orbitacademy.sound"), levels: [2]float32{1, 1}}
	proj.ConfigureMixer(s.mixer)
	if proj.Audio != nil {
		for _, b := range proj.Audio.Buses {
			for i, name := range [2]string{musicBus, sfxBus} {
				if b.Name == name && b.Volume != nil {
					s.levels[i] = *b.Volume
				}
			}
		}
	}
	s.music = s.mixer.Music(musicBus)
	s.music.Loop = true
	return s
}

// loadEffects loads every effect under cx. A sound that fails to load is logged and stays silent; the game plays on without it. The title loads them after its asset sets, which a run cannot start without (loadRest).
func (s *sounds) loadEffects(cx *core.Scope) {
	for i := range numSfx {
		spec := effectSpecs[i]
		src, name := audio.Source{URI: "asset:" + spec.file}, spec.file
		if spec.synth != nil {
			data, err := sound.EncodeWAV(spec.synth(), synthRate, 1)
			if err != nil {
				log.Printf("orbitacademy: synthesized sound %d did not encode: %v", i, err)
				continue
			}
			src, name = audio.Source{Data: data}, fmt.Sprintf("synthesized sound %d", i)
		}
		audio.LoadSound(cx, src, func(snd *audio.Sound, err error) {
			if err != nil {
				log.Printf("orbitacademy: sound %s did not load: %v", name, err)
				return
			}
			s.effects[i] = s.mixer.Effect(snd, sfxBus, spec.limit)
		})
	}
}

// advance moves the sounds' clock on by dt.
func (s *sounds) advance(dt time.Duration) { s.now += dt }

// play plays effect e, unless it played less than its gap ago; rate varies the pitch.
func (s *sounds) play(e sfx, rate float32) {
	spec := effectSpecs[e]
	if s.last[e] != 0 && s.now-s.last[e] < spec.gap {
		return
	}
	fx := s.effects[e]
	if fx == nil {
		return
	}
	s.last[e] = s.now
	fx.Play(audio.Voice{Volume: spec.volume(), Rate: rate})
}

// startMusic fades the theme in, and stopMusic fades it out.
func (s *sounds) startMusic() {
	s.music.Play(audio.Source{URI: "asset:" + themeFile}, musicFade)
}

func (s *sounds) stopMusic() { s.music.Stop(musicFade) }

// setVolumes sets the music and the sound effects to the player's volumes, in percent of game.yaml's mix. The master stays at full: the version before the volumes turned the sound off with it, and the mixer keeps what it was last set to.
func (s *sounds) setVolumes(music, sfx int) {
	if err := s.mixer.SetMaster(1); err != nil {
		log.Printf("orbitacademy: keeping the master volume: %v", err)
	}
	for i, v := range [2]struct {
		bus     string
		percent int
	}{{musicBus, music}, {sfxBus, sfx}} {
		if err := s.mixer.SetVolume(v.bus, s.levels[i]*float32(v.percent)/100); err != nil {
			log.Printf("orbitacademy: keeping the %s volume: %v", v.bus, err)
		}
	}
}

// pause pauses or resumes the effects with the game.
func (s *sounds) pause(paused bool) { s.mixer.SetPaused(paused) }
