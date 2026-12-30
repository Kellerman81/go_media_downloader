package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/searcher"
	"github.com/Kellerman81/go_media_downloader/pkg/main/utils"
	"github.com/Kellerman81/go_media_downloader/pkg/main/worker"
	"github.com/gin-gonic/gin"
)

// mediaJobDispatchConfig holds the per-media-type parameters that vary across
// the otherwise-identical movies/series/books/audiobooks/music job-dispatch
// endpoints (apimoviesAllJobs/apimoviesJobs, apiseriesAllJobs/apiseriesJobs,
// apiBooksAllJobs/apiBooksJobs, apiAudiobooksAllJobs/apiAudiobooksJobs,
// apiMusicAllJobs/apiMusicJobs).
type mediaJobDispatchConfig struct {
	// TypeName is the singular media type name used in log messages,
	// e.g. "book", "audiobook", "music".
	TypeName string
	// NamePrefix is the config key prefix without the trailing underscore
	// (e.g. logger.StrMovie, logger.StrSerie, logger.StrBook, "music"); a
	// config belongs to this media type when its NamePrefix starts with
	// NamePrefix+"_".
	NamePrefix string
	// AllowedJobs is the comma-separated allowlist passed to validateJobParam.
	AllowedJobs string
}

// sendDispatchError reports a failed worker.Dispatch: 409 when the job is
// already queued (or was submitted within the duplicate window), 500 otherwise.
func sendDispatchError(c *gin.Context, err error) {
	if errors.Is(err, worker.ErrNotQueued) {
		sendJSONError(
			c,
			http.StatusConflict,
			logger.JoinStrings("Job already queued: ", err.Error()),
		)

		return
	}

	sendJSONError(
		c,
		http.StatusInternalServerError,
		logger.JoinStrings("Job not started: ", err.Error()),
	)
}

// findMediaConfigByName resolves a media config of one type by its configured
// name: exact key first, then a case-insensitive match on the name.
func findMediaConfigByName(prefix, name string) *config.MediaTypeConfig {
	if cfgp := config.GetSettingsMedia(logger.JoinStrings(prefix, "_", name)); cfgp != nil {
		return cfgp
	}

	var found *config.MediaTypeConfig

	config.RangeSettingsMediaBreak(func(_ string, media *config.MediaTypeConfig) bool {
		if strings.HasPrefix(media.NamePrefix, logger.JoinStrings(prefix, "_")) &&
			strings.EqualFold(media.Name, name) {
			found = media
			return true
		}

		return false
	})

	return found
}

// findMediaConfigByList returns the config of one media type that owns the
// list listname (case-insensitive) together with the list's configured name.
func findMediaConfigByList(prefix, listname string) (*config.MediaTypeConfig, string) {
	if listname == "" {
		return nil, ""
	}

	var (
		found *config.MediaTypeConfig
		name  string
	)

	config.RangeSettingsMediaBreak(func(_ string, media *config.MediaTypeConfig) bool {
		if !strings.HasPrefix(media.NamePrefix, logger.JoinStrings(prefix, "_")) {
			return false
		}

		if idx := media.GetMediaListsEntryListID(listname); idx != -1 {
			found = media
			name = media.Lists[idx].Name

			return true
		}

		return false
	})

	return found, name
}

// mediaConfigForList returns the config of one media type owning listname,
// falling back to the first config of that type; nil when there is none.
func mediaConfigForList(prefix, listname string) *config.MediaTypeConfig {
	if cfgp, _ := findMediaConfigByList(prefix, listname); cfgp != nil {
		return cfgp
	}

	var first *config.MediaTypeConfig

	config.RangeSettingsMediaBreak(func(_ string, media *config.MediaTypeConfig) bool {
		if strings.HasPrefix(media.NamePrefix, logger.JoinStrings(prefix, "_")) {
			first = media
			return true
		}

		return false
	})

	return first
}

