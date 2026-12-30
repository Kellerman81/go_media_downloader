package suggest

import (
	"slices"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// kindSQL is how the features of a kind's metadata rows are read.
type kindSQL struct {
	table  string
	genre  string // column ("''" none)
	year   string
	rating string // 0-10
	lang   string // original language column ("''" none)
	imdb   string // IMDb id column ("''" none): TV movies get the genre TV Movie
	// people: db_id and id of the people of the rows (%s: the ids), "" for
	// media_cast (movies, series); with names (name).
	people string
}

var kinds = map[string]kindSQL{
	"movie": {
		table:  "dbmovies",
		genre:  "genres",
		year:   "year",
		rating: "vote_average",
		lang:   "original_language",
		imdb:   "imdb_id",
	},
	"series": {
		table:  "dbseries",
		genre:  "genre",
		year:   "CAST(COALESCE(substr(firstaired, 1, 4), '0') AS INTEGER)",
		rating: "CAST(NULLIF(rating, '') AS REAL)",
		lang:   "language",
		imdb:   "''",
	},
	"album": {
		table:  "dbalbums",
		genre:  "genres",
		year:   "year",
		rating: "0",
		lang:   "''",
		imdb:   "''",
		people: "SELECT daa.dbalbum_id AS db_id, daa.dbartist_id AS id, ar.name FROM dbalbum_artists daa " +
			"INNER JOIN dbartists ar ON ar.id = daa.dbartist_id WHERE daa.dbalbum_id IN (%s)",
	},
	"audiobook": {
		table:  "dbaudiobooks",
		genre:  "''",
		year:   "year",
		rating: "2 * average_rating",
		lang:   "''",
		imdb:   "''",
		people: "SELECT daa.dbaudiobook_id AS db_id, daa.dbauthor_id AS id, au.name FROM dbaudiobook_authors daa " +
			"INNER JOIN dbauthors au ON au.id = daa.dbauthor_id WHERE daa.dbaudiobook_id IN (%s)",
	},
	"book": {
		table:  "dbbooks",
		genre:  "genres",
		year:   "year",
		rating: "2 * average_rating",
		lang:   "''",
		imdb:   "''",
		people: "SELECT d.id AS db_id, d.dbauthor_id AS id, au.name FROM dbbooks d " +
			"INNER JOIN dbauthors au ON au.id = d.dbauthor_id WHERE d.id IN (%s)",
	},
	"comic": {
		table: "dbcomics", genre: "genres", year: "year", rating: "0", lang: "''", imdb: "''",
	},
}

// TVMovie is the genre of TV movies: TMDB has it, IMDb's title type
// tvMovie gives it (a library of TV movies, Hallmark's say, prefers them).
const TVMovie = "TV Movie"

// markTVMovies gives the TV movies among titles (by IMDb id) the genre
// TVMovie, by their IMDb title type (local IMDb database).
func markTVMovies(byIMDb map[string]*Features) {
	if len(byIMDb) == 0 || database.Getdb(true) == nil {
		return
	}

	ids := make([]any, 0, len(byIMDb))
	for id := range byIMDb {
		ids = append(ids, id)
	}

	items := database.GetrowsN[string](true, uint(len(ids)),
		logger.JoinStrings(
			"SELECT tconst FROM imdb_titles WHERE title_type = 'tvMovie' AND tconst IN (?",
			strings.Repeat(", ?", len(ids)-1),
			")",
		), ids...)
	for itemIndex := range items {
		id := items[itemIndex]
		if f := byIMDb[id]; f != nil && !slices.Contains(f.Genres, TVMovie) {
			f.Genres = append(f.Genres, TVMovie)
		}
	}
}

// Language is a language code as features keep it ("en", "de"; "" not
// known).
func Language(code string) string {
	code = strings.ToLower(strings.TrimSpace(code))
	if len(code) > 2 {
		code = code[:2]
	}

	return code
}

// Supported reports whether a kind (a library type) can be scored.
func Supported(kind string) bool {
	_, ok := kinds[kind]
	return ok
}

// CastPositions is how many of a title's billed cast count as its people.
const CastPositions = 10

// chunk is how many ids go into one IN list.
const chunk = 500

// Load reads the features of metadata rows of a kind (by db id) and names
// the people and companies in the profile (nil: not named).
func Load(kind *string, ids []uint, p *Profile) map[uint]*Features {
	k, ok := kinds[*kind]
	out := make(map[uint]*Features, len(ids))

	if !ok || len(ids) == 0 {
		return out
	}

	for start := 0; start < len(ids); start += chunk {
		part := ids[start:min(start+chunk, len(ids))]
		in := strings.Repeat(", ?", len(part))[2:]

		args := make([]any, len(part))
		for partIndex := range part {
			args[partIndex] = part[partIndex]
		}

		byIMDb := make(map[string]*Features)

		items := database.StructscanT[struct {
			ID     uint    `db:"id"`
			Genre  string  `db:"genre"`
			Year   int     `db:"year"`
			Rating float64 `db:"rating"`
			Lang   string  `db:"lang"`
			IMDb   string  `db:"imdb"`
		}](false, uint(len(part)), logger.JoinStrings(
			"SELECT id, COALESCE(",
			k.genre,
			", '') AS genre, COALESCE(",
			k.year,
			", 0) AS year, COALESCE(",
			k.rating,
			", 0) AS rating, COALESCE(",
			k.lang,
			", '') AS lang, COALESCE(",
			k.imdb,
			", '') AS imdb FROM ",
			k.table,
			" WHERE id IN (",
			in,
			")",
		), args...)
		for itemIndex := range items {
			r := items[itemIndex]
			f := &Features{
				Genres:   SplitGenres(r.Genre),
				Year:     r.Year,
				Rating:   r.Rating,
				Language: Language(r.Lang),
			}

			out[r.ID] = f

			if r.IMDb != "" {
				byIMDb[r.IMDb] = f
			}
		}

		markTVMovies(byIMDb)

		type link struct {
			DbID uint   `db:"db_id"`
			ID   int    `db:"id"`
			Name string `db:"name"`
		}

		var people []link

		switch {
		case k.people != "":
			people = database.StructscanT[link](
				false,
				0,
				strings.Replace(k.people, "%s", in, 1),
				args...)

		case *kind == "movie" || *kind == "series":
			people = database.StructscanT[link](
				false,
				0,
				logger.JoinStrings(
					"SELECT db_id, person_id AS id, name FROM media_cast WHERE kind = ? AND position < ? AND person_id > 0 AND db_id IN (",
					in,
					")",
				),
				append([]any{kind, CastPositions}, args...)...)

			values := database.StructscanT[link](false, 0,
				logger.JoinStrings(
					"SELECT db_id, company_id AS id, name FROM media_companies WHERE kind = ? AND role = 'production' AND company_id > 0 AND db_id IN (",
					in,
					")",
				),
				append([]any{kind}, args...)...)
			for valueIndex := range values {
				c := values[valueIndex]
				if f := out[c.DbID]; f != nil {
					f.Companies = append(f.Companies, c.ID)
				}

				if p != nil {
					p.Name("c", c.ID, c.Name)
				}
			}
		}

		for peopleIndex := range people {
			l := people[peopleIndex]
			if f := out[l.DbID]; f != nil {
				f.People = append(f.People, l.ID)
			}

			if p != nil {
				p.Name("p", l.ID, l.Name)
			}
		}
	}

	return out
}
