package api

import (
	"context"
	"net/http"
	"strconv"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/importfeed"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
)

// The comics API (/api/comics), like the books': the database and list
// entries, the jobs of a comic group, searches and the download history.

const allowedjobscomicsstr = "rss,data,datafull,checkmissing,checkmissingflag,checkreachedflag,structure,searchmissingfull,searchmissinginc,searchupgradefull,searchupgradeinc,searchmissingfulltitle,searchmissinginctitle,searchupgradefulltitle,searchupgradeinctitle,clearhistory,feeds,refresh,refreshinc"

// @Summary      List comics (metadata)
// @Description  Returns the comics of the dbcomics table (metadata independent of lists), paginated, with the total count.
// @Tags         comics · data
// @Param        limit  query     int     false  "Rows per page (default 100, max 1000)"
// @Param        page   query     int     false  "Page number, starting at 1; only used together with limit"
// @Param        order  query     string  false  "Sort order: column names with optional asc/desc, e.g. 'id desc' or 'year desc, title'"
// @Param        apikey query     string  true   "API key: the webapikey setting from [general] in config.toml"
// @Success      200  {object}  Jsondatarows{data=[]database.Dbcomic}  "One page of rows and the total row count"
// @Failure      401  {object}  Jsonunauthorized  "Missing or wrong apikey"
// @Router       /api/comics [get].
func apiComicsDBList(ctx *gin.Context) {
	params := parsePaginationParams(ctx)
	boundPagination(&params)

	rows := database.Getdatarow[uint](false, "select count() from dbcomics")

	query := "select " + database.DbcomicColumns + " from dbcomics"
	if params.Order != "" {
		query = logger.JoinStrings(query, " order by ", params.Order)
	}

	if params.Limit > 0 {
		query = logger.JoinStrings(
			query,
			" limit ",
			itoa(int(params.Limit)),
			" offset ",
			itoa(int(params.Offset)),
		)
	}

	sendJSONResponse(
		ctx,
		http.StatusOK,
		database.StructscanT[database.Dbcomic](false, params.Limit, query),
		int(rows),
	)
}

// @Summary      List the comics of a list
// @Description  Returns the comic entries of one list, paginated, with the total count.
// @Tags         comics · data
// @Param        name   path      string  true   "Name of the list (case-insensitive), as configured in the media group"
// @Param        limit  query     int     false  "Rows per page; without it all rows are returned"
// @Param        page   query     int     false  "Page number, starting at 1; only used together with limit"
// @Param        order  query     string  false  "Sort order: column names with optional asc/desc, e.g. 'id desc' or 'year desc, title'"
// @Param        apikey query     string  true   "API key: the webapikey setting from [general] in config.toml"
// @Success      200  {object}  Jsondatarows{data=[]database.Comic}  "One page of rows and the total row count"
// @Failure      401  {object}  Jsonunauthorized  "Missing or wrong apikey"
// @Router       /api/comics/list/{name} [get].
func apiComicsListGet(ctx *gin.Context) {
	name, ok := getParamID(ctx, StrName)
	if !ok {
		return
	}

	params := parsePaginationParams(ctx)
	rows := database.Getdatarow[uint](
		false,
		"select count() from comics where listname = ? COLLATE NOCASE",
		&name,
	)

	query := "select id,created_at,updated_at,lastscan,blacklisted,quality_reached,quality_profile,missing,dont_upgrade,dont_search,listname,rootpath,dbcomic_id from comics where listname = ? COLLATE NOCASE"
	if params.Order != "" {
		query = logger.JoinStrings(query, " order by ", params.Order)
	}

	if params.Limit > 0 {
		query = logger.JoinStrings(
			query,
			" limit ",
			itoa(int(params.Limit)),
			" offset ",
			itoa(int(params.Offset)),
		)
	}

	sendJSONResponse(
		ctx,
		http.StatusOK,
		database.StructscanT[database.Comic](false, params.Limit, query, &name),
		int(rows),
	)
}

// @Summary      Remove a comic from a list
// @Description  Deletes one comic list entry and its file rows. Files on disk are not touched.
// @Tags         comics · data
// @Param        id     path      int     true   "comics (list entry) ID"
// @Param        apikey query     string  true   "API key: the webapikey setting from [general] in config.toml"
// @Success      200  {object}  Jsonsuccess  "Deleted"
// @Failure      401  {object}  Jsonunauthorized  "Missing or wrong apikey"
// @Failure      500  {object}  Jsonerror  "Deleting the files or the row failed"
// @Router       /api/comics/{id} [delete].
func apiComicDelete(ctx *gin.Context) {
	id, ok := getParamID(ctx, StrID)
	if !ok {
		return
	}

	if err := database.ExecNErr("DELETE FROM comic_files WHERE comic_id = ?", &id); err != nil {
		ctx.JSON(
			http.StatusInternalServerError,
			gin.H{"error": logger.JoinStrings("Failed to delete comic files: ", err.Error())},
		)

		return
	}

	if err := database.ExecNErr("DELETE FROM comics WHERE id = ?", &id); err != nil {
		ctx.JSON(
			http.StatusInternalServerError,
			gin.H{"error": logger.JoinStrings("Failed to delete comic: ", err.Error())},
		)

		return
	}

	ctx.JSON(http.StatusOK, gin.H{"success": true})
}

