// Package comics implements the mediatype.Handler interface for comics and
// manga ([[media.comics]]). They work like books: a comic is an issue, volume
// or collected edition of a series, matched by the series and number in its
// file name.
package comics

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/comics"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/importfeed"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/mediatype"
	"github.com/Kellerman81/go_media_downloader/pkg/main/mediatype/mtstrings"
	"github.com/Kellerman81/go_media_downloader/pkg/main/scanner"
)

// handler implements mediatype.Handler for comics.
type handler struct {
	refreshFunc  mediatype.RefreshFunc
	dataFullFunc mediatype.DataFullFunc
}

var (
	// Handler is the singleton instance.
	Handler = &handler{}

	// StringsMap contains all comic-specific string mappings for SQL queries, cache names, etc.
	StringsMap = map[string]string{
		"CacheDBMedia":             "CacheDBComic",
		"DBCountDBMedia":           "select count() from dbcomics",
		"DBCacheDBMedia":           "select title, slug, comicvine_id, year, id from dbcomics",
		"CacheMedia":               "CacheComic",
		"DBCountMedia":             "select count() from comics",
		"DBCacheMedia":             "select lower(listname), dbcomic_id, id from comics",
		"CacheHistoryTitle":        "CacheHistoryTitleComic",
		"CacheHistoryUrl":          "CacheHistoryUrlComic",
		"DBHistoriesUrl":           "select distinct url from comic_histories",
		"DBHistoriesTitle":         "select distinct title from comic_histories",
		"DBCountHistoriesUrl":      "select count() from (select distinct url from comic_histories)",
		"DBCountHistoriesTitle":    "select count() from (select distinct title from comic_histories)",
		"CacheMediaTitles":         "CacheTitlesComic",
		"DBCountDBTitles":          "select count() from dbcomic_titles where title != ''",
		"DBCacheDBTitles":          "select title, slug, dbcomic_id from dbcomic_titles where title != ''",
		"CacheFiles":               "CacheFilesComic",
		"DBCountFiles":             "select count() from comic_files",
		"DBCacheFiles":             "select location from comic_files",
		"CacheUnmatched":           "CacheUnmatchedComic",
		"DBCountUnmatched":         "select count() from comic_file_unmatcheds where (last_checked > datetime('now','-'||?||' hours') or last_checked is null)",
		"DBRemoveUnmatched":        "delete from comic_file_unmatcheds where (last_checked < datetime('now','-'||?||' hours') and last_checked is not null)",
		"DBCacheUnmatched":         "select filepath from comic_file_unmatcheds where (last_checked > datetime('now','-'||?||' hours') or last_checked is null)",
		"DBCountFilesLocation":     "select count() from comic_files where location = ?",
		"TableUnmatched":           "comic_file_unmatcheds",
		"DBCountUnmatchedPath":     "select count() from comic_file_unmatcheds where filepath = ?",
		"DBCountDBTitlesDBID":      "select count() from (select distinct title, slug from dbcomic_titles where dbcomic_id = ? and title != '')",
		"DBDistinctDBTitlesDBID":   "select distinct title, slug, dbcomic_id from dbcomic_titles where dbcomic_id = ? and title != ''",
		"DBMediaTitlesID":          "select year, title, slug from dbcomics where id = ?",
		"DBFilesQuality":           "select 0, 0, 0, 0, 0, 0, 0 from comic_files where id = ?",
		"DBCountFilesByList":       "select count() from comic_files where comic_id in (select id from comics where listname = ? COLLATE NOCASE)",
		"DBLocationFilesByList":    "select location from comic_files where comic_id in (select id from comics where listname = ? COLLATE NOCASE)",
		"DBIDsFilesByLocation":     "select location, id, comic_id from comic_files",
		"DBCountFilesByMediaID":    "select count() from comic_files where comic_id = ?",
		"DBCountFilesByLocation":   "select count() from comic_files",
		"TableFiles":               "comic_files",
		"TableMedia":               "comics",
		"DBCountMediaByList":       "select count() from comics where listname = ? COLLATE NOCASE",
		"DBIDMissingMediaByList":   "select id,missing from comics where listname = ? COLLATE NOCASE",
		"DBUpdateMissing":          "update comics set missing = ? where id = ?",
		"DBListnameByMediaID":      "select listname from comics where id = ?",
		"DBRootPathFromMediaID":    "select rootpath from comics where id = ?",
		"DBDeleteFileByIDLocation": "delete from comic_files where comic_id = ? and location = ?",
		"DBCountHistoriesByTitle":  "select count() from comic_histories where title = ?",
		"DBCountHistoriesByUrl":    "select count() from comic_histories where url = ?",
		"DBLocationIDFilesByID":    "select location, id from comic_files where comic_id = ?",
		"DBFilePrioFilesByID":      "select location, comic_id, id, 0, 0, 0, 0, 0, 0, 0 from comic_files where comic_id = ?",
		"DBAudioFilePrioFilesByID": "select location, comic_id, id, coalesce(nullif(format, ''), extension, ''), 0, 0, 0 from comic_files where comic_id = ?",
		"UpdateMediaLastscan":      "update comics set lastscan = datetime('now','localtime') where id = ?",
		"DBQualityMediaByID":       "select quality_profile from comics where id = ?",
		"SearchGenSelect":          "select comics.quality_profile, comics.id ",
		"SearchGenTable":           " from comics inner join dbcomics on dbcomics.id=comics.dbcomic_id where ",
		"SearchGenMissing":         "comics.dont_search = 0 and comics.missing = 1 and comics.listname in (?",
		"SearchGenMissingEnd":      ")",
		"SearchGenReached":         "comics.dont_search = 0 and comics.dont_upgrade = 0 and quality_reached = 0 and missing = 0 and listname in (?",
		"SearchGenLastScan":        " and (comics.lastscan is null or comics.Lastscan < ?)",
		"SearchGenDate":            " and (dbcomics.publish_date < ? or dbcomics.publish_date is null)",
		"SearchGenOrder":           " order by comics.Lastscan asc",
		"DBIDUnmatchedPathList":    "select id from comic_file_unmatcheds where filepath = ? and listname = ? COLLATE NOCASE",
		"InsertUnmatched":          "Insert into comic_file_unmatcheds (parsed_data, listname, filepath, last_checked) values (?, ?, ?, datetime('now','localtime'))",
		"UpdateUnmatched":          "update comic_file_unmatcheds SET parsed_data = ?, last_checked = datetime('now','localtime') where id = ?",
		"GetRSSData":               "select comics.dont_search, comics.dont_upgrade, comics.listname, comics.quality_profile, dbcomics.title from comics inner join dbcomics ON dbcomics.id=comics.dbcomic_id where comics.id = ?",
		"GetOrganizeData":          "select dbcomic_id, rootpath, listname from comics where id = ?",
		"ClearHistoryByList":       "delete from comic_histories where comic_id in (Select id from comics where listname = ? COLLATE NOCASE)",
		"QueryMediaByList":         "select id, quality_reached, quality_profile from comics where listname = ? COLLATE NOCASE",
		"QueryMediaCountByList":    "select count() from comics where listname = ? COLLATE NOCASE",
		"UpdateQualityReached":     "update comics set quality_reached = ? where id = ?",
		"SelectRootpath":           "select rootpath from comics where id = ?",
		"InsertFile":               "insert into comic_files (location, filename, extension, quality_profile, comic_id, dbcomic_id) values (?, ?, ?, ?, ?, ?)",
		"UpdateMissingByID":        "update comics set missing = 0 where id = ?",
		"UpdateQualityReachedByID": "update comics set quality_reached = ? where id = ?",
		"DeleteUnmatchedByPath":    "delete from comic_file_unmatcheds where filepath = ?",
		"SelectRuntime":            "select page_count from dbcomics where id = ?",
		"InsertFileOrganize":       "insert into comic_files (location, filename, extension, quality_profile, comic_id, dbcomic_id) values (?, ?, ?, ?, ?, ?)",
		"UpdateMissingReached":     "update comics SET missing = 0, quality_reached = ? where id = ?",
	}
)

