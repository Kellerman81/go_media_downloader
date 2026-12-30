package providers_test

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/acoustid"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/anilist"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/apprise"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/audnex"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/comicvine"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/deezer"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/discogs"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/goodreads"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/gotify"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/igdb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/itunes"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/jellyfin"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/lastfm"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/musicbrainz"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/newznab"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/nominatim"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/omdb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/opensubtitles"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/plex"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/pushbullet"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/pushover"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/screenscraper"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/theaudiodb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/thegamesdb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/tmdb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/trakt"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/tvdb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/internal/mocktest"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
)

const liveProviderTestsEnv = "GMD_LIVE_PROVIDER_TESTS"

func requireLiveProviderTest(t *testing.T) {
	t.Helper()
	if testing.Short() || os.Getenv(liveProviderTestsEnv) != "1" ||
		os.Getenv(base.MockServerEnv) != "" {
		t.Skip("live provider test: set GMD_LIVE_PROVIDER_TESTS=1 without mock mode or -short")
	}
}

func TestMockProviders(t *testing.T) {
	mocktest.Run(t, func(mockURL string) {
		t.Chdir(t.TempDir())

		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()

		t.Run("metadata", testMockMetadata)
		t.Run("books", testMockBooks)
		t.Run("music", testMockMusic)
		t.Run("comics", testMockComics)
		t.Run("games", testMockGames)
		t.Run("mediaservers", func(t *testing.T) { testMockMediaServers(t, mockURL) })
		t.Run("subtitles", testMockSubtitles)
		t.Run("places", testMockPlaces)
		t.Run("indexers", func(t *testing.T) {
			indexer, nzb := mockRelease(t, ctx, "indexer.mock", false, "t=movie&imdbid=tt7700001")
			if !strings.HasPrefix(nzb.Title, "The.Mock.Heist.") {
				t.Fatalf("unexpected Newznab release: %q", nzb.Title)
			}
			if _, err := indexer.FetchNZB(ctx, nzb.DownloadURL); err != nil {
				t.Fatalf("fetch and parse Newznab NZB: %v", err)
			}
			_, torrent := mockRelease(
				t,
				ctx,
				"torznab.mock",
				true,
				"t=tvsearch&tvdbid=770101&season=1&ep=1",
			)
			if !strings.Contains(torrent.Title, "Mockville.S01E01.") ||
				base.InfoHashFromURL(torrent.DownloadURL) == "" {
				t.Fatalf("unexpected Torznab episode: %q (%q)", torrent.Title, torrent.DownloadURL)
			}
		})
		t.Run("downloads", testMockDownloads)
		t.Run("notifications", func(t *testing.T) { testMockNotifications(t, mockURL) })
	})
}

func testMockMetadata(t *testing.T) {
	cfg := base.ClientConfig{Timeout: 3 * time.Second, APIKey: "mock"}
	for name, find := range map[string]func(context.Context, string) (*apiexternal_v2.FindByIMDbResult, error){
		"TMDB":  tmdb.NewProviderWithConfig(cfg, "mock").FindMovieByIMDbID,
		"OMDb":  omdb.NewProviderWithConfig(cfg).FindMovieByIMDbID,
		"Trakt": trakt.NewProviderWithConfig(cfg, "mock", "mock", "").FindMovieByIMDbID,
	} {
		t.Run(name, func(t *testing.T) {
			result, err := find(t.Context(), "tt7700001")
			if err != nil {
				t.Fatal(err)
			}
			if result == nil || len(result.MovieResults) != 1 ||
				result.MovieResults[0].Title != "The Mock Heist" {
				t.Fatalf("unexpected mock IMDb result: %+v", result)
			}
		})
	}
	t.Run("TVDB", func(t *testing.T) {
		p := tvdb.NewProviderWithConfig(cfg, "mock", "", "")
		series, err := p.GetSeriesByID(t.Context(), 770101, "")
		if err != nil {
			t.Fatal(err)
		}
		if series == nil || series.Name != "Mockville" {
			t.Fatalf("unexpected mock TVDB result: %+v", series)
		}
	})
}

