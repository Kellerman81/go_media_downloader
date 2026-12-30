// Package musicdj finds out how songs sound (tempo, energy, key, a sound
// profile) and puts songs in an order that flows, the way a DJ would.
// It knows nothing of the library: package api picks the songs.
package musicdj

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"math/cmplx"
	"os/exec"
	"strconv"
	"time"
)

const (
	sampleRate  = 11025
	listenFor   = 60  // seconds of a song that are analysed
	minSeconds  = 10  // less audio isn't enough for a tempo
	frameSize   = 512 // 46 ms, for the rhythm and the sound
	frameHop    = 128 // 12 ms
	keyFrame    = 4096
	bands       = 16
	ProfileSize = 2 * bands
	KeyUnknown  = -1

	decodeTimeout = 2 * time.Minute
)

// ErrTooShort is a file with too little audio to analyse.
var ErrTooShort = errors.New("too little audio")

// Sound is how a song sounds.
type Sound struct {
	BPM    float64
	Energy float64 // 0 calm .. 100 powerful
	Key    int     // 0-11 C..B major, 12-23 C..B minor, KeyUnknown
	// Profile is the timbre: the mean level of each frequency band and how
	// much it varies, 0-255.
	Profile [ProfileSize]byte
}

// Analyze decodes a minute from the middle of a song with ffmpeg and
// analyses it. seconds is the song's length, 0 when it isn't known.
func Analyze(ctx context.Context, ffmpeg, file string, seconds float64) (*Sound, error) {
	start := max(0, (seconds-listenFor)/2)

	samples, err := decode(ctx, ffmpeg, file, start)
	if err == nil && len(samples) < minSeconds*sampleRate && start > 0 {
		// The length was wrong.
		samples, err = decode(ctx, ffmpeg, file, 0)
	}

	if err != nil {
		return nil, err
	}

	return FromSamples(samples)
}

func decode(ctx context.Context, ffmpeg, file string, start float64) ([]float64, error) {
	ctx, cancel := context.WithTimeout(ctx, decodeTimeout)
	defer cancel()

	out, err := exec.CommandContext(
		ctx, ffmpeg, "-nostdin", "-hide_banner", "-loglevel", "error", "-threads", "1",
		"-ss", strconv.FormatFloat(start, 'f', 1, 64), "-t", strconv.Itoa(listenFor),
		"-i", file, "-map", "0:a:0", "-ac", "1", "-ar", strconv.Itoa(sampleRate), "-f", "s16le", "-",
	).Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	// A damaged file can end with an error after enough audio.
	if err != nil && len(out) < 2*minSeconds*sampleRate {
		return nil, fmt.Errorf("ffmpeg: %w", err)
	}

	samples := make([]float64, len(out)/2)
	for i := range samples {
		samples[i] = float64(int16(binary.LittleEndian.Uint16(out[2*i:]))) / 32768
	}

	return samples, nil
}

// FromSamples analyses mono audio of 11025 samples a second.
func FromSamples(samples []float64) (*Sound, error) {
	if len(samples) < minSeconds*sampleRate {
		return nil, ErrTooShort
	}

	var power float64
	for i := range samples {
		power += samples[i] * samples[i]
	}

	loudness := 10 * math.Log10(power/float64(len(samples))+1e-10)
	if loudness < -70 {
		return nil, fmt.Errorf("%w: silence", ErrTooShort)
	}

	levels, bright := bandLevels(samples)
	onsets, punch := onsetCurve(levels)
	s := &Sound{BPM: tempo(onsets), Key: songKey(samples)}

	// Without strong beats a fast tempo is a ballad's counted double.
	if s.BPM > 128 && punch < 0.95 {
		s.BPM /= 2
	}

	s.Energy = energy(loudness, punch, bright)
	s.Profile = profile(levels)

	return s, nil
}

