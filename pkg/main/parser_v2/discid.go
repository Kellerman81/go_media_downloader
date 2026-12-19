package parser_v2

import (
	"cmp"
	"crypto/sha1" //nolint:gosec // SHA1 is mandated by the MusicBrainz DiscID specification; not used for security
	"encoding/base64"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// discIDBase64Replacer applies MusicBrainz base64 substitutions: + → .  / → _  = → -.
var discIDBase64Replacer = strings.NewReplacer("+", ".", "/", "_", "=", "-")

// CalculateDiscID computes a MusicBrainz DiscID from a list of audio files.
// It reads the duration from each file's tags and derives sector offsets using
// the standard CD sector rate (75 sectors/second) with a 150-sector lead-in.
//
// The algorithm is specified at https://musicbrainz.org/doc/Disc_ID_Calculation
//
// Note: This is an approximation — sector offsets computed from encoded audio
// durations may differ slightly from the original CD TOC. It works best for
// lossless rips (FLAC via EAC/dBpoweramp) where durations are accurate.
// Files must be provided in track order (or have TrackNumber tags set).
func CalculateDiscID(files []string) (string, error) {
	if len(files) < 2 {
		return "", fmt.Errorf("DiscID requires at least 2 tracks (got %d)", len(files))
	}

	entries := make([]discIDTrack, 0, len(files))

	for fileIndex := range files {
		info := ReadTagsForFirstFile([]string{files[fileIndex]})
		if info == nil || info.Runtime == 0 {
			return "", fmt.Errorf("could not read duration from %s", files[fileIndex])
		}

		sectors := int64(math.Round(info.Runtime.Seconds() * 75))
		if sectors <= 0 {
			return "", fmt.Errorf("invalid duration for %s", files[fileIndex])
		}

		entries = append(entries, discIDTrack{
			discNum:  info.DiscNumber,
			trackNum: info.TrackNumber,
			sectors:  sectors,
		})
	}

	return discIDFromTracks(entries)
}

type discIDTrack struct {
	discNum  int
	trackNum int
	sectors  int64 // duration in CD sectors (75/sec)
}

// discIDFromTracks computes the DiscID from per-track disc/track numbers and
// durations in CD sectors.
func discIDFromTracks(entries []discIDTrack) (string, error) {
	// A DiscID identifies one physical disc. For a multi-disc folder use the
	// first disc only: mixing discs interleaves per-disc track numbers and
	// sums every disc into one leadout, which can never match a real TOC.
	firstDisc := 0
	multiDisc := false

	for entryIndex := range entries {
		switch d := entries[entryIndex].discNum; {
		case d <= 0:
		case firstDisc == 0:
			firstDisc = d
		case d != firstDisc:
			multiDisc = true
			firstDisc = min(firstDisc, d)
		}
	}

	if multiDisc {
		kept := entries[:0]
		for entryIndex2 := range entries {
			if entries[entryIndex2].discNum == firstDisc {
				kept = append(kept, entries[entryIndex2])
			}
		}

		entries = kept
		if len(entries) < 2 {
			return "", fmt.Errorf(
				"DiscID requires at least 2 tracks on disc %d (got %d)",
				firstDisc,
				len(entries),
			)
		}
	}

	if len(entries) > 99 {
		return "", fmt.Errorf("too many tracks: %d (max 99 for DiscID)", len(entries))
	}

	// Sort by track number only when EVERY entry has one - checking just
	// entries[0] let a single untagged/zero TrackNumber elsewhere in the set
	// (a common real-world case for imperfect rips) sort as track "0" ahead
	// of everything else, corrupting the cumulative offsets below with no
	// error surfaced. Otherwise keep file order, as intended.
	allTagged := true

	for entryIndex3 := range entries {
		if entries[entryIndex3].trackNum <= 0 {
			allTagged = false
			break
		}
	}

	if allTagged {
		slices.SortFunc(entries, func(a, b discIDTrack) int {
			return cmp.Compare(a.trackNum, b.trackNum)
		})
	}

	// Compute cumulative sector offsets.
	// Track 1 starts at sector 150 (2-second standard CD lead-in).
	const leadIn int64 = 150

	offsets := make([]int64, len(entries))

	offsets[0] = leadIn

	for entryIndex4 := 1; entryIndex4 < len(entries); entryIndex4++ {
		offsets[entryIndex4] = offsets[entryIndex4-1] + entries[entryIndex4-1].sectors
	}

	// Leadout = last track offset + last track length.
	leadout := offsets[len(entries)-1] + entries[len(entries)-1].sectors

	// Build the 804-character SHA1 input string:
	//   2 hex  — first track number
	//   2 hex  — last track number
	//   8 hex  — offset[0] = leadout
	//   8 hex × 99 — offsets[1..N] for existing tracks, "00000000" for the rest
	buf := logger.PlAddBuffer.Get()
	defer logger.PlAddBuffer.Put(buf)

	buf.WriteHex2(1)
	buf.WriteHex2(byte(len(entries))) //nolint:gosec // CD spec: ≤99 tracks, always fits in byte
	buf.WriteHex8(
		uint32(leadout),
	)

	for iteration := range 99 {
		if iteration < len(entries) {
			buf.WriteHex8(uint32(offsets[iteration])) //nolint:gosec // CD frame offset fits in uint32
		} else {
			buf.WriteString("00000000")
		}
	}

	// SHA1 is required by the MusicBrainz DiscID specification (not used for security).
	h := sha1.Sum(buf.Bytes()) //nolint:gosec
	enc := base64.StdEncoding.EncodeToString(h[:])

	enc = discIDBase64Replacer.Replace(enc)

	return enc, nil
}
