package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"sync"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/mediatype/mtstrings"
	"github.com/Kellerman81/go_media_downloader/pkg/main/syncops"
	"github.com/jmoiron/sqlx"
)

// Querywithargs is a struct to hold query arguments.
type Querywithargs struct {
	// QueryString is the base SQL query
	QueryString string
	// Select is the columns to select
	Select string
	// Table is the main table in the query
	Table string
	// InnerJoin is any inner join statements
	InnerJoin string
	// Where is the WHERE clause
	Where string
	// OrderBy is the ORDER BY clause
	OrderBy string
	// Limit is the LIMIT clause value
	Limit uint
	// Offset is the OFFSET clause value
	Offset int
	// defaultcolumns is used for default columns
	defaultcolumns string
	// size is the size of the result
	size uint
}

type FilePrio struct {
	Location     string
	DBID         uint
	ID           uint
	ResolutionID uint
	QualityID    uint
	CodecID      uint
	AudioID      uint
	Proper       bool
	Repack       bool
	Extended     bool
}

// AudioFilePrio contains audio file priority data for music/audiobooks.
// Used for calculating quality priority based on audio attributes.
type AudioFilePrio struct {
	Location   string
	DBID       uint
	ID         uint
	Format     string
	Bitrate    int
	SampleRate int
	BitDepth   int
}

type DbstaticOneIntOneBool struct {
	Num int  `db:"num"`
	Bl  bool `db:"bl"`
}

type DbstaticOneStringOneInt struct {
	Str string `db:"str"`
	Num int    `db:"num"`
}
type DbstaticOneStringOneUInt struct {
	Str string `db:"str"`
	Num uint   `db:"num"`
}

// type DbstaticOneStringTwoInt struct {
// 	Str  string `db:"str"`
// 	Num1 uint   `db:"num1"`
// 	Num2 uint   `db:"num2"`
// }

// DbstaticTwoStringOneRInt holds two string fields and one int field for static DB results.
type DbstaticTwoStringOneRInt struct {
	Str1 string `db:"str1"`
	Str2 string `db:"str2"`
	Num  int    `db:"num"`
}

type DbstaticTwoUint struct {
	Num1 uint `db:"num1"`
	Num2 uint `db:"num2"`
}

type DbstaticThreeString struct {
	Str1 string `db:"str1"`
	Str2 string `db:"str2"`
	Str3 string `db:"str3"`
}

// type DbstaticThreeStringTwoInt struct {
// 	Str1 string `db:"str1"`
// 	Str2 string `db:"str2"`
// 	Str3 string `db:"str3"`
// 	Num1 int    `db:"num1"`
// 	Num2 uint   `db:"num2"`
// }

type DbstaticTwoString struct {
	Str1 string `db:"str1"`
	Str2 string `db:"str2"`
}

const (
	QueryDbseriesGetIdentifiedByID                    = "select lower(identifiedby) from dbseries where id = ?"
	QueryDbserieEpisodesGetSeasonEpisodeByDBID        = "select season, episode from dbserie_episodes where dbserie_id = ?"
	QueryDbserieEpisodesCountByDBID                   = "select count() from dbserie_episodes where dbserie_id = ?"
	QuerySeriesCountByDBID                            = "select count() from series where dbserie_id = ?"
	QueryUpdateHistory                                = "update job_histories set ended = datetime('now','localtime') where id = ?"
	QueryCountMoviesByDBIDList                        = "select count() from movies where dbmovie_id = ? and listname = ? COLLATE NOCASE"
	QuerySeriesGetIDByDBIDListname                    = "select id from series where dbserie_id = ? and listname = ? COLLATE NOCASE"
	QueryDbseriesGetIDByTvdb                          = "select id from dbseries where thetvdb_id = ?"
	QueryMoviesGetIDByDBIDListname                    = "select id from movies where dbmovie_id = ? and listname = ? COLLATE NOCASE"
	QueryDbmovieTitlesGetTitleByIDLmit1               = "select title from dbmovie_titles where dbmovie_id = ? limit 1"
	QuerySerieEpisodesGetDBSerieEpisodeIDByID         = "select dbserie_episode_id from serie_episodes where id = ?"
	QuerySerieEpisodesGetDBSerieIDByID                = "select dbserie_id from serie_episodes where id = ?"
	QuerySerieEpisodesGetSerieIDByID                  = "select serie_id from serie_episodes where id = ?"
	QueryDBSerieEpisodeGetIDByDBSerieIDIdentifierDot  = "select id from dbserie_episodes where dbserie_id = ? and identifier=REPLACE(?,'.','-') COLLATE NOCASE"
	QueryDBSerieEpisodeGetIDByDBSerieIDIdentifierDash = "select id from dbserie_episodes where dbserie_id = ? and identifier=REPLACE(?,' ','-') COLLATE NOCASE"
)

var (
	strQuery                = "Query"
	readWriteMu             = sync.RWMutex{}
	globalVarMu             = sync.RWMutex{} // Protects DBConnect, DBVersion, DBLogLevel
	sqlCTX                  = context.Background()
	DBConnect               DBGlobal
	dbData                  *sqlx.DB
	dbImdb                  *sqlx.DB
	DBVersion               = "1"
	DBLogLevel              = "Info"
	errWrongNumberOfColumns = errors.New("wrong number of columns")
	errStmtFailed           = errors.New("statement prepare failed")
)

// GetMutex returns the shared read-write mutex used for database operations.
func GetMutex() *sync.RWMutex {
	return &readWriteMu
}

// getGlobalVarMutex returns the mutex used to protect global variables.
func getGlobalVarMutex() *sync.RWMutex {
	return &globalVarMu
}

// GetDBConnect returns a copy of the DBConnect global variable in a thread-safe manner.
func GetDBConnect() DBGlobal {
	globalVarMu.RLock()
	defer globalVarMu.RUnlock()

	return DBConnect
}

// SetDBConnect updates the DBConnect global variable in a thread-safe manner.
func SetDBConnect(dbConnect DBGlobal) {
	globalVarMu.Lock()
	defer globalVarMu.Unlock()

	DBConnect = dbConnect
}

// GetDBVersion returns the current database version in a thread-safe manner.
func GetDBVersion() string {
	globalVarMu.RLock()
	defer globalVarMu.RUnlock()

	return DBVersion
}

// SetDBVersion updates the database version in a thread-safe manner.
func SetDBVersion(version string) {
	globalVarMu.Lock()
	defer globalVarMu.Unlock()

	DBVersion = version
}

// GetDBLogLevel returns the current database log level in a thread-safe manner.
func GetDBLogLevel() string {
	globalVarMu.RLock()
	defer globalVarMu.RUnlock()

	return DBLogLevel
}

// SetDBLogLevel updates the database log level in a thread-safe manner.
func SetDBLogLevel(level string) {
	globalVarMu.Lock()
	defer globalVarMu.Unlock()

	DBLogLevel = level
}

// Getdb returns the database connection to use based on
// the imdb parameter. If imdb is true, it returns the
// dbImdb connection, otherwise it returns the dbData
// connection.
func Getdb(imdb bool) *sqlx.DB {
	if imdb {
		return dbImdb
	}

	return dbData
}

// queryGenericsT scans multiple rows from sqlx.Rows into a slice of any type T.
// It handles scanning into simple types as well as structs.
// For structs, it uses the getfunc mapping function to get the fields to scan into.
// Size is a hint for the initial slice capacity.
func queryGenericsT[t any](size uint, rows *sqlx.Rows, querystring string) []t {
	var zero t

	isSimple := isSimpleType(zero)

	capacity := size
	if capacity == 0 {
		capacity = 16 // reasonable default
	}

	result := make([]t, 0, capacity)

	var (
		u   t
		err error
	)

	for rows.Next() {
		u = zero
		if isSimple {
			err = rows.Scan(&u)
		} else {
			// Pass &u as *t (typed pointer) — getfuncarr is generic so &u is NOT
			// wrapped in an untyped any here. Inside getfuncarr, any(u) boxes the
			// pointer (8 bytes on stack), not the struct, so the struct stays on
			// the stack and there is no per-row heap allocation.
			err = getfuncarr(&u, rows)
		}

		if err != nil {
			continue
		}

		result = append(result, u)
	}

	logSQLError(rows.Err(), querystring)

	return result
}

// isSimpleType checks if the given value is a simple type (string, numeric, or boolean).
// It returns true for primitive types that can be directly scanned from a database row,
// and false for complex types like structs or pointers.
func isSimpleType[T any](v T) bool {
	switch any(v).(type) {
	case string,
		int,
		int8,
		int16,
		int32,
		int64,
		uint,
		uint8,
		uint16,
		uint32,
		uint64,
		float32,
		float64,
		bool:
		return true
	default:
		return false
	}
}

// getfuncarr scans one row into u. u must be a pointer to the target type.
// Being generic means the call site passes &u as *T (a typed pointer), not as
// untyped any, so the escape analyzer can keep the struct value on the stack.
// Inside, any(u) boxes the already-pointer u — boxing a pointer never allocates.
func getfuncarr[T any](u *T, s *sqlx.Rows) error {
	switch elem := any(u).(type) {
	case *DbstaticTwoString:
		return s.Scan(&elem.Str1, &elem.Str2)
	case *DbstaticOneStringOneInt:
		return s.Scan(&elem.Str, &elem.Num)
	case *DbstaticOneStringOneUInt:
		return s.Scan(&elem.Str, &elem.Num)
	case *DbstaticOneIntOneBool:
		return s.Scan(&elem.Num, &elem.Bl)
	case *DbstaticTwoUint:
		return s.Scan(&elem.Num1, &elem.Num2)
	case *syncops.DbstaticOneStringTwoInt:
		return s.Scan(&elem.Str, &elem.Num1, &elem.Num2)
	case *syncops.DbstaticTwoStringOneInt:
		return s.Scan(&elem.Str1, &elem.Str2, &elem.Num)
	case *DbstaticTwoStringOneRInt:
		return s.Scan(&elem.Str1, &elem.Str2, &elem.Num)
	case *DbstaticThreeString:
		return s.Scan(&elem.Str1, &elem.Str2, &elem.Str3)
	case *syncops.DbstaticThreeStringTwoInt:
		return s.Scan(&elem.Str1, &elem.Str2, &elem.Str3, &elem.Num1, &elem.Num2)
	case *ImdbRatings:
		return s.Scan(&elem.AverageRating, &elem.NumVotes)
	case *FilePrio:
		return s.Scan(
			&elem.Location,
			&elem.DBID,
			&elem.ID,
			&elem.ResolutionID,
			&elem.QualityID,
			&elem.CodecID,
			&elem.AudioID,
			&elem.Proper,
			&elem.Repack,
			&elem.Extended,
		)

	case *AudioFilePrio:
		return s.Scan(
			&elem.Location,
			&elem.DBID,
			&elem.ID,
			&elem.Format,
			&elem.Bitrate,
			&elem.SampleRate,
			&elem.BitDepth,
		)

	case *Dbtrack:
		return s.Scan(
			&elem.ID,
			&elem.Title,
			&elem.TrackNumber,
			&elem.DiscNumber,
			&elem.DbalbumID,
			&elem.RuntimeMs,
		)

	case *string,
		*int,
		*int8,
		*int16,
		*int32,
		*int64,
		*uint,
		*uint8,
		*uint16,
		*uint32,
		*uint64,
		*float32,
		*float64,
		*bool:
		return s.Scan(u)
	default:
		return scanStruct(s, s.Mapper, u)
	}
}

// Structscan queries the database using the given query string and scans the
// result into the given struct pointer. It handles locking/unlocking the read
// write mutex, logging any errors, and returning sql.ErrNoRows if no rows were
// returned.
func Structscan[t any](querystring string, imdb bool, id ...any) (*t, error) {
	readWriteMu.RLock()
	defer readWriteMu.RUnlock()

	row := queryRowxContext(querystring, imdb, id)
	if row == nil {
		return nil, errStmtFailed
	}

	var u t

	err := scanStruct(row, row.Mapper, &u)
	if err != nil {
		logSQLError(err, querystring)

		return nil, err
	}

	return &u, err
}

// structscan1 executes a SQL query and scans the result into the provided struct.
// The function takes a query string, a boolean indicating whether the query is for an IMDB database,
// a pointer to a struct to scan the result into, and a pointer to a uint to store the ID of the
// scanned row. It returns an error if the query fails.
func structscan1(querystring string, u any, id *uint) error {
	readWriteMu.RLock()
	defer readWriteMu.RUnlock()

	row := queryRowxContext(querystring, false, []any{id})
	if row == nil {
		return errStmtFailed
	}

	return scanStruct(row, row.Mapper, u)
}

// StructscanT executes a SQL query and scans the result into a slice of the provided struct type.
// It takes a boolean indicating whether the query is for an IMDB database, the expected size of the
// result set, the SQL query string, and any arguments for the query. It returns a slice of the
// provided struct type containing the scanned rows.
// The function acquires a read lock on the readWriteMu mutex, executes the query, and scans the
// results into the provided struct type. If an error occurs during the query or scanning, it is
// logged and the function returns nil.
func StructscanT[t any](imdb bool, size uint, querystring string, args ...any) []t {
	readWriteMu.RLock()
	defer readWriteMu.RUnlock()

	rows, err := queryxContext(querystring, imdb, args)
	if err != nil {
		logSQLError(err, querystring)

		return nil
	}
	defer rows.Close()

	var result []t

	if size != 0 {
		result = make([]t, 0, size)
	}

	var (
		u    t
		dest []any
	)

	for rows.Next() {
		if dest == nil {
			cols, cerr := rows.Columns()
			if cerr == nil {
				dest, cerr = structDests(cols, rows.Mapper, &u)
			}

			if cerr != nil {
				logSQLError(cerr, querystring)

				return result
			}
		}

		err = rows.Scan(dest...)
		if err != nil {
			logSQLError(err, querystring)

			continue
		}

		result = append(result, u)
	}

	logSQLError(rows.Err(), querystring)

	return result
}

// GetDbmovieByID retrieves a Dbmovie by ID. It takes a uint ID
// and returns a Dbmovie struct and error.
// It executes a SQL query using the structscanG function to select the
// dbmovie data and scan it into the Dbmovie struct.
// Returns an error if there was a problem retrieving the data.
func GetDbmovieByID(id *uint) (*Dbmovie, error) {
	return Structscan[Dbmovie](
		"select id,created_at,updated_at,title,year,adult,budget,genres,original_language,original_title,overview,popularity,revenue,runtime,spoken_languages,status,tagline,vote_average,vote_count,moviedb_id,imdb_id,freebase_m_id,freebase_id,facebook_id,instagram_id,twitter_id,url,backdrop,poster,slug,trakt_id from dbmovies where id = ?",
		false,
		id,
	)
}

// QueryDbmovie queries the dbmovies table using the provided Querywithargs struct and arguments.
// It sets the query size and limit, table name, default columns to select, builds the query if needed,
// and executes the query using QueryStaticArrayN, returning a slice of Dbmovie structs.
func QueryDbmovie(qu Querywithargs, args ...any) []Dbmovie {
	qu.size = 0
	if qu.Limit >= 1 {
		qu.size = qu.Limit
	}

	qu.Table = "dbmovies"

	qu.defaultcolumns = "id,created_at,updated_at,title,release_date,year,adult,budget,genres,original_language,original_title,overview,popularity,revenue,runtime,spoken_languages,status,tagline,vote_average,vote_count,moviedb_id,imdb_id,freebase_m_id,freebase_id,facebook_id,instagram_id,twitter_id,url,backdrop,poster,slug,trakt_id"
	if qu.QueryString == "" {
		qu.buildquery()
	}

	return StructscanT[Dbmovie](false, qu.Limit, qu.QueryString, args...)
}

type QueryParams struct {
	Table                  string
	DefaultColumns         string
	DefaultQuery           string
	DefaultQueryParamCount int
	DefaultOrderBy         string
	Object                 any
}

