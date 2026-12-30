package api

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
)

// AddGeneralRoutes configures general API routes for the application.
// It sets up endpoints for Trakt integration, debug stats, queue management,
// database operations, parsing utilities, quality management, and configuration.
// All routes require API key authentication.
func AddGeneralRoutes(routerapi *gin.RouterGroup) {
	routerapi.Use(checkauth)

	{
		routerapi.GET("/trakt/authorize", apiTraktGetAuthURL)
		routerapi.GET("/trakt/token/:code", apiTraktGetStoreToken)
		routerapi.GET("/trakt/user/:user/:list", apiTraktGetUserList)
		routerapi.GET("/debugstats", apiDebugStats)
		routerapi.GET("/queue", apiQueueList)
		routerapi.GET("/queue/history", apiQueueListStarted)
		routerapi.DELETE("/queue/cancel/:id", apiQueueCancel)
		routerapi.GET("/fillimdb", apiFillImdb)
		routerapi.GET("/scheduler/stop", apiSchedulerStop)
		routerapi.GET("/scheduler/start", apiSchedulerStart)
		routerapi.GET("/scheduler/list", apiSchedulerList)
		routerapi.POST("/scheduler/stop/:id", apiScheduleStop)
		routerapi.POST("/scheduler/start/:id", apiScheduleStart)
		routerapi.POST("/scheduler/queue/:id", apiScheduleQueue)
		routerapi.GET("/db/integrity", apiDBIntegrity)
		routerapi.GET("/db/cleanuporphans", apiDBCleanupOrphans)
		routerapi.GET("/db/backup", apiDBBackup)
		routerapi.DELETE("/db/delete/:name/:id", apiDBDelete)
		routerapi.DELETE("/db/clear/:name", apiDBClear)
		routerapi.DELETE("/db/clearcache", apiDBClearCache)
		routerapi.DELETE("/db/oldjobs", apiDBRemoveOldJobs)
		routerapi.GET("/db/vacuum", apiDBVacuum)
		routerapi.POST("/parse/string", apiParseString)
		routerapi.POST("/parse/file", apiParseFile)
		routerapi.POST("/naming", apiNamingGenerate)
		routerapi.POST("/structure", apiStructure)
		routerapi.POST("/album/force-match", apiAlbumForceMatch)
		routerapi.GET("/quality", apiGetQualities)
		routerapi.DELETE("/quality/:id", apiQualityDelete)
		routerapi.POST("/quality", apiQualityUpdate)
		routerapi.GET("/quality/all", apiListAllQualityPriorities)
		routerapi.GET("/quality/complete", apiListCompleteAllQualityPriorities)
		routerapi.GET("/quality/get/:name", apiListQualityPriorities)
		routerapi.GET("/slug", apiDBRefreshSlugs)

		routerapi.GET("/config/all", apiConfigAll)
		routerapi.DELETE("/config/clear", apiConfigClear)
		routerapi.GET("/config/refresh", apiConfigRefreshFile)
		routerapi.GET("/config/get/:name", apiConfigGet)

		routerapi.DELETE("/config/delete/:name", apiConfigDelete)

		routerapi.POST("/config/update/:name", apiConfigUpdate)

		routerapi.GET("/config/type/:type", apiListConfigType)

		routerapi.GET("/cache/refresh", apiCacheRefresh)
		routerapi.GET("/cache/cleanupfiles", apiCacheCleanupFiles)
		routerapi.GET("/cache/list", apiCacheList)
		routerapi.POST("/cache/add", apiCacheAdd)
		routerapi.DELETE("/cache/remove/:key", apiCacheRemove)
		routerapi.DELETE("/cache/clear/:type", apiCacheClear)

		routerapi.GET("/statistics", apiStatistics)
		routerapi.GET("/statistics/movies", apiMovieStatistics)
		routerapi.GET("/statistics/series", apiSeriesStatistics)
		routerapi.GET("/statistics/workers", apiWorkerStatistics)
	}
}

