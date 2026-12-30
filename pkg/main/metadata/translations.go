package metadata

import (
	"context"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
)

// Translations of the metadata texts (database.SetTranslation) into the
// metadata_language of the media groups of a type, fetched with the
// metadata of an entry. A text the source has no translation of, or only
// the original, gets no row: the pages show the original then.

// TranslateMovie fetches a movie's title, overview and tagline from TMDB.
func TranslateMovie(ctx context.Context, m *database.Dbmovie) {
	langs := config.MetadataLanguages(config.MediaTypeMovie)
	if len(langs) == 0 || m.ID == 0 || m.MoviedbID == 0 {
		return
	}

	p := providers.GetTMDB()
	if p == nil {
		return
	}

	trs, err := p.GetMovieTranslations(ctx, m.MoviedbID)
	if err != nil {
		logger.Logtype("warn", 1).Err(err).Int("tmdb", m.MoviedbID).Msg("Get movie translations")

		return
	}

	mediaType, titleField, overviewField, taglineField := "dbmovie", "title", "overview", "tagline"
	for langIndex, lang := range langs {
		tr := findTranslation(trs, lang)
		database.SetTranslation(
			&mediaType,
			&m.ID,
			&titleField,
			&langs[langIndex],
			&tr.Title,
			m.Title,
		)
		database.SetTranslation(
			&mediaType,
			&m.ID,
			&overviewField,
			&langs[langIndex],
			&tr.Overview,
			m.Overview,
		)
		database.SetTranslation(
			&mediaType,
			&m.ID,
			&taglineField,
			&langs[langIndex],
			&tr.Tagline,
			m.Tagline,
		)
	}
}

// TranslateSerie fetches a series' name and overview and its episodes'
// titles and overviews from TVDB.
func TranslateSerie(ctx context.Context, s *database.Dbserie) {
	langs := config.MetadataLanguages(config.MediaTypeSeries)
	if len(langs) == 0 || s.ID == 0 || s.ThetvdbID == 0 {
		return
	}

	p := providers.GetTVDB()
	if p == nil {
		return
	}

	episodes := database.StructscanT[struct {
		ID       uint   `db:"id"`
		Season   string `db:"season"`
		Episode  string `db:"episode"`
		Title    string `db:"title"`
		Overview string `db:"overview"`
	}](false, 100, "SELECT id, season, episode, COALESCE(title, '') AS title, COALESCE(overview, '') AS overview FROM dbserie_episodes WHERE dbserie_id = ?", &s.ID)

	mediaType, episodeType, titleField, overviewField := "dbserie", "dbserie_episode", "title", "overview"
	for langIndex, lang := range langs {
		tr, err := p.GetSeriesTranslation(ctx, s.ThetvdbID, lang)
		if err != nil {
			logger.Logtype("warn", 1).
				Err(err).
				Int(logger.StrTvdb, s.ThetvdbID).
				Str("language", lang).
				Msg("Get series translation")

			continue
		}

		database.SetTranslation(
			&mediaType,
			&s.ID,
			&titleField,
			&langs[langIndex],
			&tr.Title,
			s.Seriename,
		)
		database.SetTranslation(
			&mediaType,
			&s.ID,
			&overviewField,
			&langs[langIndex],
			&tr.Overview,
			s.Overview,
		)

		if len(episodes) == 0 {
			continue
		}

		eps, err := p.GetEpisodeTranslations(ctx, s.ThetvdbID, lang)
		if err != nil {
			logger.Logtype("warn", 1).
				Err(err).
				Int(logger.StrTvdb, s.ThetvdbID).
				Str("language", lang).
				Msg("Get episode translations")

			continue
		}

		byNumber := make(map[string]apiexternal_v2.EpisodeTranslation, len(eps))
		for epIndex := range eps {
			e := eps[epIndex]

			byNumber[logger.JoinStrings(strconv.Itoa(e.Season), "x", strconv.Itoa(e.Episode))] = e
		}

		for episodeIndex := range episodes {
			e := &episodes[episodeIndex]
			season, err1 := strconv.Atoi(e.Season)
			episode, err2 := strconv.Atoi(e.Episode)

			if err1 != nil || err2 != nil {
				continue
			}

			tr := byNumber[logger.JoinStrings(strconv.Itoa(season), "x", strconv.Itoa(episode))]
			database.SetTranslation(
				&episodeType,
				&e.ID,
				&titleField,
				&langs[langIndex],
				&tr.Title,
				e.Title,
			)
			database.SetTranslation(
				&episodeType,
				&e.ID,
				&overviewField,
				&langs[langIndex],
				&tr.Overview,
				e.Overview,
			)
		}
	}
}

// audnexRegions are the Audible marketplaces of the languages.
var audnexRegions = map[string]string{
	"en": "us",
	"de": "de",
	"fr": "fr",
	"es": "es",
	"it": "it",
	"ja": "jp",
}

// TranslateAudiobook fetches an audiobook's title and description from the
// Audible marketplace of each language (Audnex); only an edition in that
// language counts.
func TranslateAudiobook(ctx context.Context, a *database.Dbaudiobook) {
	langs := config.MetadataLanguages(config.MediaTypeAudiobook)
	if len(langs) == 0 || a.ID == 0 || a.ASIN == "" {
		return
	}

	p := providers.GetAudnex()
	if p == nil {
		return
	}

	mediaType, titleField, descriptionField := "dbaudiobook", "title", "description"
	for langIndex, lang := range langs {
		region := audnexRegions[lang]
		if region == "" {
			continue
		}

		var title, description string

		d, err := p.GetBookByASIN(ctx, a.ASIN, region)
		if err == nil && d != nil && config.LanguageCode(d.Language) == lang {
			title, description = d.Title, d.Description
			if description == "" {
				description = d.Summary
			}
		}

		database.SetTranslation(&mediaType, &a.ID, &titleField, &langs[langIndex], &title, a.Title)
		database.SetTranslation(
			&mediaType,
			&a.ID,
			&descriptionField,
			&langs[langIndex],
			&description,
			a.Description,
		)
	}
}

// TranslateBook fetches a book's title in the group languages from the
// editions of its OpenLibrary work ("Die Säulen der Erde"), and returns
// them by language: they are also the titles its releases carry. OpenLibrary
// has no translated descriptions.
func TranslateBook(ctx context.Context, b *database.Dbbook) map[string]string {
	langs := config.MetadataLanguages(config.MediaTypeBook)
	if len(langs) == 0 || b.ID == 0 || !strings.HasSuffix(b.OpenlibraryID, "W") {
		return nil
	}

	p := getOpenLibraryProvider()
	if p == nil {
		return nil
	}

	titles, err := p.WorkTitles(ctx, b.OpenlibraryID, langs)
	if err != nil {
		logger.Logtype("debug", 1).Err(err).Str("work", b.OpenlibraryID).Msg("book titles")

		return nil
	}

	mediaType, titleField := "dbbook", "title"
	for langIndex, lang := range langs {
		database.SetTranslation(
			&mediaType,
			&b.ID,
			&titleField,
			&langs[langIndex],
			new(titles[lang]),
			b.Title,
		)
	}

	return titles
}

// findTranslation is the translation into lang; empty when there is none.
func findTranslation(trs []apiexternal_v2.Translation, lang string) apiexternal_v2.Translation {
	for trIndex := range trs {
		tr := trs[trIndex]
		if tr.Language == lang {
			return tr
		}
	}

	return apiexternal_v2.Translation{}
}
