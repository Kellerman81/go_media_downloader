package api

import (
	"net/url"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

// TestPhotoFacetsRoots: a group's root folders are albums as a whole (the
// pictures right in a root have no album of their own); an account with a
// share sees only the roots it was given whole, and the albums of the
// folders shared to it.
func TestPhotoFacetsRoots(t *testing.T) {
	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{
			{Name: "bilder", Path: "/data/Bilder"},
			{Name: "balkan", Path: "/data/Balkan"},
		},
		Media: config.MediaConfig{Movies: mediaGroup("EN"), Pictures: []config.MediaTypeConfig{{
			Name: "Bilder",
			Data: []config.MediaDataConfig{{TemplatePath: "bilder"}, {TemplatePath: "balkan"}},
		}}},
	})
	clearShareCache()
	t.Cleanup(clearShareCache)

	if err := database.ExecNErr(
		`insert into pictures (media_group, location, folder, file_size, file_mtime) values
		('Bilder', '/data/Bilder/Norwegen/a.jpg', 'Norwegen', 1, 1),
		('Bilder', '/data/Bilder/Privat/b.jpg', 'Privat', 1, 1),
		('Bilder', '/data/Balkan/c.jpg', '', 1, 1),
		('Bilder', '/data/Balkan/d.jpg', '', 1, 1)`,
	); err != nil {
		t.Fatal(err)
	}

	albums := func(acc *userAccess) string {
		q := photoQueryOf(url.Values{"group": {"Bilder"}})
		q.limitTo(acc)

		var out []string
		for _, f := range photoFacets(q)["folder"] {
			out = append(out, f.Value+":"+string(rune('0'+f.Count)))
		}

		return strings.Join(out, ",")
	}

	admin := &userAccess{Name: "a", Role: database.RoleAdmin}
	if got := albums(admin); got != "/data/Bilder:2,/data/Balkan:2,Norwegen:1,Privat:1" {
		t.Errorf("admin: %s", got)
	}

	tiger := &userAccess{Name: "tiger", Role: database.RoleUser, Shares: []database.AccountShare{
		{
			Username:   "tiger",
			MediaGroup: "picture_Bilder",
			Kind:       "folder",
			Value:      "/data/Bilder/Norwegen",
		},
		{Username: "tiger", MediaGroup: "picture_Bilder", Kind: "folder", Value: "/data/Balkan"},
	}}
	if got := albums(tiger); got != "/data/Balkan:2,Norwegen:1" {
		t.Errorf("share: %s", got)
	}
}

// TestPhotoFacetsNarrow: a chosen album narrows the other filters (not
// itself), a chosen value stays among the choices, and all are sorted.
func TestPhotoFacetsNarrow(t *testing.T) {
	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{{Name: "bilder", Path: "/data/Bilder"}},
		Media: config.MediaConfig{Movies: mediaGroup("EN"), Pictures: []config.MediaTypeConfig{{
			Name: "Bilder", Data: []config.MediaDataConfig{{TemplatePath: "bilder"}},
		}}},
	})

	if err := database.ExecNErr(
		`insert into pictures (media_group, location, folder, place, taken_at, file_size, file_mtime) values
		('Bilder', '/data/Bilder/Norwegen/a.jpg', 'Norwegen', 'Tromsø', '2023-07-01', 1, 1),
		('Bilder', '/data/Bilder/Norwegen/b.jpg', 'Norwegen', 'Bergen', '2023-07-02', 1, 1),
		('Bilder', '/data/Bilder/Italien/c.jpg', 'Italien', 'Rom', '2021-05-01', 1, 1),
		('Bilder', '/data/Bilder/Italien/d.jpg', 'Italien', 'Rom', '2021-05-02', 1, 1),
		('Bilder', '/data/Bilder/Italien/e.jpg', 'Italien', 'Amalfi', '2021-05-03', 1, 1)`,
	); err != nil {
		t.Fatal(err)
	}

	values := func(f []photoFacet) string {
		var out []string
		for _, x := range f {
			out = append(out, x.Value)
		}

		return strings.Join(out, ",")
	}

	admin := &userAccess{Name: "a", Role: database.RoleAdmin}

	q := photoQueryOf(url.Values{"group": {"Bilder"}})
	q.limitTo(admin)

	f := photoFacets(q)
	if got := values(f["place"]); got != "Amalfi,Bergen,Rom,Tromsø" {
		t.Errorf("places sorted: %s", got)
	}

	q = photoQueryOf(url.Values{"group": {"Bilder"}, "folder": {"Norwegen"}})
	q.limitTo(admin)

	f = photoFacets(q)
	if got := values(f["place"]); got != "Bergen,Tromsø" {
		t.Errorf("places of Norwegen: %s", got)
	}

	if got := values(f["year"]); got != "2023" {
		t.Errorf("years of Norwegen: %s", got)
	}

	// The album choice itself isn't narrowed by the album.
	if got := values(
		f["folder"],
	); !strings.Contains(got, "Italien") ||
		!strings.Contains(got, "Norwegen") {
		t.Errorf("albums: %s", got)
	}

	// A place of another album, chosen: it stays, without pictures.
	q = photoQueryOf(url.Values{"group": {"Bilder"}, "folder": {"Norwegen"}, "place": {"Rom"}})
	q.limitTo(admin)

	if got := values(photoFacets(q)["place"]); got != "Bergen,Tromsø,Rom" {
		t.Errorf("chosen place kept: %s", got)
	}

	// Several values of a filter: pictures with any of them; the filters
	// still narrow each other.
	q = photoQueryOf(url.Values{"group": {"Bilder"}, "place": {"Rom", "Bergen", "Rom", ""}, "year": {"2021", "2023"}})
	q.limitTo(admin)

	if n := photoCount(q); n != 3 || len(q.Place) != 2 {
		t.Errorf("Rom or Bergen: %d pictures, places %v", n, q.Place)
	}

	if got := values(photoFacets(q)["folder"]); !strings.Contains(got, "Italien") || !strings.Contains(got, "Norwegen") {
		t.Errorf("albums of Rom or Bergen: %s", got)
	}

	q = photoQueryOf(url.Values{"group": {"Bilder"}, "folder": {"Norwegen", "/data/Bilder/Italien"}, "place": {"Amalfi", "Tromsø"}})
	q.limitTo(admin)

	if n := photoCount(q); n != 2 {
		t.Errorf("two albums, two places: %d pictures", n)
	}

	if got := q.values().Encode(); got != "folder=Norwegen&folder=%2Fdata%2FBilder%2FItalien&group=Bilder&place=Amalfi&place=Troms%C3%B8" {
		t.Errorf("values: %s", got)
	}
}

// TestContentFacetsSortedTranslated: the contents are sorted as the account
// reads them, in its language.
func TestContentFacetsSortedTranslated(t *testing.T) {
	loadLanguages(testLanguagesDir)

	order := func(lang string) string {
		f := []photoFacet{{Value: "map"}, {Value: "drawing"}, {Value: "text"}}
		sortFacets(f, contentSortLabel(lang))

		return f[0].Value + "," + f[1].Value + "," + f[2].Value
	}

	if got := order("en"); got != "drawing,map,text" {
		t.Errorf("en: %s", got)
	}

	if got := order("de"); got != "map,text,drawing" { // Karte, Text, Zeichnung
		t.Errorf("de: %s", got)
	}
}