// AddWebRoutes sets up web interface routes for the admin panel.
// It configures static file serving and admin pages for configuration
// management including general settings, quality profiles, downloaders,
// indexers, lists, media settings, paths, notifications, regex patterns,
// and schedulers. Includes both GET routes for displaying forms and
// POST routes for handling updates.
func AddWebRoutes(routerapi *gin.RouterGroup) {
	// Start session cleanup goroutine
	startSessionCleanup()
	loadLanguages(i18nDir)

	// Apply authentication middleware to all routes
	routerapi.Use(protectAdminRoutes)
	routerapi.Use(i18nMiddleware)

	// Public routes (no authentication required)
	routerapi.GET("/", handleRootRedirect)
	routerapi.GET("/login", loginPage)
	routerapi.POST("/login", handleLogin)
	routerapi.GET("/login/reset", HandleLoginReset)
	routerapi.POST("/login/reset", HandleLoginReset)
	routerapi.GET("/login/admin-reset", HandleAdminReset)
	routerapi.POST("/login/admin-reset", HandleAdminReset)
	routerapi.GET("/login/register", HandleLoginRegister)
	routerapi.POST("/login/register", HandleLoginRegister)
	routerapi.GET("/login/first", HandleFirstRunLogin)
	routerapi.GET("/login/2fa", HandleLoginTwoFactor)
	routerapi.POST("/login/2fa", HandleLoginTwoFactor)
	routerapi.POST("/login/2fa/passkey/options", HandleLoginPasskeyOptions)
	routerapi.POST("/login/2fa/passkey", HandleLoginPasskey)
	routerapi.GET("/logout", handleLogout)

	// Chromecast: the device has no login, the URLs carry a token signed for
	// one file (player_cast.go).
	routerapi.GET("/cast/:token/:kind/:id/stream", HandleCastStream)
	routerapi.HEAD("/cast/:token/:kind/:id/stream", HandleCastStream)
	routerapi.GET("/cast/:token/:kind/:id/sub/:sid", HandleCastSub)
	routerapi.GET("/cast/:token/:kind/:id/hls/:sid/:file", HandleCastHLS)
	routerapi.GET("/cast/:token/:kind/:id/view", HandleCastPhoto)
	routerapi.GET("/castcover/:token/:kind/:id/:type/:cid", HandleCastCover)

	// Share links: public, the token is the access (share_links.go).
	routerapi.GET("/share/:token", HandleSharePage)
	routerapi.POST("/share/:token", HandleSharePassword)
	routerapi.GET("/share/:token/file/:fid", HandleShareFile)
	routerapi.GET("/share/:token/zip", HandleShareZip)
	routerapi.GET("/share/:token/cover", HandleShareCover)
	routerapi.POST("/share/:token/progress", HandleSharePlayProgress)
	routerapi.GET("/share/:token/player/:action", HandleSharePlayer)
	routerapi.HEAD("/share/:token/player/:action", HandleSharePlayer)
	routerapi.GET("/share/:token/player/:action/:part", HandleSharePlayer)
	routerapi.GET("/share/:token/player/:action/:part/:file", HandleSharePlayer)
	routerapi.GET("/share/:token/play/:fid/:action", HandleSharePlayer)
	routerapi.HEAD("/share/:token/play/:fid/:action", HandleSharePlayer)
	routerapi.GET("/share/:token/play/:fid/:action/:part", HandleSharePlayer)
	// Group galleries: public, the token and the visitor's cookie are the
	// access (share_gallery.go).
	routerapi.GET("/gallery/:token", HandleGalleryPage)
	routerapi.POST("/gallery/:token/join", HandleGalleryJoin)
	routerapi.POST("/gallery/:token/login", HandleGalleryLogin)
	routerapi.POST("/gallery/:token/leave", HandleGalleryLeave)
	routerapi.POST("/gallery/:token/upload", HandleGalleryUpload)
	routerapi.GET("/gallery/:token/grid", HandleGalleryGrid)
	routerapi.GET("/gallery/:token/thumb/:id", HandleGalleryThumb)
	routerapi.GET("/gallery/:token/view/:id", HandleGalleryView)
	routerapi.GET("/gallery/:token/original/:id", HandleGalleryOriginal)
	routerapi.GET("/gallery/:token/live/:id", HandleGalleryLive)
	routerapi.GET("/gallery/:token/zip", HandleGalleryZip)
	routerapi.GET("/gallery/:token/info/:id", HandleGalleryInfo)
	routerapi.POST("/gallery/:token/vote/:id", HandleGalleryVote)
	routerapi.POST("/gallery/:token/comment/:id", HandleGalleryComment)
	// The guests' page of a running party: public, the token and the guest's
	// cookie are the access (party_guest.go).
	routerapi.GET("/party/screen", HandlePartyTV) // the party screen on a TV (player_partytv.go)
	routerapi.GET("/party/:token", HandlePartyPage)
	routerapi.POST("/party/:token/join", HandlePartyJoin)
	routerapi.GET("/party/:token/state", HandlePartyState)
	routerapi.GET("/party/:token/search", HandlePartySearch)
	routerapi.POST("/party/:token/request", HandlePartyRequest)
	routerapi.POST("/party/:token/vote", HandlePartyVote)
	routerapi.POST("/party/:token/answer", HandlePartyAnswer)
	routerapi.GET("/party/:token/cover/:id", HandlePartyCover)
	// Public photo albums (photo_public; photos_public.go).
	routerapi.GET("/public/photos", HandlePublicPhotos)
	routerapi.GET("/public/photos/album/:id", HandlePublicAlbum)
	routerapi.GET("/public/photos/album/:id/grid", HandlePublicAlbumGrid)
	routerapi.GET("/public/photos/album/:id/thumb/:pid", HandlePublicPhotoThumb)
	routerapi.GET("/public/photos/album/:id/view/:pid", HandlePublicPhotoView)
	routerapi.GET("/public/photos/album/:id/original/:pid", HandlePublicPhotoOriginal)
	routerapi.GET("/public/photos/album/:id/live/:pid", HandlePublicPhotoLive)
	routerapi.GET("/public/photos/album/:id/info/:pid", HandlePublicPhotoInfo)
	routerapi.POST("/public/photos/album/:id/vote/:pid", HandlePublicPhotoVote)
	routerapi.POST("/public/photos/album/:id/comment/:pid", HandlePublicPhotoComment)
	routerapi.GET("/share/:token/grid", HandleSharePhotoGrid)
	routerapi.GET("/share/:token/thumb/:id", HandleSharePhotoThumb)
	routerapi.GET("/share/:token/view/:id", HandleSharePhotoView)
	routerapi.GET("/share/:token/original/:id", HandleSharePhotoOriginal)
	routerapi.GET("/share/:token/live/:id", HandleSharePhotoLive)
	routerapi.GET("/share/:token/info/:id", HandleSharePhotoInfo)
	routerapi.POST("/share/:token/vote/:id", HandleSharePhotoVote)
	routerapi.POST("/share/:token/comment/:id", HandleSharePhotoComment)
	routerapi.OPTIONS("/cast/*path", HandleCastOptions)

	// All admin and manage routes are automatically protected by the middleware
	routerapi.GET("/admin", apiAdminInterface)
	routerapi.POST("/admin/paths/check", HandlePathCheck)
	routerapi.GET("/admin/paths/browse", HandlePathBrowse)
	routerapi.GET("/admin/paths/files", HandleFileBrowse)
	routerapi.POST("/admin/proxy", HandleAdminAPIProxy)
	routerapi.POST("/admin/generate-apikey", HandleGenerateAPIKey)
	routerapi.POST("/admin/findtool", HandleFindTool)
	routerapi.POST("/admin/indexers/test", HandleTestIndexerConnection)
	routerapi.POST("/admin/indexers/caps", HandleIndexerCaps)
	routerapi.POST("/admin/indexers/caps/remembered", HandleIndexerCapsRemembered)
	routerapi.POST("/admin/downloader/test", HandleTestDownloaderConnection)
	routerapi.POST("/admin/notifications/test", HandleTestNotificationConnection)
	routerapi.POST("/admin/lists/test", HandleTestListConnection)
	routerapi.GET("/admin/wizard", adminPageSetupWizard)
	routerapi.GET("/admin/wizard/dismiss", HandleWizardDismiss)
	routerapi.POST("/admin/wizard/password", HandleWizardPassword)
	routerapi.GET("/admin/wizard/step/:n", HandleWizardStepGet)
	routerapi.POST("/admin/wizard/step/:n", HandleWizardStepSave)
	routerapi.POST("/admin/wizard/test/indexer", HandleWizardTestIndexer)
	routerapi.POST("/admin/wizard/test/downloader", HandleWizardTestDownloader)
	routerapi.POST("/admin/wizard/test/tools", HandleWizardCheckTools)
	routerapi.POST("/admin/wizard/test/services", HandleWizardTestServices)
	routerapi.POST("/admin/wizard/test/dlfolders", HandleWizardCheckDownloadFolders)
	routerapi.POST("/admin/wizard/review", HandleWizardReview)
	routerapi.POST("/admin/wizard/run", HandleWizardRunJob)
	routerapi.GET("/admin/config/:configtype", adminPageConfig)
	routerapi.POST("/admin/config/:configtype/update", HandleConfigUpdate)
	routerapi.POST("/admin/configtest/general", HandleGeneralSettingTest)
	routerapi.GET("/admin/seriesconfig", renderSeriesConfigPage)
	routerapi.GET("/admin/seriesconfig/add", handleSeriesConfigAdd)
	routerapi.GET("/admin/seriesconfig/edit", handleSeriesConfigEdit)
	routerapi.GET("/admin/seriesconfig/lookup", HandleSeriesConfigLookup)
	routerapi.POST("/admin/seriesconfig/detect", HandleSeriesConfigDetect)
	routerapi.POST("/admin/seriesconfig/delete", handleSeriesConfigDelete)
	routerapi.POST("/admin/seriesconfig/update", handleSeriesConfigUpdate)
	routerapi.POST("/admin/seriesconfig/global", handleSeriesConfigGlobal)
	routerapi.POST("/admin/seriesconfig/create", handleSeriesConfigCreate)
	routerapi.GET("/admin/seriesconfig/helper", handleScraperHelper)
	routerapi.GET("/admin/testparse", adminPageTestParse)
	routerapi.POST("/admin/testparse", HandleTestParse)
	routerapi.GET("/admin/moviemetadata", adminPageMovieMetadata)
	routerapi.POST("/admin/moviemetadata", HandleMovieMetadata)
	routerapi.GET("/admin/traktauth", adminPageTraktAuth)
	routerapi.POST("/admin/traktauth", HandleTraktAuth)
	routerapi.GET(traktCallbackPath, HandleTraktAuthCallback)
	routerapi.GET("/admin/tmdbauth", adminPageTMDBAuth)
	routerapi.POST("/admin/tmdbauth", HandleTMDBAuth)
	routerapi.GET("/admin/tmdbauth/callback", HandleTMDBAuthCallback)
	routerapi.GET("/admin/namingtest", adminPageNamingTest)
	routerapi.POST("/admin/namingtest", HandleNamingTest)
	routerapi.GET("/admin/jobmanagement", adminPageJobManagement)
	routerapi.POST("/admin/jobmanagement", HandleJobManagement)
	routerapi.GET(musicAnalysisURL, HandleMusicAnalysis)
	routerapi.GET("/admin/crongen", adminPageCronGenerator)
	routerapi.GET(tmdbDiscoverURL, adminPageTmdbDiscover)
	routerapi.GET(tmdbDiscoverURL+"/lookup", HandleTmdbDiscoverLookup)
	routerapi.GET(tmdbDiscoverURL+"/names", HandleTmdbDiscoverNames)
	routerapi.GET(tmdbDiscoverURL+"/preview", HandleTmdbDiscoverPreview)
	routerapi.POST("/admin/crongen/validate", HandleCronValidation)
	routerapi.GET("/admin/debugstats", adminPageDebugStats)
	routerapi.POST("/admin/debugstats", HandleDebugStats)
	routerapi.GET("/admin/dbmaintenance", adminPageDatabaseMaintenance)
	routerapi.POST("/admin/dbmaintenance", HandleDatabaseMaintenance)
	routerapi.GET("/admin/dbmaintenance/backups", HandleBackupList)
	routerapi.GET("/admin/dbmaintenance/backup/:name", HandleBackupDownload)
	routerapi.GET("/admin/dbmaintenance/config", HandleConfigDownload)
	routerapi.GET("/admin/searchdownload", adminPageSearchDownload)
	routerapi.POST("/admin/searchdownload", HandleSearchDownload)
	routerapi.POST("/admin/searchdownload/games", HandleGameSearchDownload)
	routerapi.POST("/admin/searchdownload/games/download", HandleGameSearchDownloadSend)
	routerapi.GET("/admin/pushovertest", adminPagePushoverTest)
	routerapi.POST("/admin/pushovertest", HandlePushoverTest)
	routerapi.GET("/admin/logviewer", adminPageLogViewer)
	routerapi.GET("/admin/changelog", adminPageChangelog)
	routerapi.POST("/admin/logviewer", HandleLogViewer)
	routerapi.GET("/admin/logviewer/download", HandleLogViewerDownload)
	routerapi.GET("/admin/cache", adminPageCacheManager)
	routerapi.GET("/admin/cache/folders", HandleCacheFolders)
	routerapi.GET("/admin/cache/versions", HandleCacheVersions)
	routerapi.POST("/admin/cache/versions/update", HandleCacheVersionUpdate)
	routerapi.POST("/admin/cache/empty", HandleCacheEmpty)
	routerapi.POST("/admin/cache/cleanup", HandleCacheCleanup)
	routerapi.GET("/admin/feedparse", adminPageFeedParsing)
	routerapi.POST("/admin/feedparse", HandleFeedParsing)
	routerapi.POST("/admin/feed-lists", HandleFeedLists)
	routerapi.GET("/admin/folderstructure", adminPageFolderStructure)
	routerapi.POST("/admin/folderstructure", HandleFolderStructure)
	routerapi.GET("/admin/matchtester", adminPageMatchTester)
	routerapi.GET("/admin/matchtester/sources", HandleMatchTesterSources)
	routerapi.POST("/admin/matchtester/start", HandleMatchTesterStart)
	routerapi.GET("/admin/matchtester/page", HandleMatchTesterPage)
	routerapi.GET("/admin/matchtester/folder", HandleMatchTesterFolder)
	routerapi.GET("/admin/matchtester/entry", HandleMatchTesterEntry)
	routerapi.GET("/admin/matchtester/status", HandleMatchTesterStatus)
	routerapi.POST("/admin/matchtester/select", HandleMatchTesterSelect)
	routerapi.POST("/admin/matchtester/process", HandleMatchTesterProcess)

	// New Management Tools Routes
	routerapi.GET("/admin/media-cleanup", adminPageMediaCleanup)
	routerapi.GET("/admin/duplicates", adminPageDuplicates)
	routerapi.POST("/admin/duplicates/delete", HandleDuplicatesDelete)
	routerapi.GET("/admin/duplicates/status", HandleDuplicatesStatus)
	routerapi.POST("/admin/cleanup", HandleMediaCleanup)
	routerapi.POST("/admin/cleanup/database", HandleDatabaseChecks)
	routerapi.GET("/admin/missing-episodes", adminPageMissingEpisodes)
	routerapi.POST("/admin/missing-episodes", HandleMissingEpisodes)
	routerapi.GET("/admin/log-analysis", adminPageLogAnalysis)
	routerapi.POST("/admin/log-analysis", HandleLogAnalysis)
	routerapi.GET("/admin/storage-health", adminPageStorageHealth)
	routerapi.GET("/admin/incidents", IncidentsPage)
	routerapi.POST("/admin/incidents/clear", HandleIncidentsClear)
	routerapi.POST("/admin/incidents/mute", HandleIncidentsMute)
	routerapi.POST("/admin/incidents/retry", HandleIncidentsRetry)
	routerapi.POST("/admin/storage-health", HandleStorageHealth)
	routerapi.POST("/admin/storage-health/monitor", HandleStorageHealth)
	routerapi.POST("/admin/account-requests/approve", HandleAccountRequestApprove)
	routerapi.POST("/admin/account-requests/decline", HandleAccountRequestDecline)
	routerapi.GET("/admin/failed-downloads", adminPageFailedDownloads)
	routerapi.GET("/admin/failed-downloads/list", HandleFailedDownloadsList)
	routerapi.GET("/admin/refused-files", adminPageRefusedFiles)
	routerapi.POST("/admin/refused-files/retry", HandleRefusedFilesRetry)
	routerapi.POST("/admin/refused-files/import", HandleRefusedFilesImport)
	routerapi.GET("/admin/refused-files/delete", HandleRefusedFilesDeleteForm)
	routerapi.POST("/admin/refused-files/delete", HandleRefusedFilesDelete)
	routerapi.GET("/admin/refused-files/imports", HandleRefusedFilesImports)
	routerapi.GET("/admin/refused-files/titles", HandleRefusedFilesTitles)
	routerapi.POST("/account/media-error", HandleMediaErrorReport)
	routerapi.GET("/admin/exports", adminPageExports)
	routerapi.GET("/admin/backups", adminPageBackups)
	routerapi.POST("/admin/backups/:action", HandleBackupAction)
	routerapi.GET("/admin/backups/remotes", HandleBackupRemotes)
	routerapi.GET("/admin/backups/remotes/fields", HandleBackupRemoteFields)
	routerapi.POST("/admin/backups/remotes/:action", HandleBackupRemoteAction)
	routerapi.POST("/admin/exports/run", HandleExportRun)
	routerapi.GET("/admin/list-review", adminPageListReview)
	routerapi.GET("/admin/list-review/items", HandleListReviewItems)
	routerapi.POST("/admin/list-review/add", HandleListReviewAdd)
	routerapi.GET("/admin/suggestions", adminPageSuggestions)
	routerapi.GET("/admin/mail-templates", adminPageMailTemplates)
	routerapi.POST("/admin/mail-templates/preview", HandleMailTemplatePreview)
	routerapi.POST("/admin/mail-templates/save", HandleMailTemplateSave)
	routerapi.POST("/admin/mail-templates/reset", HandleMailTemplateReset)
	routerapi.POST("/admin/mail-templates/test", HandleMailTemplateTest)
	routerapi.POST("/admin/mail-templates/push-test", HandleMailTemplatePushTest)
	routerapi.POST("/admin/mail-templates/visual/source", HandleMailVisualSource)
	routerapi.POST("/admin/mail-templates/visual/import", HandleMailVisualImport)
	routerapi.GET("/admin/suggestions/status", HandleSuggestionStatus)
	routerapi.POST("/admin/suggestions/run", HandleSuggestionRun)
	routerapi.POST("/admin/suggestions/add", HandleSuggestionAdd)
	routerapi.POST("/admin/suggestions/dismiss", HandleSuggestionDismiss)
	routerapi.GET("/admin/list-review/poster", HandleListReviewPoster)
	routerapi.GET("/admin/config-check", adminPageConfigCheck)
	routerapi.POST("/admin/config-check", HandleConfigCheck)
	routerapi.GET("/admin/service-health", adminPageServiceHealth)
	routerapi.GET("/admin/connection-check", adminPageConnectionCheck)
	routerapi.POST("/admin/connection-check", HandleConnectionCheck)
	routerapi.POST("/admin/service-health", HandleServiceHealth)
	routerapi.POST("/admin/service-health/quick", HandleServiceHealth)

	routerapi.GET("/admin/api-testing", adminPageAPITesting)
	routerapi.POST("/admin/api-testing/execute", HandleAPITesting)

	routerapi.GET("/admin/qualities", adminPageQualities)
	routerapi.GET("/admin/qualities/form", HandleQualityForm)
	routerapi.POST("/admin/qualities/check", HandleQualityCheck)
	routerapi.POST("/admin/qualities/save", HandleQualitySave)
	routerapi.POST("/admin/qualities/delete", HandleQualityDelete)
	routerapi.POST("/admin/qualities/order", HandleQualityOrder)
	routerapi.GET("/admin/quality-reorder", adminPageQualityReorder)
	routerapi.GET("/admin/quality-priorities", adminPageQualityPriorities)
	routerapi.GET("/admin/quality-priorities/editor", HandleQualityPrioritiesEditor)
	routerapi.POST("/admin/quality-priorities/generate", HandleQualityPrioritiesGenerate)
	routerapi.POST("/admin/quality-priorities/save", HandleQualityPrioritiesSave)
	routerapi.POST("/admin/quality-reorder", HandleQualityReorder)
	routerapi.GET("/admin/quality-reorder/rules", HandleQualityReorderRules)
	routerapi.POST("/admin/quality-reorder/add-rule", HandleQualityReorderAddRule)
	routerapi.POST("/admin/quality-reorder/reset-rules", HandleQualityReorderResetRules)
	routerapi.GET("/admin/quality-profile-rules", HandleQualityProfileRules)

	routerapi.GET("/admin/statistics", webStatisticsPage)
	routerapi.GET("/admin/statistics/data", webStatisticsData)
	routerapi.GET("/admin/statistics/movies", webStatisticsMovies)
	routerapi.GET("/admin/statistics/series", webStatisticsSeries)
	routerapi.GET("/admin/statistics/music", webStatisticsMusic)
	routerapi.GET("/admin/statistics/books", webStatisticsBooks)
	routerapi.GET("/admin/statistics/comics", webStatisticsComics)
	routerapi.GET("/admin/statistics/audiobooks", webStatisticsAudiobooks)
	routerapi.GET("/admin/statistics/storage", webStatisticsStorage)
	routerapi.GET("/admin/statistics/workers", webStatisticsWorkers)
	routerapi.GET("/admin/statistics/http", webStatisticsHTTP)
	routerapi.GET("/admin/statistics/metadata", webStatisticsMetadata)
	routerapi.GET("/admin/statistics/notification", webStatisticsNotification)
	routerapi.GET("/admin/statistics/downloader", webStatisticsDownloader)
	routerapi.GET("/admin/statistics/system", webStatisticsSystem)
	routerapi.GET("/admin/statistics/activity", webStatisticsActivity)
	routerapi.GET("/admin/statistics/backlog", webStatisticsBacklog)
	routerapi.GET("/admin/statistics/plays", webStatisticsPlays)
	routerapi.GET("/admin/statistics/collections", webStatisticsCollections)
	routerapi.GET("/admin/statistics/jobs", webStatisticsJobs)
	routerapi.GET("/admin/statistics/quality", webStatisticsQuality)

	routerapi.GET("/admin/regex-tester", adminPageRegexTester)
	routerapi.POST("/admin/regex-tester/test", HandleRegexTesting)
	routerapi.POST("/admin/regex-tester/pattern", HandleRegexPattern)
	routerapi.GET("/admin/naming-generator", adminPageNamingGenerator)
	routerapi.GET("/admin/naming-generator/fields", HandleNamingFieldsForType)
	routerapi.POST("/admin/naming-generator/check", HandleNamingCheck)

	routerapi.GET("/admin/database/:tablename", adminPageDatabase)
	routerapi.GET("/admin/grid/:grid", adminPageGrid)
	routerapi.GET("/admin/queue/partial", renderQueuePartial)
	routerapi.GET("/admin/conversions", ConversionsPage)
	routerapi.GET("/admin/conversions/partial", HandleConversionsPartial)
	routerapi.POST("/admin/conversions/cancel", HandleConversionCancel)
	routerapi.GET("/admin/dashboard/cards", dashboardCardsPartial)
	routerapi.GET("/admin/wanted", renderWantedPage)
	routerapi.GET("/admin/wanted/partial", renderWantedPartial)
	routerapi.GET("/admin/wanted/tab", renderWantedTab)

	// Calendar routes
	routerapi.GET("/calendar", CalendarPageHandler)
	routerapi.GET("/library", LibraryPage)
	routerapi.GET("/help", HelpPage)
	routerapi.GET("/help/wiki", HandleHelpWiki)
	routerapi.GET("/help/wiki/:page", HandleHelpWiki)
	routerapi.GET("/admin/users", UsersPage)
	routerapi.GET("/admin/inbox", InboxPage)
	routerapi.GET("/admin/requests", inboxRedirect("requests"))
	routerapi.GET("/admin/nowplaying", NowPlayingPage)
	routerapi.GET("/admin/reports", inboxRedirect("reports"))
	routerapi.GET("/admin/shares", SharesPage)
	routerapi.GET("/games", GamesPage)
	routerapi.GET("/games/grid", HandleGameGrid)
	routerapi.GET("/games/item/:id", HandleGameItem)
	routerapi.POST("/games/meta/:id", HandleGameMeta)
	routerapi.GET("/games/cover/:id", HandleGameCover)
	routerapi.GET("/games/rom/:id/*name", HandleGameROM)
	routerapi.HEAD("/games/rom/:id/*name", HandleGameROM)
	routerapi.GET("/games/download/:id", HandleGameDownload)
	routerapi.GET("/games/bios/:id", HandleGameBios)
	routerapi.HEAD("/games/bios/:id", HandleGameBios)
	routerapi.GET("/games/ejs/*path", HandleGameEJS)
	routerapi.GET("/games/play/:id", HandleGamePlay)
	routerapi.GET("/games/scummvm/:id/*file", HandleGameScummVM)
	routerapi.GET("/games/boxedwine/:id/*file", HandleGameBoxedwine)
	routerapi.POST("/games/played", HandleGamePlayed)
	routerapi.POST("/games/favorite", HandleGameFavorite)
	routerapi.POST("/games/unpack/:id", HandleGameUnpack)
	routerapi.POST("/games/delete", HandleGameDeleteMany)
	routerapi.POST("/games/delete/:id", HandleGameDelete)
	routerapi.GET("/games/igdb", HandleGameIGDB)
	routerapi.GET("/games/wanted", HandleGameWantedList)
	routerapi.POST("/games/wanted/add", HandleGameWantedAdd)
	routerapi.POST("/games/wanted/search", HandleGameWantedSearch)
	routerapi.POST("/games/wanted/delete", HandleGameWantedDelete)
	routerapi.GET("/games/scan", HandleGameScan)
	routerapi.POST("/games/scan", HandleGameScan)
	routerapi.GET("/photos", PhotosPage)
	routerapi.GET("/photos/grid", HandlePhotoGrid)
	routerapi.GET("/photos/thumb/:id", HandlePhotoThumb)
	routerapi.GET("/photos/view/:id", HandlePhotoView)
	routerapi.GET("/photos/cast/:id", HandlePhotoCast)
	routerapi.GET("/photos/live/:id", HandlePhotoLive)
	routerapi.GET("/photos/live/:id/frames", HandlePhotoLiveFrames)
	routerapi.POST("/photos/live/:id/frame", HandlePhotoLiveFrame)
	routerapi.GET("/photos/party", HandlePhotoParty)
	routerapi.GET("/photos/places", HandlePhotoPlaces)
	routerapi.GET("/photos/map", HandlePhotoMap)
	routerapi.GET("/photos/tile/:z/:x/:y", HandlePhotoTile)
	routerapi.POST("/photos/note", HandlePhotoNote)
	routerapi.POST("/photos/diaryhide/:id", HandlePhotoDiaryHide)
	routerapi.GET("/photos/albums", PhotoAlbumsPage)
	routerapi.POST("/photos/albums", HandlePhotoAlbumCreate)
	routerapi.GET("/photos/albumlist", HandlePhotoAlbumList)
	routerapi.GET("/photos/album/:id", PhotoAlbumPage)
	routerapi.POST("/photos/album/:id", HandlePhotoAlbumEdit)
	routerapi.GET("/photos/diary", PhotoDiaryPage)
	routerapi.GET("/photos/galleries", PhotoGalleriesPage)
	routerapi.POST("/photos/galleries", HandlePhotoGallerySave)
	routerapi.POST("/photos/gallery/:id/:action", HandlePhotoGalleryAction)
	routerapi.POST("/photos/position", HandlePhotoPosition)
	routerapi.GET("/photos/original/:id", HandlePhotoOriginal)
	routerapi.POST("/photos/zip", HandlePhotoZip)
	routerapi.GET("/photos/info/:id", HandlePhotoInfo)
	routerapi.GET("/photos/scan", HandlePhotoScan)
	routerapi.POST("/photos/scan", HandlePhotoScan)
	routerapi.POST("/photos/tag", HandlePhotoTag)
	routerapi.POST("/photos/favorite", HandlePhotoFavorite)
	routerapi.GET("/photos/fx/:id", HandlePhotoFx)
	routerapi.POST("/photos/fx/:id", HandlePhotoFx)
	routerapi.POST("/photos/fx/:id/save", HandlePhotoFxSave)
	routerapi.POST("/photos/edit/:id/ai", HandlePhotoEditAI)
	routerapi.POST("/photos/delete", HandlePhotoDeleteMany)
	routerapi.POST("/photos/delete/:id", HandlePhotoDelete)
	routerapi.POST("/photos/share", HandlePhotoShare)
	routerapi.GET("/photos/persons", PhotoPersonsPage)
	routerapi.GET("/photos/ai", HandlePhotoAI)
	routerapi.POST("/photos/upload", HandlePhotoUpload)
	routerapi.POST("/photos/ai", HandlePhotoAI)
	routerapi.GET("/photos/face/:id", HandlePhotoFace)
	routerapi.POST("/photos/person", HandlePhotoPersonName)
	routerapi.POST("/photos/facename", HandlePhotoFaceName)
	routerapi.POST("/photos/publichide", HandlePhotoPublicHide)
	routerapi.GET("/photos/feedback", PhotoFeedbackPage)
	routerapi.POST("/photos/comments/:id/:action", HandlePhotoCommentAction)
	routerapi.POST("/admin/shares/create", HandleShareCreate)
	routerapi.POST("/admin/shares/delete", HandleShareDelete)
	routerapi.GET("/admin/exclusions", ExclusionsPage)
	routerapi.POST("/admin/exclusions/delete", HandleExclusionDelete)
	routerapi.GET("/admin/exclusions/search", HandleExclusionSearch)
	routerapi.POST("/admin/exclusions/add", HandleExclusionAdd)
	routerapi.POST("/admin/reports/resolve", HandleReportResolve)
	routerapi.GET("/admin/stale", StaleMediaPage)
	routerapi.GET("/admin/sites", ExternalSitesPage)
	routerapi.GET("/admin/sites/search", HandleExternalSitesSearch)
	routerapi.GET("/admin/sites/info", HandleExternalSitesInfo)
	routerapi.POST("/admin/sites/download", HandleExternalSitesDownload)
	routerapi.GET("/admin/sites/downloads", HandleSiteDownloads)
	routerapi.POST("/admin/sites/downloads/cancel", HandleSiteDownloadCancel)
	routerapi.POST("/admin/sites/downloads/clear", HandleSiteDownloadsClear)
	routerapi.POST("/admin/stale/apply", HandleStaleApply)
	routerapi.GET("/library/download/:type/:id", HandleLibraryDownload)
	routerapi.GET("/library/trailer", HandleLibraryTrailer)
	routerapi.GET("/library/extras", HandleLibraryExtras)
	routerapi.GET("/library/collection", HandleLibraryCollection)
	routerapi.POST("/library/watched", HandleLibraryWatched)
	routerapi.POST("/library/watched-entry", HandleLibraryWatchedEntry)
	routerapi.GET("/library/entry-menu", HandleLibraryEntryMenu)
	routerapi.GET("/library/set-menu", HandleLibrarySetMenu)
	routerapi.POST("/library/continue-drop", HandleLibraryContinueDrop)
	routerapi.GET("/library/continue-rows", HandleLibraryContinueRows)
	routerapi.POST("/library/collection/add", HandleLibraryCollectionAdd)
	routerapi.GET("/library/download-entry/:type/:id", HandleLibraryDownloadEntry)
	routerapi.POST("/library/report", HandleLibraryReport)
	routerapi.GET("/admin/nowplaying/list", HandleNowPlayingList)
	routerapi.POST("/admin/nowplaying/stop", HandleNowPlayingStop)
	routerapi.POST("/account/settings", HandleAccountSettings)
	routerapi.POST("/account/setting", HandleAccountSetting)
	routerapi.GET("/account/notifications", HandleAccountNotifications)
	routerapi.POST("/account/notifications/dismiss", HandleAccountNotificationDismiss)
	routerapi.POST("/account/email", HandleAccountEmail)
	routerapi.POST("/account/2fa/totp/start", HandleAccountTOTPStart)
	routerapi.POST("/account/2fa/totp/confirm", HandleAccountTOTPConfirm)
	routerapi.POST("/account/2fa/totp/disable", HandleAccountTOTPDisable)
	routerapi.POST("/account/2fa/recovery", HandleAccountRecoveryCodes)
	routerapi.POST("/account/2fa/passkey/options", HandleAccountPasskeyOptions)
	routerapi.POST("/account/2fa/passkey", HandleAccountPasskeyAdd)
	routerapi.POST("/account/2fa/passkey/delete", HandleAccountPasskeyDelete)
	routerapi.POST("/account/photosync", HandleAccountPhotoSync)
	routerapi.POST("/account/photosync/settings", HandleAccountPhotoSyncSettings)
	routerapi.GET("/account/export", HandleAccountExport)
	routerapi.POST("/account/exports", HandleAccountExportsSave)
	routerapi.POST("/account/messages", HandleAccountMessages)
	routerapi.POST("/account/contact", HandleAccountContact)
	routerapi.POST("/account/contact/reply", HandleAccountContactReply)
	routerapi.GET("/admin/messages", inboxRedirect("messages"))
	routerapi.POST("/admin/messages/:id", HandleContactMessage)
	routerapi.POST("/account/push-test", HandleAccountPushTest)
	routerapi.POST("/library/play/progress", HandlePlayerProgress)
	routerapi.POST("/library/play/fx", HandlePlayerFx)
	routerapi.GET("/library/party", HandlePartyInfo)
	routerapi.POST("/library/party/start", HandlePartyStart)
	routerapi.POST("/library/party/poll", HandlePartyPoll)
	routerapi.POST("/library/party/act", HandlePartyAct)
	routerapi.POST("/library/party/quiz", HandlePartyQuiz)
	routerapi.POST("/library/party/end", HandlePartyEnd)
	routerapi.POST("/admin/requests/approve", HandleRequestApprove)
	routerapi.POST("/admin/requests/reject", HandleRequestReject)
	routerapi.POST("/admin/users/save", HandleUserSave)
	routerapi.POST("/admin/users/contact", HandleAdminUserContact)
	routerapi.POST("/admin/users/delete", HandleUserDelete)
	routerapi.POST("/admin/users/password", HandleUserPassword)
	routerapi.POST("/admin/users/2fa-reset", HandleUserTwoFactorReset)
	routerapi.POST("/admin/users/shares", HandleUserShareAdd)
	routerapi.POST("/admin/users/shares/delete", HandleUserShareDelete)
	routerapi.GET("/admin/users/share-values", HandleUserShareValues)
	routerapi.GET("/admin/users/activity", HandleUserActivity)
	routerapi.GET("/account", AccountPage)
	routerapi.POST("/account/upload", HandleAccountUpload)
	routerapi.GET("/admin/inbox/upload", HandleUploadDownload)
	routerapi.POST("/admin/inbox/upload/delete", HandleUploadDelete)
	routerapi.POST("/account", HandleAccountPassword)
	routerapi.GET("/library/grid", HandleLibraryGrid)
	routerapi.GET("/library/comic/:id", HandleLibraryComic)
	routerapi.GET("/library/comic/:id/pages", HandleLibraryComicPages)
	routerapi.GET("/library/comic/:id/page/:n", HandleLibraryComicPage)
	routerapi.GET("/library/comic/:id/file", HandleLibraryComicFile)
	routerapi.POST("/library/comic/progress", HandleLibraryComicProgress)
	routerapi.GET("/library/item", HandleLibraryItem)
	routerapi.GET("/library/random", HandleLibraryRandom)
	routerapi.GET("/library/filters", HandleLibraryFilters)
	routerapi.GET("/library/links", HandleLibraryLinks)
	routerapi.GET("/library/playlist", HandleLibraryPlaylist)
	routerapi.GET("/library/playall", HandleLibraryPlayAll)
	routerapi.GET("/library/playlists", HandlePlaylists)
	routerapi.GET("/library/playlists/view", HandlePlaylistView)
	routerapi.GET("/library/playlists/play", HandlePlaylistPlay)
	routerapi.GET("/library/dj/info", HandleDJInfo)
	routerapi.POST("/library/dj/mix", HandleDJMix)
	routerapi.GET("/library/dj/similar", HandleDJSimilar)
	routerapi.POST("/library/playlists/save", HandlePlaylistSave)
	routerapi.POST("/library/playlists/delete", HandlePlaylistDelete)
	routerapi.POST("/library/playlists/add", HandlePlaylistAdd)
	routerapi.POST("/library/playlists/favorite", HandleLibraryFavorite)
	routerapi.POST("/library/rate", HandleLibraryRate)
	routerapi.POST("/library/suggest-drop", HandleLibrarySuggestDrop)
	routerapi.GET("/library/suggest-row", HandleLibrarySuggestRow)
	routerapi.POST("/library/playlists/remove", HandlePlaylistRemove)
	routerapi.POST("/library/playlists/move", HandlePlaylistMove)
	routerapi.GET("/library/cover/:type/:id", HandleLibraryCover)
	routerapi.GET("/library/coveroptions/:type/:id", HandleLibraryCoverOptions)
	routerapi.POST("/library/coverchoose/:type/:id", HandleLibraryCoverChoose)
	routerapi.POST("/library/coverupload/:type/:id", HandleLibraryCoverUpload)
	routerapi.GET("/library/artist-image/:id", HandleLibraryArtistImage)
	routerapi.GET("/library/read/:id/*name", HandleLibraryRead)
	routerapi.POST("/library/read/progress", HandleLibraryReadProgress)
	routerapi.GET("/library/thumb/:kind/:id", HandleLibraryThumb)
	routerapi.POST("/library/delete", HandleLibraryDelete)
	routerapi.POST("/library/delete-part", HandleLibraryDeletePart)
	routerapi.POST("/library/convert", HandleLibraryConvert)
	routerapi.POST("/library/retag", HandleLibraryRetag)
	routerapi.GET("/library/play/speedtest", HandlePlayerSpeedTest)
	routerapi.GET("/library/play/intro/:group", HandlePlayerIntro)
	routerapi.GET("/library/play/book", HandlePlayerBook)
	routerapi.GET("/library/play/names", HandlePlayerNames)
	routerapi.GET("/library/play/:kind/:id/info", HandlePlayerInfo)
	routerapi.GET("/library/play/:kind/:id/stream", HandlePlayerStream)
	routerapi.GET("/library/play/:kind/:id/hls", HandlePlayerHLSStart)
	routerapi.GET("/library/play/:kind/:id/sprite", HandlePlayerSprite)
	routerapi.GET("/library/play/:kind/:id/sub/:sid", HandlePlayerSub)
	routerapi.GET("/library/play/hls/:sid/:file", HandlePlayerHLSFile)
	routerapi.GET("/library/play/:kind/:id/cast", HandlePlayerCast)
	routerapi.GET("/library/play/:kind/:id/karaoke", HandlePlayerKaraoke)
	routerapi.GET("/library/play/:kind/:id/gain", HandlePlayerGain)
	routerapi.GET("/calendar/content", CalendarContentHandler)
	routerapi.GET("/calendar/events", CalendarEventsHandler)
	routerapi.GET("/calendar/day-events", CalendarDayEventsHandler)
	routerapi.GET("/calendar/ical", CalendarICalHandler)

	// Metadata search routes
	routerapi.GET("/metadata-search", MetadataSearchPage)
	routerapi.POST("/search/movies", SearchMovieMetadata)
	routerapi.POST("/search/series", SearchSeriesMetadata)
	routerapi.POST("/search/books", SearchBookMetadata)
	routerapi.GET("/search/comics", HandleComicSeriesSearch)
	routerapi.POST("/search/audiobooks", SearchAudiobookMetadata)
	routerapi.POST("/search/music", SearchMusicMetadata)
	routerapi.POST("/search/music/series", SearchMusicSeriesMetadata)
	routerapi.POST("/search/music/artist", SearchMusicArtists)
	routerapi.POST("/search/music/artist-releases", ListArtistReleasesForSelection)
	routerapi.POST("/admin/discover/series-albums", DiscoverSeriesAlbumsByName)
	postRequestable(routerapi, "/add/movie", "movie", AddMovieToDatabase)
	postRequestable(routerapi, "/add/series", "series", AddSeriesToDatabase)
	postRequestable(routerapi, bookAddRoute, "book", AddBookToDatabase)
	postRequestable(routerapi, "/add/comic", "comic", HandleAddComic)
	postRequestable(routerapi, "/add/audiobook", "audiobook", AddAudiobookToDatabase)
	postRequestable(routerapi, "/add/movie/manual", "movie", AddMovieManual)
	postRequestable(routerapi, "/add/series/manual", "series", AddSeriesManual)
	postRequestable(routerapi, "/add/book/manual", "book", AddBookManual)
	postRequestable(routerapi, "/add/audiobook/manual", "audiobook", AddAudiobookManual)
	routerapi.POST("/add/book/author", AddBooksByAuthor)
	routerapi.POST("/add/audiobook/author", AddAudiobooksByAuthor)
	postRequestable(routerapi, "/add/album", "album", AddAlbumToDatabase)
	routerapi.POST("/add/artist-albums", AddArtistAlbumsFiltered)
	routerapi.POST("/add/albums-selected", AddSelectedAlbums)

	// Handle POST requests to database routes - these should not be used for form submissions
	// but provide helpful error message to prevent 404s
	routerapi.POST("/admin/database/:name", func(ctx *gin.Context) {
		ctx.JSON(http.StatusBadRequest, gin.H{
			"error": "Form submission should use /admin/table/{name}/update/{id} or /admin/table/{name}/insert endpoints",
		})
	})

	// routerapi.GET("/admin/table", apiAdminTableDataForm)
	routerapi.Any("/admin/tablejson/:table", apiAdminTableDataJson)
	// routerapi.POST("/admin/table", apiAdminTableDataForm)
	routerapi.GET("/admin/tableedit/:name/:id", apiAdminTableDataEditForm)
	routerapi.GET("/admin/translations", HandleTranslationsEditor)
	routerapi.POST("/admin/translations", HandleTranslationSave)
	// routerapi.GET("/admin/table/:name", apiAdminTableData)
	// routerapi.GET("/admin/table/:name/schema", apiAdminTableSchema)
	routerapi.POST("/admin/table/:name/insert", apiAdminTableInsert)
	routerapi.POST("/admin/table/:name/update/:index", apiAdminTableUpdate)
	routerapi.POST("/admin/table/:name/delete/:index", apiAdminTableDelete)
	routerapi.Any("/admin/dropdown/:table/:field", apiAdminDropdownData)

	// Add-row endpoints. The add buttons sit inside the config form, so htmx
	// posts the current rows; the new row gets max existing index + 1 so it
	// never collides with a posted row (also after rows were removed).
	routerapi.Any("/admin/manage/media/form/:typev", func(ctx *gin.Context) {
		idx, ok := nextRowIndexFromForm(
			ctx,
			logger.JoinStrings("media_main_", ctx.Param("typev"), "_"),
			"_Name",
		)
		if !ok {
			return
		}

		renderAddedRow(ctx, renderMediaForm(
			ctx.Param("typev"),
			idx,
			&config.MediaTypeConfig{Name: logger.JoinStrings("new", strconv.Itoa(idx))},
			getCSRFToken(ctx),
		))
	})
	routerapi.Any("/admin/manage/downloader/form", func(ctx *gin.Context) {
		idx, ok := nextRowIndexFromForm(ctx, "downloader_", "_Name")
		if !ok {
			return
		}

		renderAddedRow(ctx, renderDownloaderForm(
			idx,
			&config.DownloaderConfig{Name: logger.JoinStrings("new", strconv.Itoa(idx))},
			getCSRFToken(ctx),
		))
	})
	routerapi.Any("/admin/manage/lists/form", func(ctx *gin.Context) {
		idx, ok := nextRowIndexFromForm(ctx, "lists_", "_Name")
		if !ok {
			return
		}

		renderAddedRow(ctx, renderListsForm(
			idx,
			&config.ListsConfig{
				ListBaseSettings: config.ListBaseSettings{
					Name: logger.JoinStrings("new", strconv.Itoa(idx)),
				},
			},
			getCSRFToken(ctx),
		))
	})
	routerapi.Any("/admin/manage/indexers/form", func(ctx *gin.Context) {
		idx, ok := nextRowIndexFromForm(ctx, "indexers_", "_Name")
		if !ok {
			return
		}

		renderAddedRow(ctx, renderIndexersForm(
			idx,
			&config.IndexersConfig{Name: logger.JoinStrings("new", strconv.Itoa(idx))},
			getCSRFToken(ctx),
		))
	})
	routerapi.Any("/admin/manage/paths/form", func(ctx *gin.Context) {
		idx, ok := nextRowIndexFromForm(ctx, "paths_", "_Name")
		if !ok {
			return
		}

		renderAddedRow(ctx, renderPathsForm(
			idx,
			&config.PathsConfig{Name: logger.JoinStrings("new", strconv.Itoa(idx)), Upgrade: true},
			getCSRFToken(ctx),
		))
	})
	routerapi.Any("/admin/manage/notification/form", func(ctx *gin.Context) {
		idx, ok := nextRowIndexFromForm(ctx, "notifications_", "_Name")
		if !ok {
			return
		}

		renderAddedRow(ctx, renderNotificationForm(
			idx,
			&config.NotificationConfig{Name: logger.JoinStrings("new", strconv.Itoa(idx))},
			getCSRFToken(ctx),
		))
	})
	routerapi.Any("/admin/manage/conversion/form", func(ctx *gin.Context) {
		idx, ok := nextRowIndexFromForm(ctx, "conversion_", "_Name")
		if !ok {
			return
		}

		cfg := conversionFormDefaults(ctx.Query("from"), idx)
		renderAddedRow(ctx, renderConversionForm(idx, &cfg))
	})
	routerapi.Any("/admin/manage/backup/form", func(ctx *gin.Context) {
		idx, ok := nextRowIndexFromForm(ctx, "backup_", "_Name")
		if !ok {
			return
		}

		renderAddedRow(
			ctx,
			renderBackupForm(
				idx,
				&config.BackupTargetConfig{Name: logger.JoinStrings("new", strconv.Itoa(idx))},
			),
		)
	})
	routerapi.Any("/admin/manage/export/form", func(ctx *gin.Context) {
		idx, ok := nextRowIndexFromForm(ctx, "export_", "_Name")
		if !ok {
			return
		}

		renderAddedRow(ctx, renderExportForm(idx, &config.ExportConfig{
			Name: logger.JoinStrings("new", strconv.Itoa(
				idx,
			)),
			MediaType: "movie",
			Source:    "database",
			Target:    "csv",
			Mode:      "add",
		}))
	})
	routerapi.Any("/admin/manage/sites/form", func(ctx *gin.Context) {
		idx, ok := nextRowIndexFromForm(ctx, "sites_", "_Name")
		if !ok {
			return
		}

		renderAddedRow(ctx, renderSiteForm(idx, &config.SiteConfig{
			Name: logger.JoinStrings(
				"new",
				strconv.Itoa(idx),
			),
			SearchURL: "ytsearch20:{query}",
			MediaType: "movie",
		}))
	})
	routerapi.Any("/admin/manage/regex/form", func(ctx *gin.Context) {
		idx, ok := nextRowIndexFromForm(ctx, "regex_", "_Name")
		if !ok {
			return
		}

		renderAddedRow(
			ctx,
			renderRegexForm(
				idx,
				&config.RegexConfig{Name: logger.JoinStrings("new", strconv.Itoa(idx))},
			),
		)
	})
	routerapi.Any("/admin/manage/quality/form", func(ctx *gin.Context) {
		idx, ok := nextRowIndexFromForm(ctx, "quality_main_", "_Name")
		if !ok {
			return
		}

		renderAddedRow(ctx, renderQualityForm(
			idx,
			&config.QualityConfig{Name: logger.JoinStrings("new", strconv.Itoa(idx))},
			getCSRFToken(ctx),
		))
	})
	routerapi.Any("/admin/manage/qualityreorder/form/:typev", func(ctx *gin.Context) {
		idx, ok := nextRowIndexFromForm(
			ctx,
			logger.JoinStrings("quality_", ctx.Param("typev"), "_reorder_"),
			"_Name",
		)
		if !ok {
			return
		}

		renderAddedRow(
			ctx,
			renderQualityReorderForm(idx, ctx.Param("typev"), &config.QualityReorderConfig{}),
		)
	})
	routerapi.Any("/admin/manage/qualityindexer/form/:typev", func(ctx *gin.Context) {
		idx, ok := nextRowIndexFromForm(
			ctx,
			logger.JoinStrings("quality_", ctx.Param("typev"), "_indexer_"),
			"_TemplateIndexer",
		)
		if !ok {
			return
		}

		renderAddedRow(
			ctx,
			renderQualityIndexerForm(idx, ctx.Param("typev"), &config.QualityIndexerConfig{}),
		)
	})
	routerapi.Any("/admin/manage/scheduler/form", func(ctx *gin.Context) {
		idx, ok := nextRowIndexFromForm(ctx, "scheduler_", "_Name")
		if !ok {
			return
		}

		renderAddedRow(
			ctx,
			renderSchedulerForm(
				idx,
				&config.SchedulerConfig{Name: logger.JoinStrings("new", strconv.Itoa(idx))},
			),
		)
	})
	routerapi.Any("/admin/manage/mediadata/form/:prefix/:configv", func(ctx *gin.Context) {
		prefix := logger.JoinStrings(
			"media_",
			ctx.Param("prefix"),
			"_",
			ctx.Param("configv"),
			"_data",
		)

		idx, ok := nextRowIndexFromForm(ctx, logger.JoinStrings(prefix, "_"), "_TemplatePath")
		if !ok {
			return
		}

		renderAddedRow(ctx, renderMediaDataForm(prefix, idx, &config.MediaDataConfig{}))
	})
	routerapi.Any("/admin/manage/mediaimport/form/:prefix/:configv", func(ctx *gin.Context) {
		prefix := logger.JoinStrings(
			"media_",
			ctx.Param("prefix"),
			"_",
			ctx.Param("configv"),
			"_dataimport",
		)

		idx, ok := nextRowIndexFromForm(ctx, logger.JoinStrings(prefix, "_"), "_TemplatePath")
		if !ok {
			return
		}

		renderAddedRow(
			ctx,
			renderMediaDataImportForm(prefix, idx, &config.MediaDataImportConfig{}),
		)
	})
	routerapi.Any("/admin/manage/medianotification/form/:prefix/:configv", func(ctx *gin.Context) {
		prefix := logger.JoinStrings(
			"media_",
			ctx.Param("prefix"),
			"_",
			ctx.Param("configv"),
			"_notification",
		)

		idx, ok := nextRowIndexFromForm(ctx, logger.JoinStrings(prefix, "_"), "_MapNotification")
		if !ok {
			return
		}

		renderAddedRow(
			ctx,
			renderMediaNotificationForm(prefix, idx, &config.MediaNotificationConfig{}),
		)
	})
	routerapi.Any("/admin/manage/medialists/form/:prefix/:configv", func(ctx *gin.Context) {
		prefix := logger.JoinStrings(
			"media_",
			ctx.Param("prefix"),
			"_",
			ctx.Param("configv"),
			"_lists",
		)

		idx, ok := nextRowIndexFromForm(ctx, logger.JoinStrings(prefix, "_"), "_Name")
		if !ok {
			return
		}

		renderAddedRow(
			ctx,
			renderMediaListsForm(prefix, idx, &config.MediaListsConfig{Addfound: true}),
		)
	})

	// Config preview endpoint - returns readonly HTML view of a config item
	routerapi.GET("/admin/manage/config/preview/:type/:name", func(ctx *gin.Context) {
		configType := ctx.Param("type")
		configName := ctx.Param("name")

		if configName == "" {
			ctx.String(
				http.StatusOK,
				"<div class='alert alert-warning'>No configuration selected</div>",
			)

			return
		}

		var form gomponents.Node

		switch configType {
		case "path":
			if cfg := config.GetSettingsPath(configName); cfg != nil {
				form = renderConfigPreviewReadonly(
					logger.JoinStrings("Path: ", configName),
					renderPathsForm(0, cfg, getCSRFToken(ctx)),
				)
			}

		case "list":
			if cfg := config.GetSettingsList(configName); cfg != nil {
				form = renderConfigPreviewReadonly(
					logger.JoinStrings("List: ", configName),
					renderListsForm(0, cfg, getCSRFToken(ctx)),
				)
			}

		case "quality":
			if cfg := config.GetSettingsQuality(configName); cfg != nil {
				form = renderConfigPreviewReadonly(
					logger.JoinStrings("Quality: ", configName),
					renderQualityForm(0, cfg, ""),
				)
			}

		case "scheduler":
			if cfg := config.GetSettingsScheduler(configName); cfg != nil {
				form = renderConfigPreviewReadonly(
					logger.JoinStrings("Scheduler: ", configName),
					renderSchedulerForm(0, cfg),
				)
			}

		case "indexer":
			if cfg := config.GetSettingsIndexer(configName); cfg != nil {
				form = renderConfigPreviewReadonly(
					logger.JoinStrings("Indexer: ", configName),
					renderIndexersForm(0, cfg, getCSRFToken(ctx)),
				)
			}

		case "downloader":
			cfgs := config.GetSettingsDownloaderAll()
			for configIndex := range cfgs {
				cfg := cfgs[configIndex]
				if cfg.Name == configName {
					form = renderConfigPreviewReadonly(
						logger.JoinStrings("Downloader: ", configName),
						renderDownloaderForm(0, &cfg, getCSRFToken(ctx)),
					)

					break
				}
			}

		case "regex":
			items := config.GetSettingsRegexAll()
			for itemIndex := range items {
				cfg := items[itemIndex]
				if cfg.Name == configName {
					form = renderConfigPreviewReadonly(
						logger.JoinStrings("Regex: ", configName),
						renderRegexForm(0, &cfg),
					)

					break
				}
			}

		case "notification":
			if cfg := config.GetSettingsNotification(configName); cfg != nil {
				form = renderConfigPreviewReadonly(
					logger.JoinStrings("Notification: ", configName),
					renderNotificationForm(0, cfg, getCSRFToken(ctx)),
				)
			}
		}

		if form == nil {
			ctx.String(
				http.StatusOK,
				logger.JoinStrings(
					"<div class='alert alert-warning'>Configuration not found: ",
					configType,
					"/",
					configName,
					"</div>",
				),
			)

			return
		}

		var buf strings.Builder

		form.Render(&buf)
		ctx.Header("Content-Type", "text/html")
		ctx.String(http.StatusOK, buf.String())
	})
}

