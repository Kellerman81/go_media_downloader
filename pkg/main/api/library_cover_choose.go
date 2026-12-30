package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/gin-gonic/gin"
)

// A cover an admin chose from the providers' pictures or uploaded is kept in
// the "chosen" folder of the cover cache as <type>-<db id>.<ext>. It comes
// before every other source (libraryCoverFile), so a metadata refresh that
// writes a new cover URL doesn't replace it, and emptying the cover cache
// leaves the folder alone.

// coverChosenDir is the folder of the chosen covers.
func coverChosenDir() string { return filepath.Join(coverCacheDir(), coverChosenFolder) }

const coverChosenFolder = "chosen"

func coverChosenBase(typ string, id uint64) string {
	return logger.JoinStrings(typ, "-", strconv.FormatUint(id, 10))
}

// chosenCover is the chosen cover of a db* row, if there is one.
func chosenCover(typ string, id uint64) (string, bool) {
	path, _, ok := cachedFileStat(coverChosenDir(), coverChosenBase(typ, id))
	return path, ok
}

// removeChosenCover deletes a row's chosen cover and its thumbnail.
func removeChosenCover(typ string, id uint64) {
	base := coverChosenBase(typ, id)
	items := []string{base, logger.JoinStrings(base, "-t400")}

	for itemIndex := range items {
		b := items[itemIndex]
		exts := coverExts

		for extIndex := range exts {
			ext := exts[extIndex]

			_ = os.Remove(filepath.Join(coverChosenDir(), logger.JoinStrings(b, ext)))
		}
	}
}

// saveChosenCover stores an image as a row's chosen cover (shrunk and
// re-encoded like the other covers).
func saveChosenCover(typ string, id uint64, data []byte, typeOrExt string) error {
	if !strings.HasPrefix(http.DetectContentType(data), "image/") {
		return errors.New(t("This is not a picture."))
	}

	removeChosenCover(typ, id)

	_, err := saveCover(
		coverChosenDir(),
		coverChosenBase(typ, id),
		coverSrcTag("chosen"),
		data,
		typeOrExt,
	)

	return err
}

// coverOption is a picture a provider offers as a cover.
type coverOption struct {
	URL    string `json:"url"`             // the picture
	Thumb  string `json:"thumb,omitempty"` // a small version for the choice
	Source string `json:"source"`
	Size   string `json:"size,omitempty"`
}

// coverChoiceTarget checks an admin request for a cover of :type/:id.
func coverChoiceTarget(c *gin.Context) (string, uint64, bool) {
	typ := c.Param("type")
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)

	if _, ok := coverSources[typ]; !ok || err != nil || !accessOf(c).Admin() {
		c.AbortWithStatus(http.StatusNotFound)

		return "", 0, false
	}

	return typ, id, true
}