func init() {
	mediatype.Register(Handler)
	mtstrings.Register(config.MediaTypeComic, StringsMap)
}

// RegisterRefresh sets the refresh function for comics.
func RegisterRefresh(fn mediatype.RefreshFunc) {
	Handler.refreshFunc = fn
}

// RegisterDataFull sets the data full function for comics.
func RegisterDataFull(fn mediatype.DataFullFunc) {
	Handler.dataFullFunc = fn
}

// GetType returns the media type constant for comics.
func (*handler) GetType() uint {
	return config.MediaTypeComic
}

// GetCategoryName returns "comic".
func (*handler) GetCategoryName() string {
	return logger.StrComic
}

// GetTableName returns "comics".
func (*handler) GetTableName() string {
	return "comics"
}

// GetDBIDs finds the comic a file names: its series and number.
func (*handler) GetDBIDs(info *database.ParseInfo) error {
	info.DbcomicID = comicOfName(info)
	if info.DbcomicID == 0 {
		return logger.ErrNotFoundDbcomic
	}

	return nil
}

// comicOfName is the comic of the series and number in a file's name, else
// of its title; 0 none.
func comicOfName(m *database.ParseInfo) uint {
	name := comicName(m)

	n := comics.ParseName(name)
	if n.Title == "" {
		return 0
	}

	number := n.Number

	if id := database.FindDbcomic(new(logger.StringToSlugCached(n.Title)), &number); id != 0 {
		return id
	}

	return database.FindDbcomicByTitle(
		new(logger.StringToSlugCached(comics.ComicTitle(n.Title, number, n.Unit))),
	)
}