// bandLevels returns the level (dB) of each frequency band per frame, and
// the brightness: the share of the audio above 2 kHz.
func bandLevels(samples []float64) ([][bands]float64, float64) {
	f := newFFT(frameSize)
	edges := bandEdges()
	frames := make([][bands]float64, 0, len(samples)/frameHop)
	split := 2000 * frameSize / sampleRate

	var high, all float64

	for at := 0; at+frameSize <= len(samples); at += frameHop {
		spec := f.power(samples[at : at+frameSize])

		var row [bands]float64

		for b := range bands {
			var sum float64
			for bin := edges[b]; bin < edges[b+1]; bin++ {
				sum += spec[bin]
			}

			row[b] = 10 * math.Log10(sum/float64(edges[b+1]-edges[b])+1e-7)
		}

		for bin := 1; bin < len(spec); bin++ {
			m := math.Sqrt(spec[bin])

			all += m
			if bin >= split {
				high += m
			}
		}

		frames = append(frames, row)
	}

	if all == 0 {
		return frames, 0
	}

	return frames, high / all
}

// bandEdges are the first bins of the bands: narrow in the bass, wide in
// the treble, as the ear hears.
func bandEdges() [bands + 1]int {
	mel := func(hz float64) float64 { return 2595 * math.Log10(1+hz/700) }

	var edges [bands + 1]int

	top := mel(sampleRate / 2)
	for b := range edges {
		hz := 700 * (math.Pow(10, top*float64(b)/bands/2595) - 1)

		edges[b] = max(1, int(hz*frameSize/sampleRate))
		if b > 0 {
			edges[b] = max(edges[b], edges[b-1]+1)
		}
	}

	return edges
}

// onsetCurve is how much louder the bands get per frame (the beats show as
// peaks), without its slow changes, and how strong the beats are.
func onsetCurve(levels [][bands]float64) ([]float64, float64) {
	const lag = 2

	raw := make([]float64, len(levels))

	for i := lag; i < len(levels); i++ {
		for b := range bands {
			// Below -50 dB is noise, not a beat.
			raw[i] += max(0, max(levels[i][b], -50)-max(levels[i-lag][b], -50))
		}

		raw[i] /= bands
	}

	var strength float64
	for i := range raw {
		strength += raw[i]
	}

	if len(raw) > 0 {
		strength /= float64(len(raw))
	}

	const around = 43 // half a second to each side

	out := make([]float64, len(raw))
	sum, n := 0.0, 0

	for i := range min(around, len(raw)) {
		sum += raw[i]
		n++
	}

	for i := range raw {
		if i+around < len(raw) {
			sum += raw[i+around]
			n++
		}

		if i-around-1 >= 0 {
			sum -= raw[i-around-1]
			n--
		}

		out[i] = max(0, raw[i]-sum/float64(n))
	}

	return out, strength
}

const (
	minBPM = 60.0
	maxBPM = 200.0
)

// tempo is the beats per minute at which the onset curve repeats best,
// judged over four beats, with a preference for the usual tempos.
func tempo(onsets []float64) float64 {
	const perMinute = 60.0 * sampleRate / frameHop

	limit := min(int(math.Ceil(4*perMinute/minBPM))+2, len(onsets)/2)
	ac := make([]float64, limit)

	for lag := range ac {
		var sum float64
		for i := 0; i+lag < len(onsets); i++ {
			sum += onsets[i] * onsets[i+lag]
		}

		ac[lag] = sum / float64(len(onsets)-lag)
	}

	if len(ac) == 0 || ac[0] == 0 {
		return 0
	}

	at := func(lag float64) float64 {
		i := int(lag)
		if i+1 >= len(ac) {
			return 0
		}

		part := lag - float64(i)

		return ac[i]*(1-part) + ac[i+1]*part
	}

	best, bestScore := 0.0, 0.0

	for bpm := minBPM; bpm <= maxBPM; bpm += 0.25 {
		beat := perMinute / bpm
		score := at(beat) + at(2*beat) + 0.5*at(3*beat) + at(4*beat) + 0.5*at(beat/2)
		off := math.Log2(bpm/118) / 0.8

		if score *= math.Exp(-0.5 * off * off); score > bestScore {
			best, bestScore = bpm, score
		}
	}

	return best
}

// The Krumhansl-Kessler profiles: how much each note belongs to a key.
var (
	majorKey = [12]float64{6.35, 2.23, 3.48, 2.33, 4.38, 4.09, 2.52, 5.19, 2.39, 3.66, 2.29, 2.88}
	minorKey = [12]float64{6.33, 2.68, 3.52, 5.38, 2.60, 3.53, 2.54, 4.75, 3.98, 2.69, 3.34, 3.17}
)

