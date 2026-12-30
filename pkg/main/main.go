package main

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/DeanThompson/ginpprof"
	"github.com/Kellerman81/go_media_downloader/pkg/main/api"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/importfeed"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/parser"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/Kellerman81/go_media_downloader/pkg/main/scanner"
	"github.com/Kellerman81/go_media_downloader/pkg/main/scheduler"
	"github.com/Kellerman81/go_media_downloader/pkg/main/searcher"
	"github.com/Kellerman81/go_media_downloader/pkg/main/syncops"
	"github.com/Kellerman81/go_media_downloader/pkg/main/utils"
	"github.com/Kellerman81/go_media_downloader/pkg/main/worker"
	"github.com/fsnotify/fsnotify"
	"github.com/gin-gonic/gin"
)

// @title                       Go Media Downloader API
// @version                     1.0
// @Schemes                     http https
// @Accept                      json
// @Produce                     json
// @tag.name                    all
// @tag.description             Jobs for every media group at once: list imports, library scans and searches.
// @tag.name                    movies · data
// @tag.description             Movie metadata (dbmovies) and list entries (movies): list, add or update, delete, unmatched files, metadata lookup.
// @tag.name                    movies · search
// @tag.description             Search the indexers for one movie or a whole group, preview results, download a release, clear search history.
// @tag.name                    movies · jobs
// @tag.description             Start jobs for one or all movie groups and refresh movie metadata.
// @tag.name                    series · data
// @tag.description             Series metadata (dbseries) and list entries (series): list, add or update, delete, unmatched files, metadata lookup.
// @tag.name                    series · episodes
// @tag.description             Episodes: metadata (dbserie_episodes) and list entries (serie_episodes) - list, add or update, delete.
// @tag.name                    series · search
// @tag.description             Search the indexers for a series, season or episode (normal or RSS), preview results, download a release, clear search history.
// @tag.name                    series · jobs
// @tag.description             Start jobs for one or all series groups and refresh series metadata.
// @tag.name                    music · data
// @tag.description             Album metadata (dbalbums) and list entries (albums): list and delete.
// @tag.name                    music · artists
// @tag.description             Artists: list them, import an artist into a list, discover series albums.
// @tag.name                    music · search
// @tag.description             Search the indexers for one album, a group or its artists, preview results, clear search history.
// @tag.name                    music · jobs
// @tag.description             Start jobs for one or all music groups, feeds date import, refresh album metadata.
// @tag.name                    music · tags
// @tag.description             Rewrite the audio tags of one album, an artist or all albums.
// @tag.name                    books · data
// @tag.description             Book metadata (dbbooks) and list entries (books): list and delete.
// @tag.name                    books · search
// @tag.description             Search the indexers for one book, a group or its authors, preview results, clear search history.
// @tag.name                    books · jobs
// @tag.description             Start jobs for one or all book groups, feeds date import, refresh book metadata.
// @tag.name                    audiobooks · data
// @tag.description             Audiobook metadata (dbaudiobooks) and list entries (audiobooks): list, delete, import an author.
// @tag.name                    audiobooks · search
// @tag.description             Search the indexers for one audiobook, a group or its authors, preview results, clear search history.
// @tag.name                    audiobooks · jobs
// @tag.description             Start jobs for one or all audiobook groups and refresh audiobook metadata.
// @tag.name                    audiobooks · tags
// @tag.description             Rewrite the audio tags of one audiobook, an author or all audiobooks.
// @tag.name                    queue
// @tag.description             Jobs waiting in or running from the job queue, the job history, and cancelling a queued job.
// @tag.name                    scheduler
// @tag.description             Scheduled jobs: list them, pause or resume all or one, or run one now.
// @tag.name                    config
// @tag.description             Read, change, reload and delete configuration entries.
// @tag.name                    quality
// @tag.description             Quality rows (resolution, source, codec, audio) and the priorities of each quality profile.
// @tag.name                    cache
// @tag.description             In-memory caches: list, rebuild, clear, add and remove entries.
// @tag.name                    database
// @tag.description             Database maintenance: backup, integrity check, vacuum, cleanup, row deletes, slugs and the IMDB database.
// @tag.name                    organize
// @tag.description             Organizer tools: test the naming template, organize a folder, and match an album folder to a release.
// @tag.name                    parse
// @tag.description             Parse a release name or file the way the searcher and organizer do.
// @tag.name                    trakt
// @tag.description             Trakt authorization and reading a Trakt user list.
// @tag.name                    statistics
// @tag.description             Library, download and worker statistics, and Go runtime statistics.
// @tag.name                    web-only
// @tag.description             Used by the web interface: these need a login session (and for POST the CSRF token) instead of the apikey, so they cannot be called from Swagger, curl or scripts.
// @securitydefinitions.apikey  ApiKeyAuth
// @in                          query
// @name                        apikey.
var (
	version    string
	buildstamp string
	githash    string
)