// HandleLibraryCoverOptions lists the pictures the providers offer as the
// cover of a db* row (/library/coveroptions/:type/:id), the stored
// cover first; chosen tells whether an admin chose one.
func HandleLibraryCoverOptions(c *gin.Context) {
	typ, id, ok := coverChoiceTarget(c)
	if !ok {
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()

	_, chosen := chosenCover(typ, id)
	c.JSON(http.StatusOK, gin.H{"chosen": chosen, "options": coverOptions(ctx, typ, &id)})
}

// coverOptions asks the providers that fit the type, all at once.
func coverOptions(ctx context.Context, typ string, id *uint64) []coverOption {
	src := coverSources[typ]
	stored := database.Getdatarow[string](
		false,
		logger.JoinStrings(
			"SELECT COALESCE(",
			src.Column,
			", '') FROM ",
			src.Table,
			" WHERE id = ?",
		),
		id,
	)

	var sources []func(context.Context) []coverOption

	switch typ {
	case "movie":
		sources = append(sources, func(ctx context.Context) []coverOption {
			tmdb := database.Getdatarow[int](
				false,
				"SELECT COALESCE(moviedb_id, 0) FROM dbmovies WHERE id = ?",
				id,
			)
			if p := providers.GetTMDB(); p != nil && tmdb > 0 {
				if imgs, err := p.GetMovieImages(ctx, tmdb); err == nil {
					return tmdbCoverOptions(imgs.Posters)
				}
			}

			return nil
		})

	case "series":
		sources = append(sources, func(ctx context.Context) []coverOption {
			tvdb := database.Getdatarow[int](
				false,
				"SELECT COALESCE(thetvdb_id, 0) FROM dbseries WHERE id = ?",
				id,
			)
			p := providers.GetTMDB()

			if p == nil || tvdb <= 0 {
				return nil
			}

			s, err := p.FindSeriesByTVDbID(ctx, tvdb)
			if err != nil || s == nil || s.ID <= 0 {
				return nil
			}

			if imgs, err := p.GetSeriesImages(ctx, s.ID); err == nil {
				return tmdbCoverOptions(imgs.Posters)
			}

			return nil
		})

	case "album":
		var a struct {
			Title, Artist, Group string
		}

		a.Title = database.Getdatarow[string](
			false,
			"SELECT COALESCE(title, '') FROM dbalbums WHERE id = ?",
			id,
		)
		a.Artist = database.Getdatarow[string](
			false,
			"SELECT COALESCE((SELECT ar.name FROM dbalbum_artists daa "+
				"INNER JOIN dbartists ar ON ar.id = daa.dbartist_id WHERE daa.dbalbum_id = ? ORDER BY daa.position LIMIT 1), '')",
			id,
		)
		a.Group = database.Getdatarow[string](false,
			"SELECT COALESCE(musicbrainz_release_group_id, '') FROM dbalbums WHERE id = ?", id)

		if a.Group != "" {
			sources = append(sources, func(ctx context.Context) []coverOption {
				return coverArtArchiveOptions(ctx, a.Group)
			})
		}

		if a.Title != "" {
			sources = append(sources,
				func(ctx context.Context) []coverOption {
					if p := providers.GetITunes(); p != nil {
						if res, err := p.SearchAlbums(ctx, a.Artist, a.Title, 10); err == nil {
							return releaseCoverOptions("iTunes", res)
						}
					}

					return nil
				},
				func(ctx context.Context) []coverOption {
					if p := providers.GetDeezer(); p != nil {
						if res, err := p.SearchAlbums(
							ctx,
							strings.TrimSpace(logger.JoinStrings(a.Artist, " ", a.Title)),
							10,
						); err == nil {
							return releaseCoverOptions("Deezer", res)
						}
					}

					return nil
				})
		}

	case "book", "audiobook":
		table, authors, link := "dbbooks", "dbbook_authors", "dbbook_id"
		if typ == "audiobook" {
			table, authors, link = "dbaudiobooks", "dbaudiobook_authors", "dbaudiobook_id"
		}

		title := database.Getdatarow[string](
			false,
			logger.JoinStrings("SELECT COALESCE(title, '') FROM ", table, " WHERE id = ?"),
			id,
		)
		author := database.Getdatarow[string](
			false,
			logger.JoinStrings(
				"SELECT COALESCE((SELECT au.name FROM ",
				authors,
				" r ",
				"INNER JOIN dbauthors au ON au.id = r.dbauthor_id WHERE r.",
				link,
				" = ? ORDER BY r.position LIMIT 1), '')",
			),
			id,
		)

		var work string

		if typ == "book" {
			work = database.Getdatarow[string](
				false,
				"SELECT COALESCE(openlibrary_id, '') FROM dbbooks WHERE id = ?",
				id,
			)
		}

		if title != "" || work != "" {
			sources = append(sources, func(ctx context.Context) []coverOption {
				return openLibraryCoverOptions(ctx, work, title, author)
			})
		}
	}

	results := make([][]coverOption, len(sources))

	var wg sync.WaitGroup

	for sourceIndex, f := range sources {
		wg.Go(func() { results[sourceIndex] = f(ctx) })
	}

	wg.Wait()

	out := make([]coverOption, 0, 32)
	seen := make(map[string]bool)
	add := func(o coverOption) {
		if o.URL != "" && !seen[o.URL] {
			seen[o.URL] = true
			out = append(out, o)
		}
	}

	if u := calendarImageURL(&stored, src.Base); strings.HasPrefix(u, "http") {
		add(coverOption{URL: u, Source: t("Current")})
	}

	for rIndex := range results {
		for elementIndex := range results[rIndex] {
			o := results[rIndex][elementIndex]
			add(o)
		}
	}

	return out
}

// tmdbCoverOptions are TMDB posters, the best voted first (as TMDB sends
// them), at most 40.
func tmdbCoverOptions(posters []apiexternal_v2.Image) []coverOption {
	out := make([]coverOption, 0, min(len(posters), 40))
	for posterIndex := range posters {
		p := posters[posterIndex]
		if p.FilePath == "" {
			continue
		}

		size := logger.JoinStrings(strconv.Itoa(p.Width), "×", strconv.Itoa(p.Height))
		if p.ISO639_1 != "" {
			size = logger.JoinStrings(size, " · ", p.ISO639_1)
		}

		out = append(out, coverOption{
			URL:    logger.JoinStrings("https://image.tmdb.org/t/p/w780", p.FilePath),
			Thumb:  logger.JoinStrings("https://image.tmdb.org/t/p/w185", p.FilePath),
			Source: "TMDB",
			Size:   size,
		})
		if len(out) == 40 {
			break
		}
	}

	return out
}

type coverArtArchiveOptionsBodyImages struct {
	Image      string            `json:"image"`
	Front      bool              `json:"front"`
	Thumbnails map[string]string `json:"thumbnails"`
}

// coverArtArchiveOptions are the front covers of a MusicBrainz release
// group's releases in the Cover Art Archive.
func coverArtArchiveOptions(ctx context.Context, group string) []coverOption {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		logger.JoinStrings("https://coverartarchive.org/release-group/", group), nil)
	if err != nil {
		return nil
	}

	resp, err := coverClient.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil
	}

	var body struct {
		Images []coverArtArchiveOptionsBodyImages `json:"images"`
	}

	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body) != nil {
		return nil
	}

	out := make([]coverOption, 0, len(body.Images))
	imgs := body.Images

	for imgIndex := range imgs {
		img := imgs[imgIndex]
		if img.Front && img.Image != "" {
			out = append(out, coverOption{
				URL:    img.Image,
				Thumb:  cmp.Or(img.Thumbnails["250"], img.Thumbnails["small"]),
				Source: "Cover Art Archive",
			})
		}
	}

	return out
}