// dispatchConfigFunc dispatches fn for cfgp on the Feeds queue under name and
// writes the response; 404 when cfgp is nil.
func dispatchConfigFunc(
	c *gin.Context,
	cfgp *config.MediaTypeConfig,
	typeName, name string,
	fn func(context.Context, *config.MediaTypeConfig) error,
) {
	if cfgp == nil {
		sendNotFound(c, logger.JoinStrings("No ", typeName, " configuration found"))

		return
	}

	if err := worker.Dispatch(name, func(_ uint32, ctx context.Context) error {
		return fn(ctx, cfgp)
	}, "Feeds"); err != nil {
		sendDispatchError(c, err)

		return
	}

	sendSuccess(c, StrStarted)
}

// dispatchConfigFuncAll dispatches fn once per config of one media type, with
// the config name appended to name so the dispatches don't collide.
func dispatchConfigFuncAll(
	c *gin.Context,
	prefix, typeName, name string,
	fn func(context.Context, *config.MediaTypeConfig) error,
) {
	var (
		foundConfigs, started int
		firstErr              error
	)

	config.RangeSettingsMedia(func(_ string, media *config.MediaTypeConfig) error {
		if !strings.HasPrefix(media.NamePrefix, logger.JoinStrings(prefix, "_")) {
			return nil
		}

		foundConfigs++

		cfgp := media
		if err := worker.Dispatch(
			logger.JoinStrings(name, "_", cfgp.NamePrefix),
			func(_ uint32, ctx context.Context) error {
				return fn(ctx, cfgp)
			},
			"Feeds",
		); err != nil {
			if firstErr == nil {
				firstErr = err
			}

			return nil
		}

		started++

		return nil
	})

	if foundConfigs == 0 {
		sendNotFound(c, logger.JoinStrings("No ", typeName, " configuration found"))

		return
	}

	sendDispatchResult(c, StrStarted, started, firstErr)
}

// parseUintParam parses the uint path parameter name; writes a 400 and
// returns false when it is missing or not a number.
func parseUintParam(c *gin.Context, name string) (uint, bool) {
	v, err := strconv.ParseUint(c.Param(name), 10, 32)
	if err != nil {
		sendBadRequest(c, logger.JoinStrings("Invalid ", name))

		return 0, false
	}

	return uint(v), true
}

// dispatchClearHistory dispatches the clearhistory job for name, which is
// either a media config name (all its lists) or a list name (that list only).
func dispatchClearHistory(c *gin.Context, prefix, typeName, name string) {
	var listname string

	media := findMediaConfigByName(prefix, name)
	if media == nil {
		media, listname = findMediaConfigByList(prefix, name)
	}

	if media == nil {
		sendNotFound(c, logger.JoinStrings(typeName, " configuration or list ", name, " not found"))

		return
	}

	cfgpstr := media.NamePrefix

	jobname := logger.JoinStrings(logger.StrClearHistory+"_", cfgpstr)
	if listname != "" {
		jobname = logger.JoinStrings(jobname, "_", listname)
	}

	if err := worker.Dispatch(jobname, func(key uint32, ctx context.Context) error {
		return utils.SingleJobs(ctx, logger.StrClearHistory, cfgpstr, listname, true, key)
	}, "Data"); err != nil {
		sendDispatchError(c, err)

		return
	}

	sendSuccess(c, StrStarted)
}

// dispatchNamedConfigJob dispatches a per-config job for the config named
// name (or, failing that, the config owning the list named name) and writes
// the response.
func dispatchNamedConfigJob(
	c *gin.Context,
	prefix, typeName, name, job, jobnamePrefix, queue, successMsg string,
) {
	media := findMediaConfigByName(prefix, name)
	if media == nil {
		media, _ = findMediaConfigByList(prefix, name)
	}

	if media == nil {
		sendNotFound(c, logger.JoinStrings(typeName, " configuration or list ", name, " not found"))

		return
	}

	cfgpstr := media.NamePrefix
	if err := worker.Dispatch(
		logger.JoinStrings(jobnamePrefix, cfgpstr),
		func(key uint32, ctx context.Context) error {
			return utils.SingleJobs(ctx, job, cfgpstr, "", true, key)
		},
		queue,
	); err != nil {
		sendDispatchError(c, err)

		return
	}

	sendSuccess(c, successMsg)
}