// AddAllRoutes sets up HTTP routes for the "all" API endpoints.
// It configures routes for feeds, data scanning, and search operations
// that apply to every configured media type (movies, series, books,
// audiobooks, and music - not just movies/series, since utils.AllJobs with
// MediaTypeAll iterates config.RangeSettingsMedia with no type filter).
// All routes require API key authentication.
func AddAllRoutes(rg *gin.RouterGroup) {
	rg.Use(checkauth)

	{
		rg.GET("/feeds", apiAllGetFeeds)
		rg.GET("/data", apiAllGetData)

		routerallsearch := rg.Group("/search")
		{
			routerallsearch.GET("/rss", apiAllGetRss)
			routerallsearch.GET("/missing/full", apiAllGetMissingFull)
			routerallsearch.GET("/missing/inc", apiAllGetMissingInc)
			routerallsearch.GET("/upgrade/full", apiAllGetUpgradeFull)
			routerallsearch.GET("/upgrade/inc", apiAllGetUpgradeInc)
		}
	}
}

func AddMoviesRoutes(routermovies *gin.RouterGroup) {
	routermovies.Use(checkauth)

	{
		routermovies.GET("/all/refresh", apirefreshMoviesInc)
		routermovies.GET("/all/refreshall", apirefreshMovies)
		routermovies.GET("/refresh/:id", apirefreshMovie)

		routermovies.GET("/unmatched", apiMovieListUnmatched)
		routermovies.GET("/", apiMovieList)
		routermovies.POST("/", updateDBMovie)
		routermovies.DELETE("/:id", apiMovieDelete)

		routermovies.POST("/list/", updateMovie)

		routermovies.GET("/list/:name", apiMovieListGet)
		routermovies.GET("/metadata/:imdb", apiMovieMetadataGet)
		routermovies.DELETE("/list/:id", movieDeleteList)

		routermovies.GET("/job/:job", apimoviesAllJobs)
		routermovies.GET("/job/:job/:name", apimoviesJobs)

		routermovies.GET("/rss/search/list/:group", apiMoviesRssSearchList)

		routermoviessearch := routermovies.Group("/search")
		{
			routermoviessearch.GET("/id/:id", apimoviesSearch)
			routermoviessearch.GET("/list/:id", apimoviesSearchList)
			routermoviessearch.POST("/download/:id", apimoviesSearchDownload)
			routermoviessearch.GET("/history/clear/:name", apimoviesClearHistoryName)
			routermoviessearch.GET("/history/clearid/:id", apiMoviesClearHistoryID)
		}
	}
}