func testMockBooks(t *testing.T) {
	ctx := t.Context()

	t.Run("Audnex", func(t *testing.T) {
		p := audnex.NewProviderWithConfig(base.ClientConfig{Timeout: 3 * time.Second})
		book, err := p.GetBookByASIN(ctx, "MOCK770001", "us")
		if err != nil {
			t.Fatal(err)
		}
		if book.Title != "The Mock Recording" || book.RuntimeMinutes != 180 ||
			book.SeriesName != "The Mock Tapes" ||
			len(book.Narrators) != 1 ||
			book.ReleaseYear != 2022 {
			t.Fatalf("book = %+v", book)
		}
		chapters, err := p.GetChaptersByASIN(ctx, "MOCK770001", "us")
		if err != nil || len(chapters) != 5 {
			t.Fatalf("chapters = %+v, %v", chapters, err)
		}
		authors, err := p.SearchAuthorByName(ctx, "Parker Example")
		if err != nil || len(authors) != 1 {
			t.Fatalf("author search = %+v, %v", authors, err)
		}
		if author, err := p.GetAuthorByASIN(
			ctx,
			authors[0].ID,
		); err != nil ||
			author.Name != "Parker Example" {
			t.Fatalf("author = %+v, %v", author, err)
		}
		books, err := p.GetAuthorBooks(ctx, authors[0].ID)
		if err != nil || len(books) != 1 || books[0].ASIN != "MOCK770001" {
			t.Fatalf("author books = %+v, %v", books, err)
		}
		if _, err := p.GetBookByASIN(ctx, "B000000000", "us"); err == nil {
			t.Error("unknown ASIN: no error")
		}
	})

	t.Run("Goodreads", func(t *testing.T) {
		p := goodreads.NewProviderWithConfig(base.ClientConfig{Timeout: 3 * time.Second}, "mock")
		hits, err := p.SearchBooks(ctx, "Mock Manuscript", 1)
		if err != nil || len(hits) != 1 || hits[0].Title != "The Mock Manuscript" {
			t.Fatalf("search = %+v, %v", hits, err)
		}
		book, err := p.SearchByISBN(ctx, "9780000770010")
		if err != nil || book.SeriesName != "Mock Chronicles" || book.PageCount != 320 ||
			len(book.Authors) != 1 {
			t.Fatalf("book by ISBN = %+v, %v", book, err)
		}
		if author, err := p.GetAuthorByID(
			ctx,
			"770001",
		); err != nil ||
			author.Name != "Ada Placeholder" {
			t.Fatalf("author = %+v, %v", author, err)
		}
		if books, err := p.GetBooksByAuthor(ctx, "770001", 1); err != nil || len(books) != 1 {
			t.Fatalf("author books = %+v, %v", books, err)
		}
		series, err := p.GetSeriesByID(ctx, "770001")
		if err != nil || series.Name != "Mock Chronicles" || len(series.Books) != 1 {
			t.Fatalf("series = %+v, %v", series, err)
		}
	})
}

// mockAlbum checks a release of the mock's music catalog: Placeholder
// Sessions, three tracks, the first "Opening Test" of 3:35.
func mockAlbum(t *testing.T, release *apiexternal_v2.ReleaseDetails, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	if release == nil || release.Title != "Placeholder Sessions" || len(release.Tracks) != 3 ||
		release.Tracks[0].Title != "Opening Test" || release.Tracks[0].Duration != 215*time.Second {
		t.Fatalf("release = %+v", release)
	}
}