// fileMoveShutdownWait caps how long shutdown waits for running imports'
// file moves. Docker's stop timeout usually ends it sooner.
const fileMoveShutdownWait = 30 * time.Minute

func initproviders() {
	clientManager := apiexternal_v2.NewClientManager()

	// Set global client manager for v2 API access
	apiexternal_v2.SetGlobalClientManager(clientManager)

	if _, exists := apiexternal_v2.GetGlobalClientManager(); !exists {
		logger.Logtype(logger.StatusWarning, 0).
			Msg("Global ClientManager not available for provider registration")

		return
	}

	// Notification providers and download clients are re-registered on
	// every config reload as well.
	providers.RegisterNotificationProviders()
	providers.RegisterDownloadClients()

	providers.RegisterBookMusicProviders()
}

// main initializes and starts the Go Media Downloader application server.
// It sets up configuration, database connections, worker pools, schedulers,
// external API clients, and the web server with graceful shutdown handling.
// cleanupDuplicatesArgs scans the command line for the one-off duplicate-cleanup
// flags. runCleanup is true when --cleanup-duplicates is present; apply is true
// when --apply is also present (otherwise it is a dry run).
func cleanupDuplicatesArgs() (runCleanup, apply bool) {
	args := os.Args[1:]
	for argumentIndex := range args {
		switch args[argumentIndex] {
		case "--cleanup-duplicates", "-cleanup-duplicates":
			runCleanup = true
		case "--apply", "-apply":
			apply = true
		}
	}

	return runCleanup, apply
}

// argValue reports whether one of names is on the command line, and the
// argument after it unless that is another flag.
func argValue(names ...string) (string, bool) {
	args := os.Args[1:]
	for i := range args {
		if slices.Contains(names, args[i]) {
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				return args[i+1], true
			}

			return "", true
		}
	}

	return "", false
}

// startConfigWatcher watches the config file's directory and reloads the
// settings when config.toml is written.
func startConfigWatcher() (*fsnotify.Watcher, error) {
	st, err := os.Lstat(config.Configfile)
	if err != nil {
		return nil, err
	}

	if st.IsDir() {
		return nil, fmt.Errorf("%q is a directory, not a file", config.Configfile)
	}

	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, fmt.Errorf("creating a new watcher: %w", err)
	}

	// Watch the directory, not the file itself.
	if err := watcher.Add(filepath.Dir(config.Configfile)); err != nil {
		watcher.Close()

		return nil, fmt.Errorf("%q: %w", config.Configfile, err)
	}

	go func() {
		for {
			select {
			case err, ok := <-watcher.Errors:
				if !ok { // Channel was closed (i.e. Watcher.Close() was called).
					return
				}

				fmt.Printf("ERROR: %s", err) //nolint:forbidigo // logger not initialized yet

			case e, ok := <-watcher.Events:
				if !ok { // Channel was closed (i.e. Watcher.Close() was called).
					return
				}

				if strings.Contains(e.Name, "config.toml") &&
					(e.Has(fsnotify.Write) || e.Has(fsnotify.Create)) {
					// Create: config.WriteCfg/UpdateCfgEntry replace the file via rename.
					config.Loadallsettings(true)
					parser.GenerateAllQualityPriorities()
					parser.GenerateCutoffPriorities()
					scheduler.Reload()
					providers.ReloadClientProviders()
					providers.RegisterNotificationProviders()
					providers.ReloadGeneralProviders()
				}
			}
		}
	}()

	return watcher, nil
}

