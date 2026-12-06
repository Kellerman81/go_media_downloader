package api

import (
	"regexp"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
)

// TestConfigFieldTypes: fields carry the media types they concern, a media
// group its own type, a list the types of its list type, and the pages the
// "Show settings for" choice.
func TestConfigFieldTypes(t *testing.T) {
	useMediaConfig(t, config.MediaConfig{Movies: mediaGroup("EN")})

	paths := renderComponentToString(renderPathsConfig([]config.PathsConfig{{Name: "p"}}, "tok"))
	for _, want := range []string{
		`data-media-types="comic"`, `id="cfgTypeFilter"`,
	} {
		if !strings.Contains(paths, want) {
			t.Errorf("paths page lacks %s", want)
		}
	}

	// The comic extension field's wrapper is marked comic.
	if !regexp.MustCompile(`data-media-types="comic"[^>]*>(?s:.){0,400}?paths_0_AllowedComicExtensions`).
		MatchString(paths) {
		t.Error("AllowedComicExtensions not marked comic")
	}

	media := renderComponentToString(
		renderMediaForm("comics", 0, &config.MediaTypeConfig{Name: "C"}, "tok"),
	)
	if !strings.Contains(media, `data-group-type="comic"`) ||
		!strings.Contains(media, `data-media-types="audiobook"`) {
		t.Error("comic group: type or audible region mark missing")
	}

	lists := renderComponentToString(renderListsConfig([]config.ListsConfig{
		{ListBaseSettings: config.ListBaseSettings{Name: "l", ListType: "imdbcsv"}},
	}, "tok"))
	if !strings.Contains(lists, `data-list-item="" data-media-types="movie"`) ||
		!strings.Contains(lists, `name="lists_0_ListType"`) {
		t.Error("list entry not marked by its list type")
	}

	for name, types := range configFieldTypes {
		for _, ty := range strings.Fields(types) {
			if !strings.Contains(
				" movie serie music audiobook book comic game picture ",
				" "+ty+" ",
			) {
				t.Errorf("%s: unknown media type %q", name, ty)
			}
		}
	}
}