// comicName is the name a file's comic is found by: its ComicInfo.xml
// tags ("Saga #12 (2013)"), else its file name, else its title.
func comicName(m *database.ParseInfo) string {
	if m.ComicInfo && m.Title != "" {
		if m.Year > 0 {
			return logger.JoinStrings(m.Title, " (", strconv.Itoa(int(m.Year)), ")")
		}

		return m.Title
	}

	name := filepath.Base(m.File)
	if name == "" || name == "." {
		name = m.Title
	}

	return name
}

// GetDBIDsFull finds the comic of a file (its series and number) and its
// entry in the group's lists; an import with add_found adds it.
func (h *handler) GetDBIDsFull(
	m *database.ParseInfo,
	cfgp *config.MediaTypeConfig,
	allowSearchTitle bool,
	addFound bool,
) error {
	if m.DbcomicID == 0 && (m.File != "" || m.Title != "") {
		m.DbcomicID = comicOfName(m)
	}

	if m.DbcomicID == 0 && allowSearchTitle && addFound && cfgp.Name != "" {
		if listid := addFoundListID(cfgp); listid != -1 {
			m.DbcomicID = importfeed.AddFoundComic(context.Background(), comicName(m), cfgp, listid)
		}
	}

	if m.DbcomicID == 0 {
		return logger.ErrNotFoundDbcomic
	}

	// A pre-set entry still needs its ListID resolved.
	if m.ComicID != 0 {
		if m.ListID == -1 {
			m.ListID = database.GetMediaListIDGetListname(cfgp, &m.ComicID)
		}

		return nil
	}

	return h.findInLists(m, cfgp)
}

// addFoundListID is the list of the group's import with add_found that
// found comics go to; -1 without one.
func addFoundListID(cfgp *config.MediaTypeConfig) int {
	for dataImportIndex := range cfgp.DataImport {
		if cfgp.DataImport[dataImportIndex].AddFound && cfgp.DataImport[dataImportIndex].AddFoundList != "" {
			return cfgp.GetMediaListsEntryListID(cfgp.DataImport[dataImportIndex].AddFoundList)
		}
	}

	return -1
}