func testMockMusic(t *testing.T) {
	ctx := t.Context()
	cfg := base.ClientConfig{Timeout: 3 * time.Second, RateLimitCalls: 100, RateLimitSeconds: 1}

	t.Run("MusicBrainz", func(t *testing.T) {
		p := musicbrainz.NewProviderWithConfig(cfg)
		artists, err := p.SearchArtists(ctx, `artist:"The Mock Ensemble"`, 5)
		if err != nil || len(artists) != 1 {
			t.Fatalf("artists = %+v, %v", artists, err)
		}
		releases, err := p.GetArtistReleases(ctx, artists[0].ID, 100, 0)
		if err != nil || len(releases) != 1 {
			t.Fatalf("artist releases = %+v, %v", releases, err)
		}
		release, err := p.GetReleaseByID(ctx, releases[0].ID)
		mockAlbum(t, release, err)
		if release.Tracks[0].ISRC == "" || release.Barcode == "" {
			t.Errorf("release without ISRC or barcode: %+v", release)
		}
		byBarcode, err := p.GetReleaseByBarcode(ctx, release.Barcode)
		mockAlbum(t, byBarcode, err)
		if track, err := p.GetRecordingByISRC(
			ctx,
			release.Tracks[1].ISRC,
		); err != nil ||
			track.Title != "Second Assertion" {
			t.Fatalf("recording by ISRC = %+v, %v", track, err)
		}
		if group, err := p.GetReleaseGroupByID(
			ctx,
			release.ReleaseGroupID,
		); err != nil ||
			group.Title != "Placeholder Sessions" {
			t.Fatalf("release group = %+v, %v", group, err)
		}
		if hits, total, err := p.SearchReleases(
			ctx,
			`release:"Placeholder Sessions" AND artist:"The Mock Ensemble"`,
			50,
			0,
		); err != nil || len(hits) != 1 ||
			total != 1 {
			t.Fatalf("release search = %+v, %v", hits, err)
		}
	})

	t.Run("AcoustID", func(t *testing.T) {
		matches, err := acoustid.NewProviderWithConfig(cfg, "mock").
			LookupByFingerprint(ctx, "AQADtMmybfGO8NCNEESLnzHyXNOHeHnG", 243)
		if err != nil || len(matches) == 0 || matches[0].RecordingTitle != "Final Teardown" {
			t.Fatalf("fingerprint lookup = %+v, %v", matches, err)
		}
	})

	t.Run("Last.fm", func(t *testing.T) {
		lfm := cfg
		lfm.APIKey = "mock"
		p := lastfm.NewProviderWithConfig(lfm)
		album, err := p.GetAlbumInfo(ctx, "The Mock Ensemble", "Placeholder Sessions", "")
		mockAlbum(t, album, err)
		if top, err := p.GetTopArtists(
			ctx,
			1,
			50,
		); err != nil || len(top) != 1 ||
			top[0].Name != "The Mock Ensemble" {
			t.Fatalf("top artists = %+v, %v", top, err)
		}
		if _, err := p.GetAlbumInfo(ctx, "Nobody", "Nothing", ""); err == nil {
			t.Error("unknown album: no error")
		}
	})

	t.Run("Discogs", func(t *testing.T) {
		p := discogs.NewProviderWithConfig(cfg, "mock")
		hits, err := p.SearchReleases(ctx, "The Mock Ensemble Placeholder Sessions", 10)
		if err != nil || len(hits) != 1 {
			t.Fatalf("search = %+v, %v", hits, err)
		}
		id, _ := strconv.Atoi(hits[0].ID)
		release, err := p.GetReleaseByID(ctx, id)
		mockAlbum(t, release, err)
	})

	t.Run("Deezer", func(t *testing.T) {
		p := deezer.NewProviderWithConfig(cfg)
		hits, err := p.SearchAlbums(ctx, "The Mock Ensemble Placeholder Sessions", 5)
		if err != nil || len(hits) != 1 {
			t.Fatalf("search = %+v, %v", hits, err)
		}
		id, _ := strconv.Atoi(hits[0].ID)
		release, err := p.GetAlbumByID(ctx, id)
		mockAlbum(t, release, err)
	})

	t.Run("TheAudioDB", func(t *testing.T) {
		p := theaudiodb.NewProviderWithConfig(cfg, "mock")
		hits, err := p.SearchAlbums(ctx, "The Mock Ensemble", "Placeholder Sessions")
		if err != nil || len(hits) != 1 {
			t.Fatalf("search = %+v, %v", hits, err)
		}
		release, err := p.GetTracksByAlbumID(ctx, hits[0].ID)
		if release != nil && release.Title == "" {
			release.Title = hits[0].Title
		}
		mockAlbum(t, release, err)
	})

	t.Run("iTunes", func(t *testing.T) {
		p := itunes.NewProviderWithConfig(cfg)
		hits, err := p.SearchAlbums(ctx, "The Mock Ensemble", "Placeholder Sessions", 5)
		if err != nil || len(hits) != 1 || !strings.Contains(hits[0].CoverURL, "600x600") {
			t.Fatalf("search = %+v, %v", hits, err)
		}
		id, _ := strconv.Atoi(hits[0].ID)
		release, err := p.GetAlbumTracks(ctx, id)
		mockAlbum(t, release, err)
	})
}