func AddSeriesRoutes(routerseries *gin.RouterGroup) {
	routerseries.Use(checkauth)

	{
		routerseries.GET("/", apiSeriesGet)
		routerseries.POST("/", updateDBSeries)
		routerseries.DELETE("/:id", apiSeriesDelete)

		routerseries.GET("/list/:name", apiSeriesListGet)
		routerseries.POST("/list/", updateSeries)
		routerseries.DELETE("/list/:id", apiSeriesListDelete)

		routerseries.GET("/metadata/:tvdb", apiSeriesMetadataGet)

		routerseries.GET("/all/refresh", apirefreshSeriesInc)
		routerseries.GET("/all/refreshall", apirefreshSeries)
		routerseries.GET("/refresh/:id", apirefreshSerie)

		routerseries.GET("/job/:job", apiseriesAllJobs)
		routerseries.GET("/job/:job/:name", apiseriesJobs)

		routerseries.GET("/unmatched", apiSeriesUnmatched)

		routerseries.GET("/episodes", apiSeriesEpisodesGet)
		routerseries.POST("/episodes", updateDBEpisode)

		routerseries.GET("/episodes/:id", apiSeriesEpisodesGetSingle)
		routerseries.DELETE("/episodes/:id", apiSeriesEpisodesDelete)
		routerseries.POST("/episodes/list/", updateEpisode)
		routerseries.GET("/episodes/list/:id", apiSeriesEpisodesListGet)
		routerseries.DELETE("/episodes/list/:id", apiSeriesEpisodesListDelete)
		routerseries.GET("/rss/search/list/:group", apiSeriesRssSearchList)

		routerseriessearch := routerseries.Group("/search")
		{
			routerseriessearch.GET("/id/:id", apiSeriesSearch)
			routerseriessearch.GET("/id/:id/:season", apiSeriesSearchSeason)
			routerseriessearch.GET("/history/clear/:name", apiSeriesClearHistoryName)
			routerseriessearch.GET("/history/clearid/:id", apiSeriesClearHistoryID)
		}

		routerseriessearchrss := routerseries.Group("/searchrss")
		{
			routerseriessearchrss.GET("/id/:id", apiSeriesSearchRSS)
			routerseriessearchrss.GET("/id/:id/:season", apiSeriesSearchRSSSeason)
			routerseriessearchrss.GET("/list/id/:id", apiSeriesSearchRSSList)
			routerseriessearchrss.GET("/seasons/id/:id", apiSeriesSearchRSSSeasons)
		}

		routerseriesepisodessearch := routerseries.Group("/episodes/search")
		{
			routerseriesepisodessearch.GET("/id/:id", apiSeriesEpisodeSearch)
			routerseriesepisodessearch.GET("/list/:id", apiSeriesEpisodeSearchList)
			routerseriesepisodessearch.POST("/download/:id", apiSeriesEpisodeSearchDownload)
		}
	}
}