// mediaJobQueue returns the worker queue a job is dispatched to.
func mediaJobQueue(job string) string {
	switch job {
	case logger.StrSearchMissingFull,
		logger.StrSearchMissingInc,
		logger.StrSearchUpgradeFull,
		logger.StrSearchUpgradeInc,
		logger.StrSearchMissingFullTitle,
		logger.StrSearchMissingIncTitle,
		logger.StrSearchUpgradeFullTitle,
		logger.StrSearchUpgradeIncTitle:
		return "Search"
	case logger.StrRss, logger.StrRssSeasons, logger.StrRssSeasonsAll:
		return "RSS"
	case logger.StrFeeds, "refresh", "refreshinc":
		return "Feeds"
	default:
		return "Data"
	}
}

// dispatchMediaJobsForConfig dispatches one job for one media config. Per-list
// jobs (feeds, checkmissing, checkmissingflag, checkreachedflag) are dispatched
// once per enabled list. The job name always contains the config (and list)
// so that the same operation on different configs/lists is not rejected by
// worker.Dispatch's duplicate detection. Only plain strings are captured by
// the job closures - never the request's gin.Context, which gin recycles once
// the handler returns.
func dispatchMediaJobsForConfig(
	job, typeName string,
	media *config.MediaTypeConfig,
) (int, error) {
	cfgpstr := media.NamePrefix
	queue := mediaJobQueue(job)

	switch job {
	case "":
		return 0, nil

	case logger.StrFeeds,
		logger.StrCheckMissing,
		logger.StrCheckMissingFlag,
		logger.StrReachedFlag:
		var (
			started  int
			firstErr error
		)

		for idxi := range media.Lists {
			if !media.Lists[idxi].Enabled || media.Lists[idxi].CfgList == nil ||
				!media.Lists[idxi].CfgList.Enabled {
				logger.Logtype("debug", 1).
					Str("list", media.Lists[idxi].Name).
					Msg(logger.JoinStrings("Skipping disabled ", typeName, " list"))

				continue
			}

			listname := media.Lists[idxi].Name

			logger.Logtype("debug", 1).
				Str("job", job).
				Str("list", listname).
				Str("queue", queue).
				Msg(logger.JoinStrings("Dispatching ", typeName, " job"))

			if err := worker.Dispatch(
				logger.JoinStrings(job, "_", cfgpstr, "_", listname),
				func(key uint32, ctx context.Context) error {
					return utils.SingleJobs(ctx, job, cfgpstr, listname, true, key)
				},
				queue,
			); err != nil {
				if firstErr == nil {
					firstErr = err
				}

				continue
			}

			started++
		}

		if started == 0 && firstErr == nil {
			logger.Logtype("warn", 1).
				Str("job", job).
				Str("media", cfgpstr).
				Int("total_lists", len(media.Lists)).
				Msg(logger.JoinStrings("No enabled ", typeName, " lists found to dispatch job"))
		}

		return started, firstErr

	default:
		// refresh/refreshinc run unforced so they honour SchedulerDisabled, as before.
		force := job != "refresh" && job != "refreshinc"
		if err := worker.Dispatch(
			logger.JoinStrings(job, "_", cfgpstr),
			func(key uint32, ctx context.Context) error {
				return utils.SingleJobs(ctx, job, cfgpstr, "", force, key)
			},
			queue,
		); err != nil {
			return 0, err
		}

		return 1, nil
	}
}

// sendDispatchResult writes the response for a job endpoint after dispatching.
func sendDispatchResult(c *gin.Context, successMsg string, started int, err error) {
	switch {
	case started > 0:
		sendSuccess(c, successMsg)
	case err != nil:
		sendDispatchError(c, err)
	default:
		sendSuccess(c, StrNothingDone)
	}
}