func GetTableDefaults(table string) QueryParams {
	var q QueryParams

	switch table {
	case "dbmovies":
		q.Table = "dbmovies"
		q.DefaultColumns = "id,created_at,updated_at,title,release_date,year,adult,budget,genres,original_language,original_title,overview,popularity,revenue,runtime,spoken_languages,status,tagline,vote_average,vote_count,moviedb_id,imdb_id,freebase_m_id,freebase_id,facebook_id,instagram_id,twitter_id,url,backdrop,poster,slug,trakt_id"
		q.DefaultQuery = " where id like ? or title like ? or year like ? or moviedb_id like ? or imdb_id like ? or slug like ? or trakt_id like ?"
		q.DefaultQueryParamCount = 7
		q.DefaultOrderBy = " order by id desc"
		q.Object = Dbmovie{}

	case "dbmovie_titles":
		q.Table = "dbmovie_titles LEFT JOIN dbmovies ON dbmovie_titles.dbmovie_id = dbmovies.id"
		q.DefaultColumns = "dbmovie_titles.id as id,dbmovie_titles.created_at as created_at,dbmovie_titles.updated_at as updated_at,dbmovie_titles.dbmovie_id as dbmovie_id,dbmovie_titles.title as title,dbmovie_titles.slug as slug,dbmovie_titles.region as region,dbmovies.title as movie_title"
		q.DefaultQuery = " where dbmovie_titles.id like ? or dbmovie_titles.dbmovie_id like ? or dbmovie_titles.title like ? or dbmovie_titles.slug like ? or dbmovie_titles.region like ?"
		q.DefaultQueryParamCount = 5
		q.DefaultOrderBy = " order by dbmovie_titles.id desc"
		q.Object = DbmovieTitle{}

	case "dbseries":
		q.Table = "dbseries"
		q.DefaultColumns = "id,created_at,updated_at,seriename,season,status,firstaired,network,runtime,language,genre,overview,rating,siterating,siterating_count,slug,imdb_id,thetvdb_id,freebase_m_id,freebase_id,tvrage_id,facebook,instagram,twitter,banner,poster,fanart,identifiedby, trakt_id"
		q.DefaultQuery = " where id like ? or seriename like ? or season like ? or slug like ? or imdb_id like ? or thetvdb_id like ? or trakt_id like ?"
		q.DefaultQueryParamCount = 7
		q.DefaultOrderBy = " order by id desc"
		q.Object = Dbserie{}

	case "dbserie_alternates":
		q.Table = "dbserie_alternates LEFT JOIN dbseries ON dbserie_alternates.dbserie_id = dbseries.id"
		q.DefaultColumns = "dbserie_alternates.id as id,dbserie_alternates.created_at as created_at,dbserie_alternates.updated_at as updated_at,dbserie_alternates.dbserie_id as dbserie_id,dbserie_alternates.title as title,dbserie_alternates.slug as slug,dbserie_alternates.region as region,dbseries.seriename as series_name"
		q.DefaultQuery = " where dbserie_alternates.id like ? or dbserie_alternates.dbserie_id like ? or dbserie_alternates.title like ? or dbserie_alternates.slug like ? or dbserie_alternates.region like ?"
		q.DefaultQueryParamCount = 5
		q.DefaultOrderBy = " order by dbserie_alternates.id desc"
		q.Object = DbserieAlternate{}

	case "dbserie_episodes":
		q.Table = "dbserie_episodes LEFT JOIN dbseries ON dbserie_episodes.dbserie_id = dbseries.id"
		q.DefaultColumns = "dbserie_episodes.id as id,dbserie_episodes.created_at as created_at,dbserie_episodes.updated_at as updated_at,dbserie_episodes.episode as episode,dbserie_episodes.season as season,dbserie_episodes.identifier as identifier,dbserie_episodes.title as title,dbserie_episodes.first_aired as first_aired,dbserie_episodes.overview as overview,dbserie_episodes.poster as poster,dbserie_episodes.scraper_id as scraper_id,dbserie_episodes.scraper_url as scraper_url,dbserie_episodes.runtime as runtime,dbserie_episodes.absolute_episode as absolute_episode,dbserie_episodes.dbserie_id as dbserie_id,dbseries.seriename as series_name"
		q.DefaultQuery = " where dbserie_episodes.id like ? or dbserie_episodes.episode like ? or dbserie_episodes.season like ? or dbserie_episodes.dbserie_id like ? or dbserie_episodes.title like ? or dbserie_episodes.identifier like ?"
		q.DefaultQueryParamCount = 6
		q.DefaultOrderBy = " order by dbserie_episodes.id desc"
		q.Object = DbserieEpisode{}

	case "movies":
		q.Table = "movies LEFT JOIN dbmovies ON movies.dbmovie_id = dbmovies.id"
		q.DefaultColumns = "movies.id as id,movies.created_at as created_at,movies.updated_at as updated_at,movies.lastscan as lastscan,movies.blacklisted as blacklisted,movies.quality_reached as quality_reached,movies.quality_profile as quality_profile,movies.missing as missing,movies.dont_upgrade as dont_upgrade,movies.dont_search as dont_search,movies.listname as listname,movies.rootpath as rootpath,movies.dbmovie_id as dbmovie_id,dbmovies.title as movie_title"
		q.DefaultQuery = " where movies.id like ? or movies.quality_profile like ? or movies.listname like ? or movies.rootpath like ? or movies.dbmovie_id like ?"
		q.DefaultQueryParamCount = 5
		q.DefaultOrderBy = " order by movies.id desc"
		q.Object = Movie{}

	case "series":
		q.Table = "series LEFT JOIN dbseries ON series.dbserie_id = dbseries.id"
		q.DefaultColumns = "series.id as id,series.created_at as created_at,series.updated_at as updated_at,series.listname as listname,series.rootpath as rootpath,series.dbserie_id as dbserie_id,series.dont_upgrade as dont_upgrade,series.dont_search as dont_search,series.search_specials as search_specials,series.ignore_runtime as ignore_runtime,series.quality_profile as quality_profile,series.aliases as aliases,dbseries.seriename as series_name"
		q.DefaultQuery = " where series.id like ? or series.listname like ? or series.rootpath like ? or series.dbserie_id like ?"
		q.DefaultQueryParamCount = 4
		q.DefaultOrderBy = " order by series.id desc"
		q.Object = Serie{}

	case "serie_episodes":
		q.Table = "serie_episodes LEFT JOIN dbserie_episodes ON serie_episodes.dbserie_episode_id = dbserie_episodes.id"
		q.DefaultColumns = "serie_episodes.id as id,serie_episodes.created_at as created_at,serie_episodes.updated_at as updated_at,serie_episodes.lastscan as lastscan,serie_episodes.blacklisted as blacklisted,serie_episodes.quality_reached as quality_reached,serie_episodes.quality_profile as quality_profile,serie_episodes.missing as missing,serie_episodes.dont_upgrade as dont_upgrade,serie_episodes.dont_search as dont_search,serie_episodes.ignore_runtime as ignore_runtime,serie_episodes.dbserie_episode_id as dbserie_episode_id,serie_episodes.serie_id as serie_id,serie_episodes.dbserie_id as dbserie_id,dbserie_episodes.title as episode_title"
		q.DefaultQuery = " where serie_episodes.id like ? or serie_episodes.quality_profile like ? or serie_episodes.dbserie_episode_id like ? or serie_episodes.serie_id like ? or serie_episodes.dbserie_id like ?"
		q.DefaultQueryParamCount = 5
		q.DefaultOrderBy = " order by serie_episodes.id desc"
		q.Object = SerieEpisode{}

	case "job_histories":
		q.Table = "job_histories"
		q.DefaultColumns = "id,created_at,updated_at,job_type,job_category,job_group,started,ended,CASE WHEN started IS NOT NULL AND ended IS NOT NULL THEN ROUND((julianday(ended) - julianday(started)) * 86400) ELSE NULL END as duration"
		q.DefaultQuery = " where id like ? or job_type like ? or job_category like ? or job_group like ?"
		q.DefaultQueryParamCount = 4
		q.DefaultOrderBy = " order by started desc"
		q.Object = JobHistory{}

	case "serie_file_unmatcheds":
		q.Table = "serie_file_unmatcheds LEFT JOIN series ON serie_file_unmatcheds.listname = series.listname"
		q.DefaultColumns = "serie_file_unmatcheds.id as id,serie_file_unmatcheds.created_at as created_at,serie_file_unmatcheds.updated_at as updated_at,serie_file_unmatcheds.listname as listname,serie_file_unmatcheds.filepath as filepath,serie_file_unmatcheds.last_checked as last_checked,serie_file_unmatcheds.parsed_data as parsed_data,series.rootpath as series_rootpath"
		q.DefaultQuery = " where serie_file_unmatcheds.id like ? or serie_file_unmatcheds.listname like ? or serie_file_unmatcheds.filepath like ?"
		q.DefaultQueryParamCount = 3
		q.DefaultOrderBy = " order by serie_file_unmatcheds.id desc"
		q.Object = SerieFileUnmatched{}

	case "movie_file_unmatcheds":
		q.Table = "movie_file_unmatcheds LEFT JOIN movies ON movie_file_unmatcheds.listname = movies.listname"
		q.DefaultColumns = "movie_file_unmatcheds.id as id,movie_file_unmatcheds.created_at as created_at,movie_file_unmatcheds.updated_at as updated_at,movie_file_unmatcheds.listname as listname,movie_file_unmatcheds.filepath as filepath,movie_file_unmatcheds.last_checked as last_checked,movie_file_unmatcheds.parsed_data as parsed_data,movies.quality_profile as movie_quality_profile"
		q.DefaultQuery = " where movie_file_unmatcheds.id like ? or movie_file_unmatcheds.listname like ? or movie_file_unmatcheds.filepath like ?"
		q.DefaultQueryParamCount = 3
		q.DefaultOrderBy = " order by movie_file_unmatcheds.id desc"
		q.Object = MovieFileUnmatched{}

	case "qualities":
		q.Table = "qualities"
		q.DefaultColumns = "id,created_at,updated_at,name,regex,strings,type,priority,regexgroup,use_regex"
		q.DefaultQuery = " where id like ? or name like ? or regex like ? or strings like ? or type like ? or regexgroup like ?"
		q.DefaultQueryParamCount = 6
		q.DefaultOrderBy = " order by id desc"
		q.Object = Qualities{}

	case "movie_files":
		q.Table = "movie_files LEFT JOIN dbmovies ON  movie_files.dbmovie_id = dbmovies.id"
		q.DefaultColumns = "movie_files.id as id,movie_files.location as location,movie_files.filename as filename,movie_files.extension as extension,movie_files.quality_profile as quality_profile,movie_files.created_at as created_at,movie_files.updated_at as updated_at,movie_files.resolution_id as resolution_id,movie_files.quality_id as quality_id,movie_files.codec_id as codec_id,movie_files.audio_id as audio_id,movie_files.movie_id as movie_id,movie_files.dbmovie_id as dbmovie_id,movie_files.height as height,movie_files.width as width,movie_files.proper as proper,movie_files.extended as extended,movie_files.repack as repack,CASE WHEN movie_files.file_size > 0 THEN round(movie_files.file_size / 1073741824.0, 2) END as size_gb,CASE WHEN movie_files.runtime_seconds > 0 THEN round(movie_files.runtime_seconds / 60.0) END as runtime_min,CASE WHEN movie_files.bitrate > 0 THEN movie_files.bitrate END as bitrate_kbps,movie_files.languages as languages,dbmovies.title as movie_title"
		q.DefaultQuery = " where movie_files.id like ? or movie_files.location like ? or movie_files.filename like ? or movie_files.extension like ? or movie_files.quality_profile like ? or movie_files.movie_id like ? or movie_files.dbmovie_id like ?"
		q.DefaultQueryParamCount = 7
		q.DefaultOrderBy = " order by movie_files.id desc"
		q.Object = MovieFile{}

	case "serie_episode_files":
		q.Table = "serie_episode_files LEFT JOIN dbserie_episodes ON serie_episode_files.dbserie_episode_id = dbserie_episodes.id"
		q.DefaultColumns = "serie_episode_files.id as id,serie_episode_files.location as location,serie_episode_files.filename as filename,serie_episode_files.extension as extension,serie_episode_files.quality_profile as quality_profile,serie_episode_files.created_at as created_at,serie_episode_files.updated_at as updated_at,serie_episode_files.resolution_id as resolution_id,serie_episode_files.quality_id as quality_id,serie_episode_files.codec_id as codec_id,serie_episode_files.audio_id as audio_id,serie_episode_files.serie_id as serie_id,serie_episode_files.serie_episode_id as serie_episode_id,serie_episode_files.dbserie_episode_id as dbserie_episode_id,serie_episode_files.dbserie_id as dbserie_id,serie_episode_files.height as height,serie_episode_files.width as width,serie_episode_files.proper as proper,serie_episode_files.extended as extended,serie_episode_files.repack as repack,CASE WHEN serie_episode_files.file_size > 0 THEN round(serie_episode_files.file_size / 1073741824.0, 2) END as size_gb,CASE WHEN serie_episode_files.runtime_seconds > 0 THEN round(serie_episode_files.runtime_seconds / 60.0) END as runtime_min,CASE WHEN serie_episode_files.bitrate > 0 THEN serie_episode_files.bitrate END as bitrate_kbps,serie_episode_files.languages as languages,dbserie_episodes.title as episode_title"
		q.DefaultQuery = " where serie_episode_files.id like ? or serie_episode_files.location like ? or serie_episode_files.filename like ? or serie_episode_files.extension like ? or serie_episode_files.quality_profile like ? or serie_episode_files.serie_id like ? or serie_episode_files.serie_episode_id like ? or serie_episode_files.dbserie_episode_id like ? or serie_episode_files.dbserie_id like ?"
		q.DefaultQueryParamCount = 9
		q.DefaultOrderBy = " order by serie_episode_files.id desc"
		q.Object = SerieEpisodeFile{}

	case "movie_histories":
		q.Table = "movie_histories LEFT JOIN dbmovies ON movie_histories.dbmovie_id = dbmovies.id"
		q.DefaultColumns = "movie_histories.id as id,movie_histories.title as title,movie_histories.url as url,movie_histories.indexer as indexer,movie_histories.type as type,movie_histories.target as target,movie_histories.quality_profile as quality_profile,movie_histories.created_at as created_at,movie_histories.updated_at as updated_at,movie_histories.downloaded_at as downloaded_at,movie_histories.resolution_id as resolution_id,movie_histories.quality_id as quality_id,movie_histories.codec_id as codec_id,movie_histories.audio_id as audio_id,movie_histories.movie_id as movie_id,movie_histories.dbmovie_id as dbmovie_id,movie_histories.blacklisted as blacklisted,dbmovies.title as movie_title,movie_histories.download_state as download_state,movie_histories.download_progress as download_progress,movie_histories.download_client as download_client,movie_histories.download_message as download_message"
		q.DefaultQuery = " where movie_histories.id like ? or movie_histories.title like ? or movie_histories.url like ? or movie_histories.indexer like ? or movie_histories.type like ? or movie_histories.target like ? or movie_histories.quality_profile like ? or movie_histories.movie_id like ? or movie_histories.dbmovie_id like ? or movie_histories.download_state like ?"
		q.DefaultQueryParamCount = 10
		q.DefaultOrderBy = " order by movie_histories.id desc"
		q.Object = MovieHistory{}

	case "serie_episode_histories":
		q.Table = "serie_episode_histories LEFT JOIN dbserie_episodes ON serie_episode_histories.dbserie_episode_id = dbserie_episodes.id"
		q.DefaultColumns = "serie_episode_histories.id as id,serie_episode_histories.title as title,serie_episode_histories.url as url,serie_episode_histories.indexer as indexer,serie_episode_histories.type as type,serie_episode_histories.target as target,serie_episode_histories.quality_profile as quality_profile,serie_episode_histories.created_at as created_at,serie_episode_histories.updated_at as updated_at,serie_episode_histories.downloaded_at as downloaded_at,serie_episode_histories.resolution_id as resolution_id,serie_episode_histories.quality_id as quality_id,serie_episode_histories.codec_id as codec_id,serie_episode_histories.audio_id as audio_id,serie_episode_histories.serie_id as serie_id,serie_episode_histories.serie_episode_id as serie_episode_id,serie_episode_histories.dbserie_episode_id as dbserie_episode_id,serie_episode_histories.dbserie_id as dbserie_id,serie_episode_histories.blacklisted as blacklisted,dbserie_episodes.title as episode_title,serie_episode_histories.download_state as download_state,serie_episode_histories.download_progress as download_progress,serie_episode_histories.download_client as download_client,serie_episode_histories.download_message as download_message"
		q.DefaultQuery = " where serie_episode_histories.id like ? or serie_episode_histories.title like ? or serie_episode_histories.url like ? or serie_episode_histories.indexer like ? or serie_episode_histories.type like ? or serie_episode_histories.target like ? or serie_episode_histories.quality_profile like ? or serie_episode_histories.serie_id like ? or serie_episode_histories.serie_episode_id like ? or serie_episode_histories.dbserie_episode_id like ? or serie_episode_histories.dbserie_id like ? or serie_episode_histories.download_state like ?"
		q.DefaultQueryParamCount = 12
		q.DefaultOrderBy = " order by serie_episode_histories.id desc"
		q.Object = SerieEpisodeHistory{}

	// Books section
	case "dbbooks":
		q.Table = "dbbooks LEFT JOIN dbauthors ON dbbooks.dbauthor_id = dbauthors.id"
		q.DefaultColumns = "dbbooks.id as id,dbbooks.created_at as created_at,dbbooks.updated_at as updated_at,dbbooks.title as title,dbbooks.original_title as original_title,dbbooks.isbn_13 as isbn_13,dbbooks.isbn_10 as isbn_10,dbbooks.asin as asin,dbbooks.openlibrary_id as openlibrary_id,dbbooks.goodreads_id as goodreads_id,dbbooks.description as description,dbbooks.publisher as publisher,dbbooks.publish_date as publish_date,dbbooks.page_count as page_count,dbbooks.language as language,dbbooks.genres as genres,dbbooks.cover_url as cover_url,dbbooks.dbauthor_id as dbauthor_id,dbbooks.dbbook_series_id as dbbook_series_id,dbbooks.series_position as series_position,dbbooks.average_rating as average_rating,dbbooks.ratings_count as ratings_count,dbbooks.year as year,dbbooks.slug as slug,dbauthors.name as author_name"
		q.DefaultQuery = " where dbbooks.id like ? or dbbooks.title like ? or dbbooks.isbn_13 like ? or dbbooks.isbn_10 like ? or dbbooks.asin like ? or dbbooks.goodreads_id like ? or dbbooks.slug like ?"
		q.DefaultQueryParamCount = 7
		q.DefaultOrderBy = " order by dbbooks.id desc"
		q.Object = Dbbook{}

	case "dbauthors":
		q.Table = "dbauthors"
		q.DefaultColumns = "id,created_at,updated_at,name,slug,aliases,bio,birth_date,death_date,goodreads_id,openlibrary_id,website,image_url"
		q.DefaultQuery = " where id like ? or name like ? or goodreads_id like ? or openlibrary_id like ?"
		q.DefaultQueryParamCount = 4
		q.DefaultOrderBy = " order by id desc"
		q.Object = Dbauthor{}

	case "books":
		q.Table = "books LEFT JOIN dbbooks ON books.dbbook_id = dbbooks.id"
		q.DefaultColumns = "books.id as id,books.created_at as created_at,books.updated_at as updated_at,books.lastscan as lastscan,books.blacklisted as blacklisted,books.quality_reached as quality_reached,books.quality_profile as quality_profile,books.missing as missing,books.dont_upgrade as dont_upgrade,books.dont_search as dont_search,books.listname as listname,books.rootpath as rootpath,books.dbbook_id as dbbook_id,books.book_series_id as book_series_id,books.author_id as author_id,dbbooks.title as book_title"
		q.DefaultQuery = " where books.id like ? or books.quality_profile like ? or books.listname like ? or books.rootpath like ? or books.dbbook_id like ?"
		q.DefaultQueryParamCount = 5
		q.DefaultOrderBy = " order by books.id desc"
		q.Object = Book{}

	case "book_files":
		q.Table = "book_files LEFT JOIN dbbooks ON book_files.dbbook_id = dbbooks.id"
		q.DefaultColumns = "book_files.id as id,book_files.created_at as created_at,book_files.updated_at as updated_at,book_files.location as location,book_files.filename as filename,book_files.extension as extension,book_files.format as format,book_files.quality_profile as quality_profile,book_files.book_id as book_id,book_files.dbbook_id as dbbook_id,book_files.file_size as file_size,dbbooks.title as book_title"
		q.DefaultQuery = " where book_files.id like ? or book_files.location like ? or book_files.filename like ? or book_files.format like ? or book_files.book_id like ? or book_files.dbbook_id like ?"
		q.DefaultQueryParamCount = 6
		q.DefaultOrderBy = " order by book_files.id desc"
		q.Object = BookFile{}

	// Comics section
	case "dbcomics":
		q.Table = "dbcomics"
		q.DefaultColumns = "id,created_at,updated_at,title,original_title,series_name,number,unit,kind,comicvine_id,comicvine_volume_id,anilist_id,description,publisher,publish_date,page_count,language,genres,cover_url,age_min,average_rating,year,slug"
		q.DefaultQuery = " where id like ? or title like ? or series_name like ? or comicvine_id like ? or anilist_id like ? or slug like ?"
		q.DefaultQueryParamCount = 6
		q.DefaultOrderBy = " order by id desc"
		q.Object = Dbcomic{}

	case "comics":
		q.Table = "comics LEFT JOIN dbcomics ON comics.dbcomic_id = dbcomics.id"
		q.DefaultColumns = "comics.id as id,comics.created_at as created_at,comics.updated_at as updated_at,comics.lastscan as lastscan,comics.blacklisted as blacklisted,comics.quality_reached as quality_reached,comics.quality_profile as quality_profile,comics.missing as missing,comics.dont_upgrade as dont_upgrade,comics.dont_search as dont_search,comics.listname as listname,comics.rootpath as rootpath,comics.dbcomic_id as dbcomic_id,dbcomics.title as comic_title"
		q.DefaultQuery = " where comics.id like ? or comics.quality_profile like ? or comics.listname like ? or comics.rootpath like ? or comics.dbcomic_id like ?"
		q.DefaultQueryParamCount = 5
		q.DefaultOrderBy = " order by comics.id desc"
		q.Object = Comic{}

	case "comic_files":
		q.Table = "comic_files LEFT JOIN dbcomics ON comic_files.dbcomic_id = dbcomics.id"
		q.DefaultColumns = "comic_files.id as id,comic_files.created_at as created_at,comic_files.updated_at as updated_at,comic_files.location as location,comic_files.filename as filename,comic_files.extension as extension,comic_files.format as format,comic_files.quality_profile as quality_profile,comic_files.comic_id as comic_id,comic_files.dbcomic_id as dbcomic_id,comic_files.file_size as file_size,dbcomics.title as comic_title"
		q.DefaultQuery = " where comic_files.id like ? or comic_files.location like ? or comic_files.filename like ? or comic_files.format like ? or comic_files.comic_id like ? or comic_files.dbcomic_id like ?"
		q.DefaultQueryParamCount = 6
		q.DefaultOrderBy = " order by comic_files.id desc"
		q.Object = ComicFile{}

	case "comic_histories":
		q.Table = "comic_histories LEFT JOIN dbcomics ON comic_histories.dbcomic_id = dbcomics.id"
		q.DefaultColumns = "comic_histories.id as id,comic_histories.created_at as created_at,comic_histories.updated_at as updated_at,comic_histories.downloaded_at as downloaded_at,comic_histories.title as title,comic_histories.url as url,comic_histories.indexer as indexer,comic_histories.type as type,comic_histories.target as target,comic_histories.quality_profile as quality_profile,comic_histories.blacklisted as blacklisted,comic_histories.comic_id as comic_id,comic_histories.dbcomic_id as dbcomic_id,dbcomics.title as comic_title,comic_histories.download_state as download_state,comic_histories.download_progress as download_progress,comic_histories.download_client as download_client,comic_histories.download_message as download_message"
		q.DefaultQuery = " where comic_histories.id like ? or comic_histories.title like ? or comic_histories.indexer like ? or comic_histories.quality_profile like ? or comic_histories.comic_id like ? or comic_histories.dbcomic_id like ? or comic_histories.download_state like ?"
		q.DefaultQueryParamCount = 7
		q.DefaultOrderBy = " order by comic_histories.downloaded_at desc"
		q.Object = ComicHistory{}

	case "comic_file_unmatcheds":
		q.Table = "comic_file_unmatcheds"
		q.DefaultColumns = "id,created_at,updated_at,listname,filepath,last_checked,parsed_data"
		q.DefaultQuery = " where id like ? or listname like ? or filepath like ?"
		q.DefaultQueryParamCount = 3
		q.DefaultOrderBy = " order by id desc"
		q.Object = ComicFileUnmatched{}

	case "dbcomic_titles":
		q.Table = "dbcomic_titles LEFT JOIN dbcomics ON dbcomic_titles.dbcomic_id = dbcomics.id"
		q.DefaultColumns = "dbcomic_titles.id as id,dbcomic_titles.created_at as created_at,dbcomic_titles.updated_at as updated_at,dbcomic_titles.title as title,dbcomic_titles.slug as slug,dbcomic_titles.region as region,dbcomic_titles.dbcomic_id as dbcomic_id,dbcomics.title as comic_title"
		q.DefaultQuery = " where dbcomic_titles.id like ? or dbcomic_titles.title like ? or dbcomic_titles.slug like ? or dbcomic_titles.region like ?"
		q.DefaultQueryParamCount = 4
		q.DefaultOrderBy = " order by dbcomic_titles.id desc"
		q.Object = DbcomicTitle{}

	// Audiobooks section
	case "dbaudiobooks":
		q.Table = "dbaudiobooks"
		q.DefaultColumns = "id,created_at,updated_at,title,asin,audible_id,runtime_minutes,chapter_count,release_date,publisher,language,abridged,cover_url,sample_url,average_rating,ratings_count,year,slug,dbbook_id,description,series_name,series_position"
		q.DefaultQuery = " where id like ? or title like ? or asin like ? or audible_id like ? or slug like ?"
		q.DefaultQueryParamCount = 5
		q.DefaultOrderBy = " order by id desc"
		q.Object = Dbaudiobook{}

	case "dbnarrators":
		q.Table = "dbnarrators"
		q.DefaultColumns = "id,created_at,updated_at,name,audible_id,bio,image_url"
		q.DefaultQuery = " where id like ? or name like ? or audible_id like ?"
		q.DefaultQueryParamCount = 3
		q.DefaultOrderBy = " order by id desc"
		q.Object = Dbnarrator{}

	case "audiobooks":
		q.Table = "audiobooks LEFT JOIN dbaudiobooks ON audiobooks.dbaudiobook_id = dbaudiobooks.id"
		q.DefaultColumns = "audiobooks.id as id,audiobooks.created_at as created_at,audiobooks.updated_at as updated_at,audiobooks.lastscan as lastscan,audiobooks.blacklisted as blacklisted,audiobooks.quality_reached as quality_reached,audiobooks.quality_profile as quality_profile,audiobooks.missing as missing,audiobooks.dont_upgrade as dont_upgrade,audiobooks.dont_search as dont_search,audiobooks.listname as listname,audiobooks.rootpath as rootpath,audiobooks.dbaudiobook_id as dbaudiobook_id,audiobooks.author_id as author_id,audiobooks.book_series_id as book_series_id,dbaudiobooks.title as audiobook_title"
		q.DefaultQuery = " where audiobooks.id like ? or audiobooks.quality_profile like ? or audiobooks.listname like ? or audiobooks.rootpath like ? or audiobooks.dbaudiobook_id like ?"
		q.DefaultQueryParamCount = 5
		q.DefaultOrderBy = " order by audiobooks.id desc"
		q.Object = Audiobook{}

	case "audiobook_files":
		q.Table = "audiobook_files LEFT JOIN dbaudiobooks ON audiobook_files.dbaudiobook_id = dbaudiobooks.id"
		q.DefaultColumns = "audiobook_files.id as id,audiobook_files.created_at as created_at,audiobook_files.updated_at as updated_at,audiobook_files.location as location,audiobook_files.filename as filename,audiobook_files.extension as extension,audiobook_files.format as format,audiobook_files.quality_profile as quality_profile,audiobook_files.audiobook_id as audiobook_id,audiobook_files.dbaudiobook_id as dbaudiobook_id,audiobook_files.file_size as file_size,audiobook_files.bitrate as bitrate,audiobook_files.runtime_ms as runtime_ms,audiobook_files.track_number as track_number,audiobook_files.disc_number as disc_number,dbaudiobooks.title as audiobook_title"
		q.DefaultQuery = " where audiobook_files.id like ? or audiobook_files.location like ? or audiobook_files.filename like ? or audiobook_files.format like ? or audiobook_files.audiobook_id like ? or audiobook_files.dbaudiobook_id like ?"
		q.DefaultQueryParamCount = 6
		q.DefaultOrderBy = " order by audiobook_files.id desc"
		q.Object = AudiobookFile{}

	// Music section
	case "dbalbums":
		q.Table = "dbalbums"
		q.DefaultColumns = "id,created_at,updated_at,title,musicbrainz_release_group_id,musicbrainz_release_id,discogs_master_id,discogs_release_id,spotify_id,upc,release_date,release_type,format,label,country,total_tracks,total_runtime_ms,genres,styles,cover_url,year,slug,series_name,deezer_id,theaudiodb_id,itunes_id"
		q.DefaultQuery = " where id like ? or title like ? or musicbrainz_release_id like ? or discogs_release_id like ? or spotify_id like ? or upc like ? or slug like ?"
		q.DefaultQueryParamCount = 7
		q.DefaultOrderBy = " order by id desc"
		q.Object = Dbalbum{}

	case "dbartists":
		q.Table = "dbartists"
		q.DefaultColumns = "id,created_at,updated_at,name,slug,sort_name,musicbrainz_id,discogs_id,spotify_id,artist_type,country,begin_date,end_date,disambiguation,bio,image_url,genres"
		q.DefaultQuery = " where id like ? or name like ? or musicbrainz_id like ? or discogs_id like ? or spotify_id like ?"
		q.DefaultQueryParamCount = 5
		q.DefaultOrderBy = " order by id desc"
		q.Object = Dbartist{}

	case "albums":
		q.Table = "albums LEFT JOIN dbalbums ON albums.dbalbum_id = dbalbums.id"
		q.DefaultColumns = "albums.id as id,albums.created_at as created_at,albums.updated_at as updated_at,albums.lastscan as lastscan,albums.blacklisted as blacklisted,albums.quality_reached as quality_reached,albums.quality_profile as quality_profile,albums.missing as missing,albums.dont_upgrade as dont_upgrade,albums.dont_search as dont_search,albums.listname as listname,albums.rootpath as rootpath,albums.dbalbum_id as dbalbum_id,albums.artist_id as artist_id,dbalbums.title as album_title"
		q.DefaultQuery = " where albums.id like ? or albums.quality_profile like ? or albums.listname like ? or albums.rootpath like ? or albums.dbalbum_id like ?"
		q.DefaultQueryParamCount = 5
		q.DefaultOrderBy = " order by albums.id desc"
		q.Object = Album{}

	case "album_files":
		q.Table = "album_files LEFT JOIN dbalbums ON album_files.dbalbum_id = dbalbums.id"
		q.DefaultColumns = "album_files.id as id,album_files.created_at as created_at,album_files.updated_at as updated_at,album_files.location as location,album_files.filename as filename,album_files.extension as extension,album_files.format as format,album_files.quality_profile as quality_profile,album_files.album_id as album_id,album_files.dbalbum_id as dbalbum_id,album_files.dbtrack_id as dbtrack_id,album_files.file_size as file_size,album_files.bitrate as bitrate,album_files.sample_rate as sample_rate,album_files.bit_depth as bit_depth,album_files.runtime_ms as runtime_ms,album_files.disc_number as disc_number,album_files.track_number as track_number,album_files.acoustid as acoustid,album_files.artist as artist,dbalbums.title as album_title"
		q.DefaultQuery = " where album_files.id like ? or album_files.location like ? or album_files.filename like ? or album_files.format like ? or album_files.album_id like ? or album_files.dbalbum_id like ?"
		q.DefaultQueryParamCount = 6
		q.DefaultOrderBy = " order by album_files.id desc"
		q.Object = AlbumFile{}

	case "artists":
		q.Table = "artists LEFT JOIN dbartists ON artists.dbartist_id = dbartists.id"
		q.DefaultColumns = "artists.id as id,artists.created_at as created_at,artists.updated_at as updated_at,artists.listname as listname,artists.dbartist_id as dbartist_id,artists.track_mode as track_mode,artists.dont_search as dont_search,dbartists.name as artist_name"
		q.DefaultQuery = " where artists.id like ? or artists.listname like ? or artists.dbartist_id like ?"
		q.DefaultQueryParamCount = 3
		q.DefaultOrderBy = " order by artists.id desc"
		q.Object = Artist{}

	case "authors":
		q.Table = "authors LEFT JOIN dbauthors ON authors.dbauthor_id = dbauthors.id"
		q.DefaultColumns = "authors.id as id,authors.created_at as created_at,authors.updated_at as updated_at,authors.listname as listname,authors.dbauthor_id as dbauthor_id,authors.track_mode as track_mode,authors.dont_search as dont_search,dbauthors.name as author_name"
		q.DefaultQuery = " where authors.id like ? or authors.listname like ? or authors.dbauthor_id like ?"
		q.DefaultQueryParamCount = 3
		q.DefaultOrderBy = " order by authors.id desc"
		q.Object = Author{}

	case "dbbook_titles":
		q.Table = "dbbook_titles LEFT JOIN dbbooks ON dbbook_titles.dbbook_id = dbbooks.id"
		q.DefaultColumns = "dbbook_titles.id as id,dbbook_titles.created_at as created_at,dbbook_titles.updated_at as updated_at,dbbook_titles.title as title,dbbook_titles.slug as slug,dbbook_titles.region as region,dbbook_titles.dbbook_id as dbbook_id,dbbooks.title as book_title"
		q.DefaultQuery = " where dbbook_titles.id like ? or dbbook_titles.title like ? or dbbook_titles.slug like ? or dbbook_titles.region like ?"
		q.DefaultQueryParamCount = 4
		q.DefaultOrderBy = " order by dbbook_titles.id desc"
		q.Object = DbbookTitle{}

	case "dbbook_series":
		q.Table = "dbbook_series"
		q.DefaultColumns = "id,created_at,updated_at,name,slug,description,goodreads_id,openlibrary_id"
		q.DefaultQuery = " where id like ? or name like ? or goodreads_id like ? or openlibrary_id like ?"
		q.DefaultQueryParamCount = 4
		q.DefaultOrderBy = " order by id desc"
		q.Object = DbbookSeries{}

	case "book_histories":
		q.Table = "book_histories LEFT JOIN dbbooks ON book_histories.dbbook_id = dbbooks.id"
		q.DefaultColumns = "book_histories.id as id,book_histories.created_at as created_at,book_histories.updated_at as updated_at,book_histories.downloaded_at as downloaded_at,book_histories.title as title,book_histories.url as url,book_histories.indexer as indexer,book_histories.type as type,book_histories.target as target,book_histories.quality_profile as quality_profile,book_histories.blacklisted as blacklisted,book_histories.book_id as book_id,book_histories.dbbook_id as dbbook_id,dbbooks.title as book_title,book_histories.download_state as download_state,book_histories.download_progress as download_progress,book_histories.download_client as download_client,book_histories.download_message as download_message"
		q.DefaultQuery = " where book_histories.id like ? or book_histories.title like ? or book_histories.indexer like ? or book_histories.quality_profile like ? or book_histories.book_id like ? or book_histories.dbbook_id like ? or book_histories.download_state like ?"
		q.DefaultQueryParamCount = 7
		q.DefaultOrderBy = " order by book_histories.downloaded_at desc"
		q.Object = BookHistory{}

	case "dbaudiobook_titles":
		q.Table = "dbaudiobook_titles LEFT JOIN dbaudiobooks ON dbaudiobook_titles.dbaudiobook_id = dbaudiobooks.id"
		q.DefaultColumns = "dbaudiobook_titles.id as id,dbaudiobook_titles.created_at as created_at,dbaudiobook_titles.updated_at as updated_at,dbaudiobook_titles.title as title,dbaudiobook_titles.slug as slug,dbaudiobook_titles.region as region,dbaudiobook_titles.dbaudiobook_id as dbaudiobook_id,dbaudiobooks.title as audiobook_title"
		q.DefaultQuery = " where dbaudiobook_titles.id like ? or dbaudiobook_titles.title like ? or dbaudiobook_titles.slug like ? or dbaudiobook_titles.region like ?"
		q.DefaultQueryParamCount = 4
		q.DefaultOrderBy = " order by dbaudiobook_titles.id desc"
		q.Object = DbaudiobookTitle{}

	case "audiobook_histories":
		q.Table = "audiobook_histories LEFT JOIN dbaudiobooks ON audiobook_histories.dbaudiobook_id = dbaudiobooks.id"
		q.DefaultColumns = "audiobook_histories.id as id,audiobook_histories.created_at as created_at,audiobook_histories.updated_at as updated_at,audiobook_histories.downloaded_at as downloaded_at,audiobook_histories.title as title,audiobook_histories.url as url,audiobook_histories.indexer as indexer,audiobook_histories.type as type,audiobook_histories.target as target,audiobook_histories.quality_profile as quality_profile,audiobook_histories.blacklisted as blacklisted,audiobook_histories.audiobook_id as audiobook_id,audiobook_histories.dbaudiobook_id as dbaudiobook_id,dbaudiobooks.title as audiobook_title,audiobook_histories.download_state as download_state,audiobook_histories.download_progress as download_progress,audiobook_histories.download_client as download_client,audiobook_histories.download_message as download_message"
		q.DefaultQuery = " where audiobook_histories.id like ? or audiobook_histories.title like ? or audiobook_histories.indexer like ? or audiobook_histories.quality_profile like ? or audiobook_histories.audiobook_id like ? or audiobook_histories.dbaudiobook_id like ? or audiobook_histories.download_state like ?"
		q.DefaultQueryParamCount = 7
		q.DefaultOrderBy = " order by audiobook_histories.downloaded_at desc"
		q.Object = AudiobookHistory{}

	case "dbalbum_titles":
		q.Table = "dbalbum_titles LEFT JOIN dbalbums ON dbalbum_titles.dbalbum_id = dbalbums.id"
		q.DefaultColumns = "dbalbum_titles.id as id,dbalbum_titles.created_at as created_at,dbalbum_titles.updated_at as updated_at,dbalbum_titles.title as title,dbalbum_titles.slug as slug,dbalbum_titles.region as region,dbalbum_titles.dbalbum_id as dbalbum_id,dbalbums.title as album_title"
		q.DefaultQuery = " where dbalbum_titles.id like ? or dbalbum_titles.title like ? or dbalbum_titles.slug like ? or dbalbum_titles.region like ?"
		q.DefaultQueryParamCount = 4
		q.DefaultOrderBy = " order by dbalbum_titles.id desc"
		q.Object = DbalbumTitle{}

	case "dbtracks":
		q.Table = "dbtracks LEFT JOIN dbalbums ON dbtracks.dbalbum_id = dbalbums.id"
		q.DefaultColumns = "dbtracks.id as id,dbtracks.created_at as created_at,dbtracks.updated_at as updated_at,dbtracks.title as title,dbtracks.disc_number as disc_number,dbtracks.track_number as track_number,dbtracks.runtime_ms as runtime_ms,dbtracks.explicit as explicit,dbtracks.isrc as isrc,dbtracks.acoustid as acoustid,dbtracks.musicbrainz_recording_id as musicbrainz_recording_id,dbtracks.dbalbum_id as dbalbum_id,dbalbums.title as album_title"
		q.DefaultQuery = " where dbtracks.id like ? or dbtracks.title like ? or dbtracks.isrc like ? or dbtracks.dbalbum_id like ?"
		q.DefaultQueryParamCount = 4
		q.DefaultOrderBy = " order by dbtracks.dbalbum_id, dbtracks.disc_number, dbtracks.track_number"
		q.Object = Dbtrack{}

	case "album_histories":
		q.Table = "album_histories LEFT JOIN dbalbums ON album_histories.dbalbum_id = dbalbums.id"
		q.DefaultColumns = "album_histories.id as id,album_histories.created_at as created_at,album_histories.updated_at as updated_at,album_histories.downloaded_at as downloaded_at,album_histories.title as title,album_histories.url as url,album_histories.indexer as indexer,album_histories.type as type,album_histories.target as target,album_histories.quality_profile as quality_profile,album_histories.blacklisted as blacklisted,album_histories.album_id as album_id,album_histories.dbalbum_id as dbalbum_id,dbalbums.title as album_title,album_histories.download_state as download_state,album_histories.download_progress as download_progress,album_histories.download_client as download_client,album_histories.download_message as download_message"
		q.DefaultQuery = " where album_histories.id like ? or album_histories.title like ? or album_histories.indexer like ? or album_histories.quality_profile like ? or album_histories.album_id like ? or album_histories.dbalbum_id like ? or album_histories.download_state like ?"
		q.DefaultQueryParamCount = 7
		q.DefaultOrderBy = " order by album_histories.downloaded_at desc"
		q.Object = AlbumHistory{}

	case "audiobook_file_unmatcheds":
		q.Table = "audiobook_file_unmatcheds"
		q.DefaultColumns = "id,created_at,updated_at,listname,filepath,last_checked,parsed_data"
		q.DefaultQuery = " where id like ? or listname like ? or filepath like ?"
		q.DefaultQueryParamCount = 3
		q.DefaultOrderBy = " order by id desc"
		q.Object = AudiobookFileUnmatched{}

	case "album_file_unmatcheds":
		q.Table = "album_file_unmatcheds"
		q.DefaultColumns = "id,created_at,updated_at,listname,filepath,last_checked,parsed_data"
		q.DefaultQuery = " where id like ? or listname like ? or filepath like ?"
		q.DefaultQueryParamCount = 3
		q.DefaultOrderBy = " order by id desc"
		q.Object = AlbumFileUnmatched{}

	case "book_file_unmatcheds":
		q.Table = "book_file_unmatcheds"
		q.DefaultColumns = "id,created_at,updated_at,listname,filepath,last_checked,parsed_data"
		q.DefaultQuery = " where id like ? or listname like ? or filepath like ?"
		q.DefaultQueryParamCount = 3
		q.DefaultOrderBy = " order by id desc"
		q.Object = BookFileUnmatched{}

	case "book_series":
		q.Table = "book_series LEFT JOIN dbbook_series ON book_series.dbbook_series_id = dbbook_series.id"
		q.DefaultColumns = "book_series.id as id,book_series.created_at as created_at,book_series.updated_at as updated_at,book_series.listname as listname,book_series.dbbook_series_id as dbbook_series_id,book_series.author_id as author_id,book_series.dont_search as dont_search,dbbook_series.name as series_name"
		q.DefaultQuery = " where book_series.id like ? or book_series.listname like ? or book_series.dbbook_series_id like ? or book_series.author_id like ?"
		q.DefaultQueryParamCount = 4
		q.DefaultOrderBy = " order by book_series.id desc"
		q.Object = BookSeries{}

	case "dbalbum_artists":
		q.Table = "dbalbum_artists LEFT JOIN dbalbums ON dbalbum_artists.dbalbum_id = dbalbums.id LEFT JOIN dbartists ON dbalbum_artists.dbartist_id = dbartists.id"
		q.DefaultColumns = "dbalbum_artists.id as id,dbalbum_artists.created_at as created_at,dbalbum_artists.updated_at as updated_at,dbalbum_artists.dbalbum_id as dbalbum_id,dbalbum_artists.dbartist_id as dbartist_id,dbalbum_artists.join_phrase as join_phrase,dbalbum_artists.position as position,dbalbums.title as album_title,dbartists.name as artist_name"
		q.DefaultQuery = " where dbalbum_artists.id like ? or dbalbum_artists.dbalbum_id like ? or dbalbum_artists.dbartist_id like ?"
		q.DefaultQueryParamCount = 3
		q.DefaultOrderBy = " order by dbalbum_artists.dbalbum_id, dbalbum_artists.position"
		q.Object = DbalbumArtist{}

	case "dbartist_aliases":
		q.Table = "dbartist_aliases LEFT JOIN dbartists ON dbartist_aliases.dbartist_id = dbartists.id"
		q.DefaultColumns = "dbartist_aliases.id as id,dbartist_aliases.created_at as created_at,dbartist_aliases.updated_at as updated_at,dbartist_aliases.alias as alias,dbartist_aliases.slug as slug,dbartist_aliases.locale as locale,dbartist_aliases.alias_type as alias_type,dbartist_aliases.is_primary as is_primary,dbartist_aliases.dbartist_id as dbartist_id,dbartists.name as artist_name"
		q.DefaultQuery = " where dbartist_aliases.id like ? or dbartist_aliases.alias like ? or dbartist_aliases.dbartist_id like ?"
		q.DefaultQueryParamCount = 3
		q.DefaultOrderBy = " order by dbartist_aliases.dbartist_id, dbartist_aliases.is_primary desc"
		q.Object = DbartistAlias{}

	case "dbaudiobook_authors":
		q.Table = "dbaudiobook_authors LEFT JOIN dbaudiobooks ON dbaudiobook_authors.dbaudiobook_id = dbaudiobooks.id LEFT JOIN dbauthors ON dbaudiobook_authors.dbauthor_id = dbauthors.id"
		q.DefaultColumns = "dbaudiobook_authors.id as id,dbaudiobook_authors.created_at as created_at,dbaudiobook_authors.updated_at as updated_at,dbaudiobook_authors.dbaudiobook_id as dbaudiobook_id,dbaudiobook_authors.dbauthor_id as dbauthor_id,dbaudiobook_authors.role as role,dbaudiobook_authors.position as position,dbaudiobooks.title as audiobook_title,dbauthors.name as author_name"
		q.DefaultQuery = " where dbaudiobook_authors.id like ? or dbaudiobook_authors.dbaudiobook_id like ? or dbaudiobook_authors.dbauthor_id like ?"
		q.DefaultQueryParamCount = 3
		q.DefaultOrderBy = " order by dbaudiobook_authors.dbaudiobook_id, dbaudiobook_authors.position"
		q.Object = DbaudiobookAuthor{}

	case "dbaudiobook_chapters":
		q.Table = "dbaudiobook_chapters LEFT JOIN dbaudiobooks ON dbaudiobook_chapters.dbaudiobook_id = dbaudiobooks.id"
		q.DefaultColumns = "dbaudiobook_chapters.id as id,dbaudiobook_chapters.created_at as created_at,dbaudiobook_chapters.updated_at as updated_at,dbaudiobook_chapters.dbaudiobook_id as dbaudiobook_id,dbaudiobook_chapters.title as title,dbaudiobook_chapters.chapter_number as chapter_number,dbaudiobook_chapters.position as position,dbaudiobook_chapters.start_time_ms as start_time_ms,dbaudiobook_chapters.end_time_ms as end_time_ms,dbaudiobook_chapters.runtime_ms as runtime_ms,dbaudiobooks.title as audiobook_title"
		q.DefaultQuery = " where dbaudiobook_chapters.id like ? or dbaudiobook_chapters.dbaudiobook_id like ? or dbaudiobook_chapters.title like ?"
		q.DefaultQueryParamCount = 3
		q.DefaultOrderBy = " order by dbaudiobook_chapters.dbaudiobook_id, dbaudiobook_chapters.position"
		q.Object = DbaudiobookChapter{}

	case "dbaudiobook_narrators":
		q.Table = "dbaudiobook_narrators LEFT JOIN dbaudiobooks ON dbaudiobook_narrators.dbaudiobook_id = dbaudiobooks.id LEFT JOIN dbnarrators ON dbaudiobook_narrators.dbnarrator_id = dbnarrators.id"
		q.DefaultColumns = "dbaudiobook_narrators.id as id,dbaudiobook_narrators.created_at as created_at,dbaudiobook_narrators.updated_at as updated_at,dbaudiobook_narrators.dbaudiobook_id as dbaudiobook_id,dbaudiobook_narrators.dbnarrator_id as dbnarrator_id,dbaudiobook_narrators.position as position,dbaudiobooks.title as audiobook_title,dbnarrators.name as narrator_name"
		q.DefaultQuery = " where dbaudiobook_narrators.id like ? or dbaudiobook_narrators.dbaudiobook_id like ? or dbaudiobook_narrators.dbnarrator_id like ?"
		q.DefaultQueryParamCount = 3
		q.DefaultOrderBy = " order by dbaudiobook_narrators.dbaudiobook_id, dbaudiobook_narrators.position"
		q.Object = DbaudiobookNarrator{}

	case "dbbook_authors":
		q.Table = "dbbook_authors LEFT JOIN dbbooks ON dbbook_authors.dbbook_id = dbbooks.id LEFT JOIN dbauthors ON dbbook_authors.dbauthor_id = dbauthors.id"
		q.DefaultColumns = "dbbook_authors.id as id,dbbook_authors.created_at as created_at,dbbook_authors.updated_at as updated_at,dbbook_authors.dbbook_id as dbbook_id,dbbook_authors.dbauthor_id as dbauthor_id,dbbook_authors.role as role,dbbook_authors.position as position,dbbooks.title as book_title,dbauthors.name as author_name"
		q.DefaultQuery = " where dbbook_authors.id like ? or dbbook_authors.dbbook_id like ? or dbbook_authors.dbauthor_id like ?"
		q.DefaultQueryParamCount = 3
		q.DefaultOrderBy = " order by dbbook_authors.dbbook_id, dbbook_authors.position"
		q.Object = DbbookAuthor{}

	case "dbtrack_artists":
		q.Table = "dbtrack_artists LEFT JOIN dbtracks ON dbtrack_artists.dbtrack_id = dbtracks.id LEFT JOIN dbartists ON dbtrack_artists.dbartist_id = dbartists.id"
		q.DefaultColumns = "dbtrack_artists.id as id,dbtrack_artists.created_at as created_at,dbtrack_artists.updated_at as updated_at,dbtrack_artists.dbtrack_id as dbtrack_id,dbtrack_artists.dbartist_id as dbartist_id,dbtrack_artists.role as role,dbtrack_artists.position as position,dbtracks.title as track_title,dbartists.name as artist_name"
		q.DefaultQuery = " where dbtrack_artists.id like ? or dbtrack_artists.dbtrack_id like ? or dbtrack_artists.dbartist_id like ?"
		q.DefaultQueryParamCount = 3
		q.DefaultOrderBy = " order by dbtrack_artists.dbtrack_id, dbtrack_artists.position"
		q.Object = DbtrackArtist{}

	case "indexer_fails":
		q.Table = "indexer_fails"
		q.DefaultColumns = "id,created_at,updated_at,indexer,last_fail"
		q.DefaultQuery = " where id like ? or indexer like ?"
		q.DefaultQueryParamCount = 2
		q.DefaultOrderBy = " order by last_fail desc"
		q.Object = IndexerFail{}

	case "r_sshistories":
		q.Table = "r_sshistories"
		q.DefaultColumns = "id,created_at,updated_at,config,list,indexer,last_id"
		q.DefaultQuery = " where id like ? or config like ? or list like ? or indexer like ?"
		q.DefaultQueryParamCount = 4
		// Rows are updated in place on every RSS run, so the id (creation
		// order) says nothing about whether a feed is still being read.
		q.DefaultOrderBy = " order by updated_at desc"
		q.Object = RSSHistory{}

	case "users":
		q.Table = "users"
		// password_hash stays out of the grid.
		q.DefaultColumns = "id,created_at,updated_at,username,role,media_groups,features,email,last_login,settings"
		q.DefaultQuery = " where id like ? or username like ? or role like ? or email like ?"
		q.DefaultQueryParamCount = 4
		q.DefaultOrderBy = " order by username collate nocase"
		q.Object = User{}

	case "media_requests":
		q.Table = "media_requests"
		q.DefaultColumns = "id,created_at,username,kind,entry_id,listname,title,status"
		q.DefaultQuery = " where id like ? or username like ? or kind like ? or listname like ? or title like ? or status like ?"
		q.DefaultQueryParamCount = 6
		q.DefaultOrderBy = " order by created_at desc"
		q.Object = MediaRequest{}

	case "play_history":
		q.Table = "play_history"
		q.DefaultColumns = "id,started_at,updated_at,username,kind,file_id,title,position,duration,completion,plays"
		q.DefaultQuery = " where id like ? or username like ? or kind like ? or title like ?"
		q.DefaultQueryParamCount = 4
		q.DefaultOrderBy = " order by updated_at desc"
		q.Object = PlayHistory{}

	case "games":
		q.Table = "games"
		q.DefaultColumns = "id,created_at,updated_at,media_group,system,location,title,region,year,flags,file_size,cover,favorite,igdb_id,ss_id,crc"
		q.DefaultQuery = " where id like ? or media_group like ? or system like ? or title like ? or location like ?"
		q.DefaultQueryParamCount = 5
		q.DefaultOrderBy = " order by title collate nocase"
		q.Object = Game{}

	case "game_wanted":
		q.Table = "game_wanted"
		q.DefaultColumns = "id,created_at,updated_at,media_group,system,igdb_id,title,year,status,release_title,download_id,message,searched_at,added_by"
		q.DefaultQuery = " where id like ? or media_group like ? or system like ? or title like ? or status like ? or release_title like ?"
		q.DefaultQueryParamCount = 6
		q.DefaultOrderBy = " order by id desc"
		q.Object = GameWanted{}

	case "contact_messages":
		q.Table = "contact_messages"
		q.DefaultColumns = "id,created_at,username,reason,message,done"
		q.DefaultQuery = " where id like ? or username like ? or reason like ? or message like ?"
		q.DefaultQueryParamCount = 4
		q.DefaultOrderBy = " order by id desc"
		q.Object = ContactMessage{}

	case "contact_replies":
		q.Table = "contact_replies"
		q.DefaultColumns = "id,created_at,message_id,username,from_admin,message"
		q.DefaultQuery = " where id like ? or message_id like ? or username like ? or message like ?"
		q.DefaultQueryParamCount = 4
		q.DefaultOrderBy = " order by id desc"
		q.Object = ContactReply{}

	case "account_shares":
		q.Table = "account_shares"
		q.DefaultColumns = "id,created_at,username,media_group,kind,value"
		q.DefaultQuery = " where id like ? or username like ? or media_group like ? or kind like ? or value like ?"
		q.DefaultQueryParamCount = 5
		q.DefaultOrderBy = " order by username, media_group, kind"
		q.Object = AccountShare{}

	case "pictures":
		q.Table = "pictures"
		q.DefaultColumns = "id,created_at,updated_at,media_group,location,folder,file_size,width,height,orientation,taken_at,taken_source,camera,lens,latitude,longitude,place,country,rating,favorite,ai_state"
		q.DefaultQuery = " where id like ? or media_group like ? or location like ? or camera like ? or place like ?"
		q.DefaultQueryParamCount = 5
		q.DefaultOrderBy = " order by taken_at desc"
		q.Object = Picture{}

	case "picture_tags":
		q.Table = "picture_tags"
		q.DefaultColumns = "id,picture_id,kind,value,source"
		q.DefaultQuery = " where id like ? or picture_id like ? or kind like ? or value like ? or source like ?"
		q.DefaultQueryParamCount = 5
		q.DefaultOrderBy = " order by id desc"
		q.Object = PictureTag{}

	case "picture_persons":
		q.Table = "picture_persons"
		// The face embeddings stay out of the grid.
		q.DefaultColumns = "id,created_at,name,faces"
		q.DefaultQuery = " where id like ? or name like ?"
		q.DefaultQueryParamCount = 2
		q.DefaultOrderBy = " order by faces desc"
		q.Object = PicturePerson{}

	case "picture_albums":
		q.Table = "picture_albums"
		q.DefaultColumns = "id,created_at,updated_at,media_group,username,name,description,filter,cover_id,visibility"
		q.DefaultQuery = " where id like ? or media_group like ? or username like ? or name like ? or description like ?"
		q.DefaultQueryParamCount = 5
		q.DefaultOrderBy = " order by id desc"
		q.Object = PictureAlbum{}

	case "picture_album_items":
		q.Table = "picture_album_items"
		q.DefaultColumns = "album_id,picture_id,created_at"
		q.DefaultQuery = " where album_id like ? or picture_id like ?"
		q.DefaultQueryParamCount = 2
		q.DefaultOrderBy = " order by created_at desc"
		q.Object = PictureAlbumItem{}

	case "picture_galleries":
		q.Table = "picture_galleries"
		q.DefaultColumns = "id,created_at,media_group,name,folder,token,members,allow_upload,allow_download,allow_feedback,expires_at,created_by"
		q.DefaultQuery = " where id like ? or media_group like ? or name like ? or folder like ? or members like ?"
		q.DefaultQueryParamCount = 5
		q.DefaultOrderBy = " order by id desc"
		q.Object = PictureGallery{}

	case "backup_files":
		q.Table = "backup_files"
		q.DefaultColumns = "id,created_at,target,media_group,location,remote,size,uploaded_at,removed_at,attempts,last_error"
		q.DefaultQuery = " where target like ? or location like ? or remote like ? or last_error like ?"
		q.DefaultQueryParamCount = 4
		q.DefaultOrderBy = " order by id desc"
		q.Object = BackupFile{}

	case "backup_targets":
		q.Table = "backup_targets"
		q.DefaultColumns = "name,since"
		q.DefaultQuery = " where name like ?"
		q.DefaultQueryParamCount = 1
		q.DefaultOrderBy = " order by name"
		q.Object = BackupTarget{}

	case "picture_likes":
		q.Table = "picture_likes"
		q.DefaultColumns = "picture_id,visitor,created_at"
		q.DefaultQuery = " where picture_id like ? or visitor like ?"
		q.DefaultQueryParamCount = 2
		q.DefaultOrderBy = " order by created_at desc"
		q.Object = PictureLike{}

	case "picture_comments":
		q.Table = "picture_comments"
		q.DefaultColumns = "id,created_at,picture_id,album_id,name,text,visitor"
		q.DefaultQuery = " where id like ? or picture_id like ? or name like ? or text like ?"
		q.DefaultQueryParamCount = 4
		q.DefaultOrderBy = " order by id desc"
		q.Object = PictureComment{}

	case "picture_public_hidden":
		q.Table = "picture_public_hidden"
		q.DefaultColumns = "picture_id,created_at,hidden_by"
		q.DefaultQuery = " where picture_id like ? or hidden_by like ?"
		q.DefaultQueryParamCount = 2
		q.DefaultOrderBy = " order by created_at desc"
		q.Object = PicturePublicHidden{}

	case "picture_notes":
		q.Table = "picture_notes"
		q.DefaultColumns = "id,created_at,updated_at,media_group,kind,ref,username,private,text"
		q.DefaultQuery = " where id like ? or media_group like ? or kind like ? or ref like ? or username like ? or text like ?"
		q.DefaultQueryParamCount = 6
		q.DefaultOrderBy = " order by id desc"
		q.Object = PictureNote{}

	case "picture_faces":
		q.Table = "picture_faces"
		q.DefaultColumns = "id,picture_id,person_id,box,score"
		q.DefaultQuery = " where id like ? or picture_id like ? or person_id like ?"
		q.DefaultQueryParamCount = 3
		q.DefaultOrderBy = " order by id desc"
		q.Object = PictureFace{}

	case "user_twofactor":
		q.Table = "user_twofactor"
		// The secret and the recovery code hashes stay out of the grid.
		q.DefaultColumns = "user_id,totp_step,updated_at"
		q.DefaultQuery = " where user_id like ?"
		q.DefaultQueryParamCount = 1
		q.DefaultOrderBy = " order by user_id"
		q.Object = UserTwoFactor{}

	case "user_passkeys":
		q.Table = "user_passkeys"
		q.DefaultColumns = "id,user_id,created_at,last_used,name,alg,sign_count"
		q.DefaultQuery = " where id like ? or user_id like ? or name like ?"
		q.DefaultQueryParamCount = 3
		q.DefaultOrderBy = " order by id desc"
		q.Object = UserPasskey{}

	case "media_filters":
		q.Table = "media_filters"
		q.DefaultColumns = "username,kind,item_id,settings,updated_at"
		q.DefaultQuery = " where username like ? or kind like ? or item_id like ?"
		q.DefaultQueryParamCount = 3
		q.DefaultOrderBy = " order by updated_at desc"
		q.Object = MediaFilter{}

	case "site_downloads":
		q.Table = "site_downloads"
		q.DefaultColumns = "id,created_at,started_at,ended_at,site,media_type,media_group,title,url,uploader,username,status,files,error,imported"
		q.DefaultQuery = " where title like ? or site like ? or url like ? or username like ?"
		q.DefaultQueryParamCount = 4
		q.DefaultOrderBy = " order by id desc"
		q.Object = SiteDownload{}

	case "track_analysis":
		q.Table = "track_analysis"
		// The sound profile (binary) stays out of the grid.
		q.DefaultColumns = "file_id,analyzed_at,status,title,artist,genre,year,bpm,energy,music_key,file_size"
		q.DefaultQuery = " where file_id like ? or title like ? or artist like ? or genre like ?"
		q.DefaultQueryParamCount = 4
		q.DefaultOrderBy = " order by analyzed_at desc"
		q.Object = TrackAnalysis{}

	case "geo_places":
		q.Table = "geo_places"
		q.DefaultColumns = "lat_key,lon_key,place,country,created_at"
		q.DefaultQuery = " where place like ? or country like ?"
		q.DefaultQueryParamCount = 2
		q.DefaultOrderBy = " order by created_at desc"
		q.Object = GeoPlace{}

	case "share_links":
		q.Table = "share_links"
		// password_hash stays out of the grid.
		q.DefaultColumns = "id,created_at,token,kind,entry_id,title,expires_at,created_by,downloads,last_download,selection"
		q.DefaultQuery = " where id like ? or token like ? or kind like ? or title like ? or created_by like ?"
		q.DefaultQueryParamCount = 5
		q.DefaultOrderBy = " order by created_at desc"
		q.Object = ShareLink{}

	case "media_reports":
		q.Table = "media_reports"
		q.DefaultColumns = "id,created_at,username,kind,file_id,title,reason,note"
		q.DefaultQuery = " where id like ? or username like ? or kind like ? or title like ? or reason like ? or note like ?"
		q.DefaultQueryParamCount = 6
		q.DefaultOrderBy = " order by created_at desc"
		q.Object = MediaReport{}

	case "import_exclusions":
		q.Table = "import_exclusions"
		q.DefaultColumns = "id,created_at,kind,media_group,db_id,ext_id,title"
		q.DefaultQuery = " where id like ? or kind like ? or media_group like ? or ext_id like ? or title like ?"
		q.DefaultQueryParamCount = 5
		q.DefaultOrderBy = " order by created_at desc"
		q.Object = ImportExclusion{}

	case "movie_collections":
		q.Table = "movie_collections"
		q.DefaultColumns = "id,created_at,collection_id,name,listname,quality_profile,last_check"
		q.DefaultQuery = " where id like ? or collection_id like ? or name like ? or listname like ?"
		q.DefaultQueryParamCount = 4
		q.DefaultOrderBy = " order by name collate nocase"
		q.Object = MonitoredCollection{}

	case "play_sessions":
		q.Table = "play_sessions"
		q.DefaultColumns = "id,started_at,ended_at,username,kind,file_id,title,mode,quality,seconds,resumed"
		q.DefaultQuery = " where id like ? or username like ? or kind like ? or title like ? or mode like ?"
		q.DefaultQueryParamCount = 5
		q.DefaultOrderBy = " order by started_at desc"
		q.Object = PlaySession{}

	case "user_notifications":
		q.Table = "user_notifications"
		q.DefaultColumns = "id,created_at,username,title,message,link,dismissed_at"
		q.DefaultQuery = " where id like ? or username like ? or title like ? or message like ?"
		q.DefaultQueryParamCount = 4
		q.DefaultOrderBy = " order by created_at desc"
		q.Object = UserNotification{}

	case "playlists":
		q.Table = "playlists"
		q.DefaultColumns = "id,created_at,updated_at,username,name,shared"
		q.DefaultQuery = " where id like ? or username like ? or name like ?"
		q.DefaultQueryParamCount = 3
		q.DefaultOrderBy = " order by username collate nocase, name collate nocase"
		q.Object = Playlist{}

	case "playlist_items":
		q.Table = "playlist_items"
		q.DefaultColumns = "id,added_at,playlist_id,kind,entry_id,item_id,ref_id,title,position"
		q.DefaultQuery = " where id like ? or playlist_id like ? or kind like ? or title like ?"
		q.DefaultQueryParamCount = 4
		q.DefaultOrderBy = " order by playlist_id, position"
		q.Object = PlaylistItem{}

	case "media_cast":
		q.Table = "media_cast"
		q.DefaultColumns = "id,created_at,updated_at,kind,db_id,position,person_id,name,character,profile"
		q.DefaultQuery = " where id like ? or kind like ? or db_id like ? or name like ? or character like ?"
		q.DefaultQueryParamCount = 5
		q.DefaultOrderBy = " order by kind, db_id, position"
		q.Object = MediaCastRow{}

	case "media_related":
		q.Table = "media_related"
		q.DefaultColumns = "id,created_at,updated_at,kind,db_id,relation,position,tmdb_id,title,year,rating,poster"
		q.DefaultQuery = " where id like ? or kind like ? or db_id like ? or relation like ? or tmdb_id like ? or title like ?"
		q.DefaultQueryParamCount = 6
		q.DefaultOrderBy = " order by kind, db_id, relation, position"
		q.Object = MediaRelatedRow{}

	case "media_companies":
		q.Table = "media_companies"
		q.DefaultColumns = "id,created_at,updated_at,kind,db_id,role,position,company_id,name,logo,country"
		q.DefaultQuery = " where id like ? or kind like ? or db_id like ? or company_id like ? or name like ?"
		q.DefaultQueryParamCount = 5
		q.DefaultOrderBy = " order by kind, db_id, role, position"
		q.Object = MediaCompanyRow{}

	case "ratings":
		q.Table = "ratings"
		q.DefaultColumns = "id,created_at,updated_at,username,kind,item_id,rating"
		q.DefaultQuery = " where id like ? or username like ? or kind like ? or item_id like ?"
		q.DefaultQueryParamCount = 4
		q.DefaultOrderBy = " order by username, kind, item_id"
		q.Object = RatingRow{}

	case "metadata_translations":
		q.Table = "metadata_translations"
		q.DefaultColumns = "id,created_at,updated_at,media_type,media_id,field,language,translation,manual"
		q.DefaultQuery = " where id like ? or media_type like ? or media_id like ? or translation like ?"
		q.DefaultQueryParamCount = 4
		q.DefaultOrderBy = " order by media_type, media_id, language, field"
		q.Object = Translation{}
	}

	return q
}