// @Summary      Refresh the metadata of one comic
// @Description  Queues a metadata refresh of one comic series (Comic Vine, AniList). Returns immediately; the work runs in the job queue.
// @Tags         comics · jobs
// @Param        id     path      int     true   "ID of the comic in the dbcomics table"
// @Param        apikey query     string  true   "API key: the webapikey setting from [general] in config.toml"
// @Success      200  {object}  Jsonstarted  "Queued as a background job"
// @Failure      400  {object}  Jsonbadrequest  "Invalid id"
// @Failure      401  {object}  Jsonunauthorized  "Missing or wrong apikey"
// @Failure      404  {object}  Jsonnotfound  "No media group has this entry"
// @Failure      409  {object}  Jsonconflict  "The job is already queued"
// @Failure      500  {object}  Jsonservererror  "The job could not be queued"
// @Router       /api/comics/refresh/{id} [get].
func apirefreshComic(c *gin.Context) {
	id := c.Param(logger.StrID)

	n, err := strconv.ParseUint(id, 10, 64)
	if err != nil {
		sendJSONError(c, http.StatusBadRequest, "invalid id")

		return
	}

	listname := database.Getdatarow[string](
		false,
		"SELECT listname FROM comics WHERE dbcomic_id = ? LIMIT 1",
		&id,
	)
	dispatchConfigFunc(
		c,
		mediaConfigForList(logger.StrComic, listname),
		logger.StrComic,
		logger.JoinStrings("Refresh Single Comic_", id),
		func(ctx context.Context, _ *config.MediaTypeConfig) error {
			return importfeed.RefreshComics(ctx, []uint{uint(n)})
		},
	)
}

// @Summary      Start a job for all comic groups
// @Description  Queues the given job for every comic media group (list jobs like feeds once per enabled list) and returns how many were started. Returns immediately; the work runs in the job queue.
// @Tags         comics · jobs
// @Param        job    path      string  true   "Job to start, one of: rss, data, datafull, checkmissing, checkmissingflag, checkreachedflag, structure, searchmissingfull, searchmissinginc, searchupgradefull, searchupgradeinc, searchmissingfulltitle, searchmissinginctitle, searchupgradefulltitle, searchupgradeinctitle, clearhistory, feeds, refresh, refreshinc"
// @Param        apikey query     string  true   "API key: the webapikey setting from [general] in config.toml"
// @Success      200  {object}  Jsonjobstarted  "'Job <job> started', or 'Nothing Done'"
// @Failure      400  {object}  Jsonbadrequest  "Job is not allowed for this media type"
// @Failure      401  {object}  Jsonunauthorized  "Missing or wrong apikey"
// @Failure      404  {object}  Jsonnotfound  "No configuration of this media type"
// @Failure      409  {object}  Jsonconflict  "The job is already queued"
// @Failure      500  {object}  Jsonservererror  "The job could not be queued"
// @Router       /api/comics/job/{job} [get].
func apiComicsAllJobs(c *gin.Context) {
	dispatchMediaAllJobs(
		c,
		mediaJobDispatchConfig{
			TypeName:    "comic",
			NamePrefix:  logger.StrComic,
			AllowedJobs: allowedjobscomicsstr,
		},
	)
}

// @Summary      Start a job for one comic group
// @Description  Queues the given job for one comic media group and returns how many were started. Returns immediately; the work runs in the job queue.
// @Tags         comics · jobs
// @Param        job    path      string  true   "Job to start, one of: rss, data, datafull, checkmissing, checkmissingflag, checkreachedflag, structure, searchmissingfull, searchmissinginc, searchupgradefull, searchupgradeinc, searchmissingfulltitle, searchmissinginctitle, searchupgradefulltitle, searchupgradeinctitle, clearhistory, feeds, refresh, refreshinc"
// @Param        name   path      string  true   "Media group name without type prefix, e.g. EN"
// @Param        apikey query     string  true   "API key: the webapikey setting from [general] in config.toml"
// @Success      200  {object}  Jsonjobstarted  "'Job <job> started', or 'Nothing Done'"
// @Failure      400  {object}  Jsonbadrequest  "Job is not allowed for this media type"
// @Failure      401  {object}  Jsonunauthorized  "Missing or wrong apikey"
// @Failure      404  {object}  Jsonnotfound  "Media group not found"
// @Failure      409  {object}  Jsonconflict  "The job is already queued"
// @Failure      500  {object}  Jsonservererror  "The job could not be queued"
// @Router       /api/comics/job/{job}/{name} [get].
func apiComicsJobs(c *gin.Context) {
	dispatchMediaJob(
		c,
		mediaJobDispatchConfig{
			TypeName:    "comic",
			NamePrefix:  logger.StrComic,
			AllowedJobs: allowedjobscomicsstr,
		},
	)
}