func testMockMediaServers(t *testing.T, mockURL string) {
	ctx := t.Context()
	cfg := base.ClientConfig{Timeout: 3 * time.Second, RateLimitCalls: 100, RateLimitSeconds: 1}
	// The servers' state starts over (a shared mock may have some).
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, mockURL+"/_mock/reset", nil)
	if resp, err := http.DefaultClient.Do(req); err != nil {
		t.Fatal(err)
	} else {
		resp.Body.Close()
	}

	t.Run("Plex", func(t *testing.T) {
		const srv, tok = "http://plex.mock:32400", "mock"
		p := plex.NewProviderWithConfig(cfg)
		machine, err := p.MachineID(ctx, srv, tok)
		if err != nil || machine != "mock-plex" {
			t.Fatalf("machine id = %q, %v", machine, err)
		}
		movies, err := p.LibraryItems(ctx, srv, tok, "movie")
		if err != nil || len(movies) != 5 || movies[0].TMDbID() != 770001 ||
			movies[0].ViewCount != 1 ||
			movies[1].ViewCount != 0 {
			t.Fatalf("movies = %+v, %v", movies, err)
		}
		if err := p.Scrobble(ctx, srv, tok, movies[1].RatingKey); err != nil {
			t.Fatal(err)
		}
		if movies, _ = p.LibraryItems(ctx, srv, tok, "movie"); movies[1].ViewCount != 1 {
			t.Errorf("scrobbled movie not watched: %+v", movies[1])
		}
		episodes, err := p.AllEpisodes(ctx, srv, tok)
		if err != nil || len(episodes) != 39 || episodes[0].ViewCount != 1 ||
			episodes[0].GrandparentRatingKey != "770101" {
			t.Fatalf("%d episodes, first %+v, %v", len(episodes), episodes, err)
		}

		watchlist, err := p.GetWatchlist(ctx, srv, tok)
		if err != nil || len(watchlist) != 2 {
			t.Fatalf("watchlist = %+v, %v", watchlist, err)
		}
		if err := p.AddToWatchlist(ctx, tok, "mock770003"); err != nil {
			t.Fatal(err)
		}
		if watchlist, _ = p.GetWatchlist(ctx, srv, tok); len(watchlist) != 3 {
			t.Errorf("watchlist after add = %+v", watchlist)
		}

		if err := p.CreatePlaylist(
			ctx,
			srv,
			tok,
			machine,
			"All",
			[]string{"770001", "770002"},
		); err != nil {
			t.Fatal(err)
		}
		lists, err := p.Playlists(ctx, srv, tok)
		if err != nil || len(lists) != 1 || lists[0].Title != "All" {
			t.Fatalf("playlists = %+v, %v", lists, err)
		}
		entries, err := p.PlaylistItems(ctx, srv, tok, lists[0].RatingKey)
		if err != nil || len(entries) != 2 || entries[1].PlaylistItemID == 0 {
			t.Fatalf("playlist items = %+v, %v", entries, err)
		}
		if err := p.RemoveFromPlaylist(
			ctx,
			srv,
			tok,
			lists[0].RatingKey,
			entries[1].PlaylistItemID,
		); err != nil {
			t.Fatal(err)
		}
		if entries, _ = p.PlaylistItems(ctx, srv, tok, lists[0].RatingKey); len(entries) != 1 {
			t.Errorf("playlist after remove = %+v", entries)
		}

		sections, err := p.Sections(ctx, srv, tok)
		if err != nil || len(sections) != 3 {
			t.Fatalf("sections = %+v, %v", sections, err)
		}
		if err := p.RefreshSection(
			ctx,
			srv,
			tok,
			sections[0].Key,
			"/media/movies/The Mock Heist (2021)",
		); err != nil {
			t.Fatal(err)
		}
		if _, err := p.MachineID(ctx, srv, ""); err == nil {
			t.Error("no token: no error")
		}
	})

	names := []string{"jellyfin", "emby"}
	for nameIndex := range names {
		name := names[nameIndex]
		t.Run(name, func(t *testing.T) {
			srv, key := "http://"+name+".mock:8096", "mock"
			p := jellyfin.NewProviderWithConfig(cfg)
			if id, err := p.ServerID(ctx, srv, key); err != nil || id != "mock-"+name {
				t.Fatalf("server id = %q, %v", id, err)
			}
			movies, err := p.LibraryItems(ctx, srv, key, "Movie")
			if err != nil || len(movies) != 5 || movies[0].ProviderIds["Imdb"] != "tt7700001" ||
				movies[0].RuntimeMinutes() != 118 {
				t.Fatalf("movies = %+v, %v", movies, err)
			}
			if eps, err := p.SeriesEpisodes(
				ctx,
				srv,
				key,
				"s770101",
			); err != nil ||
				len(eps) != 16 {
				t.Fatalf("episodes = %d, %v", len(eps), err)
			}
			if err := p.MarkPlayed(ctx, srv, key, "Mock", "e77010122"); err != nil {
				t.Fatal(err)
			}
			eps, err := p.UserItems(ctx, srv, key, "mock", "Episode")
			if err != nil || len(eps) != 39 || !eps[0].UserData.Played || !eps[1].UserData.Played ||
				eps[2].UserData.Played {
				t.Fatalf("user episodes = %d, %v", len(eps), err)
			}

			favs, err := p.GetWatchlist(ctx, srv, key, "mock")
			if err != nil || len(favs) != 2 {
				t.Fatalf("favorites = %+v, %v", favs, err)
			}
			if err := p.MarkFavorite(ctx, srv, key, "mock", "m770003"); err != nil {
				t.Fatal(err)
			}
			if err := p.UnmarkFavorite(ctx, srv, key, "mock", "m770002"); err != nil {
				t.Fatal(err)
			}
			if favs, _ = p.GetWatchlist(
				ctx,
				srv,
				key,
				"mock",
			); len(favs) != 2 ||
				favs[0].Id != "m770003" {
				t.Errorf("favorites after change = %+v", favs)
			}

			if err := p.CreatePlaylist(
				ctx,
				srv,
				key,
				"mock",
				"All",
				[]string{"m770001", "e77010121"},
			); err != nil {
				t.Fatal(err)
			}
			lists, err := p.Playlists(ctx, srv, key, "mock")
			if err != nil || len(lists) != 1 {
				t.Fatalf("playlists = %+v, %v", lists, err)
			}
			entries, err := p.PlaylistItems(ctx, srv, key, "mock", lists[0].Id)
			if err != nil || len(entries) != 2 || entries[0].PlaylistItemID == "" {
				t.Fatalf("playlist items = %+v, %v", entries, err)
			}
			if err := p.RemoveFromPlaylist(
				ctx,
				srv,
				key,
				lists[0].Id,
				[]string{entries[0].PlaylistItemID},
			); err != nil {
				t.Fatal(err)
			}
			if err := p.MediaUpdated(
				ctx,
				srv,
				key,
				[]string{"/jfmedia/movies/The Mock Heist (2021)"},
			); err != nil {
				t.Fatal(err)
			}
			if _, err := p.ServerID(ctx, srv, ""); err == nil {
				t.Error("no key: no error")
			}
		})
	}

	var state map[string]struct {
		Refreshes []string
		Playlists []struct{ Items []string }
	}
	mocktest.GetJSON(t, ctx, mockURL, "/_mock/mediaservers", &state)
	if got := state["plex"].Refreshes; len(got) != 1 ||
		got[0] != "section 1 /media/movies/The Mock Heist (2021)" {
		t.Errorf("plex refreshes = %q", got)
	}
	items := []string{"jellyfin", "emby"}
	for itemIndex := range items {
		name := items[itemIndex]
		if got := state[name]; len(got.Refreshes) != 1 || len(got.Playlists) != 1 ||
			len(got.Playlists[0].Items) != 1 {
			t.Errorf("%s state = %+v", name, got)
		}
	}
}