// findInLists attempts to locate a comic in configured media lists by its database ID.
func (*handler) findInLists(m *database.ParseInfo, cfgp *config.MediaTypeConfig) error {
	if m.ListID != -1 {
		database.Scanrowsdyn(
			false,
			"select id from comics where dbcomic_id = ? and listname = ? COLLATE NOCASE",
			&m.ComicID,
			&m.DbcomicID,
			&cfgp.Lists[m.ListID].Name,
		)
	}

	if m.ComicID == 0 && cfgp.Name != "" && m.ListID == -1 {
		for listIndex := range cfgp.Lists {
			if config.GetSettingsGeneral().UseMediaCache {
				m.ComicID = database.CacheOneStringTwoIntIndexFuncRet(
					logger.CacheComic,
					m.DbcomicID,
					cfgp.Lists[listIndex].Name,
				)
			} else {
				database.Scanrowsdyn(
					false,
					"select id from comics where listname = ? COLLATE NOCASE and dbcomic_id = ?",
					&m.ComicID,
					&cfgp.Lists[listIndex].Name,
					&m.DbcomicID,
				)
			}

			if m.ComicID != 0 {
				m.ListID = listIndex
				break
			}
		}
	}

	if m.ComicID == 0 {
		return logger.ErrNotFoundComic
	}

	if m.ListID == -1 {
		m.ListID = database.GetMediaListIDGetListname(cfgp, &m.ComicID)
	}

	return nil
}

// ValidateIDs checks if all required IDs are set for comics.
func (*handler) ValidateIDs(info *database.ParseInfo) bool {
	return info.ComicID != 0 && info.DbcomicID != 0
}

// SetTempID sets the temporary ID from ComicID.
func (*handler) SetTempID(info *database.ParseInfo) {
	info.TempID = info.ComicID
}

// SetDBID sets the DbcomicID field.
func (*handler) SetDBID(info *database.ParseInfo, dbid uint) {
	info.DbcomicID = dbid
}

// GetDBID returns the DbcomicID field.
func (*handler) GetDBID(info *database.ParseInfo) uint {
	return info.DbcomicID
}

// GetMediaID returns the ComicID.
func (*handler) GetMediaID(info *database.ParseInfo) uint {
	return info.ComicID
}

// SetMediaID sets the ComicID.
func (*handler) SetMediaID(info *database.ParseInfo, id uint) {
	info.ComicID = id
}

// GetListID retrieves the list ID for the comic.
func (*handler) GetListID(cfgp *config.MediaTypeConfig, info *database.ParseInfo) int {
	if info.ComicID != 0 {
		return database.GetMediaListIDGetListname(cfgp, &info.ComicID)
	}

	return -1
}

// ClearUntrustedID does nothing: comics have no trusted id.
func (h *handler) ClearUntrustedID(_ *apiexternal_v2.Nzbwithprio) {
	// Comics don't have a specific trust flag like IMDB/TVDB
	// Could be extended if needed
}

// SetNzbID sets the NzbcomicID field.
func (*handler) SetNzbID(entry *apiexternal_v2.Nzbwithprio, mediaid uint) {
	entry.NzbcomicID = mediaid
}

// SetEntryTempID sets the temp ID from NzbcomicID.
func (*handler) SetEntryTempID(entry *apiexternal_v2.Nzbwithprio) {
	entry.Info.TempID = entry.NzbcomicID
}

// PerformIDSearch executes a search - comics use query-based search only.
func (*handler) PerformIDSearch(
	_ context.Context,
	_ *config.IndexersConfig,
	_ *config.QualityConfig,
	_ *apiexternal_v2.Nzbwithprio,
	_ int,
	_ *apiexternal_v2.NzbSlice,
) error {
	// Comics don't support ID-based search like IMDB/TVDB
	// They use query-based search only
	return nil
}

// ClearUnmatchedCache removes the file from the comic unmatched cache.
func (*handler) ClearUnmatchedCache(fpath string) {
	database.SlicesCacheContainsDelete(logger.CacheUnmatchedComic, fpath)
}

// ShortenYearPattern returns true - comics shorten all patterns including year.
func (*handler) ShortenYearPattern() bool {
	return true
}

// GenerateIdentifier does nothing for comics - comics don't have episode identifiers.
func (h *handler) GenerateIdentifier(_ *database.ParseInfo, onlyIfEmpty bool) {
	// Comics don't have identifiers like series do
}

