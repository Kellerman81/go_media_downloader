package importfeed

import (
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
)

func TestAlternativeReleaseFits(t *testing.T) {
	release := &apiexternal_v2.ReleaseDetails{
		Title:   "Nevermind",
		Artists: []apiexternal_v2.ArtistRef{{Name: "Nirvana (2)"}},
	}

	if !alternativeReleaseFits(release, "Nevermind", "Nirvana") {
		t.Error("own release rejected")
	}

	if alternativeReleaseFits(release, "In Utero", "Nirvana") {
		t.Error("another album of the artist accepted")
	}

	if alternativeReleaseFits(release, "Nevermind", "Someone Else") {
		t.Error("another artist accepted")
	}

	if !alternativeReleaseFits(release, "Nevermind", VariousArtistsName) {
		t.Error("various artists album rejected by artist")
	}
}