// AddBooksRoutes adds routes for book management.
func AddBooksRoutes(routerbooks *gin.RouterGroup) {
	routerbooks.Use(checkauth)

	{
		routerbooks.GET("/", apiBooksDBList)
		routerbooks.GET("/list/:name", apiBooksListGet)
		routerbooks.DELETE("/:id", apiBookDelete)

		routerbooks.GET("/refresh/:id", apirefreshBook)

		routerbooks.GET("/job/:job", apiBooksAllJobs)
		routerbooks.GET("/job/:job/:name", apiBooksJobs)

		routerbooks.GET("/feeds/date/:name/:listname", apiBooksFeedsDate)

		routerbooks.GET("/rss/search/list/:group", apiBooksRssSearchList)

		routerbookssearch := routerbooks.Group("/search")
		{
			routerbookssearch.GET("/list/:id", apiBooksSearchList)
			routerbookssearch.GET("/missing/:name", apiBooksSearchMissing)
			routerbookssearch.GET("/history/clear/:name", apiBooksClearHistoryName)
			routerbookssearch.GET("/history/clearid/:id", apiBooksClearHistoryID)
			routerbookssearch.GET("/authors/missing/:name", apiBooksSearchAuthorsMissing)
			routerbookssearch.GET("/authors/upgrade/:name", apiBooksSearchAuthorsUpgrade)
		}
	}
}