// dispatchJobAllConfigs dispatches job for every config of one media type
// (prefix without the trailing underscore) and writes the response.
func dispatchJobAllConfigs(c *gin.Context, prefix, typeName, job, successMsg string) {
	var (
		foundConfigs, started int
		firstErr              error
	)

	config.RangeSettingsMedia(func(_ string, media *config.MediaTypeConfig) error {
		if !strings.HasPrefix(media.NamePrefix, logger.JoinStrings(prefix, "_")) {
			return nil
		}

		foundConfigs++

		logger.Logtype("debug", 2).
			Str("job", job).
			Str("media", media.NamePrefix).
			Int("lists", len(media.Lists)).
			Msg(logger.JoinStrings("Processing ", typeName, " media config"))

		n, err := dispatchMediaJobsForConfig(job, typeName, media)

		started += n

		if err != nil && firstErr == nil {
			firstErr = err
		}

		return nil
	})

	if foundConfigs == 0 {
		logger.Logtype("warn", 1).
			Str("job", job).
			Msg(logger.JoinStrings("No ", typeName, " media configurations found"))
		sendNotFound(c, logger.JoinStrings("No ", typeName, " media configurations found"))

		return
	}

	sendDispatchResult(c, successMsg, started, firstErr)
}

// dispatchMediaAllJobs implements the shared "start a job for every
// configuration of one media type" endpoint body.
func dispatchMediaAllJobs(c *gin.Context, mt mediaJobDispatchConfig) {
	jobParam := c.Param(StrJobLower)
	if !validateJobParam(jobParam, mt.AllowedJobs) {
		sendJSONError(
			c,
			http.StatusBadRequest,
			logger.JoinStrings("Job ", jobParam, " not allowed!"),
		)

		return
	}

	dispatchJobAllConfigs(
		c,
		mt.NamePrefix,
		mt.TypeName,
		jobParam,
		logger.JoinStrings("Job ", jobParam, " started"),
	)
}

// dispatchMediaJob implements the shared "start a job for one named
// configuration" endpoint body.
func dispatchMediaJob(c *gin.Context, mt mediaJobDispatchConfig) {
	jobParam := c.Param(StrJobLower)
	if !validateJobParam(jobParam, mt.AllowedJobs) {
		sendJSONError(
			c,
			http.StatusBadRequest,
			logger.JoinStrings("Job ", jobParam, " not allowed!"),
		)

		return
	}

	name := c.Param(StrName)

	media := findMediaConfigByName(mt.NamePrefix, name)
	if media == nil {
		sendNotFound(c, logger.JoinStrings(mt.TypeName, " configuration ", name, " not found"))

		return
	}

	started, err := dispatchMediaJobsForConfig(jobParam, mt.TypeName, media)
	sendDispatchResult(c, logger.JoinStrings("Job ", jobParam, " started"), started, err)
}

// searchListEntry searches the indexers for the list entry in the id path
// parameter - a row of table (albums, books, audiobooks) - and answers with
// the accepted and denied releases; download=true also downloads the best
// accepted one. 204 means no media group of prefix has the entry's list.
func searchListEntry(c *gin.Context, prefix, table string) {
	id, ok := parseUintParam(c, logger.StrID)
	if !ok {
		return
	}

	listname := database.Getdatarow[string](
		false,
		logger.JoinStrings("select listname from ", table, " where id = ?"),
		&id,
	)

	media, _ := findMediaConfigByList(prefix, listname)
	if media == nil {
		sendJSONError(c, http.StatusNoContent, StrNothingDone)

		return
	}

	titlesearch := queryFlag(c, "searchByTitle", false)

	results := searcher.NewSearcher(media, nil, "", nil)
	defer results.Close()

	choice := searchTitlesParam(c)
	choice.apply(results)

	if err := results.MediaSearch(
		context.Background(),
		media,
		id,
		titlesearch,
		false,
		false,
	); err != nil {
		c.JSON(http.StatusNotFound, logger.JoinStrings("failed with ", err.Error()))

		return
	}

	if queryFlag(c, "download", false) {
		results.Download()
	}

	c.JSON(http.StatusOK, gin.H{"accepted": results.Accepted, "denied": results.Denied})
}

