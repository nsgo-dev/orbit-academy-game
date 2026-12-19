package view

import (
	"math"

	"github.com/nsgo-dev/nsgo-game/pkg/sound"
)

// The result card's sounds are synthesized here rather than shipped as files: a few short tones and a breath of noise cost a few lines of code where files would cost downloads on the web. Each returns mono samples at synthRate, peak-normalized to -1 dBFS as the shipped effects are (CREDITS.md), the same on every call.

// synthRate is the sample rate of the synthesized sounds.
const synthRate = 44100

// partial is one sine of a bell: its frequency as a ratio of the note's, its level and how fast it dies away (the time to fall to 1/e), in seconds.
type partial struct{ ratio, level, decay float64 }

// bell is the card's glassy bell: a struck crystal's inharmonic partials over a fundamental, the upper ones dying first.
var bell = []partial{{1, 1, 0.42}, {2, 0.42, 0.26}, {2.76, 0.3, 0.19}, {4.07, 0.16, 0.12}, {5.4, 0.09, 0.08}}

// addBell mixes a bell note of freq Hz into out, starting at start seconds, at level.
func addBell(out []float64, freq, start, level float64) {
	first := int(start * synthRate)
	for i := first; i < len(out); i++ {
		t := float64(i-first) / synthRate
		// A 2 ms attack keeps the strike from clicking.
		v := 0.0
		for _, p := range bell {
			v += p.level * math.Exp(-t/p.decay) * math.Sin(2*math.Pi*freq*p.ratio*t)
		}
		out[i] += level * min(1, t/0.002) * v
	}
}

// noise is a small deterministic white noise source (xorshift), so a synthesized sound is the same on every call.
type noise uint64

func (n *noise) next() float64 {
	x := uint64(*n)
	x ^= x << 13
	x ^= x >> 7
	x ^= x << 17
	*n = noise(x)
	return float64(x>>11)/float64(1<<52) - 1
}

// finish fades the end of out over its last fade seconds and brings its peak to -1 dBFS.
func finish(out []float64, fade float64) []float64 {
	n := min(len(out), int(fade*synthRate))
	for i := range n {
		out[len(out)-1-i] *= float64(i) / float64(n)
	}
	peak := 0.0
	for _, v := range out {
		peak = max(peak, math.Abs(v))
	}
	if peak > 0 {
		k := math.Pow(10, -1.0/20) / peak
		for i := range out {
			out[i] *= k
		}
	}
	return out
}

// synthTick is the count-up's tick: a short, bright tap, played faster as the count climbs.
func synthTick() []float64 {
	out := make([]float64, int(0.05*synthRate))
	n := noise(0x9e3779b97f4a7c15)
	for i := range out {
		t := float64(i) / synthRate
		env := min(1, t/0.0008) * math.Exp(-t/0.007)
		out[i] = env * (math.Sin(2*math.Pi*2650*t) + 0.35*math.Sin(2*math.Pi*5300*t) + 0.25*n.next()*math.Exp(-t/0.002))
	}
	return finish(out, 0.01)
}

// synthChime is the score landing: a bell on E6 with its fifth struck just after, in a little room.
func synthChime() []float64 {
	out := make([]float64, int(1.1*synthRate))
	addBell(out, 1318.5, 0, 1)
	addBell(out, 1975.5, 0.035, 0.55)
	sound.ProcessSamples(out, synthRate, 1, sound.Reverb(0.45, 0.5, 0.22))
	return finish(out, 0.25)
}

// synthSparkle is a new record's sparkle: a quick climb of bells over a C major chord (C6 E6 G6 C7 E7) with a shimmer of bright noise above it, in a larger room.
func synthSparkle() []float64 {
	out := make([]float64, int(1.5*synthRate))
	for i, f := range []float64{1046.5, 1318.5, 1568, 2093, 2637} {
		addBell(out, f, float64(i)*0.06, 0.8-0.08*float64(i))
	}
	shimmer := make([]float64, len(out))
	n := noise(0x2545f4914f6cdd1d)
	for i := range shimmer {
		t := float64(i) / synthRate
		// The shimmer swells with the climb and trembles as it fades.
		env := min(1, t/0.25) * math.Exp(-max(0, t-0.25)/0.35) * (0.75 + 0.25*math.Sin(2*math.Pi*11*t))
		shimmer[i] = 0.5 * env * n.next()
	}
	sound.ProcessSamples(shimmer, synthRate, 1, sound.HighPass(6500, 0.7))
	for i := range out {
		out[i] += shimmer[i]
	}
	sound.ProcessSamples(out, synthRate, 1, sound.Reverb(0.7, 0.45, 0.3))
	return finish(out, 0.3)
}

// synthWhoosh is the card's entrance: a breath of noise through a band-pass that sweeps up and settles, swelling then fading.
func synthWhoosh() []float64 {
	const length = 0.5
	out := make([]float64, int(length*synthRate))
	n := noise(0xd1b54a32d192ed03)
	// A state-variable filter whose centre moves with the sweep.
	var low, band float64
	for i := range out {
		t := float64(i) / synthRate
		u := t / length
		freq := 350 + 2300*math.Sin(math.Pi*min(1, u*1.25)/2)
		f := 2 * math.Sin(math.Pi*freq/synthRate)
		const damp = 0.9
		high := n.next() - low - damp*band
		band += f * high
		low += f * band
		env := math.Pow(math.Sin(math.Pi*min(1, u)), 1.6)
		out[i] = env * band
	}
	return finish(out, 0.05)
}

// synthShatter is a weapon item shattering against a higher-level one: a cracking snap of noise and a low thump, then a spray of glassy tinkles (pairs of inharmonic partials, denser at first) over a hiss of fragments, set apart from the bounce's metal clang.
func synthShatter() []float64 {
	out := make([]float64, int(0.75*synthRate))
	n := noise(0x6a09e667f3bcc909)
	crack := make([]float64, len(out))
	for i := range synthRate * 18 / 1000 {
		t := float64(i) / synthRate
		crack[i] = 0.9 * n.next() * math.Exp(-t/0.006)
	}
	for i := range out {
		t := float64(i) / synthRate
		crack[i] += 0.16 * n.next() * math.Exp(-t/0.12)
	}
	sound.ProcessSamples(crack, synthRate, 1, sound.HighPass(1200, 0.7))
	phase := 0.0
	for i := range out {
		t := float64(i) / synthRate
		// The thump falls from 140 Hz to 70 Hz as it dies away.
		phase += 2 * math.Pi * (70 + 70*math.Exp(-t/0.05)) / synthRate
		out[i] = crack[i] + 0.55*math.Sin(phase)*math.Exp(-t/0.06)
	}
	uniform := func(lo, hi float64) float64 { return lo + (hi-lo)*(n.next()+1)/2 }
	for range 26 {
		u := uniform(0, 1)
		start := 0.004 + 0.35*u*u
		f, ratio := uniform(2400, 7500), uniform(1.47, 2.76)
		decay := uniform(0.025, 0.075)
		level := uniform(0.18, 0.4) * math.Exp(-start/0.25)
		first := int(start * synthRate)
		for i := first; i < min(len(out), first+int(6*decay*synthRate)); i++ {
			t := float64(i-first) / synthRate
			out[i] += level * min(1, t/0.0008) * math.Exp(-t/decay) * (math.Sin(2*math.Pi*f*t) + 0.5*math.Sin(2*math.Pi*f*ratio*t))
		}
	}
	// A 3 ms fade-in keeps the snap from clicking.
	for i := range synthRate * 3 / 1000 {
		out[i] *= float64(i) / (0.003 * synthRate)
	}
	return finish(out, 0.03)
}
