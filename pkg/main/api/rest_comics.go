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
// @Description  The comics of the database (dbcomics), paged.
// @Tags         comics · data
// @Param        limit  query     int     false  "Rows per page"
// @Param        page   query     int     false  "Page"
// @Param        order  query     string  false  "Order by"
// @Param        apikey query     string  true   "API key: the webapikey setting from [general] in config.toml"
// @Success      200  {object}  object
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
		query = logger.JoinStrings(query, " limit ", itoa(int(params.Limit)), " offset ", itoa(int(params.Offset)))
	}

	sendJSONResponse(
		ctx,
		http.StatusOK,
		database.StructscanT[database.Dbcomic](false, params.Limit, query),
		int(rows),
	)
}

// @Summary      List the comics of a list
// @Description  The list entries (comics) of a list, paged.
// @Tags         comics · data
// @Param        name   path      string  true   "List name"
// @Param        apikey query     string  true   "API key: the webapikey setting from [general] in config.toml"
// @Success      200  {object}  object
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
		query = logger.JoinStrings(query, " limit ", itoa(int(params.Limit)), " offset ", itoa(int(params.Offset)))
	}

	sendJSONResponse(
		ctx,
		http.StatusOK,
		database.StructscanT[database.Comic](false, params.Limit, query, &name),
		int(rows),
	)
}

// @Summary      Delete a comic entry
// @Description  Removes a list entry (comic) and its file rows; the files stay on disk.
// @Tags         comics · data
// @Param        id     path      int     true   "Comic entry id"
// @Param        apikey query     string  true   "API key: the webapikey setting from [general] in config.toml"
// @Success      200  {object}  object
// @Failure      401  {object}  Jsonunauthorized  "Missing or wrong apikey"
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

// @Summary      Refresh a comic
// @Description  Looks the series of a comic (dbcomic id) up again on Comic Vine and AniList.
// @Tags         comics · jobs
// @Param        id     path      int     true   "dbcomic id"
// @Param        apikey query     string  true   "API key: the webapikey setting from [general] in config.toml"
// @Success      200  {object}  object
// @Failure      401  {object}  Jsonunauthorized  "Missing or wrong apikey"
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

// @Summary      Run a job for all comic groups
// @Tags         comics · jobs
// @Param        job    path      string  true   "Job"
// @Param        apikey query     string  true   "API key: the webapikey setting from [general] in config.toml"
// @Success      200  {object}  object
// @Failure      401  {object}  Jsonunauthorized  "Missing or wrong apikey"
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

// @Summary      Run a job for a comic group
// @Tags         comics · jobs
// @Param        job    path      string  true   "Job"
// @Param        name   path      string  true   "Media group name"
// @Param        apikey query     string  true   "API key: the webapikey setting from [general] in config.toml"
// @Success      200  {object}  object
// @Failure      401  {object}  Jsonunauthorized  "Missing or wrong apikey"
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
// @Tags         comics · search
// @Param        group  path      string  true   "Media group name"
// @Param        apikey query     string  true   "API key: the webapikey setting from [general] in config.toml"
// @Success      200  {object}  object
// @Failure      401  {object}  Jsonunauthorized  "Missing or wrong apikey"
// @Router       /api/comics/rss/search/list/{group} [get].
func apiComicsRssSearchList(c *gin.Context) {
	rssPreviewGroup(c, logger.StrComic)
}

// @Summary      Search the releases of a comic entry
// @Tags         comics · search
// @Param        id     path      int     true   "Comic entry id"
// @Param        apikey query     string  true   "API key: the webapikey setting from [general] in config.toml"
// @Success      200  {object}  object
// @Failure      401  {object}  Jsonunauthorized  "Missing or wrong apikey"
// @Router       /api/comics/search/list/{id} [get].
func apiComicsSearchList(c *gin.Context) {
	searchListEntry(c, logger.StrComic, "comics")
}

// @Summary      Search the missing comics of a group
// @Tags         comics · search
// @Param        name   path      string  true   "Media group or list name"
// @Param        apikey query     string  true   "API key: the webapikey setting from [general] in config.toml"
// @Success      200  {object}  object
// @Failure      401  {object}  Jsonunauthorized  "Missing or wrong apikey"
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

// @Summary      Clear the download history of a comic group
// @Tags         comics · search
// @Param        name   path      string  true   "Media group or list name"
// @Param        apikey query     string  true   "API key: the webapikey setting from [general] in config.toml"
// @Success      200  {object}  object
// @Failure      401  {object}  Jsonunauthorized  "Missing or wrong apikey"
// @Router       /api/comics/search/history/clear/{name} [get].
func apiComicsClearHistoryName(c *gin.Context) {
	dispatchClearHistory(c, logger.StrComic, logger.StrComic, c.Param(StrName))
}

// @Summary      Clear the download history of a comic entry
// @Tags         comics · search
// @Param        id     path      int     true   "Comic entry id"
// @Param        apikey query     string  true   "API key: the webapikey setting from [general] in config.toml"
// @Success      200  {object}  object
// @Failure      401  {object}  Jsonunauthorized  "Missing or wrong apikey"
// @Router       /api/comics/search/history/clearid/{id} [get].
func apiComicsClearHistoryID(c *gin.Context) {
	id, ok := getParamID(c, StrID)
	if !ok {
		return
	}

	inres, inerr := database.DeleteRow("comic_histories", "comic_id = ?", &id)
	handleDBInsertOrUpdate(c, inres, inerr, false)
}
