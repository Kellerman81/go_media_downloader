package database

import "github.com/Kellerman81/go_media_downloader/pkg/main/logger"

// Age ratings of movies and series (certification, age_min; -1 not known)
// and the accounts' limit (users.max_age, -1 none).

// AgeRatingTodo is a movie or series without an age rating yet.
type AgeRatingTodo struct {
	ID       uint   `db:"id"`
	ExtID    int    `db:"ext_id"` // TMDB id of a movie, TheTVDB id of a series
	ImdbID   string `db:"imdb_id"`
	IsSeries bool
}

// MoviesWithoutAge are listed movies not asked for a rating yet, the
// newest first.
func MoviesWithoutAge(limit *int) []AgeRatingTodo {
	return StructscanT[AgeRatingTodo](false, 0,
		`select id, moviedb_id as ext_id, imdb_id from dbmovies where certification = ''
		and (moviedb_id > 0 or imdb_id <> '') and id in (select dbmovie_id from movies) order by id desc limit ?`, limit)
}

// SeriesWithoutAge are listed series not asked for a rating yet.
func SeriesWithoutAge(limit *int) []AgeRatingTodo {
	rows := StructscanT[AgeRatingTodo](false, 0,
		`select id, thetvdb_id as ext_id, imdb_id from dbseries where certification = ''
		and thetvdb_id > 0 and id in (select dbserie_id from series) order by id desc limit ?`, limit)
	for rowIndex := range rows {
		rows[rowIndex].IsSeries = true
	}

	return rows
}

// SetAgeRating stores a movie's or series' rating ("DE 12"; "-" asked,
// none found) and its age.
func SetAgeRating(series bool, id *uint, certification *string, age *int) {
	table := "dbmovies"
	if series {
		table = "dbseries"
	}

	ExecN(
		logger.JoinStrings("update ", table, " set certification = ?, age_min = ? where id = ?"),
		certification,
		age,
		id,
	)
}

// ResetAgeRatings has every rating asked again (the country changed).
func ResetAgeRatings() {
	ExecN("update dbmovies set certification = '', age_min = -1 where certification <> ''")
	ExecN("update dbseries set certification = '', age_min = -1 where certification <> ''")
}

// UserMaxAge is an account's age limit (-1 none).
func UserMaxAge(username *string) int {
	age := -1

	GetdatarowArgs("select max_age from users where username = ? collate nocase", username, &age)

	return age
}

// SetUserMaxAge sets an account's age limit (-1 none).
func SetUserMaxAge(username *string, age *int) {
	ExecN("update users set max_age = ? where username = ? collate nocase", age, username)
}