func testMockComics(t *testing.T) {
	ctx := t.Context()
	t.Run("AniList", func(t *testing.T) {
		hits, err := anilist.SearchManga(ctx, "Stub Hunter")
		if err != nil || len(hits) != 1 || hits[0].ID != 770001 || hits[0].StartYear != 2012 ||
			strings.Contains(hits[0].Summary, "<") {
			t.Fatalf("search = %+v, %v", hits, err)
		}
		list, err := anilist.UserMangaList(ctx, "mock")
		if err != nil || len(list) != 2 || list[0].ReadVolumes != 2 || list[1].Volumes != 3 {
			t.Fatalf("user list = %+v, %v", list, err)
		}
		if _, err := anilist.UserMangaList(ctx, "nobody"); err == nil {
			t.Error("unknown user: no error")
		}
	})
	t.Run("Comic Vine", func(t *testing.T) {
		hits, err := comicvine.SearchVolumes(ctx, "mock", "Mock Saga")
		if err != nil || len(hits) != 1 || hits[0].StartYear != 2015 ||
			hits[0].Publisher != "Mock Comics" {
			t.Fatalf("search = %+v, %v", hits, err)
		}
		vol, issues, err := comicvine.GetVolume(ctx, "mock", hits[0].ID)
		if err != nil || vol.Name != "Mock Saga" || len(issues) != 3 ||
			issues[0].Date != "2015-03-11" ||
			issues[2].Date != "2015-07-01" {
			t.Fatalf("volume = %+v, %+v, %v", vol, issues, err)
		}
		if _, err := comicvine.SearchVolumes(ctx, "", "Mock Saga"); err == nil {
			t.Error("no key: no error")
		}
	})
}