// GetSchedulerRssSeasons returns empty strings for comics - no RSS seasons jobs.
func (*handler) GetSchedulerRssSeasons(
	_ *config.SchedulerConfig,
	_ string,
) (string, string) {
	return "", ""
}

// GetSchedulerRssArtistsAuthors returns nothing: comics have no author searches.
func (*handler) GetSchedulerRssArtistsAuthors(
	_ *config.SchedulerConfig,
	_ string,
) (string, string) {
	return "", ""
}

// Refresh refreshes comic data.
func (h *handler) Refresh(ctx context.Context, cfgp *config.MediaTypeConfig, data any) error {
	if h.refreshFunc != nil {
		return h.refreshFunc(ctx, cfgp, data)
	}

	return nil
}

// DataFull performs full data refresh for comics.
func (h *handler) DataFull() {
	if h.dataFullFunc != nil {
		h.dataFullFunc()
	}
}

// SearchConfigByName returns nil, false for comics - config file search is not supported.
func (*handler) SearchConfigByName(
	_ string,
	_ *config.MediaListsConfig,
) (*config.ManualConfig, bool) {
	return nil, false
}

// RecordDownloadHistory records a comic download in the comic_histories table.
func (*handler) RecordDownloadHistory(
	nzb *apiexternal_v2.Nzbwithprio,
	targetPath string,
) (uint, error) {
	var (
		comicID, dbcomicID uint
		qualityProfile     string
	)

	if nzb.NzbcomicID != 0 {
		comicID = nzb.NzbcomicID
		database.Scanrowsdyn(
			false,
			"select quality_profile from comics where id = ?",
			&qualityProfile,
			&nzb.NzbcomicID,
		)
		database.Scanrowsdyn(
			false,
			"select dbcomic_id from comics where id = ?",
			&dbcomicID,
			&nzb.NzbcomicID,
		)
	}

	if comicID == 0 || dbcomicID == 0 {
		return 0, fmt.Errorf("record download history %q: %w", nzb.NZB.Title, logger.ErrNoID)
	}

	var indexerName string

	if nzb.NZB.Indexer != nil {
		indexerName = nzb.NZB.Indexer.Name
	}

	id, err := database.ExecNid(
		"Insert into comic_histories (title, url, target, indexer, downloaded_at, comic_id, dbcomic_id, quality_profile) VALUES (?, ?, ?, ?, datetime('now','localtime'), ?, ?, ?)",
		&nzb.NZB.Title,
		&nzb.NZB.DownloadURL,
		targetPath,
		&indexerName,
		&comicID,
		&dbcomicID,
		&qualityProfile,
	)
	if err != nil {
		return 0, err
	}

	return logger.Int64ToUint(id), nil
}

// GetDownloadTargetFolder returns the target folder name for a comic download.
// Returns the release title, else the parsed title.
func (*handler) GetDownloadTargetFolder(
	nzb *apiexternal_v2.Nzbwithprio,
	_ string,
) string {
	if nzb.NZB.Title != "" {
		return nzb.NZB.Title
	}

	if nzb.Info.Title != "" {
		return nzb.Info.Title
	}

	return ""
}

// FillSearchVar fills the search of a comic entry: its series with the
// number as releases name it ("Saga 012", "One Piece v03").
func (*handler) FillSearchVar(entry *apiexternal_v2.Nzbwithprio, mediaid uint) error {
	entry.NzbcomicID = mediaid
	if mediaid == 0 {
		return logger.ErrNotFoundDbcomic
	}

	var seriesName, number, unit string

	database.GetdatarowArgs(
		"select comics.dbcomic_id, comics.dont_search, comics.dont_upgrade, comics.listname, comics.quality_profile, dbcomics.year, dbcomics.title, dbcomics.series_name, dbcomics.number, dbcomics.unit from comics inner join dbcomics ON dbcomics.id=comics.dbcomic_id where comics.id = ?",
		&entry.NzbcomicID,
		&entry.Dbid,
		&entry.DontSearch,
		&entry.DontUpgrade,
		&entry.Listname,
		&entry.Quality,
		&entry.Info.Year,
		&entry.WantedTitle,
		&seriesName,
		&number,
		&unit,
	)

	if entry.Dbid == 0 {
		return logger.ErrNotFoundDbcomic
	}

	if entry.DontSearch {
		return logger.ErrDisabled
	}

	entry.SearchFor = SearchName(seriesName, number, unit)
	if entry.SearchFor == "" {
		entry.SearchFor = entry.WantedTitle
	}

	return nil
}