// AddComicsRoutes adds routes for comic management.
func AddComicsRoutes(routercomics *gin.RouterGroup) {
	routercomics.Use(checkauth)

	{
		routercomics.GET("/", apiComicsDBList)
		routercomics.GET("/list/:name", apiComicsListGet)
		routercomics.DELETE("/:id", apiComicDelete)

		routercomics.GET("/refresh/:id", apirefreshComic)

		routercomics.GET("/job/:job", apiComicsAllJobs)
		routercomics.GET("/job/:job/:name", apiComicsJobs)

		routercomics.GET("/rss/search/list/:group", apiComicsRssSearchList)

		routercomicssearch := routercomics.Group("/search")
		{
			routercomicssearch.GET("/list/:id", apiComicsSearchList)
			routercomicssearch.GET("/missing/:name", apiComicsSearchMissing)
			routercomicssearch.GET("/history/clear/:name", apiComicsClearHistoryName)
			routercomicssearch.GET("/history/clearid/:id", apiComicsClearHistoryID)
		}
	}
}

// AddAudiobooksRoutes adds routes for audiobook management.
func AddAudiobooksRoutes(routeraudiobooks *gin.RouterGroup) {
	routeraudiobooks.Use(checkauth)

	{
		routeraudiobooks.GET("/all/refresh", apirefreshAudiobooksInc)
		routeraudiobooks.GET("/all/refreshall", apirefreshAudiobooks)
		routeraudiobooks.GET("/refresh/:id", apirefreshAudiobook)

		routeraudiobooks.GET("/tag/all", apiRetagAllAudiobooks)
		routeraudiobooks.GET("/tag/author/:id", apiRetagAuthorAudiobooks)
		routeraudiobooks.GET("/tag/:id", apiRetagAudiobook)

		routeraudiobooks.GET("/", apiAudiobooksDBList)
		routeraudiobooks.GET("/list/:name", apiAudiobooksListGet)
		routeraudiobooks.DELETE("/:id", apiAudiobookDelete)

		routeraudiobooks.GET("/job/:job", apiAudiobooksAllJobs)
		routeraudiobooks.GET("/job/:job/:name", apiAudiobooksJobs)

		routeraudiobooks.GET("/author/add/:name/:listname", apiAudiobooksAddAuthor)
		routeraudiobooks.GET("/rss/search/list/:group", apiAudiobooksRssSearchList)

		routeraudiobookssearch := routeraudiobooks.Group("/search")
		{
			routeraudiobookssearch.GET("/list/:id", apiAudiobooksSearchList)
			routeraudiobookssearch.GET("/missing/:name", apiAudiobooksSearchMissing)
			routeraudiobookssearch.GET("/history/clear/:name", apiAudiobooksClearHistoryName)
			routeraudiobookssearch.GET("/history/clearid/:id", apiAudiobooksClearHistoryID)
			routeraudiobookssearch.GET("/authors/missing/:name", apiAudiobooksSearchAuthorsMissing)
			routeraudiobookssearch.GET("/authors/upgrade/:name", apiAudiobooksSearchAuthorsUpgrade)
		}
	}
}