// songKey is the key whose notes match the song's best.
func songKey(samples []float64) int {
	f := newFFT(keyFrame)

	var notes [12]float64

	for at := 0; at+keyFrame <= len(samples); at += keyFrame {
		spec := f.power(samples[at : at+keyFrame])

		var (
			frame [12]float64
			sum   float64
		)

		for bin := 2; bin < len(spec)-1; bin++ {
			hz := float64(bin) * sampleRate / keyFrame
			if hz < 65 || hz > 2100 || spec[bin] < spec[bin-1] || spec[bin] < spec[bin+1] {
				continue
			}

			m := math.Sqrt(spec[bin])
			note := int(math.Round(12*math.Log2(hz/440)))%12 + 9

			frame[(note+12)%12] += m
			sum += m
		}

		if sum > 0 {
			for n := range notes {
				notes[n] += frame[n] / sum
			}
		}
	}

	best, bestScore := KeyUnknown, 0.1

	for root := range 12 {
		if score := correlation(&notes, &majorKey, root); score > bestScore {
			best, bestScore = root, score
		}

		if score := correlation(&notes, &minorKey, root); score > bestScore {
			best, bestScore = root+12, score
		}
	}

	return best
}

func correlation(notes, key *[12]float64, root int) float64 {
	var meanN, meanK float64
	for i := range 12 {
		meanN += notes[i] / 12
		meanK += key[i] / 12
	}

	var nk, nn, kk float64

	for i := range 12 {
		n, k := notes[(i+root)%12]-meanN, key[i]-meanK

		nk += n * k
		nn += n * n
		kk += k * k
	}

	if nn == 0 {
		return 0
	}

	return nk / math.Sqrt(nn*kk)
}

func profile(levels [][bands]float64) [ProfileSize]byte {
	var (
		out      [ProfileSize]byte
		mean, sq [bands]float64
		overall  float64
	)

	n := float64(max(len(levels), 1))

	for i := range levels {
		for b := range bands {
			mean[b] += levels[i][b] / n
			sq[b] += levels[i][b] * levels[i][b] / n
		}
	}

	for b := range bands {
		overall += mean[b] / bands
	}

	for b := range bands {
		out[b] = toByte((mean[b] - overall + 40) / 80)
		out[bands+b] = toByte(math.Sqrt(max(0, sq[b]-mean[b]*mean[b])) / 25)
	}

	return out
}

func toByte(share float64) byte { return byte(math.Round(255 * min(max(share, 0), 1))) }

// fft is a radix-2 FFT of a fixed size with a Hann window.
type fft struct {
	window []float64
	twist  []complex128
	buf    []complex128
	out    []float64
}

func newFFT(size int) *fft {
	f := &fft{
		window: make([]float64, size),
		twist:  make([]complex128, size/2),
		buf:    make([]complex128, size),
		out:    make([]float64, size/2),
	}
	for i := range f.window {
		f.window[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(size))
	}

	for i := range f.twist {
		f.twist[i] = cmplx.Rect(1, -2*math.Pi*float64(i)/float64(size))
	}

	return f
}

// power returns the power spectrum of the samples (len = size). The slice
// is used again by the next call.
func (f *fft) power(samples []float64) []float64 {
	n := len(f.buf)

	for i, j := 0, 0; i < n; i++ {
		f.buf[j] = complex(samples[i]*f.window[i], 0)

		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}

		j |= bit
	}

	for size := 2; size <= n; size <<= 1 {
		half, step := size/2, n/size
		for start := 0; start < n; start += size {
			for k := range half {
				a, b := f.buf[start+k], f.buf[start+k+half]*f.twist[k*step]

				f.buf[start+k], f.buf[start+k+half] = a+b, a-b
			}
		}
	}

	for i := range f.out {
		re, im := real(f.buf[i]), imag(f.buf[i])

		f.out[i] = (re*re + im*im) * 16 / float64(n*n)
	}

	return f.out
}

// energy is 0 (calm) to 100 (powerful) from the loudness (dB), the
// strength of the beats and the brightness. The ranges are where 96% of a
// large library lies.
func energy(loudness, punch, bright float64) float64 {
	part := func(v, from, to float64) float64 { return min(max((v-from)/(to-from), 0), 1) }

	return 100 * (0.3*part(loudness, -24, -9) + 0.45*part(punch, 0.35, 1.6) + 0.25*part(bright, 0.08, 0.45))
}