// SearchName is how releases name a comic: the series with the number,
// issues with three digits, volumes as v01 ("" without a series). Only the
// whole number is searched ("Wolverine 001" for 1MU, "Batman 000" for 0.5):
// releases write the rest in many ways, and the number check of each
// release decides. A negative number searches the series alone (an
// indexer reads "-1" as "without 1").
func SearchName(series, number, unit string) string {
	if series == "" {
		return ""
	}

	if number == "" || strings.HasPrefix(number, "-") {
		return series
	}

	i := 0
	for i < len(number) && number[i] >= '0' && number[i] <= '9' {
		i++
	}

	n, err := strconv.Atoi(number[:i])
	if err != nil {
		return logger.JoinStrings(series, " ", number)
	}

	switch unit {
	case "volume":
		return fmt.Sprintf("%s v%02d", series, n)
	case "chapter":
		return logger.JoinStrings(series, " ", number)
	}

	return fmt.Sprintf("%s %03d", series, n)
}

// GetNzbID returns the NzbcomicID field.
func (*handler) GetNzbID(entry *apiexternal_v2.Nzbwithprio) uint {
	return entry.NzbcomicID
}

// GetNzbIDP returns a pointer to the NzbcomicID field.
func (*handler) GetNzbIDP(entry *apiexternal_v2.Nzbwithprio) *uint {
	return &entry.NzbcomicID
}

// CheckMediaMatch checks if the entry's ComicID matches the source's NzbcomicID.
func (*handler) CheckMediaMatch(source, entry *apiexternal_v2.Nzbwithprio) bool {
	return source.NzbcomicID == entry.Info.ComicID
}

// GetUnwantedReason returns "unwanted Comic".
func (*handler) GetUnwantedReason() string {
	return "unwanted Comic"
}

// GetFoundID returns entry.Info.ComicID for logging.
func (*handler) GetFoundID(entry *apiexternal_v2.Nzbwithprio) uint {
	return entry.Info.ComicID
}

// ValidateRSSIDs validates DbcomicID and ComicID for RSS processing.
// Returns error reason string if invalid, empty string if valid.
func (*handler) ValidateRSSIDs(entry *apiexternal_v2.Nzbwithprio) string {
	if entry.Info.DbcomicID == 0 {
		return "unwanted DBComic"
	}

	if entry.Info.ComicID == 0 {
		return "unwanted Comic"
	}

	return ""
}

// SetRSSIDs sets entry.Dbid = DbcomicID, entry.NzbcomicID = ComicID.
func (*handler) SetRSSIDs(entry *apiexternal_v2.Nzbwithprio) {
	entry.Dbid = entry.Info.DbcomicID
	entry.NzbcomicID = entry.Info.ComicID
}

// GetRSSMediaID returns entry.Info.ComicID for getrssdata.
func (*handler) GetRSSMediaID(entry *apiexternal_v2.Nzbwithprio) uint {
	return entry.Info.ComicID
}

// CheckCorrectID never skips: releases carry no comic id.
// Returns true if IDs don't match (should skip), false if they match or can't compare.
func (*handler) CheckCorrectID(
	_, entry *apiexternal_v2.Nzbwithprio,
) (bool, string, string) {
	// Comics don't have a standard ID like IMDB/TVDB in NZB results
	// Releases carry no Comic Vine id to compare.
	return false, "", ""
}

// GetRuntimeBonus returns 0 - comics don't have runtime bonus.
func (h *handler) GetRuntimeBonus(_ *database.ParseInfo) int {
	return 0
}

// SkipMultipleFiles returns true - comics should be single files.
func (*handler) SkipMultipleFiles() bool {
	return true
}