// GetAllTableNames returns every browsable table name for the admin database
// browser's table-select dropdown, excluding migration bookkeeping
// (schema_migrations).
func GetAllTableNames() []string {
	return GetrowsN[string](
		false,
		0,
		"SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' AND name NOT IN ('schema_migrations', 'users') ORDER BY name",
	)
}

// QueryDbmovieTitle queries the dbmovie_titles table using the provided Querywithargs struct and arguments.
// It sets the query size and limit, table name, default columns to select, builds the query if needed,
// and executes the query using QueryStaticArrayN, returning a slice of DbmovieTitle structs.
func QueryDbmovieTitle(qu Querywithargs, args ...any) []DbmovieTitle {
	qu.size = 0
	if qu.Limit >= 1 {
		qu.size = qu.Limit
	}

	qu.Table = "dbmovie_titles"

	qu.defaultcolumns = "id,created_at,updated_at,dbmovie_id,title,slug,region"
	if qu.QueryString == "" {
		qu.buildquery()
	}

	return StructscanT[DbmovieTitle](false, qu.Limit, qu.QueryString, args...)
}

// GetDbserieByID retrieves a Dbserie by ID. It takes a uint ID
// and returns a Dbserie struct and error.
// It executes a SQL query using the structscanG function to select the
// dbserie data and scan it into the Dbserie struct.
// Returns an error if there was a problem retrieving the data.
func GetDbserieByID(id *uint) (*Dbserie, error) {
	return Structscan[Dbserie](
		"select id,created_at,updated_at,seriename,season,status,firstaired,network,runtime,language,genre,overview,rating,siterating,siterating_count,slug,imdb_id,thetvdb_id,freebase_m_id,freebase_id,tvrage_id,facebook,instagram,twitter,banner,poster,fanart,identifiedby, trakt_id from dbseries where id = ?",
		false,
		id,
	)
}

