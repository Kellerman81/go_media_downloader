package database

import (
	"errors"
	"strconv"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

func TestAlbumFileAndRootpathHelpers(t *testing.T) {
	seedMusic(t)

	root := "/data/music/Pink Floyd/The Wall"
	if AlbumExistsByRootpath(&root) {
		t.Error("album without files reported as existing")
	}

	file := root + "/01 - In the Flesh.flac"
	track := TrackFileInfo{
		Filepath:    file,
		Filename:    "01 - In the Flesh.flac",
		Extension:   ".flac",
		Format:      "flac",
		TrackNumber: 1,
		DiscNumber:  1,
	}

	if err := InsertAlbumFile(0, &track, "", 10, 0); err != nil {
		t.Fatal(err)
	}

	if AlbumFileExists(&file) {
		t.Error("InsertAlbumFile with album id 0 must not insert")
	}

	if err := InsertAlbumFile(100, &track, "acoustid-1", 10, 0); err != nil {
		t.Fatal(err)
	}

	if !AlbumFileExists(&file) || !AlbumExistsByRootpath(&root) {
		t.Error("inserted file/rootpath not found")
	}

	ab, err := GetAlbumByRootpath(root)
	if err != nil || ab.ID != 100 || ab.DbalbumID != 10 || ab.Listname != "Rock" ||
		ab.QualityProfile != "lossless" {
		t.Errorf("GetAlbumByRootpath = %+v, %v", ab, err)
	}

	moved := "/data/music/Pink Floyd/The Wall (1979)"
	if err := UpdateAlbumRootpath(new(uint(100)), &moved); err != nil {
		t.Fatal(err)
	}

	if _, err := GetAlbumByRootpath(root); !errors.Is(err, logger.ErrNotFoundAlbum) {
		t.Errorf("old rootpath still found: %v", err)
	}

	if _, err := GetAlbumByRootpath(""); !errors.Is(err, logger.ErrNotFoundAlbum) {
		t.Errorf("empty rootpath: %v", err)
	}

	dbid, list := uint(10), "ROCK"
	if got := GetAlbumListEntryID(&dbid, &list); got != 100 {
		t.Errorf("GetAlbumListEntryID = %d, want 100", got)
	}

	other := "Pop"
	if got := GetAlbumListEntryID(&dbid, &other); got != 0 {
		t.Errorf("GetAlbumListEntryID(other list) = %d", got)
	}

	empty := ""
	if AlbumFileExists(&empty) || AlbumExistsByRootpath(&empty) || AlbumFileExists(nil) {
		t.Error("empty path reported as existing")
	}
}

func TestFindAlbumsByArtistTitleBoundedAndOrdered(t *testing.T) {
	db := useMigratedMainDB(t)

	mustExec(
		t,
		db,
		"insert into dbalbums (id, title, slug, series_name) values (1, 'Live', 'live', 'Tour')",
	)
	for iteration := 2; iteration <= 40; iteration++ {
		mustExec(t, db, "insert into dbalbums (id, title, slug) values (?, ?, ?)",
			iteration, "Live "+strconv.Itoa(iteration), "live-"+strconv.Itoa(iteration))
	}

	title := "Live"

	res, err := FindAlbumsByArtistTitle(nil, &title, 5)
	if err != nil {
		t.Fatal(err)
	}

	if len(res) != 5 {
		t.Fatalf("got %d results, want 5 (maxResults)", len(res))
	}

	if res[0].ID != 1 {
		t.Fatalf("first result ID %d, want the exact title match 1", res[0].ID)
	}

	seen := map[uint]bool{}
	for reIndex := range res {
		r := res[reIndex]
		if seen[r.ID] {
			t.Fatalf("duplicate result ID %d", r.ID)
		}

		seen[r.ID] = true
	}

	// Shortest prefix matches come first after the exact match.
	if res[1].Title != "Live 2" {
		t.Errorf("second result %q, want %q", res[1].Title, "Live 2")
	}

	var ab Dbalbum

	id := uint(1)
	if err := ab.GetDbalbumByIDP(&id); err != nil || ab.SeriesName != "Tour" {
		t.Errorf("GetDbalbumByIDP series_name = %q (err %v), want %q", ab.SeriesName, err, "Tour")
	}
}

func TestFindAlbumEmptySlugDoesNotMatchUnpopulatedSlug(t *testing.T) {
	db := useMigratedMainDB(t)

	mustExec(t, db, "insert into dbalbums (id, title, slug) values (1, 'Unrelated', '')")
	mustExec(t, db, "insert into dbartists (id, name, slug) values (1, 'Someone', '')")
	mustExec(t, db, "insert into dbalbum_artists (dbalbum_id, dbartist_id) values (1, 1)")

	title, artist := "...", "!!!"

	if res, err := FindAlbumByArtistTitle(
		&artist,
		&title,
	); !errors.Is(
		err,
		logger.ErrNotFoundDbalbum,
	) {
		t.Fatalf("FindAlbumByArtistTitle matched %+v via empty slug", res)
	}

	if res, err := FindAlbumsByArtistTitle(
		&artist,
		&title,
		5,
	); !errors.Is(
		err,
		logger.ErrNotFoundDbalbum,
	) {
		t.Fatalf("FindAlbumsByArtistTitle matched %d albums via empty slug", len(res))
	}
}

func TestFindAlbumByArtistTitlePrefersListed(t *testing.T) {
	seedMusic(t)

	db := dbData
	// An unlisted copy of "The Wall" with a lower id, as the fallback
	// providers leave them: rowid order alone would return it first.
	mustExec(t, db, "insert into dbalbums (id, title, slug) values (9, 'The Wall', 'the-wall')")
	mustExec(t, db, "insert into dbalbum_artists (dbalbum_id, dbartist_id) values (9, 1)")

	artist, title := "Pink Floyd", "The Wall"
	items := []string{artist, ""}
	for itemIndex := range items {
		a := items[itemIndex]
		got, err := FindAlbumByArtistTitle(&a, &title)
		if err != nil || got == nil || got.ID != 10 {
			t.Errorf("artist %q: got %+v (%v), want the listed album 10", a, got, err)
		}
	}
}

// TestInsertAlbumFileArtist: a song without artist stays unread (NULL).
func TestInsertAlbumFileArtist(t *testing.T) {
	seedMusic(t)

	songs := []TrackFileInfo{{Filepath: "/data/new/01.flac", Artist: "Cher"}, {Filepath: "/data/new/02.flac"}}
	for i := range songs {
		if err := InsertAlbumFile(100, &songs[i], "", 10, 0); err != nil {
			t.Fatal(err)
		}
	}

	for i, want := range []string{"Cher", "-"} {
		if got := Getdatarow[string](false, "select coalesce(artist, '-') from album_files where location = ?",
			&songs[i].Filepath); got != want {
			t.Errorf("artist %q, not %q", got, want)
		}
	}
}

func TestInsertAlbumFileReportsFailure(t *testing.T) {
	seedMusic(t)

	if err := ExecNErr("DROP TABLE album_files"); err != nil {
		t.Fatal(err)
	}

	track := TrackFileInfo{Filepath: "/data/music/x/01.flac", Filename: "01.flac"}
	if err := InsertAlbumFile(100, &track, "", 10, 0); err == nil {
		t.Error("failed insert reported success")
	}
}

// TestGetDbtracksByAlbumIDWithArtist: the primary artist is the lowest
// position (the writers count from 0), not position 1 (a featured artist).
func TestGetDbtracksByAlbumIDWithArtist(t *testing.T) {
	db := useMigratedMainDB(t)

	mustExec(t, db, "insert into dbartists (id, name, slug) values (1, 'Main', 'main'), (2, 'Feature', 'feature')")
	mustExec(t, db, "insert into dbalbums (id, title, slug) values (10, 'Album', 'album')")
	mustExec(t, db, "insert into dbtracks (id, dbalbum_id, title, disc_number, track_number) values (100, 10, 'Solo', 1, 1), (101, 10, 'Duet', 1, 2)")
	mustExec(t, db, "insert into dbtrack_artists (dbtrack_id, dbartist_id, position) values (100, 1, 0), (101, 1, 0), (101, 2, 1)")

	albumID := uint(10)

	tracks := GetDbtracksByAlbumIDWithArtist(&albumID)
	if len(tracks) != 2 || tracks[0].Artist != "Main" || tracks[1].Artist != "Main" {
		t.Errorf("tracks = %+v", tracks)
	}
}