// FillNotifyData fills notification data of a comic: title, year and its
// Comic Vine id.
func (h *handler) FillNotifyData(
	id *uint,
) (title, year, externalID, series, season, episode, identifier string, ok bool) {
	var c database.Dbcomic

	if c.GetDbcomicByIDP(id) != nil {
		return "", "", "", "", "", "", "", false
	}

	return c.Title, logger.IntToString(c.Year), c.ComicvineID, c.SeriesName, "", c.Number, "", true
}

// FillNamingData fills NamingData of a comic (Dbcomic: series, number,
// title, publisher, ...).
func (*handler) FillNamingData(
	dbid *uint,
	videofile string,
	_ *database.ParseInfo,
	data *mediatype.NamingData,
) (bool, bool) {
	if data.Dbcomic.GetDbcomicByIDP(dbid) != nil {
		return false, false
	}

	logger.Path(&data.Dbcomic.Title, false)
	logger.Path(&data.Dbcomic.SeriesName, false)

	data.TitleSource = filepath.Base(videofile)
	data.TitleSource = logger.Trim(data.TitleSource, '.')
	logger.Path(&data.TitleSource, false)
	logger.StringReplaceWithP(&data.TitleSource, '.', ' ')

	data.Title = data.TitleSource

	return false, true
}

// refreshListArgs returns the list-name bind arguments for cfgp, matching the
// "listname in (?" + cfgp.ListsQu + ")" placeholder count.
func refreshListArgs(cfgp *config.MediaTypeConfig) []any {
	args := make([]any, 0, len(cfgp.Lists))
	for listIndex := range cfgp.Lists {
		args = append(args, &cfgp.Lists[listIndex].Name)
	}

	return args
}

// GetRefreshIncData returns the 100 comics of the group's lists updated
// longest ago (dbcomic ids).
func (*handler) GetRefreshIncData(cfgp *config.MediaTypeConfig) any {
	if cfgp == nil || cfgp.ListsLen == 0 {
		return []uint(nil)
	}

	return database.GetrowsN[uint](
		false,
		100,
		logger.JoinStrings(
			"select distinct dbcomics.id from dbcomics inner join comics on comics.dbcomic_id = dbcomics.id where comics.listname in (?",
			cfgp.ListsQu,
			") order by dbcomics.updated_at asc limit 100",
		),
		refreshListArgs(cfgp)...,
	)
}

// GetRefreshFullData returns all comics of the group's lists (dbcomic ids).
func (*handler) GetRefreshFullData(cfgp *config.MediaTypeConfig) any {
	if cfgp == nil || cfgp.ListsLen == 0 {
		return []uint(nil)
	}

	args := refreshListArgs(cfgp)
	join := logger.JoinStrings("from dbcomics inner join comics on comics.dbcomic_id = dbcomics.id where comics.listname in (?", cfgp.ListsQu, ")")

	return database.GetrowsN[uint](
		false,
		database.Getdatarow[uint](false, logger.JoinStrings("select count(distinct dbcomics.id) ", join), args...),
		logger.JoinStrings("select distinct dbcomics.id ", join),
		args...,
	)
}

// GetSchedulerJobNames returns the job name pairs for comics scheduler configuration.
func (*handler) GetSchedulerJobNames() [][2]string {
	return [][2]string{
		{logger.StrSearchMissingInc, logger.StrSearchMissingInc},
		{logger.StrSearchMissingFull, logger.StrSearchMissingFull},
		{logger.StrSearchUpgradeInc, logger.StrSearchUpgradeInc},
		{logger.StrSearchUpgradeFull, logger.StrSearchUpgradeFull},
		{logger.StrSearchMissingIncTitle, logger.StrSearchMissingIncTitle},
		{logger.StrSearchMissingFullTitle, logger.StrSearchMissingFullTitle},
		{logger.StrSearchUpgradeIncTitle, logger.StrSearchUpgradeIncTitle},
		{logger.StrSearchUpgradeFullTitle, logger.StrSearchUpgradeFullTitle},
		{logger.StrRss, logger.StrRss},
		{logger.StrDataFull, logger.StrDataFull},
		{logger.StrStructure, logger.StrStructure},
		{logger.StrFeeds, logger.StrFeeds},
		{logger.StrCheckMissing, logger.StrCheckMissing},
		{logger.StrCheckMissingFlag, logger.StrCheckMissingFlag},
		{logger.StrUpgradeFlag, logger.StrUpgradeFlag},
		{"refreshcomicsfull", "refresh"},
		{"refreshcomicsinc", "refreshinc"},
	}
}