// QueryDbserie queries the dbseries table using the provided Querywithargs struct and arguments.
// It sets the query size and limit, table name, default columns to select, builds the query if needed,
// and executes the query using QueryStaticArrayN, returning a slice of Dbserie structs.
func QueryDbserie(qu Querywithargs, args ...any) []Dbserie {
	qu.size = 0
	if qu.Limit >= 1 {
		qu.size = qu.Limit
	}

	qu.Table = "dbseries"

	qu.defaultcolumns = "id,created_at,updated_at,seriename,season,status,firstaired,network,runtime,language,genre,overview,rating,siterating,siterating_count,slug,imdb_id,thetvdb_id,freebase_m_id,freebase_id,tvrage_id,facebook,instagram,twitter,banner,poster,fanart,identifiedby, trakt_id"
	if qu.QueryString == "" {
		qu.buildquery()
	}

	return StructscanT[Dbserie](false, qu.Limit, qu.QueryString, args...)
}

// QueryDbserieEpisodes queries the dbserie_episodes table based on the provided Querywithargs struct and arguments.
// It sets the query size limit from the Limit field if greater than 0.
// It sets the default columns to query.
// It builds the query string if not already set.
// It executes the query using QueryStaticArrayN to return a slice of DbserieEpisode structs.
func QueryDbserieEpisodes(qu Querywithargs, args ...any) []DbserieEpisode {
	qu.size = 0
	if qu.Limit >= 1 {
		qu.size = qu.Limit
	}

	qu.Table = "dbserie_episodes"

	qu.defaultcolumns = "id,created_at,updated_at,episode,season,identifier,title,first_aired,overview,poster,runtime,dbserie_id"
	if qu.QueryString == "" {
		qu.buildquery()
	}

	return StructscanT[DbserieEpisode](false, qu.Limit, qu.QueryString, args...)
}