// rssPreviewGroup reads the indexers' RSS feeds for the media group of
// prefix named in the group path parameter and answers with the accepted and
// denied releases, without downloading.
func rssPreviewGroup(c *gin.Context, prefix string) {
	media := findMediaConfigByName(prefix, c.Param("group"))
	if media == nil {
		sendJSONError(c, http.StatusNoContent, StrNothingDone)

		return
	}

	results := searcher.NewSearcher(media, media.CfgQuality, logger.StrRss, nil)
	defer results.Close()

	if err := results.SearchRSS(
		context.Background(),
		media,
		media.CfgQuality,
		false,
		false,
	); err != nil {
		c.JSON(http.StatusNotFound, logger.JoinStrings("failed with ", err.Error()))

		return
	}

	c.JSON(http.StatusOK, gin.H{"accepted": results.Accepted, "denied": results.Denied})
}

// maxSearchTitles caps the titles of one manual search.
const maxSearchTitles = 20

// searchTitleChoice are the titles a manual search queries after the ID
// search: the chosen ones (the repeatable titles parameter, at most
// maxSearchTitles) or, with allTitles=true, the title and all alternate
// titles.
type searchTitleChoice struct {
	titles []string
	all    bool
}

func searchTitlesParam(c *gin.Context) searchTitleChoice {
	titles := c.QueryArray("titles")
	if len(titles) > maxSearchTitles {
		titles = titles[:maxSearchTitles]
	}

	return searchTitleChoice{titles: titles, all: queryFlag(c, "allTitles", false)}
}

// apply sets the choice on a searcher.
func (t *searchTitleChoice) apply(s *searcher.ConfigSearcher) {
	s.SetSearchTitles(t.titles)
	s.SetSearchAllTitles(t.all)
}

// queryFlag reads an on/off query parameter (true/yes/on/1, false/no/off/0);
// def when it is missing or not one of those.
func queryFlag(c *gin.Context, name string, def bool) bool {
	switch strings.ToLower(strings.TrimSpace(c.Query(name))) {
	case "true", "yes", "on", "1":
		return true
	case "false", "no", "off", "0":
		return false
	}

	return def
}

// StartPictureGameJobs runs the photo and game jobs once shortly after the
// start, through the job queue; their schedules first run after a whole
// interval (hours for the scans).
func StartPictureGameJobs() {
	items := []struct {
		name, job, queue string
		delay            time.Duration
		on               func() bool
	}{
		{
			"Scan Photos",
			photoScanJob,
			worker.QueueData,
			time.Minute,
			func() bool { return len(config.GetSettingsPictureAll()) > 0 },
		},
		{
			"Scan Games",
			gameScanJob,
			worker.QueueData,
			2 * time.Minute,
			func() bool { return len(config.GetSettingsGameAll()) > 0 },
		},
		{
			"Games: Downloads and Covers", gameDownloadsJob, worker.QueueFeeds, 3 * time.Minute,
			func() bool { return len(config.GetSettingsGameAll()) > 0 },
		},
	}
	for itemIndex := range items {
		j := items[itemIndex]
		time.AfterFunc(j.delay, func() {
			if !j.on() {
				return
			}

			fn := config.GetSettingsGeneral().Jobs[j.job]
			if fn == nil {
				return
			}

			if err := worker.Dispatch(j.name, fn, j.queue); err != nil {
				logger.Logtype("warn", 0).
					Err(err).
					Str(logger.StrJob, j.name).
					Msg("start-up run not queued")
			}
		})
	}
}