func testMockGames(t *testing.T) {
	ctx := t.Context()
	t.Run("IGDB", func(t *testing.T) {
		c := igdb.Get("mock", "secret")
		games, err := c.Search(ctx, "Super Mock World", []int{19, 58}, 20)
		if err != nil || len(games) != 1 || games[0].Year != 1991 ||
			games[0].CoverID != "mock770001" {
			t.Fatalf("search = %+v, %v", games, err)
		}
		details, err := c.SearchDetails(ctx, "Super Mock World", nil, 10)
		if err != nil || len(details) != 1 || len(details[0].Genres) != 2 ||
			len(details[0].AgeRatings) != 2 ||
			len(details[0].Releases) != 2 {
			t.Fatalf("details = %+v, %v", details, err)
		}
		if games, err := c.Search(
			ctx,
			"Super Mock World",
			[]int{29},
			20,
		); err != nil ||
			len(games) != 0 {
			t.Fatalf("other platform = %+v, %v", games, err)
		}
		if _, err := igdb.Get("mock", "").Search(ctx, "x", nil, 1); err == nil {
			t.Error("no secret: no error")
		}
	})
	t.Run("TheGamesDB", func(t *testing.T) {
		c := thegamesdb.Get("mock")
		if left, _, err := c.Allowance(ctx); err != nil || left <= 0 {
			t.Fatalf("allowance = %d, %v", left, err)
		}
		platforms, err := c.Platforms(ctx)
		if err != nil || len(platforms) != 3 {
			t.Fatalf("platforms = %+v, %v", platforms, err)
		}
		games, err := c.SearchGames(ctx, "Stub Quest", []int{18, 36})
		if err != nil || len(games) != 1 || games[0].Rating != "T - Teen" ||
			!strings.HasSuffix(games[0].BoxArt, "/medium/boxart/front/770002-1.jpg") {
			t.Fatalf("games = %+v, %v", games, err)
		}
	})
	t.Run("ScreenScraper", func(t *testing.T) {
		cred := screenscraper.Credentials{
			DevID:       "mock",
			DevPassword: "mock",
			User:        "mock",
			Password:    "mock",
		}
		if err := screenscraper.CheckCredentials(ctx, cred); err != nil {
			t.Fatal(err)
		}
		game, err := screenscraper.Lookup(
			ctx,
			cred,
			screenscraper.Systems["snes"],
			"1234ABCD",
			"Super Mock World (USA).sfc",
			524288,
		)
		if err != nil || game.ID != 770001 || !strings.Contains(game.BoxURL, "box-2D(eu)") {
			t.Fatalf("lookup = %+v, %v", game, err)
		}
		if box, err := screenscraper.Fetch(ctx, game.BoxURL); err != nil || len(box) < 100 {
			t.Fatalf("box art: %d bytes, %v", len(box), err)
		}
		if _, err := screenscraper.Lookup(
			ctx,
			cred,
			4,
			"0",
			"Unknown Game.sfc",
			1,
		); !errors.Is(
			err,
			screenscraper.ErrNotFound,
		) {
			t.Errorf("unknown game: %v", err)
		}
	})
}