// QueryDbserieAlternates queries the dbserie_alternates table based on the provided Querywithargs struct and arguments.
// It sets the query size limit from the Limit field if greater than 0.
// It sets the default columns to query.
// It builds the query string if not already set.
// It executes the query using QueryStaticArrayN to return a slice of DbserieAlternate structs.
func QueryDbserieAlternates(qu Querywithargs, args ...any) []DbserieAlternate {
	qu.size = 0
	if qu.Limit >= 1 {
		qu.size = qu.Limit
	}

	qu.Table = "dbserie_alternates"

	qu.defaultcolumns = "id,created_at,updated_at,title,slug,region,dbserie_id"
	if qu.QueryString == "" {
		qu.buildquery()
	}

	return StructscanT[DbserieAlternate](false, qu.Limit, qu.QueryString, args...)
}

// GetSeries retrieves a Serie struct based on the provided Querywithargs.
// It sets the query table and columns.
// It builds the query if not already set.
// It executes the query and scans the result into a Serie struct.
// Returns the Serie struct and any error.
func GetSeries(qu Querywithargs, args ...any) (*Serie, error) {
	qu.Table = logger.StrSeries

	qu.defaultcolumns = "id,created_at,updated_at,listname,rootpath,aliases,quality_profile,dbserie_id,dont_upgrade,dont_search,search_specials,ignore_runtime"
	if qu.QueryString == "" {
		qu.buildquery()
	}

	return Structscan[Serie](qu.QueryString, false, args...)
}

