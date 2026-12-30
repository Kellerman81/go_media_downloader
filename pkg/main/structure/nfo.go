package structure

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

var (
	nfoImdbRe = regexp.MustCompile(`\b(tt\d{7,9})\b`)
	// nfoTvdbRe: a TheTVDB link or Kodi's <tvdbid> / <uniqueid type="tvdb">.
	nfoTvdbRe = regexp.MustCompile(
		`(?i)thetvdb\.com/(?:\?tab=series&(?:amp;)?id=|series/|dereferrer/series/)(\d+)|<tvdbid>(\d+)</tvdbid>|<uniqueid[^>]*type="tvdb"[^>]*>(\d+)<`,
	)
)

// maxNfoSize skips files too big to be a release's info.
const maxNfoSize = 1 << 20

// idsFromNfo reads the .nfo files beside a movie or episode file for the
// IMDb id (series also the TVDB id) the parsed name lacks, and reports
// whether it found one to look up again.
func idsFromNfo(m *database.ParseInfo, fpath string, isType uint) bool {
	if isType != config.MediaTypeMovie && isType != config.MediaTypeSeries {
		return false
	}

	nfos, _ := filepath.Glob(filepath.Join(filepath.Dir(fpath), "*.[nN][fF][oO]"))

	found := false

	for nfoIndex := range nfos {
		nfo := nfos[nfoIndex]
		text := readNfo(nfo)

		if text == "" {
			continue
		}

		if m.Imdb == "" {
			if id := nfoImdbRe.FindString(text); id != "" {
				m.Imdb, found = id, true
			}
		}

		if isType != config.MediaTypeSeries || m.Tvdb != "" {
			continue
		}

		sm := nfoTvdbRe.FindStringSubmatch(text)
		if sm == nil {
			continue
		}

		ids := sm[1:]
		for idIndex := range ids {
			id := ids[idIndex]
			if id != "" {
				m.Tvdb, found = id, true

				break
			}
		}
	}

	return found
}

// readNfo is an .nfo file's text ("" when unreadable or too big).
func readNfo(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()

	b, err := io.ReadAll(io.LimitReader(f, maxNfoSize+1))
	if err != nil || len(b) > maxNfoSize {
		return ""
	}

	return strings.ToValidUTF8(string(b), " ")
}