// CleanupAfterRemove handles cleanup after a comic file is removed.
func (*handler) CleanupAfterRemove(
	folder, rootpath, pathCfgName string,
	walkCleanupFn func(string),
	_ func(),
) error {
	if pathCfgName == "" {
		return logger.ErrPathTemplateNotFound
	}

	if !scanner.CheckFileExist(folder) {
		return logger.ErrNotFound
	}

	walkCleanupFn(rootpath)

	return nil
}

// MoveOtherFilesAfterOrganize handles moving additional files after main comic is organized.
func (*handler) MoveOtherFilesAfterOrganize(params *mediatype.MoveOtherFilesParams) error {
	if params.PathCfgName == "" {
		return logger.ErrPathTemplateNotFound
	}

	if !scanner.CheckFileExist(params.Folder) {
		return logger.ErrNotFound
	}

	params.WalkCleanupFn(params.Rootpath, params.TargetPath, params.Filename)
	params.NotifyFn()
	params.CleanupFolderFn()

	return nil
}

// CheckExtensions validates if a file extension is allowed for comics
// (allowed_comic_extensions, else .cbz, .cbr, .cb7, .pdf, .epub).
func (h *handler) CheckExtensions(pathcfg *config.PathsConfig, ext string) (bool, bool) {
	return mediatype.CheckComicExtensions(pathcfg, ext)
}

// SupportsIDSearch returns false - comics use query-based search only (no IMDB/TVDB).
func (*handler) SupportsIDSearch() bool { return false }

// SupportsSeasonSearch returns false - comics don't have season/episode structure.
func (*handler) SupportsSeasonSearch() bool { return false }

// RequiresYearCheck returns false - comics don't require strict year matching.
func (*handler) RequiresYearCheck() bool { return false }

// HasSearchID returns false - comics use query-based search only (no standard ID in NZB results).
func (*handler) HasSearchID(_ *apiexternal_v2.Nzbwithprio) bool { return false }

// SupportsAbsoluteEpisode returns false - comics don't have episode structure.
func (*handler) SupportsAbsoluteEpisode() bool { return false }

// HandleRSSListID does nothing for comics - list ID is determined by comic lookup.
func (*handler) HandleRSSListID(_ *apiexternal_v2.Nzbwithprio, _ int) {}

// SupportsVideoFile returns false - comics use ecomic files, not video.
func (*handler) SupportsVideoFile() bool { return false }

// GetRuntimeMultiplier returns 1 - comics are single items.
func (*handler) GetRuntimeMultiplier(_ *database.ParseInfo) int { return 1 }

// ShouldCheckOldFilePriority returns false - comics don't check file priority.
func (*handler) ShouldCheckOldFilePriority() bool { return false }

// HasConfiguredExtensions returns true: comics always have extensions (the
// default ones without a configured list).
func (*handler) HasConfiguredExtensions(_ *config.PathsConfig) bool {
	return true
}

// IsExternalIDImdb returns false - comics don't use IMDB.
func (*handler) IsExternalIDImdb() bool { return false }

// UsesGroupedFileProcessing returns false - comics are processed individually.
func (*handler) UsesGroupedFileProcessing() bool { return false }

// GetCacheUnmatchedKey returns the cache key for unmatched comics.
func (*handler) GetCacheUnmatchedKey() string { return logger.CacheUnmatchedComic }

// GetCacheFilesKey returns the cache key for comic files.
func (*handler) GetCacheFilesKey() string { return logger.CacheFilesComic }

// UsesListNameAsQualityProfile returns false - comics use quality config name.
func (*handler) UsesListNameAsQualityProfile() bool { return false }

// GetStringsMap returns a comic-specific string for the given key.
func (*handler) GetStringsMap(key string) string {
	return StringsMap[key]
}