func testMockSubtitles(t *testing.T) {
	p := opensubtitles.NewProvider(
		base.ClientConfig{Timeout: 3 * time.Second, APIKey: "mock"},
		"user",
		"secret",
	)
	if err := p.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	subs, err := p.Search(
		t.Context(),
		opensubtitles.Query{
			ParentImdbID: "tt7700101",
			Season:       1,
			Episode:      2,
			Languages:    []string{"de"},
		},
	)
	if err != nil || len(subs) != 1 || subs[0].Language != "de" ||
		!strings.Contains(subs[0].Release, "S01E02") {
		t.Fatalf("search = %+v, %v", subs, err)
	}
	data, err := p.Download(t.Context(), subs[0].FileID)
	if err != nil || !strings.Contains(string(data), "-->") {
		t.Fatalf("download = %q, %v", data, err)
	}
}

func testMockPlaces(t *testing.T) {
	place, country, err := nominatim.Place(t.Context(), 52.5, 9.5, "en")
	if err != nil || place != "Mockhausen" || country != "Mockland" {
		t.Fatalf("place = %q, %q, %v", place, country, err)
	}
	hits, err := nominatim.Search(t.Context(), "Placeholder City", "en", 5)
	if err != nil || len(hits) != 1 || hits[0].Lat != 48.1 {
		t.Fatalf("search = %+v, %v", hits, err)
	}
}

