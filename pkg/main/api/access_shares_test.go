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

	items := []string{
		`insert into dbmovies (id, title, year, genres) values (1, 'Toy Story', 1995, 'Animation, Comedy'), (2, 'Shrek', 2001, 'Animation,Fantasy'),
			(3, 'Alien', 1979, 'Horror, Science Fiction'), (4, 'Up', 2009, 'Animation'), (5, 'Cars', 2006, 'Animation')`,
		`insert into movies (id, dbmovie_id, listname) values (1, 1, 'EN List'), (2, 2, 'EN List'), (3, 3, 'EN List'), (4, 4, 'EN List'), (5, 5, 'EN Kids')`,
		`insert into movie_files (id, movie_id, dbmovie_id, location) values (11, 1, 1, '/m/1'), (12, 2, 2, '/m/2'), (13, 3, 3, '/m/3')`,
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}
}

func shareAccess(t *testing.T, name *string, groups []string, shares ...[3]string) *userAccess {
	t.Helper()

	for _, s := range shares {
		if err := database.AddAccountShare(name, &s[0], &s[1], &s[2]); err != nil {
			t.Fatal(err)
		}
	}

	clearShareCache()

	return &userAccess{
		Name:   *name,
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

	whole := shareAccess(t, new("whole"), []string{"movie_EN"})
	anim := shareAccess(
		t,
		new("anim"),
		nil,
		[3]string{"movie_EN", "genre", "animation"},
		[3]string{"movie_EN", "year", "1990-2005"},
	)
	kids := shareAccess(t, new("kids"), nil, [3]string{"movie_EN", "list", "EN Kids"})
	none := shareAccess(t, new("none"), nil, [3]string{"serie_DE", "genre", "Drama"})

	if err := database.ExecNErr(
		"update dbmovies set vote_average = id * 2",
	); err != nil { // 2, 4, 6, 8, 10
		t.Fatal(err)
	}

	rated := shareAccess(
		t,
		new("rated"),
		nil,
		[3]string{"movie_EN", "rating", "5-8"},
		[3]string{"movie_EN", "rating", "-2,5"},
	)

	tcs := []struct {
		acc  *userAccess
		want []int
	}{
		{whole, []int{1, 2, 3, 4, 5}},
		{anim, []int{1, 2}}, // Animation and 1990-2005: not Alien, Up (2009), Cars (2006)
		{kids, []int{5}},
		{rated, []int{1, 3, 4}}, // ranges are alternatives: 2 (up to 2.5), 6 and 8
		{none, nil},
	}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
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

// TestAccountSharesItems: single titles and collections are alternatives
// of each other and narrowed by the other filters.
func TestAccountSharesItems(t *testing.T) {
	shareTestMovies(t)

	if err := database.ExecNErr(
		"update dbmovies set collection_id = 77, collection_name = 'Toy Story Collection' where id in (1, 4)",
	); err != nil {
		t.Fatal(err)
	}

	shrek := shareAccess(t, new("shrek"), nil, [3]string{"movie_EN", "title", "2"})
	both := shareAccess(
		t,
		new("both"),
		nil,
		[3]string{"movie_EN", "title", "3"},
		[3]string{"movie_EN", "collection", "77"},
	)
	old := shareAccess(
		t,
		new("old"),
		nil,
		[3]string{"movie_EN", "collection", "77"},
		[3]string{"movie_EN", "year", "-2000"},
	)
	wrong := shareAccess(t, new("wrong"), nil, [3]string{"movie_EN", "artist", "1"})

	tcs := []struct {
		acc  *userAccess
		want []int
	}{
		{shrek, []int{2}},
		{both, []int{1, 3, 4}}, // Alien, and the collection's Toy Story and Up
		{old, []int{1}},        // the collection up to 2000
		{wrong, nil},           // an artist share of a movie group shows nothing
	}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
		if got := visibleMovies(tc.acc); !slices.Equal(got, tc.want) {
			t.Errorf("%s: grid %v, want %v", tc.acc.Name, got, tc.want)
		}
	}

	if k := libKindByType("movie"); !shrek.allowsEntry(k, 2) || shrek.allowsEntry(k, 1) {
		t.Error("per-id checks don't follow the title share")
	}

	// The form: suggestions while typing, stored as the id, shown by name.
	if got := shareValueOptions(
		"movie_EN",
		"title",
		"shr",
	); !slices.Equal(
		got,
		[]string{"Shrek (2001) #2"},
	) {
		t.Errorf("title suggestions %v", got)
	}

	if got := shareValueOptions(
		"movie_EN",
		"collection",
		"toy",
	); !slices.Equal(
		got,
		[]string{"Toy Story Collection #77"},
	) {
		t.Errorf("collection suggestions %v", got)
	}

	if v, problem := validShare("movie_EN", "title", "Shrek (2001) #2"); v != "2" || problem != "" {
		t.Errorf("validShare title: %q %q", v, problem)
	}

	if _, problem := validShare("movie_EN", "title", "#99"); problem == "" {
		t.Error("validShare accepts an unknown id")
	}

	if _, problem := validShare("movie_EN", "artist", "1"); problem == "" {
		t.Error("validShare accepts an artist share of a movie group")
	}

	if got := shareValueLabel(
		&database.AccountShare{MediaGroup: "movie_EN", Kind: "title", Value: "1"},
	); got != "Toy Story (1995) #1" {
		t.Errorf("label %q", got)
	}

	// The SQL of every kind's single titles runs.
	typs := []string{"movie", "series", "album", "audiobook", "book", "comic"}
	for typIndex := range typs {
		typ := typs[typIndex]
		kinds := shareItemKinds
		for kindIndex := range kinds {
			kind := kinds[kindIndex]
			g := &libGroup{
				Name: "x", Kind: libKindByType(typ), Lists: []string{"L"},
				Shares: []database.AccountShare{{Kind: kind, Value: "1"}},
			}

			cond, args := groupCond(g, "e")

			var n int
			if err := database.Getdb(false).
				Get(&n, "SELECT count(*) FROM "+g.Kind.entryTable()+" e WHERE "+cond, args...); err != nil {
				t.Errorf("%s/%s condition: %v", typ, kind, err)
			}

			if q := shareItemQuery(g, kind); q != "" {
				var items []shareItem
				if err := database.Getdb(false).Select(&items, q, "L", "%"); err != nil {
					t.Errorf("%s/%s suggestions: %v", typ, kind, err)
				}
			}
		}
	}
}

func TestAccountSharesPictures(t *testing.T) {
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}})
	clearShareCache()
	t.Cleanup(clearShareCache)

	items := []string{
		`insert into pictures (id, media_group, location, folder, file_size, file_mtime) values
			(1, 'family', '/data/Bilder/2024/a.jpg', '2024', 1, 1), (2, 'family', '/data/Bilder/2025/Urlaub/b.jpg', '2025/Urlaub', 1, 1),
			(3, 'family', '/data/Balkan/c.jpg', '', 1, 1), (4, 'family', '/data/Bilder/2025/Urlaubsfotos/d.jpg', '2025/Urlaubsfotos', 1, 1)`,
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	acc := shareAccess(
		t,
		new("oma"),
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

	p1, _ := database.GetPicture(new(uint(1)))
	p2, _ := database.GetPicture(new(uint(2)))

	if acc.allowsPicture(p1) || !acc.allowsPicture(p2) || !acc.AllowsGroup("picture_family") ||
		acc.wholeGroup("picture_family") {
		t.Error("picture checks")
	}
}
