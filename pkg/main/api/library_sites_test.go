package api

import (
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
)

// TestLibSiteButton: admins get the External Sites search of a missing
// entry, prefilled with its title and the name its download gets.
func TestLibSiteButton(t *testing.T) {
	useTestConfig(t, config.MainConfig{
		Media: config.MediaConfig{Movies: mediaGroup("EN")},
		Sites: []config.SiteConfig{
			{Name: "Tube", SearchURL: "ytsearch5:{query}", MediaType: "movie", MediaGroup: "EN"},
			{
				Name:       "Sound",
				SearchURL:  "scsearch5:{query}",
				MediaType:  "music",
				MediaGroup: "Music",
			},
		},
	})

	k := libKindByType("movie")
	it := &libItem{libRow: libRow{Title: "Heat", Year: 1995, Listname: "EN List"}, Admin: true}

	if q, name := libSiteQuery(k, it); q != "Heat 1995" || name != "Heat (1995)" {
		t.Errorf("movie: %q %q", q, name)
	}

	album := &libItem{libRow: libRow{Title: "Discovery", Sub: "Daft Punk"}}
	if q, name := libSiteQuery(
		libKindByType("album"),
		album,
	); q != "Daft Punk Discovery" ||
		name != "Daft Punk - Discovery" {
		t.Errorf("album: %q %q", q, name)
	}

	target := libSiteTarget(k, it)
	if target == nil || len(target.Sites) != 1 || target.Sites[0] != "Tube" ||
		target.Group != "EN" {
		t.Fatalf("target %+v", target)
	}

	html := renderComponentToString(libSiteButton(target, "Heat 1995", "Heat (1995)", 6000, false))
	if !strings.Contains(html, "libSiteSearch(") || !strings.Contains(html, "Heat (1995)") ||
		!strings.Contains(html, "6000") {
		t.Errorf("button %s", html)
	}

	// Not for other accounts, nor without a site of the type or a group.
	it.Admin = false
	if libSiteTarget(k, it) != nil {
		t.Error("button for a non-admin")
	}

	it.Admin, it.Listname = true, "Other List"
	if libSiteTarget(k, it) != nil {
		t.Error("button without a media group")
	}

	if libSiteTarget(
		libKindByType("audiobook"),
		&libItem{libRow: libRow{Listname: "EN List"}, Admin: true},
	) != nil {
		t.Error("button without a site of the type")
	}
}
