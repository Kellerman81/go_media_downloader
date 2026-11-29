package api

import (
	"net/url"
	"slices"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

// shareTestMovies: movie_EN with a second list; movies 1-4 with genres and
// years, movie 5 in the other list.
func shareTestMovies(t *testing.T) {
	t.Helper()

	movies := mediaGroup("EN")
	movies[0].Lists = append(
		movies[0].Lists,
		config.MediaListsConfig{
			Name:            "EN Kids",
			TemplateList:    "listA",
			TemplateQuality: "HD",
			Enabled:         true,
		},
	)
	useTestConfig(
		t,
		config.MainConfig{Media: config.MediaConfig{Movies: movies, Series: mediaGroup("DE")}},
	)
	clearShareCache()
	t.Cleanup(clearShareCache)

	for _, q := range []string{
		`insert into dbmovies (id, title, year, genres) values (1, 'Toy Story', 1995, 'Animation, Comedy'), (2, 'Shrek', 2001, 'Animation,Fantasy'),
			(3, 'Alien', 1979, 'Horror, Science Fiction'), (4, 'Up', 2009, 'Animation'), (5, 'Cars', 2006, 'Animation')`,
		`insert into movies (id, dbmovie_id, listname) values (1, 1, 'EN List'), (2, 2, 'EN List'), (3, 3, 'EN List'), (4, 4, 'EN List'), (5, 5, 'EN Kids')`,
		`insert into movie_files (id, movie_id, dbmovie_id, location) values (11, 1, 1, '/m/1'), (12, 2, 2, '/m/2'), (13, 3, 3, '/m/3')`,
	} {
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}
}

func shareAccess(t *testing.T, name string, groups []string, shares ...[3]string) *userAccess {
	t.Helper()

	for _, s := range shares {
		if err := database.AddAccountShare(name, s[0], s[1], s[2]); err != nil {
			t.Fatal(err)
		}
	}

	clearShareCache()

	return &userAccess{
		Name:   name,
		Role:   database.RoleUser,
		Groups: groups,
		Shares: sharesOfAccount(name),
	}
}

// visibleMovies are the movie entries the Library grid shows the account.
func visibleMovies(acc *userAccess) []int {
	q := libQueryOf(url.Values{"group": {"movie_EN"}, "filter": {"all"}}, acc, "en")
	if q.Group == "" {
		return nil // refused, like every handler does
	}

	g := libGroupByName(q.Group)
	where, args := libWhere(g, q)

	return database.GetrowsN[int](
		false,
		10,
		"SELECT id FROM (SELECT "+g.Kind.Select+" FROM "+g.Kind.From+") e WHERE "+where+" ORDER BY id",
		args...)
}

func TestAccountSharesMovies(t *testing.T) {
	shareTestMovies(t)

	whole := shareAccess(t, "whole", []string{"movie_EN"})
	anim := shareAccess(
		t,
		"anim",
		nil,
		[3]string{"movie_EN", "genre", "animation"},
		[3]string{"movie_EN", "year", "1990-2005"},
	)
	kids := shareAccess(t, "kids", nil, [3]string{"movie_EN", "list", "EN Kids"})
	none := shareAccess(t, "none", nil, [3]string{"serie_DE", "genre", "Drama"})

	for _, tc := range []struct {
		acc  *userAccess
		want []int
	}{
		{whole, []int{1, 2, 3, 4, 5}},
		{anim, []int{1, 2}}, // Animation and 1990-2005: not Alien, Up (2009), Cars (2006)
		{kids, []int{5}},
		{none, nil},
	} {
		if got := visibleMovies(tc.acc); !slices.Equal(got, tc.want) {
			t.Errorf("%s: grid %v, want %v", tc.acc.Name, got, tc.want)
		}
	}

	k := libKindByType("movie")

	if !anim.AllowsGroup("movie_EN") || anim.wholeGroup("movie_EN") ||
		none.AllowsGroup("movie_EN") {
		t.Error("AllowsGroup/wholeGroup with a share")
	}

	if !anim.allowsEntry(k, 2) || anim.allowsEntry(k, 3) || !anim.allowsFile(k, 11) ||
		anim.allowsFile(k, 13) ||
		anim.allowsDB(k, 4) {
		t.Error("per-id checks don't follow the share")
	}

	// The client APIs' path: groupsOf carries the share into the SQL.
	sql, args := withGroups(
		"SELECT e.id FROM movies e INNER JOIN dbmovies d ON d.id = e.dbmovie_id WHERE e.listname",
		groupsOf(anim, "movie"),
	)
	if got := database.GetrowsN[int](
		false,
		10,
		sql+" ORDER BY e.id",
		args...); !slices.Equal(
		got,
		[]int{1, 2},
	) {
		t.Errorf("client API rows %v", got)
	}

	// Adding media and the calendar need the whole group.
	if anim.wholeGroup("movie_EN") || !whole.wholeGroup("movie_EN") || len(anim.Lists()) != 0 {
		t.Error("whole-group checks")
	}
}

func TestAccountSharesPictures(t *testing.T) {
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}})
	clearShareCache()
	t.Cleanup(clearShareCache)

	for _, q := range []string{
		`insert into pictures (id, media_group, location, folder, file_size, file_mtime) values
			(1, 'family', '/data/Bilder/2024/a.jpg', '2024', 1, 1), (2, 'family', '/data/Bilder/2025/Urlaub/b.jpg', '2025/Urlaub', 1, 1),
			(3, 'family', '/data/Balkan/c.jpg', '', 1, 1), (4, 'family', '/data/Bilder/2025/Urlaubsfotos/d.jpg', '2025/Urlaubsfotos', 1, 1)`,
	} {
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	acc := shareAccess(
		t,
		"oma",
		nil,
		[3]string{"picture_family", "folder", "/data/Bilder/2025/Urlaub"},
		[3]string{"picture_family", "folder", "/data/Balkan/"},
	)

	q := photoQuery{Group: "family"}
	q.limitTo(acc)
	where, args := q.where()

	// Urlaub and its subfolders and the Balkan root; not Urlaubsfotos (a prefix of the name only).
	if got := database.GetrowsN[int](
		false,
		10,
		"SELECT p.id FROM pictures p WHERE "+where+" ORDER BY p.id",
		args...); !slices.Equal(
		got,
		[]int{2, 3},
	) {
		t.Errorf("pictures %v", got)
	}

	if f := photoFacets(q)["folder"]; len(f) != 1 || f[0].Value != "2025/Urlaub" {
		t.Errorf("album facet %+v", f)
	}

	p1, _ := database.GetPicture(1)
	p2, _ := database.GetPicture(2)

	if acc.allowsPicture(p1) || !acc.allowsPicture(p2) || !acc.AllowsGroup("picture_family") ||
		acc.wholeGroup("picture_family") {
		t.Error("picture checks")
	}
}