func mockRelease(
	t *testing.T,
	ctx context.Context,
	host string,
	torrent bool,
	query string,
) (*newznab.Provider, apiexternal_v2.Nzb) {
	t.Helper()
	protocol := "usenet"
	if torrent {
		protocol = "torrent"
	}
	address := "http://" + host
	p := newznab.NewProvider(newznab.ProviderConfig{
		IndexerName: host, BaseURL: address, APIKey: "mock", Protocol: protocol, TimeoutSeconds: 3,
	})
	if err := p.TestConnection(ctx); err != nil {
		t.Fatalf("%s capabilities: %v", host, err)
	}

	results, err := p.ExecuteRequest(ctx, address+"/api?"+query, "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) == 0 || results[0].NZB.IsTorrent != torrent ||
		results[0].NZB.DownloadURL == "" {
		t.Fatalf("%s returned no usable release", host)
	}
	return p, results[0].NZB
}

func testMockDownloads(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	category := "provider-test-" + rand.Text()
	_, nzb := mockRelease(t, ctx, "indexer.mock", false, "t=movie&imdbid=tt7700001")
	_, torrent := mockRelease(t, ctx, "torznab.mock", true, "t=search&q="+url.QueryEscape(category))

	names := []string{
		"sabnzbd",
		"nzbget",
		"qbittorrent",
		"deluge",
		"transmission",
		"vuze",
		"rtorrent",
		"aria2",
	}
	for nameIndex := range names {
		name := names[nameIndex]
		t.Run(name, func(t *testing.T) {
			client, err := providers.NewDownloadClient(&config.DownloaderConfig{
				Name:     name,
				DlType:   name,
				Hostname: name + ".mock",
				Username: "mock",
				Password: "mock",
			})
			if err != nil {
				t.Fatal(err)
			}
			p, ok := client.(interface {
				TestConnection(context.Context) error
				apiexternal_v2.DownloadStateLister
				apiexternal_v2.DownloadRemover
			})
			if !ok {
				t.Fatalf("%T does not support connection, state and removal", client)
			}
			if err := p.TestConnection(ctx); err != nil {
				t.Fatalf("connect: %v", err)
			}

			id := addMockDownload(t, ctx, client, category, nzb.DownloadURL, torrent.DownloadURL)
			defer func() {
				if err := p.RemoveDownload(ctx, id, false); err != nil {
					t.Errorf("remove %q: %v", id, err)
				}
			}()
			states, err := p.DownloadStates(ctx)
			if err != nil {
				t.Fatal(err)
			}
			state, ok := states[apiexternal_v2.NormalizeDownloadID(id)]
			if !ok || state.Name == "" || state.State == "" ||
				state.State == apiexternal_v2.DownloadFailed {
				t.Fatalf("no usable state for download %q in %+v", id, states)
			}
		})
	}
}

func addMockDownload(
	t *testing.T,
	ctx context.Context,
	client any,
	category, nzb, torrent string,
) string {
	t.Helper()
	var id string
	switch c := client.(type) {
	case interface {
		AddNZBURL(context.Context, string, string, string, int, bool) (string, error)
	}:
		var err error
		id, err = c.AddNZBURL(ctx, nzb, category, category+".nzb", 0, false)
		if err != nil {
			t.Fatal(err)
		}
	case interface {
		AddTorrent(context.Context, apiexternal_v2.TorrentAddRequest) (*apiexternal_v2.TorrentAddResponse, error)
	}:
		r, err := c.AddTorrent(
			ctx,
			apiexternal_v2.TorrentAddRequest{URL: torrent, Category: category, Label: category},
		)
		if err != nil || r == nil || !r.Success {
			t.Fatalf("add torrent: %+v, %v", r, err)
		}
		id = r.Hash
		if gid, ok := strings.CutPrefix(r.Message, "gid "); ok {
			id = gid
		}
	default:
		t.Fatalf("%T does not support adding a download", client)
	}
	if id == "" {
		t.Fatal("download client returned no job ID")
	}
	return id
}

func testMockNotifications(t *testing.T, mockURL string) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	type message struct{ Service, Title, Text string }
	cfg := base.ClientConfig{Timeout: 3 * time.Second}
	title := "Mock provider test " + rand.Text()
	for name, p := range map[string]apiexternal_v2.NotificationProvider{
		"apprise":    apprise.NewProvider("apprise.mock", 8000, "", []string{"gotify://gotify.mock/mock"}, false),
		"gotify":     gotify.NewProviderWithConfig(cfg, "gotify.mock", 80, "mock", false),
		"pushbullet": pushbullet.NewProvider("mock"),
		"pushover":   pushover.NewProviderWithConfig(cfg, "mock", "mock"),
	} {
		t.Run(name, func(t *testing.T) {
			if err := p.TestConnection(ctx); err != nil {
				t.Fatal(err)
			}
			const body = "Recorded by mockserver"
			resp, err := p.SendNotification(
				ctx,
				apiexternal_v2.NotificationRequest{Title: title, Message: body},
			)
			if err != nil || resp == nil || !resp.Success {
				t.Fatalf("send notification: %+v, %v", resp, err)
			}
			var received []message
			mocktest.GetJSON(t, ctx, mockURL, "/_mock/messages", &received)
			items := received
			for itemIndex := range items {
				m := items[itemIndex]
				if m == (message{name, title, body}) {
					return
				}
			}
			t.Fatalf("mockserver did not record the %s notification", name)
		})
	}
}
