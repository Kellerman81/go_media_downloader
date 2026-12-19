package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestHelpCredits: TMDB with its logo and notice, TheTVDB and IMDb with the
// wording their terms ask for, every source with a link, the logo shipped.
func TestHelpCredits(t *testing.T) {
	s := helpCredits()

	byName := map[string]helpItem{}
	its := s.items
	for itIndex := range its {
		it := its[itIndex]
		if (it.link == "" && len(it.links) == 0) || it.text == "" {
			t.Errorf("%s: no link or text", it.title)
		}

		byName[strings.Trim(it.title, string(trOpen)+string(trClose))] = it
	}

	if it := byName["TMDB"]; it.logo == "" ||
		it.notice != "This product uses the TMDB API but is not endorsed or certified by TMDB." {
		t.Errorf("TMDB: %+v", it)
	}

	if len(byName["Download clients"].links) < 10 || len(byName["Notifications"].links) < 10 ||
		len(byName["Tools"].links) < 9 ||
		byName["IMDb"].link != "https://data.imdb.com/non-commercial-datasets/" {
		t.Error("download clients, notifications, tools or the IMDb datasets link")
	}

	if !strings.HasPrefix(byName["TheTVDB"].notice, "Metadata provided by TheTVDB.") ||
		!strings.HasPrefix(byName["IMDb"].notice, "Information courtesy of IMDb") {
		t.Error("TheTVDB/IMDb notice")
	}

	// Every source and link has an icon; the image ones are shipped.
	var files []string

	values := s.items
	for valueIndex := range values {
		it := values[valueIndex]
		icons := []string{it.icon}
		if len(it.links) > 0 {
			icons = icons[:0]
			for lIndex := range it.links {
				l := &it.links[lIndex]

				icons = append(icons, l[2])
			}
		}

		for iconIndex := range icons {
			ic := icons[iconIndex]
			switch {
			case ic == "":
				t.Errorf("%s: an entry without an icon", it.title)
			case strings.HasPrefix(ic, "/static/"):
				files = append(files, ic)
			}
		}
	}

	roots := []string{"../static", "../../../static"}
	for rootIndex := range roots {
		root := roots[rootIndex]
		for fileIndex := range files {
			f := files[fileIndex]
			if _, err := os.Stat(
				filepath.Join(root, strings.TrimPrefix(f, "/static/")),
			); err != nil {
				t.Errorf("icon: %v", err)
			}
		}

		logo := filepath.Join(root, strings.TrimPrefix(byName["TMDB"].logo, "/static/"))
		if _, err := os.Stat(logo); err != nil {
			t.Errorf("logo: %v", err)
		}
	}
}
