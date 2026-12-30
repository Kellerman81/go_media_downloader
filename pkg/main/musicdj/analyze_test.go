package musicdj

import (
	"errors"
	"math"
	"math/rand/v2"
	"testing"
)

// beatTrack is audio with a drum hit on every beat over a chord.
func beatTrack(bpm, level float64, notes ...float64) []float64 {
	rng := rand.New(rand.NewPCG(1, 2))
	out := make([]float64, 40*sampleRate)
	beat := 60 / bpm * sampleRate

	for i := range out {
		for _, hz := range notes {
			out[i] += level * 0.2 * math.Sin(2*math.Pi*hz*float64(i)/sampleRate)
		}

		at := math.Mod(float64(i), beat)
		out[i] += level * math.Exp(-at/400) * (rng.Float64() - 0.5)
	}

	return out
}

func TestFromSamples(t *testing.T) {
	for _, bpm := range []float64{80, 100, 120, 128} {
		s, err := FromSamples(beatTrack(bpm, 0.6, 261.63, 329.63, 392.00))
		if err != nil {
			t.Fatal(err)
		}

		if tempoGap(s.BPM, bpm) > 0.25 {
			t.Errorf("%v BPM found as %v", bpm, s.BPM)
		}

		if s.Key != 0 {
			t.Errorf("C major found as key %d", s.Key)
		}
	}

	// A minor: A C E.
	minor, err := FromSamples(beatTrack(100, 0.3, 220, 261.63, 329.63))
	if err != nil || minor.Key != 21 {
		t.Errorf("A minor: %+v %v", minor, err)
	}

	loud, _ := FromSamples(beatTrack(120, 0.9, 220))

	calm := make([]float64, 40*sampleRate)
	for i := range calm {
		calm[i] = 0.05 * math.Sin(2*math.Pi*220*float64(i)/sampleRate)
	}

	quiet, err := FromSamples(calm)
	if err != nil || quiet.Energy >= loud.Energy-30 {
		t.Errorf("energy: calm %v, loud %v, %v", quiet, loud.Energy, err)
	}

	for _, n := range []int{0, sampleRate, 20 * sampleRate} { // none, short, silence
		if _, err := FromSamples(make([]float64, n)); !errors.Is(err, ErrTooShort) {
			t.Errorf("%d samples: %v", n, err)
		}
	}
}
