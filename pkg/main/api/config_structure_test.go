package api

import (
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// TestStructureAndFeedPagesListEveryGroup: the Folder Structure page offers
// every media group the organizer sorts, the Feed Parsing page every group
// with lists - comics too.
func TestStructureAndFeedPagesListEveryGroup(t *testing.T) {
	useMediaConfig(t, config.MediaConfig{
		Movies: mediaGroup("EN"), Series: mediaGroup("X"), Music: mediaGroup("M"),
		AudioBooks: mediaGroup("A"), Books: mediaGroup("B"), Comics: mediaGroup("C"),
	})

	structure := renderComponentToString(renderFolderStructurePage("tok"))
	feeds := renderComponentToString(renderFeedParsingPage("tok"))

	items := []string{"movie_EN", "serie_X", "music_M", "audiobook_A", "book_B", "comic_C"}
	for itemIndex := range items {
		g := items[itemIndex]
		if !strings.Contains(structure, `value="`+g+`"`) {
			t.Errorf("structure page lacks %s", g)
		}

		if !strings.Contains(feeds, `value="`+g+`"`) {
			t.Errorf("feed page lacks %s", g)
		}
	}

	if f := requestKindFilter(); !strings.Contains(logger.JoinStringsSep(f.Options, ","), "comic") {
		t.Error("request kind filter lacks comics")
	}

	if f := playKindFilter(); !strings.Contains(
		logger.JoinStringsSep(f.Options, ","),
		"book,comic,game",
	) {
		t.Errorf("play kind filter: %v", f.Options)
	}
}