// AddMusicRoutes adds routes for music/album management.
func AddMusicRoutes(routermusic *gin.RouterGroup) {
	routermusic.Use(checkauth)

	{
		routermusic.GET("/all/refresh", apirefreshMusicInc)
		routermusic.GET("/all/refreshall", apirefreshMusic)
		routermusic.GET("/refresh/:id", apirefreshAlbum)

		routermusic.GET("/tag/all", apiRetagAllAlbums)
		routermusic.GET("/tag/artist/:id", apiRetagArtistAlbums)
		routermusic.GET("/tag/:id", apiRetagAlbum)

		routermusic.GET("/", apiMusicDBList)
		routermusic.GET("/list/:name", apiMusicListGet)
		routermusic.DELETE("/:id", apiMusicDelete)

		// Artist routes
		routermusic.GET("/artists", apiArtistsList)
		routermusic.GET("/artist/add/:name/:listname", apiMusicAddArtist)

		routermusic.GET("/job/:job", apiMusicAllJobs)
		routermusic.GET("/job/:job/:name", apiMusicJobs)

		routermusic.GET("/feeds/date/:name/:listname", apiMusicFeedsDate)

		routermusic.GET("/rss/search/list/:group", apiMusicRssSearchList)

		routermusic.GET("/discover/series/artist/:id", apiMusicDiscoverSeriesForArtist)

		routermusicsearch := routermusic.Group("/search")
		{
			routermusicsearch.GET("/list/:id", apiMusicSearchList)
			routermusicsearch.GET("/missing/:name", apiMusicSearchMissing)
			routermusicsearch.GET("/history/clear/:name", apiMusicClearHistoryName)
			routermusicsearch.GET("/history/clearid/:id", apiMusicClearHistoryID)
			routermusicsearch.GET("/artists/missing/:name", apiMusicSearchArtistsMissing)
			routermusicsearch.GET("/artists/upgrade/:name", apiMusicSearchArtistsUpgrade)
		}
	}
}