// @Summary      Preview the RSS releases of a comic group
// @Description  Reads the indexers' RSS feeds for one comic group and returns the accepted and denied releases. Nothing is downloaded.
// @Tags         comics · search
// @Param        group  path      string  true   "Media group name without type prefix, e.g. EN"
// @Param        apikey query     string  true   "API key: the webapikey setting from [general] in config.toml"
// @Success      200  {object}  Jsonresults  "Releases the indexers returned, split into accepted and denied with the reason"
// @Success      204  "Nothing Done - no media group or nothing to search (no body)"
// @Failure      401  {object}  Jsonunauthorized  "Missing or wrong apikey"
// @Failure      404  {object}  string  "failed with <search error> (plain JSON string)"
// @Router       /api/comics/rss/search/list/{group} [get].
func apiComicsRssSearchList(c *gin.Context) {
	rssPreviewGroup(c, logger.StrComic)
}

// @Summary      Search the releases of a comic entry
// @Description  Searches the indexers for one comic list entry and waits for the result: returns the accepted and denied releases with the reasons. download=true also downloads the best accepted release.
// @Tags         comics · search
// @Param        id             path      int     true   "comics (list entry) ID"
// @Param        searchByTitle  query     string  false  "true: also search by title"
// @Param        download       query     bool    false  "true: download the best accepted release"
// @Param        apikey         query     string  true   "API key: the webapikey setting from [general] in config.toml"
// @Success      200  {object}  Jsonresults  "Releases the indexers returned, split into accepted and denied with the reason"
// @Success      204  "Nothing Done - no media group or nothing to search (no body)"
// @Failure      400  {object}  Jsonbadrequest  "Invalid id"
// @Failure      401  {object}  Jsonunauthorized  "Missing or wrong apikey"
// @Failure      404  {object}  string  "failed with <search error> (plain JSON string)"
// @Router       /api/comics/search/list/{id} [get].
func apiComicsSearchList(c *gin.Context) {
	searchListEntry(c, logger.StrComic, "comics")
}

// @Summary      Search missing comics of a group
// @Description  Queues an incremental search for the missing comics of a comic group; accepted releases are downloaded. Returns immediately; the work runs in the job queue.
// @Tags         comics · search
// @Param        name   path      string  true   "Media group name, or the name of one of its lists (the whole group is processed)"
// @Param        apikey query     string  true   "API key: the webapikey setting from [general] in config.toml"
// @Success      200  {object}  Jsonsearchstarted  "Search queued; the text names the list"
// @Failure      401  {object}  Jsonunauthorized  "Missing or wrong apikey"
// @Failure      404  {object}  Jsonnotfound  "Media group or list not found"
// @Failure      409  {object}  Jsonconflict  "The job is already queued"
// @Failure      500  {object}  Jsonservererror  "The job could not be queued"
// @Router       /api/comics/search/missing/{name} [get].
func apiComicsSearchMissing(c *gin.Context) {
	listName := c.Param(StrName)
	dispatchNamedConfigJob(
		c,
		logger.StrComic,
		logger.StrComic,
		listName,
		logger.StrSearchMissingInc,
		logger.StrSearchMissingInc+"_",
		"Search",
		logger.JoinStrings("Search started for comic list ", listName),
	)
}

// @Summary      Clear the download history of a group or list
// @Description  Queues deleting the comic download history of a comic media group (or of one of its lists). Returns immediately; the work runs in the job queue.
// @Tags         comics · search
// @Param        name   path      string  true   "Media group name, or the name of one of its lists (the whole group is processed)"
// @Param        apikey query     string  true   "API key: the webapikey setting from [general] in config.toml"
// @Success      200  {object}  Jsonstarted  "Queued as a background job"
// @Failure      401  {object}  Jsonunauthorized  "Missing or wrong apikey"
// @Failure      404  {object}  Jsonnotfound  "Media group or list not found"
// @Failure      409  {object}  Jsonconflict  "The job is already queued"
// @Failure      500  {object}  Jsonservererror  "The job could not be queued"
// @Router       /api/comics/search/history/clear/{name} [get].
func apiComicsClearHistoryName(c *gin.Context) {
	dispatchClearHistory(c, logger.StrComic, logger.StrComic, c.Param(StrName))
}

// @Summary      Clear the download history of a comic
// @Description  Deletes all download history rows of one comic list entry, so its releases can be downloaded again. Returns the number of deleted rows.
// @Tags         comics · search
// @Param        id     path      int     true   "comics (list entry) ID"
// @Param        apikey query     string  true   "API key: the webapikey setting from [general] in config.toml"
// @Success      200  {object}  Jsoncount  "Number of deleted history rows"
// @Failure      401  {object}  Jsonunauthorized  "Missing or wrong apikey"
// @Failure      403  {object}  Jsonforbidden  "Database error"
// @Router       /api/comics/search/history/clearid/{id} [get].
func apiComicsClearHistoryID(c *gin.Context) {
	id, ok := getParamID(c, StrID)
	if !ok {
		return
	}

	inres, inerr := database.DeleteRow("comic_histories", "comic_id = ?", &id)
	handleDBInsertOrUpdate(c, inres, inerr, false)
}