// releaseCoverOptions are the covers of album search results.
func releaseCoverOptions(source string, res []apiexternal_v2.ReleaseSearchResult) []coverOption {
	out := make([]coverOption, 0, len(res))
	for reIndex := range res {
		r := res[reIndex]
		if r.CoverURL == "" {
			continue
		}

		size := r.Title
		if len(r.Artists) > 0 {
			size = logger.JoinStrings(r.Artists[0].Name, " – ", r.Title)
		}

		out = append(out, coverOption{URL: r.CoverURL, Source: source, Size: size})
	}

	return out
}

// openLibraryCoverOptions are the covers of a work's editions, else of the
// books found by title and author.
func openLibraryCoverOptions(ctx context.Context, work, title, author string) []coverOption {
	p := providers.GetOpenLibrary()
	if p == nil {
		return nil
	}

	var (
		res []apiexternal_v2.BookSearchResult
		err error
	)

	if work != "" {
		res, err = p.GetEditionsByWork(ctx, work, 40)
	}

	if work == "" || err != nil || len(res) == 0 {
		if title == "" {
			return nil
		}

		res, err = p.SearchBooks(ctx, title, author, 20)
		if err != nil {
			return nil
		}
	}

	out := make([]coverOption, 0, len(res))
	for reIndex := range res {
		b := res[reIndex]
		if b.CoverURL == "" {
			continue
		}

		full := b.CoverURL
		if strings.HasSuffix(full, "-M.jpg") || strings.HasSuffix(full, "-S.jpg") {
			full = logger.JoinStrings(full[:len(full)-6], "-L.jpg")
		}

		out = append(
			out,
			coverOption{URL: full, Thumb: b.CoverURL, Source: "Open Library", Size: b.Title},
		)
	}

	return out
}

// HandleLibraryCoverChoose sets a provider's picture as the cover of a db*
// row (POST /library/coverchoose/:type/:id, url), or with reset=1
// goes back to the automatic cover.
func HandleLibraryCoverChoose(c *gin.Context) {
	typ, id, ok := coverChoiceTarget(c)
	if !ok {
		return
	}

	if c.PostForm("reset") == "1" {
		removeChosenCover(typ, id)
		c.JSON(http.StatusOK, gin.H{"ok": true})

		return
	}

	u := strings.TrimSpace(c.PostForm("url"))
	if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("No picture chosen.")})

		return
	}

	data, typeOrExt, err := downloadCover(u)
	if err == nil {
		err = saveChosenCover(typ, id, data, typeOrExt)
	}

	if err != nil {
		logger.Logtype("warn", 0).Err(err).Str("url", u).Msg("Cover not chosen")
		c.JSON(
			http.StatusBadGateway,
			gin.H{"error": tf("The picture could not be loaded: %s", err.Error())},
		)

		return
	}

	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// HandleLibraryCoverUpload sets an uploaded picture as the cover of a db*
// row (POST /library/coverupload/:type/:id, file).
func HandleLibraryCoverUpload(c *gin.Context) {
	typ, id, ok := coverChoiceTarget(c)
	if !ok {
		return
	}

	fh, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("No picture chosen.")})

		return
	}

	if fh.Size > maxCoverBytes {
		c.JSON(
			http.StatusRequestEntityTooLarge,
			gin.H{"error": t("The picture is larger than 8 MB.")},
		)

		return
	}

	f, err := fh.Open()
	if err == nil {
		var data []byte

		if data, err = readCover(f); err == nil {
			err = saveChosenCover(typ, id, data, filepath.Ext(fh.Filename))
		}

		f.Close()
	}

	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})

		return
	}

	c.JSON(http.StatusOK, gin.H{"ok": true})
}