// AddClientRoutes adds what outside apps and devices use, each while its
// serve_* setting is on: WebDAV (/dav), OPDS (/opds), the Subsonic API
// (/subsonic), the Audiobookshelf API (/audiobookshelf), the Jellyfin API
// (/jellyfin) and the DLNA server (/dlna;
// StartDLNAAnnouncements announces it). They log in themselves; DLNA
// answers local devices only.
func AddClientRoutes(router *gin.Engine) {
	davOn := serveEnabled(func(g *config.GeneralConfig) bool { return g.ServeWebDAV })

	// OPTIONS needs no login: Windows asks the server root and the share
	// before it sends one, and gives up when they don't speak WebDAV.
	router.OPTIONS("/", davOn, HandleWebDAVOptions)
	router.OPTIONS(davPrefix, davOn, HandleWebDAVOptions)
	router.OPTIONS(davPrefix+"/*path", davOn, HandleWebDAVOptions)

	// Photo sync: the token in the address is the login.
	items := photoSyncMethods
	for itemIndex := range items {
		m := items[itemIndex]
		router.Handle(m, photoSyncPrefix+":token", HandlePhotoSync)
		router.Handle(m, photoSyncPrefix+":token/*path", HandlePhotoSync)
	}

	// Group galleries over WebDAV: their own login (share_gallery.go).
	values := galleryDavMethods
	for valueIndex := range values {
		m := values[valueIndex]
		router.Handle(m, galleryDavPrefix+":token", HandleGalleryDav)
		router.Handle(m, galleryDavPrefix+":token/*path", HandleGalleryDav)
	}

	dav := router.Group(davPrefix, davOn, basicAuth("WebDAV"))
	entries := []string{
		http.MethodGet, http.MethodHead, http.MethodPut, http.MethodPost, http.MethodDelete,
		"PROPFIND", "PROPPATCH", "MKCOL", "COPY", "MOVE", "LOCK", "UNLOCK",
	}

	for entryIndex := range entries {
		m := entries[entryIndex]
		dav.Handle(m, "", HandleWebDAV)
		dav.Handle(m, "/*path", HandleWebDAV)
	}

	opds := router.Group(
		"/opds",
		serveEnabled(func(g *config.GeneralConfig) bool { return g.ServeOPDS }),
		basicAuth("OPDS"),
	)
	opds.GET("", HandleOPDSRoot)
	opds.GET("/new", HandleOPDSNew)
	opds.GET("/authors", HandleOPDSAuthors)
	opds.GET("/author/:id", HandleOPDSAuthor)
	opds.GET("/group/:name", HandleOPDSGroup)
	opds.GET("/search", HandleOPDSSearch)
	opds.GET("/search.xml", HandleOPDSSearchDescription)
	opds.GET("/cover/:id", HandleOPDSCover)
	opds.GET("/file/:id/*name", HandleOPDSFile)

	subsonicOn := serveEnabled(func(g *config.GeneralConfig) bool { return g.ServeSubsonic })
	subsonic := router.Group("/subsonic/rest", subsonicOn, i18nMiddleware)
	subsonic.GET("/:method", HandleSubsonic)
	subsonic.POST("/:method", HandleSubsonic)
	// Apps check the server address itself first (Amperfy): a 404 there
	// reads as "server not reachable".
	router.GET("/subsonic", subsonicOn, HandleSubsonicRoot)
	router.GET("/subsonic/", subsonicOn, HandleSubsonicRoot)

	router.Any(
		"/jellyfin/*path",
		serveEnabled(func(g *config.GeneralConfig) bool { return g.ServeJellyfin }),
		HandleJellyfin,
	)

	addAudiobookshelfRoutes(router)

	dlna := router.Group(
		"/dlna",
		serveEnabled(func(g *config.GeneralConfig) bool { return g.ServeDLNA }),
		dlnaGuard,
	)
	dlna.GET("/device.xml", HandleDLNADevice)
	dlna.GET("/cd.xml", HandleDLNACDSCPD)
	dlna.GET("/cm.xml", HandleDLNACMSCPD)
	dlna.StaticFile("/icon.png", "./static/img/icons/icon-48x48.png")
	dlna.POST("/cd/control", HandleDLNACDControl)
	dlna.POST("/cm/control", HandleDLNACMControl)

	items2 := []string{"SUBSCRIBE", "UNSUBSCRIBE"}
	for items2Index := range items2 {
		m := items2[items2Index]
		dlna.Handle(m, "/cd/event", HandleDLNAEvent)
		dlna.Handle(m, "/cm/event", HandleDLNAEvent)
	}

	dlna.GET("/res/:kind/:id/*name", HandleDLNAResource)
	dlna.HEAD("/res/:kind/:id/*name", HandleDLNAResource)
	dlna.GET("/cover/:type/:id", HandleDLNACover)
}