// GetSerieEpisodes retrieves a SerieEpisode struct based on the provided Querywithargs.
// It sets the query table and columns.
// It builds the query if not already set.
// It executes the query and scans the result into a SerieEpisode struct.
// Returns a SerieEpisode struct and any error.
func GetSerieEpisodes(qu Querywithargs, args ...any) (*SerieEpisode, error) {
	qu.Table = "serie_episodes"

	qu.defaultcolumns = "id,created_at,updated_at,blacklisted,quality_reached,quality_profile,missing,dont_upgrade,dont_search,ignore_runtime,dbserie_episode_id,serie_id,dbserie_id"
	if qu.QueryString == "" {
		qu.buildquery()
	}

	return Structscan[SerieEpisode](qu.QueryString, false, args...)
}

// QuerySerieEpisodes retrieves all SerieEpisode records for the given series listname.
// It takes a pointer to a string containing the listname to search for.
// It returns a slice of SerieEpisode structs matching the listname.
func QuerySerieEpisodes(args *string) []SerieEpisode {
	return StructscanT[SerieEpisode](
		false,
		Getdatarow[uint](
			false,
			"select count() from serie_episodes where serie_id in (Select id from series where listname = ? COLLATE NOCASE)",
			args,
		),
		"select id, quality_reached, quality_profile from serie_episodes where serie_id in (Select id from series where listname = ? COLLATE NOCASE)",
		args,
	)
}

// GetMovies retrieves a Movie struct based on the provided Querywithargs.
// It sets the query table and columns.
// It builds the query if not already set.
// It executes the query and scans the result into a Movie struct.
// Returns the Movie struct and any error.
func GetMovies(qu Querywithargs, args ...any) (*Movie, error) {
	qu.Table = "movies"

	qu.defaultcolumns = "id,created_at,updated_at,blacklisted,quality_reached,quality_profile,missing,dont_upgrade,dont_search,listname,rootpath,dbmovie_id"
	if qu.QueryString == "" {
		qu.buildquery()
	}

	return Structscan[Movie](qu.QueryString, false, args...)
}

// QueryMovies retrieves all Movie records matching the given listname.
// It takes a string containing the listname to search for.
// It returns a slice of Movie structs matching the listname.
func QueryMovies(args *string) []Movie {
	return StructscanT[Movie](
		false,
		Getdatarow[uint](
			false,
			"select count() from movies where listname = ? COLLATE NOCASE",
			args,
		),
		"select id, quality_reached, quality_profile from movies where listname = ? COLLATE NOCASE",
		args,
	)
}

// QueryJobHistory retrieves JobHistory records matching the query arguments.
// It takes a Querywithargs struct to define the query parameters.
// It returns a slice of JobHistory structs matching the query.
func QueryJobHistory(qu Querywithargs, args ...any) []JobHistory {
	qu.size = 0
	if qu.Limit >= 1 {
		qu.size = qu.Limit
	}

	qu.Table = "job_histories"

	qu.defaultcolumns = "id,created_at,updated_at,job_type,job_category,job_group,started,ended"
	if qu.QueryString == "" {
		qu.buildquery()
	}

	return StructscanT[JobHistory](false, qu.Limit, qu.QueryString, args...)
}

// QuerySerieFileUnmatched retrieves SerieFileUnmatched records matching the query arguments.
// It takes a Querywithargs struct to define the query parameters.
// It returns a slice of SerieFileUnmatched structs matching the query.
func QuerySerieFileUnmatched(qu Querywithargs, args ...any) []SerieFileUnmatched {
	qu.size = 0
	if qu.Limit >= 1 {
		qu.size = qu.Limit
	}

	qu.Table = "serie_file_unmatcheds"

	qu.defaultcolumns = "id,created_at,updated_at,listname,filepath,last_checked,parsed_data"
	if qu.QueryString == "" {
		qu.buildquery()
	}

	return StructscanT[SerieFileUnmatched](false, qu.Limit, qu.QueryString, args...)
}

// QueryMovieFileUnmatched retrieves MovieFileUnmatched records matching the query arguments.
// It takes a Querywithargs struct to define the query parameters.
// It returns a slice of MovieFileUnmatched structs matching the query.
func QueryMovieFileUnmatched(qu Querywithargs, args ...any) []MovieFileUnmatched {
	qu.size = 0
	if qu.Limit >= 1 {
		qu.size = qu.Limit
	}

	qu.Table = "movie_file_unmatcheds"

	qu.defaultcolumns = "id,created_at,updated_at,listname,filepath,last_checked,parsed_data"
	if qu.QueryString == "" {
		qu.buildquery()
	}

	return StructscanT[MovieFileUnmatched](false, qu.Limit, qu.QueryString, args...)
}

// QueryResultMovies retrieves ResultMovies records matching the query arguments.
// It takes a Querywithargs struct to define the query parameters.
// It returns a slice of ResultMovies structs matching the query.
func QueryResultMovies(qu Querywithargs, args ...any) []ResultMovies {
	qu.size = 0
	if qu.Limit >= 1 {
		qu.size = qu.Limit
	}

	qu.Table = "movies"

	qu.defaultcolumns = `dbmovies.id as dbmovie_id,dbmovies.created_at,dbmovies.updated_at,dbmovies.title,dbmovies.release_date,dbmovies.year,dbmovies.adult,dbmovies.budget,dbmovies.genres,dbmovies.original_language,dbmovies.original_title,dbmovies.overview,dbmovies.popularity,dbmovies.revenue,dbmovies.runtime,dbmovies.spoken_languages,dbmovies.status,dbmovies.tagline,dbmovies.vote_average,dbmovies.vote_count,dbmovies.moviedb_id,dbmovies.imdb_id,dbmovies.freebase_m_id,dbmovies.freebase_id,dbmovies.facebook_id,dbmovies.instagram_id,dbmovies.twitter_id,dbmovies.url,dbmovies.backdrop,dbmovies.poster,dbmovies.slug,dbmovies.trakt_id,movies.listname,movies.lastscan,movies.blacklisted,movies.quality_reached,movies.quality_profile,movies.rootpath,movies.missing,movies.id as id`
	if qu.QueryString == "" {
		qu.buildquery()
	}

	return StructscanT[ResultMovies](false, qu.Limit, qu.QueryString, args...)
}

// QueryResultSeries retrieves ResultSeries records matching the query arguments.
// It takes a Querywithargs struct to define the query parameters.
// It returns a slice of ResultSeries structs matching the query.
func QueryResultSeries(qu Querywithargs, args ...any) []ResultSeries {
	qu.size = 0
	if qu.Limit >= 1 {
		qu.size = qu.Limit
	}

	qu.Table = logger.StrSeries

	qu.defaultcolumns = `dbseries.id as dbserie_id,dbseries.created_at,dbseries.updated_at,dbseries.seriename,dbseries.season,dbseries.status,dbseries.firstaired,dbseries.network,dbseries.runtime,dbseries.language,dbseries.genre,dbseries.overview,dbseries.rating,dbseries.siterating,dbseries.siterating_count,dbseries.slug,dbseries.imdb_id,dbseries.thetvdb_id,dbseries.freebase_m_id,dbseries.freebase_id,dbseries.tvrage_id,dbseries.facebook,dbseries.instagram,dbseries.twitter,dbseries.banner,dbseries.poster,dbseries.fanart,dbseries.identifiedby,dbseries.trakt_id,series.listname,series.rootpath,series.aliases,series.id as id`
	if qu.QueryString == "" {
		qu.buildquery()
	}

	return StructscanT[ResultSeries](false, qu.Limit, qu.QueryString, args...)
}

