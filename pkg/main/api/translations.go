package api

import (
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// The pages show metadata texts (titles, overviews) in the account's
// language (requestLanguage) where metadata_translations has them, else as
// stored.

// libTranslate puts the translations into lang of their titles and
// overviews into grid rows.
func libTranslate(k *libKind, rows []libRow, lang string) {
	mediaType := database.TranslationMediaType(k.DbTable)
	if mediaType == "" || len(rows) == 0 {
		return
	}

	ids := make([]uint, 0, len(rows))
	for rowIndex := range rows {
		ids = append(ids, rows[rowIndex].DbID)
	}

	trs := database.TranslationsIn(mediaType, lang, ids)

	for rowIndex2 := range rows {
		tr := trs[rows[rowIndex2].DbID]
		if v := tr["title"]; v != "" {
			rows[rowIndex2].Title, rows[rowIndex2].NoTitle = v, false
		}

		if v := firstText(tr["overview"], tr["description"]); v != "" {
			rows[rowIndex2].Overview = v
		}
	}
}

// libTranslateEpisodes translates the episode view's rows: the episode's
// title and overview, the series name.
func libTranslateEpisodes(rows []libEpRow, lang string) {
	if len(rows) == 0 {
		return
	}

	eps, series := make([]uint, 0, len(rows)), make([]uint, 0, len(rows))
	for rowIndex := range rows {
		eps = append(eps, rows[rowIndex].EpDbID)
		series = append(series, rows[rowIndex].DbID)
	}

	epTr := database.TranslationsIn("dbserie_episode", lang, eps)
	serTr := database.TranslationsIn("dbserie", lang, series)

	for rowIndex2 := range rows {
		r := &rows[rowIndex2]

		r.Title = firstText(epTr[r.EpDbID]["title"], r.Title)
		r.Overview = firstText(epTr[r.EpDbID]["overview"], r.Overview)
		r.Sub = firstText(serTr[r.DbID]["title"], r.Sub)
	}
}

// translateCalendarEvents puts the translations into lang into calendar
// events: movies, series (name, episode title and overview), audiobooks
// and books.
func translateCalendarEvents(events []calendarEvent, lang string) {
	ids := make(map[string][]uint)
	key := func(s string) uint {
		n, _ := strconv.ParseUint(s, 10, 64)
		return uint(n)
	}

	types := map[string]string{"movie": "dbmovie", "audiobook": "dbaudiobook", "book": "dbbook"}

	for eventIndex := range events {
		e := &events[eventIndex]
		if e.Type == "series" {
			ids["dbserie_episode"] = append(ids["dbserie_episode"], key(e.dbKey))
			ids["dbserie"] = append(ids["dbserie"], key(e.coverKey))
		} else if mt := types[e.Type]; mt != "" {
			ids[mt] = append(ids[mt], key(e.dbKey))
		}
	}

	if len(ids) == 0 {
		return
	}

	trs := make(map[string]map[uint]map[string]string, len(ids))
	for mt, list := range ids {
		trs[mt] = database.TranslationsIn(mt, lang, list)
	}

	for eventIndex2 := range events {
		e := &events[eventIndex2]

		if e.Type != "series" {
			tr := trs[types[e.Type]][key(e.dbKey)]

			e.Title = firstText(tr["title"], e.Title)
			e.Overview = firstText(tr["overview"], tr["description"], e.Overview)

			continue
		}

		name := e.Title
		if e.EpTitle != "" {
			name = e.Show
		}

		ep := trs["dbserie_episode"][key(e.dbKey)]

		name = firstText(trs["dbserie"][key(e.coverKey)]["title"], name)
		e.Overview = firstText(ep["overview"], e.Overview)

		if e.EpTitle = firstText(ep["title"], e.EpTitle); e.EpTitle != "" {
			e.Show, e.Title = name, logger.JoinStrings(name, " - ", e.EpTitle)
		} else {
			e.Title = name
		}
	}
}

// firstText is the first text that isn't empty.
func firstText(texts ...string) string {
	for textIndex := range texts {
		s := texts[textIndex]
		if s != "" {
			return s
		}
	}

	return ""
}

// translatePlayMeta puts the translations into lang into the player's
// metadata of a file: dbID is its dbmovies, dbseries or dbaudiobooks row,
// epID its dbserie_episodes row.
func translatePlayMeta(m *playMeta, kind, lang, dbID, epID string) {
	id, _ := strconv.ParseUint(dbID, 10, 64)
	if lang == "" || id == 0 {
		return
	}

	// rename swaps the entry's name in Sub (series · S01E02, author · book).
	rename := func(old *string, tr string) {
		if tr == "" || tr == *old {
			return
		}

		if *old != "" {
			m.Sub = strings.Replace(m.Sub, *old, tr, 1)
		}

		*old = tr
	}

	switch kind {
	case "movie":
		tr := database.TranslationsIn("dbmovie", lang, []uint{uint(id)})[uint(id)]

		m.Title = firstText(tr["title"], m.Title)
		m.Overview = firstText(tr["overview"], m.Overview)

	case "episode":
		tr := database.TranslationsIn("dbserie", lang, []uint{uint(id)})[uint(id)]
		rename(&m.Artist, tr["title"])

		m.Overview = firstText(tr["overview"], m.Overview)

		ep, _ := strconv.ParseUint(epID, 10, 64)
		if ep <= 0 {
			break
		}

		etr := database.TranslationsIn("dbserie_episode", lang, []uint{uint(ep)})[uint(ep)]
		if v := etr["title"]; v != "" {
			if m.Title == m.EpisodeTitle {
				m.Title = v
			}

			m.EpisodeTitle = v
		}

		m.EpisodeOverview = firstText(etr["overview"], m.EpisodeOverview)

	case "audiobook":
		tr := database.TranslationsIn("dbaudiobook", lang, []uint{uint(id)})[uint(id)]
		rename(&m.Album, tr["title"])

		m.Overview = firstText(tr["description"], m.Overview)
	}
}