func main() {
	// debug.SetGCPercent(30)
	os.Mkdir("./temp", 0o777)

	err := config.LoadCfgDB(false)
	if err != nil {
		fmt.Println(
			"Fatal: failed to load config:",
			err,
		)
		os.Exit(1)
	}

	if config.GetSettingsGeneral().EnableFileWatcher {
		// A watcher failure only loses config hot-reload; keep running.
		if watcher, err := startConfigWatcher(); err != nil {
			fmt.Fprintf(
				os.Stderr,
				"ERROR: config file watcher disabled: %s\n",
				err,
			)
		} else {
			config.FileWatcherActive.Store(true)

			defer watcher.Close()
		}
	}

	database.InitCache()

	general := config.GetSettingsGeneral()
	worker.InitWorkerPools(
		general.WorkerSearch,
		general.WorkerFiles,
		general.WorkerMetadata,
		general.WorkerRSS,
		general.WorkerIndexer,
		general.WorkerParse,
	)

	// Initialize syncops single-writer system
	syncops.InitSyncOps()

	// Register additional SyncMaps with syncops for architectural consistency
	syncops.RegisterSyncMap(syncops.MapTypeStructEmpty, importfeed.GetImportJobRunning())

	// Register API client SyncMaps
	logger.InitLogger(logger.Config{
		LogLevel:      general.LogLevel,
		LogFileSize:   general.LogFileSize,
		LogFileCount:  general.LogFileCount,
		LogCompress:   general.LogCompress,
		LogToFileOnly: general.LogToFileOnly,
		LogColorize:   general.LogColorize,
		TimeFormat:    general.TimeFormat,
		TimeZone:      general.TimeZone,
		// LogZeroValues: general.LogZeroValues,
	})
	logger.Logtype("info", 0).Msg("Starting go_media_downloader")

	if mock := base.MockServer(); mock != "" {
		logger.Logtype("warn", 0).
			Str("mock", mock).
			Msg("Test mode: every outgoing request goes to the mock server (" + base.MockServerEnv + ")")
	}

	logger.Logtype("info", 0).Msg(logger.JoinStrings("Version: ", version, " ", githash))
	logger.Logtype("info", 0).Msg(logger.JoinStrings("Build Date: ", buildstamp))
	api.SetBuildInfo(version, githash, buildstamp)
	logger.Logtype("info", 0).Msg("Programmer: kellerman81")

	if !strings.EqualFold(general.LogLevel, logger.StrDebug) {
		logger.Logtype("info", 0).Msg("Hint: Set Loglevel to Debug to see possible API Paths")
	}

	logger.Logtype("info", 0).Msg("------------------------------")

	providers.RegisterMetadataProviders()
	providers.RegisterMediaServerProviders()

	logger.Logtype("info", 0).Msg("Initialize Database")

	err = database.UpgradeDB()
	if err != nil {
		logger.Logtype("fatal", 0).Err(err).Msg("Database Upgrade Failed")
	}

	database.UpgradeIMDB()

	err = database.InitDB(general.DBLogLevel)
	if err != nil {
		logger.Logtype("fatal", 0).Err(err).Msg("Database Initialization Failed")
	}

	// Repair legacy rows that stored empty/non-numeric text in numeric columns
	// so the strict sqlite driver can scan them (idempotent; cheap on clean DBs).
	database.NormalizeNumericColumns()

	// Remove child rows whose parents are gone. The schema's ON DELETE CASCADE
	// rules never fire because FK enforcement is disabled (optional reference
	// columns store 0 instead of NULL), so orphans accumulate over time.
	if _, err := database.CleanupOrphans(false); err != nil {
		logger.Logtype("error", 0).Err(err).Msg("Orphan cleanup incomplete")
	}

	if closed, err := database.CloseInterruptedJobHistories(); err != nil {
		logger.Logtype("error", 0).Err(err).Msg("Closing interrupted job histories failed")
	} else if closed > 0 {
		logger.Logtype("info", 0).
			Int64("rows", closed).
			Msg("Closed job histories left open by a previous run")
	}

	err = database.InitImdbdb()
	if err != nil {
		logger.Logtype("fatal", 0).Err(err).Msg("IMDB Database Initialization Failed")
	}

	if database.DBQuickCheck() != "ok" {
		// Use error level so we can call os.Exit with the intended code (100).
		// log.Fatal would call os.Exit(1) internally and skip the explicit exit below.
		// The OS releases any pending defers (e.g. watcher.Close) when the process exits.
		logger.Logtype("error", 0).Msg("integrity check failed")
		database.DBClose()
		os.Exit(100) //nolint:gocritic // intentional early exit; OS frees resources
	}

	logger.Logtype("info", 0).Msg("Set Vars")
	// _ = html.UnescapeString("test")
	database.SetVars()

	logger.Logtype("info", 0).Msg("Generate All Quality Priorities")
	parser.GenerateAllQualityPriorities()

	logger.Logtype("info", 0).Msg("Load DB Patterns")
	parser.LoadDBPatterns()

	// One-off maintenance: remove duplicate list entries (same item under two
	// sibling lists of one media group). Run with --cleanup-duplicates for a
	// dry-run report, add --apply to actually delete. The process exits after.
	if runCleanup, apply := cleanupDuplicatesArgs(); runCleanup {
		logger.Logtype("info", 0).Bool("apply", apply).Msg("Running list duplicate cleanup")
		utils.CleanupListDuplicates(apply)
		database.DBClose()
		os.Exit(0)
	}

	// An admin locked out of its second factor (phone lost, no recovery
	// code left): --reset-admin-2fa [name] removes it (no name: the
	// built-in admin) and exits.
	if name, ok := argValue("--reset-admin-2fa", "-reset-admin-2fa"); ok {
		id := database.SystemAdminID()
		if name != "" {
			id = 0
			if u, err := database.GetUserByName(&name); err == nil {
				id = u.ID
			}
		}

		if id == 0 || database.DeleteUserTwoFactor(&id) != nil {
			logger.Logtype("error", 0).
				Str("user", name).
				Msg("reset of the two-factor login failed: no such account")
			database.DBClose()
			os.Exit(1)
		}

		logger.Logtype("info", 0).
			Str("user", name).
			Msg("two-factor login removed: the account signs in with the password alone")
		database.DBClose()
		os.Exit(0)
	}

	logger.Logtype("info", 0).Msg("Load DB Cutoff")
	parser.GenerateCutoffPriorities()

	// Surface a missing/misconfigured ffprobe or mediainfo once at startup
	// instead of as per-file errors during scans.
	parser.CheckAnalyzerPaths()

	initproviders()

	logger.Logtype("info", 0).Msg("Check Fill IMDB")

	if database.Getdatarow[uint](true, "select count() from imdb_titles") == 0 {
		utils.FillImdb()
	}

	if database.Getdatarow[uint](false, "select count() from dbmovies") == 0 {
		logger.Logtype("info", 0).Msg("Initial Fill Movies")
		utils.InitialFillMovies()
	}

	if database.Getdatarow[uint](false, "select count() from dbseries") == 0 {
		logger.Logtype("info", 0).Msg("Initial Fill Series")
		utils.InitialFillSeries()
	}

	logger.Logtype("info", 0).Msg("Range Indexers")
	providers.SyncIndexerProviders()

	worker.RegisterWorkerSyncMaps()
	logger.Logtype("info", 0).Msg("Create Cron Worker")
	worker.CreateCronWorker()

	logger.Logtype("info", 0).Msg("Inits")
	utils.Init()
	searcher.Init()

	logger.Logtype("info", 0).Msg("Refresh Cache")
	utils.Refreshcache(config.MediaTypeSeries)
	utils.Refreshcache(config.MediaTypeMovie)
	utils.Refreshcache(config.MediaTypeBook)
	utils.Refreshcache(config.MediaTypeComic)
	utils.Refreshcache(config.MediaTypeAudiobook)
	utils.Refreshcache(config.MediaTypeMusic)
	logger.Logtype("info", 0).Msg("Starting Scheduler")
	scheduler.InitScheduler()
	worker.StartCronWorker()

	logger.Logtype("info", 0).Msg("Starting API")

	router := gin.New()
	if err := router.SetTrustedProxies(api.TrustedProxies); err != nil {
		logger.Logtype("error", 0).Err(err).Msg("trusted proxies")
	}

	// Recovery must come first so a panic in any handler is turned into a 500
	// response instead of crashing the connection (which surfaces as a 502 behind
	// a reverse proxy).
	router.Use(gin.Recovery(), logger.GinLogger(), logger.ErrorLogger())
	// web_portal_enabled = false: only the REST API and the app endpoints.
	router.Use(api.WebPortalGate)

	// router.Use(ginlog.SetLogger(ginlog.WithLogger(func(_ *gin.Context, l zerolog.Logger) zerolog.Logger {
	// 	return l.Output(gin.DefaultWriter).With().Logger()
	// })))

	// corsconfig := cors.DefaultConfig()
	// corsconfig.AllowHeaders = []string{"*"}
	// corsconfig.AllowOrigins = []string{"*"}
	// corsconfig.AllowMethods = []string{"*"}

	if !strings.EqualFold(general.LogLevel, logger.StrDebug) {
		gin.SetMode(gin.ReleaseMode)
	}

	// router.Use(ginlog.Logger(logger.Log), cors.New(corsconfig), gin.Recovery())
	router.Static("/static", "./static")
	// /favicon.ico, the site's icon and web app manifest (brand_icon, brand_name).
	api.AddBrandRoutes(router)

	// The web app manifest's type, which slim images have no mime.types for.
	_ = mime.AddExtensionType(".webmanifest", "application/manifest+json")

	// The installed web app's service worker: served from the root, so it
	// may control every page.
	router.GET("/sw.js", func(c *gin.Context) {
		c.Header("Cache-Control", "no-cache")
		c.Header("Content-Type", "text/javascript; charset=utf-8")
		c.File("./static/sw.js")
	})

	// The web interface at the root; the REST API below /api gets its
	// middleware (login check, translations) too.
	web := router.Group("")
	api.AddWebRoutes(web)

	routerapi := web.Group("/api")
	api.AddGeneralRoutes(routerapi)
	api.AddAllRoutes(routerapi.Group("/all"))
	api.AddMoviesRoutes(routerapi.Group("/movies"))
	api.AddSeriesRoutes(routerapi.Group("/series"))
	api.AddBooksRoutes(routerapi.Group("/books"))
	api.AddComicsRoutes(routerapi.Group("/comics"))
	api.AddAudiobooksRoutes(routerapi.Group("/audiobooks"))
	api.AddMusicRoutes(routerapi.Group("/music"))
	api.AddClientRoutes(router)
	api.StartDLNAAnnouncements()
	api.StartJellyfinWeb()
	api.StartPictureGameJobs()

	// 404 handler for unmatched routes
	router.NoRoute(api.NotFoundPage)

	// Swagger UI: docs/index.html loads docs/swagger.json, generated by "make swagger".
	router.Static("/swagger", "./docs")

	// router.StaticFile("/swagger/index.html", "./docs/api.html")
	// if !general.DisableSwagger {
	// 	docs.SwaggerInfo.BasePath = "/"
	// 	router.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))
	// }

	if strings.EqualFold(general.LogLevel, logger.StrDebug) {
		ginpprof.Wrap(router)
	}

	// webapp.Route("/web", &web.Home{})
	// router.Handle("GET", "/web", gin.WrapH(&webapp.Handler{}))

	logger.Logtype("info", 1).Str("port", general.WebPort).Msg("Starting API Webserver on port")

	server := http.Server{
		Addr:              logger.JoinStrings(":", general.WebPort),
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
		MaxHeaderBytes:    20 << 20,
	}

	// Signal handling is set up before the listener starts so a listen
	// failure can trigger the normal shutdown path instead of leaving the
	// app running against a closed database.
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, os.Interrupt, syscall.SIGINT, syscall.SIGTERM)

	listenFailed := make(chan struct{})

	go func() {
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Logtype("error", 0).
				Err(err).
				Str("port", general.WebPort).
				Msg("listen failed - shutting down")
			close(listenFailed)
		}
	}()

	logger.Logtype("info", 1).Str("port", general.WebPort).Msg("Started API Webserver on port ")

	//nolint:forbidigo // user-facing startup hints, easy to spot next to the JSON logs
	if link := api.StartFirstRun(general.WebPort); link != "" {
		fmt.Printf(
			"First run: open this one-time link to sign in and start the Setup Wizard (it shows the generated admin password):\n  %s\n",
			link,
		)
	} else if database.HasAdminAccount() {
		fmt.Printf(
			"Web UI: http://localhost:%s/admin (your admin account; forgotten password: /login/admin-reset with the webapikey)\n",
			general.WebPort,
		)
	} else {
		fmt.Printf(
			"Web UI: http://localhost:%s/admin (user '%s', password: webapikey in config.toml, until you create an admin account)\n",
			general.WebPort,
			api.DefaultUsername,
		)
	}

	exitCode := 0

	select {
	case <-quit:
	case <-listenFailed:
		exitCode = 1
	}

	logger.Logtype("info", 0).Msg("Server shutting down")

	// No new import starts its file moves from here on; running ones are
	// waited for below.
	scanner.StopFileOperations()

	// Stop accepting requests first so no handler touches the workers or the
	// DB while they are being torn down.
	// Short: open streams (the player, WebDAV) would use up all of it, and
	// the whole shutdown has to fit Docker's stop timeout (10 s by default).
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	if err := server.Shutdown(ctx); err != nil {
		logger.Logtype("error", 0).Err(err).Msg("server shutdown")
	}

	cancel()

	worker.StopCronWorker()
	worker.CloseWorkerPools()
	utils.StopAllIRCSessions()

	// An import cut off mid-copy leaves a split audiobook and files without
	// database rows, so its moves finish before syncops and the database
	// close. A second stop signal skips the wait.
	movesDone := make(chan struct{})

	go func() {
		defer close(movesDone)

		scanner.WaitFileOperations(fileMoveShutdownWait)
	}()

	select {
	case <-movesDone:
	case <-quit:
		logger.Logtype("warn", 0).Msg("Second stop signal: exiting without waiting for file moves")
	}
	syncops.Shutdown()

	logger.Logtype("info", 0).Msg("Queues stopped")

	// A moment for cancelled jobs' last writes before the database closes.
	time.Sleep(time.Second)
	database.StopCache()
	database.DBClose()
	logger.Logtype("info", 0).Msg("Databases and cache stopped")

	logger.Logtype("info", 0).Msg("Server exiting")

	if exitCode != 0 {
		os.Exit(exitCode)
	}
}