// QueryResultSerieEpisodes retrieves ResultSerieEpisodes records matching the query arguments.
// It takes a Querywithargs struct to define the query parameters.
// It returns a slice of ResultSerieEpisodes structs matching the query.
func QueryResultSerieEpisodes(qu Querywithargs, args ...any) []ResultSerieEpisodes {
	qu.size = 0
	if qu.Limit >= 1 {
		qu.size = qu.Limit
	}

	qu.Table = "serie_episodes"

	qu.defaultcolumns = `dbserie_episodes.id as dbserie_episode_id,dbserie_episodes.created_at,dbserie_episodes.updated_at,dbserie_episodes.episode,dbserie_episodes.season,dbserie_episodes.identifier,dbserie_episodes.title,dbserie_episodes.first_aired,dbserie_episodes.overview,dbserie_episodes.poster,dbserie_episodes.scraper_id,dbserie_episodes.scraper_url,dbserie_episodes.dbserie_id,dbserie_episodes.runtime,series.listname,series.rootpath,serie_episodes.lastscan,serie_episodes.blacklisted,serie_episodes.quality_reached,serie_episodes.quality_profile,serie_episodes.missing,serie_episodes.id as id`
	if qu.QueryString == "" {
		qu.buildquery()
	}

	return StructscanT[ResultSerieEpisodes](false, qu.Limit, qu.QueryString, args...)
}

// Buildquery constructs the SQL query string from the Querywithargs fieldbseries.
// It handles adding the SELECT columns, FROM table, JOINs, WHERE, ORDER BY
// and LIMIT clauses based on the configured fields.
func (qu *Querywithargs) buildquery() {
	bld := logger.PlAddBuffer.Get()
	defer logger.PlAddBuffer.Put(bld)

	bld.WriteString("select ")

	switch {
	case qu.Select != "":
		bld.WriteString(qu.Select)
	case logger.ContainsI(qu.defaultcolumns, logger.JoinStrings(qu.Table, logger.StrDot)):
		bld.WriteString(qu.defaultcolumns)
	default:
		if qu.InnerJoin != "" {
			bld.WriteString(qu.Table)
			bld.WriteString(".*")
		} else {
			bld.WriteString(qu.defaultcolumns)
		}
	}

	bld.WriteString(" from ")
	bld.WriteString(qu.Table)

	if qu.InnerJoin != "" {
		bld.WriteString(" inner join ")
		bld.WriteString(qu.InnerJoin)
	}

	if qu.Where != "" {
		bld.WriteString(" where ")
		bld.WriteString(qu.Where)
	}

	if qu.OrderBy != "" {
		bld.WriteString(" order by ")
		bld.WriteString(qu.OrderBy)
	}

	if qu.Limit != 0 {
		bld.WriteString(" limit ")

		if qu.Offset != 0 {
			bld.WriteInt(qu.Offset)
			bld.WriteByte(',')
		}

		bld.WriteUInt(qu.Limit)
	}

	qu.QueryString = bld.String()
}

// Scanrowsdyn executes a SQL query and scans the result into the provided object.
// The query string and arguments are passed as parameters.
// If the query fails, the error is logged and returned.
// The function acquires a read lock on the readWriteMu mutex before executing the query,
// and releases it when the function returns.
func Scanrowsdyn(imdb bool, querystring string, obj any, args ...any) {
	scandatarow(imdb, querystring, obj, args)
}

// ScanrowsNArr executes a SQL query and scans the result into the provided object.
// It uses the GlobalCache to retrieve a prepared statement for the given query string,
// and then executes the query with the provided arguments, scanning the result into the
// provided object.
// If an error occurs during the query execution or scanning, it is logged and returned.
func ScanrowsNArr(imdb bool, querystring string, obj any, args []any) {
	readWriteMu.RLock()
	defer readWriteMu.RUnlock()

	row := queryRowContext(querystring, imdb, args)
	if row == nil {
		checkerrorvalue(obj)

		return
	}

	logSQLErrorReset(
		row.Scan(obj),
		obj,
		querystring,
	)
}

// checkerrorvalue is a helper function that sets the value of the provided object to a zero value
// if the object is a pointer to an int, uint, string, or bool. For other types, it sets the
// element of the object to the zero value using reflection.
//
// This function is used to ensure that any error values returned from a database query are
// properly reset to their zero values before being returned to the caller.
func checkerrorvalue(obj any) {
	if obj == nil {
		return
	}

	switch val := obj.(type) {
	case *int:
		if *val != 0 {
			*val = 0
		}

	case *int8:
		if *val != 0 {
			*val = 0
		}

	case *int16:
		if *val != 0 {
			*val = 0
		}

	case *int32:
		if *val != 0 {
			*val = 0
		}

	case *int64:
		if *val != 0 {
			*val = 0
		}

	case *uint:
		if *val != 0 {
			*val = 0
		}

	case *uint8:
		if *val != 0 {
			*val = 0
		}

	case *uint16:
		if *val != 0 {
			*val = 0
		}

	case *uint32:
		if *val != 0 {
			*val = 0
		}

	case *string:
		if *val != "" {
			*val = ""
		}

	case *bool:
		if *val {
			*val = false
		}

	default:
		reflect.ValueOf(obj).Elem().SetZero()
	}
}

// scandatarow is a helper function that executes a SQL query with the provided arguments and
// scans the result into the given object. It uses the GlobalCache to cache the prepared
// statement for the given query string and database connection. The function also handles
// locking, logging errors, and returning the scanned object.
//
// The function takes the following arguments:
// - imdb: a boolean indicating whether to use the "imdb" database connection or the default one.
// - querystring: the SQL query to execute.
// - s: the object to scan the result into.
// - arg, arg2, arg3: the arguments to pass to the SQL query.
func scandatarow(imdb bool, querystring string, s any, args []any) {
	if querystring == "" {
		return
	}

	readWriteMu.RLock()
	defer readWriteMu.RUnlock()

	row := queryRowContext(querystring, imdb, args)
	if row == nil {
		checkerrorvalue(s)

		return
	}

	logSQLErrorReset(row.Scan(s), s, querystring)
}

// ScanRowVal2 executes a query with two typed arguments and returns the first column as R.
func ScanRowVal2[A, B, R any](query string, arg1 A, arg2 B) R {
	// Lock before the lookup: ExchangeImdbDB closes the db under the write
	// lock, so a statement fetched outside it could belong to a closed db.
	readWriteMu.RLock()
	defer readWriteMu.RUnlock()

	stmtp, cached := globalCache.getXStmt(query, false)
	if stmtp == nil {
		var zero R

		return zero
	}

	if !cached {
		defer stmtp.Close()
	}

	var result R

	// ErrNoRows is routine here (lookup misses); logSQLError skips it but
	// surfaces real failures that were previously swallowed.
	logSQLError(stmtp.QueryRowContext(sqlCTX, arg1, arg2).Scan(&result), query)

	return result
}

// queryRowContext is a helper function that executes a SQL query with the provided arguments.
// It uses the GlobalCache to cache the prepared statement for the given query string and database connection.
// The function handles both cached statement pointers and non-pointer statements.
//
// The function takes the following arguments:
// - querystring: the SQL query to execute
// - imdb: a boolean indicating whether to use the "imdb" database connection or the default one
// - args: variadic arguments to pass to the SQL query
//
// Returns a *sql.Row from executing the query, or nil when the statement
// could not be prepared. Callers must check for nil - calling Scan on a
// zero-value sql.Row panics in the standard library.
func queryRowContext(querystring string, imdb bool, args []any) *sql.Row {
	stmtp, cached := globalCache.getXStmt(querystring, imdb)
	if stmtp == nil {
		logger.Logtype("error", 1).
			Str(strQuery, querystring).
			Msg("stmt failed")

		return nil
	}

	// database/sql defers the real close until the returned row is consumed.
	if !cached {
		defer stmtp.Close()
	}

	return stmtp.QueryRowContext(sqlCTX, args...)
}

// queryRowxContext is a helper function that executes a SQL query using sqlx with the provided arguments.
// It uses the GlobalCache to cache the prepared statement for the given query string and database connection.
// The function handles both cached statement pointers and non-pointer statements.
//
// The function takes the following arguments:
// - querystring: the SQL query to execute
// - imdb: a boolean indicating whether to use the "imdb" database connection or the default one
// - args: variadic arguments to pass to the SQL query
//
// Returns a *sqlx.Row from executing the query, or nil when the statement
// could not be prepared. Callers must check for nil - scanning a zero-value
// sqlx.Row panics.
func queryRowxContext(querystring string, imdb bool, args []any) *sqlx.Row {
	stmt, cached := globalCache.getXStmt(querystring, imdb)
	if stmt == nil {
		logger.Logtype("error", 1).
			Str(strQuery, querystring).
			Msg("stmt failed")

		return nil
	}

	// database/sql defers the real close until the returned row is consumed.
	if !cached {
		defer stmt.Close()
	}

	return stmt.QueryRowxContext(sqlCTX, args...)
}

// queryxContext is a helper function that executes a SQL query using sqlx with the provided arguments.
// It uses the GlobalCache to cache the prepared statement for the given query string and database connection.
// The function handles both cached statement pointers and non-pointer statements.
//
// The function takes the following arguments:
// - querystring: the SQL query to execute
// - imdb: a boolean indicating whether to use the "imdb" database connection or the default one
// - args: variadic arguments to pass to the SQL query
//
// Returns a *sqlx.Rows and an error from executing the query.
func queryxContext(querystring string, imdb bool, args []any) (*sqlx.Rows, error) {
	stmt, cached := globalCache.getXStmt(querystring, imdb)
	if stmt == nil {
		logger.Logtype("error", 1).
			Str(strQuery, querystring).
			Msg("stmt failed")

		return &sqlx.Rows{}, logger.ErrNotAllowed
	}

	// database/sql defers the real close until the returned rows are closed.
	if !cached {
		defer stmt.Close()
	}

	return stmt.QueryxContext(sqlCTX, args...)
}

// Getdatarow is a generic function that executes a SQL query with the provided arguments and
// returns the result as a value of type uint. It uses the GlobalCache to cache the prepared
// statement for the given query string and database connection.
//
// The function takes the following arguments:
// - imdb: a boolean indicating whether to use the "imdb" database connection or the default one.
// - querystring: the SQL query to execute.
//
// The function returns a value of type uint, which is the result of the SQL query.
func Getdatarow[o any](imdb bool, querystring string, args ...any) o {
	// Lock before the lookup: ExchangeImdbDB closes the imdb db under the
	// write lock, so a statement fetched outside it could belong to a closed db.
	readWriteMu.RLock()
	defer readWriteMu.RUnlock()

	stmtp, cached := globalCache.getXStmt(querystring, imdb)
	if stmtp == nil {
		var zero o

		return zero
	}

	if !cached {
		defer stmtp.Close()
	}

	var s o

	// ErrNoRows is routine here (lookup misses); logSQLError skips it but
	// surfaces real failures that were previously swallowed.
	logSQLError(stmtp.QueryRowContext(sqlCTX, args...).Scan(&s), querystring)

	return s
}

// logSQLError logs an SQL error, handling cases where the error is due to the database being closed.
// If the error is not a "sql: database is closed" error, it logs the error using the logger.LogDynamicany function.
// If the error is a "sql: database is closed" error, it deletes the corresponding cache item.
func logSQLError(err error, querystring string) {
	if err == nil {
		return
	}

	if !errors.Is(err, sql.ErrNoRows) {
		logger.Logtype("error", 1).
			Str(strQuery, querystring).
			Err(err).
			Msg("exec")
	}

	if err.Error() != "sql: database is closed" {
		return
	}

	if cache.ristrettoStmt != nil {
		cache.ristrettoStmt.Clear()
	}
}

// logSQLErrorReset logs an SQL error, checks the error value, and then calls logSQLError.
// If the error is not nil, it calls checkerrorvalue with the provided 's' argument.
// It then calls logSQLError with the error and the provided querystring argument.
func logSQLErrorReset(err error, s any, querystring string) {
	if err != nil {
		checkerrorvalue(s)
	}

	logSQLError(err, querystring)
}

// GetdatarowArgs executes the given querystring with the provided argument
// and scans the result into the given slice of objects, handling locking,
// logging errors, and returning the scanned objects.
func GetdatarowArgs(querystring string, arg any, objs ...any) {
	readWriteMu.RLock()
	defer readWriteMu.RUnlock()

	row := queryRowContext(querystring, false, []any{arg})
	if row == nil {
		return
	}

	logSQLError(
		row.Scan(objs...),
		querystring,
	)
}

// GetdatarowArgsImdb executes the given querystring with the provided argument
// and scans the result into the given slice of objects, handling locking,
// logging errors, and returning the scanned objects. This version of the function
// uses the "imdb" database connection instead of the default one.
func GetdatarowArgsImdb(querystring string, arg any, objs ...any) error {
	readWriteMu.RLock()
	defer readWriteMu.RUnlock()

	row := queryRowContext(querystring, true, []any{arg})
	if row == nil {
		return errStmtFailed
	}

	err := row.Scan(objs...)
	logSQLError(
		err,
		querystring,
	)

	return err
}

// Getrowssize executes the given querystring with the provided argument against the database,
// scans the result rows into a slice of the generic type T, handles locking, logging errors,
// and returns the slice. The sizeq parameter limits the number of rows scanned.
// If imdb is true, the query will be executed against the imdb database, otherwise the main database.
func Getrowssize[t any](imdb bool, sizeq, querystring string, args ...any) []t {
	return GetrowsN[t](imdb, Getdatarow[uint](imdb, sizeq, args...), querystring, args...)
}

// GetrowsN executes the given querystring with multiple arguments against the database, scans the result
// rows into a slice of the generic type T, handles locking, logging errors,
// and returns the slice. size is only the initial capacity - it does not limit
// the rows read, so queries that must be bounded need their own LIMIT.
// If imdb is true, the query will be executed against the imdb database, otherwise the main database.
func GetrowsN[t any](imdb bool, size uint, querystring string, args ...any) []t {
	readWriteMu.RLock()
	defer readWriteMu.RUnlock()

	rows, err := queryxContext(querystring, imdb, args)
	if err != nil || rows == nil {
		logSQLError(err, querystring)

		return nil
	}

	defer rows.Close()

	return queryGenericsT[t](size, rows, querystring)
}

// textValues turns the bytes the MySQL driver returns for text columns into
// strings, as SQLite's driver returns them.
func textValues(row map[string]any) {
	for col, val := range row {
		if b, ok := val.([]byte); ok {
			row[col] = string(b)
		}
	}
}

func GetrowsType(_ any, imdb bool, size uint, querystring string, args ...any) []map[string]any {
	readWriteMu.RLock()
	defer readWriteMu.RUnlock()

	rows, err := queryxContext(querystring, imdb, args)
	if err != nil || rows == nil {
		logSQLError(err, querystring)

		return nil
	}

	defer rows.Close()

	capacity := size
	if capacity == 0 {
		capacity = 16 // reasonable default
	}

	result := make([]map[string]any, 0, capacity)

	for rows.Next() {
		o := make(map[string]any)

		err := rows.MapScan(o)
		if err == nil {
			if IsMySQL() {
				textValues(o)
			}

			result = append(result, o)
		}
	}

	logSQLError(rows.Err(), querystring)

	return result
}

// GetrowsNuncached executes a SQL query and returns the results as a slice of the specified type T.
// It acquires a read lock on the readWriteMu mutex before executing the query, and releases the lock when the function returns.
// If the query executes successfully, it calls queryGenericsT to convert the rows to the specified type and returns the slice.
// If the query fails with an error other than sql.ErrNoRows, it logs the error using logger.LogDynamicany.
// If the query fails with sql.ErrNoRows, it returns a nil slice.
func GetrowsNuncached[t DbstaticTwoUint | DbstaticOneStringOneUInt | uint](
	size uint,
	querystring string,
	args []any,
) []t {
	readWriteMu.RLock()
	defer readWriteMu.RUnlock()

	rows, err := dbData.QueryxContext(sqlCTX, querystring, args...)
	if err != nil {
		logSQLError(err, querystring)

		return nil
	}
	defer rows.Close()

	return queryGenericsT[t](size, rows, querystring)
}

// ExecN executes the given query string with the provided arguments, and returns the result or any error.
// It acquires a read/write lock before executing the query to ensure thread-safety, and releases the lock when the query is complete.
// If the query fails due to the database being closed, it removes the query from the cache to prevent future failed attempts.
// If the query fails for any other reason, it logs the error.
func ExecN(querystring string, args ...any) {
	exec(querystring, args)
}

// ExecNErr executes the given SQL query string with the provided arguments and returns any error that occurred.
// The function acquires a read/write lock before executing the query to ensure thread-safety.
// If an error occurs during the execution, it is returned.
func ExecNErr(querystring string, args ...any) error {
	_, err := exec(querystring, args)
	return err
}

// ExecNMap executes a database query using the provided query string and arguments.
// If isType is true, it uses the query string from the logger.Mapstringsseries map,
// otherwise it uses the query string from the logger.Mapstringsmovies map.
// The function acquires a read/write lock before executing the query and releases it after the query is executed.
// If an error occurs during the query execution, it is logged using the logExecError function.
func ExecNMap(isType uint, query string, args ...any) {
	ExecN(mtstrings.GetStringsMap(isType, query), args...)
}

// ExecNTx runs fn inside a single database transaction, exposing an exec
// function that mirrors ExecNErr. All statements share one commit/fsync,
// making bulk writes (episode linking, slug population) far faster than
// per-statement implicit transactions. When fn returns an error the
// transaction is rolled back and the error returned.
// No database reads may be performed inside fn - the write lock is held and
// read helpers would deadlock; gather all lookups before calling.
func ExecNTx(fn func(exec func(querystring string, args ...any) error) error) error {
	readWriteMu.Lock()
	defer readWriteMu.Unlock()

	tx, err := dbData.BeginTxx(sqlCTX, nil)
	if err != nil {
		logger.Logtype("error", 1).
			Err(err).
			Msg("begin tx")

		return err
	}

	execFn := func(querystring string, args ...any) error {
		_, errsub := tx.ExecContext(sqlCTX, querystring, args...)
		if errsub != nil {
			logger.Logtype("error", 1).
				Str(strQuery, querystring).
				Err(errsub).
				Msg("query exec tx")
		}

		return errsub
	}

	if err := fn(execFn); err != nil {
		_ = tx.Rollback()
		return err
	}

	return tx.Commit()
}

// ExecNTxNid is like ExecNTx but the exec function also returns the
// LastInsertId of the executed statement, for transactional batches that need
// generated ids for subsequent statements (e.g. inserting tracks, then their
// artist links). The same no-reads-inside-fn constraint applies.
func ExecNTxNid(fn func(exec func(querystring string, args ...any) (int64, error)) error) error {
	readWriteMu.Lock()
	defer readWriteMu.Unlock()

	tx, err := dbData.BeginTxx(sqlCTX, nil)
	if err != nil {
		logger.Logtype("error", 1).
			Err(err).
			Msg("begin tx")

		return err
	}

	execFn := func(querystring string, args ...any) (int64, error) {
		res, errsub := tx.ExecContext(sqlCTX, querystring, args...)
		if errsub != nil {
			logger.Logtype("error", 1).
				Str(strQuery, querystring).
				Err(errsub).
				Msg("query exec tx")

			return 0, errsub
		}

		newid, _ := res.LastInsertId()

		return newid, nil
	}

	if err := fn(execFn); err != nil {
		_ = tx.Rollback()
		return err
	}

	return tx.Commit()
}

// ExecNid executes the given querystring with multiple arguments, returns the generated ID from the insert statement, handles errors.
func ExecNid(querystring string, args ...any) (int64, error) {
	dbresult, err := exec(querystring, args)
	if err != nil {
		return 0, err
	}

	newid, err := dbresult.LastInsertId()
	if err != nil {
		return 0, err
	}

	return newid, nil
}

// ExecNAffected executes the given querystring and returns the number of
// rows it changed.
func ExecNAffected(querystring string, args ...any) (int64, error) {
	dbresult, err := exec(querystring, args)
	if err != nil {
		return 0, err
	}

	return dbresult.RowsAffected()
}

// CloseInterruptedJobHistories closes job_histories rows left open by a
// previous process (a container restart kills running jobs before their
// deferred close runs). It must run at startup before any job is started.
// ended is set to started rather than to now, so the table browser's duration
// column shows 0 instead of the downtime between the crash and the restart.
func CloseInterruptedJobHistories() (int64, error) {
	res, err := exec(
		"update job_histories set ended = started where ended is null and started is not null and started <= datetime('now','localtime')",
		nil,
	)
	if err != nil {
		return 0, err
	}

	return res.RowsAffected()
}

// exec executes the given SQL query with the provided arguments and logs any errors that occur.
// It acquires a read/write lock before executing the query and releases it when the query is complete.
// The querystring parameter specifies the SQL query to execute.
// The arg, arg2, and arg3 parameters are the arguments to pass to the query.
// If the query fails, it logs the error and returns it.
func exec(querystring string, args []any) (sql.Result, error) {
	readWriteMu.Lock()
	defer readWriteMu.Unlock()

	stmt, cached := globalCache.getXStmt(querystring, false)
	if stmt == nil {
		// Prepare failed (bad SQL or DB closing) - getXStmt already logged it.
		// Returning an error instead of calling ExecContext on nil avoids a panic.
		return nil, errStmtFailed
	}

	if !cached {
		defer stmt.Close()
	}

	r, err := stmt.ExecContext(sqlCTX, args...)
	if err != nil {
		logger.Logtype("error", 1).
			Str(strQuery, querystring).
			Err(err).
			Msg("query exec")

		return nil, err
	}

	return r, nil
}

// InsertArray inserts a row into the given database table, with the provided columns and values.
// The number of columns must match the number of value parameters.
// It handles building the SQL insert statement from the parameters, executing the insert,
// and returning the result or any error.
func InsertArray(table string, columns []string, values ...any) (sql.Result, error) {
	if len(columns) != len(values) {
		return nil, errWrongNumberOfColumns
	}

	// Use buffer pool to avoid allocations
	bld := logger.PlAddBuffer.Get()
	defer logger.PlAddBuffer.Put(bld)

	bld.WriteString("insert into ")
	bld.WriteString(table)
	bld.WriteString(" (")

	// Write column names
	for columnIndex := range columns {
		if columnIndex > 0 {
			bld.WriteByte(',')
		}

		bld.WriteString(columns[columnIndex])
	}

	bld.WriteString(") values (?")

	// Write placeholders
	for columnIndex2 := 1; columnIndex2 < len(columns); columnIndex2++ {
		bld.WriteString(",?")
	}

	bld.WriteByte(')')

	return exec(bld.String(), values)
}

// UpdateArray updates rows in the given database table by setting the provided
// columns to the corresponding value parameters. It builds the SQL UPDATE
// statement dynamically based on the parameters. The optional where parameter
// allows specifying a WHERE clause to filter the rows to update. It handles
// executing the statement and returning the result or any error.
func UpdateArray(table string, columns []string, where string, args ...any) (sql.Result, error) {
	bld := logger.PlAddBuffer.Get()
	defer logger.PlAddBuffer.Put(bld)

	bld.WriteString("update ")
	bld.WriteString(table)
	bld.WriteString(" set ")

	for columnIndex := range columns {
		if columnIndex != 0 {
			bld.WriteByte(',')
		}

		bld.WriteString(columns[columnIndex])
		bld.WriteString(" = ?")
	}

	if where != "" {
		bld.WriteString(" where ")
		bld.WriteString(where)
	}

	return exec(bld.String(), args)
}

// DeleteRow deletes rows from the given database table that match the provided
// WHERE clause and arguments. It returns the sql.Result and error from the
// query execution. The table parameter specifies the table name to delete from.
// The where parameter allows specifying a WHERE condition to filter the rows
// to delete. The args parameters allow providing arguments to replace any ?
// placeholders in the where condition.
func DeleteRow(table, where string, args ...any) (sql.Result, error) {
	querystring := logger.JoinStrings("delete from ", table)
	if where != "" {
		querystring = logger.JoinStrings(querystring, " where ", where)
	}

	if GetDBLogLevel() == logger.StrDebug {
		logger.Logtype("debug", 2).
			Str(strQuery, querystring).
			Interface("args", args).
			Msg("query delete")
	}

	return exec(querystring, args)
}

// queryrowfulllockconnect executes the given SQL query while holding a write lock
// on the database. It scans the result into str and returns any error.
func queryrowfulllockconnect(query string) string {
	readWriteMu.Lock()
	defer readWriteMu.Unlock()

	var str string

	err := dbData.QueryRowContext(sqlCTX, query).Scan(&str)
	if err == nil {
		return str
	}

	if !errors.Is(err, sql.ErrNoRows) {
		logger.Logtype("error", 1).
			Str(strQuery, query).
			Err(err).
			Msg("select")
	}

	return ""
}

// DBQuickCheck checks the database for errors using the
// PRAGMA quick_check statement. It logs informational
// messages before and after running the statement.
// The string result from running the statement is
// returned.
func DBQuickCheck() string {
	logger.Logtype("info", 0).
		Msg("Check Database for Errors")

	if dbMySQL {
		return mysqlCheckTables(true)
	}

	return queryrowfulllockconnect("PRAGMA quick_check;")
}

// DBIntegrityCheck checks the database integrity using the
// PRAGMA integrity_check statement. It logs informational
// messages before and after running the statement.
// The string result from running the statement is
// returned.
func DBIntegrityCheck() string {
	logger.Logtype("info", 0).
		Msg("Check Database for Integrity")

	if dbMySQL {
		return mysqlCheckTables(false)
	}

	return queryrowfulllockconnect("PRAGMA integrity_check;")
}

// Getentryalternatetitlesdirect retrieves a slice of DbstaticTwoStringOneInt objects that represent alternate titles for the movie with the given database ID. If the UseMediaCache setting is enabled, it will retrieve the titles from the cache. Otherwise, it will retrieve the titles directly from the database.
func Getentryalternatetitlesdirect(dbid *uint, isType uint) []syncops.DbstaticTwoStringOneInt {
	if dbid == nil {
		return nil
	}

	if config.GetSettingsGeneral().UseMediaCache {
		return GetCachedTwoStringArr(
			mtstrings.GetStringsMap(isType, logger.CacheMediaTitles),
			false,
			true,
		)
	}

	return Getrowssize[syncops.DbstaticTwoStringOneInt](
		false,
		mtstrings.GetStringsMap(isType, logger.DBCountDBTitlesDBID),
		mtstrings.GetStringsMap(isType, logger.DBDistinctDBTitlesDBID),
		dbid,
	)
}

// GetDbstaticTwoStringOneInt returns a slice of DbstaticTwoStringOneInt objects that match the given id.
// It filters the input slice to include only elements where Num equals the specified id.
func GetDbstaticTwoStringOneInt(
	s []syncops.DbstaticTwoStringOneInt,
	id uint,
) []syncops.DbstaticTwoStringOneInt {
	if len(s) == 0 {
		return nil
	}

	// Filter elements that match the ID
	var result []syncops.DbstaticTwoStringOneInt

	for elementIndex := range s {
		if s[elementIndex].Num == id {
			result = append(result, s[elementIndex])
		}
	}

	// Return nil if no matches found, otherwise return the filtered slice
	if len(result) == 0 {
		return nil
	}

	return result
}

// ExchangeImdbDB exchanges the imdb.db file with the freshly built
// imdbtemp.db. The temp file is validated before the live database is touched,
// and the live file is moved to imdb.db.bak (not deleted) so any failure during
// the swap restores it. The .bak is removed once the new database opened, so
// no extra ~GB copy is kept around.
func ExchangeImdbDB() {
	const (
		dbfile     = "./databases/imdb.db"
		dbfiletemp = "./databases/imdbtemp.db"
		dbfilebak  = "./databases/imdb.db.bak"
	)

	if dbMySQL {
		exchangeImdbMySQL(dbfiletemp)

		return
	}

	if !checkFile(dbfile) {
		return
	}

	if err := validateImdbDBFile(dbfiletemp); err != nil {
		logger.Logtype("error", 1).
			Str(logger.StrFile, dbfiletemp).
			Err(err).
			Msg("New imdb database not usable - keeping current one")

		return
	}

	readWriteMu.Lock()
	defer readWriteMu.Unlock()

	InvalidateImdbStmt()
	dbImdb.Close()

	os.Chmod(dbfile, 0o777)
	os.Remove(dbfilebak)

	if err := os.Rename(dbfile, dbfilebak); err != nil {
		logger.Logtype("error", 1).
			Str(logger.StrFile, dbfile).
			Str("target", dbfilebak).
			Err(err).
			Msg("Failed to back up imdb database - keeping current one")
		reopenImdbdb()

		return
	}

	if err := os.Rename(dbfiletemp, dbfile); err != nil {
		logger.Logtype("error", 1).
			Str(logger.StrFile, dbfiletemp).
			Str("target", dbfile).
			Err(err).
			Msg("Failed to rename database file - restoring previous imdb database")
		restoreImdbBackup(dbfile, dbfilebak)
		reopenImdbdb()

		return
	}

	if err := InitImdbdb(); err != nil {
		logger.Logtype("error", 1).
			Str(logger.StrFile, dbfile).
			Err(err).
			Msg("Failed to open new imdb database - restoring previous one")
		os.Rename(dbfile, dbfiletemp)
		restoreImdbBackup(dbfile, dbfilebak)
		reopenImdbdb()

		return
	}

	logger.Logtype("debug", 1).
		Str(logger.StrFile, dbfiletemp).
		Msg("File renamed")
	os.Remove(dbfilebak)
}

// validateImdbDBFile checks that path is a non-empty SQLite database with at
// least one imdb_titles row, so a failed/aborted import never replaces a
// working imdb.db.
func validateImdbDBFile(path string) error {
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}

	if fi.Size() == 0 {
		return fmt.Errorf("%s: empty file", path)
	}

	db, err := sqlx.Connect(
		"sqlite",
		logger.JoinStrings("file:", path, "?mode=ro&_pragma=busy_timeout(10000)"),
	)
	if err != nil {
		return fmt.Errorf("%s: open: %w", path, err)
	}
	defer db.Close()

	var hasRows bool

	if err := db.Get(&hasRows, "select exists(select 1 from imdb_titles)"); err != nil {
		return fmt.Errorf("%s: query imdb_titles: %w", path, err)
	}

	if !hasRows {
		return fmt.Errorf("%s: imdb_titles is empty", path)
	}

	return nil
}

func restoreImdbBackup(dbfile, dbfilebak string) {
	if err := os.Rename(dbfilebak, dbfile); err != nil {
		logger.Logtype("error", 2).
			Str(logger.StrFile, dbfilebak).
			Str("target", dbfile).
			Err(err).
			Msg("Failed to restore imdb database backup")
	}
}

func reopenImdbdb() {
	if err := InitImdbdb(); err != nil {
		logger.Logtype("error", 2).
			Err(err).
			Msg("Failed to reopen imdb database")
	}
}

// ChecknzbtitleC checks if the given nzbtitle matches the title or alternate title of the movie. It also allows checking for the movie title with the year before and after the given year.
func ChecknzbtitleC(movie *syncops.DbstaticTwoStringOneInt,
	nzbtitle string,
	allowpm1 bool,
	yearu uint16,
) bool {
	if strings.EqualFold(movie.Str1, nzbtitle) {
		return true
	}

	return ChecknzbtitleB(movie.Str1, movie.Str2, nzbtitle, allowpm1, yearu)
}
